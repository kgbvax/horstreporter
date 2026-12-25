import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';

// One "on" look for toggles (style.css "Unified control system"): selected =
// --selected-bg fill + --selected-text + a 1px inset line, so the button looks
// held down. --accent-fill means only the primary action (Go while the stream
// is stopped, .btn-primary). Text must hold WCAG AA
// (>= 4.5:1) on every surface and fill it is used on, in both themes.

const css = readFileSync('static/style.css', 'utf8'); // vitest runs from the repo root

function block(source, selectorLine) {
    const start = source.indexOf(selectorLine);
    if (start < 0) throw new Error(`selector not found: ${selectorLine}`);
    return source.slice(start, source.indexOf('}', start) + 1);
}

// The first body { ... } block that declares the tokens, and the dark override.
const lightBlock = block(css, '/* Global variables and theme setup */\nbody {');
const darkBlock = block(css, 'body[data-theme="dark"] {');

function tokens(text) {
    const out = {};
    const code = text.replace(/\/\*[\s\S]*?\*\//g, ''); // comments quote tokens too
    for (const m of code.matchAll(/(--[\w-]+):\s*([^;]+);/g)) out[m[1]] = m[2].trim();
    return out;
}

const hex = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));

// Resolve a token to [r,g,b]: hex, var(--x) or color-mix(in srgb, A p%, B).
function resolve(value, scope) {
    const v = value.trim();
    if (v.startsWith('#')) return hex(v);
    const ref = v.match(/^var\((--[\w-]+)\)$/);
    if (ref) return resolve(scope[ref[1]], scope);
    const mix = v.match(/^color-mix\(in srgb,\s*(.+?)\s+(\d+)%,\s*(.+)\)$/);
    if (mix) {
        const a = resolve(mix[1], scope);
        const b = resolve(mix[3], scope);
        const p = Number(mix[2]) / 100;
        return a.map((c, i) => c * p + b[i] * (1 - p));
    }
    throw new Error(`cannot resolve ${v}`);
}

