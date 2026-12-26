import { beforeEach, describe, expect, it, vi } from 'vitest';
import { BANDS } from '../static/view-address.js';

let store;

function useStorage(initial = {}) {
    store = new Map(Object.entries(initial));
    vi.stubGlobal('localStorage', {
        getItem: (k) => (store.has(String(k)) ? store.get(String(k)) : null),
        setItem: (k, v) => { store.set(String(k), String(v)); },
        removeItem: (k) => { store.delete(String(k)); },
    });
}

// A page start: the store decides everything when it loads. state is what the
// browser kept for the tab; an opened link has none.
async function start(address = '/', state = null) {
    window.history.replaceState(state, '', address);
    vi.resetModules();
    return import('../static/settings-store.js');
}

const uiState = () => JSON.parse(store.get('horst-ui-state'));

beforeEach(() => useStorage());

describe('settings store', () => {
    it('reads, saves and removes in localStorage, and is there for the Svelte bundle', async () => {
        const { settings } = await start();
        expect(window.__horstSettings).toBe(settings);
        expect(settings.getItem('mapZoom')).toBeNull();
        settings.setItem('mapZoom', 5);
        expect(store.get('mapZoom')).toBe('5');
        expect(settings.getItem('mapZoom')).toBe('5');
        settings.removeItem('mapZoom');
        expect(store.has('mapZoom')).toBe(false);
    });

    it('does not throw if the storage does', async () => {
        const fail = () => { throw new Error('blocked'); };
        vi.stubGlobal('localStorage', { getItem: fail, setItem: fail, removeItem: fail });
        const { settings } = await start();
        expect(settings.getItem('qth')).toBeNull();
        settings.setItem('qth', 'JO32');
        settings.removeItem('qth');
    });
});

describe('old keys', () => {
    it('the place under its old name', async () => {
        useStorage({ target: 'jo42' });
        await start();
        expect(store.get('qth')).toBe('JO42');
        expect(store.has('target')).toBe(false);
        useStorage({ target: 'JO42', qth: 'JN58' });
        await start();
        expect(store.get('qth')).toBe('JN58');
        expect(store.has('target')).toBe(false);
    });

    it('DK3JF mode under its old name', async () => {
        useStorage({ dk3jxModeEnabled: 'true' });
        await start();
        expect(store.get('dk3jfModeEnabled')).toBe('true');
        expect(store.has('dk3jxModeEnabled')).toBe(false);
        useStorage({ dk3jxModeEnabled: 'true', dk3jfModeEnabled: 'false' });
        await start();
        expect(store.get('dk3jfModeEnabled')).toBe('false');
    });

    it('adjacent squares: moves once, and a later change stays', async () => {
        useStorage({ surroundings: 'true', 'horst-ui-state': JSON.stringify({ minutes: 30, surroundings: false }) });
        await start();
        expect(uiState()).toEqual({ minutes: 30, surroundings: true });
        expect(store.has('surroundings')).toBe(false);

        const first = await import('../src/store.js');
        first.uiStore.update((s) => ({ ...s, surroundings: false }));
        await start();
        const again = await import('../src/store.js');
        let now;
        again.uiStore.subscribe((s) => { now = s; });
        expect([now.surroundings, now.minutes]).toEqual([false, 30]);
    });

    it('the old panel switches, before any other module reads', async () => {
        useStorage({ wsprMatrixEnabled: 'true', almanacEnabled: 'true', almanacPos: '{}' });
        await start();
        expect([store.get('condDockOpen'), store.get('condHorizon')]).toEqual(['true', 'now']);
        expect([...store.keys()].sort()).toEqual(['condDockOpen', 'condHorizon']);
    });
});

const OWN = { view: 'own' };
// The address of the page defaults in JO32.
const DEFAULTS = '/?v=1&qth=JO32&bands=80m.40m.20m.17m.15m.12m.10m.6m&age=15&snr=ssb0&adj=0&panel=closed&range=15'
    + '&src=wspr.pskr.rbn&include_rbn=true&include_wspr=true';

