# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
# Run backend
go run ./cmd/horstreporter -dev -port 8080

# Optional RBN (Reverse Beacon Network) CW/RTTY telnet ingest — public relay, no password,
# but it prompts for a callsign before streaming (set -rbn-callsign / RBN_CALLSIGN). Fills the
# activity chart/live stream during CW/SSB contests when FT8 thins out. Kept out of the
# FT8-SNR conditions baseline (rbn.go). Set QRZ_USERNAME / QRZ_PASSWORD to look up the
# locators of RBN stations that no PSKReporter / WSPR report showed (optional).
#   go run ./cmd/horstreporter -dev -port 8080 -rbn-enable -rbn-callsign <yourcall>
# Optional WSPR ingest — wspr.live ClickHouse HTTP poller (reference-only, like RBN):
#   go run ./cmd/horstreporter -dev -port 8080 -wspr-enable

# Secrets convention (env vars / systemd EnvironmentFile): see docs/deployment-secrets.md

# Backend tests
go test ./...

# Backend coverage gate (unit U8): runs `go test ./... -cover` itself and fails
# when the in-scope package (cmd/horstreporter) drops below
# .coverage-baseline.json by more than 0.5pp.  This is the Go side of the local coverage floor.
npm run test:go:coverage   # (= node scripts/coverage-check.mjs)

# Frontend tests
npm test

# Frontend typecheck + tests (coverage floor enforces here)
npm run check
# `check` runs typecheck + `vitest run --coverage`; vitest
# coverage.thresholds (vitest.config.js) floors static/ statements at the
# measured post-work baseline (53.06%) — scoped to static/ only, with
# static/vendor/**, src/**, scripts/**, static/sw.js and static/**/*.test.js
# excluded. Text-only report: no coverage files are written to disk.
#   npm run test:coverage  # same floor, standalone
# NOTE: enforcement is LOCAL ONLY — there is no CI. The floors fire only when
# these commands are actually run; nothing remote enforces them.

# Mercator perf gate (catch draw/zoom regressions)
npm run perf:gate:mercator
# Runs the Mercator perf tests with report output, writes scenario reports to
# tmp/perf-reports/, compares against .perf-baseline.json, and fails if any
# threshold is exceeded. Sub-steps: npm run test:perf:mercator:report (write
# reports, HORST_PERF_WRITE_REPORT=1, HORST_PERF_REPORT_DIR=tmp/perf-reports)
# and npm run test:perf:mercator:assert (node scripts/perf-assert.mjs
# .perf-baseline.json tmp/perf-reports).

# Backend concurrency harness: 16 parallel clients + live ingest over a 1M-message
# synthetic hub.history; reports req/s, p50/p95 per endpoint, peak process memory, GC
# pauses and ingest lock wait. Use it (not the serial prop-latency harness) for anything
# that touches hub.history readers or per-request allocation. See docs/performance.md.
node scripts/measure-concurrency.mjs

# UI profiling (headless Chromium, needs a running `go run ./cmd/horstreporter -dev`): per-scenario CPU,
# frame times and long tasks for load/idle/zoom/pan/style/projection switches. For a
# contest-scale feed run scripts/stress-proxy.mjs and point URL at it.
node scripts/profile-ui.mjs [label]