function luminance([r, g, b]) {
    const lin = (c) => {
        const s = c / 255;
        return s <= 0.04045 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
    };
    return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

function ratio(a, b) {
    const la = luminance(a);
    const lb = luminance(b);
    return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}

const light = tokens(lightBlock);
const dark = { ...light, ...tokens(darkBlock) };

describe('accent contrast (style.css tokens)', () => {
    for (const [name, scope] of [['light', light], ['dark', dark]]) {
        it(`${name}: body, muted, status and hover text hold AA on every surface`, () => {
            for (const ink of ['--text-color', '--status-color', '--accent-strong', '--status-ok', '--status-warn', '--status-danger']) {
                for (const surface of ['--bg-color', '--control-bg', '--field-bg', '--title-bg', '--accent-tint', '--control-pressed']) {
                    const r = ratio(resolve(`var(${ink})`, scope), resolve(`var(${surface})`, scope));
                    expect(r, `${name} ${ink} on ${surface}: ${r.toFixed(2)}`).toBeGreaterThanOrEqual(4.5);
                }
            }
        });

        it(`${name}: text on the selected fill holds AA, control edges hold 3:1`, () => {
            for (const fill of ['--selected-bg', '--selected-hover']) {
                const r = ratio(resolve('var(--selected-text)', scope), resolve(`var(${fill})`, scope));
                expect(r, `${name} --selected-text on ${fill}: ${r.toFixed(2)}`).toBeGreaterThanOrEqual(4.5);
            }
            // Light: the ink border. Dark: the light line beside the black border.
            const edge = name === 'light' ? '--control-border' : '--edge-light';
            const surfaces = name === 'light' ? ['--bg-color', '--control-bg', '--field-bg'] : ['--bg-color', '--title-bg', '--field-bg'];
            for (const surface of surfaces) {
                const b = ratio(resolve(`var(${edge})`, scope), resolve(`var(${surface})`, scope));
                expect(b, `${name} ${edge} on ${surface}: ${b.toFixed(2)}`).toBeGreaterThanOrEqual(3);
            }
        });

        it(`${name}: surfaces keep the Stil F order, and a button that is on is darker than one that is off`, () => {
            const lum = (t) => luminance(resolve(`var(${t})`, scope));
            expect(lum('--title-bg')).toBeLessThan(lum('--bg-color'));
            expect(lum('--control-bg')).toBeGreaterThan(lum('--bg-color'));
            for (const t of ['--control-hover', '--control-pressed', '--selected-bg', '--selected-hover']) {
                expect(lum(t), t).toBeLessThan(lum('--control-bg'));
            }
            // Visible steps: the dark theme keeps at least the step of the light one, less 10%.
            for (const [a, b] of [['--title-bg', '--bg-color'], ['--control-bg', '--bg-color'], ['--selected-bg', '--control-bg'], ['--field-bg', '--bg-color']]) {
                const step = (sc) => ratio(resolve(`var(${a})`, sc), resolve(`var(${b})`, sc));
                expect(step(scope), `${name} ${a} / ${b}`).toBeGreaterThanOrEqual(step(light) * 0.9);
            }
        });

        it(`${name}: text on the solid accent fills holds AA`, () => {
            const ink = resolve('var(--accent-contrast)', scope);
            for (const fill of ['--accent-fill', '--accent-fill-strong', '--accent-fill-pressed']) {
                const r = ratio(ink, resolve(`var(${fill})`, scope));
                expect(r, `${name} --accent-contrast on ${fill}: ${r.toFixed(2)}`).toBeGreaterThanOrEqual(4.5);
            }
        });

        it(`${name}: labels of controls that are off hold AA`, () => {
            for (const kind of ['off', 'selected-off']) {
                const r = ratio(resolve(`var(--${kind}-text)`, scope), resolve(`var(--${kind}-bg)`, scope));
                expect(r, `${name} --${kind}-text: ${r.toFixed(2)}`).toBeGreaterThanOrEqual(4.5);
            }
        });

        it(`${name}: text on the alarm fill holds AA`, () => {
            const r = ratio(resolve('var(--alarm-fill-text)', scope), resolve('var(--alarm-fill)', scope));
            expect(r, `${name} --alarm-fill-text: ${r.toFixed(2)}`).toBeGreaterThanOrEqual(4.5);
        });

        it(`${name}: the focus ring holds 3:1 on every surface`, () => {
            for (const surface of ['--bg-color', '--control-bg', '--field-bg', '--title-bg']) {
                const r = ratio(resolve('var(--focus)', scope), resolve(`var(${surface})`, scope));
                expect(r, `${name} --focus on ${surface}: ${r.toFixed(2)}`).toBeGreaterThanOrEqual(3);
            }
        });
    }
});

describe('one "on" look for toggles', () => {
    const selected = (rule) => {
        expect(rule).toContain('var(--selected-bg)');
        expect(rule).toContain('var(--selected-text)');
        expect(rule).toContain('inset 1px 1px 0 var(--selected-edge)');
        expect(rule).not.toMatch(/background[\w-]*:\s*var\(--accent\)/);
    };

    it('map panel toggles use the selected look', () => {
        selected(block(css, '.panel-toggle.is-active,\n.panel-toggle.is-active:hover {'));
    });

    it('Propagation source and color scale chips use the selected look', () => {
        selected(block(css, '.wspr-src-chip.is-on,\n.wspr-src-chip.is-on:hover {'));
        expect(css).not.toContain('#17a2b8;\n    color: #fff');
    });

    it('segments, .btn.active and the running Go / Stop button use the selected look', () => {
        selected(block(css, '.btn.active,\n.btn-check:checked + .btn,\n#btn-submit:not(.not-streaming) {'));
    });

    it('a toggle of its own width keeps the room of its bold label', () => {
        expect(block(css, '.btn[data-label]::after {')).toMatch(/content: attr\(data-label\)[\s\S]*font-weight: 700/);
        // The three signal labels do not fit in equal shares, so they need it too.
        const labels = [...readFileSync('src/MinSnr.svelte', 'utf8').matchAll(/<label [^>]*data-label="([^"]+)"[^>]*>([^<]+)</g)];
        expect(labels).toHaveLength(3);
        for (const [, room, text] of labels) expect(room).toBe(text.trim());
    });

    it('only a lost live stream has the bright alarm fill', () => {
        expect(css.match(/var\(--alarm-fill\)/g)).toHaveLength(1);
        expect(block(css, '.status-alarm {')).toContain('var(--alarm-fill)');
        const app = readFileSync('static/app.js', 'utf8');
        expect(app.match(/tone: 'alarm'/g)).toHaveLength(3);
        expect(app).toContain("setStreamStatus({ message, tone: 'danger' })"); // a wrong locator
    });

    it('a checked box has no fill, only a mark in the text color', () => {
        expect(block(css, '.form-check-input[type="checkbox"]:checked::before,')).toContain('background: currentColor');
        expect(css).not.toMatch(/\.form-check-input:checked[^{]*\{[^}]*--(accent|selected)/);
    });

    it('timeline speed buttons have no solid override (Bootstrap .active = selected)', () => {
        expect(css).not.toMatch(/\.timeline-speed \.btn\.active/);
    });

    it('--accent-fill is used by Go', () => {
        expect(block(css, '.btn-primary {')).toContain('--bs-btn-bg: var(--accent-fill)');
        // No selected state paints white-on-accent (3.3:1) any more.
        expect(css).not.toMatch(/background:\s*var\(--accent\);\s*\n\s*border-color:[^;]+;\s*\n\s*color:\s*var\(--accent-contrast\)/);
    });
});
