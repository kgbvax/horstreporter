---
title: Station Record - Plan
type: feat
date: 2026-12-31
topic: station-record
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Station Record - Plan

## Goal Capsule

- **Objective:** For any half hour since 26 December 2026, a later reader can tell a closed band from missing data.
- **Means:** After each month, the server packs the station counts of that month into one permanent row for each area and band (KTD1, KTD2).
- **Authority:** The requirements decide the behavior. The technical decisions decide the method. The code of the repository decides details that this plan leaves open.
- **Execution profile:** One pull request with four units, in the order U1 to U4.
- **Time limit:** The deployment must be live before 31 January 2027. On that day, the server starts to delete the counts of 26 December.
- **Stop conditions:** If the stored counts of a month cannot be proven equal to the daily counts, stop. If the work needs a change to the counting itself, stop.
- **Finish:** The executor opens the pull request. The operator decides about the merge and the deployment.
- **Open blockers:** None.

---

## Product Contract

### Summary

The server keeps the station counts of every half hour for good, packed by month.
The deletion of the daily counts waits until their month is stored and proven.
The app shows nothing new.

### Problem Frame

The permanent seasonal record says how many reports an area had, but not whether anybody was active there.
An empty half hour can therefore mean a closed band or an area without active stations.
Since 26 December 2026, the server counts the active stations for each area of 6 by 6 squares, band and half hour.
It deletes these counts after 35 days.

An average for each month does not answer the question.
The four full days from 27 to 30 December 2026 show why. In 34% of the half hours, an area had reporting stations on a band on some of the days and none on others.

### Key Decisions

- **Every half hour is kept.** (session-settled: user-directed — chosen over monthly averages: an average hides on which days stations were active.) Governs R1, R2.
- **Storage only.** (session-settled: user-directed — chosen over storage with a display in the seasonal view: the counts have a time limit and a display has none.) Governs R9, R10.
- **The counts get tables of their own.** The report archive plan of 26 December (`docs/plans/2026-12-26-1835-feat-report-archive-plan.md`) decided to calculate attendance from the daily files. The new choice of the user replaces that part. The files need about 63 GB a year, the server deletes them after 60 days, and no file is at home yet. Governs R1.

### Requirements

**Record**

- R1. The record has one row for each UTC month, area and band with an active station. The row holds each half hour in which a station was active.
- R2. Each half hour in the record keeps the four counts of the daily table: stations heard, stations heard only once, sent reports, and stations that reported others.
- R3. The record keeps the completeness of each half hour: covered minutes and both world totals.
- R4. The record holds counts only, with no callsign and no code for a callsign.
- R5. Nothing in the app deletes the record.

**Safety**

- R6. The server reads the stored rows of a month again. Only if they equal the daily counts, the month counts as stored.
- R7. The server deletes the daily counts of a day only after the month of that day is stored.
- R8. If the database works, the server stores a month within four days after its end.

**Use**

- R9. The status data show the last stored month, the number of finished months that wait, and the last failure.
- R10. The table documentation gives the rule for the three answers open, closed and unknown, with the limits of the counts.
- R11. The copy of the permanent tables for the home machine includes the record.

### Acceptance Examples

- AE1. **Covers R1, R2.** Given an area with 4 reporting stations on 20m at 08:00 UTC on 27 December and none at 08:30. When December is stored, its row holds the 08:00 counts and no entry for 08:30.
- AE2. **Covers R3, R10.** Given a half hour without a completeness entry. When a reader asks for it, the answer is unknown and not closed.
- AE3. **Covers R7.** Given that the server could not store January until 20 March. When the hourly deletion runs, all daily counts from 1 January on are still there.
- AE4. **Covers R6.** Given one row that differs after the second read. When the server stores the month, nothing of that month stays in the record. The server tries again later.

### Success Criteria

- The record grows by at most 15 MB for each month at the activity of December 2026. The estimate is 9 MB, measured on the four full days from 27 to 30 December.
- A reader can decode one month of one area and list its active half hours with the documentation alone.

### Scope Boundaries

- No display, no new address in the API, and no change to the station word that is still switched off.
- No change to the way stations are counted.
- The counts stay limited to FT8 and FT4 reports of PSKReporter.
- No counts from before 26 December 2026.

**Considered and not built**

