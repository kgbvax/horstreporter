import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// Setting the locator from code (map double click, geolocation) must restart
// the stream on the new locator. The Svelte store writes #qth only on its next
// flush, so window.__horstSetQTH is modelled here as asynchronous: a restart
// that reads the field before the flush would reopen the stream on the old QTH.

vi.mock('../static/config.js', () => ({
    loadConfig: () => ({ initialCenter: [52, 7], initialZoom: 4 })
}));

const mockMap = {
    on: vi.fn(),
    invalidateSize: vi.fn(),
    setView: vi.fn(),
    removeLayer: vi.fn(),
    getZoom: vi.fn(() => 4)
};

vi.mock('../static/map.js', () => ({
    initMap: vi.fn(),
    setTheme: vi.fn(),
    syncMercatorCountryLayer: vi.fn(async () => {}),
    syncMercatorGraylineLayer: vi.fn(async () => {}),
    syncMercatorDxccLabelLayer: vi.fn(async () => {}),
    map: mockMap
}));

vi.mock('../static/azimuth-runtime.js', async (importOriginal) => {
    const names = Object.keys(await importOriginal());
    return {
        ...Object.fromEntries(names.map((n) => [n, vi.fn()])),
        isAzimuthEnabled: vi.fn(() => true),
        loadAzimuthWorldGeoJson: vi.fn(async () => ({})),
        getAzimuthLatLngFromClientPoint: vi.fn(() => ({ lat: 48.1, lng: 11.6 })),
        getAzimuthCenter: vi.fn(() => [52, 7]),
        clampAzimuthZoom: vi.fn((z) => z),
        clampAzimuthHorizonKm: vi.fn((km) => km),
        getAzimuthHiddenGridSquaresCount: vi.fn(() => 0)
    };
});

vi.mock('../static/ui.js', () => ({ initUI: vi.fn(), attachUITooltipEvents: vi.fn() }));
vi.mock('../static/renderers.js', () => ({
    visibleMapSpots: (spots) => spots || [],
    setRailSpanOverride: vi.fn(),
    updateMapVisualization: vi.fn(),
    updateBandLabels: vi.fn(),
    refreshBandLabels: vi.fn(),
    setBandNormalRateProvider: vi.fn(),
    clearWsprMarkers: vi.fn(),
    resetRenderFingerprint: vi.fn()
}));
vi.mock('../static/cond-now.js', () => ({ initCondNow: vi.fn() }));
vi.mock('../static/cond-dock.js', () => ({ initCondDock: vi.fn(), dockPanel: () => 'closed' }));
vi.mock('../static/band-lab.js', () => ({
    initBandLab: vi.fn(),
    updateBandLab: vi.fn(),
    getBandLabLookbackMinutes: vi.fn(() => 15),
    getBandNormalRate: vi.fn(() => null)
}));
vi.mock('../static/wspr-matrix.js', () => ({
    initWsprMatrix: vi.fn(),
    updateWsprMatrix: vi.fn(),
    clearDrillDown: vi.fn(),
    updateDrillDownButton: vi.fn(),
    matrixSources: () => []
}));

const streams = [];
const lastQth = () => new URL(streams.at(-1), 'http://localhost').searchParams.get('qth');

async function boot(projection) {
    document.body.innerHTML = `
        <div id="controls"></div>
        <form id="fetch-form"></form>
        <input id="qth" value="JO32" />
        <input id="minutes" value="15" />
        <button id="btn-submit" data-mode="stop"></button>
        <button id="btn-geo"></button>
        <div id="stream-status"></div>
        <canvas id="azimuth-canvas"></canvas>
        <input type="radio" name="projection-select" value="mercator" ${projection === 'mercator' ? 'checked' : ''} />
        <input type="radio" name="projection-select" value="azimuthal" ${projection === 'azimuthal' ? 'checked' : ''} />
    `;
    vi.resetModules();
    await import('../static/app.js');
    await vi.waitFor(() => expect(mockMap.on.mock.calls.some(([type]) => type === 'dblclick')).toBe(true));
    streams.length = 0;
}

