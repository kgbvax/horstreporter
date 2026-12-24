// One shared load of world-slim.geojson (1.7 MB, ~100k vertices) for the
// Mercator and the azimuthal view: one fetch, one parse, one copy in memory.
let worldGeoJsonPromise = null;

export function loadWorldGeoJson() {
    if (!worldGeoJsonPromise) {
        worldGeoJsonPromise = fetch('world-slim.geojson')
            .then((resp) => {
                if (!resp.ok) {
                    throw new Error(`Failed to load world.geojson: ${resp.status}`);
                }
                return resp.json();
            })
            .catch((err) => {
                worldGeoJsonPromise = null; // let the next call retry
                throw err;
            });
    }
    return worldGeoJsonPromise;
}
