import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../static/band-lab.js', () => ({ setBandLabVisible: vi.fn() }));
vi.mock('../static/wspr-matrix.js', () => ({ setWsprMatrixVisible: vi.fn() }));
vi.mock('../static/almanac.js', () => ({ setAlmanacVisible: vi.fn() }));
vi.mock('../static/geomag.js', () => ({ setGeomagVisible: vi.fn() }));
vi.mock('../static/home-compare-view.js', () => ({ setHomeCompareVisible: vi.fn() }));
vi.mock('../static/forecast-view.js', () => ({ setForecastViewVisible: vi.fn() }));

import { initCondDock, __test } from '../static/cond-dock.js';
import { migrateLegacyState } from '../static/settings-store.js';
import { state, STREAM_QTH_EVENT } from '../static/state.js';
import { setBandLabVisible } from '../static/band-lab.js';
import { setWsprMatrixVisible } from '../static/wspr-matrix.js';
import { setAlmanacVisible } from '../static/almanac.js';
import { setGeomagVisible } from '../static/geomag.js';
import { setHomeCompareVisible } from '../static/home-compare-view.js';
import { setForecastViewVisible } from '../static/forecast-view.js';

// Node's own localStorage global shadows jsdom's; use a Map-backed one.
function installLocalStorageMock(initial = {}) {
    const store = new Map(Object.entries(initial));
    const mock = {
        getItem: (k) => (store.has(String(k)) ? store.get(String(k)) : null),
        setItem: (k, v) => { store.set(String(k), String(v)); },
        removeItem: (k) => { store.delete(String(k)); },
        clear: () => store.clear(),
    };
    Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: mock });
    Object.defineProperty(window, 'localStorage', { configurable: true, value: mock });
    return mock;
}

function mountDom() {
    document.body.innerHTML = `
        <input id="qth" value="jo32">
        <div id="cond-collapsed"><button id="cond-open" class="panel-toggle"></button></div>
        <aside id="cond-dock" class="cond-dock is-hidden">
            <div id="cond-dock-resize"></div>
            <button id="cond-tab-conditions"><span id="cond-qth"></span></button>
            <button id="band-lab-legend-help-toggle"></button>
            <button id="cond-close"></button>
            <div id="cond-conditions">
                <div id="cond-horizon">
                    <input type="radio" name="cond-horizon" value="now" checked>
                    <input type="radio" name="cond-horizon" value="usual">
                    <input type="radio" name="cond-horizon" value="home">
                    <input type="radio" name="cond-horizon" value="forecast">
                </div>
                <div id="cond-now"><select id="band-lab-time-range"></select></div>
                <div id="cond-typical" class="is-hidden"></div>
                <div id="cond-home" class="is-hidden"></div>
                <div id="cond-forecast" class="is-hidden"></div>
            </div>
        </aside>`;
}

const click = (id) => document.getElementById(id).click();
const hidden = (id) => document.getElementById(id).classList.contains('is-hidden');

describe('migrateLegacyState', () => {
    it('opens the dock on Now when a Now-side panel was on, then drops the old keys', () => {
        const ls = installLocalStorageMock({ bandLabEnabled: 'true', almanacEnabled: 'true', wsprMatrixPos: '{}', almanacPos: '{}', bandLabWindowSize: '{}' });
        migrateLegacyState(ls);
        expect(ls.getItem('condDockOpen')).toBe('true');
        expect(ls.getItem('condHorizon')).toBe('now');
        for (const k of ['bandLabEnabled', 'wsprMatrixEnabled', 'almanacEnabled', 'wsprMatrixPos', 'almanacPos', 'bandLabWindowSize']) {
            expect(ls.getItem(k)).toBe(null);
        }
    });

    it('picks Typical when only the almanac was on', () => {
        const ls = installLocalStorageMock({ almanacEnabled: 'true' });
        migrateLegacyState(ls);
        expect(ls.getItem('condDockOpen')).toBe('true');
        expect(ls.getItem('condHorizon')).toBe('usual');
    });

    it('leaves the dock closed when nothing was on, and never overrides a saved choice', () => {
        const none = installLocalStorageMock({ bandLabEnabled: 'false' });
        migrateLegacyState(none);
        expect(none.getItem('condDockOpen')).toBe(null);
        const saved = installLocalStorageMock({ condDockOpen: 'false', wsprMatrixEnabled: 'true' });
        migrateLegacyState(saved);
        expect(saved.getItem('condDockOpen')).toBe('false');
    });
});

