// view-link.js: the address follows the view, and the line about a link.
//
// view-address.js knows the format and settings-store.js decides at the start
// between own view and visit. This module collects the present view from the
// controls and the panels, and shows the visit line. It does not read the view
// from the saved settings, because another tab can change them.

import { state } from './state.js';
import { getEnabledBands, getMinSnrMode, getSelectedBand } from './utils.js';
import { getBandLabLookbackMinutes } from './band-lab.js';
import { matrixSources, setDrillDown } from './wspr-matrix.js';
import { linkDetail, shownDetail } from './almanac.js';
import { linkHomeCompare, shownHomeCompare } from './home-compare-view.js';
import { forecastMode } from './forecast.js';
import { linkForecast, shownForecast } from './forecast-view.js';
import { dockPanel } from './cond-dock.js';
import { NO_REPLAY } from './timeline.js';
import {
    PAGE_DEFAULTS, VIEW_PARTS, parseAddress, scheduleAddress, setAddressSource, squareOf, updateAddress, viewParts
} from './view-address.js';
import {
    hasOwnView, keepTurnsOnDk3jf, keepVisit, markOwnTab, pageStart, saveSquares, savedSquare, settings
} from './settings-store.js';

const el = (id) => document.getElementById(id);

// --- Squares of callsigns --------------------------------------------------------

const squares = new Map(); // callsign -> square
const answered = new Set(); // callsigns that the server answered for, or failed to
let shownHome = '';

const placeSquare = (place) => squareOf(place) || squares.get(place) || '';

// Use the saved square of a callsign at once, and ask the server for the
// present one. No answer and an unknown square keep the saved one.
async function learnSquare(place) {
    if (!place || squareOf(place)) return;
    if (!squares.has(place) && savedSquare(place)) squares.set(place, savedSquare(place));
    let square = '';
    try {
        const resp = await fetch(`/api/call_square?call=${encodeURIComponent(place)}`, { cache: 'no-store' });
        if (resp.ok) square = squareOf((await resp.json()).square);
    } catch (_) { /* like an unknown square */ }
    answered.add(place);
    if (square) {
        squares.set(place, square);
        // Not for a place that the person left while the request ran.
        if (place === state.streamQth || place === shownHome) saveSquares({ [place]: square }, state.streamQth);
    }
    showPlaceNote();
    scheduleAddress();
}

function showPlaceNote() {
    const note = el('qth-note');
    const place = state.streamQth;
    const unknown = Boolean(place) && !placeSquare(place) && answered.has(place);
    const text = unknown
        ? 'The square of this callsign is not known, so the page address does not contain this view. Enter a locator to get a link.'
        : '';
    if (note && note.textContent !== text) note.textContent = text;
}

// The live data start for state.streamQth.
export function placeStarted() {
    saveSquares({}, state.streamQth);
    void learnSquare(state.streamQth);
    showPlaceNote();
    scheduleAddress();
}

// --- The present view --------------------------------------------------------------

function numberIn(id, fallback) {
    const n = parseInt(el(id)?.value ?? '', 10);
    return Number.isFinite(n) ? n : fallback;
}

function presentSnr() {
    const mode = getMinSnrMode();
    if (mode === 'none') return { mode };
    return { mode, db: mode === 'cw' ? numberIn('cw-min-db', -15) : numberIn('ssb-min-db', 0) };
}

