import { WSPR_REGION_NAMES, getSolarZenithAngle, greatCircleDistanceKm, regionForLatLng } from './utils.js';

// home-compare.js — the rules of the "vs Home" view, without DOM access and
// without a clock of its own. Input is the /api/home_compare payload: the
// normal day (reports per 30-minute UTC slot) of the current place ("here")
// and of home for each band and region.
//
// Raw counts cannot be compared: one place simply has more stations. The place
// with the larger total is therefore scaled down to the smaller total, with one
// factor for all paths. The rules are symmetric, so swapping the two places
// mirrors every reading.

export const HF_BANDS = ['160m', '80m', '60m', '40m', '30m', '20m', '17m', '15m', '12m', '10m'];
export const SLOTS = 48;

const MIN_COVERED_DAYS = 3;     // propIntelMinSampleDays on the server
export const QUIET = 5;         // reports per slot: below this a place is silent
const CLOSED_PEAK_SHARE = 0.03; // of the path's own daily peak
const CLOSED_MAX = 30;          // 3% of a very busy path is still a lot
const DIFFERENT = 1.5;
const STRONG = 3;
const DAY_DIFFERENT = 2;
const DAY_MIN = 50;             // reports per day
const TODAY_MIN = 10;

const sum = (a) => a.reduce((x, y) => x + y, 0);
const peak = (a) => Math.max(0, ...a);
const EMPTY = Object.freeze(new Array(SLOTS).fill(0));

// Index a payload: per path the raw curves with totals and peaks, per band the
// totals, and the two scale factors (null when one place has no reports).
export function buildModel(payload) {
    const paths = new Map();
    const bands = new Map();
    let totalHere = 0;
    let totalHome = 0;
    for (const p of payload.paths || []) {
        const entry = {
            here: p.here, home: p.home,
            hereDay: sum(p.here), homeDay: sum(p.home),
            herePeak: peak(p.here), homePeak: peak(p.home),
        };
        paths.set(`${p.band}|${p.region}`, entry);
        const b = bands.get(p.band) || { here: 0, home: 0 };
        b.here += entry.hereDay;
        b.home += entry.homeDay;
        bands.set(p.band, b);
        totalHere += entry.hereDay;
        totalHome += entry.homeDay;
    }
    const comparable = totalHere > 0 && totalHome > 0;
    return {
        paths, bands,
        covered: payload.covered_days || [],
        scaleHere: comparable ? Math.min(1, totalHome / totalHere) : null,
        scaleHome: comparable ? Math.min(1, totalHere / totalHome) : null,
    };
}

export function pathOf(model, band, region) {
    return model.paths.get(`${band}|${region}`) ||
        { here: EMPTY, home: EMPTY, hereDay: 0, homeDay: 0, herePeak: 0, homePeak: 0 };
}

// One place is silent (raw count below `limit`). Is that because the path is
// closed there, or because hardly anybody is on the band? Expect the other
// place's count times the ratio of the band totals.
function silenceIsUnknown(model, band, here, home, limit) {
    const b = model.bands.get(band) || { here: 0, home: 0 };
    const expected = (other, own, otherBand) => (otherBand > 0 ? other * own / otherBand : 0);
    return (here < limit && expected(home, b.here, b.home) < limit) ||
        (home < limit && expected(here, b.home, b.here) < limit);
}

// The reading of one path in one UTC slot:
// { kind: 'unknown' | 'closed' | 'same' | 'more' | 'less', strong, here, home }
// with here / home as scaled reports (null when no scale exists).
export function readingAt(model, band, region, slot) {
    if (model.scaleHere === null) return { kind: 'unknown', strong: false, here: null, home: null };
    const p = pathOf(model, band, region);
    const rawHere = p.here[slot];
    const rawHome = p.home[slot];
    const here = rawHere * model.scaleHere;
    const home = rawHome * model.scaleHome;
    const as = (kind, strong = false) => ({ kind, strong, here, home });

    if (!(model.covered[slot] >= MIN_COVERED_DAYS)) return as('unknown');
    if (rawHere < QUIET && rawHome < QUIET) return as('closed');
    // A place without any report all day has a peak of 0 and counts as closed.
    const nearlyClosed = (raw, top) => top === 0 || raw < CLOSED_PEAK_SHARE * top;
    if (nearlyClosed(rawHere, p.herePeak) && nearlyClosed(rawHome, p.homePeak) &&
        here < CLOSED_MAX && home < CLOSED_MAX) return as('closed');
    if (silenceIsUnknown(model, band, rawHere, rawHome, QUIET)) return as('unknown');
    // +1 keeps small counts from producing large ratios.
    const factor = (Math.max(here, home) + 1) / (Math.min(here, home) + 1);
    if (factor < DIFFERENT) return as('same');
    return as(here > home ? 'more' : 'less', factor >= STRONG);
}