# Mercator perf gate (catch draw/zoom regressions)
npm run perf:gate:mercator
```

## Architecture

Single Go binary + plain-ES-modules frontend (no React/Vue build pipeline).

**Backend core files** (`cmd/horstreporter/`, `package main`; run commands from the repo root so `-dev` finds `static/`):
- `embed.go` (repo root, `package horstreporter`) — `//go:embed` for `static/`, `cty.dat` and `cities.tsv`; go:embed cannot reach parent dirs, so the embeds live at the module root
- `main.go` — flags, server wiring, static serving, TLS, history pruning
- `mqtt.go` — MQTT ingest (`pskr/filter/v2/#`), topic parsing, FT8/FT4 mode filtering
- `hub.go` — in-memory client hub + rolling spot history (fan-out to SSE clients); history messages have implicit sequence numbers (`baseSeq`, `hubEpoch`) that back stream resume
- `stream.go` / `stream_wire.go` — `/api/stream` handler (batched flushes, heartbeat, v2 tuple frames, resume/`prev_*` delta dump)
- `spot.go` — spot model and spot-to-client matching
- `server.go` — HTTP handlers
- `dx_conditions.go` — DX baseline scoring engine
- `feed_lag.go` — measures how late the PSKReporter MQTT feed runs; dx_conditions / hot_bands / prop_intel v2 end their "now" window at the feed head instead of the wall clock while it is late (capped to the hub retention and the restart gap; v2 moves PSKReporter spots only)
- `no_show.go` / `no_show_handler.go` / `geomag.go` — `/api/no_show`: missing usual lower-band paths of one 3×3 area plus the magnetic storm state and the 2 or 5 days after a storm (GFZ Kp / Hp30 poller, `-geomag-enable`); Horst-Kevin's sign and MCP `whats_unusual` read it. Stateless per request; `TestNoShowReplay` replays saved days from a directory outside the repo (`HORST_NO_SHOW_REPLAY`)
- `geomag_store.go` / `geomag_handler.go` — Kp history in Postgres (`geomag_kp`, synced from the oldest value that GFZ can still correct) and `/api/geomag` (Kp now, last 24 h, `days=N`); read by the dock's Kp line and MCP `geomagnetic_index`
- `solar.go` — `/api/solar`: the sunspot number for the VOACAP forecast. It is the effective number of today (`prop.kc2g.com`, fitted to ionosondes, poll every 30 min), else the predicted number of the month (NOAA SWPC, embedded copy `solar_predicted.json`)
- `almanac_today.go` / `almanac_judgment.go` — what the agenda of `/api/almanac` knows about today: the last days and the present of each opening at 3×3 squares, and `judgeOpening`, the only place that says "likely", "doubtful" or "may end early". Limits and the switches per band stand in `almanac_consts.go`; after a change run `TestAgendaTodayReplay` over saved days from a directory outside the repo (`HORST_AGENDA_REPLAY`)
- `live_area.go` — adaptive live area (`rings=auto`): widens a sparse home square ring by ring, cached per grid4, shared by stream / dx_conditions / hot_bands / prop_intel v2
- `dx_postgres.go` — Postgres persistence for raw spots and baseline
- `almanac_season_store.go` / `almanac_record_repair.go` — the permanent seasonal record: the nightly fold, the proof that a day is complete (`almanac_complete_days`), and the background repair of days without that proof. The prune of the daily table waits for the repair
- `record_copy.go` + `scripts/record-export.sh` / `scripts/record-fetch.sh` — copies of the permanent tables for a second machine, see `docs/runbooks/permanent-record-copies.md`
- `report_archive.go` + `report_archive_file.go` / `report_archive_store.go` + `scripts/archive-export.sh` / `scripts/archive-fetch.sh` — one Parquet file per UTC day with all PSKReporter reports (`-report-archive-dir`); the raw prune in `main.go` waits for the file (`pruneCutoff`), see `docs/runbooks/report-archive.md`
- `ingest_gaps.go` — gap record in Postgres (`ingest_quarters`, `program_runs`): arrived / stored / lost reports per quarter hour and source, feed delay, starts and stops. `dxPostgresStore.mu` guards its counters; a new path that queues or drops raw spots must count there (`arrive` / `settle`)
- `station_counts.go` / `station_store.go` — stations and their reports per 6×6 block, band and minute (last 75 minutes), counted from `hub.history` by a background goroutine every 30 s, never on the ingest path. Each half hour is stored once, 15 minutes after its end, or up to 40 minutes while the feed runs late (`dx_station_halfhour`, `dx_station_halfhour_coverage`); `/api/stats` `postgres.station_halfhours` shows if that stops. The filter must stay the one of the regional count (`areaIndexKey.classify`)
- `station_record.go` / `station_record_format.go` — the permanent record of these counts: each finished UTC month is packed once into `station_record_counts` (never pruned), in one transaction that proves itself against the daily rows. The prune of the daily tables waits for `station_record_months`. The format and the rule for open, closed and unknown stand in `SCHEMA.md`
- `station_reading.go` — `station_bands`: the band word from the reports per station (state table, usual values, live window). Off until `stationWordLive` is true; the clients then keep the word from all reports. `TestStationReplay` checks it on saved days outside the repo (`HORST_STATION_REPLAY`)
- `cell_reasons.go` — `reasons=1` of `/api/prop_intel/v2`: why a matrix cell is empty (`closed` or `nobody`), with one walk per 20 s and one log of the crossings per square, both shared by all requests. Do not walk the reports of an area per request: in a busy region that is a quarter of the feed. The database reads never hold back the matrix. `TestCellReasonsReplay` measures the share of wrong `closed` cells on the same saved days
- `rbn.go` — optional RBN (Reverse Beacon Network) CW/RTTY raw telnet ingest; `source_type='rbn'`, activity + live + prop_intel v2 (kept out of the FT8-SNR baseline). Spots carry calls only; locators come from:
  - `rbn_skimmers.go` — RBN's published skimmer list (grid and online state per skimmer, refetched every 15 min)
  - `call_locators.go` — callsign → locator cache, filled from PSKReporter / WSPR history by a background walker (never on the ingest hot path). The walker also runs without RBN, for `call_square.go`
  - `qrz_worker.go` + `internal/qrzlookup/` — rate-limited QRZ.com lookups for calls the feeds never showed (`QRZ_USERNAME` / `QRZ_PASSWORD`), persisted in `callsign_locators`
