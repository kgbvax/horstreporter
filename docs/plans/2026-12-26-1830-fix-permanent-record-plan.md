---
title: Complete and Safe Permanent Record - Plan
type: fix
date: 2026-12-26
topic: permanent-record
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# Complete and Safe Permanent Record - Plan

## Goal Capsule

- **Objective:** The operator can compare propagation between years with complete counts, and the loss of the server does not delete this history.
- **Means:** The permanent record stores counts without an upper limit of 255, two small daily tables are no longer deleted, and a machine at home fetches copies.
- **Product authority:** The operator of HorstReporter. This plan covers ideas 2 and 7 of the ideation document. Ideas 1, 3, 4, 5 and 6 are not active scope.
- **Open blockers:** None.
- **Execution profile:** One pull request. The operator deploys it. The pull request does not change the live server.
- **Stop conditions:** Stop if a stored day cannot be proven equal to its daily table, or if an existing screen gives a different answer.
- **Deadline:** The work in R1 to R5 is live by 5 January 2027. After that date, the server deletes one complete day each night, starting with 21 November 2026.

---

## Product Contract

### Summary

Every day that the server still holds in full goes into the permanent record again, this time with complete counts.
The two small daily tables stay for good.
A machine at home fetches a copy of all permanent tables at least once a week and keeps one copy for each month.

### Problem Frame

HorstReporter keeps one permanent table for comparisons over months and years.
It counts the reports for each square, band, region and half hour.
A report counts once at each of its two ends, so the counts are higher than the number of reports.
Each count stops at 255.

On 21 December 2026, the complete counts add up to 64.8 million, and the permanent table kept 32.4 million of them.
Only 7% of the cells reached the limit, but these are the busy cells.
A comparison of two busy winters shows the same value for both, although one winter had twice the reports.

| Band | Share of the counts kept on 21 December |
|---|---|
| 160m | 82% |
| 80m | 51% |
| 60m | 86% |
| 40m | 41% |
| 30m | 74% |
| 20m | 39% |
| 17m | 72% |
| 15m | 78% |

The complete counts exist only in a daily table that the server deletes after a fixed number of days.
Two other small tables, with the daily reports for each region and source, share this deletion rule.
All permanent tables exist once, on the system disk of the server.
No backup job was found on the server or in the repository.

### Key Decisions

- **The daily counts stay for 45 days until the repair is live.** (session-settled: user-directed — chosen over 60 days and over the old 35 days: 45 days stops the loss and uses less disk space than 60.) Live since 26 December 2026. Governs R6.
- **A machine at home holds the copies.** (session-settled: user-directed — chosen over a rented Hetzner storage and over the second volume of the server: it costs no extra fee and is separate from the hosting account.) Governs R9, R10.
- **The home machine fetches, and the server does not send.** (session-settled: user-approved — chosen over a server that sends: the server gets no access to the home network.) Governs R10.
- **Days before 21 November 2026 stay cut off and get a mark.** (session-settled: user-approved — chosen over a silent mix: their complete counts no longer exist.) Governs R4.
- **The propagation screens do not change.** (session-settled: user-approved — chosen over new charts in the same work: the repair has a deadline.) Governs R7.

### Requirements

**Complete counts**

- R1. The permanent record stores the complete count for each cell, also above 255.
- R2. It stores the complete count for each of the six signal classes.
- R3. Every PSKReporter day that the server still holds in full is stored again with complete counts, and the sum of each stored day equals the sum in the daily table.
- R4. A reader of the record can tell for each day and source whether its counts are complete or cut off.
- R5. The repair of a day can run again without counting a report twice.
- R6. After R3 is proven for all available days, the daily counts go back to 35 days.
- R7. The existing screens and MCP tools give the same answers as before, apart from small rounding differences in the signal shares.
- R8. The repair pauses before the system disk is 90% full, and the live service continues to run.

**Copies**

- R9. The copies contain the permanent tables that are named under Definitions.
- R10. The home machine fetches a copy at least once a week, with an access that can only read these tables.
- R11. A new copy counts only when it is complete and readable. A failed copy never replaces a good one.
- R12. The home machine keeps the first good copy of each month for good, with its date.
- R13. The status data of the app shows the age of the last good copy.
- R14. A written procedure explains how to restore the tables from a copy, and it was carried out once on a separate database.

**Daily region tables**

- R15. The server no longer deletes the two small daily tables for regions and sources.
- R16. The figures that use these tables continue to use the same number of past days as today.