// Whole normal day of one path: 'stronger' | 'weaker' | null.
export function dayMark(model, band, region) {
    if (model.scaleHere === null) return null;
    const p = pathOf(model, band, region);
    const here = p.hereDay * model.scaleHere;
    const home = p.homeDay * model.scaleHome;
    if (Math.max(here, home) < DAY_MIN) return null;
    if (silenceIsUnknown(model, band, p.hereDay, p.homeDay, DAY_MIN)) return null;
    if (Math.max(here, home) < DAY_DIFFERENT * Math.min(here, home)) return null;
    return here > home ? 'stronger' : 'weaker';
}

// Today against the normal at the current place, from a prop_intel/v2
// from-here cell: 'above' | 'below' | null.
export function todayMark(cell) {
    if (cell?.expected == null || cell?.expected_spots == null) return null;
    const expected = Number(cell.expected);
    const live = Number(cell.expected_spots);
    if (!(Math.max(expected, live) >= TODAY_MIN)) return null;
    if (live >= DIFFERENT * expected) return 'above';
    if (live * DIFFERENT <= expected) return 'below';
    return null;
}

// --- Likely reason ------------------------------------------------------------

// One representative point per region (latitude, longitude). A region is large,
// so this is rough; the sentence says "likely".
const REGION_POINTS = {
    EU: [50, 10], NA: [40, -95], SA: [-15, -58], AF: [0, 20], AS: [45, 90], JA: [36, 138],
    OC: [-5, 160], VK: [-25, 134], KH6: [21, -157], CAR: [18, -72], AN: [-80, 0],
};
const DAYLIGHT_BANDS = new Set(['20m', '17m', '15m', '12m', '10m']);
const DARKNESS_BANDS = new Set(['160m', '80m', '60m', '40m']);
const LATITUDE_BANDS = new Set(['30m', ...DAYLIGHT_BANDS]);
const MIN_DISTANCE_KM = 1000;
const MIN_LATITUDE_DEG = 5;
const DAY_MS = 86_400_000;

// A one-sentence likely reason for a 'more' / 'less' reading, or '' when no
// rule predicts the observed direction. `here` / `home` are the payload's
// places, `nowMs` the current time.
export function likelyReason(here, home, band, region, slot, kind, nowMs) {
    if (kind !== 'more' && kind !== 'less') return '';
    // The place where the path is stronger, and the other one.
    const [strong, weak] = kind === 'more' ? [here, home] : [home, here];

    // The middle of the 28-day reference period, in the middle of the slot.
    const date = new Date(Math.floor(nowMs / DAY_MS) * DAY_MS - 14 * DAY_MS + (slot * 30 + 15) * 60_000);
    const sunUp = (p) => getSolarZenithAngle(p.lat, p.lng, date) < 90;
    const up = sunUp(strong);
    if (up !== sunUp(weak)) {
        if (up && DAYLIGHT_BANDS.has(band)) {
            return `Likely because the sun is up at ${strong.grid4} but down at ${weak.grid4}, and ${band} depends on daylight.`;
        }
        if (!up && DARKNESS_BANDS.has(band)) {
            return `Likely because it is dark at ${strong.grid4} but light at ${weak.grid4}, and ${band} reaches far in the dark.`;
        }
    }

    const point = REGION_POINTS[region];
    const local = [here, home].some((p) => regionForLatLng(p.lat, p.lng) === region);
    if (point && !local) {
        const km = (p) => greatCircleDistanceKm(p.lat, p.lng, point[0], point[1]);
        const nearer = km(weak) - km(strong);
        if (nearer >= MIN_DISTANCE_KM) {
            const rounded = (Math.round(nearer / 10) * 10).toLocaleString('en-US');
            return `Likely because ${WSPR_REGION_NAMES[region]} is about ${rounded} km nearer to ${strong.grid4} than to ${weak.grid4}.`;
        }
    }

    const degrees = Math.abs(weak.lat) - Math.abs(strong.lat);
    if (LATITUDE_BANDS.has(band) && degrees >= MIN_LATITUDE_DEG) {
        return `Likely because ${strong.grid4} is about ${Math.round(degrees)}° nearer to the equator, where ${band} usually stays open longer.`;
    }
    return '';
}
