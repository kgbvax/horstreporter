import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import fs from 'node:fs';
import path from 'node:path';
import { initHomeCompare, linkHomeCompare, setHomeCompareVisible, shownHomeCompare, __test } from '../static/home-compare-view.js';
import { state, STREAM_QTH_EVENT } from '../static/state.js';

const { runtime, HOME_KEY, PENDING_RETRY_MS, TODAY_RETRY_MS, TICK_MS } = __test;

const page = fs.readFileSync(path.resolve(__dirname, '../static/index.html'), 'utf8');
const panelHtml = new DOMParser().parseFromString(page, 'text/html').getElementById('home-compare-window').outerHTML;

const flat = (v) => new Array(48).fill(v);
const at = (values, base = 0) => { const c = flat(base); for (const [s, v] of Object.entries(values)) c[s] = v; return c; };
const place = (qth, grid4 = qth, extra = {}) => ({
    qth, grid4, approximate: false, radius: 2, squares: 25,
    lat: { JM19: 39.5, JO32: 52.5, JO69: 59.5 }[grid4] ?? 50, lng: { JM19: 3, JO32: 7, JO69: 13 }[grid4] ?? 10,
    width_km: 860, height_km: 560, ...extra,
});

// 20m NA: far more here at 21:00 UTC. 40m NA: AE8 (more, with a lower share of
// its own peak). 15m JA: weaker all day. 10m EU carries the rest, so that home has
// 4.59 times the activity.
function payload({ here = place('JM19'), home = place('JO32') } = {}) {
    const paths = [
        { band: '20m', region: 'NA', here: at({ 42: 653.6, 30: 3566.6 }), home: at({ 42: 111.4, 30: 13822.7 }) },
        { band: '40m', region: 'NA', here: at({ 1: 1861.6, 6: 3791.6 }), home: at({ 1: 4409, 6: 5055.8 }) },
        { band: '15m', region: 'JA', here: at({}, 10), home: at({}, 400) },
        { band: '15m', region: 'EU', here: flat(100), home: flat(400) },
        { band: '17m', region: 'AF', here: flat(0), home: flat(500) },
    ];
    const total = (side) => paths.reduce((n, p) => n + p[side].reduce((a, b) => a + b, 0), 0);
    paths.push({ band: '10m', region: 'EU', here: flat((967395 - total('here')) / 48), home: flat((4442809 - total('home')) / 48) });
    return { pending: false, day: '2026-12-25', normal_days: 28, slot_minutes: 30, here, home, covered_days: flat(28), paths };
}
const LIVE = { cells: [
    { band: '15m', region: 'EU', expected: 40, expected_spots: 1 },
    { band: '40m', region: 'NA', expected: 40, expected_spots: 80 },
    { band: '20m', region: 'JA', spot_count: 50 },
] };

const reply = (status, body) => ({ ok: status === 200, status, json: async () => body });
let compare; // (url) => reply for /api/home_compare
let live;    // (url) => reply for /api/prop_intel/v2
const calls = (part) => fetch.mock.calls.map((c) => String(c[0])).filter((u) => u.includes(part));
const flush = async () => { for (let i = 0; i < 12; i += 1) await Promise.resolve(); };

function installLocalStorage() {
    const store = new Map();
    const mock = { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, String(v)), removeItem: (k) => store.delete(k) };
    Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: mock });
    Object.defineProperty(window, 'localStorage', { configurable: true, value: mock });
}
const text = () => document.getElementById('home-compare-body').textContent;
const cell = (p) => document.querySelector(`.hc-cell[data-path="${p}"]`);
const label = (p) => cell(p).getAttribute('aria-label');
const errorText = () => { const e = document.getElementById('home-compare-error'); return e.hidden ? '' : e.textContent; };

async function goTo(qth) {
    state.streamQth = qth;
    window.dispatchEvent(new CustomEvent(STREAM_QTH_EVENT));
    await flush();
}
async function show() { setHomeCompareVisible(true); await flush(); }
async function setHome(value) {
    document.getElementById('home-qth').value = value;
    document.getElementById('home-compare-form').dispatchEvent(new Event('submit', { cancelable: true }));
    await flush();
}
async function slideTo(localSlot) {
    const s = document.getElementById('home-compare-time');
    s.value = String(localSlot);
    s.dispatchEvent(new Event('input', { bubbles: true }));
    await flush();
}

