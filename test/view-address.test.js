import { readFileSync } from 'node:fs';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
    BANDS, REGIONS, PAGE_DEFAULTS, normalizeQth, parseAddress, scheduleAddress, setAddressSource,
    squareOf, updateAddress, viewParts
} from '../static/view-address.js';
import { WSPR_REGIONS } from '../static/utils.js';

const view = (search) => parseAddress(search).view;

const FULL = {
    qth: 'JO32',
    bands: ['80m', '20m', '2m'],
    solo: '20m',
    age: 42,
    snr: { mode: 'cw', db: -15 },
    adj: true,
    panel: 'home',
    range: 60,
    src: ['pskr', 'rbn'],
    filter: { band: '20m', region: 'NA' },
    detail: { band: '160m', region: 'KH6' },
    home: 'JN58',
    at: 29,
    voacap: null,
    rbn: false,
    wspr: true,
};

// Do not change this address or its view: it stands for all links that people
// have already shared (R16).
const VERSION_1 = '?v=1&qth=JO32&bands=80m.20m.2m&solo=20m&age=42&snr=cw-15&adj=1&panel=home&range=60&src=pskr.rbn'
    + '&filter=20m.NA&detail=160m.KH6&home=JN58&at=1430&include_rbn=false&include_wspr=true';

const STANDARD_1 = {
    qth: 'JO32',
    bands: ['80m', '40m', '20m', '17m', '15m', '12m', '10m', '6m'],
    solo: '',
    age: 15,
    snr: { mode: 'ssb', db: 0 },
    adj: false,
    panel: 'closed',
    range: 15,
    src: ['wspr', 'pskr', 'rbn'],
    filter: null,
    detail: null,
    home: null,
    at: null,
    voacap: null,
    rbn: true,
    wspr: true,
};

beforeEach(() => window.history.replaceState(null, '', '/'));