describe('own view or visit', () => {
    it('AE1: a saved callsign and home place in the squares of the address stay', async () => {
        useStorage({ qth: 'XX1AAA', homeQth: 'JO32KB', placeSquares: '{"XX1AAA":"JO32"}', condDockOpen: 'true', condHorizon: 'home' });
        const { pageStart, settings } = await start(`${DEFAULTS.replace('closed', 'home')}&home=JO32`);
        expect(pageStart.visit).toBe(false);
        expect([settings.getItem('qth'), settings.getItem('homeQth')]).toEqual(['XX1AAA', 'JO32KB']);
        expect(window.history.state).toEqual(OWN);
    });

    it('a saved callsign without a saved square gives a visit', async () => {
        for (const placeSquares of ['', '{}', '[]', 'x', '{"XX2BBB":"JO32"}', '{"XX1AAA":"JN58"}', '{"XX1AAA":7}']) {
            useStorage({ qth: 'XX1AAA', placeSquares });
            const { pageStart, settings } = await start(DEFAULTS);
            expect(pageStart.visit, placeSquares).toBe(true);
            expect(settings.getItem('qth')).toBe('JO32');
        }
    });

    it('compares every part of the view', async () => {
        const changes = {
            'qth=JO32': 'qth=JN58', '80m.40m': '80m', 'age=15': 'age=16', ssb0: 'cw0', 'adj=0': 'adj=1', closed: 'now',
            'range=15': 'range=30', 'wspr.pskr.rbn': 'pskr.rbn', 'include_rbn=true': 'include_rbn=false',
            'include_wspr=true': 'include_wspr=false', 'v=1': 'solo=20m',
        };
        useStorage({ qth: 'JO32WE' });
        expect((await start(DEFAULTS)).pageStart.visit).toBe(false);
        for (const [from, to] of Object.entries(changes)) {
            expect(DEFAULTS).toContain(from);
            expect((await start(DEFAULTS.replace(from, to))).pageStart.visit, to).toBe(true);
        }
    });

    it('recognizes a view with other saved settings as the own one', async () => {
        useStorage({
            qth: 'JO32', 'enable-80m': 'false', 'enable-160m': 'true', 'enable-2m': 'true', selectedBand: '20m',
            condDockOpen: 'true', condHorizon: 'usual', wsprMatrixSources: 'pskr,rbn', wsprSpotsVisible: 'false',
            'horst-ui-state': JSON.stringify({ minutes: 30, minSnr: 'cw', cwMinDb: -20, ssbMinDb: 3, surroundings: true }),
        });
        // 2m needs DK3JF mode, and the time range follows the spot age.
        const { pageStart } = await start('/?v=1&qth=JO32&bands=160m.40m.20m.17m.15m.12m.10m.6m&solo=20m&age=30&snr=cw-20'
            + '&adj=1&panel=typical&range=30&src=pskr.rbn&include_rbn=true&include_wspr=false');
        expect(pageStart.visit).toBe(false);
    });

    it('an open detail or a selected time is no difference', async () => {
        useStorage({ qth: 'JO32', condDockOpen: 'true', condHorizon: 'home', homeQth: 'JN58' });
        const { pageStart } = await start(`${DEFAULTS.replace('closed', 'home')}&home=JN58&filter=20m.NA&detail=40m.JA&at=1430`);
        expect(pageStart.visit).toBe(false);
        expect(pageStart.view).toMatchObject({ filter: { band: '20m', region: 'NA' }, detail: { band: '40m', region: 'JA' }, at: 29 });
        // Home counts only if the address has one.
        expect((await start(DEFAULTS.replace('closed', 'home'))).pageStart.visit).toBe(false);
        expect((await start(`${DEFAULTS.replace('closed', 'home')}&home=JN59`)).pageStart.visit).toBe(true);
    });

    it('AE5: a wrong square starts the own view and says so', async () => {
        useStorage({ qth: 'JN58' });
        const { pageStart, settings } = await start('/?qth=ZZ99&bands=20m');
        expect(pageStart).toMatchObject({ visit: false, unreadable: true, view: null });
        expect(settings.getItem('qth')).toBe('JN58');
        expect(settings.getItem('enable-20m')).toBeNull();
    });

    it('an address without a square starts the own view', async () => {
        const { pageStart } = await start('/?bands=20m&include_rbn=false');
        expect(pageStart).toEqual({ visit: false, unreadable: false, view: null, switchesFromAddress: true });
        expect((await start('/?include_rbn=false', OWN)).pageStart.switchesFromAddress).toBe(false);
    });

    it('AE7: a marked tab takes the saved settings, whatever its address says', async () => {
        useStorage({ qth: 'JN58', 'enable-80m': 'false' });
        const { pageStart, settings } = await start(DEFAULTS, { view: 'own', other: 1 });
        expect(pageStart.visit).toBe(false);
        expect([settings.getItem('qth'), settings.getItem('enable-80m')]).toEqual(['JN58', 'false']);
        expect(window.history.state).toEqual({ view: 'own', other: 1 });
    });

    it('a visit gets no marker, so that a reload is a visit again', async () => {
        useStorage({ qth: 'JN58' });
        expect((await start(DEFAULTS)).pageStart.visit).toBe(true);
        expect(window.history.state).toBeNull();
    });

    it('the page defaults of the controls are those of the address format', async () => {
        await start();
        const { uiStore } = await import('../src/store.js');
        let ui;
        uiStore.subscribe((v) => { ui = v; });
        expect(ui).toMatchObject({ minutes: 15, minSnr: 'ssb', ssbMinDb: 0, cwMinDb: -15, surroundings: false });
        // A person who changed nothing but the place has the standard view.
        store.set('qth', 'JO32');
        expect((await start(DEFAULTS)).pageStart.visit).toBe(false);
    });
});

