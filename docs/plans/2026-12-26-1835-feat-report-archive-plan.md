---
title: Report Archive - Plan
type: feat
date: 2026-12-26
topic: report-archive
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# Report Archive - Plan

## Goal Capsule

- **Objective:** The operator can answer a new question about any past day, and knows for that day whether missing reports mean a quiet band or a technical gap.
- **Means:** The server writes one compressed file with all reports of a day, and a machine at home keeps the files for good.
- **Product authority:** The operator of HorstReporter. This plan covers ideas 1 and 6 of the ideation document. It also settles that ideas 3, 4 and 5 need no storage of their own. The repair of the permanent record is not active scope.
- **Open blockers:** None.

---

## Product Contract

### Summary

Each finished day of PSKReporter reports goes into one compressed file, together with a record of the gaps of that day.
The server keeps each file for 60 days, and a machine at home fetches the files and keeps them for good.

### Problem Frame

The server receives about 35 million reports a day and keeps each one for 6 days.
In the database, one day needs about 8.8 GiB, so a longer time does not fit on the server.
After 6 days, only summaries remain, and a summary answers only the questions that it was made for.
No public archive with all PSKReporter reports was found.

A second problem appears in every comparison of old data.
The program counts lost reports and the delay of the feed only in memory, and a restart deletes these numbers.
Later, a half hour with few reports can be a closed band, a broken feed or a restart, and the stored data do not show which one.

### Key Decisions

- **Every PSKReporter report is kept.** (session-settled: user-directed — chosen over summaries only, over both, and over special days only: later questions stay possible, and the summaries can be calculated from the files.) Governs R1.
- **Callsigns stay readable.** (session-settled: user-directed — chosen over a secret code for each station, with and without its country: plain callsigns are the easiest to use.) Governs R2, R14.
- **The exact frequency is not kept.** (session-settled: user-directed — chosen over the exact and over a rounded frequency: it adds little for band conditions and needs more space.) Governs R2.
- **The files live on a machine at home.** (session-settled: user-approved — the same place as the copies of the permanent record, chosen there over a rented storage and the second volume of the server.) Governs R9.
- **Attendance, distances and field pairs are calculated from the files.** (session-settled: user-approved — chosen over permanent tables for ideas 3, 4 and 5: the files contain all their input.) Governs R13.
- **WSPR and RBN are not in the files.** (session-settled: user-approved — chosen over one archive for all sources: both have public archives.) Governs R1.

### Requirements

**Daily files**

- R1. The server writes one file for each UTC day with every PSKReporter report that it stored for that day.
- R2. Each report has its time in seconds, band, mode, signal value, and the callsign and square of both stations as the server stored them.
- R3. The file of a day is ready at most two days after the end of that day.
- R4. A file counts as good only when its number of reports for each band equals the number in the database.
- R5. The server deletes the raw reports of a day only after R4 is true for that day, except as R7 states.
- R6. The server keeps each good file for 60 days.
- R7. If the data volume is 90% full, the server deletes raw reports at the normal age without waiting for R4, and the gap record names the loss.
- R8. The files can be read with common free tools, without HorstReporter and without its database.

**Files at home**

- R9. The home machine fetches each new file, makes sure that it arrived complete, and keeps it for good.
- R10. The access of the home machine can read the files and nothing else, and it cannot delete them.
- R11. The status data of the app shows the last day that arrived at home.
- R12. An interrupted transfer continues at the next run, and it never replaces a complete file.
- R13. A documented example calculates each of the summaries of ideas 3, 4 and 5 for one day from the files.
- R14. The files and the gap records do not go into a public repository or to a public address.

**Gap record**

- R15. For each quarter of an hour and each source (PSKReporter, RBN and WSPR), the server records how many reports arrived, how many it stored, and how many it lost.
- R16. For the same quarter of an hour, it records the typical delay of the feed.
- R17. It records each start and stop of the program, with the program version.
- R18. A quarter of an hour without a running program appears as a gap and not as zero reports.
- R19. The server never deletes the gap record, and each daily file comes with the part for its day.

### Key Flows

- F1. A normal day
  - **Trigger:** A UTC day is over, and its late reports arrived.
  - **Steps:** The server writes the file, compares it with the database, and adds the gap record. The home machine fetches the file. The server deletes the raw reports at the normal age and the file after 60 days.
  - **Covered by:** R1, R3, R4, R5, R6, R9, R19
- F2. The home machine was off
  - **Trigger:** The home machine starts after an absence.
  - **Steps:** It fetches all files that it does not have yet, up to 60 days back.
  - **Covered by:** R6, R9, R12

### Acceptance Examples

- AE1. **Covers R4, R5.** **Given** a file with fewer reports than the database, **when** the raw reports reach the age of 6 days, **then** the server keeps them and writes the file again.
- AE2. **Covers R6, R9.** **Given** a home machine that was off for three weeks, **when** it starts again, **then** all days of these weeks arrive.
- AE3. **Covers R7.** **Given** a day without a good file and a data volume that is 90% full, **when** its raw reports reach the age of 6 days, **then** the server deletes them, and the gap record says that this day has no file.
- AE4. **Covers R15, R18.** **Given** a restart that takes 10 minutes, **when** the operator looks at this day a year later, **then** the gap record shows the stop, the start and the affected quarter hours.
- AE5. **Covers R12.** **Given** a transfer that stops in the middle, **when** the home machine runs again, **then** it finishes the file and does not count it as complete before that.

