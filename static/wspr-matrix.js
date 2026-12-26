import { state, panelQth, STREAM_QTH_EVENT } from './state.js';
import { WSPR_REGIONS, bandColors, getEnabledBands, getMinSnrMode } from './utils.js';
import { escapeHtml } from './ui-helpers.js';
import {
    LOOKS, payloadHas, stripAxisHtml, stripRowHtml, layoutStripLabels,
    dayStripSvg, sparklineSvg, lookLegendHtml, heatCss,
    REASON_WORDS, reasonSvg, reasonLineHtml,
} from './wspr-matrix-looks.js';

// wspr-matrix.js — the unified Propagation panel: band × region propagation-
// intelligence matrix over ALL ingest sources (WSPR, PSKReporter FT8/FT4,
// RBN). Polls /api/prop_intel/v2 (the multi-source contract;
// v1 stays frozen for the horstapp widgets). Every look shows a path against
// its normal for this hour, not its raw count (wspr-matrix-looks.js, chip
// row): dot strip (default), day strip, sparkline. They replaced the viridis /
// inferno heatmaps (docs/ideation/2026-10-05-now-matrix-ten-more-ways.html)
// and ask the backend for silent cells, day curves and the trend (silent=1,
// normal_day=1, trend=1).
// The SSB/CW open floors follow the global "Min SNR" control: the panel
// passes ssb_min_db/cw_min_db from #ssb-min-db/#cw-min-db so a stricter
// min-SNR raises the open thresholds here too (backend v2 overrides).
// From-here-only by design: cells are paths with the operator's QTH at one
// end — an unfiltered global window is noise (never re-add one).
//
// Fetch discipline adopted from the removed prop-matrix.js: 30s poll with
// visibility gating, 15s cache TTL, AbortController in-flight dedup, QTH-
// change listener. Clicking a cell drills the grid-square plot down to that
// band × region (state.drillDownBand/Region + #drill-down-clear).
//
// Keyboard: the table is an ARIA grid with a roving tabindex. Exactly one data
// cell is in the tab order (the drill-down cell, else the first data cell);
// arrow keys move between data cells (empty cells are skipped and inert),
// Home/End jump within the row (with Ctrl: within the grid), Enter/Space
// toggle the drill-down like a click. Re-renders put focus back on the same
// band × region cell when it was inside the panel.
//
// An empty cell with a reason (cell_reasons: closed, nobody there) is part of
// this grid too, but Enter/Space or a tap open its sentence in the detail region
// below the table and leave the map filter alone. With row extras the band names
// are buttons that open the row details in the same region. They have one tab
// stop of their own, and the Up/Down keys move between them.

const PANEL_ID = 'wspr-matrix-window';
const BODY_ID = 'wspr-matrix-body';
const CHIPS_ID = 'wspr-matrix-chips';
const DETAIL_ID = 'wspr-matrix-detail';
// What the arrow keys can reach besides the band buttons.
const GRID_CELL = '.wspr-matrix-cell, .wspr-reason-cell';
const SOURCES_KEY = 'wsprMatrixSources';
const STYLE_KEY = 'wsprMatrixStyle';
// Heat chip: colour the cells by reports now (wspr-matrix-looks.js heatCss).
const HEAT_KEY = 'wsprMatrixHeat';
// Legacy localStorage key from the removed from-here/unfiltered toggle —
// the matrix is from-here-only now; clean up the stale pref once.
const LEGACY_FROM_HERE_KEY = 'wsprMatrixFromHere';
// Legacy key from the deleted prop-matrix.js panel — merged away.
const LEGACY_PROP_MATRIX_KEY = 'propMatrixEnabled';

const POLL_INTERVAL_MS = 30_000;
const CACHE_TTL_MS = 15_000;

const BAND_ORDER = ['160m', '80m', '60m', '40m', '30m', '20m', '17m', '15m', '12m', '10m', '6m', '4m', '2m'];

// Selectable sources, canonical order (matches the backend's parseSources
// contract). Public chip label → API source name.
const SOURCES = [
    { key: 'wspr', label: 'WSPR', title: 'WSPR beacon reports' },
    { key: 'pskr', label: 'PSKR', title: 'PSKReporter FT8 and FT4 reports' },
    { key: 'rbn', label: 'RBN', title: 'Reverse Beacon Network CW and RTTY spots' },
];
const SOURCE_LABELS = Object.fromEntries(SOURCES.map((s) => [s.key, s.label]));
// Per-source "open" basis (backend v2 open_basis) in the cell tooltip.
const OPEN_BASIS_LABELS = { budget: 'link budget', snr_floor: 'SNR floor' };
const ALL_SOURCES = SOURCES.map((s) => s.key);
// Every source is selected by default. A stored selection is filtered to
// ALL_SOURCES on load, so a stale entry (the removed 'dxcluster') is dropped.
const DEFAULT_SOURCES = [...ALL_SOURCES];
// PSKReporter is always selected: every look compares its reports with the
// area normal, and the other sources have no normal (a WSPR-only selection
// left all three looks empty). WSPR / RBN are optional extras.
const BASE_SOURCE = 'pskr';

// A source list with the base source, in canonical order.
function withBaseSource(list) {
    const out = list.includes(BASE_SOURCE) ? [...list] : [...list, BASE_SOURCE];
    return out.sort((a, b) => ALL_SOURCES.indexOf(a) - ALL_SOURCES.indexOf(b));
}

// The looks (wspr-matrix-looks.js). A stored look that no longer exists
// (viridis / inferno) falls back to the default.
const STYLES = LOOKS;
const ALL_STYLES = STYLES.map((s) => s.key);
const DEFAULT_STYLE = 'dots';
// One retry when the data a look needs was not ready yet (the area normal
// and day curves load in the background on the server).
const DETAIL_RETRY_MS = 6_000;

// Surge strength for the accessible name: z >= 4 or >= 50% source agreement
// is a strong surge.
function surgeStrength(cell) {
    if (!cell.atypical) return 0;
    const multi = (cell.atypical_agreement ?? 0) >= 0.5;
    const z = Number(cell.atypical.z_score) || 0;
    return (z >= 4 || multi) ? 2 : 1;
}

const runtime = {
    hoverRegion: '',
    // What the detail region shows: a band (region '') or an empty cell with a
    // reason. null = closed.
    detail: null,
    detailHtml: '',      // the lines as last written
    enabled: false,
    pollTimer: null,
    abortController: null,
    inFlightKey: '',
    qthListener: null,
    cache: null,         // last /api/prop_intel/v2 payload
    cacheKey: '',
    lastFetchedAt: 0,
    lastQth: '',
    lastRenderKey: '',
    sources: [...DEFAULT_SOURCES],
    style: DEFAULT_STYLE,
    heat: false,
    detailRetryTimer: null,
    detailRetryKey: '',
    stripObserver: null,
    stripWidth: 0,
    // Optional extra per-band columns (see setRowExtras); the Conditions dock
    // uses them to put verdict / count / plot in the same row as the cells.
    rowExtras: null,
};

