import { describe, expect, it } from 'vitest';
import { buildModel, dayMark, likelyReason, readingAt, todayMark } from '../static/home-compare.js';

// Rules of the "vs Home" view (docs/plans/2026-12-25-2126-…-plan.md, Limits and
// Reasons). The measured numbers are the plan's appendix (2026-12-25).

const JO32 = { grid4: 'JO32', lat: 52.5, lng: 7 };
const JM19 = { grid4: 'JM19', lat: 39.5, lng: 3 };
const JO69 = { grid4: 'JO69', lat: 59.5, lng: 13 };
const NOW = Date.UTC(2026, 11, 25, 12, 0);

const flat = (v) => new Array(48).fill(v);
const at = (values) => { const c = flat(0); for (const [s, v] of Object.entries(values)) c[s] = v; return c; };

// A curve with a given value at `slot`, daily peak and daily total.
function measured(slot, value, peak, day) {
    const c = flat(0);
    c[slot] = value;
    const peakSlot = (slot + 24) % 48;
    let rest = day - value;
    if (value !== peak) { c[peakSlot] = peak; rest -= peak; }
    const others = 48 - (value === peak ? 1 : 2);
    for (let i = 0; i < 48; i += 1) if (i !== slot && i !== peakSlot) c[i] = rest / others;
    return c;
}

// paths: { '20m NA': [hereCurve, homeCurve] }; totals add a filler path so that
// both places reach the given totals over all bands and regions.
function payload(paths, { totals, covered = flat(28) } = {}) {
    const list = Object.entries(paths).map(([k, [here, home]]) => {
        const [band, region] = k.split(' ');
        return { band, region, here, home };
    });
    if (totals) {
        const total = (side) => list.reduce((n, p) => n + p[side].reduce((a, b) => a + b, 0), 0);
        list.push({
            band: '15m', region: 'EU',
            here: flat((totals[0] - total('here')) / 48), home: flat((totals[1] - total('home')) / 48),
        });
    }
    return { covered_days: covered, paths: list };
}
const swap = (p) => ({ ...p, paths: p.paths.map((x) => ({ ...x, here: x.home, home: x.here })) });

const jm19 = buildModel(payload({
    '20m NA': [measured(42, 653.6, 3566.6, 35862), measured(42, 111.4, 13822.7, 146320)],
    '40m NA': [measured(1, 1861.6, 3791.6, 61292), measured(1, 4409, 5055.8, 108270)],
}, { totals: [967395, 4442809] }));
const jo69 = buildModel(payload({
    '20m NA': [measured(42, 23.9, 1352.9, 13335), measured(42, 111.4, 13822.7, 146320)],
    '40m JA': [measured(42, 67.6, 165.3, 2653), measured(42, 298.2, 423.4, 5443)],
    '40m NA': [measured(1, 123.9, 365.8, 5785), measured(1, 4409, 5055.8, 108270)],
}, { totals: [586332, 4114118] }));

describe('readings on measured data', () => {
    it('AE1: 20m to North America at 21:00 UTC is much stronger from JM19', () => {
        expect(readingAt(jm19, '20m', 'NA', 42)).toMatchObject({ kind: 'more', strong: true });
    });

    it('AE2: the same path from JO69 is nearly closed at both places', () => {
        expect(readingAt(jo69, '20m', 'NA', 42).kind).toBe('closed');
    });

    it('AE3: from JO69, 40m is stronger to Japan and weaker to North America over the day', () => {
        expect(dayMark(jo69, '40m', 'JA')).toBe('stronger');
        expect(dayMark(jo69, '40m', 'NA')).toBe('weaker');
    });

    it('AE8: 40m to North America at 00:30 UTC is stronger from JM19 although its own peak share is lower', () => {
        const r = readingAt(jm19, '40m', 'NA', 1);
        expect(r).toMatchObject({ kind: 'more', strong: false });
        expect(r.here).toBeCloseTo(1861.6, 1);
        expect(Math.round(r.home)).toBe(960);
    });
});

