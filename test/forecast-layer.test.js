import { describe, expect, it } from 'vitest';
import { paintPixel } from '../static/forecast-layer.js';

const band = (chance, rgb) => ({ field: new Float32Array(4).fill(chance), rgb });
const paint = (...bands) => {
    const data = new Uint8ClampedArray(4);
    paintPixel(data, 0, bands, [0, 1, 2, 3], [0.25, 0.25, 0.25, 0.25], 0);
    return [...data];
};

describe('the color of a place', () => {
    const red = [255, 0, 0];
    const blue = [0, 0, 255];
    it('is that of the highest band that is likely', () => {
        const [r, , b, strong] = paint(band(0.5, red), band(0.8, blue));
        expect([r, b]).toEqual([0, 255]);
        expect(paint(band(0.75, red), band(0.99, blue)).slice(0, 3)).toEqual(red);
        const weak = paint(band(0.1, red), band(0.5, blue));
        expect(weak.slice(0, 3)).toEqual(blue);
        expect(weak[3]).toBeLessThan(strong);
    });
    it('stays clear where nothing is possible, and next to the station', () => {
        expect(paint(band(0.2, red))).toEqual([0, 0, 0, 0]);
        const data = new Uint8ClampedArray(4);
        paintPixel(data, 0, [band(1, red)], [0, 0, 0, 0], [0, 0, 0, 0], 0);
        expect(data[3]).toBe(0);
    });
});