describe('reading an address', () => {
    it('reads the fixed version 1 address, and the standard values of version 1', () => {
        expect(parseAddress(VERSION_1)).toEqual({ square: 'valid', view: FULL });
        expect(view('?v=1&qth=JO32')).toEqual(STANDARD_1);
    });

    it('takes an unknown version for the latest one', () => {
        for (const v of ['', '&v=99', '&v=x', '&v=toString']) expect(view(`?qth=JO32${v}`)).toEqual(STANDARD_1);
    });

    it('tells apart no square, a wrong square and a square', () => {
        expect(parseAddress('')).toEqual({ square: 'absent', view: null });
        expect(parseAddress('?bands=20m&tl=1')).toEqual({ square: 'absent', view: null });
        for (const qth of ['ZZ99', 'JO32WE', 'JO3', '', 'XX1AAA', 'Palma']) {
            expect(parseAddress(`?qth=${qth}&bands=20m`)).toEqual({ square: 'invalid', view: null });
        }
        expect(view('?qth=jo32').qth).toBe('JO32');
    });

    it('reads no band and missing bands differently', () => {
        expect(view('?qth=JO32&bands=none').bands).toEqual([]);
        expect(view('?qth=JO32&bands=').bands).toEqual(STANDARD_1.bands);
        expect(view('?qth=JO32&bands=11m').bands).toEqual(STANDARD_1.bands);
        expect(view('?qth=JO32&bands=20m.11m.80m').bands).toEqual(['80m', '20m']);
    });

    it('drops a shown-alone band that is not selected', () => {
        expect(view('?qth=JO32&bands=80m&solo=20m').solo).toBe('');
        expect(view('?qth=JO32&bands=80m&solo=80m').solo).toBe('80m');
    });

    it('takes values outside the limits as missing', () => {
        const bad = 'snr=ssb-31 snr=ssb11 snr=ssb snr=am0 age=0 age=61 age=1.5 range=45 adj=yes panel=usual src=foo include_rbn=no solo=20 v=2';
        for (const part of bad.split(' ')) expect(view(`?qth=JO32&${part}`), part).toEqual(STANDARD_1);
        for (const at of ['1410', '2430', '930', '']) {
            expect(view(`?qth=JO32&panel=home&at=${at}`), at).toEqual({ ...STANDARD_1, panel: 'home' });
        }
        expect(view('?qth=JO32&panel=home&at=0000').at).toBe(0);
    });

    it('reads the signal limits', () => {
        expect(view('?qth=JO32&snr=none').snr).toEqual({ mode: 'none' });
        expect(view('?qth=JO32&snr=ssb-30').snr).toEqual({ mode: 'ssb', db: -30 });
        expect(view('?qth=JO32&snr=cw10').snr).toEqual({ mode: 'cw', db: 10 });
    });

    it('loses only the part with an unknown region', () => {
        expect(view(VERSION_1.replace('filter=20m.NA', 'filter=20m.XX'))).toEqual({ ...FULL, filter: null });
    });

    it('uses home, time and detail only with a panel that has them', () => {
        expect(view(VERSION_1.replace('panel=home', 'panel=typical'))).toEqual({ ...FULL, panel: 'typical', home: null, at: null });
        expect(view(VERSION_1.replace('panel=home', 'panel=now'))).toEqual({ ...FULL, panel: 'now', detail: null, home: null, at: null });
    });

    it('reads the forecast panel with its hour and path, and the VOACAP layer with any panel', () => {
        const link = '?v=1&qth=JO32&panel=forecast&detail=20m.NA&home=JN58&at=1500&voacap=area';
        expect(view(link)).toEqual({ ...STANDARD_1, panel: 'forecast', detail: { band: '20m', region: 'NA' }, at: 30, voacap: 'area' });
        expect(view('?v=1&qth=JO32&voacap=area').voacap).toBe('area');
        for (const v of ['off', '', 'x']) expect(view(`?v=1&qth=JO32&voacap=${v}`).voacap).toBeNull();
    });

    it('always has PSKReporter as a source', () => {
        expect(view('?qth=JO32&src=wspr').src).toEqual(['wspr', 'pskr']);
    });

    it('knows the bands and regions of the page', () => {
        const html = readFileSync(path.resolve(__dirname, '../static/index.html'), 'utf8');
        const rail = [...html.matchAll(/class="form-check-input band-enable" value="(\w+)"( checked)?/g)];
        expect(rail.map((m) => m[1])).toEqual(BANDS);
        expect(rail.filter((m) => m[2]).map((m) => m[1])).toEqual(PAGE_DEFAULTS.bands);
        expect(REGIONS).toEqual(WSPR_REGIONS);
    });
});