export function initWsprMatrix() {
    const panel = document.getElementById(PANEL_ID);
    if (!panel) return;

    localStorage.removeItem(LEGACY_FROM_HERE_KEY);
    localStorage.removeItem(LEGACY_PROP_MATRIX_KEY);

    const storedSources = localStorage.getItem(SOURCES_KEY);
    if (storedSources) {
        const parsed = storedSources.split(',').map((s) => s.trim()).filter((s) => ALL_SOURCES.includes(s));
        // Canonical order (matches the backend's parse + the chip row); a
        // selection stored before PSKR was fixed gains it.
        runtime.sources = withBaseSource(parsed);
        if (runtime.sources.join(',') !== storedSources) localStorage.setItem(SOURCES_KEY, runtime.sources.join(','));
    }

    runtime.heat = localStorage.getItem(HEAT_KEY) === '1';

    const storedStyle = localStorage.getItem(STYLE_KEY);
    if (storedStyle && ALL_STYLES.includes(storedStyle)) {
        runtime.style = storedStyle;
    }

    // Re-poll when QTH changes (band-lab.js pattern).
    // The panel follows the stream's qth (panelQth), so re-poll when the
    // stream starts for a new one, not on every edit of the input. Replace,
    // don't stack, on re-init.
    if (runtime.qthListener) window.removeEventListener(STREAM_QTH_EVENT, runtime.qthListener);
    runtime.qthListener = () => {
        if (!runtime.enabled) return;
        if (currentQth() !== runtime.lastQth) {
            invalidateCache();
            pollMatrix(true);
        }
    };
    window.addEventListener(STREAM_QTH_EVENT, runtime.qthListener);

    // Re-poll when the global Min SNR control changes — the panel's SSB/CW
    // open floors are the same filter as everything else on the page.
    const onMinSnrChange = () => {
        if (!runtime.enabled) return;
        invalidateCache();
        pollMatrix(true);
    };
    document.getElementById('min-snr-group')?.addEventListener('change', (e) => {
        if (e.target?.name === 'min-snr') onMinSnrChange();
    });
    // Delegated: the threshold sliders are re-created on every Min SNR mode
    // switch (Svelte), so element-bound listeners would be lost.
    // Replace, don't stack, if init runs again.
    if (runtime.snrThresholdListener) document.removeEventListener('change', runtime.snrThresholdListener);
    runtime.snrThresholdListener = (e) => {
        const id = e.target?.id;
        if (id === 'ssb-min-db' || id === 'cw-min-db') onMinSnrChange();
    };
    document.addEventListener('change', runtime.snrThresholdListener);
}

// Dock entry point: the Conditions dock owns visibility (cond-dock.js).
export function setWsprMatrixVisible(visible) {
    const panel = document.getElementById(PANEL_ID);
    if (!panel) return;
    if (runtime.enabled === visible && (panel.classList.contains('is-hidden') === !visible)) return;
    runtime.enabled = visible;
    panel.classList.toggle('is-hidden', !visible);
    if (visible) {
        startPolling();
    } else {
        stopPolling();
    }
}

function startPolling() {
    stopPolling();
    renderChips();
    pollMatrix(true);
    runtime.pollTimer = setInterval(() => {
        if (document.visibilityState !== 'visible') return;
        pollMatrix(false);
    }, POLL_INTERVAL_MS);
}

function stopPolling() {
    if (runtime.pollTimer) {
        clearInterval(runtime.pollTimer);
        runtime.pollTimer = null;
    }
    if (runtime.abortController) {
        runtime.abortController.abort();
        runtime.abortController = null;
        runtime.inFlightKey = '';
    }
    clearTimeout(runtime.detailRetryTimer);
    runtime.detailRetryTimer = null;
}

function invalidateCache() {
    runtime.cache = null;
    runtime.cacheKey = '';
    runtime.lastFetchedAt = 0;
}

function currentQth() {
    return panelQth();
}

// Toggle a source chip. The base source (PSKR) stays selected.
function toggleSource(key) {
    if (key === BASE_SOURCE || !ALL_SOURCES.includes(key)) return;
    const idx = runtime.sources.indexOf(key);
    if (idx >= 0) runtime.sources.splice(idx, 1);
    else runtime.sources = withBaseSource([...runtime.sources, key]);
    localStorage.setItem(SOURCES_KEY, runtime.sources.join(','));
    renderChips();
    invalidateCache();
    pollMatrix(true);
}

export async function updateWsprMatrix() {
    if (!runtime.enabled) return;
    pollMatrix(false);
}

// Cache key of a matrix payload: qth, sources and the Min SNR state.
// Both thresholds ride in it so toggling none/cw/ssb always re-fetches.
function matrixKey(qth = currentQth()) {
    const minSnrMode = getMinSnrMode();
    const ssbMinDb = document.getElementById('ssb-min-db')?.value || '0';
    const cwMinDb = document.getElementById('cw-min-db')?.value || '-15';
    return `${qth}|15|fh|${runtime.sources.join(',')}|${minSnrMode}|${ssbMinDb}|${cwMinDb}`;
}

