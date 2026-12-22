import { beforeEach, describe, expect, it } from 'vitest';
import { initSettingsPanels } from '../static/settings-panels.js';

const $ = (id) => document.getElementById(id);
const click = (el) => el.dispatchEvent(new MouseEvent('click', { bubbles: true }));
const open = () => ['settings-layers', 'settings-display'].filter((id) => !$(id).hidden);

describe('settings panels', () => {
    beforeEach(() => {
        window.innerWidth = 1440;
        document.body.innerHTML = `
            <div id="controls">
                <button id="hide-sidebar"></button>
                <form id="fetch-form"><div id="settings-bar">
                    <button type="button" id="b1" aria-expanded="false" aria-controls="settings-layers">Layers…</button>
                    <button type="button" id="b2" aria-expanded="false" aria-controls="settings-display">Display…</button>
                </div></form>
            </div>
            <div id="settings-layers" tabindex="-1" hidden><button class="settings-panel-close"></button></div>
            <div id="settings-display" tabindex="-1" hidden><button class="settings-panel-close"></button></div>`;
        initSettingsPanels();
    });

    it('opens one panel at a time and closes it on a second click', () => {
        click($('b1'));
        expect(open()).toEqual(['settings-layers']);
        expect($('b1').getAttribute('aria-expanded')).toBe('true');
        expect(document.activeElement).toBe($('settings-layers'));
        click($('b2'));
        expect(open()).toEqual(['settings-display']);
        expect($('b1').getAttribute('aria-expanded')).toBe('false');
        expect($('b1').classList.contains('active')).toBe(false);
        click($('b2'));
        expect(open()).toEqual([]);
    });

    it('the close button and Escape close the panel and return the focus', () => {
        click($('b1'));
        click($('settings-layers').querySelector('.settings-panel-close'));
        expect(open()).toEqual([]);
        expect(document.activeElement).toBe($('b1'));
        click($('b2'));
        $('settings-display').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
        expect(open()).toEqual([]);
        expect(document.activeElement).toBe($('b2'));
    });

    it('closes with the sidebar; Go closes it on phones only', () => {
        const submit = () => $('fetch-form').dispatchEvent(new Event('submit', { cancelable: true }));
        click($('b1'));
        click($('hide-sidebar'));
        expect(open()).toEqual([]);
        click($('b1'));
        submit();
        expect(open()).toEqual(['settings-layers']);
        window.innerWidth = 390;
        submit();
        expect(open()).toEqual([]);
    });

    it('does nothing on a page without the buttons', () => {
        document.body.innerHTML = '';
        expect(initSettingsPanels()).toBeNull();
    });
});
