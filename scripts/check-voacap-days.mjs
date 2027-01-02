// Does the sunspot number of the day tell good days from bad days?
//
//   node scripts/check-voacap-days.mjs
//
// Reads the WSPR openings of the last 30 complete UTC days for four squares from
// wspr.live, and the effective sunspot number of these days from prop.kc2g.com.
// For each path and half hour that was open on some days and closed on others,
// it prints how often the forecast of an open day is above that of a closed day.
// 0.5 is chance: a monthly number gives the same forecast for each day.
// Exit code 1: the number of the day is not better than chance.
import fs from 'node:fs';
import os from 'node:os';
import { fileURLToPath } from 'node:url';
import { Worker, isMainThread, parentPort, workerData } from 'node:worker_threads';
import {
    FORECAST_FREQS, HOURS, POINT_VALUES, REGION_PLACES, bearingDistance, chanceOf, engineData, runPoint, snrLimit,
} from '../static/voacap-model.js';
import { runDeck } from '../static/vendor/voacap/engine/voacap.js';

const SQUARES = { JO32: [52.5, 7], FN31: [41.5, -73], PM95: [35.5, 139], QF56: [-33.5, 151] };
// The engine runs for these numbers; the chance between them is interpolated.
const NUMBERS = [0, 20, 40, 60, 90, 130, 180];
const WSPR_BANDS = { 3: '80m', 5: '60m', 7: '40m', 10: '30m', 14: '20m', 18: '17m', 21: '15m', 24: '12m', 28: '10m' };
const GROUPS = { all: Object.keys(FORECAST_FREQS), '80-40m': ['80m', '60m', '40m'], '30-20m': ['30m', '20m'], '17-10m': ['17m', '15m', '12m', '10m'] };
const BANDS = Object.keys(FORECAST_FREQS);
const DAY = 86_400_000;
const MIN_DAYS = 15; // with an active area
const MIN_SKILL = 0.53;
// A WSPR report with the power scaled to 100 W (50 dBm) must reach the FT8 limit.
const MIN_MARGIN = snrLimit('none') - 34 - 50;

if (!isMainThread) {
    const data = engineData(workerData.file);
    for (const { key, path } of workerData.jobs) {
        parentPort.postMessage({ key, values: runPoint(runDeck, data, path, new Int16Array(POINT_VALUES)) });
    }
    parentPort.close();
}

const iso = (ms) => new Date(ms).toISOString().slice(0, 10);

// The boxes of regionForLatLng (static/utils.js) as SQL.
function regionSql(lat, lng) {
    const box = (a, b, c, d) => `${lat}>=${a} AND ${lat}<=${b} AND ${lng}>=${c} AND ${lng}<=${d}`;
    return `multiIf(${lat}<=-60,'AN',${box(30, 46, 128, 146)},'JA',${box(18, 29, -161, -154)},'KH6',${box(10, 25, -85, -60)},'CAR',`
        + `${box(-50, -10, 110, 180)},'VK',${box(35, 72, -15, 45)},'EU',${box(-40, 37, -20, 55)},'AF',${box(15, 84, -170, -50)},'NA',`
        + `${box(-60, 14.999, -90, -30)},'SA',${box(0, 78, 40, 180)},'AS',${lat}>=-50 AND ${lat}<=30 AND (${lng}>=130 OR ${lng}<=-130),'OC','')`;
}

async function openings([lat, lng], from, to) {
    const side = (near, far) => `SELECT toDate(time) d, intDiv(toHour(time)*60+toMinute(time),30) s, band, ${regionSql(`${far}_lat`, `${far}_lon`)} r, `
        + `count() n, max(snr-power) m FROM wspr.rx WHERE time>='${from} 00:00:00' AND time<'${to} 00:00:00' AND band IN (${Object.keys(WSPR_BANDS)}) `
        + `AND ${near}_lat BETWEEN ${lat - 2.5} AND ${lat + 2.5} AND ${near}_lon BETWEEN ${lng - 5} AND ${lng + 5} AND distance>300 GROUP BY d,s,band,r`;
    const sql = `SELECT d,s,band,r,sum(n),max(m) FROM (${side('tx', 'rx')} UNION ALL ${side('rx', 'tx')}) GROUP BY d,s,band,r FORMAT JSONCompact`;
    const resp = await fetch(`https://db1.wspr.live/?query=${encodeURIComponent(sql)}`);
    if (!resp.ok) throw new Error(`wspr.live: HTTP ${resp.status}`);
    return (await resp.json()).data;
}

// [pairs in which the open day is above, all pairs of an open and a closed day]
function pairs(days) {
    let won = 0;
    let all = 0;
    for (const a of days) for (const b of days) {
        if (!a.open || b.open) continue;
        all += 1;
        won += a.chance > b.chance ? 1 : a.chance === b.chance ? 0.5 : 0;
    }
    return [won, all];
}

