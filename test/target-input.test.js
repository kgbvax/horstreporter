import { beforeEach, describe, expect, it, vi } from 'vitest';

// src/TargetInput.svelte with the real settings store.

async function mountInput(saved) {
    vi.resetModules();
    const store = new Map(Object.entries(saved));
    vi.stubGlobal('localStorage', {
        getItem: (k) => (store.has(k) ? store.get(k) : null),
        setItem: (k, v) => { store.set(k, String(v)); },
        removeItem: (k) => { store.delete(k); },
    });
    await import('../static/settings-store.js');
    const { default: TargetInput } = await import('../src/TargetInput.svelte');
    new TargetInput({ target: document.body });
    return { store, input: document.getElementById('qth') };
}

function type(input, text) {
    input.focus();
    for (let i = 1; i <= text.length; i += 1) {
        input.value = text.slice(0, i);
        input.dispatchEvent(new Event('input', { bubbles: true }));
    }
}

describe('the place field', () => {
    beforeEach(() => { document.body.innerHTML = ''; });

    it('keeps the saved place while a city name is typed', async () => {
        const { store, input } = await mountInput({ qth: 'JO32' });
        type(input, 'Palma');
        expect(input.value).toBe('Palma');
        expect(store.get('qth')).toBe('JO32');
    });

    it('saves a locator as it is typed', async () => {
        const { store, input } = await mountInput({ qth: 'JO32' });
        type(input, 'JN58');
        expect(store.get('qth')).toBe('JN58');
    });
});