describe('silence', () => {
    // Equal totals, so nothing is scaled. 100 reports at home, none here.
    const silent = (hereOnBand) => buildModel(payload({
        '20m NA': [flat(0), at({ 10: 100, 11: 100 })],
        '20m EU': [at({ 10: hereOnBand }), at({ 10: 1000 })],
        '40m EU': [at({ 10: 1200 - hereOnBand }), flat(0)],
    }));

    it('AE4: no reports on a busy band means weaker', () => {
        expect(readingAt(silent(1000), '20m', 'NA', 10)).toMatchObject({ kind: 'less', strong: true });
        expect(dayMark(silent(1000), '20m', 'NA')).toBe('weaker');
    });

    it('AE7: no reports on a band that hardly anybody uses is unknown, also for the whole day', () => {
        expect(readingAt(silent(10), '20m', 'NA', 10).kind).toBe('unknown');
        expect(dayMark(silent(10), '20m', 'NA')).toBe(null);
    });

    // Factor 0.1425; `band` is the ratio of the band totals.
    const thin = (home, band) => payload({
        '20m NA': [flat(0), at({ 10: home })],
        '20m EU': [at({ 20: 1000 * band }), at({ 20: 1000 - home })],
    }, { totals: [14250, 100000] });

    it('judges silence on raw counts, so a scaled-down home cannot look closed', () => {
        expect(readingAt(buildModel(thin(30, 0.1425)), '20m', 'NA', 10).kind).toBe('unknown');
        expect(readingAt(buildModel(thin(20, 0.5)), '20m', 'NA', 10).kind).toBe('less');
        expect(readingAt(buildModel(swap(thin(30, 0.1425))), '20m', 'NA', 10).kind).toBe('unknown');
        expect(readingAt(buildModel(swap(thin(20, 0.5))), '20m', 'NA', 10).kind).toBe('more');
    });

    it('is nearly closed when both places are silent, and for a path nobody has', () => {
        const m = buildModel(payload({ '20m NA': [at({ 10: 4 }), at({ 10: 4 })], '20m EU': [flat(50), flat(50)] }));
        expect(readingAt(m, '20m', 'NA', 10).kind).toBe('closed');
        expect(readingAt(m, '160m', 'AN', 10).kind).toBe('closed');
    });
});