describe('setting the locator from code restarts the stream on it', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        const store = new Map();
        vi.stubGlobal('localStorage', {
            getItem: (k) => (store.has(k) ? store.get(k) : null),
            setItem: (k, v) => store.set(k, String(v)),
            removeItem: (k) => store.delete(k),
            clear: () => store.clear()
        });
        const layer = { addTo: vi.fn(() => layer) };
        vi.stubGlobal('L', { rectangle: () => layer, marker: () => layer, divIcon: () => ({}) });
        vi.stubGlobal('fetch', vi.fn(async () => ({ ok: false, status: 404, json: async () => ({}), text: async () => '' })));
        vi.stubGlobal('EventSource', vi.fn(function EventSource(url) {
            this.close = vi.fn();
            this.addEventListener = vi.fn();
            streams.push(url);
        }));
        window.__horstSetQTH = (v) => queueMicrotask(() => {
            const input = document.getElementById('qth');
            if (input) input.value = v;
        });
    });

    afterEach(() => {
        delete window.__horstSetQTH;
        vi.unstubAllGlobals();
    });

    it('Mercator double click', async () => {
        await boot('mercator');
        const [, onDblClick] = mockMap.on.mock.calls.find(([type]) => type === 'dblclick');
        onDblClick({ latlng: { lat: 48.1, lng: 11.6 } });
        expect(streams).toHaveLength(1);
        expect(lastQth()).toBe('JN58');
    });

    it('azimuthal double click', async () => {
        await boot('azimuthal');
        document.getElementById('azimuth-canvas').dispatchEvent(new MouseEvent('dblclick', { clientX: 10, clientY: 10 }));
        expect(streams).toHaveLength(1);
        expect(lastQth()).toBe('JN58');
    });

    describe('city names', () => {
        const type = (value) => {
            const input = document.getElementById('qth');
            input.focus();
            input.value = value;
            input.dispatchEvent(new Event('input', { bubbles: true }));
            return input;
        };
        const cityList = () => document.querySelectorAll('.place-list:not([hidden]) .place-option');
        beforeEach(async () => {
            await boot('mercator');
            // In the page the field and the button are inside the form.
            const form = document.getElementById('fetch-form');
            form.append(document.getElementById('qth'), document.getElementById('btn-submit'));
            fetch.mockImplementation(async (url) => (String(url).startsWith('/api/places')
                ? { ok: true, json: async () => ({ places: [{ name: 'Palma', country: 'ES', locator: 'JM19' }] }) }
                : { ok: false, status: 404, json: async () => ({}), text: async () => '' }));
        });

        it('Enter shows the cities, a second Enter starts the stream on the locator', async () => {
            const input = type('Palma');
            const enter = () => input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
            enter();
            await vi.waitFor(() => expect(cityList()).toHaveLength(1));
            expect(streams).toHaveLength(0);
            enter();
            expect(streams).toHaveLength(1);
            expect(lastQth()).toBe('JM19');
            expect(input.value).toBe('JM19');
            expect(localStorage.getItem('qth')).toBe('JM19');
        });

        it('a click on Go takes the city, a submit by other code does not', async () => {
            type('Palma');
            await vi.waitFor(() => expect(cityList()).toHaveLength(1));
            const button = document.getElementById('btn-submit');
            button.dataset.mode = 'go';
            document.getElementById('fetch-form').dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }));
            expect(streams).toHaveLength(0);
            expect(document.getElementById('stream-status').textContent).toContain('Choose a city from the list');
            button.click();
            expect(lastQth()).toBe('JM19');
        });
    });

    it('geolocation button', async () => {
        await boot('mercator');
        vi.stubGlobal('navigator', {
            ...navigator,
            geolocation: { getCurrentPosition: (ok) => ok({ coords: { latitude: 48.1, longitude: 11.6 } }) }
        });
        document.getElementById('btn-geo').click();
        expect(streams).toHaveLength(1);
        expect(lastQth()).toBe('JN58');
    });
});