describe('writing an address', () => {
    it('writes every part in the order of the format, and reads it back equal', () => {
        updateAddress(viewParts(FULL));
        expect(window.location.search).toBe(VERSION_1);
        expect(view(window.location.search)).toEqual(FULL);
        window.history.replaceState(null, '', '/');
        updateAddress(viewParts(STANDARD_1));
        expect(window.location.search).toBe('?v=1&qth=JO32&bands=80m.40m.20m.17m.15m.12m.10m.6m&age=15&snr=ssb0&adj=0'
            + '&panel=closed&range=15&src=wspr.pskr.rbn&include_rbn=true&include_wspr=true');
        expect(view(window.location.search)).toEqual(STANDARD_1);
    });

    it('writes the VOACAP layer only while it is on', () => {
        const forecast = { ...STANDARD_1, panel: 'forecast', at: 30, voacap: 'area' };
        updateAddress(viewParts(forecast));
        expect(window.location.search).toContain('&at=1500&voacap=area&');
        expect(view(window.location.search)).toEqual(forecast);
        updateAddress(viewParts({ ...forecast, voacap: 'off' }));
        expect(window.location.search).not.toContain('voacap');
    });

    it('removes parts that no longer apply', () => {
        window.history.replaceState(null, '', `/${VERSION_1}`);
        updateAddress(viewParts({ ...FULL, bands: [], panel: 'closed', filter: null, snr: { mode: 'none' } }));
        expect(window.location.search).toBe('?v=1&qth=JO32&bands=none&age=42&snr=none&adj=1&panel=closed&range=60&src=pskr.rbn&include_rbn=false&include_wspr=true');
    });

    it('never writes more than a square', () => {
        const parts = viewParts({ ...FULL, qth: 'JO32WE', home: 'jn58td12' });
        expect([parts.qth, parts.home]).toEqual(['JO32', 'JN58']);
        expect(viewParts({ ...FULL, home: 'XX1AAA' }).home).toBeNull();
        for (const qth of ['XX1AAA', 'ZZ99', 'Palma', '']) {
            window.history.replaceState(null, '', `/${VERSION_1}`);
            updateAddress(viewParts({ ...FULL, qth }));
            expect(window.location.search).toBe('?include_rbn=false&include_wspr=true');
        }
    });

    it('keeps the state, the path, the hash and unknown parts, and adds no history step', () => {
        window.history.replaceState({ view: 'own', other: 1 }, '', '/index.html?hk-demo=1&tl=1#x');
        const steps = window.history.length;
        expect(updateAddress(viewParts(STANDARD_1))).toBe(true);
        expect(window.history.state).toEqual({ view: 'own', other: 1 });
        expect(window.history.length).toBe(steps);
        expect(window.location.pathname).toBe('/index.html');
        expect(window.location.hash).toBe('#x');
        const p = new URLSearchParams(window.location.search);
        expect([p.get('hk-demo'), p.get('tl'), p.get('qth')]).toEqual(['1', '1', 'JO32']);
    });
});

describe('scheduleAddress', () => {
    let replace;
    beforeEach(() => {
        vi.useFakeTimers();
        replace = vi.spyOn(window.history, 'replaceState');
    });
    afterEach(() => {
        setAddressSource(null);
        vi.useRealTimers();
        vi.restoreAllMocks();
    });

    it('writes once for five changes in 100 ms, with the last value', () => {
        let age = 0;
        setAddressSource(() => viewParts({ ...STANDARD_1, age }));
        for (age = 10; age < 15; age += 1) {
            scheduleAddress();
            vi.advanceTimersByTime(20);
        }
        age = 14;
        vi.advanceTimersByTime(1000);
        expect(replace).toHaveBeenCalledTimes(1);
        expect(view(window.location.search).age).toBe(14);
    });

    it('does not write an unchanged address, or without a view', () => {
        window.history.replaceState(null, '', '/?hk-demo');
        updateAddress(viewParts(STANDARD_1));
        replace.mockClear();
        setAddressSource(() => viewParts(STANDARD_1));
        scheduleAddress();
        vi.advanceTimersByTime(1000);
        setAddressSource(() => null);
        scheduleAddress();
        vi.advanceTimersByTime(1000);
        expect(replace).not.toHaveBeenCalled();
    });
});

describe('places', () => {
    it('squareOf cuts locators and refuses everything else', () => {
        for (const place of ['JO32', 'jo32we', 'JO32XX', ' JO32WE12 ']) expect(squareOf(place)).toBe('JO32');
        for (const place of ['ZZ99', 'JO3', 'JO32W', 'JO32YA', 'XX1AAA', '', null, undefined]) expect(squareOf(place)).toBe('');
    });

    it('normalizeQth shortens all subsquares and keeps callsigns', () => {
        for (const place of ['JO32', 'JO32WE', 'JO32XX', 'JO32KB']) expect(normalizeQth(place)).toBe('JO32');
        expect(normalizeQth('XX1AAA/P')).toBe('XX1AAA/P');
        for (const place of ['PALMA', '123', 'JO', 'A;1']) expect(normalizeQth(place)).toBe('');
    });
});
