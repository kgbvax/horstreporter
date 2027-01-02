// forecast.js: the VOACAP forecast of the page: for which place and month it
// runs, the chosen hour, and the mode of the map layer. It draws nothing:
// forecast-map.js and forecast-view.js listen to it.
//
// The engine runs in workers (forecast-worker.js), and only while the layer or
// the Forecast tab shows. One run gives all hours and bands, so the time slider
// and the band rail need no new run.
//
// The sun enters as one number from /api/solar: the effective sunspot number that
// fits what ionosondes measured in the last 24 hours. So this is a forecast for
// the present state of the ionosphere, and later hours assume that it stays.
// Without that value the server gives the number of the month: a typical day.
import { panelQth, state, STREAM_QTH_EVENT } from './state.js';
import { clearDataNowOverride, dataNow, setDataNowMs } from './data-now.js';
import { settings, squareCenter } from './settings-store.js';
import { scheduleAddress, squareOf } from './view-address.js';
import { getEnabledBands, getMinSnrMode, getSelectedBand } from './utils.js';
import { FORECAST_BANDS, POINT_COUNT, chanceField, gridPoints, newForecast, putPoint, snrLimit } from './voacap-model.js';

const MODE_KEY = 'voacapLayer';
export const MODES = ['off', 'area', 'diff'];
const HOUR_MS = 3_600_000;
const TICK_MS = 20_000;
const RETRY_MS = 60_000;
const SOLAR_MS = 30 * 60_000; // the server reads the source as often
// A smaller change of the sunspot number changes no level worth a new run.
const SOLAR_STEP = 3;
const KEEP = 3; // finished forecasts, for a change of place and back

const runtime = {
    mode: 'off',
    tab: false,
    isReplay: () => false,
    listeners: new Set(),
    status: 'idle', // idle | needs-place | unknown-place | loading | ready | failed
    done: 0,        // finished points
    key: '',        // "<square>|<month>|<basis>|<sunspot number>" of the last run
    forecast: null, // the one to show, with step 2 or 1 once it can be read
    kept: new Map(),
    workers: [],
    token: 0,
    solar: null,    // answer of /api/solar
    solarAt: 0,
    squares: new Map(), // callsign -> square, '' if unknown
    manual: null,   // start of a chosen hour in ms; null follows the clock
    pinned: false,  // the chosen hour is set as the clock of the grayline
    slot: -1,
    triedAt: 0,
    timer: null,
};

// --- What the others read ------------------------------------------------------------

export const forecastMode = () => runtime.mode;
export const forecastStatus = () => ({ status: runtime.status, share: runtime.done / POINT_COUNT });
/** The forecast, or null until at least its coarse grid is ready. */
export const currentForecast = () => (runtime.forecast?.step ? runtime.forecast : null);
/** The chosen hour in ms, or null while the forecast follows the clock. */
export const chosenHour = () => runtime.manual;
/** The square the forecast is for. */
export const forecastSquare = () => (runtime.key || runtime.forecast?.key || '').split('|')[0];
/** The moment the forecast shows: the chosen hour, else the clock or the replay. */
export const forecastTime = () => runtime.manual ?? dataNow();

/** The UTC hour for the model. Without a chosen hour: the middle of the half hour. */
export function forecastHour() {
    const at = forecastTime();
    return runtime.manual === null ? Math.floor(at / (HOUR_MS / 2)) % 48 / 2 + 0.25 : Math.floor(at / HOUR_MS) % 24;
}

/** The limit of the signal filter in 1 Hz, so that model and reports compare. */
export function forecastLimit() {
    const mode = getMinSnrMode();
    return snrLimit(mode, Number.parseInt(document.getElementById(`${mode}-min-db`)?.value ?? '', 10));
}

/** The bands that the map shows, and those of them that VOACAP covers. */
export function forecastBands() {
    const solo = state.drillDownBand || getSelectedBand();
    const shown = solo && solo !== 'all' ? [solo] : [...getEnabledBands()];
    return { solo: shown.length === 1 ? shown[0] : '', covered: FORECAST_BANDS.filter((b) => shown.includes(b)) };
}

const fieldCache = new Map();
/** chanceField of the present forecast, kept for the last few bands and hours. */
export function forecastField(band, hour = forecastHour()) {
    const forecast = currentForecast();
    if (!forecast) return null;
    const limit = forecastLimit();
    const key = `${forecast.key}|${forecast.step}|${band}|${hour}|${limit}`;
    let field = fieldCache.get(key);
    if (!field) {
        field = chanceField(forecast, band, hour, limit);
        if (fieldCache.size > 400) fieldCache.clear();
        fieldCache.set(key, field);
    }
    return field;
}

