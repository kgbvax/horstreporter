// Compare the VOACAP forecast with the real openings of the last 30 days.
//
//   node scripts/check-voacap.mjs <server address> [--sweep]
//
// Reads /api/almanac for four squares from a server with the production
// baseline, runs the engine with the mean effective sunspot number of that
// window (the page uses the value of the day, see solar.go), and prints per band how well the forecast ranks the half hours (AUC: 0.5 is
// chance, 1 is perfect) and how often "likely" and "unlikely" were right. A
// half hour counts as open when it was open on at least half of the days.
// --sweep also compares other sunspot numbers and other limits.
// scripts/check-voacap-days.mjs tests the other half: good against bad days.
// Exit code 1: a band of the forecast ranks no better than chance.
import fs from 'node:fs';
import os from 'node:os';
import { fileURLToPath } from 'node:url';
import { Worker, isMainThread, parentPort, workerData } from 'node:worker_threads';
import {
    FORECAST_BANDS, LIKELY, POINT_VALUES, POSSIBLE, chanceField, engineData, gridPoints,
    newForecast, putPoint, regionChance, runPoint, snrLimit,
} from '../static/voacap-model.js';
import { runDeck } from '../static/vendor/voacap/engine/voacap.js';

const SQUARES = { JO32: [52.5, 7], FN31: [41.5, -73], PM95: [35.5, 139], QF56: [-33.5, 151] };
const MIN_AUC = 0.6;
const SUNSPOTS = 'https://prop.kc2g.com/api/essn.json?days=40';

if (!isMainThread) {
    const { file, jobs } = workerData;
    const data = engineData(file);
    for (const { key, index, path } of jobs) {
        parentPort.postMessage({ key, index, values: runPoint(runDeck, data, path, new Int16Array(POINT_VALUES)) });
    }
    parentPort.close();
}

async function main() {
    const base = (process.argv[2] || '').replace(/\/$/, '');
    const sweep = process.argv.includes('--sweep');
    if (!base) {
        console.error('usage: node scripts/check-voacap.mjs <server address> [--sweep]');
        process.exit(2);
    }
    const json = async (url) => {
        const resp = await fetch(url);
        if (!resp.ok) throw new Error(`${url}: HTTP ${resp.status}`);
        return resp.json();
    };
    const [sun, ...almanacs] = await Promise.all([json(SUNSPOTS),
        ...Object.keys(SQUARES).map((qth) => json(`${base}/api/almanac?qth=${qth}`))]);
    const { start_day_index: first, end_day_index: last } = almanacs[0].window;
    const middle = new Date((first + last) / 2 * 86400000);
    const [year, month] = [middle.getUTCFullYear(), middle.getUTCMonth() + 1];
    const window = sun['24h'].filter((v) => v.time >= first * 86400 && v.time < (last + 1) * 86400);
    const mean = window.reduce((sum, v) => sum + v.ssn, 0) / window.length;
    const ssns = sweep ? [mean * 0.5, mean, mean * 1.5, mean * 2] : [mean];
    console.log(`${year}-${month}, mean effective sunspot number ${mean.toFixed(1)}`);

    const t0 = Date.now();
    const forecasts = {};
    const jobs = [];
    for (const ssn of ssns) {
        for (const [qth, [lat, lng]] of Object.entries(SQUARES)) {
            const key = `${qth}|${ssn}`;
            forecasts[key] = { ...newForecast({ lat, lng, year, month, ssn }), step: 1 };
            const { coarse, rest } = gridPoints(lat, lng);
            for (const p of [...coarse, ...rest]) {
                jobs.push({ key, index: p.index, path: { from: { lat, lng }, to: p, year, month, ssn } });
            }
        }
    }
    const file = JSON.parse(fs.readFileSync(new URL(`../static/vendor/voacap/data/month-${String(month).padStart(2, '0')}.json`, import.meta.url)));
    // Two cores stay free for the rest of the computer.
    const count = Math.max(1, os.cpus().length - 2);
    await Promise.all(Array.from({ length: count }, (_, i) => new Promise((resolve, reject) => {
        const w = new Worker(fileURLToPath(import.meta.url), { workerData: { file, jobs: jobs.filter((_, k) => k % count === i) } });
        w.on('message', ({ key, index, values }) => putPoint(forecasts[key], index, values));
        w.on('error', reject);
        w.on('exit', resolve);
    })));
    console.log(`${jobs.length} paths in ${((Date.now() - t0) / 1000).toFixed(1)} s with ${count} workers`);

    let failed = false;
    for (const ssn of ssns) {
        const rows = Object.keys(SQUARES).flatMap((qth, i) => cellsOf(qth, almanacs[i], forecasts[`${qth}|${ssn}`]));
        console.log(`\nSunspot number ${ssn.toFixed(1)}`);
        for (const qth of Object.keys(SQUARES)) console.log(line(qth, rows.filter((r) => r.qth === qth)));
        for (const band of FORECAST_BANDS) {
            const mine = rows.filter((r) => r.band === band);
            console.log(line(band, mine));
            if (ssn === ssns[sweep ? 1 : 0] && !(auc(mine) > MIN_AUC)) failed = true;
        }
        console.log(line('all', rows));
        if (sweep) {
            for (const limit of [0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9]) {
                const over = rows.filter((r) => r.chance >= limit);
                const under = rows.filter((r) => r.chance < limit);
                console.log(`  limit ${limit}: ${pct(share(over))} of ${over.length} above it open, ${pct(share(under))} of ${under.length} below it open`);
            }
        }
    }
    process.exit(failed ? 1 : 0);
}

