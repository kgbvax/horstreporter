# HorstReporter HTTP API

Canonical reference for all HTTP endpoints served by the main `horstreporter`
binary (`main.go`, one mux, one listener). This document is the authority for
request/response shapes. When it disagrees with the code, either the code has
a bug or this document is out of date. `git log docs/api.md` shows which one
changed last.

## Transport

- **Port**: `-port` (default 8080). **TLS**: `-domain` → Let's Encrypt
  autocert (HostWhitelist, cache in `certs/`); `-cert` + `-key` → static
  ListenAndServeTLS; otherwise plain HTTP.
- **Static UI**: `GET /*` fallback. `-dev` serves `static/` from disk with
  `Cache-Control: no-cache, no-store, must-revalidate`; production serves the
  embedded `//go:embed static` with SHA-256 ETags + `Cache-Control: no-cache`
  (revalidate → 304).
- **pprof**: `-pprof` flag starts a separate listener on `localhost:6060`,
  which is not part of this API.
- JSON responses are compact bodies with `Content-Type: application/json`.
- With `-compress` (default on) responses are gzip-encoded for clients that
  send `Accept-Encoding: gzip`: `/api/stream` compresses itself (sync flush per
  batch), `/api/history` bodies are always pre-gzipped, and every other
  compressible response of at least 1 KiB (JSON, JS, CSS, HTML) goes through a
  middleware that adds `Vary: Accept-Encoding`. Embedded static files are
  precompressed once at startup and served with a `…-gz"` ETag. HEAD and Range requests are never compressed.
- There is **no auth** on any endpoint; production is a public read-only
  service. There is **no health/readiness endpoint**. `GET /api/stats` is
  the closest.

## Conventions

- **QTH resolution**: endpoints taking a station context accept
  `qth` | `callsign` | `locator` query params (checked in that order).
  Values are uppercased. A callsign needs a locator enrichment to resolve to
  coordinates. Where required, a missing/unresolvable qth → `400`.
  A locator qth is matched at its 4-char square: `FN76OJ` and `FN76` select the
  same reports (the full locator is only used for map centre and distances).
  Callsign qths are matched as given.
  (The QTH is the operator's own station, the point-of-view for all analysis;
  the older `target` param name is no longer accepted.)
- **`minutes`**: window size in minutes; invalid or ≤ 0 resets to the
  default; capped at a per-endpoint maximum.
- **`surroundings`**: `"true"` expands a locator qth to the 3×3 block of
  grid squares around it.
- **`rings`** (live views: `/api/stream`, `/api/dx_conditions`,
  `/api/hot_bands`, `/api/prop_intel/v2`, `/api/square_details`): the area of interest around a locator
  qth, as a block of grid squares. An integer `0..30` is a fixed radius (rings
  around the home square; 0 = off). `auto` lets the server widen the block, ring
  by ring up to 3 rings (7×7 squares), until at least 3 bands have 25 or more
  reports in the last 20 minutes; the base is the own square, or the 3×3 block
  with `surroundings`. A dense area stays at its base, so `rings=auto` changes
  nothing there. The decision is cached per (grid4, base) for 10 minutes and
  shared by these endpoints, and is not made while the in-memory history
  does not cover its 20-minute window (right after a restart) or the whole
  7×7 block holds fewer than 25 reports. Callsign qths are never widened.
  The response says what was used, see below.
  `area` (dx_conditions, hot_bands, prop_intel/v2 responses; the `area` stream
  event): `{"centre":"FN76","base_radius":0,"radius":2,"widened":true}`,
  present only when the request carried `rings`.

### Late PSKReporter feed

The PSKReporter MQTT feed sometimes delivers reports many minutes after
their own timestamp (13 to 21 minutes on 2026-11-11). A window that ends at
the wall clock then holds almost no PSKReporter reports, and every band and
region reads far below normal. The server measures the delay from what
arrives (`feed_lag.go`: the 10th-percentile age of the arrivals in the last
two minutes).

While the delay is 2 to 30 minutes, `dx_conditions`, `hot_bands` and
`prop_intel/v2` end their "now" window where the feed is, not at the wall
clock. The shift has these limits:

- The whole window must stay inside the live history, so a 60-minute window
  with the 60-minute retention is never moved.
- The window never ends before ingest resumed after a restart.
- In `prop_intel/v2` only PSKReporter spots are moved. RBN and WSPR spots
  keep the wall-clock window.

A delay of more than 30 minutes counts as a broken feed, and the windows stay
at the wall clock. Each response carries `feed_lag_seconds`, which is how far
the window moved (0 while the feed is on time). `generated_at` stays at the
wall clock.

## Core endpoints

### `GET /api/stream`: live spot stream (SSE)

Server-sent events: initial history dump, then live spots.

Params: `qth` (required), `minutes` (default 15, max 60), `surroundings`,
`rings` (int 0..30, or `auto`; see Conventions. Area of interest: any
sender/receiver within N grid squares of a locator qth; 0 disables; `auto`
is what the web app sends).

Server-side filters (spots the client would discard are not sent):
`enabled_bands` (CSV; empty = all), `min_snr_mode` (`"ssb"`|`"cw"`, applies to
FT8/PSKReporter and RBN spots only), `ssb_min_db` (default 0), `cw_min_db`
(default -15), `include_rbn` / `include_wspr` (default
true; `false` drops that source. The web app sends `include_rbn` and
`include_wspr` for sources the user has hidden).

Every source is scoped to the client's area: WSPR, RBN and
PSKReporter spots are only sent when the sender or receiver square is inside the
qth (and `rings`) area. `reporterLocator` is always the receiving station's
square (PSKReporter `RL`; RBN and WSPR `SL`).

With `rings`, the first frame is `event: area` carrying the `area` object above
(before the history dump, and again after every reconnect). Without `rings`
the stream is unchanged.

Response `text/event-stream`, CORS `*`. The stream is **batched**: live spots
are coalesced and flushed at most once per second (or at 500 spots), and a
`: hb` comment is written after 25 s idle so proxies keep the connection open.
A failed write ends the session. Two wire formats:

**v1 (default).** One frame per spot:

```
data: {"lat":…,"lng":…,"snr":…,"ageSeconds":…,"locator":"JO62qm", …}
…one per historical spot…
event: history_end
data: {}
…then live frames in the same shape…
```

Spot fields: `lat`, `lng` float; `snr` int; `ageSeconds`; `locator` (the far
end); `reporterLocator` (omitempty); `sourceType`
(`"mqtt"`|`"rbn"`|`"wspr"`); `band`. v1 has no ids and no resume.

**`calls=true` (v1 only, opt-in).** For machine clients. Each spot frame
also carries these fields, after `band`:

- `sender`, `receiver`: the transmitting and the receiving callsign, for every
  source. RBN and WSPR store the reporting station first, so the server swaps
  them back.
- `mode`: for example `"FT8"`, `"FT4"`, `"CW"`, `"WSPR"`.
- `senderLocator`: the locator of the transmitting station.
- `t`: the spot time, Unix seconds.
- `f`: the absolute frequency in Hz. PSKReporter sends it as `f`. For RBN and
  WSPR the server converts the kHz value. The field is absent when it is 0.
- `t_tx`: the start of the transmit period, Unix seconds (PSKReporter `t_tx`,
  about 96 percent of reports). The field is absent when it is 0.

```
data: {"lat":…,"lng":…,"snr":-14,"ageSeconds":5,"locator":"KN57","reporterLocator":"KN57WE","sourceType":"mqtt","band":"40m","sender":"DL9ET","receiver":"UW5ZM","mode":"FT8","senderLocator":"JO32WE","t":1795479045,"f":7075404,"t_tx":1795479030}
```

Without `calls=true`, the v1 frame is unchanged. The v2 wire ignores
`calls`. `calls=1` is the same as `calls=true`. Example requests:
`/api/stream?qth=JO32&surroundings=true&enabled_bands=40m&minutes=15&calls=true&include_rbn=false&include_wspr=false`
(reports near a square) and `/api/stream?qth=DL9ET&minutes=15&calls=true`
(reports of one callsign).

**v2 (`v=2`, opt-in; used by the web app).** Compact tuples in batched frames,
about a quarter of the v1 bytes:

```
event: area                                   (only with rings)
event: resume  data: {"mode":"delta"} | {"mode":"full","reason":"epoch|area|bad_id"}
event: spots   data: {"n":<server unix s>,"s":[[loc,band,snr,age,rep?,src?,snd?,rcv?],…]}
…history in chunks of ≤1000 spots, no id…
event: history_end   id: <epoch>-<seq>   data: {"n":…,"count":N}
event: spots   id: <epoch>-<seq>   data: {…}                 (live batches)
```

Tuple: `age = n − spot time` (may be negative under clock skew; clamp to 0, the
exact time is `n − age`); `src` omitted or `""` = `mqtt`,
`"r"` rbn, `"w"` wspr, anything else verbatim; trailing empty elements are trimmed (so `rep` can be `""`
when only `src` follows). `lat`/`lng` are not sent: the client derives them
from `loc` (Maidenhead square centre, same maths as `locatorToLatLng`).

**Resume (v2).** Every live batch and `history_end` carries
`id: <epoch>-<seq>`; `seq` is the hub's monotonically increasing message
number and `epoch` changes on every server start. A reconnect (native
`Last-Event-ID` header, which wins) or a client-driven restart (`since=<id>`)
gets only what came after that id, minus a 512-message overlap the client
dedups by exact spot identity. `resume` reports `delta`, or `full` when the id
is unusable (`epoch` = server restarted, `area` = `prev_radius` differs from
the current area radius, `bad_id`). When the client widens its filter it also
sends `prev=1` with the previous filter as `prev_enabled_bands`,
`prev_min_snr_mode`, `prev_ssb_min_db`, `prev_cw_min_db`,
`prev_include_rbn|wspr` and `prev_radius`; the server then also
resends spots the previous filter excluded. A native auto-reconnect re-sends
the original URL, so it repeats those `prev_*` params (harmless: more overlap).
The web app closes the stream after the tab has been hidden for 3 minutes and
reopens it with `since` when the tab returns.
If a v2 client reads so slowly that its live buffer (4096 spots) overflows, the
server ends the stream; the reconnect resumes and gets the missed spots from
history. v1 streams drop the overflow instead.

Overflow beyond `-max-clients` (default 150) → an `event: server_error`
frame, not an HTTP error. With `-compress` and `Accept-Encoding: gzip` the
stream is gzip-encoded, sync-flushed per batch.

### `GET /api/dx_conditions`: DX baseline scoring per band

Params: `qth` (required), `minutes` (default 20, max 180), `cw_min_db`
(default -15), `surroundings`.

Response, top level:

- `overall_score`, `confidence`, `status`, `condition`, `trend`.
- `qth_cluster`: the inferred DXPulse region used for the regional baseline
  tier (`""` when unresolvable).
- Recommendation lists `best_bands`, `recommended_bands`, `worst_bands`,
  `avoid_bands`.
- The late-feed figures `feed_lag_seconds` (how far the window moved) and
  `pskr_feed_lag_seconds` (the measured delay, 0 while on time or above 30
  minutes). The second is larger than the first when the window could not move
  back that far, see Late PSKReporter feed.
- `bands[]`: one object per band with ~38 fields, listed below.

Fields of each `bands[]` object:

- Activity: `current_links`, `unique_links`, `repeat_ratio`,
  `spots_per_minute`, unique station/grid counts.
- Geometry: `avg/median/max/p90_distance_km`, `long_haul_ratio`, `dx_ratio`,
  `dominant_direction`, `azimuth_sectors`, `region_counts`.
- Signal: `avg_snr`, `median_snr`, `peak_snr`, `p90_snr`.
- Baseline comparison: `baseline_activity`, `cluster_baseline_used`,
  `baseline_activity_by_slot`, `baseline_slot_used_by_cluster`.
- Trend: trend + `sparkline`, `activity_by_bin`.
- Mode: `mode` = `ssb`|`cw`|`digital`|`none`, with its inputs
  `ssb_viable_share` and `cw_viable_share` (the shares of the band's reports at
  or above 0 dB and -12 dB). `ssb` or `cw` needs a share of at least 0.55, see
  `classifyMode`. Also `recommendation`.
- Band vs its own normal: `activity_ratio`, `activity_level` =
  `above`|`normal`|`below`|`low_sample`|`no_baseline`, `regional_spots`,
  `regional_expected`, `baseline_local_scale`.