- A forced deletion when the disk is full. The daily counts grow by about 6 MB a day, against several GB of raw reports. Reconsider this if the daily table grows above 5 GB.
- A switch to turn the record off. No case needs it.
- A repair of a stored month. Stored months do not change, and R6 proves them.

#### Deferred to Follow-Up Work

- A display in the seasonal view that uses the three answers.
- The share of the busiest receiver in an area. It needs callsigns, so it needs the daily files.
- Counts for 22 to 25 December 2026 from the daily files.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **A month is written once, after its end.** The job stores a month when two conditions are true. The current UTC day is at least three days after its last day, and the daily tables have a later day. The second condition protects against a wrong clock. The seasonal record instead adds each day to its month rows (`cmd/horstreporter/almanac_fold.go`). That needs code to merge and rewrite rows. Here, 35 days of retention and R7 already protect the whole month, so a single write is simpler. Three days are safe because the write queue holds at most 48 half hours, about one day. A later reader takes the current month from the daily table.
- KTD2. **One packed value holds the month.** (session-settled: user-directed — chosen over monthly averages: about 100 MB a year keeps every half hour.) The value starts with a version byte. One entry follows for each half hour with a station, in ascending order. The position is `(day of month − 1) × 48 + slot`, as in `cmd/horstreporter/almanac_sparse.go`. An entry holds the gap to the previous position, then reporting stations, stations heard, stations heard once and sent reports, all as variable-length integers. The decoder refuses four faults: an unknown version, a position after the end of the month grid, a cut value, and an entry without any station. Governs the form of R1 and R2.
- KTD3. **Three new logged tables.** `station_record_counts` has the key area, band and month, and the packed value. `station_record_slots` is a plain permanent copy of the completeness rows, about 17,500 rows a year. `station_record_months` has one row for each stored month. It holds the number of half hours, the number of entries, the sums of the four counts and the time of writing. A row in `station_record_months` is the only sign that a month is stored.
- KTD4. **One transaction stores and proves a month.** It reads one consistent state of the database (`REPEATABLE READ`), so all reads see the same rows. It reads one area at a time through the primary key of `dx_station_halfhour`, which starts with the area. This keeps memory small and needs no sort of 1.5 million rows. For each area, it reads the new rows again and decodes them. Each entry must equal the daily row with the same band, day, half hour and counts. Sums alone do not find counts under a wrong key. At the end, the number of entries and the four sums for each day must equal the totals of the daily table. These totals come from a separate query over the days of the month, so an area that the loop misses also fails the proof.
- KTD5. **The deletion asks the database, not a stored marker.** The cutoff for both station tables becomes the lower of two days. The first is the normal cutoff. The second is the oldest day in `dx_station_halfhour_coverage` whose month has no row in `station_record_months`. If this query fails, the server deletes neither station table in that round. The other table of the same loop is not affected. The completeness rows still go first, as today, so an interrupted deletion cannot look like an area without stations.
- KTD6. **The job has its own timer.** It starts 5 minutes after the start of the program and then runs each hour. It lists the unstored finished months from the completeness table and stores the oldest first. A failure is an error in the log at the first time and then once a day, not at each retry.
- KTD7. **The tables join the list of the permanent copy.** `scripts/record-export.sh` names each permanent table, and `pg_dump` stops at a missing table or a missing right. The runbook must therefore name the order: deploy first, then grant the right, then install the new script. No copy at home exists yet, so nothing breaks today.

### High-Level Technical Design

```mermaid
flowchart TB
  A[Station counter] --> B[Daily tables: counts and completeness]
  B --> C{Month ended 3 days ago and not stored?}
  C -->|no| D[Wait one hour]
  C -->|yes| E[Pack the month, one area at a time]
  E --> F[Read the new rows again]
  F --> G{Equal to the daily counts?}
  G -->|no| H[Undo all, log the error, try again]
  G -->|yes| I[Mark the month as stored]
  I --> J[Deletion can pass the month after 35 days]
  H --> D
```

**The rule for a reader (R10).** The seasonal record gives the reports of a path, and this record gives the activity at each end.
The live matrix already has a measured rule for empty cells (`decideCellReason` in `cmd/horstreporter/cell_reasons.go`).
The documentation adopts its two limits: at least 5 active stations at each end, and less than one usual report per half hour.
The comment there gives the reason for the second limit: without it, half of the "closed" cells had a report soon after.

