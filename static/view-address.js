// view-address.js: the page address as a description of the view.
//
// The format is public: people keep and share these addresses, so version 1
// must stay readable. All values use only letters, digits, ".", "-" and "_",
// which URLSearchParams does not encode. docs/plans/2026-12-26-1016-feat-view-links-plan.md
// has the table of all parts.
//
// The module imports nothing and touches no DOM except the address itself, so
// every other module can use it.

/**
 * @typedef {{ band: string, region: string }} Path
 * @typedef {{ mode: string, db?: number }} Snr  db is absent in the mode "none"
 * @typedef {{
 *   bands: string[], age: number, snr: Snr, adj: boolean, panel: string,
 *   range: number, src: string[], rbn: boolean, wspr: boolean
 * }} Standard
 * @typedef {Standard & {
 *   qth: string, solo: string, filter: Path | null, detail: Path | null,
 *   home: string | null, at: number | null, voacap?: string | null
 * }} View  at is the number of a UTC half hour, 0 to 47
 * @typedef {Record<string, string | null>} Parts
 */

// Bands in the order of the band rail, regions in the order of WSPR_REGIONS
// (utils.js). test/view-address.test.js compares both.
export const BANDS = ['160m', '80m', '60m', '40m', '30m', '20m', '17m', '15m', '12m', '10m', '6m', '4m', '2m'];
export const REGIONS = ['EU', 'NA', 'SA', 'AF', 'AS', 'JA', 'OC', 'VK', 'KH6', 'CAR', 'AN'];
export const SOURCES = ['wspr', 'pskr', 'rbn'];
// The page keeps this source on.
const BASE_SOURCE = 'pskr';
export const TIME_RANGES = [15, 30, 60];
const PANELS = ['closed', 'now', 'typical', 'home', 'forecast'];
// The VOACAP layer on the map. An address without the part has no layer.
const VOACAP_LAYERS = ['area', 'diff'];
const SLOTS = 48; // half hours of a UTC day

// Values for parts that an address does not contain, for each version. A table
// never changes once it is released: a new default of the page needs a new
// version, so that old links keep their meaning.
/** @type {Record<string, Standard>} */
const STANDARDS = {
    1: {
        bands: ['80m', '40m', '20m', '17m', '15m', '12m', '10m', '6m'],
        age: 15,
        snr: { mode: 'ssb', db: 0 },
        adj: false,
        panel: 'closed',
        range: 15,
        src: SOURCES,
        rbn: true,
        wspr: true,
    },
};
const VERSION = 1;

// The latest table is also what the page itself starts with.
export const PAGE_DEFAULTS = STANDARDS[VERSION];

// --- Places --------------------------------------------------------------------

/**
 * The square of a locator with 4, 6 or 8 characters, '' for any other text.
 * @param {unknown} place
 */
export function squareOf(place) {
    const text = String(place || '').trim().toUpperCase();
    return /^[A-R]{2}[0-9]{2}(?:[A-X]{2}(?:[0-9]{2})?)?$/.test(text) ? text.slice(0, 4) : '';
}

/**
 * Normalize/validate a target (trimmed, upper case): accept Maidenhead
 * squares/subsquares and callsigns (the backend matches sender/receiver
 * callsigns incl. modifiers). A subsquare (JO32WE) is shortened to its square
 * (JO32): spot locators are typically 4-char, so an exact 6-char prefix match
 * would find nothing. Returns '' when the value is neither.
 * Not for addresses: it takes ZZ99 for a callsign.
 * @param {string} rawQth
 */
export function normalizeQth(rawQth) {
    const locatorRe = /^[A-R]{2}[0-9]{2}(?:[A-X]{2})?$/;
    const callsignRe = /^[A-Z0-9]{3,}(?:\/[A-Z0-9]+)*$/;
    if (locatorRe.test(rawQth)) return rawQth.slice(0, 4);
    if (!callsignRe.test(rawQth) || !/[0-9]/.test(rawQth) || !/[A-Z]/.test(rawQth)) return '';
    return rawQth;
}

// --- Reading ---------------------------------------------------------------------

/** @typedef {string | null} Text  one value of the query, null if it is missing */