export function onForecast(listener) {
    runtime.listeners.add(listener);
}
function emit() {
    for (const listener of runtime.listeners) listener();
}

// --- What the others change --------------------------------------------------------------

export function setForecastMode(mode) {
    if (!MODES.includes(mode) || mode === runtime.mode) return;
    runtime.mode = mode;
    settings.setItem(MODE_KEY, mode);
    pinClock();
    update();
}

/** Dock entry point: the Forecast tab shows or hides. */
export function setForecastTab(visible) {
    if (visible === runtime.tab) return;
    runtime.tab = visible;
    update();
}

/** Show the hour that starts at `ms`; null or the present hour follows the clock. */
export function chooseHour(ms) {
    if (runtime.isReplay()) return;
    const start = ms === null ? null : Math.floor(ms / HOUR_MS) * HOUR_MS;
    const next = start === null || start <= Date.now() ? null : start;
    if (next === runtime.manual) return;
    runtime.manual = next;
    pinClock();
    emit();
    scheduleAddress();
}

// The grayline shows the hour of the layer. Without the layer, the map shows
// live spots and keeps the clock.
function pinClock() {
    const pin = runtime.mode !== 'off' && runtime.manual !== null;
    if (pin) setDataNowMs(runtime.manual);
    else if (runtime.pinned) clearDataNowOverride();
    runtime.pinned = pin;
}

/** A replay starts: it sets the clock itself from now on. */
export function dropChosenHour() {
    runtime.manual = null;
    runtime.pinned = false;
}

// --- Calculation ---------------------------------------------------------------------------

const wanted = () => runtime.mode !== 'off' || runtime.tab;
const presentMonth = () => new Date().toISOString().slice(0, 7);

function stopWorkers() {
    runtime.token += 1;
    for (const worker of runtime.workers) worker.terminate();
    runtime.workers = [];
}

function setStatus(status) {
    runtime.status = status;
    emit();
}

// The square of the place, '' if it is not known. A callsign needs the server.
async function resolveSquare(place) {
    const square = squareOf(place);
    if (square) return square;
    if (!runtime.squares.has(place)) {
        const resp = await fetch(`/api/call_square?call=${encodeURIComponent(place)}`);
        if (!resp.ok && resp.status !== 404) throw new Error(`call_square: HTTP ${resp.status}`);
        runtime.squares.set(place, resp.ok ? squareOf((await resp.json()).square) : '');
    }
    return runtime.squares.get(place);
}

async function sunspotNumber() {
    if (runtime.solar?.month !== presentMonth() || Date.now() - runtime.solarAt >= SOLAR_MS) {
        const resp = await fetch('/api/solar');
        if (!resp.ok) throw new Error(`solar: HTTP ${resp.status}`);
        const data = await resp.json();
        if (!data.available) throw new Error('no sunspot number');
        runtime.solar = data;
        runtime.solarAt = Date.now();
    }
    return runtime.solar;
}

// Bring the forecast to the present place and month.
async function update() {
    clearInterval(runtime.timer);
    runtime.timer = null;
    if (!wanted()) {
        // An unfinished run has no reader any more.
        if (runtime.workers.length) {
            stopWorkers();
            runtime.key = '';
            runtime.forecast = null;
            runtime.status = 'idle';
        }
        chooseHour(null);
        emit();
        return;
    }
    runtime.timer = setInterval(tick, TICK_MS);
    runtime.triedAt = Date.now();
    const place = panelQth();
    if (!place || !/\d/.test(place)) {
        stopWorkers();
        runtime.key = '';
        runtime.forecast = null;
        setStatus('needs-place');
        return;
    }
    // At once, so that no panel shows the old state for the new mode.
    emit();
    const token = runtime.token;
    try {
        const [square, solar] = await Promise.all([resolveSquare(place), sunspotNumber()]);
        // A later call is on the way for another place.
        if (token !== runtime.token || !wanted() || place !== panelQth()) return;
        if (!square) {
            stopWorkers();
            runtime.key = '';
            runtime.forecast = null;
            setStatus('unknown-place');
            return;
        }
        start(square, solar);
    } catch (err) {
        console.warn('forecast failed:', err);
        if (token === runtime.token && !currentForecast()) setStatus('failed');
    }
}

