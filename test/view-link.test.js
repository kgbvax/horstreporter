import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// view-link.js with the real store, address and panels, and a server that
// answers /api/call_square by hand. test/app.view-link.test.js has the tests of
// the whole page.

const DELAY = 300;
let store;
let asked; // [{ call, answer(square), fail() }]
let link;
let state;

async function open(address = '/', saved = {}) {
    store = new Map(Object.entries(saved));
    window.history.replaceState(null, '', address);
    vi.resetModules();
    link = await import('../static/view-link.js');
    ({ state } = await import('../static/state.js'));
    link.initViewLink({ load: vi.fn() });
}

function startFor(place) {
    state.streamQth = place;
    link.placeStarted();
}

const flush = async () => { for (let i = 0; i < 8; i += 1) await Promise.resolve(); };
const wait = async () => { await flush(); vi.advanceTimersByTime(DELAY); };
const qth = () => new URLSearchParams(window.location.search).get('qth');
const note = () => document.getElementById('qth-note').textContent;

beforeEach(() => {
    vi.useFakeTimers();
    asked = [];
    vi.stubGlobal('localStorage', {
        getItem: (k) => store.get(k) ?? null, setItem: (k, v) => { store.set(k, String(v)); }, removeItem: (k) => { store.delete(k); },
    });
    vi.stubGlobal('fetch', vi.fn((url) => new Promise((resolve, reject) => {
        const call = new URL(url, 'http://x').searchParams.get('call');
        asked.push({ call, answer: (square) => resolve({ ok: true, json: async () => ({ call, square }) }), fail: () => reject(new Error('offline')) });
    })));
    document.body.innerHTML = `<div id="qth-note"></div><div id="visit-line" hidden><span id="visit-text"></span>
        <button id="visit-keep" hidden></button><button id="visit-back" hidden></button><button id="visit-close" hidden></button></div>
        <input id="minutes" value="15"><input type="checkbox" id="show-rbn-spots" checked><input type="checkbox" id="show-wspr-spots">`;
});

afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    window.history.replaceState(null, '', '/');
});

describe('the square of a callsign', () => {
    it('AE11: an unknown square gives an address without a view, and a note', async () => {
        await open();
        startFor('JN58');
        await wait();
        expect(qth()).toBe('JN58');
        expect(asked).toEqual([]);

        startFor('XX1AAA');
        await wait();
        // Before the answer: the old square is gone, and there is no note yet.
        expect(window.location.search).toBe('?include_rbn=true&include_wspr=false');
        expect(note()).toBe('');
        asked[0].answer('');
        await wait();
        expect(window.location.search).toBe('?include_rbn=true&include_wspr=false');
        expect(note()).toContain('not known');

        startFor('JN58');
        await wait();
        expect(note()).toBe('');
        expect(qth()).toBe('JN58');
    });

    it('uses the saved square at once, and a failed or empty answer keeps it', async () => {
        await open('/', { qth: 'XX1AAA', placeSquares: '{"XX1AAA":"JO32"}' });
        for (const end of ['fail', 'answer']) {
            startFor('XX1AAA');
            await wait();
            expect(qth()).toBe('JO32');
            asked.at(-1)[end]('');
            await wait();
            expect([qth(), note()]).toEqual(['JO32', '']);
            expect(store.get('placeSquares')).toBe('{"XX1AAA":"JO32"}');
        }
        // A station that moved.
        asked = [];
        startFor('XX1AAA');
        asked[0].answer('JO33');
        await wait();
        expect(qth()).toBe('JO33');
        expect(store.get('placeSquares')).toBe('{"XX1AAA":"JO33"}');
    });

    it('a late answer for an old callsign changes neither the address nor the saved squares', async () => {
        await open('/', { qth: 'XX2BBB' });
        startFor('XX1AAA');
        startFor('XX2BBB');
        asked[1].answer('JO62');
        await wait();
        asked[0].answer('JO32');
        await wait();
        expect(qth()).toBe('JO62');
        expect(store.get('placeSquares')).toBe('{"XX2BBB":"JO62"}');
    });

    it('asks for a callsign at home when the panel shows it', async () => {
        const { __test: dock } = await import('../static/cond-dock.js');
        expect(dock.runtime.open).toBe(false);
        await open('/', { homeQth: 'XX2BBB' });
        const { __test: { runtime } } = await import('../static/cond-dock.js');
        const { __test: compare } = await import('../static/home-compare-view.js');
        startFor('JO32');
        Object.assign(runtime, { open: true, horizon: 'home' });
        compare.runtime.pairKey = 'JO32|XX2BBB';
        await wait();
        const home = () => new URLSearchParams(window.location.search).get('home');
        expect([asked.map((a) => a.call), home()]).toEqual([['XX2BBB'], null]);
        asked[0].answer('JN58');
        await wait();
        expect(home()).toBe('JN58');
        expect(store.get('placeSquares')).toBe('{"XX2BBB":"JN58"}');
        // Not again for each write, but for a new home.
        link.placeStarted();
        await wait();
        expect(asked).toHaveLength(1);
        compare.runtime.pairKey = 'JO32|XX3CCC';
        link.placeStarted();
        await wait();
        expect(asked.map((a) => a.call)).toEqual(['XX2BBB', 'XX3CCC']);
        expect(home()).toBeNull();
        // The server has not accepted this one.
        compare.runtime.candidate = 'XX4DDD';
        link.placeStarted();
        await wait();
        expect(asked).toHaveLength(2);
    });

    it('a visit saves nothing about it', async () => {
        await open('/?qth=JO32', { qth: 'JN58' });
        startFor('XX1AAA');
        asked[0].answer('JO62');
        await wait();
        expect(qth()).toBe('JO62');
        expect(store.has('placeSquares')).toBe(false);
    });
});

describe('before the first start of the live data', () => {
    it('a saved setting leaves the address unchanged', async () => {
        const address = '/?qth=JO32&bands=80m&panel=typical&detail=20m.NA';
        await open(address);
        const { settings } = await import('../static/settings-store.js');
        settings.setItem('selectedBand', 'all');
        vi.advanceTimersByTime(400);
        expect(window.location.pathname + window.location.search).toBe(address);
    });
});