async function pollMatrix(force) {
    if (!runtime.enabled) return;
    const qth = currentQth();
    const body = document.getElementById(BODY_ID);
    if (!qth) {
        if (body) {
            body.innerHTML = '<div class="text-muted small">Enter your locator to see propagation.</div>';
            renderDetail(body);
        }
        return;
    }

    // Global Min SNR state: only the active threshold is meaningful, but
    // both ride in the key so toggling none/cw/ssb always re-fetches.
    const minSnrMode = getMinSnrMode();
    const ssbMinDb = document.getElementById('ssb-min-db')?.value || '0';
    const cwMinDb = document.getElementById('cw-min-db')?.value || '-15';

    const now = Date.now();
    const key = matrixKey(qth);
    if (!force && runtime.cache && runtime.cacheKey === key && (now - runtime.lastFetchedAt) < CACHE_TTL_MS) {
        renderMatrix();
        return;
    }

    // pollMatrix(false) runs after every map render: on a busy feed that is
    // more often than the request takes, so aborting an in-flight request for
    // the same key starved the matrix (no response ever landed). Let it
    // finish; abort only for a different key or a forced refresh.
    if (runtime.abortController && !force && runtime.inFlightKey === key) {
        if (runtime.cache) renderMatrix();
        return;
    }
    if (runtime.abortController) runtime.abortController.abort();
    const controller = new AbortController();
    runtime.abortController = controller;
    runtime.inFlightKey = key;

    // From-here-only by design, anchored at the QTH with its surroundings
    // block — same request shape v1 used, now multi-source with the chip
    // selection passed as CSV.
    const params = new URLSearchParams();
    params.set('qth', qth);
    params.set('minutes', '15');
    params.set('surroundings', 'true');
    params.set('from_here', 'true');
    // The server widens a sparse home block (live_area.go) so the matrix has cells.
    params.set('rings', 'auto');
    params.set('sources', runtime.sources.join(','));
    if (minSnrMode === 'ssb') params.set('ssb_min_db', ssbMinDb);
    if (minSnrMode === 'cw') params.set('cw_min_db', cwMinDb);
    // What the looks draw besides the counts: silent cells ("usually open,
    // nothing now"), the usual day and the last hour per cell.
    params.set('silent', '1');
    params.set('normal_day', '1');
    params.set('trend', '1');
    // Why an empty cell is empty.
    params.set('reasons', '1');

    try {
        const resp = await fetch(`/api/prop_intel/v2?${params.toString()}`, { signal: controller.signal });
        if (!resp.ok) throw new Error(`prop_intel v2 HTTP ${resp.status}`);
        const payload = await resp.json();
        runtime.cache = payload;
        runtime.cacheKey = key;
        runtime.lastFetchedAt = Date.now();
        runtime.lastQth = qth;
        renderMatrix();
        scheduleDetailRetry(payload, key);
    } catch (err) {
        if (err?.name === 'AbortError') return;
        console.warn('prop_intel v2 fetch failed:', err);
        if (body && runtime.cache == null) {
            // With row extras the rows still carry verdict / count / plot from
            // other sources, so draw them (cells empty) instead of a bare message.
            if (runtime.rowExtras) renderMatrix();
            else body.innerHTML = '<div class="text-muted small">Propagation data unavailable.</div>';
        }
    } finally {
        if (runtime.abortController === controller) {
            runtime.abortController = null;
            runtime.inFlightKey = '';
        }
    }
}

// Switch the look. Render-only (same payload): reset the render fingerprint
// and repaint from cache, no refetch.
function setStyle(key) {
    if (!ALL_STYLES.includes(key) || runtime.style === key) return;
    runtime.style = key;
    localStorage.setItem(STYLE_KEY, key);
    runtime.lastRenderKey = '';
    renderMatrix();
}

// Toggle the Heat overlay. Render-only, like the look.
function toggleHeat() {
    runtime.heat = !runtime.heat;
    localStorage.setItem(HEAT_KEY, runtime.heat ? '1' : '0');
    runtime.lastRenderKey = '';
    renderMatrix();
}

// When the data the looks need was not ready (no normal yet, or no day
// curves) the panel refetches once a few seconds later instead of waiting
// for the next 30 s poll.
function scheduleDetailRetry(payload, key) {
    const has = payloadHas(payload);
    const missing = runtime.sources.includes('pskr') && (!has.normal || !has.day);
    if (!missing || runtime.detailRetryKey === key) return;
    runtime.detailRetryKey = key;
    clearTimeout(runtime.detailRetryTimer);
    runtime.detailRetryTimer = setTimeout(() => {
        runtime.detailRetryTimer = null;
        if (runtime.enabled && runtime.cacheKey === key) {
            invalidateCache();
            pollMatrix(true);
        }
    }, DETAIL_RETRY_MS);
}

function renderSourceChips() {
    const chips = SOURCES.map((s) => {
        if (s.key === BASE_SOURCE) {
            return `<button type="button" class="wspr-src-chip is-on is-fixed" data-source="${s.key}" aria-pressed="true" aria-disabled="true" ` +
                `title="${s.title}: always on, the looks compare them with the normal">${s.label}</button>`;
        }
        const on = runtime.sources.includes(s.key);
        return `<button type="button" class="wspr-src-chip${on ? ' is-on' : ''}" data-source="${s.key}" aria-pressed="${on}" title="${s.title}">${s.label}</button>`;
    }).join('');
    const styleChips = STYLES.map((s) => {
        const on = runtime.style === s.key;
        return `<button type="button" class="wspr-src-chip${on ? ' is-on' : ''}" data-style="${s.key}" aria-pressed="${on}" title="${s.title}">${s.label}</button>`;
    }).join('');
    const heatChip = `<button type="button" class="wspr-src-chip${runtime.heat ? ' is-on' : ''}" data-toggle="heat" aria-pressed="${runtime.heat}" ` +
        'title="Colour each cell by its reports now: blue few, red many">Heat</button>';
    return `<div class="wspr-chip-group" role="group" aria-label="Sources">${chips}</div>` +
        '<span class="wspr-chip-sep" aria-hidden="true"></span>' +
        `<div class="wspr-chip-group" role="group" aria-label="Look">${styleChips}</div>` +
        '<span class="wspr-chip-sep" aria-hidden="true"></span>' +
        `<div class="wspr-chip-group" role="group" aria-label="Overlay">${heatChip}</div>`;
}

// The chips live beside the time range select, outside the matrix body. They
// are rebuilt only when their state changed.
function renderChips() {
    const host = document.getElementById(CHIPS_ID);
    if (!host) return;
    const state = [runtime.sources.join(','), runtime.style, runtime.heat].join('|');
    if (host.dataset.state === state) return;
    const focus = captureFocus(host);
    host.innerHTML = renderSourceChips();
    host.dataset.state = state;
    attachSourceChipHandlers(host);
    restoreFocus(host, focus);
}

// --- Focus across re-renders ---------------------------------------------------
// The body is rebuilt via innerHTML (poll results, chip toggles, drill-down),
// which drops focus to <body>. Remember what had focus inside the panel and
// put it back on the equivalent element of the new markup.
function captureFocus(body) {
    const el = document.activeElement;
    if (!el || el === document.body || !body.contains(el)) return null;
    if (el.classList.contains('wspr-matrix-cell')) {
        return { band: el.getAttribute('data-band'), region: el.getAttribute('data-region') };
    }
    if (el.classList.contains('wspr-reason-cell')) {
        return { band: el.getAttribute('data-band'), region: el.getAttribute('data-region'), reason: true };
    }
    if (el.classList.contains('wspr-band-btn')) return { bandButton: el.getAttribute('data-band') };
    if (el.classList.contains('wspr-src-chip')) {
        return { source: el.getAttribute('data-source'), style: el.getAttribute('data-style'), toggle: el.getAttribute('data-toggle') };
    }
    return {};
}

function findCell(root, band, region, selector = '.wspr-matrix-cell') {
    for (const td of root.querySelectorAll(selector)) {
        if (td.getAttribute('data-band') === band && td.getAttribute('data-region') === region) return td;
    }
    return null;
}