describe('cond dock', () => {
    let ls;
    beforeEach(() => {
        ls = installLocalStorageMock();
        mountDom();
        __test.runtime.initialized = false; // fresh DOM needs fresh listeners
        vi.clearAllMocks();
    });
    afterEach(() => {
    });

    it('starts closed with the collapsed row showing and no data pipeline running', () => {
        const onLayoutChange = vi.fn();
        initCondDock({ onLayoutChange });
        expect(hidden('cond-dock')).toBe(true);
        expect(hidden('cond-collapsed')).toBe(false);
        expect(setBandLabVisible).toHaveBeenLastCalledWith(false);
        expect(setWsprMatrixVisible).toHaveBeenLastCalledWith(false);
        expect(setAlmanacVisible).toHaveBeenLastCalledWith(false);
        expect(onLayoutChange).toHaveBeenCalled();
        expect(document.getElementById('cond-qth').textContent).toBe('JO32');
    });

    it('opens on Now: band stats and matrix run, almanac stays off; persists the choice', () => {
        const onLayoutChange = vi.fn();
        initCondDock({ onLayoutChange });
        onLayoutChange.mockClear();
        click('cond-open');
        expect(hidden('cond-dock')).toBe(false);
        expect(hidden('cond-collapsed')).toBe(true);
        expect(document.getElementById('cond-open').getAttribute('aria-pressed')).toBe('true');
        expect(setBandLabVisible).toHaveBeenLastCalledWith(true);
        expect(setWsprMatrixVisible).toHaveBeenLastCalledWith(true);
        expect(setAlmanacVisible).toHaveBeenLastCalledWith(false);
        expect(setGeomagVisible).toHaveBeenLastCalledWith(true);
        expect(ls.getItem(__test.OPEN_KEY)).toBe('true');
        expect(onLayoutChange).toHaveBeenCalledTimes(1);
    });

    it('switches horizon: Typical starts the almanac and stops Now; persists the horizon', () => {
        initCondDock();
        click('cond-open');
        const usual = document.querySelector('input[value="usual"]');
        usual.checked = true;
        usual.dispatchEvent(new Event('change', { bubbles: true }));
        expect(hidden('cond-now')).toBe(true);
        expect(hidden('cond-typical')).toBe(false);
        // The legend explains the Now view only.
        expect(hidden('band-lab-legend-help-toggle')).toBe(true);
        expect(setBandLabVisible).toHaveBeenLastCalledWith(false);
        expect(setWsprMatrixVisible).toHaveBeenLastCalledWith(false);
        expect(setAlmanacVisible).toHaveBeenLastCalledWith(true);
        expect(ls.getItem(__test.HORIZON_KEY)).toBe('usual');
    });

    it('restores the saved state on the next load', () => {
        ls.setItem('condDockOpen', 'true');
        ls.setItem('condHorizon', 'usual');
        initCondDock();
        expect(hidden('cond-dock')).toBe(false);
        expect(document.querySelector('input[value="usual"]').checked).toBe(true);
        expect(setAlmanacVisible).toHaveBeenLastCalledWith(true);
    });

    it('vs Home runs the comparison alone, survives a reload, and stops with the dock', () => {
        initCondDock();
        expect(setHomeCompareVisible).toHaveBeenLastCalledWith(false);
        click('cond-open');
        const home = document.querySelector('input[value="home"]');
        home.checked = true;
        home.dispatchEvent(new Event('change', { bubbles: true }));
        expect(hidden('cond-home')).toBe(false);
        expect(hidden('cond-now')).toBe(true);
        expect(hidden('cond-typical')).toBe(true);
        for (const off of [setBandLabVisible, setWsprMatrixVisible, setAlmanacVisible]) expect(off).toHaveBeenLastCalledWith(false);
        expect(setHomeCompareVisible).toHaveBeenLastCalledWith(true);
        // The Kp line belongs to every horizon.
        expect(setGeomagVisible).toHaveBeenLastCalledWith(true);

        initCondDock();
        expect(__test.runtime.horizon).toBe('home');
        expect(setHomeCompareVisible).toHaveBeenLastCalledWith(true);
        click('cond-close');
        expect(setHomeCompareVisible).toHaveBeenLastCalledWith(false);
        expect(setGeomagVisible).toHaveBeenLastCalledWith(false);
    });

    it('Forecast runs alone and stops with the dock', () => {
        initCondDock();
        click('cond-open');
        const radio = document.querySelector('input[value="forecast"]');
        radio.checked = true;
        radio.dispatchEvent(new Event('change', { bubbles: true }));
        expect([hidden('cond-forecast'), hidden('cond-now'), hidden('cond-home')]).toEqual([false, true, true]);
        expect(setForecastViewVisible).toHaveBeenLastCalledWith(true);
        for (const off of [setBandLabVisible, setWsprMatrixVisible, setAlmanacVisible, setHomeCompareVisible]) expect(off).toHaveBeenLastCalledWith(false);
        click('cond-close');
        expect(setForecastViewVisible).toHaveBeenLastCalledWith(false);
    });

    it('falls back to Now on an unknown saved horizon', () => {
        ls.setItem('condHorizon', 'someday');
        initCondDock();
        expect(__test.runtime.horizon).toBe('now');
    });

    it('closing stops every pipeline and shows the collapsed row again', () => {
        initCondDock();
        click('cond-open');
        click('cond-close');
        expect(hidden('cond-dock')).toBe(true);
        expect(hidden('cond-collapsed')).toBe(false);
        expect(setBandLabVisible).toHaveBeenLastCalledWith(false);
        expect(setWsprMatrixVisible).toHaveBeenLastCalledWith(false);
        expect(setAlmanacVisible).toHaveBeenLastCalledWith(false);
    });

    it('moves focus into the dock on open and back to the toggle on close', () => {
        initCondDock();
        click('cond-open');
        expect(document.activeElement.id).toBe('cond-tab-conditions');
        click('cond-close');
        expect(document.activeElement.id).toBe('cond-open');
    });

    it('labels the qth the stream runs for, not a half-typed locator', () => {
        initCondDock();
        const before = document.getElementById('cond-qth').textContent;
        document.getElementById('qth').value = 'FN3';
        document.getElementById('qth').dispatchEvent(new Event('input'));
        state.streamQth = 'JO32';
        expect(document.getElementById('cond-qth').textContent).toBe(before);
        state.streamQth = 'JO62';
        window.dispatchEvent(new CustomEvent(STREAM_QTH_EVENT, { detail: { qth: 'JO62' } }));
        expect(document.getElementById('cond-qth').textContent).toBe('JO62');
        state.streamQth = '';
    });

    it('marks pointer focus on the time selector until a key press or blur', () => {
        initCondDock();
        const select = document.getElementById('band-lab-time-range');
        const marked = () => select.classList.contains('is-pointer-focus');
        const fire = (type) => select.dispatchEvent(new Event(type));
        expect(marked()).toBe(false);
        fire('pointerdown');
        expect(marked()).toBe(true);
        fire('keydown');
        expect(marked()).toBe(false);
        fire('pointerdown');
        fire('blur');
        expect(marked()).toBe(false);
    });
});
