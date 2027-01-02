import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../static/map.js', () => ({ map: null, worldImageLayer: vi.fn(), afterDecode: vi.fn() }));
vi.mock('../static/azimuth-runtime.js', () => ({ setAzimuthUnderlay: vi.fn() }));

// A worker that answers on request.
const workers = [];
class FakeWorker {
    constructor() { this.terminated = false; workers.push(this); }
    postMessage(data) { this.job = data; }
    terminate() { this.terminated = true; }
    send(points) { for (const p of points) this.onmessage({ data: { index: p.index, values: new Int16Array(648).fill(500) } }); }
}
const live = () => workers.filter((w) => !w.terminated);

const PAGE = `<input id="qth" value="JO32"><div id="band-container" data-focus-band="20m"></div>
    <input type="checkbox" class="band-enable" value="20m" checked><input type="checkbox" class="band-enable" value="40m" checked><input type="checkbox" class="band-enable" value="6m" checked>
    <input type="radio" name="min-snr" value="none" checked>
    <button data-voacap-mode="off"></button><button data-voacap-mode="area"></button><button data-voacap-mode="diff"></button>
    <div id="forecast-label" hidden><strong class="fc-title"></strong><span class="fc-text"></span><button class="fc-now"></button><div class="fc-legend"></div></div>
    <div id="forecast-bar"><input id="forecast-time" type="range" min="0" max="23" value="0"><output id="forecast-time-text"></output><button id="forecast-now"></button></div>
    <div id="forecast-body"></div>`;

const NOW = Date.UTC(2027, 0, 2, 15, 10);
let forecast, mapLayer, view, clock, state, render, onTime, replay, answers;
const flush = async () => { for (let i = 0; i < 20; i += 1) await Promise.resolve(); };

beforeEach(async () => {
    vi.useFakeTimers({ now: NOW });
    vi.resetModules();
    workers.length = 0;
    const stored = new Map();
    vi.stubGlobal('localStorage', {
        getItem: (k) => stored.get(k) ?? null, setItem: (k, v) => stored.set(k, String(v)), removeItem: (k) => stored.delete(k),
    });
    document.body.innerHTML = PAGE;
    vi.stubGlobal('Worker', FakeWorker);
    Object.defineProperty(navigator, 'hardwareConcurrency', { value: 8, configurable: true });
    answers = {
        '/api/solar': { available: true, month: '2027-01', sunspot_number: 40, basis: 'today', measured_at: NOW / 1000 - 600, source: 'KC2G' },
        '/api/call_square': { square: 'JN58' },
        '/api/heard_squares': { squares: [], feed_lag_seconds: 0, activity: { known: true, near: { '20m': 9 }, blocks: {} } },
        '/api/prop_intel/v2': { cells: [], cell_reasons: [] },
        '/api/geomag': { storm: { active: true } },
        '/api/almanac': { m_min: 10, lanes: [{ band: '20m', region: 'NA', n: Array(48).fill(15), m: Array(48).fill(30) }] },
    };
    vi.stubGlobal('fetch', vi.fn(async (url) => {
        const body = answers[String(url).split('?')[0]];
        return { ok: Boolean(body), status: body ? 200 : 503, json: async () => body };
    }));
    forecast = await import('../static/forecast.js');
    mapLayer = await import('../static/forecast-map.js');
    view = await import('../static/forecast-view.js');
    clock = await import('../static/data-now.js');
    ({ state } = await import('../static/state.js'));
    render = vi.fn();
    onTime = vi.fn();
    replay = false;
    forecast.initForecast({ isReplay: () => replay });
    view.initForecastView();
    mapLayer.initForecastMap({ isAzimuth: () => true, render, onTime });
});
afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

async function ready(mode = 'area') {
    forecast.setForecastMode(mode);
    await flush();
    for (const w of live()) w.send(w.job.points);
    await flush();
}
const label = () => document.getElementById('forecast-label');

