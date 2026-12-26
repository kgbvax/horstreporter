import { panelQth, STREAM_QTH_EVENT } from './state.js';
import { WSPR_REGIONS, WSPR_REGION_NAMES, bandColors } from './utils.js';
import { escapeHtml } from './ui-helpers.js';
import { addPlaceSearch, takePlace } from './place-search.js';
import { HF_BANDS, QUIET, SLOTS, buildModel, dayMark, likelyReason, pathOf, readingAt, todayMark } from './home-compare.js';
import { settings } from './settings-store.js';
import { scheduleAddress } from './view-address.js';

// home-compare-view.js — the "vs Home" horizon of the Conditions dock: a
// band × region matrix of how the current place differs from home at a chosen
// time of day. Data: GET /api/home_compare (normal day of both places); the
// rules are in home-compare.js. For the current half hour only, a small mark
// adds today against normal (GET /api/prop_intel/v2, from-here view).
//
// The dock owns visibility (cond-dock.js): nothing is fetched or polled while
// the view is hidden. The current place is the one the stream runs for
// (panelQth), never half-typed text. All ten HF bands and all regions always
// show, whatever the band rail has on: the comparison scales over all of them.
//
// Home lives in localStorage under its own key, so a change of the current
// place cannot touch it. A locator is stored at once (its rule is known here);
// a callsign only after the server located it.

const HOME_KEY = 'homeQth';
const PANEL_ID = 'home-compare-window';
const BODY_ID = 'home-compare-body';

const PENDING_RETRY_MS = 3000;
const TODAY_RETRY_MS = 4000;
const TICK_MS = 60_000;
const DAY_MS = 86_400_000;
const LOCATOR = /^[A-R]{2}[0-9]{2}([A-X]{2}([0-9]{2})?)?$/;

const runtime = {
    visible: false,
    // needs-place | needs-home | same-place | loading | ready | failed
    status: 'needs-home',
    failure: '',        // text of the 'failed' status
    retryable: false,
    candidate: '',      // entered home that the server has not accepted yet
    homeError: '',
    pairKey: '',        // "<qth>|<home>" of the shown or requested data
    places: null,       // { here, home } from the server
    payload: null,
    model: null,
    loadedDay: -1,      // UTC day index at the request of `payload`
    token: 0,
    abort: null,
    retryTimer: null,
    tickTimer: null,
    manualSlot: null,   // UTC slot chosen on the slider; null follows the clock
    selected: '',       // "band|region"
    linked: false,      // selected comes from the address and did not show yet
    today: null,        // Map "band|region" -> cell; null = no marks
    todayFailed: false,
    todayToken: 0,
    todayAbort: null,
    todayTimer: null,
    todayRetried: false,
    qthListener: null,
};

const el = (id) => document.getElementById(id);
const norm = (v) => String(v || '').trim().toUpperCase();
const storedHome = () => norm(settings.getItem(HOME_KEY));
const wantedHome = () => runtime.candidate || storedHome();
const mod = (v, n) => ((v % n) + n) % n;
const pad2 = (v) => String(v).padStart(2, '0');
const hhmm = (min) => `${pad2(Math.floor(mod(min, 1440) / 60))}:${pad2(mod(min, 1440) % 60)}`;
const utcDay = () => Math.floor(Date.now() / DAY_MS);
const currentSlot = () => Math.floor((Date.now() % DAY_MS) / (DAY_MS / SLOTS));
const shownSlot = () => runtime.manualSlot ?? currentSlot();
// Local time: slider and curves run over the local day. Zones off the half
// hour (UTC+5:45) round to the nearest slot.
const offsetMinutes = () => -new Date().getTimezoneOffset();
const slotShift = () => Math.round(offsetMinutes() / 30);
const toLocalSlot = (utc) => mod(utc + slotShift(), SLOTS);
const toUtcSlot = (local) => mod(local - slotShift(), SLOTS);
const slotText = (utc) => {
    const start = utc * 30 + offsetMinutes();
    return `${hhmm(start)}–${hhmm(start + 30)}`;
};
const count = (v) => (v > 0 && v < 1 ? 'under 1' : `about ${Math.round(v).toLocaleString('en-US')}`);