/** @param {Text} text */
function readSquare(text) {
    return text && /^[A-R]{2}[0-9]{2}$/i.test(text) ? text.toUpperCase() : '';
}

/**
 * @param {Text} text
 * @param {number} min
 * @param {number} max
 */
function readNumber(text, min, max) {
    if (!/^-?[0-9]{1,2}$/.test(text || '')) return null;
    const n = Number(text) || 0; // "-0" is 0
    return n >= min && n <= max ? n : null;
}

/**
 * The known names of a list with dots, in the order of `known`; null if none is left.
 * @param {Text} text
 * @param {string[]} known
 */
function readNames(text, known) {
    const names = (text || '').split('.');
    const out = known.filter((name) => names.includes(name));
    return out.length ? out : null;
}

/**
 * @param {Text} text
 * @returns {Snr | null}
 */
function readSnr(text) {
    if (text === 'none') return { mode: 'none' };
    const m = /^(ssb|cw)(.+)$/.exec(text || '');
    if (!m) return null;
    const db = readNumber(m[2], -30, 10);
    return db === null ? null : { mode: m[1], db };
}

/** @param {Text} text */
function readPath(text) {
    const [band, region, ...rest] = (text || '').split('.');
    return BANDS.includes(band) && REGIONS.includes(region) && !rest.length ? { band, region } : null;
}

/**
 * "1430" -> 29, the number of the UTC half hour.
 * @param {Text} text
 */
function readSlot(text) {
    const m = /^([01][0-9]|2[0-3])([03])0$/.exec(text || '');
    return m ? Number(m[1]) * 2 + (m[2] === '3' ? 1 : 0) : null;
}

/** @param {Text} text */
export function readSwitch(text) {
    if (text === 'true' || text === '1') return true;
    if (text === 'false' || text === '0') return false;
    return null;
}

/**
 * Read the query of an address.
 *
 * square says how it starts: 'absent' (no qth: no view), 'invalid' or 'valid'.
 * view is null unless the square is valid. Parts that are missing or not
 * readable have the standard value of the version; filter, detail, home, at
 * and voacap are then null, and solo is ''.
 * @param {string} search
 * @returns {{ square: 'absent' | 'invalid' | 'valid', view: View | null }}
 */
export function parseAddress(search) {
    const p = new URLSearchParams(search || '');
    if (!p.has('qth')) return { square: 'absent', view: null };
    const qth = readSquare(p.get('qth'));
    if (!qth) return { square: 'invalid', view: null };

    const version = p.get('v') || '';
    const standard = Object.keys(STANDARDS).includes(version) ? STANDARDS[version] : PAGE_DEFAULTS;
    const bands = p.get('bands') === 'none' ? [] : readNames(p.get('bands'), BANDS) ?? [...standard.bands];
    const src = readNames(p.get('src'), SOURCES) ?? standard.src;
    const panel = PANELS.find((name) => name === p.get('panel')) ?? standard.panel;
    const range = readNumber(p.get('range'), 0, 60);
    return {
        square: 'valid',
        view: {
            qth,
            bands,
            solo: bands.find((band) => band === p.get('solo')) ?? '',
            age: readNumber(p.get('age'), 1, 60) ?? standard.age,
            snr: readSnr(p.get('snr')) ?? { ...standard.snr },
            adj: p.get('adj') === '1' ? true : p.get('adj') === '0' ? false : standard.adj,
            panel,
            range: TIME_RANGES.find((minutes) => minutes === range) ?? standard.range,
            src: SOURCES.filter((s) => s === BASE_SOURCE || src.includes(s)),
            filter: readPath(p.get('filter')),
            detail: ['typical', 'home', 'forecast'].includes(panel) ? readPath(p.get('detail')) : null,
            home: panel === 'home' ? readSquare(p.get('home')) || null : null,
            // Without an open Forecast panel, nothing on the page shows the hour.
            at: panel === 'home' || panel === 'forecast' ? readSlot(p.get('at')) : null,
            voacap: VOACAP_LAYERS.find((name) => name === p.get('voacap')) ?? null,
            rbn: readSwitch(p.get('include_rbn')) ?? standard.rbn,
            wspr: readSwitch(p.get('include_wspr')) ?? standard.wspr,
        },
    };
}

