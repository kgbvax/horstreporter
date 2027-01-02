// @vitest-environment node
// The copy of the engine in static/vendor/voacap gives what the Fortran
// program gave for the same input, with the data files that the page loads.
import fs from 'node:fs';
import { describe, expect, it } from 'vitest';
import { runDeck } from '../static/vendor/voacap/engine/voacap.js';
import { engineData } from '../static/voacap-model.js';

const cases = JSON.parse(fs.readFileSync('test/fixtures/voacap-golden.json', 'utf8'));
const files = Array.from({ length: 12 }, (_, i) => JSON.parse(
    fs.readFileSync(`static/vendor/voacap/data/month-${String(i + 1).padStart(2, '0')}.json`, 'utf8')));

describe('VOACAP engine', () => {
    it.each(cases.map((c) => [c.id, c]))('reference case %s', (_id, c) => {
        // These inputs cover several months, the page loads one.
        const data = { coeffs: { months: [], fof2: { CCIR: [] } }, antennas: files[0].antennas };
        for (const file of files) {
            const one = engineData(file).coeffs;
            data.coeffs.months[file.month - 1] = one.months[file.month - 1];
            data.coeffs.fof2.CCIR[file.month - 1] = one.fof2.CCIR[file.month - 1];
        }
        expect(runDeck(c.deck, { data }).out).toBe(c.out);
    });
});