function samePlace(a, b) {
    return a === b || (LOCATOR.test(a) && LOCATOR.test(b) && a.slice(0, 4) === b.slice(0, 4));
}

export function initHomeCompare() {
    const panel = el(PANEL_ID);
    if (!panel) return;
    el('home-compare-form')?.addEventListener('submit', (e) => {
        e.preventDefault();
        const value = el('home-qth')?.value;
        // A city name: the suggestions call back with its locator.
        if (!takePlace('home-qth', value)) submitHome(value);
    });
    addPlaceSearch('home-qth', submitHome);
    el('home-use-current')?.addEventListener('click', () => {
        const qth = panelQth();
        // Before the first start this is the raw text of the main field.
        if (qth && !/\d/.test(qth)) {
            runtime.homeError = 'The current place is not a locator or a callsign yet. Choose it at the top left first.';
            renderForm();
        } else {
            submitHome(qth);
        }
    });
    el('home-compare-time')?.addEventListener('input', (e) => {
        // Back on the current half hour, the view follows the clock again.
        const slot = toUtcSlot(Number(e.target.value));
        runtime.manualSlot = slot === currentSlot() ? null : slot;
        if (runtime.manualSlot !== null) {
            // Marks from now would be old when the clock reaches this slot.
            stopToday();
            runtime.today = null;
        }
        renderSlot();
        refreshToday();
        scheduleAddress();
    });
    el('home-compare-now')?.addEventListener('click', () => {
        runtime.manualSlot = null;
        renderSlot();
        refreshToday();
        scheduleAddress();
    });
    const body = el(BODY_ID);
    body?.addEventListener('click', (e) => {
        if (e.target.closest('.hc-retry')) { load(); return; }
        const cell = e.target.closest('.hc-cell');
        if (cell) toggleSelected(cell);
    });
    body?.addEventListener('keydown', onGridKeydown);
    body?.addEventListener('focusin', (e) => {
        const cell = e.target.closest?.('.hc-cell');
        if (cell) setTabStop(cell);
    });
    if (runtime.qthListener) window.removeEventListener(STREAM_QTH_EVENT, runtime.qthListener);
    runtime.qthListener = () => { if (runtime.visible) update(); };
    window.addEventListener(STREAM_QTH_EVENT, runtime.qthListener);
}

// Dock entry point: the Conditions dock owns visibility (cond-dock.js).
export function setHomeCompareVisible(visible) {
    if (runtime.visible === visible) return;
    runtime.visible = visible;
    if (!visible) {
        stopRequests();
        clearInterval(runtime.tickTimer);
        if (runtime.linked) runtime.selected = '';
        runtime.linked = false;
        return;
    }
    runtime.manualSlot = null;
    runtime.homeError = '';
    const field = el('home-qth');
    if (field) field.value = wantedHome();
    runtime.tickTimer = setInterval(onTick, TICK_MS);
    update();
}

// The detail and the time that the address asks for. They wait in the runtime
// until the matrix is there.
export function linkHomeCompare({ detail, at }) {
    if (!runtime.visible) return;
    if (detail && HF_BANDS.includes(detail.band)) {
        runtime.selected = `${detail.band}|${detail.region}`;
        runtime.linked = true;
    }
    if (at !== null) {
        runtime.manualSlot = at;
        stopToday();
        runtime.today = null;
    }
    renderSlot();
}

// What the view shows, for the address. home is '' while the server has not
// accepted an entered one.
export function shownHomeCompare() {
    const [band, region] = runtime.selected.split('|');
    return {
        home: runtime.candidate ? '' : runtime.pairKey.split('|')[1] || '',
        detail: region ? { band, region } : null,
        at: runtime.manualSlot,
    };
}

