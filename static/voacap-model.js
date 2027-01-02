// voacap-model.js: the rules of the VOACAP forecast, without DOM and engine.
//
// The worker (forecast-worker.js) runs the engine once for each point of a polar
// grid around the operator. The page and scripts/check-voacap.mjs read that grid
// with the functions here. A polar grid needs no seam at the date line or at the
// poles, and it can be dense at short range, where the skip zone has its edge.
//
// VOACAP knows the sun only as one sunspot number. The server gives the number
// that fits the ionosphere of today (solar.go).

export const HOURS = 24;

// The FT8 frequency of each band that VOACAP covers (2 to 30 MHz).
export const FORECAST_FREQS = {
    '80m': 3.573, '60m': 5.357, '40m': 7.074, '30m': 10.136, '20m': 14.074,
    '17m': 18.1, '15m': 21.074, '12m': 24.915, '10m': 28.074,
};
export const FORECAST_BANDS = Object.keys(FORECAST_FREQS);

// The assumed stations: 100 W into an isotropic antenna at both ends, and the
// noise of a residential area.
const POWER_KW = 0.1;
const NOISE_DBW = 145;
const MIN_ANGLE_DEG = 3;
const ANTENNA = 'default/isotrope';

// Chances from here on are likely or possible. VOACAP's percentages are too
// high, so the page shows only these levels. The limits come from
// scripts/check-voacap.mjs.
export const LIKELY = 0.7;
export const POSSIBLE = 0.3;
export const LEVELS = { likely: 2, possible: 1, unlikely: 0 };

// FT8 reports give the SNR in 2,500 Hz, VOACAP in 1 Hz: 10 * log10(2500).
const SNR_BANDWIDTH_DB = 34;
const FT8_DECODE_DB = -21;

const EARTH_KM = 6371;
const RAD = Math.PI / 180;
// VOACAP has no ground wave, and its values next to the station mean nothing.
export const MIN_KM = 150;

// --- Grid ------------------------------------------------------------------------

export const BEARING_COUNT = 24;
export const DISTANCES_KM = [200, 400, 650, 950, 1300, 1700, 2200, 2800, 3500, 4300, 5200,
    6200, 7300, 8500, 9800, 11200, 12700, 14300, 16000, 17800, 19500];

const mod = (v, n) => ((v % n) + n) % n;
const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));

export function destination(lat, lng, bearing, km) {
    const d = km / EARTH_KM;
    const p = lat * RAD;
    const b = bearing * RAD;
    const sinLat = clamp(Math.sin(p) * Math.cos(d) + Math.cos(p) * Math.sin(d) * Math.cos(b), -1, 1);
    const dLng = Math.atan2(Math.sin(b) * Math.sin(d) * Math.cos(p), Math.cos(d) - Math.sin(p) * sinLat);
    return { lat: Math.asin(sinLat) / RAD, lng: mod(lng + dLng / RAD + 180, 360) - 180 };
}

/** Bearing in degrees and distance in km from one place to another. */
export function bearingDistance(lat0, lng0, lat, lng) {
    const p0 = lat0 * RAD;
    const p = lat * RAD;
    const dl = (lng - lng0) * RAD;
    const x = Math.cos(p0) * Math.sin(p) - Math.sin(p0) * Math.cos(p) * Math.cos(dl);
    const y = Math.sin(dl) * Math.cos(p);
    const z = Math.sin(p0) * Math.sin(p) + Math.cos(p0) * Math.cos(p) * Math.cos(dl);
    return { bearing: mod(Math.atan2(y, x) / RAD, 360), km: Math.atan2(Math.hypot(x, y), z) * EARTH_KM };
}

/**
 * The points of the grid. index is the place in the arrays of a forecast.
 * Points of the coarse grid (every second bearing and distance) come first, so
 * that the page has a rough picture early.
 */
export function gridPoints(lat, lng) {
    const coarse = [];
    const rest = [];
    for (let b = 0; b < BEARING_COUNT; b += 1) {
        for (let d = 0; d < DISTANCES_KM.length; d += 1) {
            const at = destination(lat, lng, b * 360 / BEARING_COUNT, DISTANCES_KM[d]);
            (b % 2 || d % 2 ? rest : coarse).push({ index: b * DISTANCES_KM.length + d, ...at });
        }
    }
    return { coarse, rest };
}

export const POINT_COUNT = BEARING_COUNT * DISTANCES_KM.length;

// --- Input of the engine ------------------------------------------------------------

const right = (text, width) => String(text).padStart(width);
const fixed = (v, width, digits) => right(digits ? v.toFixed(digits) : `${Math.round(v)}.`, width);
const card = (name, rest) => name.padEnd(10) + rest;

function place(v, width, positive, negative) {
    return fixed(Math.abs(v), width, 2) + (v >= 0 ? positive : negative);
}