- Reach: `baseline_p90_distance_km`, `reach_ratio`, `reach_level` =
  `longer`|`typical`|`shorter` (omitted when unsupported).

Params also: `rings` (see Conventions). The response then carries `area`, and a
band gets `area_widened: true` when it only has a full sample (25 links)
because the area was widened. The baseline tiers are unaffected (the cluster
stays the baseline unit). For radius ≥ 2, `activity_by_bin` is binned from the
live history (at most its retention) instead of Postgres.

`activity_ratio` compares like with like: spots with an end in the operator's
6×6-square cluster, counted the way the cluster baseline is written (per end,
all SNR, FT8/FT4 only, no dedup), over the live-history span (≤ 60
min), against the per-slot cluster baseline integrated over that same span.
`above` ≥ 1.5×, `below` ≤ 0.67× (on the 2-decimal ratio); `low_sample` when both observed and expected
are under 20; `no_baseline` when a compared slot has no cluster baseline or
fewer than 100 raw counts. With `above`/`normal`/`below` it also drives the
score's activity term (ratio/2, else a neutral 0.5) and `/api/hot_bands`
ratios. The live span starts no earlier than the in-memory history is complete
(process start, or the startup backfill window). `baseline_local_scale` (local/regional
reports, same span) converts `baseline_activity_by_slot` into
`activity_by_bin` units for charting.

`station_bands[]` (top level) compares the reports per station with their usual
value (`station_reading.go`). **It is not in any answer yet.** The constant
`stationWordLive` switches it on, after the test on ordinary days. The list has
one entry for each in-scope band, also for a band that `bands[]` does not have.
It always covers the last 30 full minutes up to the feed head, whatever
`minutes` is. The block is `qth_cluster`'s 6×6 squares, the same as for
`activity_ratio`.

| Field | Meaning |
|---|---|
| `band` | band |
| `meaning` | `per_station`: the entry has its own `level`. `all_reports`: use `activity_level` and `activity_ratio` of the band |
| `reason` | only with `all_reports`: `learning` (fewer than 10 good days), `few_stations` (usually fewer than 20 stations) or `incomplete` (the live window has a gap, the feed is broken, or the stored days are not readable) |
| `level` | only with `per_station`: `above` (ratio at least 1.40), `normal`, `below` (ratio at most 0.71), `weak` or `too_few` |
| `ratio` | `reports_per_station` / `usual_reports_per_station`, 2 decimals. Not present for `weak` and `too_few` |
| `note` | `more` (at least 1.25 × the usual number of stations) or `fewer` (at most 0.80 ×) |
| `good_days` | number of days behind the usual values, at most 28 of the last 35 |
| `reports_per_station`, `usual_reports_per_station` | sent reports per station that was heard at least twice. The usual value is the median of the good days |
| `stations`, `usual_stations` | stations of the block that were heard at least twice. This is not the number of all operators |
| `sent_reports` | reports of all stations of the block in the window |

`weak` means that at least 40 stations are usual, fewer than 20 are heard now,
and at least 5 stations of the block still report others. With fewer than 20
stations and no such proof the level is `too_few`, which is no judgment. A good
day has 30 covered minutes and at least 60% of the usual world total. A window
that touches two half hours uses the mean of both usual values, weighted by
time. A request waits at most 0.5 s for the stored days. The score, the status
and all other fields do not read `station_bands`.

Cluster-sourced baseline rates divide by `cluster_baseline_history_minutes`
(top level): `baseline_history_minutes` × the cluster table's coverage,
refreshed hourly. The coverage comes from `dx_meta`
`cluster_baseline_first_observed_at` (written when the cluster backfill
rebuilds the table) when present, else it is estimated as
Σcluster / 2·Σglobal. This way a rebuilt cluster table is not normalised by
the global table's longer span. `spots_per_minute` divides by the live span:
min(`minutes`, live-history retention). After a restart the span is shortened
to the part that the in-memory history covers (the gap between the newest
backfilled spot and ingest resuming is skipped on both sides of the ratio).

Baseline tier selection is per-band and per-slot: a band/slot with
qth-specific history uses it (`cluster_baseline_used: true`); otherwise it
falls back to the operator's grid-cluster baseline
(`: true`); otherwise to the global baseline (both
false). The cluster baseline is always-on when Postgres is available and is
backfilled from `dx_raw_spots` on first startup after the table is created.

Degrades to an empty "Poor" skeleton when the Postgres baseline is
unavailable. No caching; window data from the in-memory rolling history.

### `GET /api/hot_bands`: unusual-activity band alerts

Params: `qth` (required), `surroundings`, `minutes` (default 20,
max 180), `cw_min_db`, `current_band` (excluded from `recommendations`).
Opt-in (omit all three and the response is unchanged: at most 3
recommendations, no `holding` key):
- `bands`: comma list of band labels (e.g. `80m,40m,30m,20m,17m,15m,12m,10m,6m`);
  recommendations are restricted to these bands *before* the result cap, so
  VHF/160m entries can't crowd them out. Unknown/out-of-scope labels are
  ignored; an empty (or all-unknown) list means no filter.
- `max`: overrides the 3-result cap, clamped to 1..12.
- `include`: comma list of bands to report in `holding`, whether or not they
  still qualify as a recommendation. Independent of `bands`; `current_band`
  does not exclude from it. A listed band appears only if it is in scope and
  present in the evaluation (had live spots in the window); a listed band
  with no live spots is simply missing (not a zero entry), and `holding` is
  omitted altogether when none of the listed bands qualify or no baseline
  engine is running. Clients should read a missing band as "no activity".

Response: `{…, recommendations: [{band, kind ("surprise"|"dx_surge"|"rising"),
priority ("high"|"normal"), reason, rank_score, spots_per_minute,
baseline_activity, activity_ratio, activity_level?, sustained_bins, p90_distance_km,
baseline_p90_distance_km?, distance_ratio?, trend, trend_delta, status}],
holding?: [{band, spots_per_minute, status, activity_level}]}`.
`activity_level` is present only when `activity_ratio` is the like-for-like
regional ratio from `/api/dx_conditions` (then it reads as "× normal"); in
`holding` it is always the raw `/api/dx_conditions` level (incl.
`low_sample`/`no_baseline`). With `include` and the new band word switched on,
the response also carries `station_bands`, the same list as in
`/api/dx_conditions`. The recommendations and `holding` do not read it. Also `rings` (see Conventions); the response then
carries `area` (with `widened` when `rings=auto` widened it).

Every band must first have ≥ 2 trailing sparkline bins at ≥ 30 (of 100) and
≥ 0.5 spots/min. Classes, first match wins:
- `surprise` (high): cluster baseline, ≥ 1 day of history, usual rate
  ≤ 0.1 spots/min, `activity_ratio` ≥ 5, live p90 ≥ 800 km, and either a
  regional ratio (`activity_level` above/normal/below) or (in the fallback
  your-squares-vs-baseline path) a live spot count with Poisson upper tail
  P(X ≥ count | baseline rate × live span) < 0.01.
- `dx_surge` (normal): cluster baseline, ≥ 1 day of history,
  `/api/dx_conditions` `reach_level` "longer" with `reach_ratio` ≥ 1.5 and live
  p90 ≥ 5000 km. `baseline_p90_distance_km` / `distance_ratio` are that
  band's `baseline_p90_distance_km` / `reach_ratio`. `reach_ratio` compares a
  distance-tier-interpolated live p90 with the baseline's, while
  `p90_distance_km` (and the 5000 km floor) is the raw live percentile, so
  `p90_distance_km / baseline_p90_distance_km` need not equal `distance_ratio`.
- `rising` (normal): trend "rising" with `trend_delta` ≥ 1.5, status
  green/yellow, `activity_ratio` ≥ 1.5, ≥ 3 sustained bins and ≥ 1.0 spots/min.
  `activity_ratio` needs something to compare against (a regional ratio or a
  baseline rate > 0); a band with neither has ratio 0 and never qualifies, so
  a slope alone never makes a band "rising".

Stateless: `rising` tracks the slope and drops out once an opening plateaus,
so clients following a band over time should `include` it and read `holding`
rather than treat absence from `recommendations` as "closed".

### `GET /api/no_show`: magnetic storm and missing usual paths

Params: `qth` (required, locator or callsign). The area is always the 3×3
squares around the QTH: `surroundings` and `rings` have no effect. A callsign
resolves to the center of its country only. That is not the place of the
operator, so the answer then has the storm part only. Horst-Kevin and the MCP
tool `whats_unusual` read this answer.

A **usual path** is one of 80m, 60m, 40m, 30m, 20m to one far-end region with a
median of at least 10 PSKReporter reports in this half hour of the day in the
last 14 days, and at least 3 reports on 90% of them. Days on which the feed was
broken do not count, and at least 10 days are necessary. A path is **missing** when the
last 30 minutes have at most 20% of that median.

Response: `{qth, grid4?, generated_at, feed_lag_seconds, window_minutes, state,
sign, not_your_radio, gap_until?, storm: {available, active, index?, value?, from?, to?,
until?, source?}, recovery?: {region, value, ended, until, sign_until?, source},
paths: {status, reason?, usual, looks_normal, area_quiet, missing:
[{band, regions: [{region, live, usual, closed}]}]}, works_now?: {band, region,
live}, next_opening?: {band, region, start (UTC), starts_in_min, judgment?}, openings_unknown?}`.

| `state` | Meaning | `sign` |
|---|---|---|
| `no_show` | during a storm, 2 or more bands to one region are missing, or at any time the same paths on 3 or more bands were missing in the last three complete half hours and are missing now. During a recovery, 2 bands to `recovery.region` are sufficient for this second rule | true |
| `storm` | a storm, and `no_show` does not apply or cannot be judged | true |
| `recovery` | the days after a storm, and `no_show` does not apply or cannot be judged | true while `sign_until` or `gap_until` is present |
| `uncertain` | at least one path is missing | true while `gap_until` is present |
| `clear` | no usual path is missing | true while `gap_until` is present |
| `blind` | the feed is more than 10 minutes late or below 60% of its usual world total, or the history is not readable (`paths.reason`: `feed_late`, `feed_low`, `history`) | false |
| `too_little` | the area has no usual path at this hour, or `paths.reason` is `short_history` (less than 10 days of records) or `no_square` (the exact square is not known) | false |

The live window slides, so a path near the limit can end `no_show` for a few
minutes. The sign is therefore also on while the last three complete half hours alone
meet the second `no_show` rule, for paths that are still usual at this hour.
`gap_until` (unix seconds) is the end of the newest of them, and it is present only when
the sign has this reason. The sign goes at once when `looks_normal` or `area_quiet` is
true. `not_your_radio` is false in this case.

`paths.status` is `ok`, `blind` or `too_little` in every state, so a `storm`
or `recovery` answer also tells whether the paths could be judged. `closed` is true only when
WSPR beacons are active at both ends and no report of any source crosses. The
clients do not show it as the word "closed", because the path is usually open at
this hour: they say "no reports" and that the beacons fail too.
`area_quiet` is true when the usual paths together have less than 40% of their
usual reports. One busy station that stopped can cause that, so the state is then
never `no_show`. `openings_unknown` is true when the Almanac was not readable, so
a missing `next_opening` does not mean that there is none.
`next_opening.judgment` is `likely` or `doubtful` today, by the rules of
`/api/almanac` (see Facts and judgments of today). It is absent when there is no
judgment, and it does not change which opening is named.

A storm is Kp 5 or more (published value ≥ 4.66) in the last 24 hours. The
half-hour index Hp30 counts for the hours without a complete Kp interval. GFZ also
publishes a preliminary Kp for the interval that still runs: it counts when it is
at storm level. The server
polls both every 10 minutes from GFZ Potsdam (`https://kp.gfz.de`, CC BY 4.0;
no operator data is sent). `-geomag-enable=false` turns the poll off:
`storm.available` is then false and the path rules still work. The index also
counts as not available when no poll succeeded for 6 hours.

A **recovery** is the time after a storm in which the paths across the Atlantic
on 40m and 80m can still be weak. It starts when the storm ends, 24 hours after
its last interval. It lasts 2 days, or 5 days when the highest Kp of the storm was
8- (published value 7.667) or more. `value`, `ended` and `region` (the far end of
the path) describe the strongest storm whose recovery still runs, and `until` is
the latest end. `sign_until` is present only while the 5 days of a strong storm
run. Only complete Kp intervals count, not Hp30. The object is absent during a
storm and outside the places where the effect was measured: squares in Europe
from 50° north and in North America from 40° north. The recovery is context and
not a proven cause.

