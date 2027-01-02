// settings-store.js: the only module that saves and reads settings.
//
// `settings` has the methods of a Storage object, so that code and tests can
// pass either one. localStorage is looked up at each call, because the tests
// replace it. A blocked or full storage never throws here: the page then
// works with its defaults and forgets the changes.
//
// An address can hold a view (view-address.js). If that view differs from the
// saved one, the page starts as a visit: a layer in memory then lies above
// localStorage and holds every key of the view. The other modules read and
// write as always, and the saved view stays as it is.
//
// app.js imports this module first. The old keys are therefore moved, and own
// view or visit is decided, before any other module reads a setting.

import {
    BANDS, PAGE_DEFAULTS, SOURCES, TIME_RANGES, normalizeQth, parseAddress, scheduleAddress, squareOf, viewParts
} from './view-address.js';

const UI_STATE_KEY = 'horst-ui-state';

/**
 * The methods of a Storage object that the page uses.
 * @typedef {{
 *   getItem(key: string): string | null,
 *   setItem(key: string, value: unknown): void,
 *   removeItem(key: string): void
 * }} Settings
 * @typedef {import('./view-address.js').View} View
 */

/** @type {Settings} */
const saved = {
    getItem(key) {
        try { return localStorage.getItem(key); } catch (_) { return null; }
    },
    setItem(key, value) {
        try { localStorage.setItem(key, String(value)); } catch (_) { /* blocked or full */ }
    },
    removeItem(key) {
        try { localStorage.removeItem(key); } catch (_) { /* blocked */ }
    },
};

// A write to one of these keys changes the view, so the address follows it.
const VIEW_KEYS = new Set([
    ...BANDS.map((band) => `enable-${band}`), 'selectedBand', UI_STATE_KEY, 'condDockOpen', 'condHorizon',
    'bandLabTimeRangeMinutes', 'wsprMatrixSources', 'rbnSpotsVisible', 'wsprSpotsVisible', 'homeQth',
    'voacapLayer',
]);

// The layer of a visit: key -> text, or null for a key without a value. Keys
// that it does not hold go to localStorage. null outside a visit.
/** @type {{ keys: Map<string, string | null>, ui: Record<string, unknown> } | null} */
let layer = null;

/** @type {Settings} */
export const settings = {
    getItem(key) {
        if (!layer) return saved.getItem(key);
        if (key === UI_STATE_KEY) return JSON.stringify({ ...savedUi(), ...layer.ui });
        return layer.keys.get(key) ?? (layer.keys.has(key) ? null : saved.getItem(key));
    },
    setItem(key, value) {
        if (!layer) saved.setItem(key, value);
        else if (key === UI_STATE_KEY) splitUi(value);
        else if (layer.keys.has(key)) layer.keys.set(key, String(value));
        else saved.setItem(key, value);
        if (VIEW_KEYS.has(key)) scheduleAddress();
    },
    removeItem(key) {
        if (layer?.keys.has(key)) layer.keys.set(key, null);
        else saved.removeItem(key);
    },
};

// The Svelte bundle is built separately and would get its own copy of this
// module from an import. It reads the store from here (src/settings.js).
Object.assign(window, { __horstSettings: settings });

// --- Old keys --------------------------------------------------------------------

/**
 * @param {string | null} text
 * @returns {Record<string, any>}
 */
function parseObject(text) {
    try {
        const value = JSON.parse(text || 'null');
        return value && typeof value === 'object' && !Array.isArray(value) ? value : {};
    } catch (_) {
        return {};
    }
}

// Enable flags of the three panels that the Conditions dock replaced.
const OLD_PANEL_KEYS = ['bandLabEnabled', 'wsprMatrixEnabled', 'almanacEnabled'];
// Placement of the old floating / docked panels; dead now.
const OLD_LAYOUT_KEYS = ['wsprMatrixPos', 'almanacPos', 'bandLabWindowSize'];

// From the three per-panel enable flags to condDockOpen / condHorizon: open if
// any panel was on; Typical only when it was the only one.
export function migrateLegacyState(storage = saved) {
    if (storage.getItem('condDockOpen') === null) {
        /** @param {string} k */
        const on = (k) => storage.getItem(k) === 'true';
        const now = on('bandLabEnabled') || on('wsprMatrixEnabled');
        const usual = on('almanacEnabled');
        if (now || usual) {
            storage.setItem('condDockOpen', 'true');
            storage.setItem('condHorizon', now ? 'now' : 'usual');
        }
    }
    for (const k of [...OLD_PANEL_KEYS, ...OLD_LAYOUT_KEYS]) storage.removeItem(k);
}

