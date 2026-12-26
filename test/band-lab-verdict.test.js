import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { buildGlobalDecision, enabledOverall, getBandRow, hasStationBands, initBandLab, setBandLabVisible, updateBandLab } from '../static/band-lab.js';
import { state } from '../static/state.js';

const GOOD = { label: 'Good: probably worth turning the radio on', className: 'is-go' };
const FAIR = { label: 'Fair: worth monitoring', className: 'is-watch' };
const POOR = { label: 'Poor: not much to expect right now', className: 'is-wait' };
const NO_DATA = { label: 'Not enough data yet', className: 'is-wait' };

describe('buildGlobalDecision (Band stats verdict)', () => {
    it('maps the backend overall status to one verdict', () => {
        expect(buildGlobalDecision('green', 0.8, 2)).toEqual(GOOD);
        expect(buildGlobalDecision('yellow', 0.8, 2)).toEqual(FAIR);
        expect(buildGlobalDecision('red', 0.8, 2)).toEqual(POOR);
    });

    it('needs a recommended enabled band for the go verdict', () => {
        expect(buildGlobalDecision('green', 0.9, 0)).toEqual(FAIR);
        // Recommended bands do not lift yellow or red.
        expect(buildGlobalDecision('yellow', 0.9, 0)).toEqual(FAIR);
        expect(buildGlobalDecision('red', 0.9, 0)).toEqual(POOR);
    });

    it('says there is not enough data below 40% confidence, whatever the status', () => {
        for (const status of ['green', 'yellow', 'red', 'grey']) {
            expect(buildGlobalDecision(status, 0.39, 3)).toEqual(NO_DATA);
            expect(buildGlobalDecision(status, 0, 3)).toEqual(NO_DATA);
        }
        expect(buildGlobalDecision('green', Number.NaN, 3)).toEqual(NO_DATA);
        // The gate is inclusive at 40%.
        expect(buildGlobalDecision('green', 0.4, 1)).toEqual(GOOD);
    });

    it('treats grey, missing or unknown status as not enough data', () => {
        expect(buildGlobalDecision('grey', 0.9, 3)).toEqual(NO_DATA);
        expect(buildGlobalDecision(undefined, 0.9, 3)).toEqual(NO_DATA);
        expect(buildGlobalDecision('purple', 0.9, 3)).toEqual(NO_DATA);
    });
});

// Node's own (flag-gated) localStorage global shadows jsdom's here, so install
// a Map-backed one like the app.* tests do.
function installLocalStorageMock() {
    const store = new Map();
    const mock = {
        getItem: (key) => (store.has(String(key)) ? store.get(String(key)) : null),
        setItem: (key, value) => { store.set(String(key), String(value)); },
        removeItem: (key) => { store.delete(String(key)); },
        clear: () => { store.clear(); },
    };
    Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: mock });
    Object.defineProperty(window, 'localStorage', { configurable: true, value: mock });
}

// Rendering the summary through the real module: DOM fixture + mocked fetch.
function mountFixture(qth) {
    document.body.innerHTML = `
        <select id="band-lab-time-range"><option value="15">15 min</option></select>
        <div id="band-lab-content">
            <div id="band-lab-summary"></div>
        </div>
        <input id="qth" value="${qth}">
        <div id="band-container">
            <input type="checkbox" class="band-enable" value="20m" checked>
            <input type="checkbox" class="band-enable" value="15m" checked>
            <input type="checkbox" class="band-enable" value="10m">
        </div>
        <input type="radio" name="min-snr" value="none" checked>
    `;
}

async function flushMicrotasks() {
    for (let i = 0; i < 20; i += 1) await Promise.resolve();
}

