import { describe, expect, it } from 'vitest';
import fs from 'node:fs';
import path from 'node:path';

// A module that saves past the store changes saved settings during a visit
// (static/settings-store.js). This test keeps every other file away from the
// browser storage.

const ROOT = path.resolve(__dirname, '..');
const STORE = path.join('static', 'settings-store.js');
const SKIP = [path.join('static', 'vendor'), path.join('static', 'dist')];

function sourceFiles(dir) {
    return fs.readdirSync(path.join(ROOT, dir), { withFileTypes: true }).flatMap((entry) => {
        const file = path.join(dir, entry.name);
        if (entry.isDirectory()) return SKIP.includes(file) ? [] : sourceFiles(file);
        return /\.(js|svelte|html)$/.test(file) && !file.endsWith('.test.js') ? [file] : [];
    });
}

// Lines that name a browser storage outside a comment.
function storageAccess(text) {
    const blank = (m) => m.replace(/[^\n]/g, ' ');
    const code = text
        .replace(/<!--[\s\S]*?-->/g, blank)
        .replace(/^[ \t]*\/\*[\s\S]*?\*\//gm, blank)
        // "https://" has no space before the slashes.
        .replace(/(^|[ \t;{}(),])\/\/.*$/gm, '$1');
    return code.split('\n').filter((line) => /\b(?:local|session)Storage\b/.test(line)).map((line) => line.trim());
}

describe('browser storage', () => {
    it('is used only by the settings store', () => {
        const files = [...sourceFiles('static'), ...sourceFiles('src')];
        expect(files).toContain(path.join('static', 'app.js'));
        expect(files).toContain(path.join('src', 'TargetInput.svelte'));
        expect(files).toContain(STORE);
        const found = files
            .filter((file) => file !== STORE)
            .flatMap((file) => storageAccess(fs.readFileSync(path.join(ROOT, file), 'utf8')).map((line) => `${file}: ${line}`));
        expect(found).toEqual([]);
    });

    it('is found by this test in code, and not in comments', () => {
        for (const line of [
            "window.localStorage.getItem('x')",
            "const u = 'https://example.org'; localStorage.setItem('x', u);",
            "window['sessionStorage'].clear();",
            "<script>localStorage.clear()</script>",
            "const s = localStorage; // the store",
        ]) expect(storageAccess(line), line).toHaveLength(1);
        for (const text of [
            '// kept in localStorage',
            "settings.getItem('x'); // not localStorage",
            '/* localStorage\n   localStorage */',
            '/** @type {Storage} localStorage */',
            '<!-- localStorage -->',
        ]) expect(storageAccess(text), text).toEqual([]);
    });
});