describe('the calculation', () => {
    it('does not start before the layer or the tab needs it', async () => {
        await flush();
        expect(fetch).not.toHaveBeenCalled();
        expect(workers).toHaveLength(0);
        expect(label().hidden).toBe(true);
    });
    it('shares the points between two workers and can be read after the coarse grid', async () => {
        forecast.setForecastMode('area');
        await flush();
        expect(live()).toHaveLength(2);
        const jobs = live().map((w) => w.job);
        expect(jobs[0]).toMatchObject({ month: 1, base: { year: 2027, month: 1, ssn: 40, from: { lat: 52.5, lng: 7 } } });
        expect(new Set(jobs.flatMap((j) => j.points.map((p) => p.index))).size).toBe(504);
        expect(forecast.currentForecast()).toBeNull();
        expect(label().textContent).toContain('Calculating, 0%');
        live()[0].send(jobs[0].points.slice(0, 66));
        expect(forecast.currentForecast()).toBeNull();
        live()[1].send(jobs[1].points.slice(0, 66));
        expect(forecast.currentForecast().step).toBe(2);
        for (const [i, w] of live().entries()) w.send(jobs[i].points.slice(66));
        expect(forecast.currentForecast().step).toBe(1);
        expect(live()).toHaveLength(0);
        expect(label().textContent).toContain('today\'s ionosphere');
        expect(render).toHaveBeenCalled();
    });
    it('stops for a new place, and keeps the finished forecasts', async () => {
        await ready();
        const first = forecast.currentForecast();
        state.streamQth = 'DL1ABC';
        window.dispatchEvent(new CustomEvent('horst:stream-qth'));
        await flush();
        expect(forecast.forecastSquare()).toBe('JN58');
        expect(forecast.currentForecast()).toBeNull();
        const old = live();
        state.streamQth = 'JO32';
        window.dispatchEvent(new CustomEvent('horst:stream-qth'));
        await flush();
        expect(old.every((w) => w.terminated)).toBe(true);
        expect(forecast.currentForecast()).toBe(first);
    });
    it('follows a new state of the ionosphere, and shows the old forecast until the new one is complete', async () => {
        await ready();
        const first = forecast.currentForecast();
        answers['/api/solar'] = { ...answers['/api/solar'], sunspot_number: 42 };
        await vi.advanceTimersByTimeAsync(31 * 60_000);
        expect(live()).toHaveLength(0); // too small a change
        answers['/api/solar'] = { ...answers['/api/solar'], sunspot_number: 30 };
        await vi.advanceTimersByTimeAsync(31 * 60_000);
        expect(live()).toHaveLength(2);
        live()[0].send(live()[0].job.points);
        expect(forecast.currentForecast()).toBe(first);
        expect(label().textContent).not.toContain('rough');
        live()[0].send(live()[1].job.points);
        expect(forecast.currentForecast().ssn).toBe(30);
    });
    it('says when there is only a value for the month', async () => {
        answers['/api/solar'] = { available: true, month: '2027-01', sunspot_number: 53, basis: 'month', source: 'NOAA SWPC' };
        view.setForecastViewVisible(true);
        await ready();
        expect(label().textContent).toContain('typical January day, no value for today');
        expect(document.getElementById('forecast-note').textContent).toContain('sunspot number 53 (NOAA SWPC)');
    });
    it('says what is missing', async () => {
        state.streamQth = 'XX1XX';
        answers['/api/call_square'] = { square: '' };
        forecast.setForecastMode('area');
        await flush();
        expect(label().textContent).toContain('square of this callsign is not known');
    });
    it('tries again after a failure', async () => {
        const solar = answers['/api/solar'];
        answers['/api/solar'] = null;
        vi.spyOn(console, 'warn').mockImplementation(() => {});
        forecast.setForecastMode('area');
        await flush();
        expect(label().textContent).toContain('not available now');
        answers['/api/solar'] = solar;
        await vi.advanceTimersByTimeAsync(90_000);
        expect(live()).toHaveLength(2);
    });
    it('ends an unfinished run when nobody reads it', async () => {
        forecast.setForecastMode('area');
        await flush();
        forecast.setForecastMode('off');
        expect(live()).toHaveLength(0);
        expect(localStorage.getItem('voacapLayer')).toBe('off');
    });
});

describe('the chosen hour', () => {
    it('hides the live spots, moves the grayline and ends with the clock', async () => {
        await ready();
        forecast.chooseHour(NOW + 3 * 3600_000);
        expect(forecast.chosenHour()).toBe(Date.UTC(2027, 0, 2, 18));
        expect(forecast.forecastHour()).toBe(18);
        expect(clock.dataNow()).toBe(Date.UTC(2027, 0, 2, 18));
        expect(mapLayer.forecastHidesSpots()).toBe(true);
        expect(onTime).toHaveBeenCalledTimes(1);
        expect(label().textContent).toContain('live spots hidden');
        label().querySelector('.fc-now').click();
        expect(clock.getDataNowMs()).toBeNull();
        expect(mapLayer.forecastHidesSpots()).toBe(false);
        forecast.chooseHour(NOW + 3600_000);
        await vi.advanceTimersByTimeAsync(51 * 60_000);
        expect(forecast.chosenHour()).toBeNull();
    });
    it('leaves the map alone while the layer is off', async () => {
        view.setForecastViewVisible(true);
        await flush();
        forecast.chooseHour(NOW + 3 * 3600_000);
        expect(clock.getDataNowMs()).toBeNull();
        expect(mapLayer.forecastHidesSpots()).toBe(false);
        forecast.setForecastMode('area');
        expect(clock.getDataNowMs()).toBe(Date.UTC(2027, 0, 2, 18));
        forecast.setForecastMode('off');
        expect(clock.getDataNowMs()).toBeNull();
    });
    it('follows a replay and never takes its clock', async () => {
        await ready();
        forecast.chooseHour(NOW + 3 * 3600_000);
        forecast.dropChosenHour();
        replay = true;
        clock.setDataNowMs(Date.UTC(2027, 0, 2, 4, 40));
        forecast.chooseHour(NOW + 3 * 3600_000);
        expect(forecast.chosenHour()).toBeNull();
        expect(forecast.forecastHour()).toBe(4.75);
        forecast.setForecastMode('off');
        expect(clock.getDataNowMs()).toBe(Date.UTC(2027, 0, 2, 4, 40));
    });
});