- `rbn_heard.go` / `cw_heard.go`: who hears a CW station: an index of the CW reports of the last 30 minutes per call, band and receiver, and the bands that each receiver covers (learned from four days of `dx_raw_spots`, one hour per query). It takes each RBN report before the test that drops the ones without a DX locator, so do not read these facts from `hub.history`. `/api/cw_heard` answers from it, and `cwAudibility` is the only place that says `near`, `far_only` or `unknown`. A client hides rows after `far_only`, so any doubt about the data must give `unknown`. A new way to lose reports must call `linkDown` or move `completeSince`
- `wspr.go` — optional WSPR ingest (wspr.live ClickHouse HTTP poller); `source_type='wspr'`, reference-only (kept out of the FT8-SNR baseline, like RBN)
- `places.go` — `/api/places`: city search in the embedded `cities.tsv` (GeoNames, CC BY 4.0, credited in `static/info*.md`). To refresh the list, unpack GeoNames `cities5000.zip` and run `node scripts/build-cities.mjs <cities5000.txt>`. The script and `foldPlaceName` must use the same fold rules
- `home_compare.go` — `/api/home_compare`: normal day curves of the current place and of home (5x5 squares each, from the from-here day-curve cache) for the dock's vs Home view
- `mcp.go` + `mcp_tools_*.go` + `mcp_call.go` — opt-in read-only MCP endpoint at `/mcp` (`-mcp-enable`, `-mcp-default-qth`); tools call the API handlers in-process and return compact "vs normal" answers, see `docs/api.md`
- `cmd/pathrecord/` — offline program, not part of the server: reads files with PSKReporter reports and writes the skip zone edge and the sporadic E openings as CSV without callsigns, see `docs/reference/path-record.md`
- `internal/httpx/` — gzip middleware for JSON/static responses + precompressed embedded assets
- `internal/maidenhead/` — Maidenhead locator arithmetic (validation, square XY, rings/clusters, lat/lng)