function moveOldKeys() {
    // The place was called 'target' once.
    const target = saved.getItem('target');
    if (target !== null) {
        if (!saved.getItem('qth')?.trim()) saved.setItem('qth', target.trim().toUpperCase());
        saved.removeItem('target');
    }
    const dk3jx = saved.getItem('dk3jxModeEnabled');
    if (dk3jx !== null) {
        if (saved.getItem('dk3jfModeEnabled') === null) saved.setItem('dk3jfModeEnabled', dk3jx);
        saved.removeItem('dk3jxModeEnabled');
    }
    // This key won over horst-ui-state at every start, so a later change of
    // the switch never stayed.
    const surroundings = saved.getItem('surroundings');
    if (surroundings !== null) {
        const ui = parseObject(saved.getItem(UI_STATE_KEY));
        saved.setItem(UI_STATE_KEY, JSON.stringify({ ...ui, surroundings: surroundings === 'true' }));
        saved.removeItem('surroundings');
    }
    migrateLegacyState();
}

moveOldKeys();

// --- The saved view ----------------------------------------------------------------

// The fields of horst-ui-state that belong to the view. The page writes the
// whole value at every start, together with fields that do not (map style).
const UI_VIEW_FIELDS = ['qth', 'minutes', 'minSnr', 'ssbMinDb', 'cwMinDb', 'surroundings'];

const savedUi = () => parseObject(saved.getItem(UI_STATE_KEY));

// Save the other fields of horst-ui-state with the saved view fields, and keep
// the view fields of the visit in the layer.
/** @param {unknown} text */
function splitUi(text) {
    if (!layer) return;
    const next = parseObject(String(text));
    const kept = savedUi();
    for (const field of UI_VIEW_FIELDS) {
        if (field in next) layer.ui[field] = next[field];
        if (field in kept) next[field] = kept[field];
        else delete next[field];
    }
    saved.setItem(UI_STATE_KEY, JSON.stringify(next));
}

/**
 * @param {any} value
 * @param {number} min
 * @param {number} max
 * @param {number} standard
 */
const inLimits = (value, min, max, standard) => {
    const n = value === null || value === undefined || value === '' ? NaN : Number(value);
    return Number.isInteger(n) && n >= min && n <= max ? n : standard;
};
/** @param {string} key */
const savedPlace = (key) => String(saved.getItem(key) || '').trim().toUpperCase();

/**
 * The square of a place. For a callsign, only the square that the page saved
 * with it: placeSquares is an object from callsign to square.
 * @param {string} place
 */
function squareOfPlace(place) {
    return squareOf(place) || squareOf(parseObject(saved.getItem('placeSquares'))[place]);
}

/**
 * The square that the page saved with a callsign, '' if there is none.
 * @param {string} call
 */
export function savedSquare(call) {
    return squareOf(parseObject(settings.getItem('placeSquares'))[call]);
}

/**
 * Save the squares of callsigns, and forget those of all other calls than the
 * present place and home.
 * @param {Record<string, string>} squares
 * @param {string} place  the place of the live data; the saved one can be half-typed
 */
export function saveSquares(squares, place) {
    const text = settings.getItem('placeSquares');
    const next = squaresOf({ ...parseObject(text), ...squares }, [place, settings.getItem('qth'), settings.getItem('homeQth')]);
    if (next !== (text ?? '{}')) settings.setItem('placeSquares', next);
}

/**
 * @param {Record<string, unknown>} squares
 * @param {(string | null)[]} places
 */
function squaresOf(squares, places) {
    const calls = places.map((p) => String(p || '').trim().toUpperCase());
    return JSON.stringify(Object.fromEntries(Object.entries(squares).filter(([call]) => calls.includes(call))));
}

/**
 * @param {unknown} range
 * @param {unknown} minutes
 */
function timeRangeFrom(range, minutes) {
    return [Number(range), Number(minutes)].find((n) => TIME_RANGES.includes(n)) ?? PAGE_DEFAULTS.range;
}

// The first time range of the Conditions panel: the chosen one, else the spot
// age if the panel offers it.
export function initialTimeRange() {
    const ui = parseObject(settings.getItem(UI_STATE_KEY));
    return timeRangeFrom(settings.getItem('bandLabTimeRangeMinutes'), ui.minutes);
}

/**
 * The view that the page shows from the saved keys, with its own defaults for
 * the missing ones.
 * @returns {View}
 */