function onTick() {
    if (document.visibilityState !== 'visible' || runtime.status !== 'ready') return;
    // The reference period moves on with the UTC day. The matrix stays until
    // the new curves arrive.
    if (runtime.loadedDay !== utcDay() && !runtime.abort && !runtime.retryTimer) load({ keep: true });
    if (runtime.manualSlot === null) {
        renderSlot();
        refreshToday();
    }
}

function stopRequests() {
    runtime.token += 1;
    runtime.abort?.abort();
    runtime.abort = null;
    clearTimeout(runtime.retryTimer);
    runtime.retryTimer = null;
    stopToday();
}

function stopToday() {
    runtime.todayToken += 1;
    runtime.todayAbort?.abort();
    runtime.todayAbort = null;
    clearTimeout(runtime.todayTimer);
    runtime.todayTimer = null;
}

// --- Home ----------------------------------------------------------------------

function storeHome(value) {
    settings.setItem(HOME_KEY, value);
    runtime.candidate = '';
    runtime.homeError = '';
}

function submitHome(value) {
    const home = norm(value);
    const hadCandidate = runtime.candidate !== '';
    runtime.homeError = '';
    runtime.candidate = '';
    const field = el('home-qth');
    if (!home) {
        runtime.homeError = 'Enter a locator, a callsign or a city.';
        // Drops the request that still runs for the candidate.
        if (hadCandidate) update();
        else renderForm();
        return;
    }
    if (field) field.value = home;
    // The current callsign needs no request (same place), so it is stored
    // unless that could replace a valid home by one nobody located yet.
    const isCurrent = home === norm(panelQth());
    const located = runtime.places?.here.qth === home;
    if (LOCATOR.test(home) || (isCurrent && (located || !storedHome()))) storeHome(home);
    else runtime.candidate = home;
    update({ force: true });
}

// --- State and data --------------------------------------------------------------

// Bring the view in line with the current place and home.
function update({ force = false } = {}) {
    if (!runtime.visible) return;
    const qth = norm(panelQth());
    const home = wantedHome();
    const key = `${qth}|${home}`;
    if (key !== runtime.pairKey || force) dropData();
    runtime.pairKey = key;
    scheduleAddress();
    if (!qth) runtime.status = 'needs-place';
    else if (!home) runtime.status = 'needs-home';
    else if (samePlace(qth, home)) runtime.status = 'same-place';
    else if (runtime.payload) {
        runtime.status = 'ready';
        // Shown again after a while: the day may have changed.
        if (runtime.loadedDay !== utcDay()) load({ keep: true });
        render();
        refreshToday();
        return;
    } else {
        load();
        return;
    }
    render();
}

// Nothing of an old pair may stay on screen. The selected path does stay
// selected, so that it shows again for the new place.
function dropData() {
    stopRequests();
    runtime.payload = null;
    runtime.model = null;
    runtime.places = null;
    runtime.today = null;
    runtime.todayFailed = false;
}

