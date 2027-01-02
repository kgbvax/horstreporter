// forecast-view.js: the Forecast horizon of the Conditions dock. A band x region
// table of what VOACAP expects for a chosen hour of the next 24, with a mark at
// the present hour where live reports agree or disagree, and a day curve per
// path against the real openings of the last 30 days (/api/almanac).
//
// The chosen hour belongs to forecast.js, so the slider moves the map layer too.
// The dock owns visibility (cond-dock.js): nothing runs while the tab is hidden.
import { WSPR_REGIONS, WSPR_REGION_NAMES, bandColors, getMinSnrMode } from './utils.js';
import { escapeHtml } from './ui-helpers.js';
import { scheduleAddress } from './view-address.js';
import {
    chooseHour, chosenHour, currentForecast, forecastField, forecastHour, forecastLimit, forecastSquare,
    forecastStatus, forecastTime, onForecast, setForecastTab,
} from './forecast.js';
import { basisText, statusText } from './forecast-map.js';
import { FORECAST_BANDS, HOURS, LEVELS, LIKELY, POSSIBLE, levelOf, regionChance } from './voacap-model.js';

const HOUR_MS = 3_600_000;
const LIVE_MS = 60_000;
const RETRY_MS = 60_000;
const SNR_BANDWIDTH_DB = 34; // FT8 reports to 1 Hz, see voacap-model.js

const runtime = {
    visible: false,
    selected: '',   // "band|region"
    live: null,     // { key, at, marks: Map "band|region" -> { best, reports, empty } }
    liveAsked: 0,
    liveKey: '',
    usual: null,    // { key, lanes: Map "band|region" -> shares[48] }, lanes null if the read failed
    usualAsked: 0,
    usualKey: '',
    storm: false,
    timer: null,
};

const el = (id) => document.getElementById(id);
const pad2 = (v) => String(v).padStart(2, '0');
const clock = (ms) => { const d = new Date(ms); return `${pad2(d.getHours())}:${pad2(d.getMinutes())}`; };
const thisHour = () => Math.floor(Date.now() / HOUR_MS) * HOUR_MS;
const offset = () => (chosenHour() === null ? 0 : Math.round((chosenHour() - thisHour()) / HOUR_MS));

// --- Data ----------------------------------------------------------------------------------

// Live reports of the area per band and region, for the marks at the present hour.
async function refreshLive() {
    const key = forecastSquare();
    if (!runtime.visible || !key || chosenHour() !== null || document.visibilityState !== 'visible') return;
    if (key === runtime.liveKey && Date.now() - runtime.liveAsked < LIVE_MS) return;
    runtime.liveKey = key;
    runtime.liveAsked = Date.now();
    try {
        const [resp, kp] = await Promise.all([
            fetch(`/api/prop_intel/v2?qth=${key}&rings=auto&from_here=true&sources=pskr&minutes=30&silent=1&reasons=1`),
            fetch('/api/geomag').catch(() => null),
        ]);
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        const data = await resp.json();
        const storm = kp?.ok ? (await kp.json()).storm?.active === true : false;
        if (key !== runtime.liveKey) return;
        runtime.storm = storm;
        runtime.live = { key, at: Date.now(), marks: readLive(data) };
        render();
    } catch (err) {
        console.warn('live reports for the forecast failed:', err);
    }
}

/**
 * What the reports say per path. empty: there is no report, and the server can
 * show that the path is closed or that it usually has reports at this hour.
 */
export function readLive(data) {
    const marks = new Map();
    for (const c of data.cells || []) {
        const best = (c.sources || []).reduce((m, s) => Math.max(m, s.best_snr_db ?? -Infinity), -Infinity);
        marks.set(`${c.band}|${c.region}`, { best, reports: c.spot_count || 0, empty: c.silent === true });
    }
    for (const r of data.cell_reasons || []) {
        if (r.reason === 'closed') marks.set(`${r.band}|${r.region}`, { best: -Infinity, reports: 0, empty: true });
    }
    return marks;
}

/** 'as', 'better', 'missing' or '' for a path. One report can have a wrong place or band, so 'better' needs two. */
export function liveMark(level, live, limit) {
    if (!live || level === null) return '';
    if (live.reports > 0 && live.best + SNR_BANDWIDTH_DB >= limit) {
        if (level > LEVELS.unlikely) return 'as';
        return live.reports > 1 ? 'better' : '';
    }
    return live.empty && live.reports === 0 && level === LEVELS.likely ? 'missing' : '';
}

const signalDb = () => (getMinSnrMode() === 'none' ? null : Math.round(forecastLimit() - SNR_BANDWIDTH_DB));