One answer per area is reused for up to 20 seconds. At most 3 areas are evaluated
at once. A request that gets no answer within 15 seconds returns 503.

### `GET /api/geomag`: Kp, the planetary magnetic index

No `qth`: the index is the same for every place. The Conditions dock and the MCP
tool `geomagnetic_index` read this answer.

Params: `days` (optional, 1 to 400) adds one entry per UTC day for the last days,
today included. Other values return 400.

Response: `{available, generated_at, fetched_at?, source, kp?, hp30?, storm,
recent?, days?, days_unavailable?}`.

| Field | Meaning |
|---|---|
| `kp` | `{value, level, from, to, preliminary}` of the newest 3-hour interval that has started. `to` is in the future while the interval runs |
| `level` | `quiet`, `unsettled` (from 3-, published as 2.667), `active` (from 4-, 3.667), `storm` (from 5-, 4.667) |
| `preliminary` | true while GFZ can still correct the value, which takes some weeks |
| `hp30` | the same fields for the newest half-hour index Hp30 |
| `storm` | the storm state of the last 24 hours, same as `storm` in `/api/no_show` |
| `recent` | the newest 8 Kp intervals, oldest first, `kp` included |
| `days` | `[{day, kp_max, kp_mean, preliminary}]`, oldest first. Days without a value are absent |
| `days_unavailable` | true when `days` was requested and the history is not readable, for example without Postgres |

`available` is false, and `kp`, `hp30` and `recent` are absent, when no poll
succeeded for 6 hours or when the newest interval ended more than 6 hours ago.
`-geomag-enable=false` has the same effect.

The current values come from memory (one poll every 10 minutes). The daily values
come from the Postgres table `geomag_kp`, which starts on 1 January 2026. Every 3
hours the server reads Kp again from the oldest preliminary value on, so GFZ
corrections and gaps after a downtime reach the table.

### `GET /api/solar`: state of the sun for the forecast

No params. The VOACAP forecast of the page reads this answer. VOACAP takes the
sun as one sunspot number.

Response: `{available, month, sunspot_number, basis?, measured_at?, source?}`.

| Field | Meaning |
|---|---|
| `month` | the present UTC month, for example `2027-01` |
| `sunspot_number` | the input for VOACAP, a whole number |
| `basis` | `today`: the effective sunspot number, which fits what ionosondes measured in the last 24 hours. `month`: the number for a typical day of the month |
| `measured_at` | time of the fit, only with `basis` `today` |
| `source` | `KC2G, GIRO ionosondes` or `NOAA SWPC` |

The server reads the effective number from `prop.kc2g.com` every 30 minutes. A
failed poll keeps the last value for up to 36 hours. After that, or right after a
start without an answer, the number that NOAA SWPC predicts for the month stands
in, multiplied by 0.7. VOACAP uses the scale from before the revision of 2015. An
embedded copy of the NOAA table covers an outage of NOAA.
`-solar-enable=false` stops both polls, and the embedded table answers.
`available` is false only for a month that is in no table.

### `GET /api/prop_intel`: propagation intelligence nowcast (v1, frozen)

> **Deprecated.** Frozen for horstapp compatibility and superseded by
> `GET /api/prop_intel/v2` (below). v1 stays live until the mobile app
> migrates; do not extend it.

Per-(band × region) WSPR nowcast of SSB/CW openness, rising slope, and
atypical-surge detection against the WSPR climatology
(`wspr_region_baseline_daily`). WSPR spots are the only source; cells are
emitted only for (band × region) pairs with live spots in the window.
Clients fill the full `band_order` × `regions` canvas themselves. Reuses the
dxPulse 11-region classifier for the region axis. Stateless beyond the
`dxBaseline` singleton (FT8 cross-reference), the `wsprClimatology`
singleton, and the `hub.history` ring; every request re-derives its cells
from a snapshotted history window. See `prop_intel.go`.

Params: `qth` (required), `surroundings`, `minutes` (default 15,
max 180), `cw_min_db` (default -15), `surge_threshold` (float, default
2.0; the z-score above which a cell is flagged atypical; invalid or <= 0
values are silently reset to the default), `from_here` (`true` filters
cells to those where the operator's QTH is one end of any path).

Response:
```
{
  "qth": "JO32",
  "minutes": 15,
  "now": 1734567890,
  "from_here": false,
  "bands": ["20m", "10m"],
  "band_order": ["160m", "80m", "60m", "40m", "30m", "20m", "17m", "15m",
                 "12m", "10m", "6m", "4m", "2m"],
  "regions": ["EU", "NA", "SA", "AF", "AS", "JA", "OC", "VK", "KH6", "CAR", "AN"],
  "region_names": {"EU": "Europe", "NA": "North America", ...},
  "cells": [
    {
      "band": "20m",
      "region": "CAR",
      "ssb_open": true,
      "cw_open": true,
      "rising": false,
      "atypical": {
        "z_score": 3.2,
        "confidence": 0.71,
        "flavor": "atypical-both",
        "ft8_cross_ref": "available"
      },
      "from_here": false,
      "sources": ["wspr"],
      "spot_count": 42
    }
  ]
}
```

- `bands` lists only the bands with live spots in the window;
  `band_order` is the full canonical 13-band list (160m…2m) so clients can
  render the full matrix canvas.
- `regions` always lists all 11 region codes; `region_names` maps them to
  display names.
- `ssb_open` / `cw_open`: the best path in the cell has enough budget for a
  100W SSB (+10 dB) / CW (`cw_min_db`, default -5 dB floor) signal:
  `effective_snr = wspr_snr + (50 dBm − tx_power_dbm)`. Cells whose spots
  carry no TX power exist but never flag SSB/CW open.
- `rising`: second-half vs first-half spot counts of the window; ratio ≥ 1.5
  (or spots only in the second half).
- `atypical` is present only when the live rate (extrapolated to the
  30-min slot) z-scores at least `surge_threshold` above the WSPR
  climatology mean for the same (band, region, slot), with ≥ 3 sample days
  and nonzero stddev. `confidence` scales 0.3→1.0 with climatology depth.
  `flavor` cross-references the FT8 climatology
  (`dx_region_baseline_daily`): `atypical-both` (FT8 also hot),
  `atypical-wspr-silent-ft8` (FT8 quiet), `atypical-wspr-only` otherwise;
  `ft8_cross_ref` notes whether that comparison was `available`.
- Counters are surfaced in `/api/stats` under `prop_intel.requests`,
  `prop_intel.errors`, `prop_intel.surges_detected`.

### `GET /api/prop_intel/summary`: compact widget payload (v1, frozen)

> **Deprecated** together with v1, see `/api/prop_intel/v2` below. Frozen for
> horstapp's iOS/Android widgets.

Same engine and query parameters as `/api/prop_intel`, reduced to the
precomputed glance used by the mobile app's iOS/Android home-screen widgets
(the widget extension fetches this directly when the data shared by the
app is stale). The response is cached for 60s (single entry, keyed on the
raw query) and served with `Cache-Control: max-age=60`.

Response:
```
{
  "now": 1734567890,
  "qth": "JO32",
  "minutes": 15,
  "from_here": false,
  "headline": "20m atypical surge to Caribbean (z=3.2)",
  "headline_kind": "atypical",
  "top_bands": [
    {"band": "20m", "regions": ["EU", "NA"], "ssb": true, "cw": true,
     "rising": false, "spots": 37}
  ],
  "grid": [{"b": "20m", "r": "NA", "i": 0.62, "f": 7}]
}
```

- `headline` / `headline_kind`: the single most newsworthy cell. Atypical
  (highest confidence, ties on z-score) beats rising (open paths
  preferred) beats a quiet band count. `headline_kind` is `atypical`,
  `rising`, or `quiet`.
- `top_bands`: up to 4 bands, busiest first, with rolled-up mode/rising
  flags and the live regions busiest-first.
- `grid`: one entry per live cell; `i` is the spot count relative to the
  busiest cell (0–1, 2 decimals; the chip-ramp input), `f` is a flag
  bitmask: ssb=1, cw=2, rising=4, atypical=8, from_here=16.

**Additive optional fields.** The payload is frozen except for additive
optional fields. `almanac` (object, optional) is a "usually open now / next"
glance from the QTH Almanac for the requesting QTH.
- **Source:** it is served only from the warm Almanac cache. The request path
  never queries Postgres.
- **When it is omitted:**
  - Postgres or the Almanac is unavailable.
  - The area's cache is cold. Areas in `-almanac-wspr-backfill-areas` are
    pre-warmed after every fold run.
  - The `qth` is a callsign whose area has not yet been resolved by an
    earlier `/api/almanac` request.
  - The area is data-poor: no lane has any slot with `m >= m_min` (all
    lanes "not enough data", or no lanes). Such an area is never reported
    as closed.
- **Client handling:** treat a missing field as "no data". When the field is
  absent, the body is byte-identical to the pre-Almanac payload.
- **Fields:**
  - `grid4`: the Almanac centre.
  - `approximate`: true when a callsign resolved only to its DXCC centroid.
  - `text`: one line, no emojis, e.g.
    `Now usually: 20m NA, 17m AS. Next: 40m OC ~21:00`. "Now usually" leaves
    out paths that are not open now: fewer than 2 PSKReporter reports in the
    last 30 minutes in the 3×3 squares. When usual paths exist but none is open,
    the text starts with `Nothing usual open now`. This check reads memory only.
    When the feed is more than 10 minutes late or has too few arrivals, or the
    live history is not complete after a restart, no path is left out.
  - `entries`: the first ≤3 `/api/almanac` agenda windows, ongoing first and
    then by start time. Each entry has `band`, `region`, `start`/`end` (UTC
    `HH:MM`), `status` (`ongoing`|`upcoming`), `starts_in_min`, `n`/`m` (the
    peak slot opened on n of m active days) and `open_today`. The check of
    `text` does not change them, so an entry can name a path that is not open.

```
"almanac": {
  "grid4": "JO32", "approximate": false,
  "text": "Now usually: 20m NA. Next: 40m OC ~21:00",
  "entries": [
    {"band":"20m","region":"NA","start":"13:00","end":"18:00","status":"ongoing","starts_in_min":0,"n":22,"m":28,"open_today":true}
  ]
}
```

### `GET /api/prop_intel/v2`: unified multi-source propagation nowcast

The consolidated successor of v1: a per-(band × region) nowcast across all
the ingest sources, with per-source evidence plus a combined rollup. The web
panel (wspr-matrix.js) is the primary consumer; horstapp migrates here when
it adopts multi-source rendering. See `prop_intel_v2.go`,
`prop_intel_sources.go` (per-source profiles), and `prop_baseline.go`
(unified climatology, `prop_region_baseline_daily`).

Params: v1's (`qth` required, `surroundings`, `minutes`, `surge_threshold`,
`from_here`) plus:

- `ssb_min_db` / `cw_min_db`: global Min SNR overrides (the UI's Min SNR
  control, sent by the web panel). When present they replace the per-source
  profile floors for the SNR-floored sources (`pskr`, `rbn` CW) with the
  given values, clamped ssb −10..30 / cw −40..20. Absent (and for `wspr`'s
  budget model) the profile floors apply.

- `rings`: see Conventions. The area is then the block of squares around the
  QTH and the response carries `area`. Without `from_here`, `atypical` is
  omitted while the area is widened (the global climatology is not scaled to a
  wider block, so its larger live counts would read as surges).

- `from_here=true` switches to the **from-here view** (`prop_intel_fromhere.go`).
  Only spots with an end in the area are counted: each such end adds one
  count to the cell of the other end's region (a spot with both ends in the
  area counts once per end, once if both share a square). This mirrors how
  `dx_region_baseline_daily` keys spots, so counts, open flags and `rising`
  describe paths from the operator's area, not the whole mesh. Without
  `from_here`, cells carry mesh counts: every spot lands in the cell of its
  receiver's region and `from_here` only flags cells touched by the area.
  With PSKReporter selected and a locator QTH (area up to 7×7 squares), cells
  also carry the area's normal (see `expected` below), and `atypical` is the
  z-score of the live PSKReporter count against it (at least 5 reports);
  other sources have no from-here climatology, so they carry no `atypical`.
  The normal is read from Postgres per area, slot set and day, cached, and a
  request waits at most 1.2 s for it (a slower read fills the cache for the
  next poll; until then cells have no `expected`).