async function load({ keep = false } = {}) {
    clearTimeout(runtime.retryTimer);
    runtime.retryTimer = null;
    runtime.abort?.abort();
    const token = ++runtime.token;
    const controller = new AbortController();
    runtime.abort = controller;
    const [qth, home] = runtime.pairKey.split('|');
    const day = utcDay();
    if (!keep) {
        runtime.status = 'loading';
        render();
    }
    let status = 0;
    let data = null;
    try {
        const resp = await fetch(`/api/home_compare?qth=${encodeURIComponent(qth)}&home=${encodeURIComponent(home)}`,
            { signal: controller.signal, cache: 'no-store' });
        status = resp.status;
        data = await resp.json();
    } catch (err) {
        if (token !== runtime.token) return;
        console.warn('home compare fetch failed:', err);
    }
    if (token !== runtime.token) return;
    runtime.abort = null;

    if (keep && status === 200 && data && !data.pending) {
        // Replace the numbers only, so that focus and scroll position stay.
        setData(data, day);
        const places = document.querySelector('.hc-places');
        if (places) places.outerHTML = placesHtml();
        renderSlot();
        refreshToday();
        return;
    }
    if (keep) {
        // Pending: ask again. Failed: the next tick tries again.
        if (data?.pending) runtime.retryTimer = setTimeout(() => load({ keep }), PENDING_RETRY_MS);
        return;
    }
    if (status === 200 && data) {
        if (runtime.candidate) storeHome(runtime.candidate);
        if (data.pending) {
            runtime.places = { here: data.here, home: data.home };
            runtime.retryTimer = setTimeout(() => load(), PENDING_RETRY_MS);
        } else {
            setData(data, day);
            runtime.status = 'ready';
        }
    } else if (data?.reason === 'same_place') {
        if (runtime.candidate) storeHome(runtime.candidate);
        runtime.status = 'same-place';
    } else if (data?.place === 'home') {
        homeRejected(home);
        return;
    } else if (data?.place === 'qth') {
        fail(`The current place ${qth} cannot be located.`, false);
    } else {
        // The server checks both places before it reads data.
        if (status === 503 && runtime.candidate) storeHome(runtime.candidate);
        fail('The baseline data is not available now. A new attempt helps after about a minute.', true);
    }
    render();
    if (runtime.status === 'ready') refreshToday();
}

function setData(data, day) {
    runtime.places = { here: data.here, home: data.home };
    runtime.payload = data;
    runtime.model = buildModel(data);
    runtime.loadedDay = day;
}

function fail(text, retryable) {
    runtime.status = 'failed';
    runtime.failure = text;
    runtime.retryable = retryable;
}

// The server could not use the entered home: say so at the field and go back
// to the last valid home, if there is one.
function homeRejected(home) {
    const wasCandidate = runtime.candidate !== '';
    runtime.candidate = '';
    runtime.homeError = `${home} is not a valid locator and cannot be located as a callsign.`;
    if (wasCandidate) {
        update();
    } else {
        fail('Home cannot be located.', false);
        render();
    }
}

// Today against normal, only for the current half hour of a ready matrix.
async function refreshToday({ retry = false } = {}) {
    if (!runtime.visible || runtime.status !== 'ready' || runtime.manualSlot !== null) return;
    stopToday();
    if (!retry) runtime.todayRetried = false;
    const token = ++runtime.todayToken;
    const controller = new AbortController();
    runtime.todayAbort = controller;
    let cells = null;
    try {
        // The resolved square: the live view has no normal for a callsign.
        const grid = encodeURIComponent(runtime.places.here.grid4);
        const resp = await fetch(`/api/prop_intel/v2?qth=${grid}&rings=2&from_here=true&sources=pskr&minutes=30&silent=1`,
            { signal: controller.signal });
        if (resp.ok) cells = (await resp.json()).cells || [];
    } catch (err) {
        if (token !== runtime.todayToken) return;
        console.warn('home compare live fetch failed:', err);
    }
    if (token !== runtime.todayToken) return;
    runtime.todayAbort = null;
    // Without any normal, "no marks" would look like "nothing unusual".
    const usable = cells?.some((c) => c.expected != null);
    runtime.todayFailed = !usable;
    runtime.today = usable ? new Map(cells.map((c) => [`${c.band}|${c.region}`, c])) : null;
    if (cells && !usable && !runtime.todayRetried) {
        runtime.todayRetried = true;
        runtime.todayTimer = setTimeout(() => refreshToday({ retry: true }), TODAY_RETRY_MS);
    }
    renderSlot();
}

// --- Rendering --------------------------------------------------------------------

const MESSAGES = {
    'needs-place': 'Enter your current locator or callsign at the top left to compare it with home.',
    'needs-home': 'Set your home above to see what is different at the current place.',
    'same-place': 'The current place is your home. Enter a different place at the top left to compare it with home.',
    loading: 'Loading the normal day of both places. The first load can take about 20 seconds.',
};