/** The input file of VOACAP for one path, all bands and all hours (method 30). */
export function pathDeck({ from, to, year, month, ssn }) {
    const freqs = Object.values(FORECAST_FREQS);
    while (freqs.length < 11) freqs.push(0);
    const antenna = (n, kw) => card('ANTENNA', `${right(n, 5)}${right(n, 5)}    2   30${fixed(0, 10, 3)}[${ANTENNA.padEnd(21)}]`
        + fixed(0, 5, 1) + fixed(kw, 10, 4));
    return [
        'LINEMAX      55       number of lines-per-page',
        card('COEFFS', 'CCIR'),
        'TIME          1   24    1    1',
        card('MONTH', right(year, 5) + fixed(month, 5, 2)),
        card('SUNSPOT', fixed(ssn, 5, 0)),
        card('LABEL', 'FROM'.padEnd(20) + 'TO'.padEnd(20)),
        card('CIRCUIT', `${place(from.lat, 5, 'N', 'S')}${place(from.lng, 9, 'E', 'W')}${place(to.lat, 9, 'N', 'S')}${place(to.lng, 9, 'E', 'W')}  S     0`),
        card('SYSTEM', fixed(1, 5, 0) + fixed(NOISE_DBW, 5, 0) + fixed(MIN_ANGLE_DEG, 5, 2) + fixed(90, 5, 0)
            + fixed(SNR_BANDWIDTH_DB + FT8_DECODE_DB, 5, 1) + fixed(3, 5, 2) + fixed(0.1, 5, 2)),
        card('FPROB', ' 1.00 1.00 1.00 0.00'),
        antenna(1, POWER_KW),
        antenna(2, 0),
        card('FREQUENCY', freqs.map((f) => fixed(f, 5, 2)).join('')),
        card('METHOD', '   30    0'),
        'EXECUTE',
        'QUIT',
    ].join('\n') + '\n';
}

/** The data file of a month as the engine wants it. */
export function engineData(file) {
    const at = (value) => { const list = []; list[file.month - 1] = value; return list; };
    return { coeffs: { months: at(file.maps), fof2: { CCIR: at(file.fof2) } }, antennas: file.antennas };
}

// --- Result --------------------------------------------------------------------------

// For each point, band and hour: the median SNR in 1 Hz, and how far the worst
// and the best tenth of the days lie from it, all in tenths of a dB.
const VALUES = 3;
export const POINT_VALUES = FORECAST_BANDS.length * HOURS * VALUES;
const valueAt = (point, band, hour) => (((point * FORECAST_BANDS.length) + band) * HOURS + hour) * VALUES;

/**
 * Run the engine for one point and write its values into `out` (length
 * POINT_VALUES). runDeck is the function of the engine.
 */
export function runPoint(runDeck, data, path, out) {
    out.fill(0);
    for (let i = 0; i < out.length; i += VALUES) out[i] = -3000;
    runDeck(pathDeck(path), {
        data,
        onHour(S, hour) {
            if (S.METSET.ITRUN !== 7) return;
            for (let band = 0; band < FORECAST_BANDS.length; band += 1) {
                const i = valueAt(0, band, hour % HOURS);
                const tenths = (v) => Math.round(clamp(Number.isFinite(v) ? v : -300, -300, 300) * 10);
                out[i] = tenths(S.SON.SNDB[band + 1]);
                out[i + 1] = tenths(Math.abs(S.SON.SNRLW[band + 1]));
                out[i + 2] = tenths(Math.abs(S.SON.SNRUP[band + 1]));
            }
        },
    });
    return out;
}

/** An empty forecast. step is 2 while only the coarse grid is filled, then 1. */
export function newForecast({ lat, lng, year, month, ssn }) {
    return { lat, lng, year, month, ssn, step: 0, values: new Int16Array(POINT_COUNT * POINT_VALUES) };
}

export function putPoint(forecast, index, values) {
    forecast.values.set(values, index * POINT_VALUES);
}

// The normal distribution, accurate to 1e-7 (Abramowitz and Stegun 26.2.17).
function normal(z) {
    const t = 1 / (1 + 0.2316419 * Math.abs(z));
    const tail = Math.exp(-z * z / 2) * 0.3989422804 * t
        * (0.31938153 + t * (-0.356563782 + t * (1.781477937 + t * (-1.821255978 + t * 1.330274429))));
    return z > 0 ? 1 - tail : tail;
}

/** VOACAP's own rule for the share of days with at least this SNR (1 Hz). */
export function chanceOf(median, low, up, limit) {
    const spread = Math.max(0.2, median >= limit ? low : up);
    return normal((median - limit) * 1.28 / spread);
}

/** The limit in 1 Hz for the signal filter of the page. */
export function snrLimit(mode, db) {
    const reported = mode === 'ssb' || mode === 'cw' ? db : FT8_DECODE_DB;
    return (Number.isFinite(reported) ? reported : FT8_DECODE_DB) + SNR_BANDWIDTH_DB;
}

/**
 * The chance at each grid point for a band and a time. hour is the UTC hour
 * with its fraction; between two hours the value is interpolated.
 */