// --- Writing ---------------------------------------------------------------------

/** @param {Path | null} path */
const pathText = (path) => (path ? `${path.band}.${path.region}` : null);
/** @param {number | null} slot */
const slotText = (slot) => (slot !== null && slot >= 0 && slot < SLOTS
    ? `${String(Math.floor(slot / 2)).padStart(2, '0')}${slot % 2 ? '30' : '00'}`
    : null);

/**
 * The address parts of a view, in the order of the address; null for a part
 * that does not apply. Places are cut to their square here, whatever the
 * caller passes. A view without a square gives only the two switches, so that
 * the rest leaves the address.
 * @param {View} view
 * @returns {Parts}
 */
export function viewParts(view) {
    const qth = squareOf(view.qth) || null;
    /** @param {string | null} value */
    const on = (value) => (qth ? value : null);
    const home = view.panel === 'home';
    return {
        v: on(String(VERSION)),
        qth,
        bands: on(BANDS.filter((b) => view.bands.includes(b)).join('.') || 'none'),
        solo: on(view.bands.includes(view.solo) ? view.solo : null),
        age: on(String(view.age)),
        snr: on(view.snr.mode === 'none' ? 'none' : `${view.snr.mode}${view.snr.db}`),
        adj: on(view.adj ? '1' : '0'),
        panel: on(view.panel),
        range: on(String(view.range)),
        src: on(SOURCES.filter((s) => s === BASE_SOURCE || view.src.includes(s)).join('.')),
        filter: on(pathText(view.filter)),
        detail: on(home || view.panel === 'typical' || view.panel === 'forecast' ? pathText(view.detail) : null),
        home: on(home ? squareOf(view.home) || null : null),
        at: on(home || view.panel === 'forecast' ? slotText(view.at) : null),
        voacap: on(VOACAP_LAYERS.find((name) => name === view.voacap) ?? null),
        include_rbn: String(Boolean(view.rbn)),
        include_wspr: String(Boolean(view.wspr)),
    };
}

// All parts of a view, in the order of the address.
export const VIEW_PARTS = ['v', 'qth', 'bands', 'solo', 'age', 'snr', 'adj', 'panel', 'range', 'src', 'filter', 'detail', 'home', 'at', 'voacap', 'include_rbn', 'include_wspr'];

/**
 * The only writer of the page address. `parts` maps names to values; null
 * removes a part. Everything else stays: the path, unknown parts and
 * history.state, which holds the marker of an own tab (settings-store.js). It
 * adds no step to the browser history. Returns whether the address changed.
 * @param {Parts} parts
 */
export function updateAddress(parts) {
    const url = new URL(window.location.href);
    const params = new URLSearchParams(url.search);
    const changed = Object.entries(parts).filter(([name, value]) => params.get(name) !== value);
    if (!changed.length) return false;
    for (const [name, value] of changed) {
        if (value === null) params.delete(name);
        else params.set(name, value);
    }
    /** @type {string[][]} */
    const all = [];
    params.forEach((value, name) => all.push([name, value]));
    /** @param {string[]} entry */
    const rank = ([name]) => (VIEW_PARTS.includes(name) ? VIEW_PARTS.indexOf(name) : VIEW_PARTS.length);
    url.search = new URLSearchParams(all.sort((a, b) => rank(a) - rank(b))).toString();
    window.history.replaceState(window.history.state, '', url.toString());
    return true;
}

// Browsers limit the calls of replaceState, and a slider reports every step.
const ADDRESS_DELAY_MS = 300;
/** @type {(() => Parts | null) | null} */
let partsSource = null;
/** @type {ReturnType<typeof setTimeout> | undefined} */
let addressTimer;

/**
 * The function that gives the parts of the present view (viewParts), or null
 * to leave the address as it is.
 * @param {(() => Parts | null) | null} source
 */
export function setAddressSource(source) {
    partsSource = source;
}

// Call this after each change of the view. The last change within the delay counts.
export function scheduleAddress() {
    clearTimeout(addressTimer);
    addressTimer = setTimeout(() => {
        const parts = partsSource?.();
        if (!parts) return;
        try { updateAddress(parts); } catch (_) { /* replaceState quota */ }
    }, ADDRESS_DELAY_MS);
}