function renderForm() {
    const error = el('home-compare-error');
    if (error) {
        error.textContent = runtime.homeError;
        error.hidden = !runtime.homeError;
    }
    const field = el('home-qth');
    if (field) {
        if (runtime.homeError) field.setAttribute('aria-invalid', 'true');
        else field.removeAttribute('aria-invalid');
    }
    const use = el('home-use-current');
    if (use) use.disabled = !panelQth();
}

// Says where the server located a callsign. A locator already stands in the dock
// title or in the home field, so it gets no line.
function placeLine(label, p) {
    const isCall = p.qth && !p.qth.startsWith(p.grid4);
    if (!isCall && !p.approximate) return '';
    return `<div>${label}: <strong>${escapeHtml(isCall ? `${p.qth} (${p.grid4})` : p.grid4)}</strong>` +
        `${p.approximate ? ', <strong>approximate location</strong>' : ''}</div>`;
}

function placesHtml() {
    const p = runtime.places;
    return `<div class="hc-places">${p ? placeLine('Here', p.here) + placeLine('Home', p.home) : ''}</div>`;
}

const LEGEND = `<div class="hc-legend">
    <span><b class="hc-more">▲</b> more than home</span><span><b class="hc-more">▲▲</b> 3 times or more</span>
    <span><b class="hc-less">▼</b> less than home</span><span><b class="hc-less">▼▼</b> a third or less</span>
    <span><b>=</b> about the same</span><span><b>empty</b> nearly closed at both</span><span><b>?</b> too few stations to tell</span>
    <span><b>+</b> / <b>−</b> stronger / weaker over the whole day</span>
    <span><b>•</b> above / below the arrow: today above / below normal here</span>
</div>`;

function render() {
    renderForm();
    const ready = runtime.status === 'ready';
    const bar = el('home-compare-bar');
    if (bar) bar.hidden = !ready;
    const body = el(BODY_ID);
    if (!body) return;
    body.setAttribute('aria-busy', runtime.status === 'loading' ? 'true' : 'false');
    if (!ready) {
        const failed = runtime.status === 'failed';
        body.innerHTML = placesHtml() +
            `<div class="hc-message" role="status">${escapeHtml(failed ? runtime.failure : MESSAGES[runtime.status])}</div>` +
            (failed && runtime.retryable ? '<button type="button" class="hc-retry btn btn-sm btn-outline-secondary">Try again</button>' : '');
        return;
    }
    body.innerHTML = `${placesHtml()}
        <div id="home-compare-matrix"></div>
        <div id="home-compare-note" class="hc-note" role="status"></div>
        <div id="home-compare-detail" role="region" aria-label="Selected path"></div>
        ${LEGEND}
        <div class="hc-note">Normal FT8 and FT4 reports of the last ${Number(runtime.payload.normal_days)} days, scaled so that both places have the same total activity. This does not say if a phone contact is possible.</div>`;
    renderSlot();
}

// Everything that depends on the chosen time.
function renderSlot() {
    if (runtime.status !== 'ready') return;
    runtime.linked = false;
    const slot = shownSlot();
    const isNow = slot === currentSlot();
    const slider = el('home-compare-time');
    if (slider) {
        slider.value = String(toLocalSlot(slot));
        slider.setAttribute('aria-valuetext', `${slotText(slot)} local time`);
    }
    const text = el('home-compare-time-text');
    if (text) text.textContent = slotText(slot);
    const now = el('home-compare-now');
    if (now) now.setAttribute('aria-pressed', runtime.manualSlot === null ? 'true' : 'false');
    const note = el('home-compare-note');
    if (note) note.textContent = isNow && runtime.todayFailed ? 'Today against normal is not available now.' : '';
    renderMatrix(slot, isNow);
    renderDetail(slot);
}

const SIGNS = {
    more: ['▲', '▲▲'], less: ['▼', '▼▼'], same: ['=', '='], closed: ['', ''], unknown: ['?', '?'],
};
const READING_TEXT = {
    more: ['more than home', 'much more than home'], less: ['less than home', 'much less than home'],
    same: ['about the same as home', ''], closed: ['nearly closed at both places', ''],
    unknown: ['unknown, too few reports to tell', ''],
};

