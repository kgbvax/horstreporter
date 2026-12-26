# Performance notes

How to measure, what was found, and the invariants that keep it fast.
Last profiling pass: 2026-10-04 (dev machine, 12 cores; numbers are for comparing runs, not absolutes).

## Measuring

| Tool | What it answers |
|------|-----------------|
| `node scripts/measure-concurrency.mjs` | Backend under concurrency: req/s, p50/p95 per endpoint, peak process memory, GC pauses, ingest lock wait. 16 clients + a live ingest appender over a 1M-message synthetic `hub.history`. Knobs: `HORST_LATENCY_HISTORY`, `HORST_CONCURRENCY_CLIENTS`, `HORST_CONCURRENCY_SECONDS`, `HORST_CONCURRENCY_INGEST_PER_SEC`, `HORST_CONCURRENCY_REASONS` (1 = the matrix request also asks for the reasons of empty cells). |
| `node scripts/measure-prop-latency.mjs` | Serial per-endpoint latency (one request at a time). Cannot see memory that scales with concurrency. |
| `node scripts/load-api.mjs 30 8 20` + `curl 'localhost:6060/debug/pprof/profile?seconds=30'` | The same endpoints against a real running server (`-pprof`), for CPU/heap profiles. |
| `node scripts/profile-ui.mjs [label]` | Headless-Chromium UI profile: load, idle, wheel zoom, pan, style/projection switches. `CPUPROF=1` writes a `.cpuprofile` (`scripts/cpuprofile-report.mjs` summarises it). |
| `node scripts/stress-proxy.mjs` | Contest-scale synthetic SSE feed in front of a dev server (`URL=http://localhost:8090`). Sends `history_end`; without it the loading spinner animates forever and inflates idle cost. |
| `node scripts/measure-load-network.mjs` | Page load under an emulated slow link (`LAT`, `KBPS`). |

A/B against a baseline: `git worktree add ../base HEAD`, copy `static/dist/` into it (build output, gitignored), run its dev server on another port, and point `scripts/stress-proxy.mjs` at it with `TARGET_PORT`/`PORT`.

The Mercator perf gate mocks Leaflet and cannot see render jank; headless Chromium has no GPU. Treat both as regression tripwires, not as user-experience numbers.

## Results (2026-10-04)

Backend, 16 concurrent clients, 1M-message history, live ingest running:

| | before | after |
|---|---|---|
| requests/s | 72 | 269 |
| peak process memory | 3.5 GB | 0.94 GB |
| GC pause total (12 s) | 236 ms | 17 ms |
| ingest appends completed (of ~4800 offered) | 1364 | 3376 |
| `prop_intel/v2` p50 / p95 | 424 / 552 ms | 60 / 94 ms |
| `dx_conditions` p50 / p95 | 175 / 279 ms | 70 / 104 ms |
| `hot_bands` p50 / p95 | 173 / 288 ms | 70 / 103 ms |
| `prop_intel/summary` p50 / p95 | 140 / 225 ms | 26 / 55 ms |

Second pass (same day), harness as above:

| | after pass 1 | after pass 2 |
|---|---|---|
| requests/s | 269 | 356 |
| peak process memory | 0.94 GB | 0.69 GB |
| `dx_conditions` / `hot_bands` p50 | 70 / 70 ms | 44 / 44 ms |

The harness fixture has only nine locators, so most messages match any area and the index helps little there. On a feed-like mix (250k-message window, 15 minutes, area 5x5 matching a few percent) `EvaluateArea` went from 24 to 8.8 ms, and for an own-square qth from 39 to 6.5 ms (`BenchmarkEvaluate*` in `evaluate_area_bench_test.go`).

Causes and fixes:

