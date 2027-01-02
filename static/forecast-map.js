// forecast-map.js: the VOACAP layer on the map (both projections), the label
// that says what it shows, and the poll of the reports for the Difference view.
//
// syncForecastMap runs with each frame of the map. It compares one text key and
// redraws only when the picture changes, so new spots cost nothing here.
import { afterDecode, map, worldImageLayer } from './map.js';
import { setAzimuthUnderlay } from './azimuth-runtime.js';
import { bandColors } from './utils.js';
import {
    chooseHour, chosenHour, currentForecast, forecastBands, forecastField, forecastHour, forecastLimit,
    forecastMode, forecastSquare, forecastStatus, forecastTime, onForecast, setForecastMode,
} from './forecast.js';
import { canProveSilence, compareBlocks } from './forecast-diff.js';
import { drawAzimuthal, mercatorImage } from './forecast-layer.js';

const PANE = 'forecast-pane';
const REPORTS_MS = 60_000;
const MAX_REPORTS_AGE_MS = 5 * 60_000;

const runtime = {
    isAzimuth: () => false,
    render: () => {},
    picture: null,
    shownKey: '',     // picture on the Mercator map
    layer: null,
    retired: new Set(),
    reports: null,    // { key, at, answer }
    asking: '',
    triedAt: 0,
    timer: null,
};

/** The map shows another hour than now: live spots on it would mislead. */
export const forecastHidesSpots = () => forecastMode() !== 'off' && chosenHour() !== null;

// --- What to paint ---------------------------------------------------------------------

// Why the Difference view has nothing to show, or ''.
function diffProblem() {
    if (chosenHour() !== null) return 'The difference needs the present hour.';
    const { solo, covered } = forecastBands();
    if (!solo) return 'Select one band at the left to see the difference.';
    return covered.length ? '' : `VOACAP does not cover ${solo}.`;
}

function presentPicture() {
    const forecast = currentForecast();
    const mode = forecastMode();
    if (!forecast || mode === 'off') return null;
    const hour = forecastHour();
    const base = `${mode}|${forecast.key}|${forecast.step}|${hour}|${forecastLimit()}`;
    const { covered } = forecastBands();
    if (mode === 'area') {
        if (!covered.length) return null;
        const key = `${base}|${covered.join()}`;
        if (runtime.picture?.key === key) return runtime.picture;
        // The highest band first, see paintPixel.
        const bands = [...covered].reverse().map((band) => ({ band, color: bandColors[band], field: forecastField(band) }));
        return { kind: 'area', key, forecast, bands };
    }
    if (diffProblem()) return null;
    const [band] = covered;
    askReports(band);
    const reports = runtime.reports;
    if (reports?.key !== `${forecastSquare()}|${band}` || Date.now() - reports.at > MAX_REPORTS_AGE_MS) return null;
    const key = `${base}|${band}|${reports.at}`;
    if (runtime.picture?.key === key) return runtime.picture;
    const blocks = compareBlocks({ forecast, field: forecastField(band), band, limit: forecastLimit(), answer: reports.answer });
    return { kind: 'diff', key, blocks, proof: canProveSilence(reports.answer, band) };
}

// The reports of the last 30 minutes for the Difference view, once a minute.
async function askReports(band) {
    const key = `${forecastSquare()}|${band}`;
    const same = key === runtime.asking;
    if (same && Date.now() - runtime.triedAt < REPORTS_MS) return;
    runtime.asking = key;
    runtime.triedAt = Date.now();
    try {
        const resp = await fetch(`/api/heard_squares?qth=${forecastSquare()}&rings=auto&minutes=30&enabled_bands=${band}&active=1`);
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        const answer = await resp.json();
        if (runtime.asking !== key) return;
        runtime.reports = { key, at: Date.now(), answer };
        if (syncForecastMap()) runtime.render();
    } catch (err) {
        console.warn('reports for the forecast failed:', err);
    }
}

// --- Painting ------------------------------------------------------------------------------

function showOnMercator(picture) {
    const key = picture?.key || '';
    if (!map || key === runtime.shownKey) return;
    const url = picture ? mercatorImage(picture) : '';
    const old = runtime.layer;
    runtime.shownKey = key;
    if (!url) {
        for (const layer of [old, ...runtime.retired]) if (layer) map.removeLayer(layer);
        runtime.retired.clear();
        runtime.layer = null;
        return;
    }
    if (!map.getPane(PANE)) {
        const pane = map.createPane(PANE);
        pane.style.zIndex = '355'; // between the countries and the grayline
        pane.style.pointerEvents = 'none';
    }
    runtime.layer = worldImageLayer(url, PANE).addTo(map);
    if (!old) return;
    // The old picture stays until the new one can be painted: no flicker.
    runtime.retired.add(old);
    afterDecode(runtime.layer, () => {
        if (runtime.retired.delete(old)) map.removeLayer(old);
    });
}

/** Bring the layer to the present settings. Cheap when nothing changed. */
export function syncForecastMap() {
    const picture = presentPicture();
    const changed = (picture?.key || '') !== (runtime.picture?.key || '');
    runtime.picture = picture;
    if (!runtime.isAzimuth()) showOnMercator(picture);
    renderLabel();
    return changed;
}

// --- Label -----------------------------------------------------------------------------------