function findBandButton(root, band) {
    return Array.from(root.querySelectorAll('.wspr-band-btn')).find((b) => b.getAttribute('data-band') === band) || null;
}

function restoreFocus(body, focus) {
    if (!focus) return;
    let target = null;
    if (focus.band) {
        // In the dot strip a silent region can have a dot and a code in the text
        // line: stay on the one that had the focus.
        target = (focus.reason && findCell(body, focus.band, focus.region, '.wspr-reason-cell')) ||
            findCell(body, focus.band, focus.region, GRID_CELL);
    } else if (focus.bandButton) {
        target = findBandButton(body, focus.bandButton);
    } else if (focus.source || focus.style || focus.toggle) {
        target = Array.from(body.querySelectorAll('.wspr-src-chip')).find((chip) =>
            chip.getAttribute('data-source') === focus.source && chip.getAttribute('data-style') === focus.style &&
            chip.getAttribute('data-toggle') === focus.toggle) || null;
    }
    // The cell may be gone (band disabled, path closed): keep focus in the
    // grid on its tab stop rather than losing it to <body>.
    if (!target) target = Array.from(body.querySelectorAll(GRID_CELL)).find((c) => c.tabIndex === 0);
    if (!target) return;
    if (target.matches(`${GRID_CELL}, .wspr-band-btn`)) setRovingCell(target);
    target.focus();
}

function renderMatrix() {
    renderChips();
    const body = document.getElementById(BODY_ID);
    if (!body) return;
    // A cache for another qth/source/SNR key (the refetch is in flight or
    // failed) must not be drawn next to the current rows: draw no cells.
    const stale = runtime.cache && runtime.cacheKey && runtime.cacheKey !== matrixKey();
    const data = stale ? null : runtime.cache;
    const allCells = (data && Array.isArray(data.cells)) ? data.cells : [];
    // Rows follow the band rail's enabled set (when the rail is present).
    const enabled = document.querySelector('.band-enable') ? getEnabledBands() : null;
    const cells = enabled ? allCells.filter((c) => enabled.has(c.band)) : allCells;
    const extras = runtime.rowExtras;
    const hidden = new Set(extras?.hiddenRegions || []);
    const regions = WSPR_REGIONS.filter((r) => !hidden.has(r));
    const reasons = reasonMap(data, enabled, regions);
    if (cells.length === 0 && reasons.size === 0 && !(runtime.rowExtras && enabled && enabled.size > 0)) {
        runtime.lastRenderKey = '';
        const empty = stale ? 'Loading propagation for this locator…' : allCells.length > 0
            ? 'No paths open on the enabled bands.'
            : 'No paths open in the current window.';
        const focus = captureFocus(body);
        body.innerHTML = `<div class="text-muted small">${empty}</div>` +
            lookLegendHtml(runtime.style, payloadHas(data), runtime.sources.includes('pskr'));
        restoreFocus(body, focus);
        renderDetail(body);
        return;
    }

    // Build band → region → cell map.
    const matrix = new Map();
    const activeBands = [];
    for (const cell of cells) {
        if (!matrix.has(cell.band)) {
            matrix.set(cell.band, new Map());
            activeBands.push(cell.band);
        }
        matrix.get(cell.band).set(cell.region, cell);
    }
    for (const band of reasons.keys()) {
        if (matrix.has(band)) continue;
        matrix.set(band, new Map());
        activeBands.push(band);
    }
    // With row extras (Conditions dock) every enabled band gets a row, even
    // without a path, so the verdict / count / plot columns stay glanceable.
    if (runtime.rowExtras && enabled) {
        for (const band of enabled) {
            if (!matrix.has(band) && BAND_ORDER.includes(band)) {
                matrix.set(band, new Map());
                activeBands.push(band);
            }
        }
    }
    activeBands.sort((a, b) => BAND_ORDER.indexOf(a) - BAND_ORDER.indexOf(b));

    // Fingerprint for skip-rebuild (drill-down included: it sets
    // aria-selected and the tab stop; region names included: they are in the
    // cell names; the payload time included: the looks draw normals, day
    // curves and trends, so every new payload repaints). The marks draw in
    // currentColor, so a theme toggle needs no rebuild.
    const regionNames = (data && data.region_names) || {};
    const renderKey = `${runtime.style}|${runtime.heat ? 'h' : ''}|${runtime.sources.join(',')}|t${data?.now ?? ''}` +
        `|x:${extras ? extras.key(activeBands) : ''}` +
        `|${state.drillDownBand}×${state.drillDownRegion}` +
        `|${WSPR_REGIONS.map((r) => regionNames[r] || '').join(',')}|${activeBands
        .map((b) => `${b}:${Array.from(matrix.get(b).entries()).sort().map(([r, c]) =>
            `${r}${c.spot_count}${c.ssb_open ? 'S' : ''}${c.cw_open ? 'C' : ''}${c.rising ? 'R' : ''}${c.silent ? 'Q' : ''}` +
            `${c.atypical ? `${c.atypical.z_score}~${c.atypical.confidence}` : ''}` +
            `${(c.active_sources || []).join('+')}@${c.open_agreement ?? ''}~${c.atypical_agreement ?? ''}`
        ).join('')}!${Array.from(reasons.get(b) || []).join('+')}`)
        .join('|')}`;
    if (renderKey === runtime.lastRenderKey) {
        // The details can have newer numbers than the row texts.
        renderDetail(body);
        return;
    }
    runtime.lastRenderKey = renderKey;

    const extraHead = extras ? extras.columns.map((c) => `<th scope="col" role="columnheader" class="${c.className || ''}">${c.label}</th>`).join('') : '';
    const strip = runtime.style === 'dots';
    // Heat overlay: the busiest cell on screen sets the red end of the scale.
    let heatMax = 0;
    if (runtime.heat) {
        for (const band of activeBands) {
            for (const region of regions) heatMax = Math.max(heatMax, Number(matrix.get(band).get(region)?.spot_count) || 0);
        }
    }

    // Trails back to each dot's position TRAIL_MINUTES ago (experiment).
    const stripTrail = strip ? {
        windowMinutes: Number(data?.minutes) || 15,
        binMinutes: Number(data?.trend_bin_minutes) || 5,
        lagSec: Number(data?.feed_lag_seconds) || 0,
    } : null;

    let html = `<table class="wspr-matrix-table wspr-look-${runtime.style}" role="grid" aria-label="Propagation by band and region">` +
        `<thead><tr role="row"><th scope="col" role="columnheader" class="wspr-matrix-corner"><span class="wspr-sr-only">Band</span>${timeAnchor(data)}</th>` + extraHead;
    if (strip) {
        html += `<th scope="col" role="columnheader" class="wspr-strip-head"><span class="wspr-sr-only">Regions against their normal</span>${stripAxisHtml()}</th>`;
    } else {
        for (const region of regions) {
            html += `<th scope="col" role="columnheader" class="wspr-matrix-region" data-region="${region}" title="${escapeHtml(regionNames[region] || region)}">${region}</th>`;
        }
    }
    html += '</tr></thead><tbody>';

    for (const band of activeBands) {
        const bandMap = matrix.get(band);
        const why = reasons.get(band);
        const color = bandColors[band] || bandColors.all || '#555';
        const name = extras?.detail
            ? `<button type="button" class="wspr-band-btn" data-band="${band}" tabindex="-1" aria-expanded="false" aria-controls="${DETAIL_ID}" title="Show details of ${band}">${band}</button>`
            : band;
        html += `<tr role="row"><th scope="row" role="rowheader" class="wspr-matrix-band" style="border-left: 3px solid ${color}">${name}${extras?.rowHeader ? extras.rowHeader(band) : ''}</th>`;
        if (extras) html += extras.cells(band);
        if (strip) {
            const dots = regions.filter((r) => bandMap.has(r)).map((region) => {
                const cell = bandMap.get(region);
                return { region, cell, attrs: cellAttrs(band, region, cell, regionNames, why?.get(region)) };
            });
            const line = regions.filter((r) => why?.has(r)).map((region) => (
                { region, reason: why.get(region), attrs: reasonAttrs(band, region, why.get(region), regionNames) }));
            html += `<td class="wspr-strip-td" role="presentation">${stripRowHtml(dots, heatMax, stripTrail)}${reasonLineHtml(line)}</td>`;
        } else {
            for (const region of regions) {
                const cell = bandMap.get(region);
                html += renderLookCell(band, region, cell, data, regionNames, heatMax, why?.get(region));
            }
        }
        html += '</tr>';
    }
    html += '</tbody></table>';
    html += lookLegendHtml(runtime.style, payloadHas(data), runtime.sources.includes('pskr'), heatMax);

    const focus = captureFocus(body);
    body.innerHTML = html;
    if (strip) {
        layoutStripLabels(body);
        watchStripWidth(body);
    }

    const table = body.querySelector('.wspr-matrix-table');
    attachGridHandlers(table);
    if (runtime.hoverRegion) setHoverColumn(table, runtime.hoverRegion);
    const drill = findCell(table, state.drillDownBand, state.drillDownRegion);
    const first = table.querySelector('.wspr-matrix-cell') || table.querySelector('.wspr-reason-cell');
    if (drill || first) setRovingCell(drill || first);
    const button = findBandButton(table, runtime.detail?.band) || table.querySelector('.wspr-band-btn');
    if (button) setRovingCell(button);
    restoreFocus(body, focus);
    renderDetail(body);
    extras?.after(body);
    return true;
}