// The share of days with an opening per half hour, for the day curve.
async function refreshUsual() {
    const db = signalDb();
    const key = `${forecastSquare()}|${db}`;
    if (!runtime.visible || !runtime.selected || !forecastSquare()) return;
    if (key === runtime.usualKey && (runtime.usual?.lanes || Date.now() - runtime.usualAsked < RETRY_MS)) return;
    runtime.usualKey = key;
    runtime.usualAsked = Date.now();
    runtime.usual = null;
    let lanes = null;
    try {
        const resp = await fetch(`/api/almanac?qth=${forecastSquare()}${db === null ? '' : `&min_snr=${db}`}`);
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        lanes = readUsual(await resp.json());
    } catch (err) {
        console.warn('usual openings for the forecast failed:', err);
    }
    if (key !== runtime.usualKey) return;
    runtime.usual = { key, lanes };
    render();
}

/** Share of days per UTC half hour; null where too few days are known. */
export function readUsual(data) {
    return new Map((data.lanes || []).map((lane) => [`${lane.band}|${lane.region}`,
        lane.n.map((n, i) => (lane.m[i] >= data.m_min ? n / lane.m[i] : null))]));
}

// --- Rendering -------------------------------------------------------------------------------

const SIGNS = { as: '=', better: '▲', missing: '▼' };
const SIGN_TEXT = { as: 'Heard now, as forecast.', better: 'Heard now, better than forecast.', missing: 'Likely, but nothing is heard now.' };
const LEVEL_NAMES = ['unlikely', 'possible', 'likely'];

const LEGEND = `<div class="hc-legend">
    <span><i class="fc-cell-key is-level-2"></i> likely</span><span><i class="fc-cell-key is-level-1"></i> possible</span>
    <span><b>empty</b> unlikely</span>
    <span class="fc-now-only"><b>=</b> heard now, as forecast</span><span class="fc-now-only"><b class="hc-more">▲</b> heard now, better than forecast</span>
    <span class="fc-now-only"><b class="hc-less">▼</b> likely, but nothing heard now</span>
</div>`;

function render() {
    if (!runtime.visible) return;
    const body = el('forecast-body');
    if (!body) return;
    const forecast = currentForecast();
    const bar = el('forecast-bar');
    if (bar) bar.hidden = !forecast;
    const status = forecastStatus();
    body.setAttribute('aria-busy', String(status.status === 'loading'));
    if (!forecast) {
        body.innerHTML = `<div class="hc-message" role="status">${escapeHtml(statusText(status, false))}</div>`;
        return;
    }
    if (!body.querySelector('#forecast-matrix')) {
        body.innerHTML = `<div id="forecast-matrix"></div>
            <div id="forecast-storm" class="hc-note" role="status"></div>
            <div id="forecast-detail" role="region" aria-label="Selected path"></div>
            ${LEGEND}<div id="forecast-note" class="hc-note"></div>`;
    }
    const isNow = chosenHour() === null;
    const slider = el('forecast-time');
    const time = isNow ? clock(Date.now()) : clock(chosenHour());
    const tomorrow = new Date(forecastTime()).toDateString() !== new Date().toDateString();
    if (slider) {
        slider.value = String(offset());
        slider.setAttribute('aria-valuetext', `${time} local time${tomorrow ? ', tomorrow' : ''}`);
    }
    if (el('forecast-time-text')) el('forecast-time-text').textContent = `${time}${tomorrow ? ' tomorrow' : ''}`;
    el('forecast-now')?.setAttribute('aria-pressed', String(isNow));
    body.classList.toggle('is-now', isNow);
    renderMatrix(isNow);
    el('forecast-storm').textContent = runtime.storm
        ? 'A magnetic storm is active. The forecast contains its effect only as a world average, so paths through the north and south can be worse.' : '';
    renderDetail();
    const db = signalDb();
    const rough = status.status === 'loading' ? ` The table is still rough (${Math.round(100 * status.share)}%).` : '';
    const { solar } = forecast;
    const basis = solar.basis === 'today'
        ? `VOACAP forecast for the present state of the ionosphere: effective sunspot number ${forecast.ssn}, from ionosondes around the world, ${clock(solar.measured_at * 1000)} (${solar.source}). Later hours assume that this state stays. `
        : `VOACAP forecast for a ${basisText(forecast)}: sunspot number ${forecast.ssn} (${solar.source}). `;
    el('forecast-note').textContent = basis
        + `It assumes 100 W and simple antennas at both ends, and ${db === null ? 'FT8' : `a signal of at least ${db} dB in an FT8 report`}. `
        + `A region counts as open when one of its main places is open.${rough}`;
}