const clock = (ms) => new Date(ms).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false });
export const monthName = (month) => new Date(Date.UTC(2000, month - 1, 15)).toLocaleString('en', { month: 'long', timeZone: 'UTC' });

/** What state of the sun the forecast stands for. */
export function basisText({ solar, month }) {
    return solar.basis === 'today' ? 'today\'s ionosphere' : `typical ${monthName(month)} day, no value for today`;
}

/** The text for a forecast that cannot be read yet, or ''. */
export function statusText({ status, share }, ready) {
    if (status === 'needs-place') return 'Enter your locator at the top left first.';
    if (status === 'unknown-place') return 'The square of this callsign is not known. Enter a locator.';
    if (status === 'failed') return 'The forecast is not available now. The next attempt starts in a minute.';
    return ready ? '' : `Calculating, ${Math.round(100 * share)}%`;
}

function labelParts() {
    const mode = forecastMode();
    if (mode === 'off') return null;
    const forecast = currentForecast();
    const status = forecastStatus();
    const problem = statusText(status, Boolean(forecast)) || (mode === 'diff' ? diffProblem() : '');
    if (problem) return { title: 'VOACAP', text: problem, legend: '' };
    const time = `${clock(forecastTime())}${chosenHour() === null ? '' : ', live spots hidden'}`;
    const day = basisText(forecast);
    const { solo, covered } = forecastBands();
    const rough = status.status === 'loading' ? `, still rough (${Math.round(100 * status.share)}%)` : '';
    if (mode === 'diff') {
        // Without the proof of active stations, silence says nothing.
        const unproved = runtime.picture && !runtime.picture.proof ? '. Too little data now to show what is not heard' : '';
        return runtime.picture
            ? { title: `VOACAP and reports, ${solo}`, text: `last 30 min against the forecast for ${forecast.solar.basis === 'today' ? day : `a ${day}`}${unproved}`, legend: 'diff' }
            : { title: `VOACAP and reports, ${solo}`, text: 'Loading the reports', legend: '' };
    }
    if (!covered.length) return { title: 'VOACAP', text: solo ? `VOACAP does not cover ${solo}.` : 'VOACAP covers 80m to 10m.', legend: '' };
    return { title: `VOACAP ${time}`, text: `${day}${rough}`, legend: covered.length > 1 ? 'bands' : 'band', color: covered.length > 1 ? '' : bandColors[covered[0]] };
}

const LEGENDS = {
    band: '<span><i class="fc-key is-likely"></i>likely</span><span><i class="fc-key is-possible"></i>possible</span>',
    bands: '<span><i class="fc-key is-likely"></i>likely</span><span><i class="fc-key is-possible"></i>possible</span><span>color: highest open band</span>',
    diff: '<span><i class="fc-key is-as"></i>heard as forecast</span><span><i class="fc-key is-better"></i>better than forecast</span><span><i class="fc-key is-missing"></i>likely, but not heard</span>',
};

let labelKey = '';
function renderLabel() {
    const el = document.getElementById('forecast-label');
    if (!el) return;
    const parts = labelParts();
    const key = JSON.stringify([parts, chosenHour()]);
    if (key === labelKey && el.hidden === !parts) return;
    labelKey = key;
    el.hidden = !parts;
    if (!parts) return;
    el.querySelector('.fc-title').textContent = parts.title;
    el.querySelector('.fc-text').textContent = parts.text;
    const legend = el.querySelector('.fc-legend');
    legend.innerHTML = LEGENDS[parts.legend] || '';
    legend.style.setProperty('--fc-color', parts.color || 'var(--status-color)');
    el.querySelector('.fc-now').hidden = chosenHour() === null;
}

function renderModeButtons() {
    for (const button of document.querySelectorAll('[data-voacap-mode]')) {
        const on = button.dataset.voacapMode === forecastMode();
        button.classList.toggle('active', on);
        button.setAttribute('aria-pressed', String(on));
    }
}

// --- Start --------------------------------------------------------------------------------------

/**
 * isAzimuth: the azimuthal map shows. render: request a frame of the map.
 * onTime: the shown hour changed (the grayline follows).
 */
export function initForecastMap({ isAzimuth, render, onTime }) {
    Object.assign(runtime, { isAzimuth, render });
    setAzimuthUnderlay((ctx, view) => {
        if (runtime.picture) drawAzimuthal(ctx, runtime.picture, view);
    });
    document.addEventListener('click', (e) => {
        const button = e.target.closest?.('[data-voacap-mode]');
        if (button) setForecastMode(button.dataset.voacapMode);
        else if (e.target.closest?.('#forecast-label .fc-now')) chooseHour(null);
    });
    let hour = chosenHour();
    let hidden = forecastHidesSpots();
    onForecast(() => {
        renderModeButtons();
        const changed = syncForecastMap();
        const now = forecastHidesSpots();
        if (changed || now !== hidden) render();
        if (now !== hidden || chosenHour() !== hour) onTime();
        hour = chosenHour();
        hidden = now;
    });
    // New reports for the Difference view also without new spots.
    runtime.timer = setInterval(() => {
        if (forecastMode() === 'diff' && document.visibilityState === 'visible' && syncForecastMap()) render();
    }, REPORTS_MS / 2);
    renderModeButtons();
    syncForecastMap();
}

export const __test = { runtime, presentPicture, labelParts };