function presentParts() {
    showKeepHint();
    // Before the first start, the page does not show the view yet. The text in
    // the place field never counts.
    if (!state.streamQth) return null;

    const panel = dockPanel();
    const compare = panel === 'home' ? shownHomeCompare() : null;
    const forecast = panel === 'forecast' ? shownForecast() : null;
    const home = compare?.home || '';
    if (home !== shownHome) {
        shownHome = home;
        void learnSquare(home);
    }
    const band = getSelectedBand();
    return viewParts({
        qth: placeSquare(state.streamQth),
        bands: [...getEnabledBands()],
        solo: band === 'all' ? '' : band,
        age: numberIn('minutes', PAGE_DEFAULTS.age),
        snr: presentSnr(),
        adj: el('surroundings')?.checked === true,
        panel,
        range: getBandLabLookbackMinutes(),
        src: matrixSources(),
        filter: state.drillDownBand ? { band: state.drillDownBand, region: state.drillDownRegion } : null,
        detail: panel === 'typical' ? shownDetail() : (forecast ?? compare)?.detail ?? null,
        home: placeSquare(home),
        at: (forecast ?? compare)?.at ?? null,
        voacap: forecastMode(),
        rbn: el('show-rbn-spots')?.checked !== false,
        wspr: el('show-wspr-spots')?.checked !== false,
    });
}

// Open the details and the time of the address. They are no settings, so the
// panels do not find them in the store. In an own tab, the saved panel can be
// another one than that of the address.
export function openLinkedDetails() {
    const { view } = pageStart;
    if (!view) return;
    if (view.filter) setDrillDown(view.filter.band, view.filter.region);
    const panel = dockPanel();
    if (panel !== view.panel) return;
    if (panel === 'typical' && view.detail) linkDetail(view.detail);
    if (panel === 'home') linkHomeCompare(view);
    if (panel === 'forecast') linkForecast(view);
}

// --- The visit line ------------------------------------------------------------------

const without = (parts) => Object.fromEntries(parts.map((name) => [name, null]));

function showKeepHint() {
    const keep = el('visit-keep');
    if (keep) keep.title = keepTurnsOnDk3jf() ? 'Saves this view as your own. This also turns on DK3JF mode, because the view contains 2m.' : 'Saves this view as your own';
}

// The fixed panels leave the line free, also when it wraps on a phone.
function measureLine() {
    document.body.style.setProperty('--visit-line-height', `${el('visit-line')?.offsetHeight || 0}px`);
}

function showLine(text, buttons) {
    const line = el('visit-line');
    if (!line) return;
    for (const id of buttons) el(id).hidden = false;
    line.hidden = false;
    el('visit-text').textContent = text;
    measureLine();
    window.addEventListener('resize', measureLine);
}

function closeLine() {
    el('visit-line').hidden = true;
    measureLine();
    // The map and the open panels fit themselves to the new size.
    window.dispatchEvent(new Event('resize'));
}

// Returns false if the browser did not save the view. The visit then goes on:
// a page load with the own marker would ignore the view in the address.
function keepView() {
    // The last change can still wait for its delay.
    const parts = presentParts();
    if (parts) updateAddress(parts);
    const done = keepVisit({
        place: state.streamQth || settings.getItem('qth') || '',
        withHome: Boolean(parseAddress(window.location.search).view?.home),
    });
    if (!done) {
        showLine('This view comes from a link. The browser could not save it as your own view.', []);
        return false;
    }
    setAddressSource(null);
    markOwnTab();
    return true;
}

function backToOwnView() {
    setAddressSource(null);
    markOwnTab();
    updateAddress({ ...without(VIEW_PARTS), ...NO_REPLAY });
}

// load is replaced in tests. "Keep" and "Back" end with one page load, so that
// every module reads the saved settings again.
export function initViewLink({ load = () => window.location.reload() } = {}) {
    setAddressSource(presentParts);
    if (pageStart.visit) {
        el('visit-keep')?.addEventListener('click', () => { if (keepView()) load(); });
        el('visit-back')?.addEventListener('click', () => { backToOwnView(); load(); });
        showKeepHint();
        showLine('This view comes from a link.', hasOwnView() ? ['visit-keep', 'visit-back'] : ['visit-keep']);
    } else if (pageStart.unreadable) {
        try { updateAddress(without(VIEW_PARTS)); } catch (_) { /* replaceState quota */ }
        el('visit-close')?.addEventListener('click', closeLine);
        showLine('This link is not readable. The page shows your own settings.', ['visit-close']);
    }
}
