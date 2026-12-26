// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { __test, geomagView, setGeomagVisible } from './geomag.js';

const FROM = Date.UTC(2026, 11, 24, 12) / 1000;
const kp = (value, level, preliminary = true, from = FROM) => ({ value, level, from, to: from + 10800, preliminary });
const answer = (current, recent = [current]) => ({ available: true, source: 'GFZ Potsdam', kp: current, recent });

describe('geomagView', () => {
    it('names value, level and interval', () => {
        const v = geomagView(answer(kp(0.3, 'quiet')), 0, 0);
        expect(v).toMatchObject({ value: 'Kp 0.3', level: 'quiet', tone: '', source: 'GFZ Potsdam' });
        expect(v.title).toContain('12:00–15:00 UTC: Kp 0.3, quiet, preliminary');
    });

    it('marks active and storm values, and preliminary bars', () => {
        const v = geomagView(answer(kp(6, 'storm'), [kp(3, 'unsettled', false), kp(4, 'active', false), kp(6, 'storm')]), 0, 0);
        expect(v.tone).toBe('danger');
        expect(v.bars.map((b) => b.tone)).toEqual(['', 'warn', 'danger']);
        expect(v.bars.map((b) => b.preliminary)).toEqual([false, false, true]);
        expect(v.bars.map((b) => b.height)).toEqual([33, 44, 67]);
        expect(v.bars[0].title).not.toContain('preliminary');
    });

    it('shows a bar for Kp 0', () => {
        expect(geomagView(answer(kp(0, 'quiet')), 0, 0).bars[0].height).toBeGreaterThan(0);
    });

    it('is null without a value and when the answer is old', () => {
        expect(geomagView(null, 0, 0)).toBe(null);
        expect(geomagView({ available: false }, 0, 0)).toBe(null);
        expect(geomagView(answer(kp(1, 'quiet')), 0, 6 * 3600_000 + 1)).toBe(null);
    });
});

describe('the dock line', () => {
    const line = () => document.getElementById('cond-geomag');
    const flush = () => vi.advanceTimersByTimeAsync(0);
    const respond = (data) => ({ ok: true, json: async () => data });

    beforeEach(() => {
        vi.useFakeTimers();
        document.body.innerHTML = '<div id="cond-geomag" hidden></div>';
        Object.assign(__test.runtime, { data: null, receivedAt: 0, triedAt: 0 });
        vi.stubGlobal('fetch', vi.fn(async () => respond(answer(kp(5.3, 'storm')))));
        vi.spyOn(console, 'warn').mockImplementation(() => {});
    });
    afterEach(() => {
        setGeomagVisible(false);
        vi.useRealTimers();
        vi.unstubAllGlobals();
        vi.restoreAllMocks();
    });

    it('draws value, bars and source, and polls every 10 minutes only while visible', async () => {
        setGeomagVisible(true);
        await flush();
        expect(line().hidden).toBe(false);
        expect(line().querySelector('.geomag-value').textContent).toBe('Kp 5.3 storm');
        expect(line().querySelectorAll('.geomag-bar.is-danger.is-preliminary')).toHaveLength(1);
        expect(line().querySelector('a').textContent).toBe('GFZ Potsdam');
        await vi.advanceTimersByTimeAsync(9 * 60_000);
        expect(fetch).toHaveBeenCalledTimes(1);
        await vi.advanceTimersByTimeAsync(60_000);
        expect(fetch).toHaveBeenCalledTimes(2);
        setGeomagVisible(false);
        await vi.advanceTimersByTimeAsync(3600_000);
        expect(fetch).toHaveBeenCalledTimes(2);
    });

    it('reuses a recent answer when the dock opens again', async () => {
        setGeomagVisible(true);
        await flush();
        setGeomagVisible(false);
        setGeomagVisible(true);
        await flush();
        expect(fetch).toHaveBeenCalledTimes(1);
    });

    it('stays hidden without data and tries again after a minute', async () => {
        fetch.mockImplementationOnce(async () => ({ ok: false, status: 502 }));
        setGeomagVisible(true);
        await flush();
        expect(line().hidden).toBe(true);
        await vi.advanceTimersByTimeAsync(60_000);
        expect(fetch).toHaveBeenCalledTimes(2);
        expect(line().hidden).toBe(false);
    });

    it('keeps the last value after a failed read and drops it after 6 hours', async () => {
        setGeomagVisible(true);
        await flush();
        fetch.mockImplementation(async () => { throw new Error('down'); });
        await vi.advanceTimersByTimeAsync(3600_000);
        expect(line().hidden).toBe(false);
        await vi.advanceTimersByTimeAsync(5 * 3600_000 + 60_000);
        expect(line().hidden).toBe(true);
    });

    it('does not poll in a hidden tab', async () => {
        vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
        setGeomagVisible(true);
        await vi.advanceTimersByTimeAsync(3600_000);
        expect(fetch).not.toHaveBeenCalled();
    });
});