// The reasons to draw: band → region → reason, for the bands and regions of the
// table and only for cells without reports. Empty without cell_reasons (the
// server cannot judge).
function reasonMap(data, enabled, regions) {
    const out = new Map();
    const cells = new Map((data?.cells || []).map((c) => [`${c.band}|${c.region}`, c]));
    for (const { band, region, reason } of data?.cell_reasons || []) {
        if (!REASON_WORDS[reason] || !regions.includes(region) || !BAND_ORDER.includes(band)) continue;
        if (enabled && !enabled.has(band)) continue;
        // A silent path is usually open, so it is never called closed.
        const cell = cells.get(`${band}|${region}`);
        if (cell?.spot_count > 0 || (reason === 'closed' && isSilent(cell))) continue;
        if (!out.has(band)) out.set(band, new Map());
        out.get(band).set(region, reason);
    }
    return out;
}

// --- Detail region below the table ----------------------------------------------
// It stays in place while the table is rebuilt, so only its texts change.

const REASON_TEXTS = {
    closed: ['Stations are active at both ends, but no digital or CW report connected them in the last 60 minutes. That is usual at this hour.',
        'This does not tell if SSB works.'],
    nobody: ['No stations heard now: in the last 30 minutes no digital or CW report shows a station there on this band.',
        'Stations near you are active. Somebody can still be there and not be heard.'],
};

// Accessible name and tooltip of an empty cell with a reason.
function reasonLabel(band, region, reason, regionNames = {}) {
    const short = reason === 'closed' ? 'no digital and CW reports between active stations' : 'no stations heard now';
    return `${band} to ${regionNames[region] || region}: ${REASON_WORDS[reason]}, ${short}`;
}

function reasonAttrs(band, region, reason, regionNames) {
    const label = escapeHtml(reasonLabel(band, region, reason, regionNames));
    return `role="gridcell" title="${label}" aria-label="${label}" tabindex="-1" aria-expanded="false" aria-controls="${DETAIL_ID}" ` +
        `data-band="${band}" data-region="${region}" data-reason="${reason}"`;
}

// Draw the open detail from the current table, or close it when its band or its
// reason is gone. While the cells load, the reason is only not known: the box
// hides and comes back.
function renderDetail(body) {
    const root = document.getElementById(DETAIL_ID);
    if (!root) return;
    const { band, region } = runtime.detail || {};
    const opener = findOpener(body);
    const hadFocus = root.contains(document.activeElement);
    const loading = Boolean(region) && !(runtime.cache && runtime.cacheKey === matrixKey());
    if (!opener && !loading) runtime.detail = null;
    for (const el of body.querySelectorAll('.wspr-band-btn, .wspr-reason-cell')) {
        const open = Boolean(opener) && el.getAttribute('data-band') === band && (el.getAttribute('data-region') || '') === region;
        el.setAttribute('aria-expanded', String(open));
    }
    root.hidden = !opener;
    const view = root.closest('.cond-view');
    if (!opener) {
        if (view) view.style.scrollPaddingBottom = '';
        // Do not lose the focus with the close button.
        if (hadFocus) Array.from(body.querySelectorAll(GRID_CELL)).find((c) => c.tabIndex === 0)?.focus();
        return;
    }
    let detail;
    if (region) {
        const reason = opener.getAttribute('data-reason');
        const name = (runtime.cache?.region_names || {})[region] || region;
        detail = { title: `${band} to ${name}: ${REASON_WORDS[reason]}`, lines: REASON_TEXTS[reason] };
    } else {
        detail = runtime.rowExtras.detail(band);
    }
    root.querySelector('.cond-detail-title').textContent = detail.title;
    // This runs with every live update: write only a change, so that a text
    // selection survives. innerHTML reads back with other escapes than written.
    const html = detail.lines.map((l) => `<p>${escapeHtml(l)}</p>`).join('');
    const text = root.querySelector('.cond-detail-text');
    if (runtime.detailHtml !== html) {
        runtime.detailHtml = html;
        text.innerHTML = html;
    }
    // The box covers the lower part of the view: nothing may scroll or take the
    // focus behind it.
    if (view) view.style.scrollPaddingBottom = `${root.offsetHeight}px`;
    root.querySelector('.cond-detail-close').onclick = () => {
        toggleDetail(band, region);
        opener.focus();
    };
}

