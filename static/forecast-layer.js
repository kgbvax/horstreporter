// forecast-layer.js: the pixels of the VOACAP layer, for both projections.
//
// A "picture" says what to paint (forecast-map.js builds it):
//   { kind: 'area', forecast, bands: [{ color, field }] }, the highest band first
import { bearingDistance, LIKELY, locate, POSSIBLE } from './voacap-model.js';
import { hexToRgb } from './utils.js';

// Likely and possible differ in strength only, so the band color stays readable
// and the spots on top stay stronger than the area.
const ALPHA = { likely: 105, possible: 45 };

const MERCATOR_WIDTH = 720;
const MERCATOR_HEIGHT = 480;

// --- Forecast area -------------------------------------------------------------------

// The neighbours of each Mercator pixel depend on the place and the grid only.
// They are kept, so that a move of the time slider costs no trigonometry.
let mercatorPixels = null;

const rowToLat = (ratio) => Math.atan(Math.sinh(Math.PI * (1 - 2 * ratio))) * 180 / Math.PI;

function mercatorNeighbours(forecast) {
    const key = `${forecast.lat}|${forecast.lng}|${forecast.step}`;
    if (mercatorPixels?.key === key) return mercatorPixels;
    const count = MERCATOR_WIDTH * MERCATOR_HEIGHT;
    const index = new Uint16Array(count * 4);
    const weight = new Float32Array(count * 4);
    for (let y = 0, i = 0; y < MERCATOR_HEIGHT; y += 1) {
        const lat = rowToLat((y + 0.5) / MERCATOR_HEIGHT);
        for (let x = 0; x < MERCATOR_WIDTH; x += 1, i += 4) {
            const { bearing, km } = bearingDistance(forecast.lat, forecast.lng, lat, (x + 0.5) * 360 / MERCATOR_WIDTH - 180);
            locate(forecast.step, bearing, km, index, weight, i); // all weights stay 0 next to the station
        }
    }
    mercatorPixels = { key, index, weight };
    return mercatorPixels;
}

/**
 * Write the pixel at `offset`: the first band that is likely there, else the
 * first that is possible. Bands come with the highest first.
 */
export function paintPixel(data, offset, bands, index, weight, at) {
    let possible = null;
    for (const band of bands) {
        const f = band.field;
        const chance = f[index[at]] * weight[at] + f[index[at + 1]] * weight[at + 1]
            + f[index[at + 2]] * weight[at + 2] + f[index[at + 3]] * weight[at + 3];
        if (chance >= LIKELY) {
            set(data, offset, band.rgb, ALPHA.likely);
            return;
        }
        if (chance >= POSSIBLE && !possible) possible = band;
    }
    if (possible) set(data, offset, possible.rgb, ALPHA.possible);
}

function set(data, offset, rgb, alpha) {
    data[offset] = rgb[0];
    data[offset + 1] = rgb[1];
    data[offset + 2] = rgb[2];
    data[offset + 3] = alpha;
}

const withRgb = (bands) => bands.map((b) => ({ field: b.field, rgb: hexToRgb(b.color) }));

function newCanvas(width, height) {
    const canvas = document.createElement('canvas');
    canvas.width = width;
    canvas.height = height;
    return canvas;
}

/** The layer as an image of the whole Web Mercator world. */
export function mercatorImage(picture) {
    const canvas = newCanvas(MERCATOR_WIDTH, MERCATOR_HEIGHT);
    const ctx = canvas.getContext('2d');
    if (!ctx) return null;
    const { index, weight } = mercatorNeighbours(picture.forecast);
    const image = ctx.createImageData(MERCATOR_WIDTH, MERCATOR_HEIGHT);
    const bands = withRgb(picture.bands);
    for (let i = 0; i < index.length; i += 4) paintPixel(image.data, i, bands, index, weight, i);
    ctx.putImageData(image, 0, 0);
    return canvas.toDataURL('image/png');
}

// While the map moves, a picture of the last moments stands in for the exact one.
const MOVING_REUSE_MS = 150;
let azimuthCache = { key: '', picture: '', canvas: null, at: 0 };

/**
 * Draw the layer on the azimuthal canvas. view is { width, height, key,
 * moving, unproject(x, y) }; its key names all that moves the map.
 */
export function drawAzimuthal(ctx, picture, view) {
    const { width, height } = view;
    const key = `${picture.key}|${view.key}`;
    const reuse = view.moving && azimuthCache.picture === picture.key && performance.now() - azimuthCache.at < MOVING_REUSE_MS;
    if (azimuthCache.key !== key && !reuse) {
        const scale = Math.min(1, 360 / Math.max(width, height));
        const canvas = newCanvas(Math.max(1, Math.round(width * scale)), Math.max(1, Math.round(height * scale)));
        const small = canvas.getContext('2d');
        if (!small) return;
        const image = small.createImageData(canvas.width, canvas.height);
        const bands = withRgb(picture.bands);
        const { forecast } = picture;
        const index = [0, 0, 0, 0];
        const weight = [0, 0, 0, 0];
        for (let y = 0, i = 0; y < canvas.height; y += 1) {
            for (let x = 0; x < canvas.width; x += 1, i += 4) {
                const at = view.unproject((x + 0.5) / canvas.width * width, (y + 0.5) / canvas.height * height);
                if (!at) continue;
                const { bearing, km } = bearingDistance(forecast.lat, forecast.lng, at.lat, at.lng);
                if (locate(forecast.step, bearing, km, index, weight)) paintPixel(image.data, i, bands, index, weight, 0);
            }
        }
        small.putImageData(image, 0, 0);
        azimuthCache = { key, picture: picture.key, canvas, at: performance.now() };
    }
    ctx.drawImage(azimuthCache.canvas, 0, 0, width, height);
}
