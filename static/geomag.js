// geomag.js — the Kp line at the top of the Conditions dock: the planetary
// magnetic index now and one bar per 3 hours for the last 24 hours.
//
// The server reads the index from GFZ Potsdam and names the level
// (/api/geomag, cmd/horstreporter/geomag_handler.go). The dock owns
// visibility (cond-dock.js): nothing is fetched while it is closed.

const LINE_ID = 'cond-geomag';
const TICK_MS = 60_000;
const REFETCH_MS = 10 * 60_000; // the server polls GFZ as often
const MAX_AGE_MS = 6 * 3600_000; // older answers say nothing about now
const KP_MAX = 9;

// Status tone of a level. Quiet and unsettled have none.
const TONES = { active: 'warn', storm: 'danger' };

const runtime = { visible: false, timer: null, data: null, receivedAt: 0, triedAt: 0, request: 0 };

function clock(sec) {
    return new Date(sec * 1000).toISOString().slice(11, 16);
}

function describe(v) {
    return `${clock(v.from)}–${clock(v.to)} UTC: Kp ${v.value.toFixed(1)}, ${v.level}${v.preliminary ? ', preliminary' : ''}`;
}

/**
 * What the line shows, or null when there is no usable value.
 * @param {any} data /api/geomag response
 * @param {number} receivedAt ms
 * @param {number} now ms
 */
export function geomagView(data, receivedAt, now) {
    if (!data?.available || !data.kp || now - receivedAt > MAX_AGE_MS) return null;
    return {
        value: `Kp ${data.kp.value.toFixed(1)}`,
        level: data.kp.level,
        tone: TONES[data.kp.level] || '',
        title: `Planetary magnetic index, ${describe(data.kp)}`,
        source: data.source || '',
        bars: (data.recent || []).map((v) => ({
            height: Math.round(Math.max(0.08, Math.min(1, v.value / KP_MAX)) * 100),
            tone: TONES[v.level] || '',
            preliminary: Boolean(v.preliminary),
            title: describe(v),
        })),
    };
}

function element(tag, className, text = '') {
    const el = document.createElement(tag);
    if (className) el.className = className;
    if (text) el.textContent = text;
    return el;
}

function render() {
    const line = document.getElementById(LINE_ID);
    if (!line) return;
    const view = geomagView(runtime.data, runtime.receivedAt, Date.now());
    line.hidden = !view;
    if (!view) {
        line.replaceChildren();
        return;
    }
    const value = element('span', 'geomag-value');
    value.title = view.title;
    value.append(element('strong', '', view.value), ' ', element('span', view.tone ? `status-${view.tone}` : '', view.level));

    const strip = element('span', 'geomag-strip');
    strip.setAttribute('role', 'img');
    strip.setAttribute('aria-label', `Kp in the last 24 hours. ${view.bars.map((b) => b.title).join('. ')}`);
    for (const b of view.bars) {
        const bar = element('span', `geomag-bar${b.tone ? ` is-${b.tone}` : ''}${b.preliminary ? ' is-preliminary' : ''}`);
        bar.title = b.title;
        bar.style.setProperty('--h', `${b.height}%`);
        strip.append(bar);
    }

    const source = element('a', 'geomag-source', view.source);
    source.href = 'https://kp.gfz.de/';
    source.target = '_blank';
    source.rel = 'noopener';
    source.title = 'Source of the magnetic index, license CC BY 4.0';
    line.replaceChildren(value, strip, source);
}

async function refresh() {
    const request = ++runtime.request;
    runtime.triedAt = Date.now();
    try {
        const resp = await fetch('/api/geomag');
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        const data = await resp.json();
        if (request !== runtime.request) return;
        runtime.data = data;
        runtime.receivedAt = Date.now();
    } catch (err) {
        console.warn('magnetic index fetch failed:', err);
    }
    if (request === runtime.request) render();
}

function tick() {
    if (document.visibilityState !== 'visible') return;
    // Without a value (server just started, or a failed read) try each minute.
    const wait = runtime.data?.available && runtime.receivedAt >= runtime.triedAt ? REFETCH_MS : TICK_MS;
    if (Date.now() - runtime.triedAt >= wait) refresh();
    else render();
}

/** Dock entry point: poll and draw only while the dock shows the conditions. */
export function setGeomagVisible(visible) {
    if (runtime.visible === visible) return;
    runtime.visible = visible;
    clearInterval(runtime.timer);
    runtime.timer = null;
    if (!visible) return;
    tick();
    runtime.timer = setInterval(tick, TICK_MS);
}

export const __test = { runtime, render };