| Reports on the path | Half hour complete (30 minutes) | 5 or more active stations at both ends | Usually almost empty at this hour | Answer |
|---|---|---|---|---|
| yes | any | any | any | open |
| no | yes | yes | yes | closed |
| no | yes | yes | no | unknown |
| no | yes | no | any | unknown |
| no | no | any | any | unknown |

"Reports on the path" are the reports of all 36 squares of the area to the far region, not of one square. The usual number covers the same squares.
Without this, a square without stations reads as closed while its neighbors are active.
The live rule also refuses "closed" when a report crosses from the squares around the area. A later display must measure if the record needs that condition too.

The live rule says "nobody" when a region has no active station.
This record says "unknown" there, because a receiver that hears nothing sends no report and looks like a receiver that is switched off.
The live limits were measured on live data, so a later display must measure them again on the record.

The higher of "stations heard" and "stations that reported others" is a safe lower limit for the active stations, because one station can be in both counts.
A reader can add the stations of several areas for one half hour, for example for a region.
A reader cannot add them over several half hours, because the same station counts again.
An area at the border of two regions belongs to neither alone, so a sum for a region is an approximation.

### System-Wide Impact

- **Database:** One transaction a month reads about 1.5 million rows and writes about 5,000 to 7,000 rows.
- **Deletion:** In normal operation, the new cutoff never holds a day back. The month is stored on day 3 or 4, and its first day reaches the age limit later.
- **Older program version:** An older version deletes the daily counts at 35 days without asking. The runbook must say so.

### Risks

| Risk | Answer |
|---|---|
| The deployment comes after 30 January 2027 | Counts from 26 December on are deleted day by day. The missing days read as unknown. |
| The month transaction is slow on the live server | It has a time limit of 10 minutes, and a failure only delays the month (R7). U2 measures the time with a full month of generated rows. |
| The two records cut areas differently | The seasonal record uses single squares and this record uses areas of 6 by 6 squares. The documentation names the function that maps a square to its area. |

### Sources

- `cmd/horstreporter/station_store.go`: the daily tables, the queue and the rule that the first write wins.
- `cmd/horstreporter/dx_postgres.go`, `pruneRegionBaselinesGated`: the deletion with a condition for one table.
- `cmd/horstreporter/cell_reasons.go`: the live rule for closed cells and its measured limits.
- `cmd/horstreporter/almanac_season_store.go`, `foldDayInTx` and `readBackDay`: an existing proof by a second read.
- `docs/ideation/2026-12-26-database-discoveries-ideation.html`, idea 5, in the main checkout only and not committed.
- Live measurement on 31 December 2026, read-only: about 50,000 rows a day, 648 areas, 4,550 pairs of area and band in five days.

---

## Implementation Units

### U1. Packed month format

- **Goal:** Encode and decode the half hours of one area, band and month.
- **Requirements:** R1, R2, R4, and KTD2.
- **Dependencies:** None.
- **Files:** `cmd/horstreporter/station_record_format.go` (new), `cmd/horstreporter/station_record_format_test.go` (new).
- **Approach:** Reuse `stationSums` for the four counts and the position helpers of `almanac_fold.go`. Keep the format description in the head comment of the file.
- **Patterns to follow:** `cmd/horstreporter/almanac_sparse.go`.
- **Test scenarios:**
  - Two entries at the first and the last position of a month with 31 days come back unchanged.
  - An entry with reporting stations only comes back with zero stations heard.
  - Counts above 127 and above 65,535 come back unchanged.
  - A month without entries is one version byte and gives no entries.
  - Each malformed value of KTD2 gives an error and no entries.
- **Verification:** The tests pass without a database.

### U2. Monthly job, proof and status

- **Goal:** Store each finished month once and show the state.
- **Requirements:** R1, R2, R3, R5, R6, R8, R9, and KTD1, KTD3, KTD4, KTD6.
- **Dependencies:** U1.
- **Files:** `cmd/horstreporter/station_record.go` (new), `cmd/horstreporter/station_record_test.go` (new), `cmd/horstreporter/main.go`, `cmd/horstreporter/server.go`.
- **Approach:**
  1. Create the three tables next to the daily station tables. A failure is not fatal, and the job tries again before its next run.
  2. Keep the rule for a finished month as a pure function of the current day.
  3. Start the job next to `stationHalfHours.run()` in `main.go`.
  4. Add `station_record` to the `postgres` block of `/api/stats` with `last_stored_month`, `months_waiting` and `last_error_unix`.
