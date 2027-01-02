// forecast-diff.js: where the forecast and the reports of the last 30 minutes
// disagree, per block of 6x6 squares. Pure, without DOM and without fetch.
//
// "Not heard" needs proof: VOACAP calls the whole block likely, stations are
// active at both ends, and no report at all connects them. Without the proof the
// block stays blank, because an empty place mostly means that nobody is there.
import { chanceAt, LIKELY, POSSIBLE } from './voacap-model.js';
import { BLOCK_LAT, BLOCK_LNG } from './forecast-layer.js';

export const MIN_STATIONS = 5; // as cellMinStations in cell_reasons.go
const MIN_BETTER_REPORTS = 2;  // one report can have a wrong locator or band
const SIDE = 6;                // squares per block side, maidenhead.ClusterSide

/** The anchor square of the block that holds a square: FN31 -> FN00. */
export function blockOf(square) {
    const text = String(square || '').toUpperCase();
    if (!/^[A-R]{2}[0-9]{2}/.test(text)) return '';
    const axis = (i) => {
        const v = (text.charCodeAt(i) - 65) * 10 + Number(text[i + 2]);
        return v - v % SIDE;
    };
    const [x, y] = [axis(0), axis(1)];
    const letter = (v) => String.fromCharCode(65 + Math.floor(v / 10));
    return `${letter(x)}${letter(y)}${x % 10}${y % 10}`;
}

function corner(anchor) {
    const axis = (i) => (anchor.charCodeAt(i) - 65) * 10 + Number(anchor[i + 2]);
    return { lat: axis(1) - 90, lng: axis(0) * 2 - 180 };
}

/**
 * The state of one block: 'as' (heard as forecast), 'better' (heard although
 * unlikely), 'missing' (likely, but not heard) or '' (nothing to say).
 * low and high are the lowest and highest chance in the block, null if unknown.
 * heard: { reports, best } with best in 1 Hz. far: active stations in the block.
 * proof: see canProveSilence.
 */
export function blockState({ low, high, heard, limit, far, proof }) {
    if (low === null || high === null) return '';
    if (heard && heard.best >= limit) {
        if (high >= POSSIBLE) return 'as';
        return heard.reports >= MIN_BETTER_REPORTS ? 'better' : '';
    }
    if (!heard && proof && low >= LIKELY && far >= MIN_STATIONS) return 'missing';
    return '';
}

/** Whether "not heard" means something: the counts are complete and stations near the operator are active. */
export function canProveSilence(answer, band) {
    return answer.activity?.known === true && !(answer.feed_lag_seconds > 0) && (answer.activity.near?.[band] || 0) >= MIN_STATIONS;
}

// Where the chance of a block is read: near its corners and in the middle.
const SAMPLES = [[0.5, 0.5], [0.15, 0.15], [0.15, 0.85], [0.85, 0.15], [0.85, 0.85]];

/**
 * All blocks with a state. answer is that of /api/heard_squares with active=1
 * for one band; limit is the signal filter in 1 Hz.
 */
export function compareBlocks({ forecast, field, band, limit, answer }) {
    const heard = new Map();
    for (const { square, bands } of answer.squares || []) {
        const b = bands.find((one) => one.band === band);
        const block = blockOf(square);
        if (!b || !block) continue;
        const sum = heard.get(block) || { reports: 0, best: -Infinity };
        sum.reports += b.reports;
        sum.best = Math.max(sum.best, b.best_snr + 34);
        heard.set(block, sum);
    }
    const activity = answer.activity || {};
    const proof = canProveSilence(answer, band);
    const out = [];
    for (const block of new Set([...heard.keys(), ...Object.keys(activity.blocks || {})])) {
        const { lat, lng } = corner(block);
        const chances = SAMPLES.map(([y, x]) => chanceAt(forecast, field, lat + y * BLOCK_LAT, lng + x * BLOCK_LNG))
            .filter((c) => c !== null);
        const state = blockState({
            low: chances.length ? Math.min(...chances) : null,
            high: chances.length ? Math.max(...chances) : null,
            heard: heard.get(block) || null,
            limit, proof,
            far: activity.blocks?.[block]?.[band] || 0,
        });
        if (state) out.push({ block, lat, lng, state });
    }
    return out;
}