describe('the layer of a visit', () => {
    // Every key of the plan's table of overlay keys, with values that differ
    // from the address below.
    const SAVED = {
        qth: 'JN58TD', placeSquares: '{"XX1AAA":"JO40"}', homeQth: 'XX1AAA',
        ...Object.fromEntries(BANDS.map((band) => [`enable-${band}`, 'true'])),
        selectedBand: '10m', dk3jfModeEnabled: 'false', minutes: '45',
        condDockOpen: 'true', condHorizon: 'home', bandLabTimeRangeMinutes: '60', wsprMatrixSources: 'wspr,pskr',
        rbnSpotsVisible: 'false', wsprSpotsVisible: 'false',
        mapCenter: '[45,-100]', mapZoom: '5', azimuthZoom: '2', azimuthHorizonKm: '10000',
        'hk:calls': '[{"id":"a"}]', 'hk:grudges': '[{"band":"20m"}]',
        'horst-ui-state': JSON.stringify({ qth: 'JN58TD', minutes: 45, minSnr: 'cw', ssbMinDb: 4, cwMinDb: 0, surroundings: true, mapStyle: 'grid-snr' }),
    };

    it('holds every key of the view, and localStorage stays as it was', async () => {
        useStorage(SAVED);
        const before = new Map(store);
        const { settings } = await start('/?qth=JO32&bands=80m.2m&solo=80m&panel=typical&src=pskr');
        const read = Object.fromEntries(Object.keys(SAVED).map((key) => [key, settings.getItem(key)]));
        expect(read).toEqual({
            ...SAVED,
            ...Object.fromEntries(BANDS.map((band) => [`enable-${band}`, String(['80m', '2m'].includes(band))])),
            qth: 'JO32', homeQth: null, selectedBand: '80m', dk3jfModeEnabled: 'true', minutes: '15',
            condDockOpen: 'true', condHorizon: 'usual', bandLabTimeRangeMinutes: '15', wsprMatrixSources: 'pskr',
            rbnSpotsVisible: 'true', wsprSpotsVisible: 'true', mapCenter: '[52.5,7]',
            'hk:calls': null, 'hk:grudges': null,
            'horst-ui-state': expect.any(String),
        });
        expect(settings.getItem('infoShown')).toBe('true');

        // Two passes: every key is changed, then removed.
        for (const key of [...Object.keys(SAVED), 'infoShown']) if (key !== 'horst-ui-state') settings.setItem(key, 'changed');
        expect(settings.getItem('mapCenter')).toBe('changed');
        settings.setItem('horst-ui-state', JSON.stringify({ qth: 'KP20', minutes: 1, minSnr: 'none', ssbMinDb: 1, cwMinDb: 1, surroundings: false, mapStyle: 'grid-snr' }));
        for (const key of [...Object.keys(SAVED), 'infoShown']) if (key !== 'horst-ui-state') settings.removeItem(key);
        expect(settings.getItem('mapCenter')).toBeNull();
        const { 'horst-ui-state': uiBefore, ...rest } = Object.fromEntries(before);
        const { 'horst-ui-state': uiAfter, ...after } = Object.fromEntries(store);
        expect(after).toEqual(rest);
        expect(JSON.parse(uiAfter)).toEqual(JSON.parse(uiBefore));
    });

    it('AE4: reads the standard signal limit, and the limit of the other mode stays the saved one', async () => {
        useStorage({ qth: 'JO32', 'horst-ui-state': JSON.stringify({ minSnr: 'cw', cwMinDb: 0, ssbMinDb: 7 }) });
        const { settings } = await start('/?qth=JO32');
        expect(JSON.parse(settings.getItem('horst-ui-state'))).toMatchObject({ minSnr: 'ssb', ssbMinDb: 0, cwMinDb: 0 });
        expect(uiState()).toEqual({ minSnr: 'cw', cwMinDb: 0, ssbMinDb: 7 });
    });

    it('saves a change of the map style, together with the saved spot age', async () => {
        useStorage({ qth: 'JN58', 'horst-ui-state': JSON.stringify({ minutes: 45, mapStyle: 'grid-snr' }) });
        const { settings } = await start('/?qth=JO32&age=20');
        const { uiStore } = await import('../src/store.js');
        uiStore.update((s) => ({ ...s, mapStyle: 'area', minutes: 25 }));
        expect(uiState()).toMatchObject({ mapStyle: 'area', minutes: 45 });
        expect(JSON.parse(settings.getItem('horst-ui-state'))).toMatchObject({ mapStyle: 'area', minutes: 25, qth: 'JO32' });
    });

    it('uses the saved place and home in the same squares', async () => {
        useStorage({ qth: 'XX1AAA', homeQth: 'JN58TD', placeSquares: '{"XX1AAA":"JO32"}' });
        const { pageStart, settings } = await start('/?qth=JO32&bands=80m&panel=home&home=JN58');
        expect(pageStart.visit).toBe(true);
        expect([settings.getItem('qth'), settings.getItem('homeQth')]).toEqual(['XX1AAA', 'JN58TD']);
        expect(JSON.parse(settings.getItem('horst-ui-state')).qth).toBe('XX1AAA');
        const other = await start('/?qth=JO32&bands=80m&panel=home&home=JO62');
        expect(other.settings.getItem('homeQth')).toBe('JO62');
    });

    it('has no home without one in the address, and a new one stays in the layer', async () => {
        useStorage({ qth: 'JN58', homeQth: 'JN58TD' });
        const { settings } = await start('/?qth=JO32');
        expect(settings.getItem('homeQth')).toBeNull();
        settings.setItem('homeQth', 'KP20');
        expect(settings.getItem('homeQth')).toBe('KP20');
        expect(store.get('homeQth')).toBe('JN58TD');
    });

    it('keeps the saved panel view behind a closed panel', async () => {
        useStorage({ qth: 'JN58', condDockOpen: 'true', condHorizon: 'usual' });
        const { settings } = await start('/?qth=JO32');
        expect([settings.getItem('condDockOpen'), settings.getItem('condHorizon')]).toEqual(['false', 'usual']);
    });

    it('saves other settings as always', async () => {
        useStorage({ qth: 'JN58' });
        const { settings } = await start('/?qth=JO32');
        settings.setItem('theme', 'dark');
        expect(store.get('theme')).toBe('dark');
    });
});