async function main() {
    const today = Math.floor(Date.now() / DAY) * DAY;
    const from = today - 30 * DAY;
    const middle = new Date(today - 15 * DAY);
    const [year, month] = [middle.getUTCFullYear(), middle.getUTCMonth() + 1];
    const series = (await (await fetch('https://prop.kc2g.com/api/essn.json?days=40')).json())['24h'];
    const byDay = new Map();
    for (const { time, ssn } of series) byDay.set(iso(time * 1000), [...(byDay.get(iso(time * 1000)) || []), ssn]);
    const mean = (day) => { const v = byDay.get(day); return v ? v.reduce((a, b) => a + b) / v.length : null; };
    const inputs = {
        'number of the month': () => 50,
        'effective number of the day': mean,
        'effective number, day before': (day) => byDay.get(iso(Date.parse(day) - DAY))?.at(-1) ?? null,
    };

    const jobs = [];
    for (const [qth, [lat, lng]] of Object.entries(SQUARES)) {
        for (const [region, places] of Object.entries(REGION_PLACES)) {
            places.forEach(([a, b], i) => {
                if (bearingDistance(lat, lng, a, b).km < 400) return;
                for (const ssn of NUMBERS) jobs.push({ key: `${qth}|${region}|${i}|${ssn}`, path: { from: { lat, lng }, to: { lat: a, lng: b }, year, month, ssn } });
            });
        }
    }
    const file = JSON.parse(fs.readFileSync(new URL(`../static/vendor/voacap/data/month-${String(month).padStart(2, '0')}.json`, import.meta.url)));
    const results = {};
    const count = Math.max(1, os.cpus().length - 2);
    const engine = Promise.all(Array.from({ length: count }, (_, i) => new Promise((resolve, reject) => {
        const w = new Worker(fileURLToPath(import.meta.url), { workerData: { file, jobs: jobs.filter((_, k) => k % count === i) } });
        w.on('message', ({ key, values }) => { results[key] = values; });
        w.on('error', reject);
        w.on('exit', resolve);
    })));
    const wspr = await Promise.all(Object.values(SQUARES).map((at) => openings(at, iso(from), iso(today))));
    await engine;

    const limit = snrLimit('none');
    const memo = new Map();
    const best = (qth, region, band, hour, ssn) => {
        const key = `${qth}|${region}|${band}|${hour}|${ssn}`;
        if (!memo.has(key)) {
            const at = (BANDS.indexOf(band) * HOURS + hour) * 3;
            memo.set(key, Math.max(...REGION_PLACES[region].map((_, i) => results[`${qth}|${region}|${i}|${ssn}`])
                .filter(Boolean).map((v) => chanceOf(v[at] / 10, v[at + 1] / 10, v[at + 2] / 10, limit))));
        }
        return memo.get(key);
    };
    const chance = (c, number) => {
        const ssn = Math.min(NUMBERS.at(-1), Math.max(0, number));
        const i = Math.min(NUMBERS.length - 2, NUMBERS.findLastIndex((n) => n <= ssn));
        const part = (ssn - NUMBERS[i]) / (NUMBERS[i + 1] - NUMBERS[i]);
        const hour = Math.floor(c.slot / 2);
        return best(c.qth, c.region, c.band, hour, NUMBERS[i]) * (1 - part) + best(c.qth, c.region, c.band, hour, NUMBERS[i + 1]) * part;
    };

    // One entry per path and half hour, with the days on which the area was active on the band.
    const cells = new Map();
    Object.keys(SQUARES).forEach((qth, i) => {
        const active = new Set();
        const open = new Set();
        for (const [day, slot, band, region, n, margin] of wspr[i]) {
            const key = `${day}|${slot}|${WSPR_BANDS[band]}`;
            active.add(key);
            if (region && Number(n) >= 2 && margin >= MIN_MARGIN) open.add(`${key}|${region}`);
        }
        for (const key of active) {
            const [day, slot, band] = key.split('|');
            for (const region of Object.keys(REGION_PLACES)) {
                const id = `${qth}|${slot}|${band}|${region}`;
                if (!cells.has(id)) cells.set(id, { qth, slot: Number(slot), band, region, days: [] });
                cells.get(id).days.push({ day, open: open.has(`${key}|${region}`) });
            }
        }
    });
    const changing = [...cells.values()].filter((c) => c.days.length >= MIN_DAYS && c.days.some((d) => d.open) && c.days.some((d) => !d.open));
    console.log(`${iso(from)} to ${iso(today - DAY)}, ${changing.length} paths and half hours that changed between days`);

    let skill = 0;
    for (const [name, input] of Object.entries(inputs)) {
        const sums = Object.fromEntries(Object.keys(GROUPS).map((g) => [g, [0, 0]]));
        for (const c of changing) {
            const days = c.days.map((d) => ({ ...d, number: input(d.day) })).filter((d) => d.number !== null)
                .map((d) => ({ open: d.open, chance: chance(c, d.number) }));
            const [won, all] = pairs(days);
            for (const [group, bands] of Object.entries(GROUPS)) {
                if (!bands.includes(c.band)) continue;
                sums[group][0] += won;
                sums[group][1] += all;
            }
        }
        if (name === 'effective number of the day') skill = sums.all[0] / sums.all[1];
        console.log(`  ${name.padEnd(30)} ${Object.entries(sums).map(([g, [won, all]]) => `${g} ${(won / all).toFixed(3)}`).join(', ')}`);
    }
    process.exit(skill > MIN_SKILL ? 0 : 1);
}

if (isMainThread) await main();
