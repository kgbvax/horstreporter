import fs from 'node:fs';
import { describe, expect, it } from 'vitest';
import { runDeck } from '../static/vendor/voacap/engine/voacap.js';
import { WSPR_REGIONS, regionForLatLng } from '../static/utils.js';
import {
    BEARING_COUNT, DISTANCES_KM, FORECAST_BANDS, HOURS, LEVELS, POINT_COUNT, POINT_VALUES, REGION_PLACES,
    bearingDistance, chanceAt, chanceField, chanceOf, destination, engineData, gridPoints, levelOf, locate,
    newForecast, pathDeck, putPoint, regionChance, runPoint, snrLimit,
} from '../static/voacap-model.js';

const near = (v, want, by) => expect(Math.abs(v - want)).toBeLessThan(by);

// A forecast whose chance is 1 or 0: open(point, band, hour).
function fake(open, place = { lat: 52.5, lng: 7 }) {
    const f = { ...newForecast({ ...place, year: 2027, month: 1, ssn: 50 }), step: 1 };
    const { coarse, rest } = gridPoints(place.lat, place.lng);
    for (const p of [...coarse, ...rest]) {
        const values = new Int16Array(POINT_VALUES);
        for (let b = 0; b < FORECAST_BANDS.length; b += 1) {
            for (let h = 0; h < HOURS; h += 1) values.set([open(p, FORECAST_BANDS[b], h) ? 900 : -900, 50, 50], (b * HOURS + h) * 3);
        }
        putPoint(f, p.index, values);
    }
    return f;
}

describe('grid', () => {
    it('goes to a point and back, also over the date line and a pole', () => {
        for (const [lat, lng] of [[52.5, 7], [-17, 179.5], [88, -40], [-60, -179]]) {
            for (let b = 5; b < 360; b += 50) {
                for (const km of DISTANCES_KM) {
                    const p = destination(lat, lng, b, km);
                    expect(Math.abs(p.lng)).toBeLessThanOrEqual(180);
                    const back = bearingDistance(lat, lng, p.lat, p.lng);
                    near(back.km, km, 1);
                    near(Math.abs(((back.bearing - b + 540) % 360) - 180), 0, 0.5);
                }
            }
        }
    });
    it('has each point once, the coarse ones first', () => {
        const { coarse, rest } = gridPoints(52.5, 7);
        expect(new Set([...coarse, ...rest].map((p) => p.index)).size).toBe(POINT_COUNT);
        expect(coarse).toHaveLength(BEARING_COUNT / 2 * Math.ceil(DISTANCES_KM.length / 2));
    });
    it.each([1, 2])('finds the neighbours with step %i', (step) => {
        const coarse = new Set(gridPoints(52.5, 7).coarse.map((p) => p.index));
        for (let bearing = -10; bearing <= 370; bearing += 7) {
            for (let km = 160; km < 20015; km += 313) {
                const index = [];
                const weight = [];
                expect(locate(step, bearing, km, index, weight)).toBe(true);
                near(weight.reduce((a, b) => a + b), 1, 1e-9);
                expect(weight.every((w) => w >= 0)).toBe(true);
                expect(index.every((i) => i >= 0 && i < POINT_COUNT && (step === 1 || coarse.has(i)))).toBe(true);
            }
        }
        expect(locate(step, 10, 100, [], [])).toBe(false);
    });
    it('is continuous at the date line and near the far side of the earth', () => {
        const f = fake((p) => p.lat > 0, { lat: -17, lng: 178 });
        const field = chanceField(f, '20m', 12, 13);
        near(chanceAt(f, field, 10, 179.99), chanceAt(f, field, 10, -179.99), 0.02);
        near(chanceAt(f, field, 17, -2.1), chanceAt(f, field, 17, -1.9), 0.1);
    });
});

describe('chance', () => {
    it('is 50% at the median and follows the spread of each side', () => {
        near(chanceOf(13, 10, 5, 13), 0.5, 1e-6);
        near(chanceOf(23, 10, 5, 13), 0.9, 0.001); // the worst tenth lies 10 dB lower
        near(chanceOf(8, 10, 5, 13), 0.1, 0.001);
    });
    it('uses the signal filter of the page', () => {
        expect(snrLimit('none', NaN)).toBe(13);
        expect(snrLimit('cw', -15)).toBe(19);
        expect(snrLimit('ssb', 0)).toBe(34);
        expect(snrLimit('ssb', NaN)).toBe(13);
    });
    it('interpolates between the hours, also at midnight', () => {
        const f = fake((_p, band, h) => band === '20m' && h === 23);
        near(chanceField(f, '20m', 23.25, 13)[0], 0.75, 1e-6);
        near(chanceField(f, '20m', -0.5, 13)[0], 0.5, 1e-6);
        expect(chanceField(f, '20m', 24, 13)[0]).toBeLessThan(0.01);
        expect(chanceField(f, '6m', 12, 13)).toBeNull();
    });
    it('has three levels, and none next to the station', () => {
        expect([0.9, 0.7, 0.5, 0.3, 0.2].map(levelOf)).toEqual([2, 2, 1, 1, LEVELS.unlikely]);
        expect(levelOf(null)).toBeNull();
        const f = fake(() => true);
        expect(chanceAt(f, chanceField(f, '20m', 1, 13), 52.6, 7.2)).toBeNull();
    });
});

describe('regions', () => {
    it('have places in the region that the page gives them', () => {
        expect(Object.keys(REGION_PLACES)).toEqual(WSPR_REGIONS);
        for (const [region, places] of Object.entries(REGION_PLACES)) {
            for (const [lat, lng] of places) expect(`${lat} ${lng} ${regionForLatLng(lat, lng)}`).toBe(`${lat} ${lng} ${region}`);
        }
    });
    it('are as open as the best place', () => {
        const f = fake((p) => p.lng < -100 && p.lat > 20);
        const field = chanceField(f, '20m', 12, 13);
        expect(regionChance(f, field, 'NA')).toBeGreaterThan(0.9);
        expect(regionChance(f, field, 'AF')).toBeLessThan(0.1);
    });
});

describe('one path through the engine', () => {
    it('opens 20m from Germany to New York by day only', () => {
        const data = engineData(JSON.parse(fs.readFileSync('static/vendor/voacap/data/month-01.json', 'utf8')));
        const path = { from: { lat: 52.5, lng: 7 }, to: { lat: 40.7, lng: -74 }, year: 2027, month: 1, ssn: 53 };
        const v = runPoint(runDeck, data, path, new Int16Array(POINT_VALUES));
        const chance = (band, hour) => {
            const i = (FORECAST_BANDS.indexOf(band) * HOURS + hour) * 3;
            return chanceOf(v[i] / 10, v[i + 1] / 10, v[i + 2] / 10, 13);
        };
        expect(chance('20m', 15)).toBeGreaterThan(0.5);
        expect(chance('20m', 3)).toBeLessThan(0.05);
        expect(chance('40m', 3)).toBeGreaterThan(0.6);
    });
    it('writes west and south into the input', () => {
        const deck = pathDeck({ from: { lat: -1.5, lng: -70 }, to: { lat: 2, lng: 179.999 }, year: 2027, month: 1, ssn: 52.6 });
        expect(deck).toContain('CIRCUIT    1.50S    70.00W     2.00N   180.00E');
        expect(deck).toContain('SUNSPOT     53.');
    });
});
