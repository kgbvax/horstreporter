import { describe, expect, it } from 'vitest';
import { blockOf, blockState, canProveSilence, compareBlocks } from '../static/forecast-diff.js';
import { FORECAST_BANDS, HOURS, POINT_VALUES, chanceField, gridPoints, newForecast, putPoint } from '../static/voacap-model.js';

describe('the state of a block', () => {
    const heard = { reports: 3, best: 20 };
    const base = { low: 0.8, high: 0.9, heard: null, limit: 13, far: 8, proof: true };
    it.each([
        ['likely and heard', { heard }, 'as'],
        ['only a part is possible, and heard', { low: 0.1, high: 0.4, heard }, 'as'],
        ['unlikely and heard', { low: 0, high: 0.2, heard }, 'better'],
        ['one report alone can be wrong', { low: 0, high: 0.2, heard: { reports: 1, best: 20 } }, ''],
        ['likely, active, silent', {}, 'missing'],
        ['only a part is likely', { low: 0.6 }, ''],
        ['too few stations there', { far: 4 }, ''],
        ['no proof', { proof: false }, ''],
        ['heard, but below the signal filter', { heard: { reports: 9, best: 12 } }, ''],
        ['unlikely and silent', { low: 0, high: 0.1 }, ''],
        ['next to the station', { low: null, high: null, heard }, ''],
    ])('%s', (_name, change, want) => expect(blockState({ ...base, ...change })).toBe(want));
});

describe('blocks', () => {
    it('have the anchors of the server', () => {
        // stationBlockAnchor in Go; 180 squares per axis, 6 per block.
        for (const [square, anchor] of [['AA00', 'AA00'], ['AA55', 'AA00'], ['AA66', 'AA66'], ['JO32', 'JN08'], ['RR99', 'RR44']]) {
            expect([square, blockOf(square)]).toEqual([square, anchor]);
        }
        expect(blockOf('jo3')).toBe('');
    });
    it('silence needs complete counts, a feed on time and own stations', () => {
        const answer = { feed_lag_seconds: 0, activity: { known: true, near: { '20m': 5 }, blocks: {} } };
        expect(canProveSilence(answer, '20m')).toBe(true);
        expect(canProveSilence(answer, '15m')).toBe(false);
        expect(canProveSilence({ ...answer, feed_lag_seconds: 600 }, '20m')).toBe(false);
        expect(canProveSilence({ ...answer, activity: { ...answer.activity, known: false } }, '20m')).toBe(false);
        expect(canProveSilence({}, '20m')).toBe(false);
    });
    it('compares the forecast with the answer of the server', () => {
        const f = { ...newForecast({ lat: 52.5, lng: 7, year: 2027, month: 1, ssn: 50 }), step: 1 };
        const { coarse, rest } = gridPoints(52.5, 7);
        for (const p of [...coarse, ...rest]) { // open to the west only
            const v = new Int16Array(POINT_VALUES);
            for (let i = 0; i < FORECAST_BANDS.length * HOURS; i += 1) v.set([p.lng < -20 ? 900 : -900, 50, 50], i * 3);
            putPoint(f, p.index, v);
        }
        const band = (reports, best) => [{ band: '20m', reports, best_snr: best }, { band: '15m', reports: 50, best_snr: 20 }];
        const answer = {
            feed_lag_seconds: 0,
            squares: [{ square: 'FN31', bands: band(3, -10) }, { square: 'PM95', bands: band(1, -5) }, { square: 'PM94', bands: band(1, -24) },
                { square: 'OL72', bands: [{ band: '15m', reports: 50, best_snr: 20 }] }],
            activity: { known: true, near: { '20m': 9 }, blocks: { [blockOf('FN31')]: { '20m': 9 }, [blockOf('EM12')]: { '20m': 6 }, [blockOf('GG66')]: { '20m': 2 }, [blockOf('OL72')]: { '20m': 9 } } },
        };
        const got = compareBlocks({ forecast: f, field: chanceField(f, '20m', 12, 13), band: '20m', limit: 13, answer });
        expect(Object.fromEntries(got.map((b) => [b.block, b.state]))).toEqual({
            [blockOf('FN31')]: 'as', [blockOf('PM95')]: 'better', [blockOf('EM12')]: 'missing',
        });
        expect(got.find((b) => b.block === blockOf('FN31'))).toMatchObject({ lat: 36, lng: -84 });
    });
});