function cellLabel(band, region, r, day, today) {
    const parts = [`${band} to ${WSPR_REGION_NAMES[region]}: ${READING_TEXT[r.kind][r.strong ? 1 : 0]}.`];
    if (r.here !== null) parts.push(`Scaled reports per half hour: here ${count(r.here)}, home ${count(r.home)}.`);
    if (day) parts.push(`Over the whole day ${day} than home.`);
    if (today) parts.push(`Today ${today} normal here.`);
    return parts.join(' ');
}

function renderMatrix(slot, isNow) {
    const root = el('home-compare-matrix');
    if (!root) return;
    const focused = root.contains(document.activeElement) ? document.activeElement.dataset.path : '';
    const tabStop = root.querySelector('.hc-cell[tabindex="0"]')?.dataset.path || runtime.selected || `${HF_BANDS[0]}|${WSPR_REGIONS[0]}`;
    let html = '<div class="hc-scroll"><table class="hc-table" role="grid" aria-label="Difference from home by band and region">' +
        '<thead><tr role="row"><th scope="col" role="columnheader"><span class="visually-hidden">Band</span></th>' +
        WSPR_REGIONS.map((r) => `<th scope="col" role="columnheader" title="${WSPR_REGION_NAMES[r]}">${r}</th>`).join('') +
        '</tr></thead><tbody>';
    for (const band of HF_BANDS) {
        html += `<tr role="row"><th scope="row" role="rowheader" style="border-left: 3px solid ${bandColors[band]}">${band}</th>`;
        for (const region of WSPR_REGIONS) {
            const path = `${band}|${region}`;
            const r = readingAt(runtime.model, band, region, slot);
            const day = dayMark(runtime.model, band, region);
            const today = isNow ? todayMark(runtime.today?.get(path)) : null;
            const label = escapeHtml(cellLabel(band, region, r, day, today));
            html += `<td role="gridcell" class="hc-cell hc-${r.kind}${r.strong ? ' is-strong' : ''}" data-path="${path}" ` +
                `tabindex="${path === tabStop ? 0 : -1}" aria-selected="${path === runtime.selected}" aria-label="${label}" title="${label}">` +
                `<span class="hc-sign">${SIGNS[r.kind][r.strong ? 1 : 0]}</span>` +
                (day ? `<span class="hc-day">${day === 'stronger' ? '+' : '−'}</span>` : '') +
                (today ? `<span class="hc-today is-${today}"></span>` : '') + '</td>';
        }
        html += '</tr>';
    }
    const scroll = root.querySelector('.hc-scroll')?.scrollLeft || 0;
    root.innerHTML = `${html}</tbody></table></div>`;
    root.querySelector('.hc-scroll').scrollLeft = scroll;
    if (focused) root.querySelector(`[data-path="${focused}"]`)?.focus({ preventScroll: true });
}

function setTabStop(cell) {
    cell.closest('table').querySelectorAll('.hc-cell[tabindex="0"]').forEach((c) => c.setAttribute('tabindex', '-1'));
    cell.setAttribute('tabindex', '0');
}

// Every cell can take the focus, also a nearly closed one.
function onGridKeydown(e) {
    const cell = e.target.closest?.('.hc-cell');
    if (!cell) return;
    const cells = Array.from(cell.closest('table').querySelectorAll('.hc-cell'));
    const width = WSPR_REGIONS.length;
    const i = cells.indexOf(cell);
    const col = i % width;
    let next = i;
    switch (e.key) {
        case 'ArrowRight': if (col < width - 1) next = i + 1; break;
        case 'ArrowLeft': if (col > 0) next = i - 1; break;
        case 'ArrowDown': if (i + width < cells.length) next = i + width; break;
        case 'ArrowUp': if (i >= width) next = i - width; break;
        case 'Home': next = e.ctrlKey ? 0 : i - col; break;
        case 'End': next = e.ctrlKey ? cells.length - 1 : i - col + width - 1; break;
        case 'Enter':
        case ' ':
            e.preventDefault();
            toggleSelected(cell);
            return;
        default:
            return;
    }
    e.preventDefault();
    cells[next].focus();
}

