// @ts-check

import { settings } from './settings-store.js';

/**
 * @param {Element | null} el
 * @returns {HTMLInputElement | null}
 */
function asInput(el) {
    return el instanceof HTMLInputElement ? el : null;
}

/**
 * @param {string} id
 * @returns {HTMLInputElement | null}
 */
function inputById(id) {
    return asInput(document.getElementById(id));
}

export function loadConfig() {
    /** @type {[number, number]} */
    let initialCenter = [20, 0];
    let initialZoom = 2;

    try {
        const savedCenter = settings.getItem('mapCenter');
        const savedZoom = settings.getItem('mapZoom');
        if (savedCenter) initialCenter = JSON.parse(savedCenter);
        if (savedZoom) initialZoom = parseFloat(savedZoom);
    } catch (e) {
        console.error("Error parsing saved map state", e);
    }

    try {
        let savedBand = settings.getItem('selectedBand');
        document.querySelectorAll('.band-enable').forEach((cb) => {
            const input = asInput(cb);
            if (!input) return;
            const savedEnable = settings.getItem(`enable-${input.value}`);
            if (savedEnable !== null) {
                input.checked = savedEnable === 'true';
            }
            // Older versions saved a band that is shown alone but not selected.
            if (input.value === savedBand && !input.checked) savedBand = null;
        });

        const bandContainer = document.getElementById('band-container');
        if (bandContainer) {
            bandContainer.dataset.focusBand = (savedBand && savedBand !== 'all') ? savedBand : '';
        }


    } catch (e) {
        console.error("Error parsing saved form state", e);
    }

    return { initialCenter, initialZoom };
}