function toggleDetail(band, region = '') {
    const open = runtime.detail?.band === band && runtime.detail.region === region;
    runtime.detail = open ? null : { band, region };
    const body = document.getElementById(BODY_ID);
    if (!body) return;
    renderDetail(body);
    // The box can cover the row that opened it. Only here, never on an update.
    if (!open) findOpener(body)?.closest('tr')?.scrollIntoView?.({ block: 'nearest' });
}

// The element that opened the detail, null when it is not in the table.
function findOpener(body) {
    const { band, region } = runtime.detail || {};
    if (!band) return null;
    if (!region) return findBandButton(body, band);
    return findCell(body, band, region, '.wspr-reason-cell') || findCell(body, band, region, '[data-reason]');
}

// Time anchor in the table's top-left corner for the looks that draw time:
// how far back the sparklines go, or the clock span of the day curves. The
// legend says the same in words; this is the glanceable version.
function timeAnchor(data) {
    let text = '';
    if (runtime.style === 'trend') {
        const bins = Math.max(0, ...(data?.cells || []).map((c) => (Array.isArray(c.trend) ? c.trend.length : 0))) || 12;
        const minutes = bins * (Number(data?.trend_bin_minutes) || 5);
        text = minutes >= 60 && minutes % 60 === 0 ? `last ${minutes / 60} h` : `last ${minutes} min`;
    } else if (runtime.style === 'day') {
        text = '00\u201324 UTC';
    }
    return text ? `<span class="wspr-time-anchor" aria-hidden="true">${text}</span>` : '';
}

// The strip's dot and label placement depends on its width, which changes
// with the window, the dock splitter and the row headers (verdict text
// arrives separately): lay it out again when the first strip resizes.
function watchStripWidth(body) {
    if (typeof ResizeObserver !== 'function') return;
    const strip = body.querySelector('.wspr-strip');
    if (!runtime.stripObserver) {
        runtime.stripObserver = new ResizeObserver((entries) => {
            const w = Math.round(entries[entries.length - 1]?.contentRect?.width || 0);
            if (w === runtime.stripWidth) return;
            runtime.stripWidth = w;
            const root = document.getElementById(BODY_ID);
            if (root && runtime.style === 'dots') layoutStripLabels(root);
        });
    }
    runtime.stripObserver.disconnect();
    runtime.stripWidth = strip ? Math.round(strip.getBoundingClientRect().width) : 0;
    if (strip) runtime.stripObserver.observe(strip);
}

// "20m to Japan: 1,234 spots" (full region name from the payload's
// region_names, code as fallback).
function pathSummary(band, region, cell, regionNames = {}) {
    const count = Number(cell.spot_count) || 0;
    return `${band} to ${regionNames[region] || region}: ${count.toLocaleString('en-US')} ${count === 1 ? 'spot' : 'spots'}`;
}

// The cell's from-here normal (backend expected / expected_spots, PSKReporter
// reports from the operator's area), when present.
function hasNormal(cell) {
    return cell?.expected != null && cell?.expected_spots != null &&
        Number.isFinite(Number(cell.expected)) && Number.isFinite(Number(cell.expected_spots));
}

// "PSKReporter: 771 now, normal about 4,515 at this hour (×0.17)" for the
// tooltip; a normal under one report reads "normally under 1".
function expectedLine(cell) {
    const now = Number(cell.expected_spots) || 0;
    const e = Number(cell.expected);
    if (e < 1) return `PSKReporter: ${now.toLocaleString('en-US')} now, normally under 1 at this hour`;
    const r = now / e;
    const factor = r < 1 ? r.toFixed(2) : r < 10 ? r.toFixed(1) : String(Math.round(r));
    return `PSKReporter: ${now.toLocaleString('en-US')} now, normal about ${Math.round(e).toLocaleString('en-US')} at this hour (\u00d7${factor})`;
}

// Accessible name for a data cell: path, spot count, top mode, rising and
// surge.
function cellLabel(band, region, cell, regionNames = {}, reason = '') {
    if (isSilent(cell)) {
        return `${band} to ${regionNames[region] || region}: no reports now, usually about ${Math.round(Number(cell.expected)).toLocaleString('en-US')} at this hour${reason === 'nobody' ? `; ${REASON_WORDS.nobody}, no stations heard now` : ''}`;
    }
    const parts = [pathSummary(band, region, cell, regionNames)];
    if (cell.ssb_open) parts.push('SSB open');
    else if (cell.cw_open) parts.push('CW open');
    if (cell.rising) parts.push('rising');
    const surge = surgeStrength(cell);
    if (surge === 2) parts.push('strong surge');
    else if (surge === 1) parts.push('surge');
    return parts.join(', ');
}

// A cell with no reports now that usually has some at this hour (backend
// silent=1).
function isSilent(cell) {
    return Boolean(cell?.silent) && !(Number(cell.spot_count) > 0);
}

// Tooltip lines for a data cell: path and count, modes, rising, surge, the
// from-here normal and one line per source.
function cellTitle(band, region, cell, regionNames = {}, reason = '') {
    if (isSilent(cell)) return cellLabel(band, region, cell, regionNames, reason);
    const titleParts = [pathSummary(band, region, cell, regionNames)];
    if (cell.ssb_open) titleParts.push('SSB open');
    if (cell.cw_open) titleParts.push('CW open');
    if (cell.rising) titleParts.push('Rising');
    if (cell.atypical) {
        const conf = Math.round(Math.max(0, Math.min(1, Number(cell.atypical.confidence ?? 0))) * 100);
        titleParts.push(`Surge: z=${cell.atypical.z_score}, confidence ${conf}%`);
    }
    if (hasNormal(cell)) titleParts.push(expectedLine(cell));
    if (Array.isArray(cell.sources) && cell.sources.length) {
        for (const s of cell.sources) {
            let line = `${SOURCE_LABELS[s.source] || s.source}: ${s.spot_count} spots`;
            if (s.open) {
                const basis = OPEN_BASIS_LABELS[s.open_basis] || s.open_basis;
                line += s.open_basis === 'presence' ? ' (presence)' : `, open (${basis}${s.unknown_power ? ', TX power unknown' : ''})`;
            }
            if (s.atypical) line += `, z=${s.atypical.z_score}`;
            titleParts.push(line);
        }
    }
    return titleParts.join('\n');
}