let offset; // minutes east of UTC
beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(Date.UTC(2026, 11, 25, 21, 10));
    offset = 60;
    vi.spyOn(Date.prototype, 'getTimezoneOffset').mockImplementation(() => -offset);
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    installLocalStorage();
    document.body.innerHTML = `<input id="qth" value="">${panelHtml}`;
    state.streamQth = 'JM19';
    compare = () => reply(200, payload());
    live = () => reply(200, LIVE);
    vi.stubGlobal('fetch', vi.fn(async (url) => (String(url).includes('home_compare') ? compare(String(url)) : live(String(url)))));
    initHomeCompare();
});
afterEach(() => {
    __test.reset();
    state.streamQth = '';
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
});

describe('home setting', () => {
    it('asks for a home and requests nothing without one', async () => {
        await show();
        expect(text()).toContain('Set your home');
        expect(fetch).not.toHaveBeenCalled();
    });

    it('keeps home through a change of the current place and a reload', async () => {
        await show();
        await setHome(' jo32 ');
        expect(localStorage.getItem(HOME_KEY)).toBe('JO32');
        expect(calls('home_compare')).toEqual(['/api/home_compare?qth=JM19&home=JO32']);
        compare = () => reply(200, payload({ here: place('JO69') }));
        await goTo('JO69');
        expect(calls('home_compare').at(-1)).toBe('/api/home_compare?qth=JO69&home=JO32');
        __test.reset();
        document.getElementById('home-qth').value = '';
        await show();
        expect(document.getElementById('home-qth').value).toBe('JO32');
        expect(cell('20m|NA')).not.toBe(null);
    });

    it('AE6: the same place shows what is needed and requests nothing', async () => {
        await show();
        document.getElementById('home-use-current').click();
        await flush();
        expect(text()).toContain('Enter a different place');
        await setHome('JM19AB');
        expect(text()).toContain('Enter a different place');
        expect(fetch).not.toHaveBeenCalled();
    });

    it('a callsign that the server finds in the same square is stored and shows the same text', async () => {
        compare = () => reply(400, { error: 'x', reason: 'same_place' });
        await show();
        await setHome('DL1ABC');
        expect(text()).toContain('Enter a different place');
        expect(document.querySelector('.hc-retry')).toBe(null);
        expect(localStorage.getItem(HOME_KEY)).toBe('DL1ABC');
    });

    it('rejects an invalid home at the field and goes back to the last valid one', async () => {
        await show();
        await setHome('JO32');
        compare = (url) => (url.includes('home=JO32') ? reply(200, payload()) : reply(404, { error: 'x', place: 'home', reason: 'not_found' }));
        await setHome('NOCALL1');
        expect(errorText()).toContain('NOCALL1');
        expect(localStorage.getItem(HOME_KEY)).toBe('JO32');
        expect(cell('20m|NA')).not.toBe(null);
        compare = () => reply(200, payload());
        await setHome('JO33');
        expect(errorText()).toBe('');
    });

    it('clears the message about a rejected home when the view shows again', async () => {
        await show();
        await setHome('JO32');
        compare = (url) => (url.includes('home=JO32') ? reply(200, payload()) : reply(404, { error: 'x', place: 'home', reason: 'not_found' }));
        await setHome('NOCALL1');
        setHomeCompareVisible(false);
        await show();
        expect(errorText()).toBe('');
        expect(document.getElementById('home-qth').value).toBe('JO32');
    });

    it('does not replace a valid home by a current callsign that nobody located', async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        state.streamQth = 'NOCALL1';
        compare = (url) => (url.includes('qth=NOCALL1') ? reply(404, { error: 'x', place: 'qth' })
            : url.includes('home=NOCALL1') ? reply(404, { error: 'x', place: 'home' }) : reply(200, payload()));
        await show();
        document.getElementById('home-use-current').click();
        await flush();
        expect(localStorage.getItem(HOME_KEY)).toBe('JO32');
        await goTo('JM19');
        expect(errorText()).toContain('NOCALL1');
        expect(cell('20m|NA')).not.toBe(null);
    });

    it('stores the current callsign when it is located, or when there is no home to lose', async () => {
        state.streamQth = 'EA6XYZ';
        await show();
        document.getElementById('home-use-current').click();
        expect(localStorage.getItem(HOME_KEY)).toBe('EA6XYZ');
        compare = () => reply(200, payload({ here: place('EA6XYZ', 'JM19') }));
        await setHome('JO32');
        document.getElementById('home-use-current').click();
        expect(localStorage.getItem(HOME_KEY)).toBe('EA6XYZ');
    });

    it('stores the locator of a chosen city, and keeps the home until then', async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        await show();
        live = () => reply(200, { places: [{ name: 'Köln', country: 'DE', locator: 'JO30' }] });
        await setHome('Köln');
        expect(localStorage.getItem(HOME_KEY)).toBe('JO32');
        expect(calls('home=K')).toHaveLength(0);
        await vi.advanceTimersByTimeAsync(0);
        document.querySelector('.place-option').click();
        await flush();
        expect(localStorage.getItem(HOME_KEY)).toBe('JO30');
        expect(document.getElementById('home-qth').value).toBe('JO30');
        expect(calls('home=JO30')).toHaveLength(1);
    });

    it('does not take a half-typed city of the main field, or a city of the home field, as the current place', async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        state.streamQth = 'PAL';
        await show();
        live = () => reply(200, { places: [{ name: 'Berlin', country: 'DE', locator: 'JO62' }] });
        const field = document.getElementById('home-qth');
        field.value = 'Ber';
        field.dispatchEvent(new Event('input', { bubbles: true }));
        await vi.advanceTimersByTimeAsync(300);
        document.getElementById('home-use-current').click();
        expect(localStorage.getItem(HOME_KEY)).toBe('JO32');
        expect(errorText()).toContain('not a locator or a callsign yet');
    });

    it('an empty entry drops a candidate that is still being checked', async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        await show();
        let release;
        compare = (url) => (url.includes('home=DL1ABC')
            ? new Promise((resolve) => { release = () => resolve(reply(200, payload({ home: place('DL1ABC', 'JO51') }))); })
            : reply(200, payload()));
        await setHome('DL1ABC');
        await setHome('');
        release();
        await flush();
        expect(errorText()).toContain('Enter a locator');
        cell('20m|NA').click();
        expect(text()).toContain('Home, JO32');
        expect(localStorage.getItem(HOME_KEY)).toBe('JO32');
    });

    it('shows an error about the current place in the view and keeps home', async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        compare = () => reply(404, { error: 'x', place: 'qth', reason: 'not_found' });
        await show();
        expect(text()).toContain('current place JM19 cannot be located');
        expect(errorText()).toBe('');
        expect(localStorage.getItem(HOME_KEY)).toBe('JO32');
    });

    it('asks for the current place when there is none', async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        state.streamQth = '';
        await show();
        expect(text()).toContain('Enter your current locator');
        expect(document.getElementById('home-use-current').disabled).toBe(true);
        expect(fetch).not.toHaveBeenCalled();
    });

    it('escapes what the server returns as a place name', async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        compare = () => reply(200, payload({ here: place('<img src=x>', 'JM19') }));
        await show();
        expect(document.querySelector('.hc-places img')).toBe(null);
    });
});