- From-here detail, each opt-in (`prop_intel_fromhere_detail.go`; the web
  panel sends all three, the default payload is unchanged). All need
  PSKReporter selected:
  - `silent=1` adds **silent cells**: band × far-end regions with no live
    from-here spots whose `expected` is at least 5 ("usually open at this
    hour, nothing now"). They carry `"silent": true`, `spot_count` 0,
    `expected`, `expected_spots` 0 and empty `sources` / `active_sources`.
  - `normal_day=1` adds `normal_day` to every from-here cell: 48 numbers, the
    mean count behind `expected` per 30-minute UTC slot from 00:00 (per slot,
    not per window), over the same reference days with ingest in that slot.
    Read once per area and UTC day (a few seconds warm on prod, up to ~20 s
    cold, 60 s timeout) in the background; a request waits 0.3 s after the
    window normal, so the first poll of the day may come without it.
  - `trend=1` adds `trend` to every from-here cell: the spots behind
    `expected_spots` in 12 five-minute bins ending at the wall clock, oldest
    first, and `trend_bin_minutes: 5` and `trend_now` (the end of the bins) to
    the envelope. Envelope `now` is where the PSKReporter window ends. It is
    the wall clock while the feed is on time, and `feed_lag_seconds` earlier
    while it runs late (see Late PSKReporter feed). The trend does not move
    with it, so its last bins are then empty: they show the delay.

- `reasons=1` (only with `from_here=true`) adds `cell_reasons` to the envelope:
  a list of `{"band", "region", "reason"}` for cells without a report
  (`cell_reasons.go`). An empty cell that is not in the list has no proof for
  either reason.
  - `closed`: at least 5 stations are active near the operator and at least 5 in
    the region in the last 30 minutes. No report of any source connects the 7×7
    squares around the operator with the region in the last 60 minutes, and at
    least 45 of these minutes are complete. The usual value is below 1 report in
    this and in the next half hour. A silent cell never gets `closed`.
  - `nobody`: at least 5 stations are active near the operator and none in the
    region. Stations in the operator's own area do not count for the region.
  - The rule reads the reports of all sources, also of those that `sources`
    leaves out. A station is active when it sends or reports.
  - The key is absent when the server cannot judge: the feed delay is above 10
    minutes or not measured, the feed brings less than 60% of its usual total,
    the last 30 minutes have a gap, the usual total is not known, or not read
    yet (the answer does not wait for it, a later poll has it), the area is
    wider than 7×7 squares, or the square of a callsign is not known. An empty
    list means that the server judged and found no reason.

- `sources`: source selection, CSV or repeated (`?sources=wspr,pskr` or
  `?sources=wspr&sources=rbn`). Public names: `wspr` (WSPR beacons),
  `pskr` (PSKReporter FT8/FT4), `rbn` (RBN CW/RTTY skimmers). Unknown names (including the removed
  `dxcluster`) are dropped; absent/empty selects all three.

Response: v1's envelope plus `sources_requested`; `cells[]` per (band ×
region):
```
{
  "band": "20m", "region": "NA", "from_here": true, "spot_count": 42,
  "open": true, "ssb_open": true, "cw_open": true, "rising": false,
  "atypical": {"z_score": 3.2, "confidence": 0.71},
  "active_sources": ["wspr", "pskr"],
  "open_agreement": 1.0,
  "atypical_agreement": 0.5,        // omitted when no source is atypical
  "sources": [
    {"source": "wspr", "spot_count": 30, "open": true,
     "ssb_open": true, "cw_open": true, "open_basis": "budget",
     "rising": false, "atypical": {...}, "sample_days": 12},
    {"source": "pskr", "spot_count": 12, "open": true,
     "ssb_open": true, "cw_open": true, "open_basis": "snr_floor",
     "unknown_power": true, "rising": false, "sample_days": 9}
  ]
}
```

- Each source entry also carries `best_snr_db` (the value the floors were
  tested against: the strongest report SNR for `snr_floor`, the strongest
  100 W budget SNR for `budget`) and `ssb_floor_db` / `cw_floor_db` (the
  floors applied, after any `ssb_min_db` / `cw_min_db` override; absent where
  the source cannot prove that mode).
- Per-source open semantics are honest about the mechanism (`open_basis`):
  - `wspr`: unchanged v1 budget model (`budget`).
  - `pskr`: report-SNR floors: digital ≥ −24 dB, CW ≥ −18, SSB ≥ 0 (the same bar as the per-band `ssb_viable_share`). TX
    power is unknown, so these are estimates (`unknown_power: true`).
  - `rbn`: CW skimmer only, CW open ≥ +8 dB. `ssb_open` is absent (nil),
    not false, because a CW skimmer cannot prove SSB.
  - `ssb_min_db`/`cw_min_db` override these floors when the global Min SNR
    control is set (see params).