function toggleSelected(cell) {
    const path = cell.dataset.path;
    runtime.selected = runtime.selected === path ? '' : path;
    setTabStop(cell);
    renderSlot();
    scheduleAddress();
}

// --- Detail of one path -------------------------------------------------------------

const CHART_W = 470; // 10 per step, 47 steps between 48 slots
const CHART_H = 100;

function curvePoints(curve, peak) {
    return Array.from({ length: SLOTS }, (_, i) => {
        const share = peak < QUIET ? 0 : curve[toUtcSlot(i)] / peak;
        return `${i * 10},${(CHART_H - share * (CHART_H - 4)).toFixed(1)}`;
    }).join(' ');
}

function peakShare(curve, peak, slot) {
    return peak < QUIET ? 'almost no reports' : `${Math.round(100 * curve[slot] / peak)}% of its daily peak`;
}

function renderDetail(slot) {
    const root = el('home-compare-detail');
    if (!root) return;
    if (!runtime.selected) {
        root.innerHTML = '';
        return;
    }
    const [band, region] = runtime.selected.split('|');
    const { here, home } = runtime.places;
    const p = pathOf(runtime.model, band, region);
    const r = readingAt(runtime.model, band, region, slot);
    const reason = likelyReason(here, home, band, region, slot, r.kind, Date.now());
    const x = toLocalSlot(slot) * 10;
    const values = r.here === null ? '' :
        ` Scaled to the same total activity, this is ${count(r.here)} reports per half hour here and ${count(r.home)} at home.`;
    const title = `${band} to ${WSPR_REGION_NAMES[region]}`;
    root.innerHTML = `<div class="hc-detail">
        <div class="hc-detail-title">${title}, ${slotText(slot)}: ${READING_TEXT[r.kind][r.strong ? 1 : 0]}</div>
        <div>${reason ? `${escapeHtml(reason)} ` : ''}Here: ${peakShare(p.here, p.herePeak, slot)}. Home: ${peakShare(p.home, p.homePeak, slot)}.${values}</div>
        <svg class="hc-chart" viewBox="0 0 ${CHART_W} ${CHART_H}" preserveAspectRatio="none" role="img" aria-label="Normal day of ${title} at both places, each as a percentage of its own daily peak">
            <line class="hc-chart-base" x1="0" x2="${CHART_W}" y1="${CHART_H}" y2="${CHART_H}"/>
            <polyline class="hc-curve-home" points="${curvePoints(p.home, p.homePeak)}"/>
            <polyline class="hc-curve-here" points="${curvePoints(p.here, p.herePeak)}"/>
            <line class="hc-chart-now" x1="${x}" x2="${x}" y1="0" y2="${CHART_H}"/>
        </svg>
        <div class="hc-axis" aria-hidden="true">${[0, 12, 24, 36].map((s) => `<span style="left:${(100 * s / 47).toFixed(1)}%">${hhmm(s * 30)}</span>`).join('')}</div>
        <div class="hc-legend"><span><i class="hc-key-here"></i> Here, ${escapeHtml(here.grid4)}</span><span><i class="hc-key-home"></i> Home, ${escapeHtml(home.grid4)}</span>
            <span>Each curve is a percentage of its own daily peak in local time, so it shows when the path is open and not how strong it is.</span></div>
    </div>`;
}

export const __test = {
    runtime, HOME_KEY, PENDING_RETRY_MS, TODAY_RETRY_MS, TICK_MS,
    reset() {
        setHomeCompareVisible(false);
        stopRequests();
        Object.assign(runtime, {
            status: 'needs-home', failure: '', retryable: false, candidate: '', homeError: '', pairKey: '', places: null,
            payload: null, model: null, loadedDay: -1, manualSlot: null, selected: '', linked: false, today: null, todayFailed: false, todayRetried: false,
        });
    },
};