export function chanceField(forecast, band, hour, limit) {
    const b = FORECAST_BANDS.indexOf(band);
    if (b < 0) return null;
    const h0 = Math.floor(mod(hour, HOURS));
    const part = mod(hour, HOURS) - h0;
    const h1 = (h0 + 1) % HOURS;
    const v = forecast.values;
    const field = new Float32Array(POINT_COUNT);
    for (let p = 0; p < POINT_COUNT; p += 1) {
        const i = valueAt(p, b, h0);
        const j = valueAt(p, b, h1);
        const now = chanceOf(v[i] / 10, v[i + 1] / 10, v[i + 2] / 10, limit);
        field[p] = part ? now * (1 - part) + part * chanceOf(v[j] / 10, v[j + 1] / 10, v[j + 2] / 10, limit) : now;
    }
    return field;
}

/**
 * Where a place lies between the points of the grid: four indexes and their
 * weights, written to index[at..] and weight[at..]. Returns false next to the
 * station, where VOACAP says nothing.
 */
export function locate(step, bearing, km, index, weight, at = 0) {
    if (!(km >= MIN_KM)) return false;
    const width = 360 / BEARING_COUNT * step;
    const b = mod(bearing, 360) / width;
    const b0 = Math.floor(b);
    const bPart = b - b0;
    const count = BEARING_COUNT / step;
    const last = DISTANCES_KM.length - 1;
    let d0 = 0;
    while (d0 + step < last && DISTANCES_KM[d0 + step] <= km) d0 += step;
    const d1 = d0 + step;
    const dPart = clamp((km - DISTANCES_KM[d0]) / (DISTANCES_KM[d1] - DISTANCES_KM[d0]), 0, 1);
    const row0 = (b0 % count) * step * DISTANCES_KM.length;
    const row1 = ((b0 + 1) % count) * step * DISTANCES_KM.length;
    index[at] = row0 + d0;
    index[at + 1] = row0 + d1;
    index[at + 2] = row1 + d0;
    index[at + 3] = row1 + d1;
    weight[at] = (1 - bPart) * (1 - dPart);
    weight[at + 1] = (1 - bPart) * dPart;
    weight[at + 2] = bPart * (1 - dPart);
    weight[at + 3] = bPart * dPart;
    return true;
}

const oneIndex = [0, 0, 0, 0];
const oneWeight = [0, 0, 0, 0];

/** The chance at a place, or null next to the station. */
export function chanceAt(forecast, field, lat, lng) {
    const { bearing, km } = bearingDistance(forecast.lat, forecast.lng, lat, lng);
    if (!locate(forecast.step, bearing, km, oneIndex, oneWeight)) return null;
    let sum = 0;
    for (let i = 0; i < 4; i += 1) sum += field[oneIndex[i]] * oneWeight[i];
    return sum;
}

export function levelOf(chance) {
    if (chance === null || chance === undefined || Number.isNaN(chance)) return null;
    return chance >= LIKELY ? LEVELS.likely : chance >= POSSIBLE ? LEVELS.possible : LEVELS.unlikely;
}

// --- Regions ---------------------------------------------------------------------------

// Places with many stations. A region is as open as its best place, as one
// report is enough to open it in the other views. Each place lies in its region
// by regionForLatLng (utils.js); a test checks that.
export const REGION_PLACES = {
    EU: [[51.5, -0.1], [40.4, -3.7], [41.9, 12.5], [52.2, 21], [55.8, 37.6], [59.3, 18.1]],
    NA: [[40.7, -74], [41.9, -87.6], [32.8, -96.8], [34.1, -118.2], [49.3, -123.1]],
    SA: [[-23.5, -46.6], [-34.6, -58.4], [-12, -77], [4.7, -74.1]],
    AF: [[28.1, -15.4], [-1.3, 36.8], [-26.2, 28], [6.5, 3.4]],
    AS: [[28.6, 77.2], [39.9, 116.4], [55, 82.9], [13.8, 100.5], [25.2, 55.4]],
    JA: [[35.7, 139.7], [33.6, 130.4], [43.1, 141.3]],
    OC: [[-17.5, -149.6], [-13.8, -171.8], [-9.4, 147.2]],
    VK: [[-33.9, 151.2], [-31.9, 115.9], [-27.5, 153], [-36.8, 174.8]],
    KH6: [[21.3, -157.9]],
    CAR: [[18.5, -66.1], [23.1, -82.4], [12.1, -68.9]],
    AN: [[-77.8, 166.7], [-64.8, -64], [-70.7, -8.3]],
};

/** The chance for the best place of a region, or null if all are too near. */
export function regionChance(forecast, field, region) {
    let best = null;
    for (const [lat, lng] of REGION_PLACES[region] || []) {
        const chance = chanceAt(forecast, field, lat, lng);
        if (chance !== null && (best === null || chance > best)) best = chance;
    }
    return best;
}