- `atypical` per source z-scores the live rate against that source's
  climatology (≥ 3 sample days, nonzero stddev, same cold-start confidence
  discount as v1). The rollup cell carries the highest-confidence atypical;
  `atypical_agreement` is the fraction of active sources that surged
  (replaces v1's FT8 flavor cross-reference).
- `expected` / `expected_spots` (from-here view only, optional): the mean
  PSKReporter FT8/FT4 count for this band and far-end region
  over the same clock window on the last 28 complete UTC days with
  PSKReporter ingest (≥ 3 such days), from `dx_region_baseline_daily` summed
  over the area's squares; and the live count of those same spots. Their
  ratio is the cell against its own normal. `expected` is 0 for a path the
  reference days never saw.
- `silent`, `normal_day`, `trend` (from-here view, on request): see the
  from-here detail params above.
- `open_agreement` is vacuously 1.0 with a single active source, so render
  the `active_sources` count, not the fraction.

### `GET /api/almanac`: QTH propagation Almanac (30-day "opened N of M days")

For the operator's area: per band, far-end region and 30-min UTC slot, on how
many of the last 30 complete UTC days the slot was open (`n`) out of the days
it could be observed (`m`), plus an agenda of openings that are usual now or
in the next 12 h. Source: PSKReporter FT8/FT4 spots with
locators (the region baseline); the WSPR backfill layer never enters this
view. Days ≤ the fold watermark come from the seasonal record, later days
from `dx_region_baseline_daily`, in one read-only REPEATABLE READ
transaction (each day counted once).

Params: `qth` (or `callsign` / `locator`, see Conventions). A 6/8-char
locator is truncated to its grid4; a callsign resolves to the DXCC centroid (`area.approximate: true`). Optional `min_snr` (integer
dB, −40…+30): an SNR floor, snapped to the nearest of the 5 dB tiers
−20/−15/−10/−5/0 dB (a tie goes to the higher tier); absent = any SNR
(exactly the behaviour without the parameter). The web UI sends the Min SNR
slider value of the active CW/SSB mode.

Status: `400` missing or invalid qth, or `min_snr` not an integer in
−40…+30 · `404` callsign that cannot be located ·
`503` no Postgres, read over the 10 s budget, or a failed read in the last
30 s (negative cache; `Retry-After: 30`).

Caching (keyed by the centre grid4 plus the applied SNR tier, not the raw
`min_snr`; LRU of 256): the typical part (lanes, radius) is kept 6 h, or
until the fold watermark changes or the UTC day rolls; the today overlay
(`open_today`) is re-read after 120 s. The facts of now are shared for 20 s
per square and SNR tier. Served with `Cache-Control: max-age=60`, or with
`no-store` while `facts.status` is `pending`: ask again after about 3 seconds.

Response:
```
{
  "qth": "JO32AB",
  "area": {"grid4": "JO32", "source": "locator", "approximate": false,
           "radius": 1, "squares": ["JN41", "JN42", "…"]},
  "window": {"start_day": "2026-09-15", "end_day": "2026-10-14", "days": 30,
             "start_day_index": 20711, "end_day_index": 20740},
  "slot_minutes": 30, "m_min": 10, "k": 2, "usually_share": 0.5,
  "watermark_day": 20738, "now_slot": 25,
  "generated_at": 1792067400, "today_as_of": 1792067400,
  "min_snr": -12, "snr_tier": -10,
  "snr_available": true, "snr_since": "2026-09-29",
  "lanes": [
    {"band": "20m", "region": "NA", "n": [0, 0, …48], "m": [30, 30, …48],
     "open_today": false, "share": [null, 0.64, …48]}
  ],
  "agenda": [
    {"band": "20m", "region": "NA", "start_slot": 26, "len_slots": 10,
     "start": "13:00", "end": "18:00", "crosses_midnight": false,
     "all_day": false, "status": "upcoming", "starts_in_min": 30,
     "peak_slot": 27, "peak_n": 24, "peak_m": 30, "open_today": false,
     "peak_share": 0.64,
     "today": {"state": "not_open", "band_factor": 0.3, "days_on_time": 1,
               "reason": "band_not_tested"}}
  ],
  "facts": {"status": "ok", "as_of": 1792067400, "feed_lag_seconds": 0}
}
```

- Slot `s` covers `s*30 … s*30+30` minutes after 00:00 UTC. All times UTC.
- `m[s]`: window days on which slot `s` was *alive* (ingest total > 0 and
  ≥ 10% of that slot's 30-day median; lost days never count) and the area was
  *active* on the band (≥ 1 spot to any region, its own included, in slot `s`
  or `s+1`). A quiet night therefore reads unknown, not closed. `m` is a
  band-level quantity, repeated in every region lane of the band.
- `n[s]`: of those days, how many had ≥ `k` spots on the band to the region in
  slot `s`, summed across the area's squares. Days without spots count as
  closed (never skipped).
- A cell with `m[s] < m_min` is "not enough data", which is distinct from closed.
- `area.radius`: rings around the centre square the area was widened to
  (0–2): the smallest radius at which more than half of the in-scope bands
  (160–10 m) have at least 8 known slots (4 h), a slot being known when it has
  `m_min` alive, area-active days, exactly the condition under which a lane
  shows it instead of "not enough data". (Counting days with any spot at any
  time of day let a sparse square pass while its lanes stayed unknown.)
  `squares` lists them.
- Lanes: every region for each band with at least one observed slot; bands
  never active in the area are omitted.
- `agenda`: windows of slots with `n/m ≥ usually_share` (known cells only),
  single-slot gaps bridged, crossing midnight allowed. Listed when `ongoing`
  (contains now) or `upcoming` within 12 h (`starts_in_min`); ongoing first,
  then by start. `end` is exclusive. `peak_*` is the window's best slot.
- `open_today`: the current or previous slot today already reached `k`
  within the same squares (from the unfolded daily tail).
- `watermark_day`: fold watermark (UTC day index) the lanes were read at;
  `-1` when the fold has never run.
- SNR floor (`min_snr` given; KTD13 of the Almanac plan): `min_snr` echoes
  the request, `snr_tier` is the applied tier floor (both `null` without a
  floor). A day is open in a slot when ≥ `k` of its spots reached the floor
  (spots with a real SNR only: PSKReporter; rows from the removed DX-cluster
  ingest have none, so a cluster-only cell is not open). Days before `snr_since` have no SNR data
  and are left out of both `n` and `m` (unknown, never closed); `m` still
  uses the all-spot alive/active rules otherwise. `share[s]` is the pooled
  share of spots ≥ the floor among the SNR-carrying spots over the slot's
  `m` days (`null` when there were none); absent without a floor.
  `agenda[].peak_share` is that share at the peak slot. The agenda and
  `open_today` apply the floor too.
- `snr_available` / `snr_since`: SNR data is being collected (the SNR
  columns exist) and the first UTC day it covers (the day after the deploy
  that added them). `snr_available: false` → every floor reads unknown.
- Preliminary floor views: with a floor, `snr_days` is the number of window
  days carrying SNR data (on/after `snr_since`, not lost, ingest-alive in at
  least one slot) and `m_min` is the
  effective `min(10, max(2, snr_days))` that the lanes and the agenda were
  judged against. While that is below 10, `preliminary: true` (omitted
  otherwise). `snr_days` is absent without a floor. The widening radius is
  always chosen on the all-SNR activity at the full `m_min` of 10.
- The widget summary (`/api/prop_intel/summary` `almanac`) always uses any
  SNR.

#### Facts and judgments of today

Each `agenda` entry has an object `today` when `facts.status` is `ok`. It says
what is true for this opening now. All counts in it come from the 3×3 squares
around the operator, also when `area.radius` is 0. The times and the "N of M
days" of the entry still come from the squares of the list. The facts never
change which entries are listed or their order.

`facts.status`:

| Status | Meaning |
|---|---|
| `ok` | the entries have `today` |
| `pending` | the 14-day history is still being read |
| `feed_late` | the PSKReporter feed is more than 10 minutes late |
| `feed_low` | the world total is below 60% of its usual value |
| `history` | the history cannot be read |
| `short_history` | fewer than 10 usable days of history |
| `restart` | the server started a short time ago, and the last 30 minutes are not complete |

`facts.as_of` is the end of the 30-minute live window. When the feed is 2 to 10
minutes late (`facts.feed_lag_seconds`), the window ends earlier by that time.

Fields of `today`:

| Field | Meaning |
|---|---|
| `state` | `open`: at least `k` reports in the last 30 minutes. `open_earlier`: closed now, but open in a half hour since the usual start (for an all-day entry: in the last 24 hours). `not_open`: neither. An `upcoming` entry has only `open` or `not_open`. Absent when the path is closed now, was not seen open since the start, and the feed was down in one of these half hours |
| `band_factor` | reports on the band now, divided by the median of the same 30 minutes on the last 14 days, over all regions except the operator's own: `(live + 3) / (median + 3)`. Absent when the median is below 10 |
| `days_on_time` | `upcoming` only: on how many of the last 5 days the path was open in the first usual hour ("on time"). Absent when the feed was down on one of them |
| `days_ended_early` | `ongoing` only: on how many of the last 5 days the path was not open in the last usual hour ("early end"). Absent when the feed was down on one of them, and for an all-day entry |
| `path_weak` | open `ongoing` path only: true when `(live + 1) / (median + 1)` of the path is at most 0.67. Absent without a history of this path |
| `judgment` | `likely`, `doubtful` or `may_end_early`. Absent when there is none |
| `reason` | why there is no judgment. Absent when there is one |

With `min_snr`, only `state` uses the reports at or above the floor. The judgment
and its signs (`days_on_time`, `days_ended_early`, `band_factor`, `path_weak`)
always count all reports, because the rules were tested only that way. So `likely`
says that the path opens, not that signals reach the floor. A client must show
this: the web app adds "(any signal)". The usual times in the entry still follow
the floor, and the test did not cover those times. `may_end_early` also needs a
path that is open at the floor.

Judgments (a band is weak when its factor is at most 0.67):

- `doubtful`: the opening starts in at most 2 hours, came on time on at most 2
  of the last 5 days, is not open now, and its band is weak or has no factor.
- `likely`: the opening starts in at most 2 hours, came on time on all of the
  last 5 days, and its band is not weak or has no factor.
- `may_end_early`: the path is open and weak, usually ends in more than 1 and at
  most 2 hours, and ended early on at least 3 of the last 5 days.

A band gets only the judgments that passed a test on saved days: `likely` on
20m, 17m, 15m, 12m and 10m, `doubtful` on 12m and 10m, and `may_end_early` on
17m, 12m and 10m.

`reason` is the first one of these that applies:

| Reason | Meaning |
|---|---|
| `approximate_place` | the place is only the center of a country |
| `own_region` | the path stays in the operator's own region |
| `region_not_tested` | the test did not cover this region (KH6) |
| `all_day` | the path is usually open all day |
| `band_not_tested` | no passed test for this judgment on this band |
| `not_near` | the start or the end is too far away, or the end is too near |
| `not_open` | an ongoing opening is not open now |
| `days_missing` | the feed was down on one of the last 5 days |
| `already_open` | few days on time, but the path is open now (with `min_snr`: at any signal) |
| `signs_disagree` | the last days and the present point in opposite directions |
| `no_clear_sign` | the signs do not say enough |

### `GET /api/almanac/season`: Almanac seasonal drill-down (month × hour)

For one band and far-end region of the operator's area: one row per calendar
month (Jan–Dec) with 48 half-hour UTC slots of `n` (open days) and `m`
(observed days), taken from the seasonal record. Each month shows the most
recent year with at least `m_min` (8) active days: the PSKReporter/cluster
layer (`pskr`) first, else the backfilled WSPR layer (`wspr`). It is labelled
with its year and layer; months with neither read `not_collected`.
The WSPR layer is read only when every square at the chosen radius lies
within the r=2 ring of some `-almanac-wspr-backfill-areas` centre (the
rings the backfill writes); for any other centre WSPR months are absent.
The watermark, the PSKR seasonal rows (days ≤ watermark), the PSKR daily
tail (later days, through yesterday) and the WSPR rows are read in one
read-only REPEATABLE READ transaction, so the current month joins folded and
unfolded days without counting any day twice. Lookback: the current month
and the 59 before it.

Params: `qth` (as `/api/almanac`), `band` (`160m`…`10m`, case-insensitive),
`region` (one of the 11 region codes, case-insensitive), optional `min_snr`
(as `/api/almanac`).

Status: `400` missing or invalid qth, band, region or `min_snr` · `404` callsign that
cannot be located · `503` no Postgres, read over the 10 s budget, or a
failed read in the last 30 s (`Retry-After: 30`).

Radius: the same as the landing view. The server takes `area.radius` from the
`/api/almanac` result for the same centre grid4 (computing it first when not
cached) and reads the squares within that radius, so lanes and drill-down
always describe the same area.

Caching (keyed by centre grid4 + SNR tier + band + region, LRU of 256): 6 h, or until
the fold watermark changes, the UTC day rolls or the landing radius changes.
Served with `Cache-Control: max-age=60`.

Response:
```
{
  "qth": "JO32",
  "area": {"grid4": "JO32", "source": "locator", "approximate": false,
           "radius": 1, "squares": ["JO32", "…"]},
  "band": "20m", "region": "OC",
  "slot_minutes": 30, "m_min": 8, "k": {"pskr": 2, "wspr": 1},
  "through_day": "2026-10-14", "watermark_day": 20738,
  "months": [
    {"month": 1, "name": "Jan", "status": "not_collected", "year": null,
     "layer": null, "days": 0, "k": null, "n": null, "m": null},
    {"month": 10, "name": "Oct", "status": "ok", "year": 2026, "layer": "pskr",
     "days": 14, "k": 2, "n": [0, …48], "m": [14, …48]},
    {"month": 12, "name": "Dec", "status": "ok", "year": 2025, "layer": "wspr",
     "days": 31, "k": 1, "n": [0, …48], "m": [31, …48]}
  ]
}
```

- `months` always has 12 entries, index 0 = January.
- Per layer, the same rules as `/api/almanac`: `m[s]` counts days on which
  slot `s` was alive (that layer's own ingest total > 0 and ≥ 10% of the
  slot's median over the month; lost PSKR days never count) and the area was
  active on the band (≥ 1 spot to any region in `s` or `s+1`); `n[s]` counts
  those days with ≥ `k` spots to the region (k = 2 PSKR, 1 WSPR).
- `days`: the month's days with at least one alive, active slot (the
  `m_min` test). Individual slots with `m[s] < m_min` are "not enough data".
- `through_day`: the last day included (yesterday; today is partial).
- SNR floor: the response carries `min_snr`, `snr_tier`, `snr_available`,
  `snr_since` as `/api/almanac`, and each `ok` month a `share[48]`. With a
  floor only the `pskr` layer is used (no WSPR fallback) and days before
  `snr_since` are left out, so earlier months read `not_collected`.
  With a floor each `ok` month also carries `snr_days` (its days on/after
  `snr_since`, not lost, ingest-alive in at least one slot) and its own effective `m_min` =
  `min(8, max(2, snr_days))`, plus `preliminary: true` when that is below 8;
  the top-level `preliminary: true` flags that some month is preliminary.
  With a floor, WSPR months are left out (no comparable SNR); the top-level
  `wspr_hidden: true` (omitted when false) says a WSPR backfill covers this area
  but the floor hides it, and the UI shows a note.
  The top-level `m_min` stays 8.

### `GET /api/home_compare`: normal day of two places

Returns the normal day of the current place and of home, for the "vs Home" view of the Conditions dock. The normal day is the mean number of PSKReporter FT8/FT4 reports per 30-minute UTC slot over the last 28 complete UTC days. The source is the same as for `normal_day` of `/api/prop_intel/v2`. In contrast to that endpoint, the response also contains the paths that are quiet now.

Query parameters:

- `qth` (required): the current place, a Maidenhead locator or a callsign.
- `home` (required): the home place, a Maidenhead locator or a callsign.

Both areas always have 5x5 squares (radius 2) around the resolved square. The block continues across the 180° meridian. Only within two squares of a pole does it have fewer rows. The server does not compare the two places. The browser does that in `static/home-compare.js`.

```json
{"pending":false,"day":"2026-12-25","normal_days":28,"slot_minutes":30,
 "here":{"qth":"JM19","grid4":"JM19","approximate":false,"radius":2,"squares":25,
         "lat":39.5,"lng":3,"width_km":860,"height_km":560},
 "home":{"qth":"JO32","grid4":"JO32","approximate":false,"radius":2,"squares":25,
         "lat":52.5,"lng":7,"width_km":680,"height_km":560},
 "covered_days":[28,28],
 "paths":[{"band":"20m","region":"NA","here":[12.1,9.4],"home":[3.2,1.1]}]}
```

- The arrays are shortened here. `covered_days`, `here` and `home` in `paths` always have 48 values, and the first value is the slot from 00:00 UTC.
- `paths` contains the ten bands from 160m to 10m. A path without reports at both places is absent. A path without reports at one place has zeros there.
- `covered_days` is the number of reference days with ingest per slot. A slot with 0 covered days has zeros in all curves, and these zeros do not mean silence.
- `approximate` is true if a callsign was located only by its country.
- `day` is the UTC day of the request. The reference period ends on the day before.

If the first query for an area takes longer than 2 seconds, the response is `{"pending":true, ...}` without `covered_days` and `paths`. It has the header `Cache-Control: no-store`. Send the same request again after 3 seconds. A complete response has `Cache-Control: max-age=60`.

Errors are JSON: `{"error":"...","place":"home","reason":"not_found"}`. `place` is `qth` or `home`.

| Status | `reason` | Meaning |
|---|---|---|
| 400 | `invalid` | The place is missing or malformed. |
| 400 | `same_place` | Both places are in the same square. `place` is absent. |
| 404 | `not_found` | Nobody can locate the callsign. |
| 503 | absent | The server has no Postgres, or the query failed. After a failed query, `Retry-After` is 60. |

### `GET /api/places`: cities by name

Finds a city, so that an operator who does not know the locator of a place can
enter its name. The other endpoints accept only a locator or a callsign, so the
client sends them the `locator` from this answer.

- **`q`**: 2 to 60 characters. Accents, upper case and punctuation have no
  effect on what matches. Other spellings in Latin script also match (`Köln`,
  `koln`, `Cologne`), and `St.` matches `Saint` and `Sankt`. A comma and a
  country code limit the answer to that country (`Victoria, SC`). A text outside these limits gives an empty list, not an error.

```json
{"places":[{"name":"Palma","country":"ES","locator":"JM19"}]}
```

The list has at most 8 places. If the text has accents, a name with the same
accents comes first (`Artà` before `Árta`). A few well-known names come first
too (`Cologne` gives `Köln`, not Cologne in Italy). After that, a full name comes before the beginning of a name,
the name of the city before its other spellings, and a match in a later word
comes last. Inside each of these groups, the larger city comes first.
`country` is the ISO code with two letters. `Cache-Control` allows one day.

The data is a shortened copy of GeoNames `cities5000` (places above about 5000
people, CC BY 4.0). It is part of the binary.

### `GET /api/call_square`: the square of a callsign

Gives the grid square from which a station was last reported. The page uses it to write
a square, and not the callsign, into its address.

- **`call`** (required): the callsign, 3 to 15 characters, upper or lower case. It
  needs at least one letter and one digit. Other values give `400`.

```json
{"call":"XX1AAA","square":"JO32"}
```

`square` always has four characters. It is empty (with status 200) if no report
of the last 7 days that this server received gave a locator for exactly this call. The
answer never comes from QRZ or from the centre of the country, and `XX1AAA/P` does
not get the square of `XX1AAA`. The server collects the squares every 30 seconds
from PSKReporter and WSPR reports, also without `-rbn-enable`. After a restart it knows
only the squares from the saved reports of the last hour. `Cache-Control` is `no-store`.

### `GET /api/square_details`: one grid square's reports

Params: `locator` (required, valid Maidenhead or 400), plus the same context
filters as `/api/stream` (`qth`, `surroundings`, `minutes` default 15 max 60,
SNR modes/floors, `selected_band`, `enabled_bands`), and `rings` (see
Conventions; pass what the stream uses, so the counts match the map).

Response: `{locator, count, min_snr, max_snr, avg_snr, best_band,
band_counts{band:n}, top_reports[{sender, receiver, band, snr}]}`. `top_reports` holds the top 10
by SNR, deduped per sender|receiver|band.

### `GET /api/area_heard`: stations heard by receivers in an area

Read-only, public (CORS `*`). Lists the stations that PSKReporter receivers in
the area heard in the window. The 75auto band survey polls it every 5 minutes
with `qth=<grid4>&surroundings=true&minutes=15&modes=FT8,FT4`.

Params: `qth` (QTH resolution as above, but it must be a Maidenhead locator;
missing, a callsign, or not a locator → `400`), `surroundings` (`true` = the
3×3 block), `minutes` (default 15, max 60), `modes` (comma-separated, default
`FT8,FT4`, case-insensitive), `min_receivers` (default 1; rows with fewer
receivers are dropped, and `count` counts only the rows that remain; a value
that is not a whole number above 1 means 1).

Only PSKReporter reports count (no RBN, no WSPR). A report counts when its
receiver locator lies in one of the area squares and its mode is in `modes`.
Reports without a sender call are skipped.

Response:

```json
{"generated_at":1764180000,"qth":"JO62","squares":["JO51","JO52","JO53","JO61","JO62","JO63","JO71","JO72","JO73"],
 "window_minutes":15,"count":1,
 "stations":[{"call":"K1ABC","band":"20m","mode":"FT8","grid":"FN42","receivers":2}]}
```

- One row per sender call, band, and mode, however many receivers heard it.
- `grid` is the sender locator as reported; when a sender reported several
  locators in the window, it is the one of the latest report (empty when no
  report carried one).
- `receivers` is the number of different receiver calls in the area squares
  that reported this sender call on this band in this mode in the window.
  Receiver calls are compared in upper case. Reports without a receiver call
  do not add to it, so a row can show `0`. Repeated reports by the same
  receiver count once. A client that reads a row without `receivers` talks to
  an older server and must keep the row.
- Rows are sorted by band (as a string), then call, then mode.

### `GET /api/heard_squares`: reports per far-end square and band

Read-only, public (CORS `*`). Counts the PSKReporter reports of an area per
far-end grid square and band. It has the data of the map styles Grid and Active
area without the single reports, for a client that draws its own map (logotter
polls it once a minute).

Params: `qth` (QTH resolution as above, but it must be a Maidenhead locator,
else `400`), and with the meaning and defaults of `/api/stream`:
`surroundings`, `rings`, `minutes` (default 15, max 60), `enabled_bands`,
`min_snr_mode`, `ssb_min_db`, `cw_min_db`. RBN and WSPR reports never count,
because they use other SNR scales. A late PSKReporter feed moves the window
back.

`active=1` adds the object `activity`. It says where stations were able to make a
report: the stations that PSKReporter reports name in the newest 30 minutes, as
sender or as receiver.

| Field | Meaning |
|---|---|
| `known` | false while the feed is late or reports of the 30 minutes are missing. `near` and `blocks` are then empty |
| `near` | stations in the area per band, `{"20m": 14}` |
| `blocks` | stations per 6×6 block and band, `{"FN00": {"20m": 31}}`. The key is the anchor square of the block |

`enabled_bands` also limits `near` and `blocks`. `minutes` and the signal filter do
not change them.

Response (shortened):

```json
{"generated_at":1798556000,"qth":"JO31","now":1798556000,"feed_lag_seconds":0,"window_minutes":15,
 "area":{"centre":"JO31","base_radius":1,"radius":1,"widened":false},"reports":49982,
 "squares":[{"square":"FN42","score":9.5,"bands":[
   {"band":"20m","reports":38,"heard_us":29,"best_snr":11,"weight":12.41},
   {"band":"15m","reports":4,"heard_us":0,"best_snr":-3,"weight":2}]}]}
```

- The reports are those that `/api/stream` sends for the same parameters.
- `now` is the end of the window: `generated_at` minus `feed_lag_seconds`.
- `area` is present only with `rings`.
- `score` is the mean SNR of the strongest quarter of all counted reports of the
  square (`topQuartileMean` in `static/utils.js`).
- `bands` has the band with the most reports first.
- `heard_us` counts the reports from the square about a station in the area. The
  other reports come from the area about the square.
- `weight` is the sum of `sqrt(reports)` over the exact far-end locations in the
  square, the kernel weight of `static/active-area.js`.
- `squares` is sorted by square. It is `[]` without reports.
- The server keeps an answer for 10 seconds per set of parameters.

### `GET /api/chase_check`: is the DX area reachable from here now?

Read-only, public (CORS `*`). For DX cluster spots (a call on one band), the endpoint answers: is there evidence that the general area of the DX is reachable from the operator's general area now, and with what SNR? The evidence is live PSKReporter FT8/FT4 reports only. Reports of the DX station itself play no role. The MCP tool `chase_check` wraps this endpoint and adds a `summary` sentence.

Params:

- `qth` (required): the operator's Maidenhead locator or callsign. The home area is the live area of `rings=auto` (`live_area.go`), at least the 3x3 block around the square.
- `calls` (required): comma-separated entries `CALL:band` or `CALL:band:LOCATOR`, for example `3Y0K:20m,ZD7BG:15m:IH74`. The band is required. The locator is optional and wins over the lookup. The parameter can repeat. Empty entries are skipped and duplicates dropped. More than 50 entries, an entry without a call or band, an unknown band or a bad locator gives `400`.
- `minutes`: window, default 30, max 60. A late PSKReporter feed moves the window back (`feed_lag_seconds`).
- `ssb_min_db` / `cw_min_db`: own SSB and CW floors, as in `/api/prop_intel/v2`. Defaults are 0 dB and -18 dB. A value that is not a whole number gives `400`.

Response (shortened):

```json
{"qth":"JO32","home_area":{"centre":"JO32","base_radius":1,"radius":1,"widened":false},
 "generated_at":1797159716,"window_minutes":30,"feed_lag_seconds":0,"floors_db":{"cw":-18,"ssb":0},
 "stations":[{"call":"3Y0K","band":"20m",
   "dx":{"locator":"JD15","from":"dxcc","entity":"Bouvet","distance_km":12640,"bearing_deg":197},
   "confidence_pct":{"ft8":62,"cw":48,"ssb":9},
   "snr_db":{"median":-11,"best":-3},
   "evidence":{"paths":5,"reports":14,"dx_to_us":3,"us_to_dx":11,"nearest_km":1730,"median_km":2100,"newest_age_s":240,"stations_near_dx":7,"radius_km":2100,"thin":false}}]}
```

- `stations` has one entry per request entry, in request order.
- `dx.from` says how the DX was placed: `request`, `feed` or `qrz` (the callsign cache, `call_locators.go`) or `dxcc` (the cty.dat entity centre). When no source knows the call, `dx`, `confidence_pct`, `snr_db` and `evidence` are `null`.
- A path is a pair of grid squares: a home square with one end in the home area, and a far-end square in the DX area, on the band, in the window. Many stations in the same two squares are one path, because they sample the same propagation. `evidence.paths` counts these square pairs and `reports` counts all their reports. `dx_to_us` / `us_to_dx` split the reports by direction (the sender is near the DX, or in the home area). Both directions count for confidence and SNR.
- `nearest_km` and `median_km` are the distances of the far ends from the DX. `newest_age_s` is the age of the newest report. They are `null` without paths.
- `snr_db` is the median and the best of the best SNR of each path. It is `null` without paths.
- The DX area grows by rings of grid squares around the DX square, like `rings=auto` does for the home area. Ring 0 is the DX square. The endpoint adds one ring at a time and stops at the first ring where `E` (the sum of the path weights, see the confidence rule) reaches 3, a strength of 78 %. The radius never goes past one third of the distance from the home area to the DX and never past 2500 km. If that limit stops the growth before `E` reaches 3, the answer does not widen further and sets `evidence.thin` to `true`. `evidence.radius_km` is the radius that was used: the distance from the DX square centre to the farthest square centre of the last ring (`0` is the DX square alone). Paths, reports, distances and `stations_near_dx` count only what lies inside that radius.
- `evidence.stations_near_dx` counts the stations inside the radius that was used that appear in any report on the band in the window, to any place. `0` means no data from that region. A high number with `paths` 0 means the region is active, but not with the home area.
- `confidence_pct` gives 0 to 100 per mode. Without paths it is 0 everywhere: that means no evidence, not a closed path.

Confidence rule:

1. A path weighs `w_dist * w_age`. `w_dist` is 1 up to 300 km from the DX, halves for each further 500 km and is 0 beyond 2500 km (the DX area never grows that far). `w_age` is 1 for a report from now and falls in a line to 0.5 at the window start. A path counts once, with its newest report (for the age) and its best SNR.
2. With `E` the sum of the path weights, the evidence strength is `1 - exp(-E / 2)`: one near path gives 39 %, three give 78 %, six give 95 %.
3. The mode share is the weighted share of paths whose best SNR is at or above the floor of the mode. For `ft8` the share is 1, because a decode is the proof.
4. `confidence = round(100 * strength * share)`.

No feed carries phone signals, so the `ssb` figure is derived from FT8/FT4 SNR against the SSB floor. The endpoint scans one zero-copy view of the live history once for all entries. It reads no Postgres data.

### `GET /api/cw_heard`: who hears a CW station?

Read-only, public (CORS `*`). For each asked CW station, the endpoint says if an RBN receiver near the operator reports the station, or only receivers far away. The answer comes from the CW reports of the Reverse Beacon Network in the last 30 minutes, and it needs `-rbn-enable`. It includes the reports about a station whose own location is not known, which `/api/stream` does not show. RTTY reports do not count. logotter asks once a minute. There is no MCP tool for it.

Params:

- `qth` (required): the operator's Maidenhead locator with four or six characters. The distances start at the centre of this square. A callsign or another length gives `400`, because the centre of a country is too rough for an area of 500 km.
- `calls` (required): comma-separated entries `CALL:band`, for example `K1ABC:20m,DL1ABC:40m`. The parameter can repeat. The bands are those of the other endpoints and `70cm`. Empty entries are skipped and duplicates are dropped. More than 200 entries, an entry without a call or band, or an unknown band gives `400` with a text that names the problem.

A server without this endpoint answers `404`.

Response:

```json
{"version":1,"generated_at":1798600000,"qth":"JO32KL","window_minutes":30,"data_complete":true,
 "bands":[{"band":"20m","radius_km":500,"active_receivers":14},
          {"band":"10m","radius_km":1000,"active_receivers":2}],
 "stations":[
   {"call":"DL1ABC","band":"20m","audibility":"near","reason":"","heard_calls":["DL1ABC","DL1ABC/P"],"age_s":40,
    "near":{"receivers":3,"median_snr_db":14,"best_snr_db":22,"nearest_km":111}},
   {"call":"K1ABC","band":"20m","audibility":"far_only","reason":"","heard_calls":["K1ABC"],"age_s":95,"near":null},
   {"call":"W1AW","band":"10m","audibility":"unknown","reason":"too_few_receivers","heard_calls":["W1AW"],"age_s":310,"near":null},
   {"call":"ZD7BG","band":"20m","audibility":"unknown","reason":"no_report","heard_calls":[],"age_s":null,"near":null}]}
```

| Field | Meaning |
|---|---|
| `version` | rises when the meaning of a field changes |
| `generated_at` | Unix time of the answer |
| `qth` | the locator of the request in upper case |
| `window_minutes` | how long a report counts, always 30 |
| `data_complete` | `false` while a report of the last 30 minutes can be missing: in the first 30 minutes after a start of the server or after a loss of the RBN link, while the link is down, without `-rbn-enable`, and when the index was full |
| `bands` | one entry for each band of the request, in the order in which they first occur |
| `bands[].radius_km` | the size of the near area on this band: 500, 750 or 1000 |
| `bands[].active_receivers` | receiver stations in this area that are active on the band. Below 3, their silence says nothing |
| `stations` | one entry for each different entry of the request, in request order |
| `stations[].call`, `band` | the entry of the request, the call in upper case and the band in lower case |
| `stations[].audibility` | `near`, `far_only` or `unknown`, see below |
| `stations[].reason` | why the audibility is `unknown`, else `""` |
| `stations[].heard_calls` | the forms of the call that receivers reported, near or far. `[]` without a report |
| `stations[].age_s` | age of the newest near report in seconds. Without a near report it is the age of the newest report, and `null` without any report |
| `stations[].near` | what the receivers in the near area report. `null` without a near report |
| `near.receivers` | receiver stations in the area that reported the station |
| `near.median_snr_db`, `near.best_snr_db` | median and best signal strength in dB, over the best report of each of these stations. The RBN scale is not the FT8 scale |
| `near.nearest_km` | distance from the operator to the nearest of these stations |

Audibility:

- `near`: a receiver in the near area reported the station.
- `far_only`: the near area has at least three active receiver stations, none of them reported the station, and a receiver outside the area reported it. The data is complete.
- `unknown`: all other cases. The first reason that applies counts:
  1. `data_incomplete`: `data_complete` is `false`. A near report does not need complete data, so it still gives `near`.
  2. `no_report`: no receiver reported the station.
  3. `too_few_receivers`: only receivers outside the area reported the station, and fewer than three receiver stations are active within 1000 km.

Rules:

- The near area is the smallest of 500, 750 and 1000 km that has at least three active receiver stations on the band. Without such an area it is 1000 km.
- A receiver is active on a band when it is online and covers the band, also when it hears nothing there now. On a closed band, a station can thus be `far_only`.
- A receiver is online when the RBN status page says so, or when it reported on any band in the last 15 minutes. The server reads the page every 15 minutes. The online states of a page that is older than one hour do not count.
- A receiver covers a band when it reported a CW station there in the last four days. The server learns this from `dx_raw_spots` after a start, one hour of reports in each query, and then from the live reports. The band list of the status page is not used, because it names only the bands of the last reports.
- Receivers with several numbers behind one call (`ON6URE-1`, `ON6URE-2`) count as one station.
- A report of a receiver without a known location does not count.
- The reports of a call and of its forms with `/P`, `/M`, `/MM`, `/QRP` and `/A` count together. A form with a prefix (`DL/W1AW` for `W1AW`) counts only when these forms have no report.

The answer comes from an index in memory. It reads neither the live history nor Postgres.

### `POST /mcp`: Model Context Protocol endpoint (opt-in)

A read-only MCP server over streamable HTTP, in stateless mode with JSON responses. The endpoint exists only when the server runs with `-mcp-enable`. LLM clients (Claude Code, Claude Desktop) use it to ask about conditions in plain terms. The code is in `mcp.go` and `mcp_tools_*.go`.

Each tool calls the handlers on this page in-process, so the same QTH resolution, `rings=auto`, late-feed shift, caches and timeouts apply. The one exception is `who_heard`, which reads a zero-copy view of the live history. Every answer carries a one-line `summary` and compact data. Conditions answers also carry `feed_lag_seconds` and `area`.

Flags: `-mcp-enable` (default off), `-mcp-default-qth` (the locator or callsign that tools use when a call has no `qth`). At most 8 tool calls run at once, each with a 30 s limit.

| Tool | Compares | Built on |
|---|---|---|
| `band_conditions` | each band vs its own normal (activity, reach, trend), with the `meaning` of `vs_normal` when `station_bands` is there | `dx_conditions` |
| `path_conditions` | band x far-end region vs normal, open flags, silent paths | `prop_intel/v2` from-here, `silent=1` |
| `whats_unusual` | one ranked list: no_show, storm, storm_recovery, path_missing, surprise, dx_surge, path_surge, rising, band_busy, silent, band_quiet; plus the `no_show` answer, where `closed` has the name `beacons_fail_too` | `no_show`, `hot_bands`, `prop_intel/v2`, `dx_conditions` |
| `today_vs_typical` | usual openings now and in the next hours vs live, with the state and the judgment of today | `almanac`, `prop_intel/v2` |
| `band_timeline` | last hour (5-min bins) vs the 48-slot normal day | `prop_intel/v2` `normal_day=1&trend=1` |
| `seasonal_pattern` | usually-open UTC windows per month | `almanac/season` |
| `compare_areas` | 2 to 5 areas side by side, each vs its own normal | `dx_conditions` |
| `rank_bands` | bands for one mode: open regions + log2(vs_normal); with `mode=ssb`, 30m is left out (`excluded`) and 60m carries a licence note (`notes`) | `dx_conditions`, `prop_intel/v2` |
| `who_heard` | receivers of one callsign, with distance and region | live history |
| `area_heard` | stations heard by receivers in an area | `area_heard` |
| `square_details` | one grid square's reports | `square_details` |
| `feed_status` | feed lag, history size, Postgres flush health | `stats` |
| `geomagnetic_index` | Kp now with its level, the last 24 hours, the storm state; with `days` the highest and mean Kp per UTC day | `geomag` |
| `chase_check` | up to 50 DX spots (call + band): confidence per mode (FT8, CW, SSB), SNR and the evidence (paths, reports, direction, distance from the DX, stations near it, the radius used and whether the evidence is thin) from live PSKReporter reports between the operator's area and the DX area; no reports of the DX station itself | `chase_check` |

When `dx_conditions` has `station_bands`, `band_conditions` and `whats_unusual` follow it. Each row or band item then has a `meaning`. With `per_station`, `vs_normal` and `level` come from the reports per station. With `all_reports`, they stay as before, and `meaning_reason` says why. A weak band without a live report gets a row of its own. For `weak` and `too_few`, `vs_normal` is 0, because there is no ratio. `rank_bands` and `compare_areas` always compare all reports, and their summaries say so.

SSB/CW verdicts carry their derivation. `band_conditions` rows have `mode`, `ssb_share` and `cw_share`, and the rule is in the `horstreporter://reference/glossary` resource, not in each answer. `path_conditions` rows have `evidence` per source (`best_snr_db`, `ssb_floor_db`, `cw_floor_db`, `basis`, `unknown_power`), and the source floors are in the glossary. `path_conditions`, `rank_bands` and `chase_check` accept `ssb_min_db` / `cw_min_db` to replace the floors, like the web app's Min SNR control. `rank_bands` rows show `best_snr_db` against `floor_db`. No feed reports SSB or other phone signals, so these `ssb` flags are the only phone estimate. `who_heard` never lists a station on phone. Its description and its empty answer point to `path_conditions` for one path and to `chase_check` for DX spots.

`today_vs_typical` rows carry the facts of `/api/almanac` (see Facts and judgments of today): `state`, `days_on_time`, `days_ended_early`, `path_weak` and `judgment`. `band_vs_normal` is `today.band_factor`, because `vs_normal` means the path. `no_judgment_reason` is `today.reason`. `open_now` then follows `state`. The tool waits up to 8 seconds for the facts. Without usable facts these fields are absent, `open_now` comes from `prop_intel/v2`, and `warnings` gives the reason.

Resources: `horstreporter://reference/bands`, `horstreporter://reference/regions`, `horstreporter://reference/glossary`. Prompt: `should_i_get_on_the_air` (arguments `qth`, `mode`). Without Postgres, `today_vs_typical` and `seasonal_pattern` return a tool error, and the other tools answer with live data only.

To register the endpoint in Claude Code, run:

```bash
claude mcp add --transport http horstreporter http://localhost:8080/mcp
```

### `GET /api/stats`: server counters

No params. Active connections, hub history size/minutes/KB, session totals
and byte accounting, running stream wire counters (`stream_bytes_wire_total`
post-gzip bytes including open sessions, `stream_history_bytes_total`,
`stream_spots_sent_total`, `stream_frames_total` flushes,
`stream_resume_delta_total`, `stream_resume_full_total`; `wspr_duplicate_rows`
counts overlapping-poll rows dropped at ingest), DX baseline event counts, RBN / WSPR ingest
counters, the PSKReporter feed delay (`pskr_feed_lag_seconds`, the raw
estimate before any cap; `pskr_feed_lag_measured` false when fewer than 50
reports arrived in the last two minutes and the figure is the time since the
last data), plus a `prop_intel` block (`requests`, `errors`, `surges_detected`).
This is the de-facto health endpoint.

`rbn_live_forwarded` counts RBN spots sent to the live stream, and
`rbn_dropped_no_locator` counts the RBN spots that were persisted but not
forwarded because the skimmer or the DX locator was unknown. The RBN telnet
line names both stations by call only. The server finds the skimmer's grid in
RBN's published skimmer list, and either station's grid in a callsign cache
that PSKReporter / WSPR reports and QRZ.com lookups fill. The `rbn_locators`
block shows where the locators came from:

| Field | Meaning |
|---|---|
| `skimmer_list_size` / `skimmer_list_fetched_unix` | skimmers with a grid in the RBN status page (fetched every 15 min) and the time of the last good fetch (0 = never) |
| `skimmer_from_list` / `skimmer_from_cache` / `skimmer_missing` | spots whose skimmer locator came from the list, from the callsign cache, or stayed unknown |
| `dx_from_feed` / `dx_from_qrz` | spots whose DX locator came from a PSKReporter / WSPR report or from QRZ |
| `dx_no_grid` | spots whose DX call QRZ has no grid for (not asked again for 7 days) |
| `dx_missing` | spots whose DX call was not known yet; with QRZ on, the call is queued |
| `cache_feed_calls` / `cache_qrz_calls` / `cache_negative_calls` | callsign cache entries by source |
| `qrz_enabled` | QRZ credentials are configured (`QRZ_USERNAME` / `QRZ_PASSWORD`) |
| `qrz_auth_failed` | QRZ rejected the login; lookups stopped until a restart |
| `qrz_queue` / `qrz_dropped` | calls waiting for a lookup (at most 5,000), and calls dropped because the queue was full |
| `qrz_lookups` / `qrz_found` / `qrz_no_grid` / `qrz_errors` | lookups made (at most 2 a second), answers with a grid, answers without a grid or record, and failures |
| `qrz_loaded_from_db` | QRZ answers loaded from the `callsign_locators` table at startup |

The `rbn_heard` block is the index behind `/api/cw_heard`:

| Field | Meaning |
|---|---|
| `reports` / `report_limit` | CW reports in the index, one for each station, band and receiver, and the most that it keeps |
| `dropped_at_limit` | reports younger than 30 minutes that left the index because it was full. Each one makes `data_complete` false until it would be 30 minutes old |
| `receivers` | receivers with a report in the last four days |
| `learned_hours` | hours of stored reports from which the server learned the bands of the receivers. 96 when all of them are read, 0 without Postgres |
| `complete` | `data_complete` of `/api/cw_heard` |

When Postgres is configured, a `postgres` block carries persistence health:
`raw_flush_last_ok_unix`, `raw_flush_fail_streak`,
`baseline_flush_last_ok_unix`, `baseline_flush_fail_streak`, and an
`almanac_fold` sub-object (Almanac seasonal-record fold health):

| Field | Meaning |
|---|---|
| `enabled` | `-almanac-fold-enable` is on and the fold driver is running |
| `watermark_day` | last folded UTC day index (`unix/86400`); `-1` until known or when disabled. Healthy: today−2 |
| `watermark_date` | the same day as `YYYY-MM-DD` (omitted while unknown) |
| `fail_streak` | consecutive failed fold runs (0 = healthy) |
| `last_ok_unix` | unix time of the last successful fold run |
| `lost_days` | rows in `almanac_lost_days`: days pruned before they were folded (read as "unknown", never "closed"). Expected: 1 (the partly pruned first day) |
| `overflow_region_drops` | region-baseline keys dropped since start because the unflushed backlog was full (500,000 keys; only while baseline flushes fail) |
| `late_region_drops` | live spots since start whose region-baseline keys were dropped because the spot time was outside [now − 24 h, now + 10 min] |
| `prune_gate_fail_streak` | consecutive daily prunes that skipped `dx_region_baseline_daily` because the fold gate (watermark / forced advance) could not be evaluated; the table is never pruned ungated. Logged at ERROR from 3, then every 24. 0 = healthy |

A sibling `almanac_snr_backfill` sub-object reports the one-off SNR backfill
(`null` when `-almanac-snr-backfill=false`):

| Field | Meaning |
|---|---|
| `enabled` | the backfill was started in this process |
| `running` | a run is in progress (it starts 3 min after startup) |
| `done` | dx_meta `almanac_snr_backfill_done` is set (this run or an earlier one) |
| `days_backfilled` | days written by this run (full days + the partial deploy day) |
| `since_day` | `almanac_snr_since_day` after a successful run (omitted until then) |
| `last_error` / `last_error_unix` | the last failure (omitted when none); the done key stays unset and the next start retries |

A sibling `almanac_record` sub-object reports the repair of days whose counts
were cut off at 255 (`null` when `-almanac-record-repair=false` or the fold is
off):

| Field | Meaning |
|---|---|
| `state` | `waiting` (start delay or pause before a new attempt), `running`, `disk_full` (paused until the disk has room) or `done` |
| `repaired_days` | days stored with complete counts by this process |
| `remaining_days` | days that still wait |
| `skipped_days` | days that cannot be completed: the daily table does not match the counted totals, or the seasonal table has damaged rows (omitted when none) |
| `last_error` / `last_error_unix` | the last failure (omitted when none) |

With `-record-copy-status`, a top-level `record_copy` block reports the last
good copy of the permanent tables (`docs/runbooks/permanent-record-copies.md`):
`last_good_unix` (0 = none yet), `age_seconds` (-1 = none yet) and `bytes`.

With `-report-archive-dir`, a top-level `report_archive` block reports the daily
files of all PSKReporter reports (`docs/runbooks/report-archive.md`). It holds
only dates and counts of days:

| Field | Meaning |
|---|---|
| `last_written_day` | last UTC day with a good file (`""` = none yet) |
| `last_home_day` | last day that arrived at the home machine (`""` = none yet, needs `-report-archive-arrived-file`) |
| `days_not_home` | days with a file on the server that did not arrive at home |
| `days_to_write` | finished days without a good file. Their raw reports are kept |
| `days_lost` | days whose raw reports were deleted before the last count, because the volume was 90% full |
| `days_with_holes` | days with a file that misses half hours, because the database held no report of them |

#### Complete counts

`almanac_complete_days` has one row per day and layer whose stored counts are
proven complete: the daily table matches the totals that the live ingest
counted, and the stored rows add up to the daily table. A day without a row is
cut off at 255 per cell, or not proven. "Complete" means "not cut off". Reports
that never reached the database are not in any total. The `wspr` layer has no
rows here.

- `-almanac-record-repair` (default `true`): background job
  (`almanac_record_repair.go`, 5 min after startup) that stores every folded
  day again that `dx_region_baseline_daily` still holds and that has no row in
  `almanac_complete_days`. One day per transaction, oldest first, with a
  `VACUUM` after each day. When no day is left, it looks again
  every 6 hours. It writes nothing while the `-almanac-disk-path`
  disk is 88% full or more, or when the probe fails. Failed days are tried
  again after an hour.
- `-record-copy-status` (default empty = not shown): the status file of
  `scripts/record-export.sh`.

A sibling `station_halfhours` sub-object reports the station counts per half
hour (tables `dx_station_halfhour` and `dx_station_halfhour_coverage`, see
`SCHEMA.md`). `station_bands` reads these tables. This block shows that the
collection has stopped, before the readers miss the days:

| Field | Meaning |
|---|---|
| `last_stored_end_unix` | end of the last half hour in the database (0 = none since the start). Each half hour is stored 15 minutes after its end, so a healthy value is less than 46 minutes old. While the PSKReporter feed runs late, the half hour waits for its reports, at most 40 minutes, and the value can be 71 minutes old |
| `queued` | half hours that wait for the database. Healthy: 0. At most 48; each failure is logged once per half hour |
| `dropped` | half hours lost since the start because the queue was full. Healthy: 0 |

A sibling `station_record` sub-object reports the permanent monthly record of
these counts (tables `station_record_*`, see `SCHEMA.md`). The first run is 5
minutes after the start, then one run per hour. The daily counts of a month stay
until the month is stored:

| Field | Meaning |
|---|---|
| `last_stored_month` | last month in the record as `YYYY-MM` (`""` = none, or no run yet). A month is stored on day 3 of the next month, if the daily tables have counts of that next month |
| `months_waiting` | finished months that are not stored. Healthy: 0. `null` = not known, because no run could read the tables since the start |
| `last_error_unix` | last failed run since the start (0 = none). A failure is logged once and then once a day |

#### Almanac fold flags

- `-almanac-fold-enable` (default `true`): fold every final day of
  `dx_region_baseline_daily` (day ≤ today−2, a baseline flush succeeded after
  the day's end + 1 h, no pending delta for it) into the permanent seasonal
  record (`almanac_season_counts`, `almanac_area_activity`,
  `almanac_ingest_slots`), one day per transaction, on its own 15-minute
  ticker. The fold does not depend on `-dx-region-baseline-retention-days` (it
  also runs with retention 0). While enabled, the `dx_region_baseline_daily` prune
  deletes only `day_index < min(cutoff, watermark + 1)`; unfolded days may
  outlive the cutoff by a 7-day grace period, after which a forced prune
  advances the watermark, records the days in `almanac_lost_days` and logs at
  ERROR. `false`: no fold and the prune is ungated. A day that waits for the
  record repair (below) outlives the cutoff by at most 14 days, unless the disk
  is over 95% full. `wspr_region_baseline_daily` and
  `prop_region_baseline_daily` are never pruned.
  The prune of the two station count tables is not gated.
- `-almanac-disk-path` (default empty): filesystem path whose usage is probed
  (statfs) before the prune. On prod this is the Postgres data directory. Above 80%
  used the grace period is skipped. Fail-safe: an unset, missing or
  unreadable path counts as over 80%, i.e. no grace.
- `-almanac-wspr-backfill-areas` (default empty = off): comma-separated grid4
  areas, e.g. `JO32`. For each area, the r=2 ring (5×5 grid4s) gets the `wspr`
  layer of the Almanac seasonal record, backfilled from the wspr.live archive.
  - **Coverage:** complete months only, newest first. It never touches the
    current month and never goes before 2008-03.
  - **Requests:** each UTC day makes two aggregate GETs, a ring aggregate and a
    global per-slot count (used for the WSPR ingest-alive totals). Requests run
    one at a time with a 2 s pause after each one completes, capped at 18 in
    any rolling minute so that, with the live poller's ~1/min, the total stays
    under wspr.live's 20/min.
  - **Identification:** requests send `User-Agent: horstreporter/1.0
    (+https://horstreporter.kgbvax.net; DL9ET; almanac backfill)` (the live
    `-wspr-enable` poller sends the same without `; almanac backfill`).
  - **Failures:** exponential backoff from 15 s, and the run aborts after 3
    consecutive failures. The last error is stored in dx_meta
    `almanac_wspr_backfill_last_error`.
  - **Commits:** each month commits in one transaction that replaces the WSPR
    layer for (ring grid4s, month), so a re-run never double-counts.
  - **Resume:** progress is kept in dx_meta
    `almanac_wspr_backfill_done_<AREA>_<yyyymm>` and
    `almanac_wspr_ingest_done_<yyyymm>`, so a restart resumes where it stopped.
  - **Disk guard:** it refuses to start, and stops before the next month, when
    the `-almanac-disk-path` disk is over 80% full or the probe fails.
  - It is never triggered by a visitor. It uses `-wspr-endpoint` as the base
    URL.
- `-almanac-wspr-backfill-years` (default 3): how many years of complete months
  to backfill, never earlier than 2008-03.

#### Almanac SNR data (no flag)

- `dx_region_baseline_daily` carries six SNR counters next to `spot_count`
  (INTEGER NOT NULL DEFAULT 0): `snr_spots` (spots with a real SNR, i.e.
  PSKReporter; rows from the removed DX-cluster ingest are counted in
  `spot_count` only) and the
  cumulative `snr_ge_m20`, `snr_ge_m15`, `snr_ge_m10`, `snr_ge_m5`,
  `snr_ge_0` (spots with SNR ≥ −20 … ≥ 0 dB). Written by the live ingest
  and, once, for the days before the SNR start, by the SNR backfill (below);
  the raw-spot rebuild leaves them 0.
- Startup adds them when missing: one `ALTER TABLE … ADD COLUMN IF NOT
  EXISTS` for all six (metadata-only, constant default) under
  `lock_timeout = 5s`, skipped when `information_schema` already lists them.
  A failure is logged at ERROR and is not fatal: the process runs without SNR
  data (flush writes `spot_count` only, `snr_available: false`) and retries at
  the next start.
- dx_meta `almanac_snr_since_day`: the first UTC day index with complete SNR
  counters (the day after the columns were first confirmed); written once.
- The seasonal record (`almanac_season_counts.counts`) stores, from that day
  on, a 6-bin SNR histogram per cell (sparse encoding v3, see
  `almanac_sparse.go`); the WSPR backfill writes the same bins from
  wspr.live's `snr`.
- dx_meta `almanac_snr_columns_added_unix`: unix time the ALTER added the
  columns (live SNR counting starts there); written once by that start.

#### Almanac SNR backfill flags

- `-almanac-snr-backfill` (default `true`): one-off background job
  (`almanac_snr_backfill.go`, 3 min after startup) that fills the SNR counters
  for the days before `almanac_snr_since_day` from `dx_raw_spots`, then lowers
  `almanac_snr_since_day`. Guarded by dx_meta `almanac_snr_backfill_done`;
  `false` skips it.
  - **Rows:** only `source_type = 'mqtt'` (PSKReporter). They pass the live
    gates (FT8/FT4, known band, both locators) and key emitter unchanged;
    RBN / WSPR (and legacy DX-cluster) rows are never read. The live 24 h late-spot
    clamp is not applied, and every counter is capped at the row's
    `spot_count`. `spot_count` itself is never touched.
  - **Range:** every UTC day before the deploy day that `dx_raw_spots` covers
    completely (`min(spot_time)` ≤ the day's start) is SET (idempotent), plus
    the deploy day (`almanac_snr_since_day − 1`) for spots before the cutoff,
    ADDed to the live counters exactly once. When the deploy day itself is
    not fully covered, nothing is backfilled.
  - **Writes:** batched, keys in a fixed order, keys without SNR skipped.
    Each batch is its own transaction: COPY its keys into a temp table, then
    `UPDATE … FROM`, pinned to a primary-key nested loop. SET batches (past
    days) hold 20 000 keys under `statement_timeout 30s` / `lock_timeout 5s`.
    ADD batches (deploy day, whose rows the live flush upserts) hold 5 000
    keys under `10s` / `2s`. A lock timeout backs off (1 s, 2 s, … 6
    attempts). Each ADD batch advances dx_meta
    `almanac_snr_backfill_partial_progress` in its own transaction, so a
    retry resumes after the last committed batch and never adds twice; the
    last one sets `almanac_snr_backfill_partial_done`. Keys missing in
    `dx_region_baseline_daily` are skipped and counted in the log. 200 ms
    pause between batches, 5 s between days.
  - **Re-fold:** days the fold watermark has passed are re-folded with SNR
    (same transaction as the fold, watermark unchanged). The since-day moves
    down (never up) and the done key is set together, under the watermark
    lock. On any failure the log shows an ERROR, the done key stays unset,
    the since-day is unchanged, and the next start retries.
- `-almanac-snr-backfill-cutoff-unix` (default `0` = dx_meta
  `almanac_snr_columns_added_unix`): unix time live SNR counting started
  (end of the partial deploy day's window). Must lie inside the deploy day.
  The prod deploy that added the columns predates that dx_meta key and needs
  `-almanac-snr-backfill-cutoff-unix 1790609737` (2026-09-28 15:35:37 UTC);
  without a cutoff the run fails and retries at the next start.

## Removed features

**Propagation Lab**, **DXPulse**, **Pathscope** (`/pathscope/*` proxy,
`cmd/pathscope`), **DXLens** (`/dxlens/*`), **horstprop** (`cmd/horstprop`),
**operator mode** with its local agent (`cmd/horstoperator-agent`),
`/api/capture_snapshot` and QRZ callsign enrichment were removed.

- The cell bucket feed and the NOAA space-weather ingest that only fed
  pathscope are gone too. Existing `proplab_cell_buckets` and
  `proplab_sw_series` tables are no longer written or pruned; drop them
  manually to reclaim disk (`DROP TABLE proplab_cell_buckets,
  proplab_sw_series;`).
- The dormant tables (`proplab_dest_buckets`, `proplab_drap_snapshots`,
  `proplab_events`) are dropped by the startup migration.
- Flags `-pathscope-url`, `-qrz-username/-password`,
  `-proplab-cell-retention-days`, `-proplab-sw-enable` and
  `-opmode-agent-url` no longer exist; `deploy.sh` strips them from prod `ARGS`.

## Explicitly NOT here

- **No per-spot/path link scoring** (the horstprop service was removed).
- **No `/api/proplab/*`** and **no `/api/dxpulse/*`**. Both features were
  removed (see "Removed features").
