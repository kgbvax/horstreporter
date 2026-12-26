import { readFileSync } from 'node:fs';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// The start of the whole page from an address: index.html, app.js and the
// Svelte controls with the real settings store. Only the drawing, Leaflet and
// the server are replaced.

vi.mock('../static/azimuth-runtime.js', async (importOriginal) => {
    const names = Object.keys(await importOriginal());
    return {
        ...Object.fromEntries(names.map((n) => [n, vi.fn()])),
        isAzimuthEnabled: () => false,
        clampAzimuthZoom: (z) => z,
        clampAzimuthHorizonKm: (km) => km,
        getAzimuthCenter: () => [0, 0],
        getAzimuthHiddenGridSquaresCount: () => 0,
        selectProminentDxccLabels: () => [],
    };
});
vi.mock('../static/renderers.js', async (importOriginal) => {
    const names = Object.keys(await importOriginal());
    return { ...Object.fromEntries(names.map((n) => [n, vi.fn()])), visibleMapSpots: (spots) => spots || [] };
});

const BODY = new DOMParser()
    .parseFromString(readFileSync(path.resolve(__dirname, '../static/index.html'), 'utf8'), 'text/html')
    .body.innerHTML.replace(/<script[\s\S]*?<\/script>/g, '');

let store;
let mapEvents;
let mapView;
let requests;
let answers; // part of the server path -> JSON body
let squares; // callsign -> square, for /api/call_square

function stubLeaflet() {
    mapEvents = {};
    mapView = { center: null, zoom: null };
    const layer = () => new Proxy({}, { get: (_, name) => (name === 'then' ? undefined : () => layer()) });
    const map = {
        setView: (center, zoom) => { mapView = { center, zoom }; return map; },
        on: (name, fn) => { (mapEvents[name] = mapEvents[name] || []).push(fn); return map; },
        getCenter: () => ({ lat: mapView.center[0], lng: mapView.center[1] }),
        getZoom: () => mapView.zoom,
        getSize: () => ({ x: 1200, y: 800 }),
        getPane: () => document.createElement('div'),
        getContainer: () => document.getElementById('map'),
        getBounds: () => ({ contains: () => true }),
        hasLayer: () => false,
        options: {},
    };
    for (const name of ['setMinZoom', 'setMaxBounds', 'removeLayer', 'addLayer', 'eachLayer', 'invalidateSize', 'off', 'remove']) map[name] = () => map;
    vi.stubGlobal('L', new Proxy({ map: () => map, control: { zoom: layer }, CRS: {} }, {
        get: (target, name) => target[name] ?? (() => layer()),
    }));
}

const ALL_BANDS = Object.fromEntries(['160m', '80m', '60m', '40m', '30m', '20m', '17m', '15m', '12m', '10m', '6m', '4m']
    .map((band) => [`enable-${band}`, 'true']));

async function openPage(address, saved = {}, state = null) {
    // The page before this one is gone, so it must not write its address.
    (await import('../static/view-address.js')).setAddressSource(null);
    store = new Map(Object.entries(saved));
    window.history.replaceState(state, '', address);
    document.body.innerHTML = BODY;
    vi.resetModules();
    await import('../static/app.js');
    await import('../src/main.js');
    await vi.waitFor(() => expect(document.getElementById('btn-submit').dataset.mode).toBe(
        document.getElementById('qth').value ? 'stop' : 'go'));
}

const selected = () => [...document.querySelectorAll('.band-enable:checked')].map((cb) => cb.value);
const click = (selector) => document.querySelector(selector).click();
const streamParams = () => new URL(requests.at(-1), 'http://x').searchParams;
const address = () => new URLSearchParams(window.location.search);
// The address after the delay of its writer.
const written = (check) => vi.waitFor(check, { timeout: 2000 });
const shown = (id) => Boolean(document.getElementById(id)) && !document.getElementById(id).hidden;
function set(id, value, event = 'change') {
    const control = document.getElementById(id);
    control.value = String(value);
    control.dispatchEvent(new Event('input', { bubbles: true }));
    if (event) control.dispatchEvent(new Event(event, { bubbles: true }));
}
async function go(place) {
    set('qth', place, null);
    document.getElementById('qth').dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
}
const helpIsOpen = () => document.getElementById('info-overlay').style.display === 'flex';

