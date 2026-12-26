// City suggestions for the place fields (#qth and #home-qth).
//
// Every locator and every callsign contains a digit, so a text without a digit
// is a city name. The server finds the cities (/api/places) and the field gets
// the locator of the chosen one. The rest of the app sees only locators.
//
// The listeners are on the document, because the Svelte bundle mounts #qth
// after app.js has loaded.

import { escapeHtml } from './ui-helpers.js';

export const SEARCH_DELAY_MS = 200;
// Most callsigns and all locators have a digit by the third character. The list
// would only flicker while somebody types one of those.
const MIN_CHARS = 3;
const LIST_ID = 'place-list';
// Always in the page, so that screen readers announce a change of its text.
const STATUS_ID = 'place-status';

let listening = false;
const fields = new Map(); // input id -> onPick(locator)
const search = { input: null, text: '', places: [], current: false, failed: false, marked: 0, timer: null, abort: null };

export const isCity = (text) => text.length >= MIN_CHARS && !/\d/.test(text);
const textOf = (input) => String(input?.value || '').trim();
const isOpen = () => document.getElementById(LIST_ID)?.hidden === false;

// Suggest cities in the field with this id. onPick gets the locator.
export function addPlaceSearch(id, onPick) {
    if (!listening) listen();
    fields.set(id, onPick);
}

// The field was submitted with this text. Returns false if it is no city name.
// Otherwise it takes the marked city, or shows the list if there is none yet.
export function takePlace(id, value) {
    const input = document.getElementById(id);
    if (!fields.has(id) || !input || !isCity(String(value || '').trim())) return false;
    // A click on Go or Set closes the list first, but its answer stays current.
    if (search.input === input && search.current && search.places.length) {
        pick(search.marked);
    } else {
        input.focus();
        start(input, 0);
    }
    return true;
}

function listen() {
    listening = true;
    document.addEventListener('input', (e) => {
        if (fields.has(e.target?.id)) start(e.target, SEARCH_DELAY_MS);
    });
    document.addEventListener('keydown', onKeydown, true);
    document.addEventListener('focusout', (e) => {
        if (e.target === search.input) close();
    });
    // Keep the focus in the field, so that a tap on the list does not close it.
    document.addEventListener('mousedown', (e) => {
        if (e.target?.closest?.(`#${LIST_ID}`)) e.preventDefault();
    });
    document.addEventListener('click', (e) => {
        const option = e.target?.closest?.(`#${LIST_ID} .place-option`);
        if (option) pick(Number(option.dataset.index));
    });
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
}

function stop() {
    clearTimeout(search.timer);
    search.abort?.abort();
    search.abort = null;
}

function announce(text) {
    const status = document.getElementById(STATUS_ID);
    if (status && status.textContent !== text) status.textContent = text;
}

function close() {
    stop();
    const list = document.getElementById(LIST_ID);
    if (list) list.hidden = true;
    announce('');
    search.input?.setAttribute('aria-expanded', 'false');
    search.input?.removeAttribute('aria-activedescendant');
}

function start(input, delay) {
    const text = textOf(input);
    if (!isCity(text)) {
        close();
        search.current = false;
        return;
    }
    stop();
    if (search.input !== input) close();
    search.input = input;
    search.text = text;
    search.current = false;
    // The list of the last text stays on screen until the answer, but Enter
    // takes nothing from it (see takePlace).
    search.timer = setTimeout(load, delay);
}

async function load() {
    const abort = new AbortController();
    search.abort = abort;
    const { text } = search;
    let places = null;
    try {
        const res = await fetch(`/api/places?${new URLSearchParams({ q: text })}`, { signal: abort.signal });
        if (res.ok) places = (await res.json()).places;
    } catch (_) { /* shown as failed, or cancelled */ }
    if (abort.signal.aborted) return;
    search.abort = null;
    search.failed = !Array.isArray(places);
    search.places = places || [];
    search.current = true;
    search.marked = 0;
    render();
}

function render() {
    let list = document.getElementById(LIST_ID);
    if (!list) {
        list = document.createElement('div');
        list.id = LIST_ID;
        list.className = 'place-list';
        document.body.appendChild(list);
    }
    const { input, places, marked } = search;
    if (places.length) {
        announce('');
        list.setAttribute('role', 'listbox');
        list.setAttribute('aria-label', 'Cities');
        list.innerHTML = places.map((p, i) => `<div class="place-option" role="option" id="place-option-${i}" data-index="${i}" ` +
            `aria-selected="${i === marked}"><span>${escapeHtml(p.name)}, ${escapeHtml(p.country)}</span><b>${escapeHtml(p.locator)}</b></div>`).join('');
        input.setAttribute('aria-activedescendant', `place-option-${marked}`);
    } else {
        const note = search.failed
            ? 'The city search is not available now. Enter a locator.'
            : `No city found for "${search.text}". Enter a locator.`;
        list.removeAttribute('role');
        list.removeAttribute('aria-label');
        list.innerHTML = `<div class="place-note" aria-hidden="true">${escapeHtml(note)}</div>`;
        announce(note);
        input.removeAttribute('aria-activedescendant');
    }
    list.hidden = false;
    input.setAttribute('role', 'combobox');
    input.setAttribute('aria-autocomplete', 'list');
    input.setAttribute('aria-controls', LIST_ID);
    input.setAttribute('aria-expanded', String(places.length > 0));
    place();
    if (places.length) document.getElementById(`place-option-${marked}`)?.scrollIntoView?.({ block: 'nearest' });
}

// Below the field, or above it if there is more room (phone with a keyboard).
function place() {
    if (!isOpen()) return;
    const list = document.getElementById(LIST_ID);
    const field = search.input.getBoundingClientRect();
    const height = window.visualViewport?.height ?? window.innerHeight;
    const below = height - field.bottom;
    const above = below < Math.min(list.scrollHeight, 200) && field.top > below;
    const width = Math.min(Math.max(field.width, 240), window.innerWidth - 16);
    list.style.width = `${width}px`;
    list.style.left = `${Math.max(8, Math.min(field.left, window.innerWidth - width - 8))}px`;
    list.style.maxHeight = `${Math.max(80, (above ? field.top : below) - 8)}px`;
    list.style.top = above ? 'auto' : `${field.bottom + 2}px`;
    list.style.bottom = above ? `${window.innerHeight - field.top + 2}px` : 'auto';
}

function onKeydown(e) {
    if (e.target !== search.input || !isOpen() || e.isComposing) return;
    if (e.key === 'Escape') {
        close();
        search.current = false; // Enter shows the list again.
    } else if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && search.places.length) {
        const n = search.places.length;
        search.marked = (search.marked + (e.key === 'ArrowDown' ? 1 : n - 1)) % n;
        render();
    } else {
        return; // Enter submits the form, which calls takePlace.
    }
    e.preventDefault();
    e.stopPropagation();
}

function pick(index) {
    const { input } = search;
    const chosen = search.places[index];
    if (!input || !chosen) return;
    const onPick = fields.get(input.id);
    close();
    search.current = false;
    input.value = chosen.locator;
    onPick(chosen.locator);
}

export const __test = { reset() { close(); fields.clear(); Object.assign(search, { input: null, text: '', places: [], current: false }); document.getElementById(LIST_ID)?.remove(); } };
