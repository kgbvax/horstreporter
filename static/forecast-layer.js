// forecast-layer.js: the pixels of the VOACAP layer, for both projections.
//
// A "picture" says what to paint (forecast-map.js builds it):
//   { kind: 'area', forecast, bands: [{ color, field }] }, the highest band first
//   { kind: 'diff', blocks: [{ lat, lng, state }] }, lat and lng of the south-west corner
import { bearingDistance, LIKELY, locate, POSSIBLE } from './voacap-model.js';
import { hexToRgb } from './utils.js';

// Likely and possible differ in strength only, so the band color stays readable
// and the spots on top stay stronger than the area.
const ALPHA = { likely: 105, possible: 45 };

export const BLOCK_LAT = 6;
export const BLOCK_LNG = 12;

const MERCATOR_WIDTH = 720;
const MERCATOR_HEIGHT = 480;
const DIFF_SIZE = 2048;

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
    const area = picture.kind === 'area';
    const canvas = area ? newCanvas(MERCATOR_WIDTH, MERCATOR_HEIGHT) : newCanvas(DIFF_SIZE, DIFF_SIZE);
    const ctx = canvas.getContext('2d');
    if (!ctx) return null;
    if (area) {
        const { index, weight } = mercatorNeighbours(picture.forecast);
        const image = ctx.createImageData(MERCATOR_WIDTH, MERCATOR_HEIGHT);
        const bands = withRgb(picture.bands);
        for (let i = 0; i < index.length; i += 4) paintPixel(image.data, i, bands, index, weight, i);
        ctx.putImageData(image, 0, 0);
    } else {
        const x = (lng) => (lng + 180) / 360 * DIFF_SIZE;
        const y = (lat) => {
            const p = Math.max(-85.05, Math.min(85.05, lat)) * Math.PI / 180;
            return (1 - Math.log(Math.tan(p) + 1 / Math.cos(p)) / Math.PI) / 2 * DIFF_SIZE;
        };
        for (const b of picture.blocks) {
            const path = new Path2D();
            path.rect(x(b.lng), y(b.lat + BLOCK_LAT), BLOCK_LNG / 360 * DIFF_SIZE, y(b.lat) - y(b.lat + BLOCK_LAT));
            fillState(ctx, path, b.state);
        }
    }
    return canvas.toDataURL('image/png');
}

// While the map moves, a picture of the last moments stands in for the exact one.
const MOVING_REUSE_MS = 150;
let azimuthCache = { key: '', picture: '', canvas: null, at: 0 };

/**
 * Draw the layer on the azimuthal canvas. view is { width, height, key,
 * moving, unproject(x, y), project(lat, lng) }; its key names all that moves the map.
 */
export function drawAzimuthal(ctx, picture, view) {
    const { width, height } = view;
    if (picture.kind === 'diff') {
        for (const b of picture.blocks) {
            const path = blockPath(b, view);
            if (path) fillState(ctx, path, b.state);
        }
        return;
    }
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

// --- Difference ----------------------------------------------------------------------------

// Each state has its own pattern, so that it reads without color.
const STATE_STYLE = {
    as: { color: '#5b7fb5', alpha: 0.28, line: null },
    better: { color: '#1f9d55', alpha: 0.3, line: 'diagonal' },
    missing: { color: '#d9480f', alpha: 0.12, line: 'dots' },
};
const patterns = new Map();

function patternOf(ctx, state) {
    if (!patterns.has(state)) {
        const { color, line } = STATE_STYLE[state];
        const tile = newCanvas(8, 8);
        const t = tile.getContext('2d');
        t.strokeStyle = color;
        t.fillStyle = color;
        t.lineWidth = 1.6;
        if (line === 'diagonal') {
            t.beginPath();
            for (const shift of [-8, 0, 8]) {
                t.moveTo(shift, 8);
                t.lineTo(shift + 8, 0);
            }
            t.stroke();
        } else {
            t.fillRect(1, 1, 2, 2);
            t.fillRect(5, 5, 2, 2);
        }
        patterns.set(state, ctx.createPattern(tile, 'repeat'));
    }
    return patterns.get(state);
}

function fillState(ctx, path, state) {
    const style = STATE_STYLE[state];
    ctx.save();
    ctx.globalAlpha = style.alpha;
    ctx.fillStyle = style.color;
    ctx.fill(path);
    ctx.globalAlpha = 0.75;
    if (style.line) {
        ctx.fillStyle = patternOf(ctx, state);
        ctx.fill(path);
    }
    ctx.strokeStyle = style.color;
    ctx.lineWidth = 1;
    ctx.stroke(path);
    ctx.restore();
}

// The outline of a block, or null if the map does not show all of it.
function blockPath({ lat, lng }, view) {
    const corners = [[lat, lng], [lat, lng + BLOCK_LNG], [lat + BLOCK_LAT, lng + BLOCK_LNG], [lat + BLOCK_LAT, lng]];
    const path = new Path2D();
    const STEPS = 4;
    let last = null;
    for (let c = 0; c < 4; c += 1) {
        const [a, b] = [corners[c], corners[(c + 1) % 4]];
        for (let i = 0; i < STEPS; i += 1) {
            const p = view.project(a[0] + (b[0] - a[0]) * i / STEPS, a[1] + (b[1] - a[1]) * i / STEPS);
            // A jump: the block lies around the far side of the earth.
            if (!p || (last && Math.hypot(p.x - last.x, p.y - last.y) > Math.min(view.width, view.height) / 2)) return null;
            if (last) path.lineTo(p.x, p.y);
            else path.moveTo(p.x, p.y);
            last = p;
        }
    }
    path.closePath();
    return path;
}