beforeEach(() => {
    requests = [];
    stubLeaflet();
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
    vi.stubGlobal('localStorage', {
        getItem: (k) => (store.has(String(k)) ? store.get(String(k)) : null),
        setItem: (k, v) => { store.set(String(k), String(v)); },
        removeItem: (k) => { store.delete(String(k)); },
    });
    squares = {};
    answers = {
        'world-slim.geojson': { type: 'FeatureCollection', features: [] },
        '/api/hot_bands': { recommendations: [], holding: [], area: {} },
        '/api/history': { spots: [] },
    };
    vi.stubGlobal('fetch', vi.fn(async (url) => {
        const call = /call_square\?call=(.*)/.exec(url)?.[1];
        const name = call ? 'call' : Object.keys(answers).find((key) => String(url).includes(key));
        const body = call ? { call, square: squares[call] || '' } : answers[name] || {};
        return { ok: Boolean(name), status: name ? 200 : 503, headers: new Headers(), json: async () => body, text: async () => JSON.stringify(body) };
    }));
    vi.stubGlobal('EventSource', vi.fn(function EventSource(url) {
        this.close = vi.fn();
        this.addEventListener = vi.fn();
        requests.push(url);
    }));
    window.EventSource = globalThis.EventSource;
});

afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
    window.history.replaceState(null, '', '/');
});

describe('a visit', () => {
    it('AE2: shows the linked view, and a change does not reach the saved settings', async () => {
        const saved = { ...ALL_BANDS, qth: 'JN58', selectedBand: 'all', infoShown: 'true' };
        await openPage('/?v=1&qth=JO32&bands=80m.40m&age=30&snr=cw-20&adj=1&panel=now&range=60&src=pskr', saved);
        expect(streamParams().get('qth')).toBe('JO32');
        expect(streamParams().get('surroundings')).toBe('true');
        expect(document.getElementById('qth').value).toBe('JO32');
        expect(selected()).toEqual(['80m', '40m']);
        expect(document.getElementById('minutes').value).toBe('30');
        expect(document.getElementById('cw-min-db').value).toBe('-20');
        expect(document.getElementById('cond-dock').classList.contains('is-hidden')).toBe(false);
        expect(document.getElementById('band-lab-time-range').value).toBe('60');

        click('.band-enable[value="20m"]');
        click('#show-rbn-spots');
        click('#cond-close');
        click('#surroundings');
        expect(selected()).toEqual(['80m', '40m', '20m']);
        for (const [key, value] of Object.entries(saved)) expect(store.get(key), key).toBe(value);
        for (const key of ['rbnSpotsVisible', 'condDockOpen', 'bandLabTimeRangeMinutes', 'wsprMatrixSources', 'minutes']) {
            expect(store.has(key), key).toBe(false);
        }
        const ui = JSON.parse(store.get('horst-ui-state'));
        for (const field of ['qth', 'minutes', 'minSnr', 'cwMinDb', 'surroundings']) expect(ui, field).not.toHaveProperty(field);

        await openPage('/', Object.fromEntries(store));
        expect(document.getElementById('qth').value).toBe('JN58');
        expect(selected()).toHaveLength(12);
        expect(document.getElementById('minutes').value).toBe('15');
    });

    it('AE3: starts at once for a new visitor, and the help stays closed', async () => {
        await openPage('/?qth=JO32');
        expect(streamParams().get('qth')).toBe('JO32');
        expect(helpIsOpen()).toBe(false);
        expect(store.has('infoShown')).toBe(false);
        expect(store.has('qth')).toBe(false);
        // The help still opens at the first start without a link.
        await openPage('/', Object.fromEntries(store));
        expect(helpIsOpen()).toBe(true);
        expect(store.get('infoShown')).toBe('true');
    });

    it('AE8: the map starts at the square with the saved zoom, and moving it is not saved', async () => {
        const saved = { qth: 'JN58', mapCenter: '[45,-100]', mapZoom: '5' };
        await openPage('/?qth=JO32', saved);
        expect(mapView).toEqual({ center: [52.5, 7], zoom: 5 });
        mapView = { center: [10, 20], zoom: 7 };
        for (const fn of [...mapEvents.moveend, ...mapEvents.zoomend]) fn({});
        expect([store.get('mapCenter'), store.get('mapZoom')]).toEqual(['[45,-100]', '5']);
    });

    it('AE10: shows the 2m row while the saved DK3JF mode stays off', async () => {
        await openPage('/?qth=JO32&bands=2m.6m', { qth: 'JN58', dk3jfModeEnabled: 'false' });
        expect(document.getElementById('band-wrapper-2m').style.display).toBe('');
        expect(selected()).toEqual(['6m', '2m']);
        expect(store.get('dk3jfModeEnabled')).toBe('false');
        expect(store.has('enable-2m')).toBe(false);
    });
});