function renderMatrix(isNow) {
    const root = el('forecast-matrix');
    const forecast = currentForecast();
    const focused = root.contains(document.activeElement) ? document.activeElement.dataset.path : '';
    const tabStop = root.querySelector('.hc-cell[tabindex="0"]')?.dataset.path || runtime.selected || `${FORECAST_BANDS[0]}|${WSPR_REGIONS[0]}`;
    const live = isNow && runtime.live?.key === forecastSquare() && Date.now() - runtime.live.at < 5 * LIVE_MS ? runtime.live.marks : null;
    const limit = forecastLimit();
    let html = '<div class="hc-scroll"><table class="hc-table" role="grid" aria-label="Forecast by band and region"><thead><tr role="row">'
        + '<th scope="col" role="columnheader"><span class="visually-hidden">Band</span></th>'
        + WSPR_REGIONS.map((r) => `<th scope="col" role="columnheader" title="${WSPR_REGION_NAMES[r]}">${r}</th>`).join('')
        + '</tr></thead><tbody>';
    for (const band of FORECAST_BANDS) {
        const field = forecastField(band);
        html += `<tr role="row"><th scope="row" role="rowheader" style="border-left: 3px solid ${bandColors[band]}">${band}</th>`;
        for (const region of WSPR_REGIONS) {
            const path = `${band}|${region}`;
            const level = levelOf(regionChance(forecast, field, region));
            const mark = live ? liveMark(level, live.get(path), limit) : '';
            const label = `${band} to ${WSPR_REGION_NAMES[region]}: ${LEVEL_NAMES[level] ?? 'unknown'}.${mark ? ` ${SIGN_TEXT[mark]}` : ''}`;
            html += `<td role="gridcell" class="hc-cell is-level-${level ?? 0}" data-path="${path}" tabindex="${path === tabStop ? 0 : -1}" `
                + `aria-selected="${path === runtime.selected}" aria-label="${label}" title="${label}">`
                + `${mark ? `<span class="hc-sign fc-sign-${mark}">${SIGNS[mark]}</span>` : ''}</td>`;
        }
        html += '</tr>';
    }
    html += '</tbody></table></div>';
    const scroll = root.querySelector('.hc-scroll')?.scrollLeft || 0;
    root.innerHTML = html;
    root.querySelector('.hc-scroll').scrollLeft = scroll;
    if (focused) root.querySelector(`[data-path="${focused}"]`)?.focus({ preventScroll: true });
}

const CHART_W = 480; // 10 per half hour
const CHART_H = 100;

// Points of a day curve from local midnight; parts without a value are left out.
export function curveParts(valueAt, shift) {
    const parts = [[]];
    for (let i = 0; i <= 48; i += 1) {
        const v = valueAt(((i - shift) % 48 + 48) % 48);
        if (v === null || v === undefined) {
            if (parts[parts.length - 1].length) parts.push([]);
        } else {
            parts[parts.length - 1].push(`${i * 10},${(CHART_H - v * (CHART_H - 4)).toFixed(1)}`);
        }
    }
    return parts.filter((p) => p.length > 1).map((p) => p.join(' '));
}

function renderDetail() {
    const root = el('forecast-detail');
    if (!runtime.selected) {
        root.innerHTML = '';
        return;
    }
    const [band, region] = runtime.selected.split('|');
    const forecast = currentForecast();
    const shift = Math.round(-new Date().getTimezoneOffset() / 30);
    const day = Array.from({ length: HOURS }, (_, hour) => regionChance(forecast, forecastField(band, hour), region));
    const model = curveParts((slot) => {
        const [a, b] = [day[Math.floor(slot / 2)], day[(Math.floor(slot / 2) + 1) % HOURS]];
        return a === null || b === null ? null : slot % 2 ? (a + b) / 2 : a;
    }, shift);
    const ready = runtime.usual?.key === `${forecastSquare()}|${signalDb()}`;
    const shares = ready ? runtime.usual.lanes?.get(runtime.selected) : null;
    const usual = shares ? curveParts((slot) => shares[slot], shift) : [];
    const usualText = usual.length ? 'usual: share of the last 30 days with reports'
        : !ready ? 'Loading the usual openings'
            : runtime.usual.lanes ? 'Too few reports in the last 30 days for a usual curve' : 'The usual openings are not available now';
    const at = new Date(forecastTime());
    const x = (at.getHours() * 60 + at.getMinutes()) / 3;
    const y = (share) => CHART_H - share * (CHART_H - 4);
    const level = levelOf(regionChance(forecast, forecastField(band, forecastHour()), region));
    const title = `${band} to ${WSPR_REGION_NAMES[region]}`;
    const lines = (parts, cls) => parts.map((p) => `<polyline class="${cls}" points="${p}"/>`).join('');
    const html = `<div class="hc-detail">
        <div class="hc-detail-title">${title}, ${clock(at.getTime())}: ${LEVEL_NAMES[level] ?? 'unknown'}</div>
        <svg class="hc-chart" viewBox="0 0 ${CHART_W} ${CHART_H}" preserveAspectRatio="none" role="img" aria-label="${title} over the day: the forecast and the usual openings">
            <line class="hc-chart-base" x1="0" x2="${CHART_W}" y1="${CHART_H}" y2="${CHART_H}"/>
            <line class="hc-chart-base fc-limit" x1="0" x2="${CHART_W}" y1="${y(LIKELY)}" y2="${y(LIKELY)}"/>
            <line class="hc-chart-base fc-limit" x1="0" x2="${CHART_W}" y1="${y(POSSIBLE)}" y2="${y(POSSIBLE)}"/>
            ${lines(usual, 'hc-curve-home')}${lines(model, 'hc-curve-here')}
            <line class="hc-chart-now" x1="${x}" x2="${x}" y1="0" y2="${CHART_H}"/>
        </svg>
        <div class="hc-axis" aria-hidden="true">${[0, 6, 12, 18].map((h) => `<span style="left:${(100 * h / 24).toFixed(1)}%">${pad2(h)}:00</span>`).join('')}</div>
        <div class="hc-legend"><span><i class="hc-key-here"></i> VOACAP</span><span>${usual.length ? '<i class="hc-key-home"></i> ' : ''}${usualText}</span>
            <span>dashed lines: likely and possible</span></div>
    </div>`;
    if (root.innerHTML !== html) root.innerHTML = html;
}