### Definitions

- **Cell:** one square, band, region and half hour of one day.
- **Cut off:** a count that stopped at 255.
- **Permanent tables:** the four Almanac tables (counts, activity, received reports and lost days), the new table with the complete days, the two baseline tables, the two daily region tables, the callsign locators, the solar series of the propagation lab, and the metadata table that explains them.

### Acceptance Examples

- AE1. **Covers R1, R3.** **Given** 21 December 2026 with complete counts of 64.8 million, **when** the repair stores this day again, **then** the permanent record contains 64.8 million for it and not 32.4 million.
- AE2. **Covers R4.** **Given** November 2026, **when** a reader opens the record, **then** the days 1 to 20 are marked as cut off and the days 21 to 30 as complete.
- AE3. **Covers R5.** **Given** a day that was already repaired, **when** the repair runs for it again, **then** the stored counts do not change.
- AE4. **Covers R11.** **Given** a good copy from last week, **when** the connection breaks during a new copy, **then** the good copy is still there and its age continues to grow.
- AE5. **Covers R12.** **Given** the first copies of January and February, **when** the baseline tables of both are compared, **then** the difference is the distance and signal histogram of the time between them.
- AE6. **Covers R16.** **Given** a daily region table that holds 200 days, **when** a figure needs the normal level of the last weeks, **then** it gives the same answer as with a table of 35 days.

### Success Criteria

- No day from 21 November 2026 on is cut off in the permanent record.
- The restored tables of R14 have the same row counts and totals as the copy.

### Scope Boundaries

**Deferred for later**

- New charts that compare months or years.
- A message to the operator when the copies stop. R13 shows the age but does not alert.
- A new import of the WSPR history around JO32, which is also cut off. The public archive wspr.live still holds the source data.

**Not part of this work**

- A repair of the days from 24 August to 20 November 2026.
- A copy of the raw reports, which belongs to idea 1.
- A backup of the complete server.

<!-- ce-section: work-relationships -->
### How This Work Fits Together

This plan covers the repair and the protection of what the server already keeps.
The list below is the current understanding and not a fixed roadmap.

- **Raw reports in daily files (idea 1).** Can proceed independently of this plan. Shares the machine at home, and needs about 36 GB there for each year.
- **Attendance, distances and field pairs (ideas 3, 4 and 5).** Depend on the decision about idea 1, because all three can be calculated later from its files. Still to decide.
- **Record of gaps and solar context (idea 6).** Can proceed independently of this plan. Shares the mark of R4 as one of its entries.

### Dependencies / Assumptions

- The home machine runs at least once a week, has several GB of free space, and can reach the server.
- The copies contain callsigns with their squares, so they are personal data and stay out of public places.
- A test dump of the permanent tables stopped after one minute at 0.3 GB. The full size of one copy is an estimate of 0.4 to 0.6 GB.
- The system disk was 83% full on 26 December 2026, with 13 GB free.
- An older program version cannot read the new format. It treats the changed months as empty, and it does not overwrite them.
- The baseline tables have no dates and contain some corrupt counts from an earlier bug. A monthly difference must skip those rows.
- The table for the baseline of areas was emptied on 3 September 2026. A second reset makes the difference between two copies invalid.

### Sources / Research

- [Ideation document](../ideation/2026-12-26-long-term-aggregates-ideation.html), ideas 2 and 7, with the measurements for 21 December.
- `cmd/horstreporter/almanac_sparse.go:24`: one byte for each count, which stops at 255. The signal classes are scaled to one byte.
- `cmd/horstreporter/almanac_fold.go:119`: the limit also applies while a day is collected.
- `cmd/horstreporter/almanac_season_store.go:403`: an existing function stores a day again and replaces its old values.
- `cmd/horstreporter/almanac_snr_backfill.go`: an earlier repair of the same kind, with progress marks.
- `cmd/horstreporter/dx_postgres.go:2664`: the deletion of the two daily region tables with the shared limit.
- `cmd/horstreporter/wspr_climatology.go:409` and `cmd/horstreporter/prop_baseline.go:494`: both readers already limit their query to a range of days.

---

## Planning Contract

Product Contract unchanged, except that the definition of the permanent tables now names two more tables (KTD3, KTD7). Its open questions are answered by KTD3, KTD4, KTD5 and KTD7.

### Key Technical Decisions