describe('the map layer', () => {
    it('keeps its picture while nothing changes', async () => {
        await ready();
        const { picture } = mapLayer.__test.runtime;
        expect(picture).toMatchObject({ kind: 'area', bands: [{ band: '20m' }] });
        expect(mapLayer.syncForecastMap()).toBe(false);
        expect(mapLayer.__test.runtime.picture).toBe(picture);
        document.getElementById('band-container').dataset.focusBand = '6m';
        expect(mapLayer.syncForecastMap()).toBe(true);
        expect(label().textContent).toContain('VOACAP does not cover 6m.');
        document.getElementById('band-container').dataset.focusBand = '';
        mapLayer.syncForecastMap();
        expect(label().textContent).toContain('highest open band');
    });
    it('shows the difference for one band now', async () => {
        await ready('diff');
        expect(fetch.mock.calls.map((c) => c[0])).toContain('/api/heard_squares?qth=JO32&rings=auto&minutes=30&enabled_bands=20m&active=1');
        expect(mapLayer.__test.runtime.picture).toMatchObject({ kind: 'diff', blocks: [], proof: true });
        forecast.chooseHour(NOW + 3 * 3600_000);
        expect(label().textContent).toContain('needs the present hour');
        forecast.chooseHour(null);
        document.getElementById('band-container').dataset.focusBand = '';
        document.querySelectorAll('.band-enable').forEach((c) => { c.checked = true; });
        mapLayer.syncForecastMap();
        expect(label().textContent).toContain('Select one band');
    });
});

describe('the Forecast tab', () => {
    const cell = (path) => document.querySelector(`[data-path="${path}"]`);
    async function open() {
        view.setForecastViewVisible(true);
        await flush();
        for (const w of live()) w.send(w.job.points);
        await flush();
    }
    it('marks what the reports say now, and the storm', async () => {
        answers['/api/prop_intel/v2'] = {
            cells: [{ band: '20m', region: 'NA', spot_count: 4, sources: [{ best_snr_db: -10 }] }],
            cell_reasons: [{ band: '40m', region: 'JA', reason: 'closed' }, { band: '40m', region: 'VK', reason: 'nobody' }],
        };
        await open();
        expect(cell('20m|NA').getAttribute('aria-label')).toBe('20m to North America: likely. Heard now, as forecast.');
        expect(cell('40m|JA').getAttribute('aria-label')).toContain('nothing is heard now');
        expect(cell('40m|VK').textContent).toBe('');
        expect(document.getElementById('forecast-storm').textContent).toContain('magnetic storm');
    });
    it('moves the hour with the slider and links it', async () => {
        await open();
        const slider = document.getElementById('forecast-time');
        slider.value = '9';
        slider.dispatchEvent(new Event('input', { bubbles: true }));
        expect(view.shownForecast()).toEqual({ detail: null, at: 0 });
        expect(cell('20m|NA').textContent).toBe('');
        cell('20m|NA').click();
        await flush();
        expect(document.querySelectorAll('#forecast-detail polyline')).toHaveLength(2);
        document.getElementById('forecast-now').click();
        view.linkForecast({ detail: { band: '40m', region: 'JA' }, at: 30 });
        expect(view.shownForecast()).toEqual({ detail: { band: '40m', region: 'JA' }, at: null }); // 15 UTC is now
        view.linkForecast({ detail: null, at: 28 });
        expect(forecast.chosenHour()).toBe(Date.UTC(2027, 0, 3, 14));
    });
    it('goes through the cells with the arrow keys', async () => {
        await open();
        cell('80m|EU').focus();
        for (const key of ['ArrowDown', 'End', 'ArrowRight', 'ArrowLeft']) document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true }));
        expect(document.activeElement.dataset.path).toBe('60m|CAR');
        document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
        expect(document.activeElement.dataset.path).toBe('60m|CAR');
        expect(document.querySelector('.hc-detail-title').textContent).toContain('60m to Caribbean');
    });
    it('reads the live answer and the usual days', () => {
        const live = { reports: 1, best: -20, empty: false };
        expect(view.liveMark(2, live, 13)).toBe('as');
        expect(view.liveMark(2, live, 34)).toBe('');
        expect(view.liveMark(0, live, 13)).toBe('');
        expect(view.liveMark(0, { ...live, reports: 2 }, 13)).toBe('better');
        expect(view.liveMark(1, { reports: 0, best: -Infinity, empty: true }, 13)).toBe('');
        expect(view.readUsual({ m_min: 10, lanes: [{ band: '20m', region: 'NA', n: [5, 1], m: [20, 9] }] }).get('20m|NA')).toEqual([0.25, null]);
        expect(view.curveParts((s) => (s < 3 ? 1 : null), 0)).toEqual(['0,4.0 10,4.0 20,4.0']);
    });
});