describe('loading', () => {
    beforeEach(() => localStorage.setItem(HOME_KEY, 'JO32'));

    it('asks again every 3 seconds while pending, and stops when the dock closes', async () => {
        compare = () => reply(200, { pending: true, here: place('JM19'), home: place('JO32') });
        await show();
        expect(text()).toContain('about 20 seconds');
        await vi.advanceTimersByTimeAsync(PENDING_RETRY_MS);
        expect(calls('home_compare')).toHaveLength(2);
        setHomeCompareVisible(false);
        await vi.advanceTimersByTimeAsync(5 * TICK_MS);
        expect(calls('home_compare')).toHaveLength(2);
        compare = () => reply(200, payload());
        await show();
        expect(cell('20m|NA')).not.toBe(null);
    });

    it('removes the old place at once and ignores its late response', async () => {
        await show();
        let releaseOld;
        compare = () => new Promise((resolve) => { releaseOld = () => resolve(reply(200, payload({ here: place('JN58') }))); });
        await goTo('JN58');
        expect(cell('20m|NA')).toBe(null);
        expect(text()).not.toContain('JM19');
        compare = () => reply(200, payload({ here: place('JO69') }));
        await goTo('JO69');
        releaseOld();
        await flush();
        cell('20m|NA').click();
        expect(text()).toContain('Here, JO69');
        expect(text()).not.toContain('JN58');
    });

    it('shows no place lines for two locators', async () => {
        await show();
        expect(cell('20m|NA')).not.toBe(null);
        expect(document.querySelector('.hc-places').textContent).toBe('');
    });

    it('offers a retry when the data is not available', async () => {
        compare = () => reply(503, { error: 'x' });
        await show();
        expect(text()).toContain('after about a minute');
        compare = () => reply(200, payload());
        document.querySelector('.hc-retry').click();
        await flush();
        expect(cell('20m|NA')).not.toBe(null);
    });

    it('says where a callsign is, if that is approximate, and the source of the numbers', async () => {
        compare = () => reply(200, payload({ home: place('DL1ABC', 'JO51', { approximate: true }) }));
        await show();
        expect(document.querySelector('.hc-places').textContent).toBe('Home: DL1ABC (JO51), approximate location');
        expect(text()).toContain('Normal FT8 and FT4 reports of the last 28 days');
        expect(text()).toContain('does not say if a phone contact is possible');
    });

    it('loads the curves again once after 00:00 UTC and keeps the matrix', async () => {
        await show();
        vi.setSystemTime(Date.UTC(2026, 11, 25, 23, 59, 30));
        cell('20m|NA').focus();
        let release;
        compare = () => new Promise((resolve) => { release = () => resolve(reply(200, payload())); });
        await vi.advanceTimersByTimeAsync(TICK_MS);
        expect(calls('home_compare')).toHaveLength(2);
        expect(cell('20m|NA')).not.toBe(null);
        await vi.advanceTimersByTimeAsync(TICK_MS);
        expect(calls('home_compare')).toHaveLength(2);
        release();
        await flush();
        expect(document.activeElement.dataset.path).toBe('20m|NA');
        expect(cell('20m|NA').tabIndex).toBe(0);
        await vi.advanceTimersByTimeAsync(3 * TICK_MS);
        expect(calls('home_compare')).toHaveLength(2);
    });
});