describe('limits', () => {
    // Equal totals: `rest` balances the two places on another band.
    const pair = (here, home) => buildModel(payload({
        '20m NA': [flat(here), flat(home)],
        '40m EU': [flat(1000 - here), flat(1000 - home)],
    }));

    it('starts "different" at exactly 1.5 and "strong" at exactly 3', () => {
        expect(readingAt(pair(14, 9), '20m', 'NA', 0)).toMatchObject({ kind: 'more', strong: false });
        expect(readingAt(pair(13.9, 9), '20m', 'NA', 0).kind).toBe('same');
        expect(readingAt(pair(29, 9), '20m', 'NA', 0)).toMatchObject({ kind: 'more', strong: true });
        expect(readingAt(pair(9, 14), '20m', 'NA', 0)).toMatchObject({ kind: 'less', strong: false });
        expect(readingAt(pair(9, 29), '20m', 'NA', 0)).toMatchObject({ kind: 'less', strong: true });
    });

    it('does not call a busy path closed at 3% of its peak', () => {
        // 275 against 126, both under 3% of their peak.
        const m = buildModel(payload({
            '20m NA': [at({ 0: 275, 20: 10000 }), at({ 0: 126, 20: 10149 })],
        }));
        expect(readingAt(m, '20m', 'NA', 0).kind).toBe('more');
        const small = buildModel(payload({
            '20m NA': [at({ 0: 28, 20: 10000 }), at({ 0: 10, 20: 10018 })],
        }));
        expect(readingAt(small, '20m', 'NA', 0).kind).toBe('closed');
    });

    it('counts a place without any report all day as nearly closed', () => {
        // Home has 95 reports at 0.6% of its peak on a busy band.
        const p = payload({
            '15m NA': [flat(0), at({ 22: 95.3, 30: 14815 })], '15m AF': [flat(500), flat(500)],
        }, { totals: [586332, 4114118] });
        expect(readingAt(buildModel(p), '15m', 'NA', 22).kind).toBe('closed');
        expect(readingAt(buildModel(swap(p)), '15m', 'NA', 22).kind).toBe('closed');
        expect(readingAt(buildModel(p), '15m', 'NA', 30)).toMatchObject({ kind: 'less', strong: true });
    });

    it('holds each limit on both sides', () => {
        const kind = (here, home) => readingAt(buildModel(payload({
            '20m NA': [here, home], '20m EU': [flat(5000), flat(5000)],
        })), '20m', 'NA', 0).kind;
        // Silent below 5 raw reports.
        expect(kind(at({ 0: 4.9 }), at({ 0: 4.9 }))).toBe('closed');
        expect(kind(at({ 0: 5, 9: 5 }), at({ 0: 5, 9: 5 }))).toBe('same');
        // Nearly closed below 3% of the peak ...
        expect(kind(at({ 0: 29, 9: 1000 }), at({ 0: 10, 9: 1000 }))).toBe('closed');
        expect(kind(at({ 0: 30, 9: 999 }), at({ 0: 10, 9: 1000 }))).toBe('more');
        // ... and below 30 scaled reports.
        expect(kind(at({ 0: 29, 9: 5000 }), at({ 0: 10, 9: 5019 }))).toBe('closed');
        expect(kind(at({ 0: 30, 9: 5000 }), at({ 0: 10, 9: 5020 }))).toBe('more');
    });

    it('marks the whole day from a factor of 2 and 50 reports', () => {
        const mark = (here, home) => dayMark(buildModel(payload({
            '20m NA': [at({ 0: here }), at({ 0: home })], '20m EU': [at({ 0: 9000 - here }), at({ 0: 9000 - home })],
        })), '20m', 'NA');
        expect(mark(200, 100)).toBe('stronger');
        expect(mark(199, 100)).toBe(null);
        expect(mark(100, 200)).toBe('weaker');
        expect(mark(50, 25)).toBe('stronger');
        expect(mark(49, 24)).toBe(null);
    });

    it('needs 3 covered days per slot', () => {
        const p = payload({ '20m NA': [flat(100), flat(100)] }, { covered: at({ 0: 2, 1: 3 }) });
        expect(readingAt(buildModel(p), '20m', 'NA', 0).kind).toBe('unknown');
        expect(readingAt(buildModel(p), '20m', 'NA', 1).kind).toBe('same');
    });

    it('is unknown everywhere when one place has no reports at all', () => {
        const p = payload({ '20m NA': [flat(0), flat(100)] });
        for (const m of [buildModel(p), buildModel(swap(p)), buildModel({ paths: [] })]) {
            expect(readingAt(m, '20m', 'NA', 0)).toEqual({ kind: 'unknown', strong: false, here: null, home: null });
            expect(dayMark(m, '20m', 'NA')).toBe(null);
        }
    });

    it('scales with every path, also with one that is silent in the chosen slot', () => {
        const paths = { '20m NA': [flat(100), flat(100)] };
        expect(readingAt(buildModel(payload(paths)), '20m', 'NA', 0).kind).toBe('same');
        paths['10m EU'] = [flat(0), at({ 30: 48 * 200 })];
        // Home now has three times the activity: the same 100 reports count more here.
        expect(readingAt(buildModel(payload(paths)), '20m', 'NA', 0)).toMatchObject({ kind: 'more' });
    });

    it('mirrors every reading and day mark when the two places are exchanged', () => {
        const mirror = { more: 'less', less: 'more', same: 'same', closed: 'closed', unknown: 'unknown' };
        const dayMirror = { stronger: 'weaker', weaker: 'stronger', null: null };
        let seed = 7;
        const rnd = () => { seed = (seed * 16807) % 2147483647; return seed / 2147483647; };
        const curve = (level) => Array.from({ length: 48 }, () => Math.round(level * rnd() ** 4 * 10) / 10);
        const paths = {};
        for (const band of ['80m', '20m', '10m']) {
            for (const region of ['NA', 'JA', 'EU', 'AF']) paths[`${band} ${region}`] = [curve(300 * rnd()), curve(2000 * rnd())];
        }
        const p = payload(paths);
        const m = buildModel(p);
        const x = buildModel(swap(p));
        const seen = new Set();
        for (const key of Object.keys(paths)) {
            const [band, region] = key.split(' ');
            expect(dayMark(x, band, region)).toBe(dayMirror[dayMark(m, band, region)]);
            for (let s = 0; s < 48; s += 1) {
                const a = readingAt(m, band, region, s);
                const b = readingAt(x, band, region, s);
                seen.add(a.kind);
                expect([b.kind, b.strong]).toEqual([mirror[a.kind], a.strong]);
            }
        }
        expect(seen.size).toBe(5);
    });
});