function savedView() {
    const ui = savedUi();
    /**
     * @param {string} key
     * @param {boolean} standard
     */
    const is = (key, standard) => (saved.getItem(key) === null ? standard : saved.getItem(key) === 'true');
    const bands = BANDS
        .filter((band) => is(`enable-${band}`, PAGE_DEFAULTS.bands.includes(band)))
        // The page unticks 2m at every start without DK3JF mode.
        .filter((band) => band !== '2m' || is('dk3jfModeEnabled', false));
    const mode = ['none', 'ssb', 'cw'].includes(ui.minSnr) ? ui.minSnr : PAGE_DEFAULTS.snr.mode;
    const horizon = saved.getItem('condHorizon');
    const openPanel = horizon === 'usual' ? 'typical' : ['home', 'forecast'].includes(horizon || '') ? String(horizon) : 'now';
    const sources = saved.getItem('wsprMatrixSources');
    return {
        qth: squareOfPlace(savedPlace('qth')),
        bands,
        solo: saved.getItem('selectedBand') || '',
        age: inLimits(ui.minutes, 1, 60, PAGE_DEFAULTS.age),
        snr: { mode, db: mode === 'cw' ? inLimits(ui.cwMinDb, -30, 10, -15) : inLimits(ui.ssbMinDb, -30, 10, 0) },
        adj: ui.surroundings === true,
        panel: is('condDockOpen', false) ? openPanel : 'closed',
        range: timeRangeFrom(saved.getItem('bandLabTimeRangeMinutes'), ui.minutes),
        src: sources ? SOURCES.filter((s) => sources.split(',').some((t) => t.trim() === s)) : PAGE_DEFAULTS.src,
        filter: null,
        detail: null,
        home: squareOfPlace(savedPlace('homeQth')),
        at: null,
        voacap: saved.getItem('voacapLayer'),
        rbn: is('rbnSpotsVisible', PAGE_DEFAULTS.rbn),
        wspr: is('wsprSpotsVisible', PAGE_DEFAULTS.wspr),
    };
}

/**
 * Whether the address shows the saved view. An opened detail and a selected
 * time are no settings, and home counts only if the address has one.
 * @param {View} view
 */
function isSavedView(view) {
    const mine = savedView();
    if (!view.home) mine.home = '';
    const wanted = viewParts({ ...view, filter: null, detail: null, at: null });
    return Object.entries(viewParts(mine)).every(([part, value]) => value === wanted[part]);
}

// --- Own view or visit ---------------------------------------------------------------

/** @param {View} view */
function startLayer(view) {
    /** @type {Map<string, string | null>} */
    const keys = new Map();
    /** @param {string} key */
    const keep = (key) => keys.set(key, saved.getItem(key));

    // The saved place says more than its square (a callsign, JO32KB).
    const place = savedPlace('qth');
    const qth = squareOfPlace(place) === view.qth ? place : view.qth;
    keys.set('qth', qth);
    keep('placeSquares');

    for (const band of BANDS) keys.set(`enable-${band}`, String(view.bands.includes(band)));
    keys.set('selectedBand', view.solo || 'all');
    if (view.bands.includes('2m')) keys.set('dk3jfModeEnabled', 'true');
    else keep('dk3jfModeEnabled');

    keys.set('minutes', String(view.age));
    // The limit of the other signal mode keeps its saved value.
    /** @type {Record<string, unknown>} */
    const ui = { ...savedUi(), qth, minutes: view.age, minSnr: view.snr.mode, surroundings: view.adj };
    if (view.snr.mode !== 'none') ui[`${view.snr.mode}MinDb`] = view.snr.db;

    keys.set('condDockOpen', String(view.panel !== 'closed'));
    if (view.panel === 'closed') keep('condHorizon');
    else keys.set('condHorizon', view.panel === 'typical' ? 'usual' : view.panel);
    keys.set('bandLabTimeRangeMinutes', String(view.range));
    keys.set('wsprMatrixSources', view.src.join(','));
    keys.set('voacapLayer', view.voacap || 'off');
    keys.set('rbnSpotsVisible', String(view.rbn));
    keys.set('wsprSpotsVisible', String(view.wspr));

    const home = savedPlace('homeQth');
    keys.set('homeQth', view.home && squareOfPlace(home) === view.home ? home : view.home);

    // The map starts at the linked square with the saved zoom. Moving it stays
    // in the layer.
    keys.set('mapCenter', JSON.stringify(squareCenter(view.qth)));
    for (const key of ['mapZoom', 'azimuthZoom', 'azimuthHorizonKm']) keep(key);

    // Horst-Kevin starts without a memory, and the help stays closed.
    keys.set('hk:calls', null);
    keys.set('hk:grudges', null);
    keys.set('infoShown', 'true');

    layer = { keys, ui: Object.fromEntries(UI_VIEW_FIELDS.filter((f) => f in ui).map((f) => [f, ui[f]])) };
}

