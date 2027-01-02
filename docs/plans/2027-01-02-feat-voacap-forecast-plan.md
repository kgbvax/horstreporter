# VOACAP forecast on the map and in the dock

## Context

The map shows what stations report now. It does not show what a propagation model expects, and it does not look ahead. `OVERVIEW.md` has a "Propagation forecast overlay" on the roadmap. VOACAP is the usual model for HF (2 to 30 MHz).

Your choices:

- Map: a soft forecast area below the live spots, plus a Difference view.
- Future hours: on the map and in a new Forecast tab of the Conditions dock, with one time slider for both.
- Engine: in the browser, in a background worker. The phone app and MCP do not get the forecast.

## Facts that shape the design

- The engine is [WU6P/VOA](https://github.com/WU6P/VOA), a JavaScript port of VOACAP (MIT license). Its tests compare the output byte for byte with the Fortran program. It is three months old and has one author, so we pin commit `65a3d0e` and keep a copy in the repository.
- I measured 19 ms for one path with 9 bands and 24 hours. A forecast for 480 points takes about 9 s in one worker, or about 5 s in two. All hours are then ready, so the slider reacts at once.
- VOACAP describes a typical day of the month. It does not know about today's storm or a surprise opening. In the author's test against one month of beacon reports, VOACAP was good at *when* a path opens (0.68 against 0.60 for a table of past reports). It was weaker at *where* (0.77 against 0.86), and its percentages were too high.
- So the page shows three levels (likely, possible, unlikely) and no percentages. The text says "typical day of this month".
- VOACAP does not cover 160m, 6m, 4m and 2m.

## Step 1: engine copy and accuracy check (decides the limits)

- `scripts/update-voacap.mjs <checkout>` copies the unchanged `engine/` files and the license to `static/vendor/voacap/`. It splits the coefficients into one file per month (CCIR maps only) and keeps only the isotropic antenna. The expected download is about 200 KB compressed.
- This needs one download: a clone of `https://github.com/WU6P/VOA` (about 5.5 MB) into a new, empty directory outside the repository. Approval of this plan covers it.
- `static/voacap-model.js` (new, pure, no DOM) is shared by the worker, the page and the check script:
  - Polar grid around the QTH: 24 bearings × 20 distances, denser at short range for the skip zone. This avoids seams at the date line and the poles.
  - Input text for one path (method 30). Assumed station: 100 W, isotropic antennas, residential noise, 3° minimum angle, FT8 frequencies from 80m to 10m.
  - Result per point, band and hour: median SNR and its lower and upper spread. The chance for any SNR limit follows from these, so a new limit needs no new run.
  - The SNR limit is that of the map's signal filter, so model and spots answer the same question: limit in dB-Hz = filter value + 34. Without a filter, the FT8 decode limit of -21 dB applies.
  - Interpolation by bearing, distance and time. Region value = best of 3 to 6 fixed places per region (for example New York, Chicago, Dallas, Los Angeles and Vancouver for NA).
- `scripts/check-voacap.mjs <server address>` (pattern: `scripts/check-home-compare.mjs`) compares the forecast with `/api/almanac` for JO32 and three distant squares. It prints the ranking quality per band, and how often "likely" and "unlikely" were right.
- The check also compares the sunspot number with and without the factor 0.7 (see step 2). Its result sets the limits. The start values are 70% and 30%.
- Stop rule: if the forecast of a band ranks the half hours no better than chance, that band stays off. If most bands fail, I stop and report to you before I build the UI.

## Step 2: server

- `solar.go` (pattern: `geomag.go`): poll the NOAA predicted sunspot number once a day (`predicted-solar-cycle.json`), flag `-solar-enable`, default on. Serve `GET /api/solar` with the month, the NOAA value and the VOACAP value.
- VOACAP uses the old sunspot scale, so the VOACAP value is the NOAA value × 0.7, as far as step 1 confirms it. A small embedded copy of the NOAA table covers a NOAA outage.
- `heard_squares.go`: new parameter `active=1`. It adds the number of active PSKReporter stations near the operator and per 6×6 block, for each enabled band. The count comes from the shared 20-second walk in `cell_reasons.go` (`countRegionActivity`, `countNear`), with no extra walk per request. Answers without the parameter stay the same, and the cache key gets the parameter.

## Step 3: map layer

- `static/forecast-worker.js` runs the engine. It sends a coarse grid first and then the full one. It loads only after the layer or the tab opens, never at page start.
- `static/forecast.js` owns the state: mode (off, forecast, difference), chosen hour, grid for QTH + month + sunspot number, two workers at most, cancel on a new QTH.
- Layers panel: one control "VOACAP" with Off, Forecast, Difference. The default is Off.
- Forecast view:
  - One band selected: the band color, in two strengths (likely, possible).
  - Several bands: each place shows the color of its best band, as the Active area style does.
- Mercator: an image overlay in a new pane between countries and grayline, with the same world copies and image swap as `syncMercatorGraylineLayer` in `static/map.js`.
- Azimuthal: a new `drawForecast` between `drawWorldCached` and `drawGrayline` in `static/azimuth-runtime.js`, with the sampling of `drawGrayline`.
- The layer redraws only when the QTH, band, hour, filter, theme or view changes, never per spot.
- A small label on the map names the layer and the hour. At another hour than now, the map hides the live spots and the grayline moves to that hour. The label then has a "Back to now" button.
- Time travel keeps its own clock. The layer follows it, and the forecast slider is off during that time.

## Step 4: Difference view

Each 6×6 block of the map gets one state for the last 30 minutes:

| State | Rule |
|---|---|
| as forecast | reports at or above the limit, and the forecast is not "unlikely" |
| better than forecast | 2 or more such reports, and the forecast is "unlikely" |
| not heard | the forecast is "likely", 5 or more stations are active at both ends, and there is no report |
| blank | everything else, because nobody is there or the data proves nothing |

- It needs one selected band and the present hour. Otherwise the label on the map says so.
- While the PSKReporter feed runs late, "not heard" stays off.
- The states differ by pattern as well as by color, so they do not depend on color vision.

## Step 5: Forecast tab in the dock

- A fourth tab beside Now, Typical and vs Home (`static/cond-dock.js`, `static/index.html`), with its view in `static/forecast-view.js`. Template: `static/home-compare-view.js` for the slider, table, keyboard control and detail.
- The slider covers the next 24 hours in steps of one hour, in local time. It also moves the map layer.
- Table: bands 80m to 10m × regions, shaded by level. At the present hour, a mark shows if the live reports agree. It comes from `/api/prop_intel/v2` with `reasons=1`, and only `closed` counts as proof of a miss.
- A click on a cell shows 24 hours with two curves: VOACAP, and the usual openings from real reports (`/api/almanac`).
- During a magnetic storm, a note says that VOACAP does not include it (state from `/api/geomag`).
- View links: new panel name `forecast`, `at` for the hour, and a new optional part `voacap=area` or `voacap=diff`. The released table of standard values does not change. This touches `static/view-address.js`, `static/view-link.js` and `static/settings-store.js`.

## Step 6: documents

- `docs/api.md`, `CONCEPTS.md` (entry "Forecast", apart from "Almanac"), `OVERVIEW.md`, `CLAUDE.md`, and a credit in the three `static/info*.md` files.
- `docs/requirements.txt` lists VOACAP as out of scope. Change that line.
- Save this plan as `docs/plans/2027-01-02-feat-voacap-forecast-plan.md`.

## Delivery

Three pull requests: steps 1 and 2, then step 3 with step 5, then step 4. Step 6 goes with each part. No deploy without your word.

## Verification

- Engine copy: a Vitest case runs some of the port's reference inputs and compares the output with the stored Fortran results.
- Pure rules: unit tests for grid, interpolation across the date line and near the antipode, limits, region values, and the state table of step 4.
- Go: tests for the NOAA poller with a fake server, for the embedded fallback, and for `active=1`. A test makes sure that the old answer stays the same. Run `go test -race ./...` and `npm run test:go:coverage`.
- Frontend: run `npm run build`, `npm run check` and `npm run perf:gate:mercator`. New modules that load at start need a `modulepreload` line.
- Real page: start `go run ./cmd/horstreporter -dev -port 8080` and open it in the browser pane with JO32. Look at both projections, both themes, one and several bands, the slider, a reload from a view link, and a QTH near the date line.
- Speed: measure with `node scripts/profile-ui.mjs` that page load is unchanged while the layer is off, and that zoom stays smooth while it is on.
- Plausibility: compare five paths from JO32 with the results on voacap.com for the same month and sunspot number.

## Change after the review: today and not a typical day

The first version used the predicted sunspot number of the month. The owner wanted a forecast for the present conditions of the sun. The server now serves the effective sunspot number of `prop.kc2g.com`, and the number of the month is only the fallback. The texts with "typical day" in the steps above apply only to that fallback.

## Results

Good against bad days (`scripts/check-voacap-days.mjs`, WSPR, 3 December 2026 to 1 January 2027, JO32, FN31, PM95 and QF56). The value is the share of pairs of an open and a closed day, for the same path and half hour, in which the open day has the higher chance. 0.5 is pure chance.

| Input | All bands | 80m to 40m | 30m and 20m | 17m to 10m |
|---|---|---|---|---|
| Number of the month | 0.50 | 0.50 | 0.50 | 0.50 |
| Effective number of the day | 0.58 | 0.54 | 0.55 | 0.64 |
| Effective number, day before | 0.58 | 0.53 | 0.55 | 0.63 |

The value of the day before is almost as good, so the forecast can look 24 hours ahead with the present value. The effective number was between 23 and 55 in these days.

Hours and places (`scripts/check-voacap.mjs`, PSKReporter, 30 days, mean effective number 36, 16,478 half hours). AUC is the share of pairs in which the open half hour has the higher chance.

| Square | AUC | Open when likely | Open when possible | Open when unlikely |
|---|---|---|---|---|
| JO32 | 0.91 | 89% | 47% | 9% |
| FN31 | 0.90 | 89% | 43% | 10% |
| PM95 | 0.78 | 75% | 53% | 22% |
| QF56 | 0.74 | 42% | 31% | 9% |

- Each band is better than chance (0.76 to 0.92), so no band stays off.
- The limits stay at 70% and 30%.

Other changes against the plan:

- With several bands, a place shows the highest band that is likely open, not the band with the highest chance. Otherwise 80m and 40m cover almost everything at night.
- In the table, a path that usually has reports at this hour but has none now also counts as "not heard" (`silent` of `/api/prop_intel/v2`). `closed` alone never applies to such a path.
- The comparison with voacap.com is open. The engine copy gives the same text as the Fortran program for three stored cases.