describe('matrix', () => {
    beforeEach(async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        await show();
    });

    it('opens at the current half hour in local time with ten bands and eleven regions', () => {
        expect(document.getElementById('home-compare-time-text').textContent).toBe('22:00–22:30');
        expect(document.getElementById('home-compare-time').value).toBe('44');
        expect(document.querySelectorAll('.hc-cell')).toHaveLength(110);
        expect(label('20m|NA')).toContain('much more than home');
    });

    it('gives each reading its own sign and words', () => {
        const signs = ['20m|NA', '15m|JA', '10m|EU', '160m|AN', '17m|AF'].map((p) => [cell(p).querySelector('.hc-sign').textContent, label(p)]);
        expect(signs.map((s) => s[0])).toEqual(['▲▲', '▼▼', '=', '', '?']);
        expect(new Set(signs.map((s) => s[1].split(': ')[1])).size).toBe(5);
    });

    it('moves through the day without a new comparison request, and back to now', async () => {
        const before = calls('home_compare').length;
        await slideTo(3); // 01:30 local, 00:30 UTC
        expect(document.getElementById('home-compare-time-text').textContent).toBe('01:30–02:00');
        // AE8 with the scaled home value.
        expect(label('40m|NA')).toContain('more than home. Scaled reports per half hour: here about 1,862, home about 960.');
        expect(label('20m|NA')).toContain('nearly closed');
        const now = document.getElementById('home-compare-now');
        expect(now.getAttribute('aria-pressed')).toBe('false');
        now.click();
        expect(now.getAttribute('aria-pressed')).toBe('true');
        expect(document.getElementById('home-compare-time').value).toBe('44');
        expect(calls('home_compare')).toHaveLength(before);
    });

    it('follows the clock until the slider moves, and again after it was hidden', async () => {
        await vi.advanceTimersByTimeAsync(21 * TICK_MS);
        expect(document.getElementById('home-compare-time-text').textContent).toBe('22:30–23:00');
        await slideTo(3);
        await vi.advanceTimersByTimeAsync(31 * TICK_MS);
        expect(document.getElementById('home-compare-time').value).toBe('3');
        setHomeCompareVisible(false);
        await show();
        expect(document.getElementById('home-compare-time-text').textContent).toBe('23:00–23:30');
    });

    it('keeps the whole-day mark at every time', async () => {
        const mark = () => cell('15m|JA').querySelector('.hc-day').textContent;
        expect(mark()).toBe('−');
        for (const s of [0, 20, 47]) {
            await slideTo(s);
            expect(mark()).toBe('−');
        }
    });

    it('rounds a zone off the half hour to the nearest slot', async () => {
        offset = 345; // UTC+5:45
        await slideTo(12);
        expect(document.getElementById('home-compare-time-text').textContent).toBe('05:45–06:15');
        expect(document.getElementById('home-compare-time').value).toBe('12');
    });

    it('moves the focus with the keys, also to a nearly closed cell, and selects there', () => {
        const key = (k, opts = {}) => document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true, ...opts }));
        expect(document.querySelectorAll('.hc-cell[tabindex="0"]')).toHaveLength(1);
        cell('160m|EU').focus();
        key('ArrowRight');
        expect(document.activeElement.dataset.path).toBe('160m|NA');
        key('ArrowDown');
        key('End');
        expect(document.activeElement.dataset.path).toBe('80m|AN');
        key('ArrowRight');
        expect(document.activeElement.dataset.path).toBe('80m|AN');
        key('Enter');
        expect(document.activeElement.dataset.path).toBe('80m|AN');
        expect(cell('80m|AN').getAttribute('aria-selected')).toBe('true');
        expect(document.querySelector('.hc-detail').textContent).toContain('80m to Antarctica');
    });
});

