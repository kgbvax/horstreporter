// settings-panels.js — the Layers and Display buttons below the band rail.
// Each opens a small titled panel next to the sidebar (over the map), so the
// sidebar never changes height. One panel is open at a time. The panels live
// outside #controls, because the sidebar scrolls and would clip them.

const GAP_PX = 8;
const EDGE_PX = 8;
const PHONE_MAX_PX = 575; // same breakpoint as the sidebar overlay in style.css

export function initSettingsPanels() {
    const bar = document.getElementById('settings-bar');
    const controls = document.getElementById('controls');
    if (!bar || !controls) return null;

    const entries = Array.from(bar.querySelectorAll('button[aria-controls]'))
        .map((button) => ({ button, panel: document.getElementById(button.getAttribute('aria-controls')) }))
        .filter((entry) => entry.panel);
    let current = null;

    // Beside the sidebar, bottom-aligned with the buttons, so a panel that
    // grows (label density) grows upward. On phones the sidebar covers the
    // map, so the panel sits just above the buttons instead.
    function position() {
        if (!current) return;
        const barRect = bar.getBoundingClientRect();
        const phone = window.innerWidth <= PHONE_MAX_PX;
        const { style } = current.panel;
        const left = phone ? barRect.left : controls.getBoundingClientRect().right + GAP_PX;
        const bottom = window.innerHeight - (phone ? barRect.top - GAP_PX : barRect.bottom);
        const maxBottom = window.innerHeight - EDGE_PX - current.panel.offsetHeight;
        style.left = `${Math.round(left)}px`;
        style.width = phone ? `${Math.round(barRect.width)}px` : '';
        style.bottom = `${Math.round(Math.max(EDGE_PX, Math.min(bottom, maxBottom)))}px`;
    }

    function show(entry) {
        current = entry;
        for (const { button, panel } of entries) {
            const open = entry !== null && panel === entry.panel;
            panel.hidden = !open;
            button.classList.toggle('active', open);
            button.setAttribute('aria-expanded', String(open));
        }
        position();
    }

    // returnFocus: the closing control is about to disappear, so hand the
    // focus back to the button that opened the panel.
    function close({ returnFocus = false } = {}) {
        const closing = current;
        if (!closing) return;
        show(null);
        if (returnFocus) closing.button.focus();
    }

    for (const entry of entries) {
        entry.button.addEventListener('click', () => {
            if (current === entry) {
                close();
                return;
            }
            show(entry);
            // The panel is not next to its button in the tab order.
            entry.panel.focus({ preventScroll: true });
        });
        entry.panel.querySelector('.settings-panel-close')
            ?.addEventListener('click', () => close({ returnFocus: true }));
        entry.panel.addEventListener('keydown', onEscape);
    }
    bar.addEventListener('keydown', onEscape);

    function onEscape(e) {
        if (e.key !== 'Escape' || !current) return;
        e.preventDefault();
        e.stopPropagation();
        close({ returnFocus: true });
    }

    // The panel belongs to the sidebar: it closes when the sidebar goes away.
    // On phones, Go hides the sidebar too.
    document.getElementById('hide-sidebar')?.addEventListener('click', () => close());
    document.getElementById('fetch-form')?.addEventListener('submit', () => {
        if (window.innerWidth <= PHONE_MAX_PX) close();
    });
    controls.addEventListener('scroll', position, { passive: true });
    window.addEventListener('resize', position);

    return { close, position };
}