- **Patterns to follow:** `stationTestStore` in `cmd/horstreporter/station_store_test.go` for tests with a scratch database.
- **Test scenarios:**
  - On 2 January, December is not finished. On 3 January, it is finished.
  - The rule gives the correct result for February in a leap year and at the change of the year.
  - Covers AE1. The stored December row decodes to exactly the inserted half hours.
  - A month with completeness rows and no active station is stored with zero entries.
  - A partial first month from 26 December is stored, and the days before it have no completeness rows.
  - Covers AE4. A stored row that is changed before the proof makes the transaction fail, and all three tables stay unchanged.
  - Two half hours with exchanged counts keep all sums equal, and the proof still fails.
  - A daily row with an area that is not a valid area anchor makes the proof fail.
  - A second run for a stored month writes nothing.
  - Two waiting months are stored in order, oldest first.
  - The status shows a waiting month after a failure and none after success.
- **Verification:** All scenarios pass on a scratch Postgres 17. One run with 1.5 million generated rows gives the time and the size of the month, and the pull request states both.

### U3. Deletion waits for the record

- **Goal:** Never delete daily counts of a month that is not stored.
- **Requirements:** R7 and KTD5.
- **Dependencies:** U2.
- **Files:** `cmd/horstreporter/dx_postgres.go`, `cmd/horstreporter/almanac_fold_test.go`, `cmd/horstreporter/station_record_test.go`.
- **Approach:** Give `pruneRegionBaselinesGated` a second condition for the two station tables. Change the comments that say that these tables always keep the plain cutoff.
- **Test scenarios:**
  - Covers AE3. With January not stored and a cutoff in February, both station tables get the cutoff 1 January.
  - With all months stored, both tables get the normal cutoff.
  - With empty station tables, both get the normal cutoff.
  - A failed query of the new condition skips both station tables, and `dx_region_baseline_daily` is still deleted normally.
  - A failed condition of `dx_region_baseline_daily` still lets the station tables go, as today.
  - On a scratch database, a full pass stores a month, deletes its old days, and leaves the record complete.
- **Verification:** The existing test of the deletion passes after its change to the new condition.

### U4. Documentation and permanent copy

- **Goal:** Make the record usable and part of the copies.
- **Requirements:** R9, R10, R11, and KTD7.
- **Dependencies:** U2, U3.
- **Files:** `SCHEMA.md`, `docs/api.md`, `CLAUDE.md`, `scripts/record-export.sh`, `docs/runbooks/permanent-record-copies.md`, `cmd/horstreporter/record_scripts_test.go`.
- **Approach:**
  1. Document the tables, the packed format, the reader rule and its limits in `SCHEMA.md`.
  2. Correct the texts that say that the daily counts are deleted at a fixed age.
  3. Add the three tables to the export list and to the `GRANT` command of the runbook, with the order of KTD7.
  4. Add the warning about an older program version to the runbook.
- **Test scenarios:**
  - The table names in the export script contain each table that `station_record.go` creates.
- **Verification:** A reader can decode the example value in `SCHEMA.md` by hand and gets the documented counts.

---

## Verification Contract

| Check | Command | Units |
|---|---|---|
| Go tests | `go test ./...` | all |
| Tests with Postgres | `HORST_TEST_POSTGRES_DSN=... go test ./cmd/horstreporter -run 'Station\|Prune\|Record'` on a scratch database, never on the live one | U2, U3 |
| Go coverage floor | `npm run test:go:coverage` | all |
| Go static check | `go vet ./...` | all |
| Script syntax | `bash -n scripts/record-export.sh` | U4 |

The repository has no working CI, so these local runs are the only check.
If the deployment is on 3 January 2027 or later, `/api/stats` must show `last_stored_month` 2026-12 within 65 minutes.

---

## Definition of Done

- All requirements R1 to R11 have a passing test or a documented check.
- The tests with Postgres ran, and none of them was skipped.
- The pull request states the measured time and size of a full month.
- The size is inside the limit of the success criteria.
- No callsign, export file or measurement file is in the change.
- No code of abandoned attempts is left in the change.