describe('the RBN and WSPR switches in an address without a square', () => {
    it('win for this page load and are not saved', async () => {
        await openPage('/?include_rbn=false&include_wspr=0', { qth: 'JO32', rbnSpotsVisible: 'true' });
        expect(document.getElementById('show-rbn-spots').checked).toBe(false);
        expect(document.getElementById('show-wspr-spots').checked).toBe(false);
        expect(store.get('rbnSpotsVisible')).toBe('true');
        expect(store.has('wsprSpotsVisible')).toBe(false);
    });

    it('lose against the saved value in a tab with the own view', async () => {
        await openPage('/?include_rbn=false&include_wspr=true', { qth: 'JO32', rbnSpotsVisible: 'true', wsprSpotsVisible: 'false' }, { view: 'own' });
        expect(document.getElementById('show-rbn-spots').checked).toBe(true);
        expect(document.getElementById('show-wspr-spots').checked).toBe(false);
    });
});

describe('an old replay link', () => {
    it('AE9: opens a replay of the same length that ends now, without the time travel option', async () => {
        const now = Math.floor(Date.now() / 1000);
        const t0 = now - 86400;
        await openPage(`/?tl=1&t0=${t0}&t1=${t0 + 3600}&spd=600`, { qth: 'JO32' });
        const { __internals, exitTimeline } = await import('../static/timeline.js');
        await vi.waitFor(() => expect(__internals.controller.active).toBe(true), { timeout: 3000 });
        const { t0: from, t1: to } = __internals.controller;
        expect(to - from).toBe(3600);
        expect(to).toBeGreaterThanOrEqual(now);
        expect(document.getElementById('time-travel-option').classList.contains('d-none')).toBe(false);
        // The switch is for this page only.
        expect(store.has('showTimeTravel')).toBe(false);
        exitTimeline();
    });
});

// --- The address follows the view (U5) ---------------------------------------------

const ALMANAC = {
    qth: 'JO32', area: { grid4: 'JO32', source: 'locator', approximate: false, radius: 1, squares: ['JO32'] },
    window: { days: 30 }, slot_minutes: 30, m_min: 10, k: 2, usually_share: 0.5, now_slot: 25, generated_at: 0, agenda: [],
    lanes: [{ band: '20m', region: 'NA', n: new Array(48).fill(0), m: new Array(48).fill(30), open_today: false }],
};
const flat = (v) => new Array(48).fill(v);
const spot = (grid4) => ({ qth: grid4, grid4, approximate: false, radius: 2, squares: 25, lat: 50, lng: 10, width_km: 800, height_km: 500 });
const COMPARE = {
    pending: false, day: '2026-12-25', normal_days: 28, slot_minutes: 30, here: spot('JO32'), home: spot('JN58'), covered_days: flat(28),
    paths: [{ band: '20m', region: 'NA', here: flat(100), home: flat(100) }],
};