function start(square, solar) {
    const base = `${square}|${solar.month}|${solar.basis}`;
    const key = `${base}|${solar.sunspot_number}`;
    const running = runtime.workers.length > 0 || runtime.status === 'ready';
    const [lastBase, lastNumber] = [runtime.key.slice(0, runtime.key.lastIndexOf('|')), Number(runtime.key.split('|')[3])];
    if (running && base === lastBase && Math.abs(lastNumber - solar.sunspot_number) < SOLAR_STEP) {
        emit();
        return;
    }
    stopWorkers();
    // A new number for the same place: the old forecast shows until the new one is complete.
    const refresh = runtime.forecast?.step === 1 && forecastSquare() === square;
    runtime.key = key;
    const kept = runtime.kept.get(key);
    if (kept) {
        runtime.forecast = kept;
        runtime.done = POINT_COUNT;
        setStatus('ready');
        return;
    }
    const [lat, lng] = squareCenter(square);
    const [year, month] = solar.month.split('-').map(Number);
    const ssn = solar.sunspot_number;
    const path = { from: { lat, lng }, year, month, ssn };
    const forecast = { ...newForecast({ lat, lng, year, month, ssn }), key, solar };
    let done = 0;
    if (!refresh) {
        runtime.forecast = forecast;
        runtime.done = 0;
        setStatus('loading');
    }

    const { coarse, rest } = gridPoints(lat, lng);
    const isCoarse = new Set(coarse.map((p) => p.index));
    let coarseLeft = coarse.length;
    const token = runtime.token;
    const count = (navigator.hardwareConcurrency || 2) > 2 ? 2 : 1;
    const share = (points, i) => points.filter((_, k) => k % count === i);
    for (let i = 0; i < count; i += 1) {
        const worker = new Worker(new URL('./forecast-worker.js', import.meta.url), { type: 'module' });
        runtime.workers.push(worker);
        const fail = (message) => {
            if (token !== runtime.token) return;
            console.warn('forecast worker failed:', message);
            stopWorkers();
            runtime.key = '';
            if (refresh) return; // the old forecast stays, the next tick tries again
            runtime.forecast = null;
            setStatus('failed');
        };
        worker.onerror = (e) => fail(e.message);
        worker.onmessage = ({ data }) => {
            if (token !== runtime.token) return;
            if (data.error) {
                fail(data.error);
                return;
            }
            putPoint(forecast, data.index, data.values);
            done += 1;
            if (isCoarse.has(data.index)) coarseLeft -= 1;
            if (done === POINT_COUNT) {
                forecast.step = 1;
                runtime.forecast = forecast;
                runtime.done = done;
                runtime.kept.set(key, forecast);
                if (runtime.kept.size > KEEP) runtime.kept.delete(runtime.kept.keys().next().value);
                stopWorkers();
                setStatus('ready');
            } else if (!refresh) {
                runtime.done = done;
                const first = coarseLeft === 0 && !forecast.step;
                if (first) forecast.step = 2;
                if (first || done % 50 === 0) emit();
            }
        };
        worker.postMessage({ month, base: path, points: [...share(coarse, i), ...share(rest, i)] });
    }
}

// The clock moves on: a new half hour, a chosen hour that became the present
// one, a new month, or a failed attempt to repeat.
function tick() {
    if (document.visibilityState !== 'visible') return;
    if (runtime.manual !== null && runtime.manual <= Date.now()) chooseHour(null);
    const failed = runtime.status === 'failed' && Date.now() - runtime.triedAt >= RETRY_MS;
    const solarOld = runtime.solar && (runtime.solar.month !== presentMonth() || Date.now() - runtime.solarAt >= SOLAR_MS);
    if (failed || (solarOld && Date.now() - runtime.triedAt >= RETRY_MS)) {
        update();
        return;
    }
    const slot = Math.floor(Date.now() / (HOUR_MS / 2));
    if (slot !== runtime.slot) {
        runtime.slot = slot;
        emit();
    }
}

export function initForecast({ isReplay } = {}) {
    if (isReplay) runtime.isReplay = isReplay;
    const saved = settings.getItem(MODE_KEY);
    runtime.mode = MODES.includes(saved) ? saved : 'off';
    window.addEventListener(STREAM_QTH_EVENT, () => { if (wanted()) update(); });
    // The signal filter changes the question to the model.
    for (const type of ['change', 'input']) {
        document.addEventListener(type, (e) => {
            if (wanted() && (e.target?.name === 'min-snr' || ['ssb-min-db', 'cw-min-db'].includes(e.target?.id))) emit();
        });
    }
    if (wanted()) update();
}

export const __test = { runtime, update, start, tick, MODE_KEY, TICK_MS };