/** @param {string} square */
export function squareCenter(square) {
    const [lngField, latField, lng, lat] = square;
    /** @param {string} letter */
    const field = (letter) => letter.charCodeAt(0) - 65;
    return [field(latField) * 10 + Number(lat) - 90 + 0.5, field(lngField) * 20 + Number(lng) * 2 - 180 + 1];
}

// The marker of an own tab. The browser keeps history.state for a reload and a
// restart, and a link that opens in the same tab does not get it.
const OWN_VIEW = 'own';

export function markOwnTab() {
    try {
        window.history.replaceState({ ...window.history.state, view: OWN_VIEW }, '');
    } catch (_) { /* without the marker, the next start compares again */ }
}

// Whether the person has an own view to go back to. Each start saves several
// settings, so only a saved place shows it.
export const hasOwnView = () => normalizeQth(savedPlace('qth')) !== '';

// 2m shows only in DK3JF mode, so a kept view with 2m needs the mode.
export const keepTurnsOnDk3jf = () => Boolean(layer) && settings.getItem('enable-2m') === 'true'
    && saved.getItem('dk3jfModeEnabled') !== 'true';

/**
 * "Keep this view": the view of the visit becomes the saved one. The map
 * section and Horst-Kevin's memory of the visit are not saved. The page must
 * load again after this. Returns false if the browser did not save everything
 * (blocked or full); the saved settings are then as before.
 * @param {{ place: string, withHome: boolean }} view  the place of the live
 *   data, and whether the address has a home
 */
export function keepVisit({ place, withHome }) {
    if (!layer) return false;
    const { keys, ui } = layer;
    /** @type {Map<string, string | null>} */
    const before = new Map();
    /**
     * @param {string} key
     * @param {string | null} value
     */
    const write = (key, value) => {
        if (!before.has(key)) before.set(key, saved.getItem(key));
        if (value === null) saved.removeItem(key);
        else saved.setItem(key, value);
        return saved.getItem(key) === value;
    };
    const squares = { ...parseObject(saved.getItem('placeSquares')), ...parseObject(settings.getItem('placeSquares')) };

    // The saved place stays if the square of the view contains it. Another
    // callsign in the same square is a new place.
    const mine = savedPlace('qth');
    const stays = mine !== '' && squareOf(place) !== '' && squareOf(place) === squareOfPlace(mine);
    const qth = stays ? mine : place;
    let done = qth === mine || write('qth', qth);

    const closed = keys.get('condDockOpen') === 'false';
    const kept = [...VIEW_KEYS, 'minutes'].filter((key) => key !== UI_STATE_KEY
        && (key !== 'homeQth' || withHome) && (key !== 'condHorizon' || !closed));
    for (const key of kept) done = write(key, keys.get(key) ?? null) && done;
    if (keepTurnsOnDk3jf()) done = write('dk3jfModeEnabled', 'true') && done;

    const next = savedUi();
    for (const field of UI_VIEW_FIELDS) {
        const inactiveLimit = field.endsWith('MinDb') && field !== `${ui.minSnr}MinDb`;
        if (field in ui && !inactiveLimit) next[field] = ui[field];
    }
    done = write(UI_STATE_KEY, JSON.stringify({ ...next, qth })) && done;
    done = write('placeSquares', squaresOf(squares, [qth, saved.getItem('homeQth')])) && done;
    if (done) return true;

    // Remove the new keys first, so that the old values fit again.
    for (const [key, value] of before) if (value === null) saved.removeItem(key);
    for (const [key, value] of before) if (value !== null) saved.setItem(key, value);
    return false;
}

function decideStart() {
    const { square, view } = parseAddress(window.location.search);
    const marked = window.history.state?.view === OWN_VIEW;
    const visit = view !== null && !marked && !isSavedView(view);
    if (visit) {
        startLayer(view);
    } else {
        markOwnTab();
    }
    return {
        // The view comes from a link and differs from the saved one.
        visit,
        // The address has a qth that is no square: a note must say so.
        unreadable: square === 'invalid',
        // The parts of the address; null without a valid square. An own view
        // takes only filter, detail and at from it.
        view,
        // Addresses with only the RBN and WSPR switches are older than views.
        switchesFromAddress: square === 'absent' && !marked,
    };
}

export const pageStart = decideStart();