describe('the address of the own view', () => {
    it('is written after the first start, and nothing before it changes the address', async () => {
        await openPage('/', {});
        document.querySelector('#close-info')?.click();
        click('.band-enable[value="30m"]');
        await new Promise((resolve) => { setTimeout(resolve, 400); });
        expect(window.location.search).toBe('');

        await go('JO32WE');
        await written(() => expect(window.location.search).toBe('?v=1&qth=JO32&bands=80m.40m.30m.20m.17m.15m.12m.10m.6m&age=15&snr=ssb0'
            + '&adj=0&panel=closed&range=15&src=wspr.pskr.rbn&include_rbn=true&include_wspr=true'));
        expect(window.history.state).toEqual({ view: 'own' });
    });

    it('each control changes only its part, without a step in the history', async () => {
        answers['/api/almanac'] = ALMANAC;
        await openPage('/', { qth: 'JO32', infoShown: 'true', homeQth: 'JN58TD' });
        await written(() => expect(address().get('qth')).toBe('JO32'));
        const steps = window.history.length;
        const changes = [
            [() => click('.band-enable[value="6m"]'), { bands: '80m.40m.20m.17m.15m.12m.10m' }],
            [() => click('.band-solo[aria-label*="20m"]'), { solo: '20m' }],
            [() => click('#band-solo-clear'), { solo: null }],
            [() => set('minutes', 30), { age: '30' }],
            [() => set('ssb-min-db', -15), { snr: 'ssb-15' }],
            [() => click('#snr-cw'), { snr: 'cw-15' }],
            [() => click('#snr-none'), { snr: 'none' }],
            [() => click('#surroundings'), { adj: '1' }],
            [() => click('#show-rbn-spots'), { include_rbn: 'false' }],
            [() => click('#show-wspr-spots'), { include_wspr: 'false' }],
            [() => click('#cond-open'), { panel: 'now' }],
            [() => set('band-lab-time-range', 60), { range: '60' }],
            [() => document.querySelector('#wspr-matrix-chips [data-src="wspr"], #wspr-matrix-chips button').click(), { src: 'pskr.rbn' }],
            [() => click('#cond-horizon-usual'), { panel: 'typical' }],
            [() => click('#cond-horizon-home'), { panel: 'home', home: 'JN58' }],
            [() => click('#cond-close'), { panel: 'closed', home: null }],
            [() => go('JN49'), { qth: 'JN49' }],
        ];
        for (const [act, parts] of changes) {
            const before = Object.fromEntries(address());
            await act();
            const wanted = Object.fromEntries(Object.entries({ ...before, ...parts }).filter(([, value]) => value !== null));
            await written(() => expect(Object.fromEntries(address())).toEqual(wanted));
        }
        expect(window.history.length).toBe(steps);
        expect(window.history.state).toEqual({ view: 'own' });
    }, 20_000);

    it('stays the own view after a change of only the spot age, and the time range does not follow it', async () => {
        await openPage('/', { qth: 'JO32', infoShown: 'true' });
        await written(() => expect(address().get('range')).toBe('15'));
        set('minutes', 30);
        await written(() => expect(address().get('age')).toBe('30'));
        const own = window.location.search;
        expect(address().get('range')).toBe('15');
        for (const state of [null, { view: 'own' }]) {
            await openPage(own, Object.fromEntries(store), state);
            expect(shown('visit-line')).toBe(false);
            expect(document.getElementById('band-lab-time-range').value).toBe('15');
            // The change of a switch forces a write of the whole address.
            click('#show-rbn-spots');
            await written(() => expect(address().get('include_rbn')).toBe('false'));
            expect([address().get('age'), address().get('range')]).toEqual(['30', '15']);
            click('#show-rbn-spots');
        }
    });

    it('a person with an older saved spot age keeps the time range that follows from it', async () => {
        await openPage('/', { qth: 'JO32', infoShown: 'true', 'horst-ui-state': '{"minutes":30}' });
        await written(() => expect(address().get('range')).toBe('30'));
        expect(store.get('bandLabTimeRangeMinutes')).toBe('30');
    });

    it('shows all selected bands again after the band that is shown alone is unticked', async () => {
        await openPage('/', { qth: 'JO32', infoShown: 'true' });
        const { getSelectedBand } = await import('../static/utils.js');
        click('.band-solo[aria-label*="20m"]');
        click('.band-enable[value="40m"]'); // another band changes nothing
        await written(() => expect([address().get('solo'), address().get('bands')]).toEqual(['20m', '80m.20m.17m.15m.12m.10m.6m']));
        expect(getSelectedBand()).toBe('20m');
        click('.band-enable[value="20m"]');
        expect([getSelectedBand(), store.get('selectedBand')]).toEqual(['all', 'all']);
        await written(() => expect([address().get('solo'), address().get('bands')]).toEqual([null, '80m.17m.15m.12m.10m.6m']));
        // Older versions saved a band that is alone but not selected.
        await openPage('/', { ...Object.fromEntries(store), selectedBand: '20m' });
        expect((await import('../static/utils.js')).getSelectedBand()).toBe('all');
    });

    it('AE6: has the square of a callsign and never the callsign', async () => {
        squares = { XX1AAA: 'JO32' };
        await openPage('/', { qth: 'XX1AAA', infoShown: 'true' });
        await written(() => expect(address().get('qth')).toBe('JO32'));
        expect(window.location.href).not.toContain('XX1AAA');
        expect(JSON.parse(store.get('placeSquares'))).toEqual({ XX1AAA: 'JO32' });
        // AE1: the reload of an address without the marker is the own view too.
        await openPage(window.location.search, Object.fromEntries(store));
        expect(shown('visit-line')).toBe(false);
        expect(streamParams().get('qth')).toBe('XX1AAA');
    });

    it('keeps a city name out, also while it is typed', async () => {
        await openPage('/', { qth: 'JO32', infoShown: 'true' });
        await written(() => expect(address().get('qth')).toBe('JO32'));
        const before = window.location.href;
        answers['/api/places'] = { places: [{ name: 'Palma', country: 'Spain', locator: 'JM19' }] };
        set('qth', 'Palma', null);
        await vi.waitFor(() => expect(document.querySelector('.place-option')).not.toBeNull());
        await new Promise((resolve) => { setTimeout(resolve, 350); });
        expect(window.location.href).toBe(before);
        click('.place-option');
        await written(() => expect(address().get('qth')).toBe('JM19'));
        expect(window.location.href).not.toMatch(/palma/i);
    });
});

