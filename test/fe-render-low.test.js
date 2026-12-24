// Regression tests for the low-severity render findings of the code review.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { aggregateSpots, buildGeoBandField, coarsenForExtent } from '../static/active-area.js';

afterEach(() => {
    vi.unstubAllGlobals();
    vi.resetModules();
});

describe('active-area field at the antimeridian', () => {
    const at = (field, band, lat, lng) => {
        const i = Math.round((lng - field.lng0) / field.cellDeg);
        const j = Math.round((lat - field.lat0) / field.cellDeg);
        return field.densityByBand[band][j * field.cols + i];
    };

    it('adds up stations on both sides of 180 degrees', () => {
        const pts = aggregateSpots([
            { band: '20m', lat: -17, lng: 179.5 },
            { band: '20m', lat: -17, lng: -179.5 },
        ]);
        const field = buildGeoBandField(pts, { cellDeg: 0.5, radiusKm: 400 });
        const east = at(field, '20m', -17, 180);
        const west = at(field, '20m', -17, -180);
        expect(east).toBeGreaterThan(1.5);
        expect(west).toBeCloseTo(east, 5);
    });

    it('coarsens for the full circle the wrapped field covers', () => {
        const pts = aggregateSpots([{ band: '20m', lat: -17, lng: 179.5 }]);
        expect(coarsenForExtent(pts, 0.125, 400, 50000)).toBeGreaterThan(0.125);
    });
});

describe('world-data loader', () => {
    it('fetches once for overlapping calls and retries after a failure', async () => {
        const fetchMock = vi.fn()
            .mockResolvedValueOnce({ ok: false, status: 503 })
            .mockResolvedValue({ ok: true, json: async () => ({ features: [] }) });
        vi.stubGlobal('fetch', fetchMock);
        const { loadWorldGeoJson } = await import('../static/world-data.js');
        await expect(loadWorldGeoJson()).rejects.toThrow('503');
        const [a, b] = await Promise.all([loadWorldGeoJson(), loadWorldGeoJson()]);
        expect(a).toBe(b);
        expect(fetchMock).toHaveBeenCalledTimes(2);
    });
});

describe('afterglow during a map gesture', () => {
    it('redraws on move and zoom, not only when the gesture ends', async () => {
        const handlers = {};
        const map = {
            on: (events, fn) => { for (const e of events.split(' ')) handlers[e] = fn; },
            latLngToContainerPoint: () => ({ x: 1, y: 1 }),
        };
        vi.doMock('../static/map.js', () => ({ map }));
        const frames = vi.fn(() => 0);
        vi.stubGlobal('requestAnimationFrame', frames);
        const { updateAfterglow } = await import('../static/afterglow.js');
        // The first call loads the band colors, a later one the map.
        await vi.waitFor(() => {
            updateAfterglow([{ lat: 1, lng: 1, band: '20m' }], 1000);
            expect(handlers.move).toBeTypeOf('function');
        });
        frames.mockClear();
        frames.mockImplementation((fn) => { fn(); return 0; });
        handlers.move();
        handlers.zoom();
        expect(frames).toHaveBeenCalledTimes(2);
        vi.doUnmock('../static/map.js');
    });
});

describe('mercator active-area layer', () => {
    it('draws each view once, and again after a zoom transform', async () => {
        const mapMock = { removeLayer: vi.fn(), hasLayer: () => false };
        vi.doMock('../static/map.js', () => ({ map: mapMock }));
        let layer;
        const canvas = { style: {}, getContext: vi.fn(() => null), remove() {} };
        vi.stubGlobal('L', {
            Layer: {
                extend: (proto) => function Layer() {
                    layer = Object.assign(this, proto, { addTo() { return this; } });
                },
            },
            DomUtil: { create: () => canvas, setPosition: vi.fn(), setTransform: vi.fn() },
        });
        document.body.innerHTML = '<input type="radio" name="style-select" value="active-area" checked />';
        const { updateMapVisualization } = await import('../static/renderers.js');
        updateMapVisualization([], 15);

        let zoom = 4;
        const view = {
            getPanes: () => ({ overlayPane: { appendChild() {} } }),
            on() {},
            getCenter: () => ({ lat: 50, lng: 10 }),
            getZoom: () => zoom,
            getSize: () => ({ x: 100, y: 100, multiplyBy() { return { multiplyBy() {}, add() { return { subtract: () => ({}) }; } }; } }),
            getBounds: () => ({}),
            containerPointToLayerPoint: () => ({ x: 0, y: 0 }),
        };
        layer.onAdd(view);
        expect(canvas.getContext).toHaveBeenCalledTimes(1);
        zoom = 5;
        layer._redraw(); // zoomend
        layer._redraw(); // moveend
        expect(canvas.getContext).toHaveBeenCalledTimes(2);
        layer._center = null; // no transform math needed here
        layer._onZoom();
        layer._redraw();
        expect(canvas.getContext).toHaveBeenCalledTimes(3);
        vi.doUnmock('../static/map.js');
    });
});