- KTD1. **A third version of the stored format holds counts of any size.** Counts and signal classes become variable-length numbers. The old versions stay readable, and each fold writes the new version.
- KTD2. **Readers get the complete count and the same scaled signal classes as today.** The decoder scales the classes when it reads them, with the existing function. The screens then give identical answers (R7), and a second decoder gives the complete classes.
- KTD3. **The mark is a permanent table with one row for each proven day and source.** A day gets its row in the same transaction that stores it, and only after the stored sum equals the daily sum (R3, R4). A day without a row is cut off or not proven. A single start date was rejected, because a skipped day in the middle must stay visible.
- KTD4. **The repair works on one day at a time, oldest first, and cleans the table after each day.** It uses the existing function that stores a day again. A repair of whole months writes less, but it needs more memory than this server has free. The cleaning (Postgres `VACUUM`) lets the next day reuse the space.
- KTD5. **The home machine uses SSH with one fixed command.** The key can start only the export script. The script runs as its own user with a database role that reads only the named tables. After a good transfer, the home machine reports the checksum, and the server compares it with the one it sent. A web endpoint was rejected, because it adds a secret and a large download to the public service.
- KTD6. **The copy is a compressed SQL text file.** The home machine can prove that it is complete with `gzip` and the last line of the file, without an installed Postgres.
- KTD7. **The copy also contains the solar series table of the propagation lab.** It is small and nothing deletes or rebuilds it. The large frozen table `proplab_cell_buckets` stays out.
- KTD8. **A partly deleted day is never repaired.** The table `almanac_ingest_slots` holds the uncut sum of each half hour. If the daily table differs from it in one half hour, the repair skips the day and keeps the old values. The repair also refuses days that are not final, and rows that it cannot read.
- KTD9. **The nightly deletion waits for the repair.** It keeps a day that the repair can still use, for 14 days at most and not on a disk that is over 95% full.
- KTD10. **The nightly storing never stops for a missing proof.** It stores the day without the mark. Only the repair rolls back. Otherwise, one bad day would block all later days.

### High-Level Technical Design

```mermaid
sequenceDiagram
  participant H as Home machine
  participant S as Export script (own user)
  participant D as Postgres (read-only role)
  participant A as HorstReporter
  H->>S: SSH: dump
  S->>D: read the named tables in one snapshot
  S-->>H: compressed SQL, checksum kept on the server
  H->>H: test the file, then rename it
  H->>S: SSH: done with checksum
  S->>S: compare, then write the status file
  A->>A: status data shows the age of the last good copy
```

### Assumptions

- The database user of the app owns the permanent tables, so it can run `VACUUM` on them. If it cannot, the repair logs this and continues.
- The WSPR layer keeps its cut-off history and gets no marks, so R4 reads it as "not proven". A later import writes complete counts.
- Days stored before 23 December 2026 carry an older fault in the signal shares of busy cells. The repair corrects them, so these shares can change by more than a rounding difference.
- On five tested days (21 and 26 November, 8, 21 and 24 December), the daily sum was equal to the uncut total.

### Risks

- If the operator goes back to an older version, that version cannot store new days for months in the new format. It then keeps the daily data and reports an error. The deploy notes name this.
- The export reads about 2 GB from the database. It runs with low priority.

---

## Implementation Units

### U1. Complete counts in the stored format

- **Goal:** Store and read counts of any size.
- **Requirements:** R1, R2, R7; KTD1, KTD2
- **Dependencies:** none
- **Files:** `cmd/horstreporter/almanac_sparse.go`, `cmd/horstreporter/almanac_fold.go`, `cmd/horstreporter/almanac_season_store.go`, `cmd/horstreporter/almanac_wspr_backfill.go`, `cmd/horstreporter/almanac_sparse_test.go`, `cmd/horstreporter/almanac_fold_test.go`
- **Approach:** The day fold keeps only the non-empty cells of a key, so that wider numbers do not need more memory. Replacing a day copies the other days of the row unchanged.
- **Test scenarios:**
  - A cell with 100,000 reports survives storing and reading.
  - Signal classes above 255 survive in the complete decoder and read as before in the scaled one.
  - Rows of version 1 and 2 stay readable, and replacing one day keeps their other days.
  - Storing a day twice gives identical bytes.
  - Damaged rows of version 3 are rejected without a partial result.
  - The scaled answer of a day is the same from version 2 and version 3.
- **Verification:** All existing Almanac tests pass.

### U2. Proof and mark for each day