describe('a detail or a time in the address', () => {
    it('a detail of Now filters the map, next to another one of Typical', async () => {
        answers['/api/almanac'] = ALMANAC;
        const waiting = []; // Horst-Kevin asks too
        const { fetch: real } = globalThis;
        vi.stubGlobal('fetch', vi.fn((url) => (String(url).startsWith('/api/almanac?')
            ? new Promise((resolve) => { waiting.push(() => resolve(real(url))); }) : real(url))));
        await openPage('/?qth=JO32&panel=typical&filter=40m.EU&detail=20m.NA');
        const { state } = await import('../static/state.js');
        expect([state.drillDownBand, state.drillDownRegion]).toEqual(['40m', 'EU']);
        expect(document.getElementById('drill-down-clear').textContent).toContain('40m × EU');
        // The first write comes before the panel can show the detail.
        await written(() => expect(address().get('v')).toBe('1'));
        expect([address().get('filter'), address().get('detail')]).toEqual(['40m.EU', '20m.NA']);
        expect(document.querySelector('.almanac-drill')).toBeNull();
        const focused = document.activeElement;
        waiting.forEach((answer) => answer());
        await vi.waitFor(() => expect(document.querySelector('.almanac-drill-title')?.textContent).toContain('20m'));
        expect(document.activeElement).toBe(focused);

        click('.almanac-drill-back');
        await written(() => expect(address().has('detail')).toBe(false));
        click('#drill-down-clear');
        await written(() => expect(address().has('filter')).toBe(false));
    });

    it('a change of the panel drops a detail that still waits', async () => {
        await openPage('/?qth=JO32&panel=typical&detail=20m.NA'); // the server gives no answer
        await written(() => expect(address().get('v')).toBe('1'));
        expect(address().get('detail')).toBe('20m.NA');
        click('#cond-horizon-now');
        await written(() => expect(address().get('panel')).toBe('now'));
        click('#cond-horizon-usual');
        await written(() => expect(address().get('panel')).toBe('typical'));
        expect(address().has('detail')).toBe(false);
    });

    it('a time and a detail of the home panel show, and Now removes the time', async () => {
        answers['/api/home_compare'] = COMPARE;
        await openPage('/?qth=JO32&panel=home&home=JN58&at=1430&detail=20m.NA');
        await vi.waitFor(() => expect(document.querySelector('.hc-detail-title')).not.toBeNull());
        const shift = -new Date().getTimezoneOffset() / 30;
        expect(document.getElementById('home-compare-time').value).toBe(String((29 + Math.round(shift) + 48) % 48));
        await written(() => expect(address().get('v')).toBe('1'));
        expect([address().get('at'), address().get('detail'), address().get('home')]).toEqual(['1430', '20m.NA', 'JN58']);
        click('#home-compare-now');
        await written(() => expect(address().has('at')).toBe(false));
        click('.hc-cell[data-path="20m|NA"]');
        await written(() => expect(address().has('detail')).toBe(false));
    });

    it('an own tab opens the detail of its address only in the same panel', async () => {
        answers['/api/almanac'] = ALMANAC;
        const saved = { qth: 'JO32', infoShown: 'true', condDockOpen: 'true', condHorizon: 'now' };
        await openPage('/?qth=JO32&panel=typical&detail=20m.NA&filter=20m.NA', saved, { view: 'own' });
        await written(() => expect(address().get('panel')).toBe('now'));
        expect(address().has('detail')).toBe(false);
        expect(address().get('filter')).toBe('20m.NA');
    });
});

