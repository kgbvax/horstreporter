// Check the limits of the "vs Home" view on complete data.
//
//   node scripts/check-home-compare.mjs <server address>
//
// Reads /api/home_compare for JM19 and JO69 against JO32 from a server that has
// the production baseline, applies the browser's rules (static/home-compare.js)
// and prints the share of each reading, the band totals, the scale factors and
// the acceptance examples of docs/plans/2026-12-25-2126-…-plan.md. Exit code 1:
// an example fails, or the share of cells with a difference is outside 15-50%.
import { HF_BANDS, SLOTS, buildModel, dayMark, pathOf, readingAt } from '../static/home-compare.js';

const base = (process.argv[2] || '').replace(/\/$/, '');
if (!base) {
    console.error('usage: node scripts/check-home-compare.mjs <server address>');
    process.exit(2);
}

const HOME = 'JO32';
const POLL_MS = 3000;
const MAX_POLLS = 40;
// [current place, example, test]
const EXAMPLES = [
    ['JM19', 'AE1: 20m to NA at 21:00 UTC reads more', (m) => readingAt(m, '20m', 'NA', 42).kind === 'more'],
    ['JM19', 'AE8: 40m to NA at 00:30 UTC reads more', (m) => readingAt(m, '40m', 'NA', 1).kind === 'more'],
    ['JO69', 'AE2: 20m to NA at 21:00 UTC reads about the same', (m) => ['closed', 'same'].includes(readingAt(m, '20m', 'NA', 42).kind)],
    ['JO69', 'AE3: 40m to JA is stronger over the day', (m) => dayMark(m, '40m', 'JA') === 'stronger'],
    ['JO69', 'AE3: 40m to NA is weaker over the day', (m) => dayMark(m, '40m', 'NA') === 'weaker'],
];

async function fetchPair(qth) {
    for (let i = 0; i < MAX_POLLS; i += 1) {
        const resp = await fetch(`${base}/api/home_compare?qth=${qth}&home=${HOME}`);
        if (!resp.ok) throw new Error(`${qth}: HTTP ${resp.status} ${await resp.text()}`);
        const data = await resp.json();
        if (!data.pending) return data;
        await new Promise((r) => setTimeout(r, POLL_MS));
    }
    throw new Error(`${qth}: still pending after ${MAX_POLLS} requests`);
}

const pct = (v) => `${(100 * v).toFixed(1)}%`;
let failed = false;
for (const qth of ['JM19', 'JO69']) {
    const data = await fetchPair(qth);
    const model = buildModel(data);
    console.log(`\n${qth} against ${HOME}: ${data.paths.length} paths, day ${data.day}, ` +
        `scale here ${model.scaleHere?.toFixed(4)}, home ${model.scaleHome?.toFixed(4)}`);

    const counts = {};
    const perBand = {};
    for (const { band, region } of data.paths) {
        for (let slot = 0; slot < SLOTS; slot += 1) {
            const r = readingAt(model, band, region, slot);
            counts[r.kind] = (counts[r.kind] || 0) + 1;
            const b = perBand[band] ||= { more: 0, less: 0 };
            if (r.kind in b) b[r.kind] += 1;
        }
    }
    const n = data.paths.length * SLOTS;
    console.log(Object.entries(counts).map(([k, v]) => `${k} ${pct(v / n)}`).join(', '));
    const different = ((counts.more || 0) + (counts.less || 0)) / n;
    const inRange = different >= 0.15 && different <= 0.5;
    failed ||= !inRange;
    console.log(`${inRange ? 'ok  ' : 'FAIL'} difference in ${pct(different)} of the half hours (15% to 50%)`);

    // One band that dominates a total pushes all other bands one way.
    const total = (side) => [...model.bands.values()].reduce((s, b) => s + b[side], 0);
    for (const band of HF_BANDS) {
        const b = model.bands.get(band);
        if (!b) continue;
        console.log(`  ${band.padEnd(5)} here ${pct(b.here / total('here')).padStart(6)}  home ${pct(b.home / total('home')).padStart(6)}` +
            `  more ${String(perBand[band].more).padStart(3)}  less ${String(perBand[band].less).padStart(3)}`);
    }
    for (const [place, name, test] of EXAMPLES) {
        if (place !== qth) continue;
        const ok = test(model);
        failed ||= !ok;
        console.log(`${ok ? 'ok  ' : 'FAIL'} ${name}`);
    }
    for (const [band, region, slot] of [['20m', 'NA', 42], ['40m', 'NA', 1], ['40m', 'JA', 42]]) {
        const p = pathOf(model, band, region);
        console.log(`  ${band} ${region} slot ${slot}: here ${p.here[slot]} (peak ${p.herePeak}, day ${p.hereDay.toFixed(0)}), ` +
            `home ${p.home[slot]} (peak ${p.homePeak}, day ${p.homeDay.toFixed(0)})`);
    }
}
process.exit(failed ? 1 : 0);