**Frontend core files (`static/`):**
- `app.js` — app boot, SSE stream lifecycle, projection/style gating
- `renderers.js` — Mercator map rendering modes
- `azimuth-runtime.js` — Azimuthal (canvas) rendering
- `map.js` — Leaflet map setup + overlays
- `ui.js` — UI helpers and control wiring
- `band-line.js` — the top line of Horst-Kevin's panel: the most notable fact now and why he did not say it aloud (choice and texts), pure
- `no-show.js` — texts for `/api/no_show` (Horst-Kevin's sign and panel section), pure
- `state.js` — shared frontend state
- `settings-store.js` — the only module that touches `localStorage` (`test/settings-store-guard.test.js` checks it). It decides once at the start between own view and visit; during a visit a layer in memory holds all keys of the view, so nothing of a link reaches the saved settings. `app.js` imports it first; the Svelte bundle reads it from `window.__horstSettings`, never by import (that would be a second store)
- `view-address.js` — the format of a view in the page address (parser, builder, square check) and `updateAddress`, the only writer of the address. The format is public: never change a released table of standard values, add a version. A place in an address has four characters, and never a callsign or a city
- `view-link.js` — collects the present view for the address, asks `/api/call_square` for the square of a callsign, and shows the visit line ("Keep this view" / "Back to my view"). A new part of the view needs an entry in the parser and builder, in `presentParts` here, and in the layer and `VIEW_KEYS` of `settings-store.js`
- `cond-dock.js` — the Conditions dock: one in-flow right column (Now / Typical / vs Home / Forecast horizons) that owns visibility and data polling of the panels it hosts; collapses to the hot-band pills plus a Conditions toggle
- `place-search.js` — city suggestions for `#qth` and `#home-qth`. A text without a digit is a city name; the field gets the locator of the chosen city, so the rest of the app sees only locators
- `geomag.js` — the Kp line at the top of the dock, in every horizon
- `voacap-model.js` — the rules of the VOACAP forecast, pure and shared by the page, the worker and the check script: polar grid, engine input, chance, levels, regions. The limits for likely and possible come from `node scripts/check-voacap.mjs <server address>`, which compares the forecast with the real openings; run it after a change. `node scripts/check-voacap-days.mjs` tests if the sunspot number of the day tells good days from bad days
- `forecast.js` / `forecast-worker.js` — when and for which place the engine runs (two workers, only while the layer or the Forecast tab shows) and the chosen hour. It may move the grayline clock (`data-now.js`) only while the layer is on and no replay runs
- `forecast-map.js` / `forecast-layer.js` — the layer on both projections and its label. `syncForecastMap` runs with each frame, so it must stay one comparison of a key while nothing changes
- `forecast-diff.js` — Difference view: reports against forecast per 6×6 block. "Not heard" needs active stations at both ends (`active=1` of `/api/heard_squares`); any doubt must leave the block blank
- `forecast-view.js` — the Forecast horizon: table, time slider, day curve against `/api/almanac`
- `static/vendor/voacap/` — the engine, a copy of github.com/WU6P/VOA. Only `scripts/update-voacap.mjs` writes it, together with `test/fixtures/voacap-golden.json` (Fortran results)
- `home-compare.js` / `home-compare-view.js` — the vs Home horizon: pure comparison rules (scaling, limits, facts about the sun and latitude without a claimed cause; symmetric in both places) and the band × region matrix with a time slider. Check the limits on real data with `node scripts/check-home-compare.mjs <server address>`
- `settings-panels.js` — the Layers / Display buttons below the band rail and the panels they open beside the sidebar
- `cond-now.js` — the dock's Now rows: verdict, reports / normal and mini plot columns added to the Propagation matrix (`wspr-matrix.js` row-extras hook, numbers from `band-lab.js`)
- `band-word.js` — the texts of a band in the Now rows: word, crowd note, number and row details, for both meanings of the word (`station_bands` per station, or all reports), pure

**Key architectural constraints:**
- `hub.history` is the in-memory rolling window; changes affect all SSE client fan-out and history dumps. It is **append-only**: elements are never written in place, expired spots are dropped by reslicing the front (`dropFrontLocked`), and readers take zero-copy views with `Hub.windowFromLocked` (never `make`+`copy` the window per request — tens of MB per call, up to ~200 MB for the full hour, which drove peak RSS past 4 GB under concurrency). Do not sort, compact or mutate it in place; `hub_view_test.go` (run with `-race`) guards this.
- `MQTTMessage` is on the order of a million resident values: keep it at or under 152 bytes (`TestMQTTMessageStaysCompact`). Like everything in a history message, its fields are immutable after the append.
- `area_index.go` pre-filters the history window for `dx_conditions` / `hot_bands` (`EvaluateAreaWindow`). Its position predicate (an end in the area block) must stay a superset of every per-message test the evaluation applies except the regional count; if you add a message filter to `EvaluateArea` that can accept a message the index would reject, extend `areaIndexKey.wants` (the equivalence test will catch most omissions). The regional count (ends in the operator's cluster block) is not read from the positions: `cluster_counts.go` keeps it per second and band beside the index, and `areaIndexKey.classify` must keep applying the same rule as the walk's own count (conditions mode, feeding source, both locators, in-scope band).
- Hot per-message paths (`matchBandEvent`, `extractMatchedBandEventArea`, `matchAndCreateSpot`, `liveArea.contains`) must stay allocation-free (the window scan builds its dedup key in a stack buffer and counts uniques through `keySet`, a set of 128-bit hashes; `hot_bands` evaluates in lite mode and must not read the per-band diagnostics the full evaluation adds): the feed's locators are mixed case, so use `locatorSquareXYFold` / `hasPrefixFold` instead of `strings.ToUpper` on every message, and build keys without `fmt`. Equivalence tests against the old implementations live in `extract_matched_equiv_test.go` / `match_equiv_test.go`.
- Production embeds `static/` via `//go:embed static` in the root `embed.go`; `-dev` serves from disk with no-cache
- The map fetches `static/world-slim.geojson` (generated from `static/vendor/world.geojson` by `scripts/slim-world-geojson.mjs`; re-run it after adding a reader of another Natural Earth property). The live stream must not wait on that download: Mercator boot starts the stream without awaiting the overlay sync (`overlaysReady` in `app.js`)

## API endpoints

Canonical reference: `docs/api.md` (includes response shapes, caches, and explicit exclusions).

- `GET /api/stream` — SSE; params: `qth`, `minutes` (default 15, max 60), `surroundings`, `rings` (configurable "area of interest": with a locator `qth`, matches any sender/receiver within `rings` grid-squares; capped at 30; `rings=auto` widens a sparse home square server-side, see `live_area.go`, and is what the web app sends to all four live endpoints). A locator `qth` is matched at its 4-char square. Also accepts `v=2` (compact batched frames + `id:` resume via `Last-Event-ID`/`since`, see `stream_wire.go`), `enabled_bands`, `min_snr_mode`/`ssb_min_db`/`cw_min_db` and `include_rbn|wspr`. All sources (WSPR included) are scoped to the client's area; live frames are batched (≤1 s) and heartbeat with `: hb`.
- `GET /api/dx_conditions` — DX score/conditions per band; params: `qth`, `minutes`, `surroundings`, `cw_min_db`
- `GET /api/prop_intel` — WSPR propagation-intelligence nowcast per (band × region); params: `qth`, `minutes`, `surroundings`, `cw_min_db`, `surge_threshold`, `from_here`. Sibling summary endpoint `GET /api/prop_intel/summary` (60s cached) feeds the mobile app's home-screen widgets
- `GET /api/places` — cities by name with their locator; param: `q` (2 to 60 characters)
- `GET /api/home_compare` — normal day (48 slots) of two places per band × region; params: `qth`, `home`; answers `pending: true` while a cold query runs
- `GET /api/geomag` — Kp now, the last 24 hours and the storm state; `days` (max 400) adds daily values from Postgres. No `qth`
- `GET /api/solar` — sunspot number for the VOACAP forecast: measured today, or predicted for the month. No params
- `GET /api/call_square` — square of a callsign from reports only (never QRZ or the country centre); params: `call`. The page writes it into its address
- `GET /api/cw_heard`: do RBN receivers near the operator hear these CW stations? Params: `qth` (locator with 4 or 6 characters), `calls` (`CALL:band`, at most 200)
- `GET /api/stats` — active connections, history size/minutes

## Related repositories

- `../horstapp` — sibling Flutter mobile app (iOS primary + Android) consuming this
  backend read-only over HTTPS: propagation-intelligence overview (band × region
  matrix, band detail from `/api/dx_conditions`) plus native iOS/Android home-screen
  widgets fed by `/api/prop_intel/summary`. 
  Visual language is ported from `static/wspr-matrix.js` — when changing the chip
  ramps, ink flip, or badge glyphs there, mirror the change in the app's
  `lib/core/theme/matrix_style.dart` and the widget's Swift/Kotlin constants.

## What to avoid

- Don't modify anything under `static/vendor/`
- Don't split the *core* backend into microservices; it is intentionally single-service/single-binary.
- horstreporter owns the shared, multi-station band/region **conditions** analytics (`dx_conditions.go`, `hot_bands.go`) backed by the Postgres baseline. Don't add per-spot/path link scoring to it (the former `cmd/horstprop` service was removed).
- Don't assume Gin/Echo/React/Vite conventions

<!-- rtk-instructions v2 -->
# RTK (Rust Token Killer) - Token-Optimized Commands

## Golden Rule

**Always prefix commands with `rtk`**. If RTK has a dedicated filter, it uses it. If not, it passes through unchanged. This means RTK is always safe to use.

**Important**: Even in command chains with `&&`, use `rtk`:
```bash
# ❌ Wrong
git add . && git commit -m "msg" && git push

# ✅ Correct
rtk git add . && rtk git commit -m "msg" && rtk git push
```

## RTK Commands by Workflow

### Build & Compile (80-90% savings)
```bash
rtk cargo build         # Cargo build output
rtk cargo check         # Cargo check output
rtk cargo clippy        # Clippy warnings grouped by file (80%)
rtk tsc                 # TypeScript errors grouped by file/code (83%)
rtk lint                # ESLint/Biome violations grouped (84%)
rtk prettier --check    # Files needing format only (70%)
rtk next build          # Next.js build with route metrics (87%)
```

### Test (60-99% savings)
```bash
rtk cargo test          # Cargo test failures only (90%)
rtk go test             # Go test failures only (90%)
rtk jest                # Jest failures only (99.5%)
rtk vitest              # Vitest failures only (99.5%)
rtk playwright test     # Playwright failures only (94%)
rtk pytest              # Python test failures only (90%)
rtk rake test           # Ruby test failures only (90%)
rtk rspec               # RSpec test failures only (60%)
rtk test <cmd>          # Generic test wrapper - failures only
```

### Git (59-80% savings)
```bash
rtk git status          # Compact status
rtk git log             # Compact log (works with all git flags)
rtk git diff            # Compact diff (80%)
rtk git show            # Compact show (80%)
rtk git add             # Ultra-compact confirmations (59%)
rtk git commit          # Ultra-compact confirmations (59%)
rtk git push            # Ultra-compact confirmations
rtk git pull            # Ultra-compact confirmations
rtk git branch          # Compact branch list
rtk git fetch           # Compact fetch
rtk git stash           # Compact stash
rtk git worktree        # Compact worktree
```

Note: Git passthrough works for ALL subcommands, even those not explicitly listed.

### GitHub (26-87% savings)
```bash
rtk gh pr view <num>    # Compact PR view (87%)
rtk gh pr checks        # Compact PR checks (79%)
rtk gh run list         # Compact workflow runs (82%)
rtk gh issue list       # Compact issue list (80%)
rtk gh api              # Compact API responses (26%)
```

### JavaScript/TypeScript Tooling (70-90% savings)
```bash
rtk pnpm list           # Compact dependency tree (70%)
rtk pnpm outdated       # Compact outdated packages (80%)
rtk pnpm install        # Compact install output (90%)
rtk npm run <script>    # Compact npm script output
rtk npx <cmd>           # Compact npx command output
rtk prisma              # Prisma without ASCII art (88%)
rtk uv run <cmd>        # Compact uv project command output
```

### Files & Search (60-75% savings)
```bash
rtk ls <path>           # Tree format, compact (65%)
rtk read <file>         # Code reading with filtering (60%)
rtk grep <pattern>      # Search grouped by file (75%). Format flags (-c, -l, -L, -o, -Z) run raw.
rtk find <pattern>      # Find grouped by directory (70%)
```

### Analysis & Debug (70-90% savings)
```bash
rtk err <cmd>           # Filter errors only from any command
rtk log <file>          # Deduplicated logs with counts
rtk json <file>         # JSON structure without values
rtk deps                # Dependency overview
rtk env                 # Environment variables compact
rtk summary <cmd>       # Smart summary of command output
rtk diff                # Ultra-compact diffs
```

### Infrastructure (85% savings)
```bash
rtk docker ps           # Compact container list
rtk docker images       # Compact image list
rtk docker logs <c>     # Deduplicated logs
rtk kubectl get         # Compact resource list
rtk kubectl logs        # Deduplicated pod logs
```

### Network (65-70% savings)
```bash
rtk curl <url>          # Compact HTTP responses (70%)
rtk wget <url>          # Compact download output (65%)
```

### Meta Commands
```bash
rtk gain                # View token savings statistics
rtk gain --history      # View command history with savings
rtk discover            # Analyze Claude Code sessions for missed RTK usage
rtk proxy <cmd>         # Run command without filtering (for debugging)
rtk init                # Add RTK instructions to CLAUDE.md
rtk init --global       # Add RTK to ~/.claude/CLAUDE.md
```

## Token Savings Overview

| Category | Commands | Typical Savings |
|----------|----------|-----------------|
| Tests | vitest, playwright, cargo test | 90-99% |
| Build | next, tsc, lint, prettier | 70-87% |
| Git | status, log, diff, add, commit | 59-80% |
| GitHub | gh pr, gh run, gh issue | 26-87% |
| Package Managers | pnpm, npm, npx | 70-90% |
| Files | ls, read, grep, find | 60-75% |
| Infrastructure | docker, kubectl | 85% |
| Network | curl, wget | 65-70% |

Overall average: **60-90% token reduction** on common development operations.
<!-- /rtk-instructions -->