describe('Band stats summary', () => {
    let payload;

    beforeEach(() => {
        installLocalStorageMock();
        state.liveSpots = [];
        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
        vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => payload })));
    });

    afterEach(() => {
        setBandLabVisible(false);
        vi.unstubAllGlobals();
        vi.restoreAllMocks();
    });

    it('shows one verdict from the backend status, without a separate condition line', async () => {
        payload = {
            status: 'yellow',
            condition: 'Fair',
            overall_score: 48.2,
            confidence: 72,
            bands: [
                { band: '10m', status: 'green' },
                { band: '20m', status: 'yellow' },
                { band: '15m', status: 'red' },
            ],
        };
        mountFixture('JO62');
        initBandLab();
        setBandLabVisible(true);
        await flushMicrotasks();

        const summary = document.getElementById('band-lab-summary');
        const badge = summary.querySelector('.band-lab-decision-badge');
        expect(badge.textContent).toBe('Fair: worth monitoring');
        expect(badge.classList.contains('is-watch')).toBe(true);
        expect(summary.querySelector('.band-lab-confidence').textContent).toBe('Confidence 72%');
        expect(summary.textContent).toContain('Score: 48.2');
        expect(summary.textContent).not.toContain('Condition');
        expect(summary.textContent).not.toContain('Decision');
        // 10m is disabled, so it is not offered as a best band.
        expect(summary.querySelector('.band-lab-summary-reco').textContent).toBe('Best now: 20m');
    });

    it('says there is not enough data at low confidence and when no band stands out', async () => {
        payload = {
            status: 'red',
            condition: 'Poor',
            overall_score: 12,
            confidence: 20,
            bands: [],
        };
        mountFixture('JO63');
        initBandLab();
        setBandLabVisible(true);
        await flushMicrotasks();

        const summary = document.getElementById('band-lab-summary');
        const badge = summary.querySelector('.band-lab-decision-badge');
        expect(badge.textContent).toBe('Not enough data yet');
        expect(badge.classList.contains('is-wait')).toBe(true);
        expect(summary.querySelector('.band-lab-summary-reco').textContent).toBe('No clear best band yet');
    });

    it('passes the station_bands entry of a band to its row, also for a band without a score', async () => {
        const weak = { band: '80m', meaning: 'per_station', level: 'weak' };
        payload = { status: 'red', overall_score: 12, confidence: 72, bands: [{ band: '20m', status: 'red' }], station_bands: [weak] };
        mountFixture('JO65');
        setBandLabVisible(true);
        await flushMicrotasks();
        expect(hasStationBands()).toBe(true);
        expect(getBandRow('80m')).toMatchObject({ metrics: null, station: weak });
        expect(getBandRow('20m').station).toBeNull();
        setBandLabVisible(false);
        expect(hasStationBands()).toBe(false);
    });

    it('has no station entry without the list', async () => {
        payload = { status: 'red', overall_score: 12, confidence: 72, bands: [{ band: '20m', status: 'red' }] };
        mountFixture('JO66');
        setBandLabVisible(true);
        await flushMicrotasks();
        expect(hasStationBands()).toBe(false);
        expect(getBandRow('20m').station).toBeNull();
    });

    it('keeps refreshing dx_conditions while the live window is empty', async () => {
        vi.useFakeTimers();
        try {
            payload = { status: 'yellow', overall_score: 48, confidence: 72, bands: [{ band: '20m', status: 'yellow' }] };
            mountFixture('JO64');
            setBandLabVisible(true);
            await flushMicrotasks();
            expect(fetch).toHaveBeenCalledTimes(1);

            // No spots arrive, so nothing calls updateBandLab: the panel's own
            // timer must refetch once the 15 s interval has passed.
            payload = { status: 'red', overall_score: 12, confidence: 72, bands: [{ band: '20m', status: 'red' }] };
            await vi.advanceTimersByTimeAsync(10000);
            expect(fetch).toHaveBeenCalledTimes(1);
            await vi.advanceTimersByTimeAsync(10000);
            expect(fetch).toHaveBeenCalledTimes(2);
            expect(document.querySelector('.band-lab-decision-badge').textContent).toBe('Poor: not much to expect right now');

            // A closed panel stops polling.
            setBandLabVisible(false);
            await vi.advanceTimersByTimeAsync(60000);
            expect(fetch).toHaveBeenCalledTimes(2);
        } finally {
            vi.useRealTimers();
        }
    });

    it('asks for a locator when none is set', () => {
        mountFixture('');
        setBandLabVisible(true);
        updateBandLab({ force: true });
        expect(document.getElementById('band-lab-summary').textContent).toBe('Enter your locator to see band conditions.');
    });
});

describe('enabledOverall', () => {
    const resp = {
        overall_score: 20, confidence: 70, status: 'red',
        bands: [
            { band: '10m', score: 70, confidence: 80, current_links: 40, status: 'green' },
            { band: '40m', score: 10, confidence: 70, current_links: 200, status: 'red' },
        ],
    };

    it('is the backend overall when every scored band is enabled', () => {
        expect(enabledOverall(resp, new Set(['10m', '40m', '20m']))).toEqual({ score: 20, confidence: 70, status: 'red' });
    });

    it('re-derives over the enabled bands so the verdict matches "Best now"', () => {
        expect(enabledOverall(resp, new Set(['10m', '6m']))).toEqual({ score: 70, confidence: 80, status: 'green' });
    });

    it('is grey when no scored band is enabled', () => {
        expect(enabledOverall(resp, new Set(['6m'])).status).toBe('grey');
    });
});