- **Goal:** Record which days are complete.
- **Requirements:** R3, R4, R5; KTD3, KTD8
- **Dependencies:** U1
- **Files:** `cmd/horstreporter/almanac_season_store.go`, `cmd/horstreporter/almanac_record_repair_test.go`
- **Approach:** After storing a day, read its rows again inside the transaction and compare the sum. Then write the mark.
- **Test scenarios:**
  - Covers AE1. A day with cells above 255 gets the complete sum and a mark.
  - Covers AE2. A month with old and new days shows marks only for the new days.
  - Covers AE3. A second repair changes nothing.
  - A partly deleted day keeps its old values and gets no mark.
- **Verification:** The tests run against a real Postgres.

### U3. Repair of the available days

- **Goal:** Bring all days that are still complete into the new format, without help from the operator.
- **Requirements:** R3, R5, R8; KTD4, KTD8
- **Dependencies:** U2
- **Files:** `cmd/horstreporter/almanac_record_repair.go`, `cmd/horstreporter/almanac_record_repair_test.go`, `cmd/horstreporter/main.go`, `cmd/horstreporter/server.go`
- **Approach:** Start in the background after the server start. Take all stored days without a mark, oldest first. Pause between days and while the disk is 88% full, so that one more day stays below the 90% of R8. The status data shows the progress.
- **Test scenarios:**
  - Only days without a mark are repaired, oldest first.
  - With a disk at 88%, no day is written, and the repair continues when space is free.
  - A failed day does not stop the other days, and it is reported.
  - A restart continues with the remaining days.
- **Verification:** A rehearsal with real days on a separate database.

### U4. Keep the daily region tables

- **Goal:** Stop the deletion of the two small tables.
- **Requirements:** R15, R16
- **Dependencies:** none
- **Files:** `cmd/horstreporter/dx_postgres.go`, `cmd/horstreporter/main.go`, `cmd/horstreporter/dx_postgres_test.go`
- **Test scenarios:**
  - A cleanup deletes only from the large daily table.
  - Covers AE6. The normal level is the same with 35 and with 200 stored days.
- **Approach:** The start of the app copies one table into the other. This copy now takes only the newest days, so that the start does not get slower each year.
- **Verification:** The readers of both tables have a fixed range of days.

### U5. Copies on the home machine

- **Goal:** Give the operator a weekly copy and its age.
- **Requirements:** R9, R10, R11, R12, R13, R14; KTD5, KTD6, KTD7
- **Dependencies:** U2
- **Files:** `scripts/record-export.sh`, `scripts/record-fetch.sh`, `cmd/horstreporter/record_copy.go`, `cmd/horstreporter/record_copy_test.go`, `cmd/horstreporter/record_scripts_test.go`, `cmd/horstreporter/server.go`, `cmd/horstreporter/main.go`, `docs/runbooks/permanent-record-copies.md`
- **Test scenarios:**
  - Covers AE4. A broken transfer leaves the good copy and the status as they were.
  - A wrong checksum is not accepted as a good copy.
  - Any other command over the key is refused.
  - The first copy of each month stays, and only old weekly copies go away.
  - The status data shows the age, and shows nothing if there is no copy.
- **Verification:** The restore procedure was carried out once on a separate database, and row counts and totals agree.

### U6. Documentation

- **Goal:** Explain the new format, the mark, the status data and the deploy steps.
- **Requirements:** R4, R6, R14
- **Dependencies:** U1 to U5
- **Files:** `docs/api.md`, `docs/runbooks/permanent-record-copies.md`, `docs/runbooks/almanac-fold-rollout.md`, `CONCEPTS.md`
- **Test expectation:** none, because it is documentation only.

---

## Verification Contract

| Check | Command | Applies to |
|---|---|---|
| Backend tests | `go test ./...` | all units |
| Tests with Postgres | `HORST_TEST_POSTGRES_DSN=... go test ./cmd/horstreporter -run 'Almanac\|Record'` | U2, U3, U5 |
| Static checks | `go vet ./...` and `bash -n scripts/record-*.sh` | all units |
| Rehearsal | repair of real days in a separate database | U3 |
| Restore | the runbook, on a separate database | U5 |

---

## Definition of Done

- All requirements except R6 and the live part of R3 are met by the pull request. These two happen after the deploy, and the runbook describes them.
- The rehearsal shows the complete sum for each repaired day.
- The pull request contains no unused code from rejected attempts, no secrets and no report data.