function cellsOf(qth, almanac, forecast) {
    const rows = [];
    for (const lane of almanac.lanes) {
        if (!FORECAST_BANDS.includes(lane.band)) continue;
        for (let slot = 0; slot < 48; slot += 1) {
            if (lane.m[slot] < almanac.m_min) continue;
            const field = chanceField(forecast, lane.band, slot / 2 + 0.25, snrLimit('none'));
            const chance = regionChance(forecast, field, lane.region);
            if (chance === null) continue;
            rows.push({ qth, band: lane.band, lane: `${qth}|${lane.band}|${lane.region}`, chance, open: lane.n[slot] / lane.m[slot] >= 0.5 });
        }
    }
    return rows;
}

const pct = (v) => (Number.isNaN(v) ? '  -' : `${(100 * v).toFixed(0).padStart(3)}%`);
const share = (rows) => rows.filter((r) => r.open).length / rows.length;

// The share of pairs (open, closed) in which the open one has the higher chance.
function pairs(rows) {
    const sorted = [...rows].sort((a, b) => a.chance - b.chance);
    let closed = 0;
    let won = 0;
    for (let i = 0; i < sorted.length;) {
        let j = i;
        let open = 0;
        while (j < sorted.length && sorted[j].chance === sorted[i].chance) open += sorted[j++].open ? 1 : 0;
        won += open * (closed + (j - i - open) / 2);
        closed += j - i - open;
        i = j;
    }
    return { won, all: closed * (rows.length - closed) };
}
function auc(rows) {
    const { won, all } = pairs(rows);
    return won / all;
}
// The same within each path only: does the forecast know the time of day?
function aucWhen(rows) {
    let won = 0;
    let all = 0;
    for (const lane of new Set(rows.map((r) => r.lane))) {
        const p = pairs(rows.filter((r) => r.lane === lane));
        won += p.won;
        all += p.all;
    }
    return won / all;
}
function line(name, rows) {
    const likely = rows.filter((r) => r.chance >= LIKELY);
    const possible = rows.filter((r) => r.chance >= POSSIBLE && r.chance < LIKELY);
    const unlikely = rows.filter((r) => r.chance < POSSIBLE);
    return `  ${name.padEnd(5)} ${String(rows.length).padStart(5)} half hours, ${pct(share(rows))} open | AUC ${auc(rows).toFixed(2)}, time of day ${aucWhen(rows).toFixed(2)}`
        + ` | open when likely ${pct(share(likely))} (${likely.length}), possible ${pct(share(possible))} (${possible.length}), unlikely ${pct(share(unlikely))} (${unlikely.length})`;
}

if (isMainThread) await main();