describe('a replay', () => {
    it('writes and removes only its own parts, and the marker stays', async () => {
        await openPage('/?hk-trace=1', { qth: 'JO32', infoShown: 'true' });
        await written(() => expect(address().get('qth')).toBe('JO32'));
        const before = window.location.search;
        const { __internals, syncTimelineURL } = await import('../static/timeline.js');
        Object.assign(__internals.controller, { active: true, t0: 100, t1: 200, speed: 600 });
        syncTimelineURL();
        expect(window.location.search).toBe(`${before}&tl=1&t0=100&t1=200&spd=600`);
        __internals.controller.active = false;
        syncTimelineURL();
        expect(window.location.search).toBe(before);
        expect(window.history.state).toEqual({ view: 'own' });
    });
});

// --- The visit line (U6) ------------------------------------------------------------

// The page load at the end of "Keep this view" and "Back to my view".
const loadAgain = () => openPage(`${window.location.pathname}${window.location.search}`, Object.fromEntries(store), window.history.state);

describe('the visit line', () => {
    it('AE3, F2: a new visitor can keep the view, and has no own view to go back to', async () => {
        await openPage('/?qth=JO32&bands=80m.40m');
        expect(document.body.firstElementChild.id).toBe('visit-line');
        expect([shown('visit-line'), shown('visit-keep'), shown('visit-back')]).toEqual([true, true, false]);
        click('.band-enable[value="20m"]'); // and at once, within the delay of the address
        click('#visit-keep');
        await loadAgain();
        expect(shown('visit-line')).toBe(false);
        await openPage('/', Object.fromEntries(store));
        expect(selected()).toEqual(['80m', '40m', '20m']);
        expect(streamParams().get('qth')).toBe('JO32');
    });

    it('AE8, F1: Back changes no saved key and shows the own view', async () => {
        const saved = { ...ALL_BANDS, qth: 'JN58', mapCenter: '[45,-100]', mapZoom: '5', infoShown: 'true' };
        await openPage('/?qth=JO32&bands=80m&tl=1&t0=100&t1=200&hk-trace=1', saved);
        expect(shown('visit-back')).toBe(true);
        for (const fn of mapEvents.moveend) fn({});
        click('#visit-back');
        expect(window.location.search).toBe('?hk-trace=1');
        expect(window.history.state).toEqual({ view: 'own' });
        for (const [key, value] of Object.entries(saved)) expect(store.get(key), key).toBe(value);
        // A delayed write must not bring the view back.
        await new Promise((resolve) => { setTimeout(resolve, 350); });
        expect(window.location.search).toBe('?hk-trace=1');
        await loadAgain();
        expect(shown('visit-line')).toBe(false);
        expect(mapView).toEqual({ center: [45, -100], zoom: 5 });
        expect(document.getElementById('qth').value).toBe('JN58');
    });

    it('AE10: a kept view with 2m turns DK3JF mode on, and the button says so', async () => {
        await openPage('/?qth=JO32&bands=2m.6m', { qth: 'JN58', dk3jfModeEnabled: 'false' });
        expect(document.getElementById('visit-keep').title).toContain('DK3JF');
        click('#visit-keep');
        await loadAgain();
        expect(store.get('dk3jfModeEnabled')).toBe('true');
        expect(selected()).toEqual(['6m', '2m']);
    });

    it('stays a visit if the browser does not save, and says so', async () => {
        const fail = () => { throw new Error('blocked'); };
        vi.stubGlobal('localStorage', { getItem: fail, setItem: fail, removeItem: fail });
        await openPage('/?qth=JO32&bands=80m');
        click('#visit-keep');
        expect(window.history.state?.view).toBeUndefined();
        expect(document.getElementById('visit-text').textContent).toContain('could not save');
        expect([shown('visit-line'), shown('visit-keep')]).toEqual([true, true]);
        // The address still follows the view, and a reload shows the visit again.
        click('.band-enable[value="40m"]');
        await written(() => expect(address().get('bands')).toBe('80m.40m'));
        await loadAgain();
        expect(document.getElementById('qth').value).toBe('JO32');
        expect(selected()).toEqual(['80m', '40m']);
    });

    it('AE5: a link that is not readable leaves the address, and its note can be closed', async () => {
        await openPage('/?qth=ZZ99&bands=20m&hk-trace=1', { infoShown: 'true' });
        expect(document.getElementById('visit-text').textContent).toContain('not readable');
        expect([shown('visit-line'), shown('visit-keep'), shown('visit-back')]).toEqual([true, false, false]);
        expect(window.location.search).toBe('?hk-trace=1');
        click('#visit-close');
        expect(shown('visit-line')).toBe(false);
    });

    it('is inert under the help, like the rest of the page', async () => {
        await openPage('/?qth=JO32');
        document.querySelector('#info-btn, [aria-haspopup="dialog"]').click();
        expect(helpIsOpen()).toBe(true);
        expect(document.getElementById('visit-line').hasAttribute('inert')).toBe(true);
        click('#close-info');
        expect(document.getElementById('visit-line').hasAttribute('inert')).toBe(false);
    });
});