- Every history reader copied its window (`make`+`copy`: 52 MB for 15 minutes at 1M messages/hour, 208 MB for the full hour) and, for the API engines, held `hub.RLock` while doing it. Concurrent requests multiplied the memory, and the ingest append waited behind the readers. Readers now take zero-copy views (`Hub.windowFromLocked`); `/api/stats` scans outside the lock too.
- `MQTTMessage` shrank from 208 to 152 bytes: the DX-cluster/RBN annotations (comment, operator name, country, ISO) are four strings that FT8 spots never use and now sit behind `X *DXExtra`. `hub.history` at 1M messages: fixture heap 201 MB to 148 MB. `TestMQTTMessageStaysCompact` holds the budget.
- `dx_conditions` / `hot_bands` walked the whole window per request. `area_index.go` keeps, per (area, operator-cluster) key, the history sequence numbers of the messages with an end in the area block, extends it with only the new arrivals on each request, and hands `EvaluateAreaWindow` the matching positions (the cluster block's regional counts come from per-second counters kept by the same pass, see the seventh pass). Used for locator QTHs (own square, 3x3, or areas up to radius 6) while matches stay under half the window; callsign QTHs and wide areas scan the whole window as before. `TestEvaluateAreaWindowIndexMatchesFullScan` compares indexed and full-scan responses across 11 scenarios while the history grows and loses its front.
- `regionFromLocatorCached` took a shared `RWMutex` read lock per message; with many concurrent requests the reader counter was ~25% of API CPU. Each request now has a private memo (`regionMemo`) in front of it.
- `extractMatchedBandEventArea` upper-cased four strings and built a `fmt.Sprintf` key for every message before testing the area. It now rejects on the raw locators first, decodes each locator once and builds the key without `fmt`. `matchAndCreateSpot` (SSE history replay and live fan-out) went from 2 allocations / 135 ns to 0 / 78 ns per message.

Frontend (headless Chromium against a local dev server unless noted):

- First spots on a throttled link (80 ms RTT, 3 Mbit/s): 3.6 s to 1.85 s from this change alone (the 3.6 s already had the slim outline file and module hints). The live stream used to start only after the country-outline download finished (`await` chain in the boot IIFE); Mercator boot no longer waits.
- First-load transfer 1456 KB to 968 KB: `world-slim.geojson` (570 KB gzip, was 1046 KB), mascot image resized to its 2x display size (112 KB to 36 KB).
- `.geojson` had no MIME type, so production served it as `text/plain`, skipped the precompressed static variants and gzipped it on every request (~36 ms CPU each). Registered in `internal/httpx/gzip.go`.
- Grayline overlay build 77 ms to 16 ms in a Node microbenchmark (`static/grayline.js`; 75 ms of the load-time long task in the browser profile). It runs on the main thread at load and each 5-minute bucket.
- `modulepreload` hints for the 32 ES modules (about 170 ms at 80 ms RTT); `test/index-modulepreload.test.js` keeps the list in step with `app.js`.
- Favicon and status line no longer rewritten every frame.

Third pass (after deploying the second): a 20 s CPU profile of prod showed `allBandBaselinePairs` (two GROUP BY queries, ~25k rows per request) at ~47% of `dx_conditions` / `hot_bands` CPU, and the per-area index skipped in dense regions because the operator's 6x6-square cluster block alone matches over half the feed. The baseline indexes are now cached for 60 s (`baseline_pairs_cache.go`: global index shared, cluster indexes per cluster, one load shared by concurrent requests, stale copy served for up to 10 minutes if Postgres fails, 5 s retry back-off). Not measured on prod yet.

Fourth pass: `prop_intel/v2` (43% of prod CPU after the cache deploy). Per 250k-message window on a feed-like mix, `EvaluateV2Area` went from 47 to 20 ms (global mesh) and 45 to 12 ms (wide area), 502k allocations to 7.8k; the v1 nowcast from 19 to 11 ms and 152k allocations to 7.9k. The scan (`scanPropIntelV2Window`, `scanPropIntelWindow`) now resolves locators with in-place case folding (`propIntelRemote`), maps them to regions through a memo keyed by the raw feed string (`rawRegionMemo`: one upper-cased copy per distinct locator instead of two per message), and accumulates into arrays indexed by (band, region, source) instead of three-string map keys. `bandInScope` is a switch. Reference-equivalence tests compare both scans with the old implementations. Concurrency harness: 356 to 461 req/s, `prop_intel/v2` p50 57 to 30 ms.

## Postgres (profiled 2026-10-05 on prod via `pg_stat_statements` + `EXPLAIN (ANALYZE, BUFFERS)`)

`pg_stat_statements` is enabled on prod (stats since 2026-09-22), so per-statement numbers are available with `select ... from pg_stat_statements order by total_exec_time desc`.

| query (request path) | calls / 12 d | mean | notes |
|---|---|---|---|
| activity-by-bin on `dx_raw_spots` (3 variants) | 12.4k | 155-590 ms, max 55 s | the `(locator, spot_time)` indexes cannot bound `spot_time` across a locator range, so a 15-minute window scans the locator's whole 4-day retention: JO32 5.3k index blocks, PM95 18k blocks / 2.5 s cold. First request for an unwarmed QTH took 2-7 s; PM95 hit the 6 s query timeout on every call |
| `dx_baseline_cluster ... WHERE cluster_anchor` | 11.8k | 118 ms | 1.33M rows in 642 MB (~480 B/row after 424M HOT updates), 14.8k rows spread over 8.8k blocks |
| `dx_baseline_global GROUP BY` | 11.8k | 39 ms | 3.3 MB table, fine |
| prop climatology (30 days) | 82 | 1.0 s, max 3.3 s | CTE with a redundant per-day `SUM` spilled ~16 MB at `work_mem` 4 MB |
| WSPR climatology | few | 580 ms | same shape |

Server settings worth knowing: `shared_buffers` 128 MB (default) on an 8 GB box with a 17 GB table, `work_mem` 4 MB, `effective_cache_size` 4 GB, `track_io_timing` on. Write statements total ~39k DB-seconds in 12 days (about 4% of one core): not a bottleneck.

Changes from this profile (fifth pass):

- **Activity series from hub history** (`hubActivityByBin`): for a locator QTH whose window the hub fully covers (inside the retention, after `liveHistoryCompleteSince`, clear of the restart gap: `hubCoversWindow`) the 12-bin series is computed from the history the process already holds, with the area index's positions, instead of querying Postgres. Callsign QTHs and uncovered windows still query Postgres.
- **Time-first fallback query**: for windows up to 60 minutes the query appends `|| ''` to the locator columns so the planner uses the `spot_time` index; cost follows the window (PM95, 15 min: 2.5 s to ~120 ms; 60 min ~580 ms on prod).
- **Climatology SQL**: the per-day CTE is gone (the primary key already makes it one row per day). md5-identical results on prod; prop 700 to ~210 ms warm, WSPR 580 to ~150 ms.
- **Climatology refresh**: an expired cache is served stale while a background refresh (15 s deadline) reloads it; the first load runs at startup; the query no longer runs under the engine mutex. That mutex is taken by `Observe` under the hub write lock, so every refresh used to stall ingest and all history readers for the query's duration (0.7-2.3 s every ~2 minutes of traffic).

Still open on the Postgres side: rewrite `dx_baseline_cluster` (`CLUSTER` or `pg_repack` in a quiet period; the 60 s cache means it only matters once a minute per cluster), raise `shared_buffers` (1-2 GB, restart) and `work_mem` for the app role, and the infrequent heavy reads (`count(*)` on `dx_raw_spots` 4.5 s mean, `/api/history` chunks 0.6-1.5 s, retention `DELETE`s up to 25 s).

Sixth pass (after tuning Postgres on prod, 2026-10-05):

- **v2 on a radius-1 live area**: the scan matched every message against 9 string tokens (18 `matchCall` plus 18 prefix compares); prod profile showed `matchCall`/`memeqbody` at ~40% of CPU and the request at ~250 ms whenever the live area sat at radius 1 (the area decision follows traffic, so the same QTH flips between ~100 and ~250 ms). `propRemoteMatcher` compares integer square coordinates in the original token order behind a bounding-box reject; a test checks it against the token loop over 200k random cases. 250k-message window, 3x3 block: 60 to 14.7 ms.
- **`hubCoversWindow` no longer checks the restart gap.** The gap only matters for live rates; for a count of recorded spots the hub and `dx_raw_spots` miss the same downtime. The check had sent every window overlapping the gap to Postgres for up to an hour after each restart.
- **FT8 climatology** (`loadFT8Baselines`, 30 days of `dx_region_baseline_daily`, 23M rows, 8-19 s on prod) always hit the 1.5 s request deadline: the v1 atypical-flavor cross-reference never had data on prod and each `prop_intel/summary` refresh waited the 1.5 s out. It now loads in the background (first load 20 s after start, then every 30 minutes, 3 minute deadline, 5 minute retry back-off) and requests never wait on it. It still costs ~1.4 GB of temp I/O per refresh.
- **Postgres tuning applied on prod** (`scripts/pg-tune.sh`): `shared_buffers` 2 GB, `effective_cache_size` 5 GB, `work_mem` 32 MB for the app role, lower autovacuum thresholds on the baseline tables. Warm query timings barely moved: the profiled queries are plan-bound, not memory-bound. On 2026-12-24 `shared_buffers` went down to 1 GB and `effective_cache_size` to 4 GB, because the server ran out of memory on 2026-12-23 and Postgres stopped.

Seventh pass (60-minute windows): prod `dx_conditions` / `hot_bands` cost followed the window, ~3.5 ms per minute for JO32 (server side, TLS excluded: 15 min ~70 ms, 30 min ~100, 60 min ~165-200), while FN76 stayed at ~50 ms at 60 minutes. The index was not skipped (the cluster block is ~9% of the window); the cost was visiting its ~130k+ scattered messages per request, each one chasing cold locator strings, just to add up the regional counts the "band vs normal" ratio needs, while only ~5k messages were in the area. The index now keeps only the area's messages and `cluster_counts.go` keeps the cluster-block ends per second and band (`secondCounts`: ~200 KB per key, a dense slice around now plus an exact overflow map for odd timestamps). A request classifies only the new arrivals and sums at most a window of buckets; if the overflow map ever fills the entry reports the counts unusable and the evaluation walks the whole window as before. A snapshot older than the entry's newest scan (a concurrent request) no longer rebuilds the entry. Counting is by message time, which is also how the walk filters, so the numbers agree up to the unordered-timestamp boundary of the window. Local, 1.4M messages, JO32 own square: 16 to 4.6 ms (cluster-heavy feed 16 to 2.7 ms); concurrency harness 461 to 546 req/s. Radius >= 1 areas are dominated by something else (see open items).

Eighth pass (matched-message accumulation; prod CPU profile of PM95 at 60 minutes via `-pprof`, which prod already runs with): 69% of the request was `EvaluateAreaWindow` for the area's own messages, ~100k per request for a dense QTH: `extractMatchedBandEventArea` 38% (four `ToUpper` copies, two locator decodes with a third copy, the bearing, two key strings), the unique-set map inserts 23%, the activity series 13%, percentile sorts 5%. Changes:

- **`matchBandEvent`** (`match_band_event.go`) replaces the extraction in the window scan: case-folded in-place reject, locators decoded without copies (`locatorToLatLngFold`), the dedup key built into a stack buffer. The reference function stays for callsign QTHs and as the test oracle; `TestMatchBandEventMatchesExtract` compares every field on mixed-case, padded and non-ASCII input (it caught a folding bug in the first version).
- **Locator QTHs match through their own-square live area** (`ownSquareArea`, radius 0, or 1 with surroundings) instead of the token loop, like the index and the hub activity series already did. Same messages as `qthSquares` apart from a callsign spelled like a locator token, which no station can have (`TestOwnSquareAreaMatchesQthSquares`). Surroundings no longer pay the per-message token loop and upper-casing.
- **Lite mode for hot_bands** (`evaluateAreaWindow(..., lite)`): hot_bands discards the per-band diagnostics, so it skips the unique links / stations / grids, azimuth sectors, dominant direction and region counts (maps, bearing, key strings). `TestHotBandsLiteEqualsFullEvaluation` checks every band equals the full band minus those fields.
- **Sets of 128-bit key hashes** (`keySet`, two seeded `maphash` values) for the dedup and unique counts, a bitmap for the unique grids, per-band state in arrays instead of string-keyed maps, and no string allocation for a key that is already present. A hash collision over a window's keys has probability ~1e-27; the sets are only ever counted.
- **Median and p90 by selection** (`percentile_select.go`; SNR by counting) instead of two copies and two sorts per statistic; tested against the sorting reference.

Local, 1.4M messages (a cluster-heavy synthetic feed, harder than prod): `hot_bands` 3x3 block 301 to 78 ms, 5x5 area 33 to 8.7 ms; `dx_conditions` 3x3 block 301 to 167 ms, 5x5 area 33 to 25 ms; allocations per request 1.1M to 40k. Concurrency harness 546 to 748 req/s, `dx_conditions` p50 37 to 26 ms, `hot_bands` 37 to 22 ms.

Station counts (`station_counts.go`): a background goroutine reads the new history messages every 30 s and keeps the reports per block, band, role, station and minute for 75 minutes. It holds the hub lock only to take the view. Measured on this host at low priority:

- Saved feed of 22 December 2026, 14:00 to 17:00 UTC, 2.2 million messages per hour from all sources: 26,169 station entries, 5.6 MB of state, 10 ms per pass on average, 20 ms at most.
- `BenchmarkStationCounter`, 2 million synthetic reports per hour: 24,400 entries, 5.1 MB, 12 ms per pass. With 63,500 entries: 13 MB, 19 ms.
- The first pass after a start reads the whole history. It took 0.2 s in two of three harness runs and 1.7 s in the other (1 million messages, all CPUs busy).
- Concurrency harness, three runs with and three without the counter: no difference in requests per second (about 50) or in peak memory (672 to 681 MB). The longest ingest wait was 0 to 89 ms with it and 90 to 112 ms without it.

Reasons for empty cells (`cell_reasons.go`, `reasons=1` of `/api/prop_intel/v2`). Measured on 26 December 2026:

- Two parts are shared by all requests. A walk over the last 60 minutes, once per 20 seconds, counts the active stations of the world with their squares. A log per square notes when the newest report connected it with each region and band. The log reads each message once.
- Real reports of 24 December 2026, 14:30 to 15:30 UTC, 2.59 million messages, this host at low priority, best of 6: the walk takes 497 ms, about 2.5% of one CPU core while clients ask. The first read of the log takes 572 ms. It is repeated only after an hour without a request. The log has 1,890 squares and 1.3 MB.
- Each request then costs 0.6 ms or less for JO32, IO91, JN58, FN31, EM12, PM95 and RF72, and up to 1 ms with one second of new messages. The first version read the 7x7 squares of each operator through the area index. That took about 170 ms per request in Europe, because these squares hold a quarter of the reports, and it added an index entry of about 3 MB per operator.
- The answer does not wait for the database reads of the reasons. They start together with the window normals. When they are not over in time, the answer has no `cell_reasons`, and the next poll has them.
- Concurrency harness with the matrix from here, two runs each. `HORST_CONCURRENCY_REASONS=0`: 54 and 57 requests per second, matrix p50 289 and 266 ms. `HORST_CONCURRENCY_REASONS=1`: 53 and 55 requests per second, matrix p50 300 and 289 ms. Peak memory was the same (758 to 782 MB).

## Invariants

- `hub.history` is append-only; readers use views. See CLAUDE.md.
- Per-message hot paths do not allocate and do not call `fmt`.
- Stream start must not wait on decorative assets.

## Not done / open

- `prop_intel/v2` still walks the whole window: it counts every message per region (a global mesh view), so the per-area index does not apply. Keeping per-(band, region, source) counts incrementally would remove the walk; what is left per message is the raw-locator memo lookup and the call matching of the qthSet path.
- Areas with many matches (PM95, surroundings = 3x3, rings >= 2): what is left after the eighth pass is the per-message distance (haversine, plus the bearing in `dx_conditions`), the dedup and unique-set inserts, and the second pass over the same positions for the activity series (`buildActivityByBinFromHistoryAt` re-tests both locators; it must keep the untrimmed `contains` it has, which differs from the index's trimmed test for padded locators). Memoising the distance per locator pair and fusing the activity pass into the walk are the candidates. Prod numbers for the eighth pass are not measured yet.
- A short TTL response cache would still help when several clients share a QTH (the area index already makes the per-request cost small).
- The in-memory (no-Postgres) baseline path (`snapshotEventsLocked`, `buildBandActivityByBin`, `cloneBuckets`) is dev-only and was not optimised; it is most of what remains in the indexed `EvaluateArea` benchmark.
- Per-client gzip writers for the SSE stream cost ~1 MB each (150 clients, about 160 MB). `BestSpeed` saves a quarter of that at about 30% larger frames; not done.
- `MQTTMessage` could shrink further (152 bytes now, at the budget). The DX-cluster removal brought it to 144 bytes. The PSKReporter `f` (`FreqHz`, int64) and `t_tx` (`TTx`, uint32, packed with an int32 `TXPower`) added 8 bytes: 165 MiB instead of 157.5 MiB of history heap per million reports (`BenchmarkHistoryMemory`). `B`, `MD` and `Source` are low-cardinality strings that could be small enums.
- Active-area style (band territories, `static/active-area.js`) with 20k spots: a pan or azimuthal drag only re-projects cached contour rings (Mercator 2-3 ms, azimuthal drag on par with the Grid style), but each data rebuild (every 2 s on Mercator, 1 s on azimuthal) runs the density field and ring tracing on the main thread, 40-80 ms in a worst case where every band covers the world. Moving the build into a Web Worker is the next step if that shows.
- `static/vendor/world.geojson` (3 MB) is still embedded in the binary though the app no longer fetches it.
- Postgres paths (cold baseline queries, raw-spot disk growth) were not profiled: no database in this environment.