describe('detail of one path', () => {
    beforeEach(async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        await show();
    });
    const detail = () => document.querySelector('.hc-detail');

    it('explains AE8: a lower share of its own peak is still more than home', async () => {
        await slideTo(3);
        cell('40m|NA').click();
        const t = detail().textContent;
        expect(t).toContain('more than home');
        expect(t).toContain('Here: 49% of its daily peak. Home: 87% of its daily peak.');
        expect(t).toContain('about 1,862 reports per half hour here and about 960 at home');
        expect(t).toContain('Here, JM19');
        expect(t).toContain('Home, JO32');
        expect(detail().querySelectorAll('polyline')).toHaveLength(2);
    });

    it('shows the same facts for every path and claims no cause', () => {
        for (const p of ['20m|NA', '15m|JA', '10m|EU']) {
            cell(p).click();
            expect(detail().textContent).toContain('JM19 is about 13° nearer to the equator.');
            expect(detail().textContent).not.toMatch(/likely|because/i);
        }
    });

    it('moves the time marker with the slider over the local day', async () => {
        cell('20m|NA').click();
        const x = () => Number(detail().querySelector('.hc-chart-now').getAttribute('x1'));
        // The home curve peaks at 15:00 UTC, 16:00 local.
        const peak = detail().querySelector('.hc-curve-home').getAttribute('points').split(' ')[32];
        expect(peak).toBe('320,4.0');
        await slideTo(0);
        expect(x()).toBe(0);
        await slideTo(32);
        expect(x()).toBe(320);
    });

    it('draws a flat curve for a place without reports', () => {
        cell('17m|AF').click();
        expect(detail().textContent).toContain('Here: almost no reports.');
        const ys = detail().querySelector('.hc-curve-here').getAttribute('points').split(' ').map((p) => p.split(',')[1]);
        expect(new Set(ys)).toEqual(new Set(['100.0']));
    });

    it('closes on a second activation and keeps the path for a new place', async () => {
        cell('20m|NA').click();
        compare = () => reply(200, payload({ here: place('JO69') }));
        await goTo('JO69');
        expect(detail().textContent).toContain('20m to North America');
        expect(detail().textContent).toContain('Here, JO69');
        cell('20m|NA').click();
        expect(detail()).toBe(null);
    });
});