describe('keeping the view of a visit', () => {
    const keep = async (address, saved, change = () => {}, withHome = false) => {
        useStorage(saved);
        const store2 = await start(address);
        expect(store2.pageStart.visit).toBe(true);
        change(store2.settings);
        store2.keepVisit({ place: store2.settings.getItem('qth'), withHome });
        return Object.fromEntries(store);
    };

    it('saves every part with the changes of the visit, and no map section or memory of Horst-Kevin', async () => {
        const before = { qth: 'JN58', mapCenter: '[1,2]', mapZoom: '5', 'hk:calls': '[1]', homeQth: 'JN58TD', dk3jfModeEnabled: 'false' };
        const after = await keep('/?qth=JO32&bands=80m&solo=80m&age=30&snr=cw-20&adj=1&panel=now&range=60&src=pskr&include_rbn=false', before, (s) => {
            s.setItem('enable-20m', 'true');
            s.setItem('mapCenter', '[9,9]');
            s.setItem('hk:calls', '[2]');
        });
        expect(after).toMatchObject({
            ...before, qth: 'JO32', 'enable-80m': 'true', 'enable-20m': 'true', 'enable-40m': 'false', selectedBand: '80m', minutes: '30',
            condDockOpen: 'true', condHorizon: 'now', bandLabTimeRangeMinutes: '60', wsprMatrixSources: 'pskr', rbnSpotsVisible: 'false', wsprSpotsVisible: 'true',
        });
        expect(after).not.toHaveProperty('infoShown');
        expect(uiState()).toEqual({ qth: 'JO32', minutes: 30, minSnr: 'cw', cwMinDb: -20, surroundings: true });
    });

    it('leaves the saved limit of the other signal mode', async () => {
        await keep('/?qth=JO32&snr=ssb-9', { qth: 'JN58', 'horst-ui-state': '{"cwMinDb":-3,"ssbMinDb":1,"mapStyle":"area"}' }, (s) => {
            s.setItem('horst-ui-state', JSON.stringify({ ...JSON.parse(s.getItem('horst-ui-state')), cwMinDb: 5 }));
        });
        expect(uiState()).toMatchObject({ cwMinDb: -3, ssbMinDb: -9, mapStyle: 'area' });
    });

    it('leaves a saved callsign in the same square, but takes another one', async () => {
        const saved = { qth: 'XX1AAA', placeSquares: '{"XX1AAA":"JO32"}' };
        expect(await keep('/?qth=JO32&bands=80m', saved)).toMatchObject({ ...saved, 'enable-20m': 'false' });
        expect(uiState().qth).toBe('XX1AAA');
        // The live data shorten a locator, and the saved one stays.
        expect((await keep('/?qth=JO32&bands=80m', { qth: 'JO32WE' }, (s) => s.setItem('qth', 'JO32'))).qth).toBe('JO32WE');
        const other = await keep('/?qth=JO32&bands=80m', saved, (s) => {
            s.setItem('qth', 'XX2BBB');
            s.setItem('placeSquares', '{"XX2BBB":"JO32"}');
        });
        expect(other).toMatchObject({ qth: 'XX2BBB', placeSquares: '{"XX2BBB":"JO32"}' });
    });

    it('changes home only if the address has one, and a closed panel keeps its saved view', async () => {
        const saved = { qth: 'JN58', homeQth: 'JN58TD', condHorizon: 'usual' };
        expect(await keep('/?qth=JO32', saved)).toMatchObject({ homeQth: 'JN58TD', condDockOpen: 'false', condHorizon: 'usual' });
        expect(await keep('/?qth=JO32&panel=home&home=JO62', saved, undefined, true)).toMatchObject({ homeQth: 'JO62', condHorizon: 'home' });
        expect((await keep('/?qth=JO32&panel=home&home=JN58', saved, undefined, true)).homeQth).toBe('JN58TD');
    });

    it('AE10: turns DK3JF mode on for 2m only', async () => {
        expect((await keep('/?qth=JO32&bands=2m.6m', { qth: 'JN58' })).dk3jfModeEnabled).toBe('true');
        expect((await keep('/?qth=JO32&bands=6m', { qth: 'JN58', dk3jfModeEnabled: 'true' })).dk3jfModeEnabled).toBe('true');
        expect(await keep('/?qth=JO32&bands=6m', { qth: 'JN58' })).not.toHaveProperty('dk3jfModeEnabled');
    });

    it('a full storage saves nothing of the view, also not a part of it', async () => {
        const saved = { qth: 'JN58', 'enable-80m': 'false', 'horst-ui-state': '{"minutes":45}' };
        useStorage(saved);
        const { keepVisit } = await start('/?qth=JO32&bands=80m');
        let free = 3; // new keys that still fit
        vi.stubGlobal('localStorage', {
            ...localStorage,
            setItem: (k, v) => {
                if (!store.has(k) && free-- <= 0) throw new Error('full');
                store.set(k, v);
            },
        });
        expect(keepVisit({ place: 'JO32', withHome: false })).toBe(false);
        expect(Object.fromEntries(store)).toEqual(saved);
        free = 100;
        expect(keepVisit({ place: 'JO32', withHome: false })).toBe(true);
        expect(store.get('qth')).toBe('JO32');
    });

    it('only a saved place is an own view', async () => {
        for (const [qth, own] of [['JN58', true], ['XX1AAA', true], ['JO', false], ['', false]]) {
            useStorage({ qth, theme: 'dark' });
            expect((await start('/?qth=JO32')).hasOwnView(), qth).toBe(own);
        }
    });
});

describe('squares of callsigns', () => {
    it('holds only those of the place and of home', async () => {
        useStorage({ qth: 'XX1AAA', homeQth: 'XX2BBB', placeSquares: '{"XX9ZZZ":"JN58","XX2BBB":"JO62"}' });
        const { saveSquares, savedSquare } = await start();
        saveSquares({ XX1AAA: 'JO32' }, 'XX1AAA');
        expect(JSON.parse(store.get('placeSquares'))).toEqual({ XX2BBB: 'JO62', XX1AAA: 'JO32' });
        expect([savedSquare('XX1AAA'), savedSquare('XX9ZZZ')]).toEqual(['JO32', '']);
    });
});
