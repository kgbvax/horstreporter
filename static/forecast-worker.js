// forecast-worker.js: runs VOACAP for the points of a forecast, away from the
// page. Input: { month, points, base }, with points as gridPoints gives them and
// base as the fixed part of pathDeck. Each point goes back at once.
import { POINT_VALUES, engineData, runPoint } from './voacap-model.js';
import { runDeck } from './vendor/voacap/engine/voacap.js';

self.onmessage = async ({ data: { month, points, base } }) => {
    try {
        const name = `month-${String(month).padStart(2, '0')}.json`;
        const resp = await fetch(new URL(`./vendor/voacap/data/${name}`, import.meta.url));
        if (!resp.ok) throw new Error(`${name}: HTTP ${resp.status}`);
        const data = engineData(await resp.json());
        for (const { index, lat, lng } of points) {
            const values = runPoint(runDeck, data, { ...base, to: { lat, lng } }, new Int16Array(POINT_VALUES));
            self.postMessage({ index, values }, { transfer: [values.buffer] });
        }
    } catch (err) {
        self.postMessage({ error: String(err?.message || err) });
    }
};