// Shared gridcell attributes (role, name, tooltip, selection, roving tab
// stop, band × region) for a look's mark.
function cellAttrs(band, region, cell, regionNames, reason = '') {
    const selected = state.drillDownBand === band && state.drillDownRegion === region;
    return `role="gridcell" title="${escapeHtml(cellTitle(band, region, cell, regionNames, reason))}" ` +
        `aria-label="${escapeHtml(cellLabel(band, region, cell, regionNames, reason))}" aria-selected="${selected}" tabindex="-1" ` +
        `data-band="${band}" data-region="${region}"${reason ? ` data-reason="${reason}"` : ''}`;
}

// Day strip / sparkline cell (wspr-matrix-looks.js draws the SVG). heatMax > 0:
// the Heat overlay tints the cell by its reports now. reason: why a cell without
// reports is empty ('' = no proof, the cell stays blank).
function renderLookCell(band, region, cell, data, regionNames, heatMax = 0, reason = '') {
    if (!cell || (!(cell.spot_count > 0) && !isSilent(cell))) {
        if (reason) return `<td class="wspr-reason-cell" ${reasonAttrs(band, region, reason, regionNames)}>${reasonSvg(reason)}</td>`;
        return `<td role="gridcell" class="wspr-matrix-cell-empty" data-band="${band}" data-region="${region}"></td>`;
    }
    const label = cellLabel(band, region, cell, regionNames, reason);
    const now = Number(data?.now) || Math.floor(Date.now() / 1000);
    const minutes = Number(data?.minutes) || 15;
    const svg = runtime.style === 'day'
        ? dayStripSvg(cell, now, minutes, label)
        // The trend ends at the wall clock (trend_now), which is later than
        // now while the PSKReporter feed runs late (feed_lag.go).
        : sparklineSvg(cell, Number(data?.trend_now) || now, minutes, Number(data?.trend_bin_minutes) || 5, label);
    const heat = isSilent(cell) ? '' : heatCss(cell.spot_count, heatMax);
    return `<td class="wspr-matrix-cell wspr-look-cell${isSilent(cell) ? ' is-silent' : ''}${heat ? ' has-heat' : ''}"${heat ? ` style="--heat:${heat}"` : ''} ` +
        `${cellAttrs(band, region, cell, regionNames, reason)}>${svg}</td>`;
}

function attachSourceChipHandlers(body) {
    body.querySelectorAll('.wspr-src-chip').forEach((chip) => {
        chip.addEventListener('click', () => {
            const source = chip.getAttribute('data-source');
            if (source) toggleSource(source);
            const styleKey = chip.getAttribute('data-style');
            if (styleKey) setStyle(styleKey);
            if (chip.getAttribute('data-toggle') === 'heat') toggleHeat();
        });
    });
}

// --- Grid keyboard model ----------------------------------------------------
// Roving tabindex over the data cells and the empty cells with a reason
// (GRID_CELL); other empty cells are never focusable, so every move skips them. A data cell is a <td>, or in the
// dot strip a dot inside the row's one strip cell: its row is the enclosing
// <tr> and its column the dot's position (data-col). The band buttons are a
// column of their own with its own tab stop.
function isBandButton(el) {
    return el.classList.contains('wspr-band-btn');
}

function setRovingCell(td) {
    const table = td.closest('table');
    if (!table) return;
    table.querySelectorAll(isBandButton(td) ? '.wspr-band-btn' : GRID_CELL).forEach((c) => {
        if (c !== td) c.setAttribute('tabindex', '-1');
    });
    td.setAttribute('tabindex', '0');
}

function dataCells(row) {
    return Array.from(row.querySelectorAll(GRID_CELL));
}

function rowOf(el) {
    return el.closest('tr');
}

function colOf(el) {
    return el.tagName === 'TD' ? el.cellIndex : Number(el.getAttribute('data-col')) || 0;
}

// Data cell in `row` whose column is closest to `col` (ties go left).
function closestInRow(row, col) {
    let best = null;
    for (const td of dataCells(row)) {
        if (!best || Math.abs(colOf(td) - col) < Math.abs(colOf(best) - col)) best = td;
    }
    return best;
}

function cellInRowStep(td, dir) {
    const cells = dataCells(rowOf(td));
    return cells[cells.indexOf(td) + dir] || null;
}

// Up/Down keep the column when a later row has a data cell there; otherwise
// they land on the closest data cell of the next row that has any.
function cellInColumnStep(table, td, dir) {
    const rows = Array.from(table.tBodies[0]?.rows || []);
    const start = rows.indexOf(rowOf(td));
    const col = colOf(td);
    for (let i = start + dir; td.tagName === 'TD' && i >= 0 && i < rows.length; i += dir) {
        const c = rows[i].cells[col];
        if (c && c.matches(GRID_CELL)) return c;
    }
    for (let i = start + dir; i >= 0 && i < rows.length; i += dir) {
        const c = closestInRow(rows[i], col);
        if (c) return c;
    }
    return null;
}

// Arrow keys on a band button: Up/Down to the next one, Right into the row.
// Enter and Space are the button's own click.
function onBandButtonKeydown(e, button) {
    const buttons = Array.from(e.currentTarget.querySelectorAll('.wspr-band-btn'));
    const i = buttons.indexOf(button);
    const next = {
        ArrowDown: () => buttons[i + 1], ArrowUp: () => buttons[i - 1], ArrowRight: () => dataCells(rowOf(button))[0],
        Home: () => buttons[0], End: () => buttons[buttons.length - 1], ArrowLeft: () => null,
    }[e.key];
    if (!next) return;
    e.preventDefault();
    next()?.focus();
}

function onGridKeydown(e) {
    const button = e.target.closest?.('.wspr-band-btn');
    if (button) {
        onBandButtonKeydown(e, button);
        return;
    }
    const td = e.target.closest?.(GRID_CELL);
    const table = e.currentTarget;
    if (!td || !table.contains(td)) return;
    let next = null;
    switch (e.key) {
        case 'ArrowRight': next = cellInRowStep(td, 1); break;
        case 'ArrowLeft': next = cellInRowStep(td, -1) || rowOf(td).querySelector('.wspr-band-btn'); break;
        case 'ArrowDown': next = cellInColumnStep(table, td, 1); break;
        case 'ArrowUp': next = cellInColumnStep(table, td, -1); break;
        case 'Home': {
            const cells = e.ctrlKey ? Array.from(table.querySelectorAll(GRID_CELL)) : dataCells(rowOf(td));
            next = cells[0] || null;
            break;
        }
        case 'End': {
            const cells = e.ctrlKey ? Array.from(table.querySelectorAll(GRID_CELL)) : dataCells(rowOf(td));
            next = cells[cells.length - 1] || null;
            break;
        }
        case 'Enter':
        case ' ':
            e.preventDefault();
            activateCell(td);
            return;
        default:
            return;
    }
    // Arrows/Home/End never scroll the panel, even at the grid edge.
    e.preventDefault();
    if (next && next !== td) {
        setRovingCell(next);
        next.focus();
    }
}