describe('todayMark', () => {
    it('AE5: marks a path far below or above its normal', () => {
        expect(todayMark({ expected: 40, expected_spots: 1 })).toBe('below');
        expect(todayMark({ expected: 40, expected_spots: 80 })).toBe('above');
        expect(todayMark({ expected: 0, expected_spots: 12 })).toBe('above');
        expect(todayMark({ expected: 40, expected_spots: 41 })).toBe(null);
    });

    it('starts at a factor of 1.5 and at 10 reports', () => {
        expect(todayMark({ expected: 20, expected_spots: 30 })).toBe('above');
        expect(todayMark({ expected: 20, expected_spots: 29 })).toBe(null);
        expect(todayMark({ expected: 30, expected_spots: 20 })).toBe('below');
        expect(todayMark({ expected: 30, expected_spots: 21 })).toBe(null);
        expect(todayMark({ expected: 10, expected_spots: 0 })).toBe('below');
        expect(todayMark({ expected: 9.9, expected_spots: 0 })).toBe(null);
    });

    it('stays silent on small counts and without a normal', () => {
        expect(todayMark({ expected: 6, expected_spots: 0 })).toBe(null);
        expect(todayMark({ spot_count: 50 })).toBe(null);
        expect(todayMark(undefined)).toBe(null);
    });
});

describe('likelyReason', () => {
    const reason = (here, band, region, slot, kind) => likelyReason(here, JO32, band, region, slot, kind, NOW);

    it('AE1 gets the latitude reason in December', () => {
        expect(reason(JM19, '20m', 'NA', 42, 'more')).toMatch(/^Likely because JM19 is about 13° nearer to the equator/);
    });

    it('names the distance when a region is at least 1000 km nearer', () => {
        expect(reason(JM19, '40m', 'AF', 2, 'more')).toBe('Likely because Africa is about 1,240 km nearer to JM19 than to JO32.');
        // South America is just under 1000 km nearer: latitude explains it.
        expect(reason(JM19, '20m', 'SA', 42, 'more')).toContain('equator');
    });

    it('names daylight on the high bands and darkness on the low bands', () => {
        // 14:45 UTC in mid-December: the sun is down at JO69 and still up at JO32.
        expect(reason(JO69, '20m', 'NA', 29, 'less')).toContain('the sun is up at JO32 but down at JO69');
        expect(reason(JO69, '80m', 'NA', 29, 'more')).toContain('it is dark at JO69 but light at JO32');
        expect(reason(JO69, '30m', 'NA', 29, 'less')).not.toMatch(/sun|dark/);
    });

    it('names the place nearer to the equator in the south, from 5 degrees on', () => {
        const spot = (grid4, lat) => ({ grid4, lat, lng: 145 });
        const melbourne = spot('QF22', -37.5);
        const text = (other, kind) => likelyReason(melbourne, other, '30m', 'VK', 2, kind, NOW);
        expect(text(spot('QH22', -17.5), 'less')).toMatch(/^Likely because QH22 is about 20° nearer/);
        expect(text(spot('QH22', -17.5), 'more')).toBe('');
        expect(text(spot('QF27', -32.5), 'less')).toContain('about 5° nearer');
        expect(text(spot('QF26', -33.5), 'less')).toBe('');
    });

    it('gives no reason that points the wrong way, and none without a difference', () => {
        expect(reason(JM19, '20m', 'NA', 42, 'less')).toBe('');
        expect(reason(JO69, '80m', 'NA', 29, 'less')).toBe('');
        for (const kind of ['same', 'closed', 'unknown']) expect(reason(JM19, '20m', 'NA', 42, kind)).toBe('');
    });

    it('does not use the distance to the region that contains a place', () => {
        const far = { grid4: 'KM72', lat: 32.5, lng: 35 };
        expect(likelyReason(JO32, far, '40m', 'EU', 2, 'more', NOW)).toBe('');
    });
});
