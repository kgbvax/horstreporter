# Database Schema (`dxdata` / Postgres)

This document describes the database objects created/managed by HorstReporter in `dx_postgres.go` (`dxPostgresStore.initSchema`).

## Overview

- Database: PostgreSQL
- Required extension: PostGIS
- Main purpose:
  - store raw received spots
  - store baseline buckets for scoring
  - store region/day baseline aggregates for DXPulse-like summaries
  - store simple metadata key/value entries

## Extensions

### `postgis`

Created at startup if missing:

- `CREATE EXTENSION IF NOT EXISTS postgis;`

Used for `dx_raw_spots.spot_geom geometry(Point, 4326)` plus a GiST index.

## Tables

### `dx_baseline_global`

Global baseline buckets (all reporters worldwide).

| Column | Type | Null | Notes |
|---|---|---|---|
| `band` | `TEXT` | NOT NULL | Normalized band token (`20m`, `40m`, etc.) |
| `slot_of_day` | `INTEGER` | NOT NULL | UTC slot bucket |
| `distance_tier` | `INTEGER` | NOT NULL | Distance tier bucket |
| `snr_tier` | `INTEGER` | NOT NULL | SNR tier bucket |
| `count` | `BIGINT` | NOT NULL | Number of observations |

Primary key:

- `(band, slot_of_day, distance_tier, snr_tier)`

---

### `dx_baseline_cluster`

Grid-cluster baseline buckets — the middle tier of the cluster → global
fallback. Keyed by the 6×6 Maidenhead-square cluster anchor (e.g. `JN68`).
Replaces the removed per-callsign `dx_baseline_target` and 11-region
`dx_baseline_region` tables (v8).

| Column | Type | Null | Notes |
|---|---|---|---|
| `cluster_anchor` | `TEXT` | NOT NULL | 6×6 grid-cluster anchor locator |
| `band` | `TEXT` | NOT NULL | Band token |
| `slot_of_day` | `INTEGER` | NOT NULL | UTC slot bucket |
| `distance_tier` | `INTEGER` | NOT NULL | Distance tier bucket |
| `snr_tier` | `INTEGER` | NOT NULL | SNR tier bucket |
| `count` | `BIGINT` | NOT NULL | Number of observations |

Primary key:

- `(cluster_anchor, band, slot_of_day, distance_tier, snr_tier)`

---

### `dx_raw_spots`

Raw event store for MQTT, RBN and WSPR spots (older rows may carry `source_type='dxcluster'` from the removed DX cluster ingest).

| Column | Type | Null | Notes |
|---|---|---|---|
| `id` | `BIGSERIAL` | NOT NULL | Primary key |
| `spot_time` | `BIGINT` | NOT NULL | Unix timestamp (seconds) |
| `band` | `TEXT` | NOT NULL | Band token |
| `sender_callsign` | `TEXT` | NOT NULL | Sender/source callsign |
| `receiver_callsign` | `TEXT` | NOT NULL | Receiver/destination callsign |
| `sender_locator` | `TEXT` | NOT NULL | Sender locator; empty for an MQTT spot whose sender sent no grid (FT8 nonstandard call such as `DL9ET/A`). Those rows serve history and activity only: no baseline counts them, live or in a backfill (`dxRawOnlyGate`) |
| `receiver_locator` | `TEXT` | NOT NULL | Receiver locator |
| `mode` | `TEXT` | NOT NULL | Mode (`FT8`, `FT4`, `CW`, ...; legacy `DXCLUSTER`) |
| `signal_report_db` | `INTEGER` | NOT NULL | Signal report (dB) |
| `source_grid4` | `TEXT` | NOT NULL | Normalized 4-char source grid |
| `spot_geom` | `geometry(Point, 4326)` | NULL | Point geometry derived from source grid |
| `source_type` | `TEXT` | NOT NULL | Event source (`mqtt`, `rbn`, `wspr`; legacy `dxcluster`), default `mqtt` |
| `spotter_callsign` | `TEXT` | NOT NULL | Spotter callsign, default empty string |
| `frequency_khz` | `DOUBLE PRECISION` | NULL | Optional spot frequency |
| `comment` | `TEXT` | NOT NULL | Optional spot comment, default empty string |