// Click, Enter or Space on a cell: a reason opens its sentence, a cell with
// reports or a silent one sets the map filter. A silent cell with a reason does
// both, because its mark does not show the reason.
function activateCell(td) {
    const band = td.getAttribute('data-band');
    const region = td.getAttribute('data-region');
    if (td.classList.contains('wspr-reason-cell')) {
        toggleDetail(band, region);
        return;
    }
    if (td.hasAttribute('data-reason')) {
        const filtered = state.drillDownBand === band && state.drillDownRegion === region;
        const open = runtime.detail?.band === band && runtime.detail.region === region;
        if (open === filtered) toggleDetail(band, region);
    }
    toggleDrillDown(band, region);
}

function attachGridHandlers(table) {
    if (!table) return;
    table.addEventListener('click', (e) => {
        // The whole row header is the target of a tap, not only the band name.
        const button = e.target.closest?.('.wspr-matrix-band')?.querySelector('.wspr-band-btn');
        if (button) {
            setRovingCell(button);
            toggleDetail(button.getAttribute('data-band'));
            return;
        }
        const td = e.target.closest?.(GRID_CELL);
        if (td && table.contains(td)) activateCell(td);
    });
    table.addEventListener('keydown', onGridKeydown);
    // Column hover (Day / Trend): tint the hovered region's whole column so
    // a region reads easily across the bands. The dot strip has no region
    // columns (its dots are not table cells), so nothing matches there.
    table.addEventListener('pointerover', (e) => {
        const cell = e.target.closest?.('th[data-region], td[data-region]');
        setHoverColumn(table, cell && table.contains(cell) ? cell.getAttribute('data-region') : '');
    });
    table.addEventListener('pointerleave', () => setHoverColumn(table, ''));
    // A clicked (or otherwise focused) cell becomes the tab stop.
    table.addEventListener('focusin', (e) => {
        const td = e.target.closest?.(`${GRID_CELL}, .wspr-band-btn`);
        if (td) setRovingCell(td);
    });
}

function setHoverColumn(table, region) {
    runtime.hoverRegion = region;
    if ((table.dataset.hoverRegion || '') === region) return;
    table.dataset.hoverRegion = region;
    table.querySelectorAll('.is-col-hover').forEach((el) => el.classList.remove('is-col-hover'));
    if (!region) return;
    table.querySelectorAll(`th[data-region="${region}"], td[data-region="${region}"]`)
        .forEach((el) => el.classList.add('is-col-hover'));
}

// --- Drill-down -------------------------------------------------------------
// Activating a matrix cell (click, Enter, Space) filters the grid-square plot
// to that band × region; activating the active cell again clears it. Both are
// stashed in the shared state singleton and a map re-render is scheduled via
// the global hook exported by app.js (window.__horstScheduleRender). The
// matrix re-renders too (aria-selected and the tab stop follow the filter).
function toggleDrillDown(band, region) {
    if (!band || !region) return;
    if (state.drillDownBand === band && state.drillDownRegion === region) {
        state.drillDownBand = '';
        state.drillDownRegion = '';
    } else {
        state.drillDownBand = band;
        state.drillDownRegion = region;
    }
    updateDrillDownButton();
    if (typeof window.__horstScheduleRender === 'function') {
        window.__horstScheduleRender();
    }
    if (runtime.enabled && runtime.cache) renderMatrix();
}

// Show/hide the "clear filter" overlay button based on drill-down state.
export function updateDrillDownButton() {
    const btn = document.getElementById('drill-down-clear');
    if (!btn) return;
    const active = state.drillDownBand !== '' || state.drillDownRegion !== '';
    btn.style.display = active ? '' : 'none';
    if (active) {
        btn.textContent = `Clear filter: ${state.drillDownBand} × ${state.drillDownRegion}`;
        btn.title = `Grid-square plot filtered to ${state.drillDownBand} × ${state.drillDownRegion}. Click to clear.`;
    }
}

// Clear the drill-down filter (called from the overlay button).
export function clearDrillDown() {
    state.drillDownBand = '';
    state.drillDownRegion = '';
    updateDrillDownButton();
    if (typeof window.__horstScheduleRender === 'function') {
        window.__horstScheduleRender();
    }
    if (runtime.enabled && runtime.cache) renderMatrix();
}

// Conditions dock hooks. `extras` = { columns: [{label, className}],
// cells(band) -> '<td>…</td>' per column, optional rowHeader(band) -> HTML
// stacked under the band name in the row header, optional detail(band) ->
// {title, lines} that the band name opens below the table, key(bands) -> string that
// changes when the extra markup would, after(body) -> draw into the fresh DOM,
// optional hiddenRegions -> region codes left out of the table }.
export function setRowExtras(extras) {
    runtime.rowExtras = extras || null;
    runtime.lastRenderKey = '';
}

// Repaint from cache (no refetch). Without a payload only the extra rows can
// be drawn, so this is a no-op unless row extras are set.
// Returns true when the table was rebuilt (and extras.after has run).
export function refreshMatrix() {
    if (runtime.enabled && currentQth() && (runtime.cache || runtime.rowExtras)) return renderMatrix() === true;
    return false;
}

// Test hooks.
export const __test = {
    cellLabel,
    cellTitle,
    toggleDrillDown,
    surgeStrength,
    hasNormal,
    expectedLine,
    setStyle,
    toggleHeat,
    HEAT_KEY,
    renderLookCell,
    renderSourceChips,
    scheduleDetailRetry,
    timeAnchor,
    DETAIL_RETRY_MS,
    DEFAULT_STYLE,
    STYLES,
    runtime,
    reset() {
        stopPolling();
        runtime.enabled = false;
        runtime.cache = null;
        runtime.cacheKey = '';
        runtime.lastFetchedAt = 0;
        runtime.lastQth = '';
        runtime.lastRenderKey = '';
        runtime.sources = [...DEFAULT_SOURCES];
        runtime.style = DEFAULT_STYLE;
        runtime.heat = false;
        runtime.rowExtras = null;
        runtime.detailRetryKey = '';
        runtime.hoverRegion = '';
        runtime.detail = null;
        runtime.detailHtml = '';
    },
    invalidateCache,
    toggleSource,
    updateDrillDownButton,
    clearDrillDown,
    PANEL_ID,
    BODY_ID,
    CHIPS_ID,
    DETAIL_ID,
    SOURCES_KEY,
    STYLE_KEY,
};