// --- Input -------------------------------------------------------------------------------------

function toggleSelected(cell) {
    runtime.selected = runtime.selected === cell.dataset.path ? '' : cell.dataset.path;
    for (const c of cell.closest('table').querySelectorAll('.hc-cell[tabindex="0"]')) c.setAttribute('tabindex', '-1');
    cell.setAttribute('tabindex', '0');
    render();
    refreshUsual();
    scheduleAddress();
}

function onKeydown(e) {
    const cell = e.target.closest?.('.hc-cell');
    if (!cell) return;
    if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        toggleSelected(cell);
        return;
    }
    const cells = [...cell.closest('table').querySelectorAll('.hc-cell')];
    const width = WSPR_REGIONS.length;
    const i = cells.indexOf(cell);
    const col = i % width;
    const next = {
        ArrowRight: col < width - 1 ? i + 1 : i,
        ArrowLeft: col > 0 ? i - 1 : i,
        ArrowDown: i + width < cells.length ? i + width : i,
        ArrowUp: i >= width ? i - width : i,
        Home: i - col,
        End: i - col + width - 1,
    }[e.key];
    if (next === undefined) return;
    e.preventDefault();
    cells[next].focus();
}

export function initForecastView() {
    el('forecast-time')?.addEventListener('input', (e) => {
        const hours = Number(e.target.value);
        chooseHour(hours ? thisHour() + hours * HOUR_MS : null);
        // During a replay the hour does not move: put the slider back.
        render();
        refreshLive();
    });
    el('forecast-now')?.addEventListener('click', () => {
        chooseHour(null);
        refreshLive();
    });
    const body = el('forecast-body');
    body?.addEventListener('click', (e) => {
        const cell = e.target.closest('.hc-cell');
        if (cell) toggleSelected(cell);
    });
    body?.addEventListener('keydown', onKeydown);
    onForecast(() => {
        render();
        refreshLive();
        refreshUsual();
    });
}

/** Dock entry point. */
export function setForecastViewVisible(visible) {
    if (visible === runtime.visible) return;
    runtime.visible = visible;
    clearInterval(runtime.timer);
    runtime.timer = visible ? setInterval(refreshLive, LIVE_MS / 2) : null;
    setForecastTab(visible);
}

// --- View links ------------------------------------------------------------------------------------

/** What the address holds of this view: the path and the UTC half hour. */
export function shownForecast() {
    const [band, region] = runtime.selected.split('|');
    return { detail: region ? { band, region } : null, at: chosenHour() === null ? null : new Date(chosenHour()).getUTCHours() * 2 };
}

/** Open the path and the hour of an address. The hour is the next one of that time. */
export function linkForecast({ detail, at }) {
    if (detail && FORECAST_BANDS.includes(detail.band)) runtime.selected = `${detail.band}|${detail.region}`;
    if (at !== null && at !== undefined) {
        const hours = (Math.floor(at / 2) - new Date().getUTCHours() + 24) % 24;
        chooseHour(hours ? thisHour() + hours * HOUR_MS : null);
    }
    render();
    refreshUsual();
}

export const __test = { runtime, render, refreshLive, refreshUsual };
