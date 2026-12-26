import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SEARCH_DELAY_MS, __test, addPlaceSearch, takePlace } from '../static/place-search.js';

const PALMA = { name: 'Palma', country: 'ES', locator: 'JM19' };
const PALMAS = { name: 'Las Palmas', country: 'ES', locator: 'IL28' };
let answer;
let picked;

const input = () => document.getElementById('qth');
const list = () => document.querySelector('.place-list:not([hidden])');
const options = () => [...document.querySelectorAll('.place-list:not([hidden]) .place-option')];
const urls = () => fetch.mock.calls.map(([u]) => String(u));
const wait = (ms = SEARCH_DELAY_MS) => vi.advanceTimersByTimeAsync(ms);
const type = (value) => {
    input().focus();
    input().value = value;
    input().dispatchEvent(new Event('input', { bubbles: true }));
};
const press = (key) => {
    const e = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true });
    input().dispatchEvent(e);
    return e;
};
const reply = (places) => ({ ok: true, json: async () => ({ places }) });

beforeEach(() => {
    vi.useFakeTimers();
    document.body.innerHTML = '<input id="qth"><input id="other"><button id="go">Go</button><div id="place-status" role="status"></div>';
    picked = [];
    answer = async () => reply([PALMA, PALMAS]);
    vi.stubGlobal('fetch', vi.fn((url, opts) => answer(url, opts)));
    addPlaceSearch('qth', (loc) => picked.push(loc));
});
afterEach(() => {
    __test.reset();
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

describe('when it asks', () => {
    it('stays silent for locators, callsigns, short texts and other fields', async () => {
        for (const text of ['', 'J', 'JO', 'JO32', 'DL9ET', 'EA6/DL9ET', '   ']) { type(text); await wait(); }
        document.getElementById('other').value = 'Palma';
        document.getElementById('other').dispatchEvent(new Event('input', { bubbles: true }));
        await wait();
        expect(fetch).not.toHaveBeenCalled();
        expect(takePlace('qth', 'JO32')).toBe(false);
        expect(takePlace('other', 'Palma')).toBe(false);
    });

    it('asks once after the last key and escapes the text for the address', async () => {
        type('Pal'); await wait(SEARCH_DELAY_MS - 1);
        type('Palma de'); await wait(SEARCH_DELAY_MS - 1);
        expect(fetch).not.toHaveBeenCalled();
        await wait(1);
        expect(urls()).toEqual(['/api/places?q=Palma+de']);
        expect(options().map((o) => o.textContent)).toEqual(['Palma, ESJM19', 'Las Palmas, ESIL28']);
    });

    it('cancels the old request, and its late answer changes nothing', async () => {
        const waiting = [];
        answer = (_, { signal }) => new Promise((resolve) => waiting.push({ resolve, signal }));
        type('Pal'); await wait();
        type('Köln'); await wait();
        expect(waiting[0].signal.aborted).toBe(true);
        waiting[1].resolve(reply([{ name: 'Köln', country: 'DE', locator: 'JO30' }]));
        await wait(0);
        waiting[0].resolve(reply([PALMA]));
        await wait(0);
        expect(options().map((o) => o.textContent)).toEqual(['Köln, DEJO30']);
    });

    it('closes when a digit makes it a locator or a callsign', async () => {
        type('Palma'); await wait();
        type('Palma1');
        expect(list()).toBe(null);
        expect(takePlace('qth', 'Palma1')).toBe(false);
    });
});

describe('choosing', () => {
    it('takes the first city, or the one that the arrow keys mark', async () => {
        type('Palma'); await wait();
        expect(input().getAttribute('aria-activedescendant')).toBe('place-option-0');
        expect(takePlace('qth', 'Palma')).toBe(true);
        expect(picked).toEqual(['JM19']);
        expect(input().value).toBe('JM19');
        expect(list()).toBe(null);

        type('Palma'); await wait();
        expect(press('ArrowDown').defaultPrevented).toBe(true);
        expect(options()[1].getAttribute('aria-selected')).toBe('true');
        press('ArrowDown'); press('ArrowUp');
        takePlace('qth', 'Palma');
        expect(picked).toEqual(['JM19', 'IL28']);
    });

    it('takes a tapped city without losing the focus', async () => {
        type('Palma'); await wait();
        const down = new MouseEvent('mousedown', { bubbles: true, cancelable: true });
        options()[1].dispatchEvent(down);
        expect(down.defaultPrevented).toBe(true);
        options()[1].querySelector('b').click();
        expect(picked).toEqual(['IL28']);
    });

    it('takes the city when the click on Go closed the list', async () => {
        type('Palma'); await wait();
        document.getElementById('go').focus();
        expect(list()).toBe(null);
        takePlace('qth', 'Palma');
        expect(picked).toEqual(['JM19']);
    });

    it('never takes a city of an older text: it shows the new list first', async () => {
        type('Palma'); await wait();
        answer = async () => reply([{ name: 'Köln', country: 'DE', locator: 'JO30' }]);
        type('Köln');
        expect(takePlace('qth', 'Köln')).toBe(true);
        expect(picked).toEqual([]);
        await wait(0);
        expect(options()).toHaveLength(1);
        takePlace('qth', 'Köln');
        expect(picked).toEqual(['JO30']);
    });

    it('Escape closes the list, and only then reaches the page', async () => {
        type('Palma'); await wait();
        const outside = vi.fn();
        document.body.addEventListener('keydown', outside);
        press('Escape');
        expect(list()).toBe(null);
        expect(outside).not.toHaveBeenCalled();
        press('Escape');
        expect(outside).toHaveBeenCalledTimes(1);
        takePlace('qth', 'Palma');
        expect(picked).toEqual([]);
        await wait(0);
        expect(options()).toHaveLength(2);
    });
});

describe('what it shows', () => {
    it('says when nothing matches and when the search fails, and picks nothing', async () => {
        answer = async () => reply([]);
        type('Xyzzy'); await wait();
        expect(list().textContent).toContain('No city found for "Xyzzy"');
        const status = document.getElementById('place-status');
        expect(status.textContent).toContain('No city found for "Xyzzy"');
        press('Escape');
        expect(status.textContent).toBe('');
        answer = async () => ({ ok: false });
        takePlace('qth', 'Xyzzy'); await wait(0);
        expect(list().textContent).toContain('not available');
        answer = async () => { throw new Error('offline'); };
        takePlace('qth', 'Xyzzy'); await wait(0);
        expect(list().textContent).toContain('not available');
        expect(picked).toEqual([]);
    });

    it('shows names as text', async () => {
        answer = async () => reply([{ name: '<img src=x>', country: '<b>', locator: 'JM19' }]);
        type('<img'); await wait();
        expect(document.querySelector('.place-list img')).toBe(null);
        answer = async () => reply([]);
        type('<img src>'); await wait();
        expect(document.querySelector('.place-list img')).toBe(null);
    });
});