### Success Criteria

- A test with one full day shows the real size of a file before the server starts to write files each day.
- Writing a file does not make the live app slower for its users in a noticeable way.
- For one day, the numbers of an example from R13 are equal to the same numbers calculated from the database.

### Scope Boundaries

**Deferred for later**

- Files for RBN, if its public archive does not contain the squares of the stations.
- Charts or pages in the app that use the old files.
- Permanent tables for the summaries of ideas 3, 4 and 5 on the server.

**Not part of this work**

- Solar flux, magnetic index and X-ray values. The plan assumes that public archives still offer them later.
- Modes other than FT8 and FT4, because the server does not store them.
- Reports from before the first day that the server still holds.
- The copies of the permanent tables, which belong to the repair plan.

<!-- ce-section: work-relationships -->
### How This Work Fits Together

This plan covers the reports themselves and the record of their gaps.
The list below is the current understanding and not a fixed roadmap.

- **[Repair of the permanent record](2026-12-26-1830-fix-permanent-record-plan.md) (ideas 2 and 7).** Can proceed independently of this plan, and has a deadline on 5 January 2027. Shares the home machine and the way it fetches data.
- **Attendance, distances and field pairs (ideas 3, 4 and 5).** Depend on this plan, because they are calculated from its files. They have no deadline after this plan is live.

### Dependencies / Assumptions

- The size of 36 GB a year is an estimate from three half hours with all sources. It rests on 2.8 bytes for each report.
- The server then holds about 6 GB of files. The data volume of 98 GB was 39% full on 26 December 2026, and the raw reports grow to about 53 GiB.
- The home machine runs at least once in 60 days and has space for several years.
- The files are personal data. They show who was active, where and when, and some stations report their position very exactly. An encrypted disk at home is recommended.
- PSKReporter is assumed to accept private long-term storage of its data. Nobody checked its conditions of use yet.
- The files contain what the server stored. The gap record shows reports that were lost inside the server, but it cannot show reports that PSKReporter never sent.

### Outstanding Questions

**Deferred to Planning**

The section Planning Decisions answers these questions, except the last one.

- Which file format fulfills R8 with the estimated size.
- When the server writes the file, so that it does not collide with its other nightly work.
- What happens with reports that arrive after the file was written.
- How the app learns that a file arrived at home. The repair plan has the same question for its copies.
- Whether the conditions of use of PSKReporter allow this storage. This needs an answer before the first file goes home.
- Whether public archives still offer each solar and magnetic value for past years.

### Sources / Research

- [Ideation document](../ideation/2026-12-26-long-term-aggregates-ideation.html), ideas 1, 3, 4, 5 and 6, with sizes and limits.
- `cmd/horstreporter/dx_postgres.go:2520`: the deletion of raw reports, which has no condition except their age.
- `cmd/horstreporter/dx_postgres.go:1600`: the server drops the oldest waiting reports when the database is too slow, and only writes this to the log.
- `cmd/horstreporter/dx_postgres.go:690`: counters for lost entries, which live only in memory.
- `cmd/horstreporter/feed_lag.go:75`: the delay of the feed, also only in memory.
- `cmd/horstreporter/mqtt.go:179`: only FT8 and FT4 reports go further than the reception.
- wspr.live offers the WSPR reports since 2008, and the Reverse Beacon Network offers daily files.

---

## Planning Decisions

- **File format:** Parquet with Zstandard compression, one table with eight columns, in blocks of 15 minutes. DuckDB, Python and R read it. A compressed CSV file needs up to twice the space.
- **Size:** the raw reports of 23 December 2026 (32.0 million) need 151 MB, which is 4.7 bytes for each report. That is about 55 GB a year and about 9 GB on the server. The estimate of 2.8 bytes used a separate list of stations. One simple table is easier to read in later years, so the plan accepts the larger size.
- **Time of the work:** after 03:00 UTC, after the nightly work on the permanent tables. The work pauses as long as it runs.
- **Late reports:** the server counts the raw reports again 6 hours before their deletion. If the file misses reports, a new revision with its own name replaces it. A file is never replaced when the database holds fewer reports than the file.
- **Reports that were never stored:** the server compares each half hour with the count on arrival and writes a note into the day.
- **Arrival at home:** the home machine sends the checksum back, and the export script adds the day to a list. The app reads this list.
- **Gap record:** two small tables in Postgres (`ingest_quarters` and `program_runs`). The counts belong to the quarter of an hour in which a report arrived. The program now ends cleanly on a stop signal, so that it can store the waiting reports and the time of the stop.
- **Conditions of use:** on 26 December 2026, the terms of the feed (<http://mqtt.pskreporter.info/#terms>) allowed free use without a request and did not mention storage. They ask for a credit line and offer an answer on the mailing list. The operator decides before the first file goes home if this is enough.
- **Public archives of solar and magnetic values:** not examined. They are not part of this work.