Primary key:

- `id`

Indexes:

- `idx_dx_raw_spots_spot_time` on `(spot_time)`
- `idx_dx_raw_spots_band_spot_time` on `(band, spot_time)`
- `idx_dx_raw_spots_source_type_spot_time` on `(source_type, spot_time)`
- `idx_dx_raw_spots_spot_geom` GiST on `(spot_geom)`

---

### `dx_region_baseline_daily`

Daily aggregated region baseline by target/band/time-slot.

| Column | Type | Null | Notes |
|---|---|---|---|
| `target_grid4` | `TEXT` | NOT NULL | Target 4-char grid |
| `band` | `TEXT` | NOT NULL | Band token |
| `slot_of_day` | `INTEGER` | NOT NULL | UTC slot bucket |
| `region` | `TEXT` | NOT NULL | Region bucket |
| `day_index` | `BIGINT` | NOT NULL | UTC day index |
| `spot_count` | `BIGINT` | NOT NULL | Count of spots in that bucket |

Primary key:

- `(target_grid4, band, slot_of_day, region, day_index)`

Indexes:

- `idx_dx_region_baseline_lookup` on `(target_grid4, band, slot_of_day, region, day_index)`

---

### `wspr_region_baseline_daily`

Daily aggregated WSPR climatology by band/time-slot/region. Written by the
WSPR climatology accumulator (`wspr_climatology.go`) from the optional WSPR
ingest; read by the propagation-intelligence engine
(`/api/prop_intel`) for the atypical z-score. Unlike
`dx_region_baseline_daily` it has no target axis — it is a global mesh
climatology (the receiver's region), matching the engine's global view.

| Column | Type | Null | Notes |
|---|---|---|---|
| `band` | `TEXT` | NOT NULL | Band token |
| `slot_of_day` | `INTEGER` | NOT NULL | UTC slot bucket (30-min) |
| `region` | `TEXT` | NOT NULL | Receiver's region bucket |
| `day_index` | `BIGINT` | NOT NULL | UTC day index |
| `spot_count` | `BIGINT` | NOT NULL | Count of WSPR spots in that bucket |

Primary key:

- `(band, slot_of_day, region, day_index)`

Writes are upserts (`ON CONFLICT ... DO UPDATE`) accumulating into the
current day's row from a capped in-memory pending queue, with a JSONL
fallback (`wspr_climatology.json`) when Postgres is not configured.

---

### `dx_station_halfhour`

Stations and their PSKReporter FT8/FT4 reports per 6×6 block, band and closed
half hour. Written by `station_store.go` from the live history
(`station_counts.go`), 15 minutes after the end of the half hour, or up to 40
minutes while the PSKReporter feed runs late. Read
by `station_reading.go`: `station_bands` compares the reports per station with
the median of these days. That list is still switched off.

| Column | Type | Null | Notes |
|---|---|---|---|
| `day_index` | `BIGINT` | NOT NULL | UTC day index of the start |
| `slot_of_day` | `INTEGER` | NOT NULL | UTC slot bucket (30-min) |
| `stations` | `INTEGER` | NOT NULL | Stations of the block that were heard |
| `stations_once` | `INTEGER` | NOT NULL | Of these, the stations with exactly one report |
| `sent_reports` | `INTEGER` | NOT NULL | Reports of the stations that were heard |
| `reporting_stations` | `INTEGER` | NOT NULL | Stations of the block that reported others |
| `cluster_anchor` | `TEXT` | NOT NULL | 6×6 grid-cluster anchor locator, as in `dx_baseline_cluster` |
| `band` | `TEXT` | NOT NULL | Band token |

Primary key:

- `(cluster_anchor, slot_of_day, day_index, band)`

Indexes:

- `idx_dx_station_halfhour_day_index` on `(day_index)`, for the prune

The reports per station are
`(sent_reports - stations_once) / (stations - stations_once)`. Stations heard
only once do not count, because a single receiver can add many of them. The
three numbers can be added across blocks, but not across half hours.

A half hour is written once, together with its coverage row, in one
transaction. The first write wins. A block and band without any station has no
row: zero stations if the half hour has a coverage row, unknown if it has none.

Size: about 1,100 rows per half hour on a busy afternoon. 35 days with that
many rows in each half hour are 1.8 million rows and 260 MB with indexes
(measured on a scratch database).

---

### `dx_station_halfhour_coverage`

How complete each half hour of `dx_station_halfhour` is.

| Column | Type | Null | Notes |
|---|---|---|---|
| `day_index` | `BIGINT` | NOT NULL | UTC day index of the start |
| `slot_of_day` | `INTEGER` | NOT NULL | UTC slot bucket (30-min) |
| `covered_minutes` | `INTEGER` | NOT NULL | Minutes (1 to 30) with reports, outside of the restart gap |
| `world_reports` | `BIGINT` | NOT NULL | Reports of all blocks when the half hour was closed |
| `world_reports_at_end` | `BIGINT` | NULL | The same total just after the end. The difference is the late reports. NULL when the server started later than that |

Primary key:

- `(day_index, slot_of_day)`

A missing row means that nothing is known about the half hour. Both tables hold
no callsigns. They are pruned after `-dx-region-baseline-retention-days`, but a
day stays until its month is in `station_record_months`.

---

### `station_record_counts`

The permanent record of `dx_station_halfhour`: one packed value per block, band
and UTC month. Written once by `station_record.go`, three days after the end of
the month. Never pruned. It holds counts and no callsigns. The first month is
December 2026 and starts on 26 December.

| Column | Type | Null | Notes |
|---|---|---|---|
| `year_month` | `INTEGER` | NOT NULL | UTC month as `YYYYMM` |
| `cluster_anchor` | `TEXT` | NOT NULL | 6×6 grid-cluster anchor locator, as in `dx_station_halfhour` |
| `band` | `TEXT` | NOT NULL | Band token |
| `counts` | `BYTEA` | NOT NULL | The half hours of the month with a station, see below |

Primary key:

- `(cluster_anchor, band, year_month)`

Format of `counts` (`station_record_format.go`): the first byte is the version,
`01`. Then each half hour with a station follows in ascending order, as five
numbers. Each number is an unsigned LEB128 varint: seven bits per byte, the
lowest bits first, and the high bit is set when another byte follows.

1. The gap: how many half hours without a station lie before this one.
2. Stations that reported others (`reporting_stations`).
3. Stations that were heard (`stations`).
4. Of these, stations with exactly one report (`stations_once`).
5. Reports of the stations that were heard (`sent_reports`).

The first half hour of the month has position 0. The position is
`(day of month - 1) * 48 + slot_of_day`.

Example: `01 10 02 03 01 08 00 04 00 00 00`. The gap `10` is 16, so the first
half hour starts at 08:00 UTC on day 1. It has 2 reporting stations, 3 stations
heard, 1 of them heard once, and 8 reports. The next gap is 0, so the second
half hour starts at 08:30 UTC. It has 4 reporting stations and no station heard.

#### Open, closed or unknown

This record tells if stations were active. The reports of a path are in
`almanac_season_counts`. Together they give one of three answers for a half
hour, a band, a near block and a far region:

| Reports on the path | `covered_minutes` is 30 | 5 or more active stations at both ends | Usually less than one report | Answer |
|---|---|---|---|---|
| yes | any | any | any | open |
| no | yes | yes | yes | closed |
| no | yes | yes | no | unknown |
| no | yes | no | any | unknown |
| no | no, or no row in `station_record_slots` | any | any | unknown |

Before you read "no reports" from `almanac_season_counts`, make sure that the
seasonal record has the day. The answer is unknown in two more cases: the day is
in `almanac_lost_days`, or it is after `almanac_fold_watermark_day` in
`dx_meta`. Use only the rows with `layer = 'pskr'`, because the station counts
do not hold WSPR stations.

The two limits come from the live rule (`decideCellReason` in
`cell_reasons.go`). They were measured on live data, so a display that uses this
record must measure them again. The live rule also refuses "closed" when a
report crosses from the squares around the area.

- `almanac_season_counts` has one row per 4-character square. Add the reports of
  all 36 squares of the block, and take the usual number from the same squares.
  `maidenhead.ClusterAnchorXY` gives the block of a square.
- The active stations of a block are at least the higher one of `stations` and
  `reporting_stations`. One station can be in both, so do not add the two.
- The counts of several blocks can be added for one half hour. They cannot be
  added across half hours, because the same station counts again.
- A block at the border of two regions belongs to neither alone, so the sum for
  a region is an approximation.
- A receiver that hears nothing sends no report. It looks like a receiver that
  is switched off, so this record never proves that nobody was there.
- The counts hold PSKReporter FT8 and FT4 reports only.

---

### `station_record_slots`

The permanent copy of `dx_station_halfhour_coverage`, with the same columns and
the same primary key. Written together with the month. Without a row here, a
half hour is unknown, and a missing entry in `station_record_counts` does not
mean zero stations.

---

### `station_record_months`

One row per stored month. The month is written in one transaction that reads
its own rows again and compares each half hour with the daily rows. A row here
proves the month, and only then the daily rows can be pruned.

| Column | Type | Null | Notes |
|---|---|---|---|
| `year_month` | `INTEGER` | NOT NULL | UTC month as `YYYYMM` (primary key) |
| `half_hours` | `INTEGER` | NOT NULL | Rows of the month in `station_record_slots` |
| `entries` | `BIGINT` | NOT NULL | Half hours with a station, over all blocks and bands |
| `stations` | `BIGINT` | NOT NULL | Sum over all entries |
| `stations_once` | `BIGINT` | NOT NULL | Sum over all entries |
| `sent_reports` | `BIGINT` | NOT NULL | Sum over all entries |
| `reporting_stations` | `BIGINT` | NOT NULL | Sum over all entries |
| `stored_at` | `TIMESTAMPTZ` | NOT NULL | Time of the transaction |

---

### `dx_meta`

Generic metadata key/value table.

| Column | Type | Null | Notes |
|---|---|---|---|
| `k` | `TEXT` | NOT NULL | Key (primary key) |
| `v` | `TEXT` | NOT NULL | Value |

Primary key:

- `k`

Used for markers like:

- `json_migrated_at`
- `dxpulse_region_baseline_built_at`
- `proplab_cell_buckets_built_at`

---

### `geomag_kp`

Planetary magnetic index Kp from GFZ Potsdam (CC BY 4.0), from 1 January 2026.
One row per 3 hours, never pruned (about 2,900 rows per year).
`geomag_store.go` reads GFZ every 3 hours, from the oldest row that is not definitive.

| Column | Type | Null | Notes |
|---|---|---|---|
| `start_at` | `BIGINT` | NOT NULL | Start of the 3-hour interval, Unix seconds |
| `kp` | `REAL` | NOT NULL | Published value, 0 to 9 in steps of one third |
| `definitive` | `BOOLEAN` | NOT NULL | false while GFZ can still correct the value |

Primary key: `start_at`

---

### `proplab_cell_buckets`

> Legacy: no longer created, written or pruned (the pathscope consumer was removed). Existing tables can be dropped.

Propagation Lab midpoint-cell buckets. Each row summarises one 15-minute bucket for a midpoint 4-character Maidenhead square, band, and source lane.

| Column | Type | Null | Notes |
|---|---|---|---|
| `bucket_start` | `BIGINT` | NOT NULL | Unix seconds, 15-min aligned |
| `band` | `TEXT` | NOT NULL | Normalised band token |
| `cell4` | `TEXT` | NOT NULL | Midpoint 4-char Maidenhead square |
| `region` | `TEXT` | NOT NULL | DXPulse region for the cell |
| `lane` | `TEXT` | NOT NULL | Source lane: `ft8`, `rbn`, `dcx` |
| `spot_count` | `INT` | NOT NULL | Total spots observed |
| `link_count` | `INT` | NOT NULL | Distinct sender+receiver link count (dedup) |
| `reporter_count` | `INT` | NOT NULL | Distinct callsigns as reporters/witnesses |
| `snr_median` | `SMALLINT` | NOT NULL | Median SNR for this lane |
| `snr_p10` | `SMALLINT` | NOT NULL | 10th-percentile SNR |
| `dist_median_km` | `INT` | NOT NULL | Median path distance |
| `dist_max_km` | `INT` | NOT NULL | Maximum path distance |

Primary key: `(bucket_start, band, cell4, lane)`

Indexes:

- `idx_proplab_cell_band_bucket` on `(band, bucket_start)`
- `idx_proplab_cell_region_band_bucket` on `(region, band, bucket_start)`
- `idx_proplab_cell_bucket_time` on `(bucket_start)`

---

### `proplab_sw_series`

> Legacy: no longer created, written or pruned. Existing tables can be dropped.

Space-weather index time series polled by the Propagation Lab.

| Column | Type | Null | Notes |
|---|---|---|---|
| `series` | `TEXT` | NOT NULL | Index name: `kp`, `sfi`, `xray_flux`, `aurora_gw` |
| `obs_time` | `BIGINT` | NOT NULL | Unix seconds |
| `value` | `DOUBLE PRECISION` | NOT NULL | Numeric value |

Primary key: `(series, obs_time)`

Index: `idx_proplab_sw_series_time` on `(series, obs_time DESC)`

---

### `proplab_drap_snapshots`

D-RAP (D-Region Absorption Prediction) Highest-Affected-Frequency snapshots.

| Column | Type | Null | Notes |
|---|---|---|---|
| `obs_time` | `BIGINT` | NOT NULL | Unix seconds |
| `haf_grid` | `BYTEA` | NOT NULL | 36×24 grid of HAF in deci-MHz |

Primary key: `obs_time`

---

### `proplab_events`

Scheduled and live operating events that can explain demand-side spot spikes.

| Column | Type | Null | Notes |
|---|---|---|---|
| `source` | `TEXT` | NOT NULL | `wa7bnm`, `ng3k`, `pota` |
| `event_id` | `TEXT` | NOT NULL | Stable upstream identifier |
| `title` | `TEXT` | NOT NULL | Human-readable event name |
| `band_mask` | `TEXT` | NOT NULL | Band/mode hint, e.g. `80m-10m CW/SSB` |
| `start_utc` | `BIGINT` | NOT NULL | Unix seconds |
| `end_utc` | `BIGINT` | NOT NULL | Unix seconds |
| `locator4` | `TEXT` | NOT NULL | 4-char square when known |

Primary key: `(source, event_id)`

Index: `idx_proplab_events_window` on `(end_utc, start_utc)`

## Automatic migration behavior

On startup, schema init includes compatibility migrations for old `dx_raw_spots` column names:

- `t` -> `spot_time`
- `b` -> `band`
- `sc` -> `sender_callsign`
- `rc` -> `receiver_callsign`
- `sl` -> `sender_locator`
- `rl` -> `receiver_locator`
- `md` -> `mode`
- `rp` -> `signal_report_db`
- `source4` -> `source_grid4`
- `geom` -> `spot_geom`

It also adds newer columns if missing:

- `source_type`
- `spotter_callsign`
- `frequency_khz`
- `comment`

## Autovacuum / maintenance tuning

Hot tables get per-table autovacuum overrides applied by `dxPostgresStore.initSchema`.

| Table | vacuum scale | vacuum threshold | analyze scale | analyze threshold | Notes |
|---|---|---|---|---|---|
| `dx_baseline_cluster` | 0.01 | 50 000 | 0.005 | 50 000 | heavy churn from baseline updates |
| `dx_baseline_global` | 0.02 | 20 000 | 0.01 | 20 000 | smaller table, more frequent vacuum |
| `dx_region_baseline_daily` | 0.01 | 50 000 | 0.005 | 50 000 | daily aggregates, many HOT updates |
| `dx_raw_spots` | 0.05 | default | 0.02 | default | insert-only raw event stream |
| `proplab_cell_buckets` | 0.05 | 10 000 | 0.02 | 10 000 | additive upserts on conflict |

The Debian service installer also drops `/etc/cron.d/horstreporter-vacuum` — a nightly `VACUUM (ANALYZE)` on the hot tables at 03:43 UTC as a safety net against bloat. This is a non-blocking plain `VACUUM`; run `VACUUM FULL` manually during a maintenance window if you need to reclaim disk from indexes/table bloat.

## Notes

- There are no explicit foreign keys between these tables; relationships are logical/application-level.
- `spot_time` uses Unix epoch seconds (`BIGINT`), not PostgreSQL `timestamp`.
- Geometry is optional and may be `NULL` when no valid source coordinate can be derived.