describe('today against normal', () => {
    beforeEach(() => localStorage.setItem(HOME_KEY, 'JO32'));

    it('AE5: marks unusual paths only at the current time and keeps the reading', async () => {
        await show();
        expect(cell('15m|EU').querySelector('.hc-today.is-below')).not.toBe(null);
        expect(cell('40m|NA').querySelector('.hc-today.is-above')).not.toBe(null);
        expect(cell('20m|JA').querySelector('.hc-today')).toBe(null);
        expect(label('15m|EU')).toContain('Today below normal here.');
        const sign = cell('15m|EU').querySelector('.hc-sign').textContent;
        await slideTo(3);
        expect(document.querySelector('.hc-today')).toBe(null);
        document.getElementById('home-compare-now').click();
        await flush();
        expect(cell('15m|EU').querySelector('.hc-today.is-below')).not.toBe(null);
        expect(cell('15m|EU').querySelector('.hc-sign').textContent).toBe(sign);
    });

    it('asks for the resolved square when the current place is a callsign, once per minute', async () => {
        state.streamQth = 'EA6XYZ';
        compare = () => reply(200, payload({ here: place('EA6XYZ', 'JM19') }));
        await show();
        expect(calls('prop_intel')).toEqual(['/api/prop_intel/v2?qth=JM19&rings=2&from_here=true&sources=pskr&minutes=30&silent=1']);
        await vi.advanceTimersByTimeAsync(TICK_MS);
        expect(calls('prop_intel')).toHaveLength(2);
        await slideTo(3);
        await vi.advanceTimersByTimeAsync(3 * TICK_MS);
        expect(calls('prop_intel')).toHaveLength(2);
    });

    it('never shows old marks when the clock reaches a slot chosen by hand', async () => {
        await show();
        await slideTo(47); // 23:30 local
        vi.setSystemTime(Date.UTC(2026, 11, 25, 22, 35));
        cell('15m|EU').click();
        expect(document.querySelector('.hc-today')).toBe(null);
    });

    it('follows the clock again when the slider returns to the current half hour', async () => {
        await show();
        await slideTo(3);
        const before = calls('prop_intel').length;
        await slideTo(44);
        expect(document.getElementById('home-compare-now').getAttribute('aria-pressed')).toBe('true');
        expect(calls('prop_intel')).toHaveLength(before + 1);
        expect(document.querySelector('.hc-today')).not.toBe(null);
    });

    it('does not scroll to the focused cell on a redraw', async () => {
        await show();
        cell('20m|NA').focus();
        const focus = vi.spyOn(HTMLElement.prototype, 'focus');
        await vi.advanceTimersByTimeAsync(TICK_MS);
        expect(document.activeElement.dataset.path).toBe('20m|NA');
        expect(focus).toHaveBeenCalled();
        for (const [options] of focus.mock.calls) expect(options).toEqual({ preventScroll: true });
    });

    it('keeps the matrix and says so when the live request fails', async () => {
        live = () => reply(500, {});
        await show();
        expect(label('20m|NA')).toContain('much more than home');
        expect(text()).toContain('Today against normal is not available now.');
        expect(document.querySelector('.hc-today')).toBe(null);
    });

    it('retries once, early, when the answer has no normal yet', async () => {
        live = () => reply(200, { cells: [{ band: '20m', region: 'NA', spot_count: 5 }] });
        await show();
        expect(text()).toContain('Today against normal is not available now.');
        await vi.advanceTimersByTimeAsync(TODAY_RETRY_MS);
        expect(calls('prop_intel')).toHaveLength(2);
        await vi.advanceTimersByTimeAsync(2 * TODAY_RETRY_MS);
        expect(calls('prop_intel')).toHaveLength(2);
        live = () => reply(200, LIVE);
        await vi.advanceTimersByTimeAsync(TICK_MS);
        expect(document.querySelector('.hc-today')).not.toBe(null);
        expect(text()).not.toContain('not available');
    });
});

describe('a detail and a time from the address', () => {
    const NA = { band: '20m', region: 'NA' };

    it('wait for the matrix and then show', async () => {
        localStorage.setItem(HOME_KEY, 'JO32KB');
        setHomeCompareVisible(true);
        linkHomeCompare({ detail: NA, at: 29 });
        expect(shownHomeCompare()).toEqual({ home: 'JO32KB', detail: NA, at: 29 });
        await flush();
        expect(document.getElementById('home-compare-time-text').textContent).toBe('15:30–16:00');
        expect(document.querySelector('.hc-detail-title').textContent).toContain('20m to North America');
        expect(document.activeElement).toBe(document.body);
        document.getElementById('home-compare-now').click();
        expect(shownHomeCompare().at).toBeNull();
    });

    it('end with a change of the panel before the matrix shows', async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        setHomeCompareVisible(true);
        linkHomeCompare({ detail: NA, at: 29 });
        setHomeCompareVisible(false);
        await show();
        expect(shownHomeCompare()).toEqual({ home: 'JO32', detail: null, at: null });
    });

    it('ignore a band that the matrix does not have', async () => {
        localStorage.setItem(HOME_KEY, 'JO32');
        await show();
        linkHomeCompare({ detail: { band: '6m', region: 'NA' }, at: null });
        expect(shownHomeCompare().detail).toBeNull();
    });

    it('name no home while the server has not accepted it', async () => {
        await show();
        compare = () => reply(400, { place: 'home' });
        const setting = setHome('XX1AAA');
        expect(shownHomeCompare().home).toBe('');
        await setting;
        expect(shownHomeCompare().home).toBe('');
    });
});
