---
title: Busy or Better - Plan
type: feat
date: 2026-12-26
topic: busy-or-better
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# Busy or Better - Plan

## Goal Capsule

- **Objective:** An operator who looks at HorstReporter knows how well stations nearby get out on each band, and why a path shows nothing.
- **Means:** A background counter stores station counts per half hour (KTD1, KTD4). The band word compares reports per station with normal (KD1, KTD3). Empty cells in the band and region table give a reason (KD3, KTD9).
- **Product authority:** The operator who asked for it. The decisions below come from that dialogue. The other chosen ideas are context and not active scope.
- **Authority order:** A requirement (R) wins over a technical decision (KTD). A technical decision wins over a unit (U). Acceptance examples illustrate and never change a rule.
- **Execution profile:** Three pull requests, because each day without collection is lost.
  - PR1 holds the collection and storage alone. It must reach production before the rest is ready.
  - PR2 holds the band word, switched off, and the reasons in empty cells.
  - PR3 switches the word on. It waits for a test on days that no limit was chosen from.
- **Who finishes:** The implementer opens each pull request with its checks done. The operator merges, deploys, and exports the days for the last test.
- **Stop conditions:**
  - The replay of the empty cells gives more than 10% wrong "closed" cells in total. Then stop before the merge of PR2 and report the numbers.
  - The replay of the word fails (U9). Then the switch stays off and the operator decides.
  - The counter needs more than 20 MB of memory, or measurably delays the ingest. Then stop before the merge of PR1.
  - A unit needs a change to a present field or to a spoken-call rule. Then stop, because R18 and KD5 forbid it.
- **Open blockers:** None.

---

## Product Contract

### Summary

The band word and the "times normal" number describe how well stations do, and a short note describes the crowd.
Each band keeps its present word until HorstReporter knows the normal number of stations for that time of day.
A band with few stations in the area keeps its present word for good.
An empty cell in the band and region table says "closed" or "nobody there" when the reports support it.

### Problem Frame

Each band in the Conditions dock has a word such as "lively" or "quiet" and a number such as "×2.4".
Both come only from the number of reports, compared with the usual number for that time of day.
A holiday or a contest puts more operators on the air, and the band then looks better although the path did not change.
A crowd can also hide a loss, because more stations with fewer reports each give the same total.

Saved reports from December 2026 show how far the total and the number per station can differ.
The table compares single half hours for the 6×6 block of squares that the app uses for JO32. This block is fixed and goes from JN08 to JO53.
These half hours were selected because they show the difference. They do not prove a formula.
"Counted stations" are stations that were heard at least twice in the half hour.

| Band and half hour (UTC) | Sent reports in total | Counted stations | Sent reports per counted station | Possible reading |
|---|---|---|---|---|
| 80m, 08:00 to 08:30, 23 to 24 December | +34% | 54 to 64 (+19%) | 189 to 214 (×1.13) | No clear change per station |
| 20m, 08:30 to 09:00, 22 to 25 December | +1% | 121 to 152 (+26%) | 129 to 104 (×0.81) | A crowd and a possible small loss that the total hides |
| 2m, 18:00 to 18:30, 22 to 25 December | +170% | 43 to 50 (+16%) | 27 to 62 (×2.33) | A real improvement |

The 80m row also shows a trap.
With every station counted, the crowd grew by 64% and the number per station fell to ×0.82.
That picture is mostly an effect of one receiver. Of the 92 stations on 24 December, 28 were heard only once, and one receiver reported 22 of these 28.
The 20m row is weak evidence. The 23 stations present in both half hours show almost no loss (×0.95).
No saved half hour in the notes proves that only the crowd grew.

An empty cell in the band and region table has a similar problem.
It is blank if the path is closed, and it is also blank if nobody is active at the far end.
The operator cannot tell if a call in that direction is pointless or only early.

### Key Decisions

- KD1. **The band word describes how well stations do.** The operator wants to know if a band is worth the time. Governs R1, R2, R3. (session-settled: user-directed — chosen over keeping the activity word with a reason, and over two words side by side: a crowd must not make a band look better)
- KD2. **Each band keeps its present word until its new normal is ready.** The operator accepts that two meanings exist side by side for some weeks. Governs R6, R7, R8. (session-settled: user-directed — chosen over an additional live station count, and over no word until ready: nothing gets lost during the first weeks)
- KD3. **Empty cells are part of this work.** Governs R10 to R15. (session-settled: user-directed — chosen over a separate later piece: the operator wants both parts together)
- KD4. **A blank cell is better than a wrong reason.** Governs R12, R13. (session-settled: user-approved — chosen over a reason in every empty cell: weak proof makes the word "closed" worthless)
- KD6. **All looks of the table show the reasons.** Governs R15. (session-settled: user-directed — chosen over the Day and Trend looks only: the default look would otherwise hide them)
- KD5. **The rules for Horst-Kevin's spoken calls do not change yet.** The new number needs some weeks of use first. Governs R5. (session-settled: user-approved — chosen over a change of all users of the number at once: a wrong limit would make him call too often or never)
- KD7. **A band in a thin area keeps its present word for good.** Most areas of the world never have enough stations for the new number. Governs R3, R7, R8. (session-settled: user-directed — chosen over "too few stations to judge" in every thin area: the operator there would lose a word that works today)

### Requirements

**Band word**

- R1. The band word and the "times normal" number compare sent reports per transmitting station near the operator with the usual value for that hour.
  - Only stations that are heard at least twice in the 30 minutes count, and only their reports count.
  - Both values cover 30 minutes, whatever time range the operator selected.
  - The word changes at ×1.4 or more and at ×0.71 or less.
- R2. A short note under the word appears when clearly more or clearly fewer stations than usual are heard. Clearly means at least 25% more or at least 20% fewer of the stations counted in R1. The note speaks of stations that are heard, not of stations on the air.
- R3. When there are usually enough stations and now there are not, the row says that there are too few stations to judge. If the usual number is high and stations near the operator still report others on that band, the row says that the band is weak.
  - Enough means at least 20 of the stations counted in R1.
  - High means at least 40, so that a fall below 20 is at least a halving.
- R4. After the switch in R7, the row details show the reports per station, the usual value, and the number of stations now and usually. They also show the total of reports. The row itself then shows only the number per station and no total. Before the switch, neither shows a number of stations.
- R5. The AI assistant answers and Horst-Kevin's panel line follow the new word wherever they show it. The phone app follows with its own later release. The rules that start Horst-Kevin's spoken calls stay on the present report counts.

**First weeks**

- R6. HorstReporter starts to store the station counts for all areas as soon as this work is live.
- R7. A band keeps its present word and number for a time of day in each of these cases. It changes the meaning without an action by the operator.
  - Fewer than 10 good days of station counts exist for that time of day.
  - There are usually fewer than 20 of the stations counted in R1. In a thin area this stays so for good.
  - The reports of the last 30 minutes are not complete, for example after a restart of the server.
- R8. The row details say which meaning applies to the band, and why a band still has its present word. The legend describes both meanings while they exist side by side.
- R9. The AI assistant answers also say which meaning applies to each band. Where the assistant ranks bands or compares areas, it uses all reports for each entry.

**Empty cells**

- R10. An empty cell says "closed" when all of these conditions are true on that band:
  - At least 5 different stations were active at each end in the last 30 minutes. Each source counts, and a station counts if it transmits or reports.
  - No report of any source connects the 7×7 squares around the operator with the region in the last 60 minutes. HorstReporter holds complete reports for at least 45 of these minutes.
  - The path usually has less than one report per half hour, in this and in the next half hour.
- R11. An empty cell says "nobody there" when no station of the far region was heard in the last 30 minutes. At least 5 stations near the operator must be active in the same time. The reports of these 30 minutes must be complete. The explanation says "no stations heard now" and does not say that nobody is on the air.
- R12. In all other cases the empty cell stays blank. This includes too few active stations near the operator, only a few active stations in the far region, and a path without a usual value.
- R13. When the report feed is late or broken, no cell gets a reason. The same applies after a gap in the reports of the last 30 minutes, and when HorstReporter does not know the square of the operator.
- R14. A cell that is already marked as silent keeps its mark and never says "closed". It says "nobody there" if R11 applies.
- R15. The reasons are visibly quieter than the cells with reports.
  - In the Day and Trend looks, a small mark in the cell stands for the reason.
  - In the "vs Normal" look, a quiet text line under each band names its closed regions and the regions with nobody there.
  - A visible legend line gives both reasons in words. It says that "closed" refers to digital and CW reports, not to SSB.
- R21. The word "closed" has one meaning. Horst-Kevin's panel and the AI assistant do not call a path closed that is usually open at this hour.

**Limits**

- R16. The handling of each incoming report stays free of new memory allocations.
- R17. The new counts fit into the memory and disk space that the production server has free. The estimate is below 10 MB of memory and below 0.3 GB of disk space (KTD4).
- R18. The present fields of the interface for the activity and its level keep their meaning, all reports. The number per station and its word are additional fields. The program 75auto, the band score and the call rules continue to read the present fields.
- R19. The row details and the reasons can be reached with a tap and with the keyboard, not only with a mouse pointer.
- R20. The new word replaces the present one only after the first test in the Success Criteria. Until then it is switched off for all users.

### State of a Band Row

```mermaid
flowchart TB
  A[Band at this time of day] --> B{10 good days, live data complete?}
  B -->|no| C[Present word, all reports]
  B -->|yes| T{Usually 20 stations or more?}
  T -->|no| C
  T -->|yes| D{20 stations or more now?}
  D -->|yes| F[New word, per station]
  D -->|no| J{Usually 40 or more, and others still reported?}
  J -->|yes| K[Band is weak]
  J -->|no| E[Too few stations to judge]
  F --> G{Clearly more or fewer stations?}
  G -->|yes| H[Add the crowd note]
  G -->|no| I[No note]
```

### State of an Empty Cell

```mermaid
flowchart TB
  A[Cell without reports] --> B{Feed on time and complete?}
  B -->|no| X[Blank]
  B -->|yes| C{5 stations active near the operator?}
  C -->|no| X
  C -->|yes| D{Active stations in the far region}
  D -->|none| E[Nobody there]
  D -->|1 to 4| X
  D -->|5 or more| F{Any report in 60 minutes?}
  F -->|yes| X
  F -->|no| H{Path usually almost empty at this hour?}
  H -->|no or not known| X
  H -->|yes| G[Closed]
```

### Acceptance Examples

- AE1. Only the crowd grew
  - **Covers:** R1, R2
  - **Given:** A band has 60% more reports than usual, 70% more counted stations, and the usual reports per station.
  - **Then:** The word does not say "lively". The number is near ×1.0. The note says that more stations than usual are heard.
- AE2. A hidden loss
  - **Covers:** R1, R2
  - **Given:** A band has the usual total of reports, 29% more counted stations, and 32% fewer sent reports per station than usual.
  - **Then:** The number is near ×0.7 and the word says "quiet". The note says that more stations than usual are heard.
- AE3. The change between the meanings
  - **Covers:** R7, R8
  - **Given:** 20m has enough good days of station counts for this time of day, and 160m does not.
  - **Then:** 20m shows the new word and 160m shows its present word. The details of each row say which meaning applies.
- AE4. A closed path
  - **Covers:** R10
  - **Given:** At night, the path from the operator to Japan on 10m usually has less than one report per half hour. At least 5 stations are active on 10m at each end. No source has a report between the two in the last 60 minutes.
  - **Then:** The cell for 10m and Japan says "closed".
- AE5. A source that is switched off
  - **Covers:** R10, R12
  - **Given:** The operator shows only PSKReporter data, the cell is empty, and a WSPR report connects the two ends.
  - **Then:** The cell stays blank.
- AE6. Nobody at the far end
  - **Covers:** R11
  - **Given:** Many stations transmit near the operator, and no station of the far region was heard on that band in the last 30 minutes.
  - **Then:** The cell says "nobody there", and its explanation says "no stations heard now".
- AE7. A late feed
  - **Covers:** R13
  - **Given:** The PSKReporter feed is too late to judge the present time.
  - **Then:** No empty cell shows a reason.
- AE8. A thin area
  - **Covers:** R3, R7, R8
  - **Given:** 28 good days exist, and 40m usually has 6 counted stations in the area at this time of day.
  - **Then:** The row shows its present word from all reports. It does not say "too few stations to judge". The details say that the area usually has too few stations for the new number.
- AE9. A usual path without reports
  - **Covers:** R14, R21
  - **Given:** The path to North America on 20m usually has 40 reports per half hour, has none now, and many stations are active at both ends.
  - **Then:** The cell keeps its silent mark and does not say "closed". Horst-Kevin's panel does not call the path closed.
- AE10. A band that fails
  - **Covers:** R3
  - **Given:** 80m usually has 54 counted stations and now has 8. Stations near the operator still report others on 80m.
  - **Then:** The row says that the band is weak.

### Success Criteria

- The new word passes a test on saved half hours that no limit was chosen from. The change per station agrees in direction with the change for other stations. These are present in both half hours and are not part of the number.
  - The number agrees more often than the present number, and in at least two of three clear cases.
  - If it does not, the number is first corrected for new stations and for their time on the air.
- At most 10% of the "closed" cells on the saved days get a report of any source in the next 30 minutes. The time before is already part of the rule.
- After the switch, the operator can explain each band word from the row details alone, also on a phone.

### Scope Boundaries

**Deferred for later**

- A change of the rules for Horst-Kevin's spoken calls and for the "hot band" suggestions.
- A change of the band score that sorts the bands. It continues to use all reports.
- A live station count during the first weeks.
- Station counts per far region in the long-term record.

**Deferred to Follow-Up Work**

- A release of the phone app that reads the new fields. Its repository is not on this machine. Until then it shows the present word.
- One shared proof for the empty cells and for Horst-Kevin's missing paths. His proof counts beacon reports in the 3×3 squares, and the cells count stations in the live area.
- A text for a path that he lists as missing while the cell says "nobody there".

**Not part of this work**

- A physical cause for a good or bad band.
- A forecast.
- A correction for the number of listeners (see Dependencies and Assumptions).
- A score for a single path or a single station.

**Considered and not built**

- A catch-up from the raw reports in the database. A restart costs about one half hour of one day, and the median of many days hides it. Frequent restarts at the same hour change this decision.
- A start with the 4 days that the raw table holds now. These are holidays with a magnetic storm and an outage, so they are a bad normal.
- A guard for a stopped WSPR or RBN feed. In the test, about 10% of the wrong "closed" cells had no PSKReporter report. A failure that lasts for days changes this decision.
- A noise rule for the crowd note, such as a limit from the square root of the usual number. It contradicts AE2 for fewer than 48 stations. A note that flickers in use changes this decision.

<!-- ce-section: work-relationships -->
### How This Work Fits Together

This plan covers one area: the meaning of the band word and of an empty cell.
The areas below are the present understanding and not a fixed roadmap. Each one gets its own requirements.

- An agenda that knows about today
  - Can proceed independently of this work.
  - It uses the factor from all reports. A change to the number per station needs a new test first.
- A link for every view
  - Can proceed independently of this work.
- Horst-Kevin's calls with a score
  - Can proceed independently of this work.
  - Enables a later decision about his call rules, because it shows how often a call was right.

### Dependencies and Assumptions

- Station counts for the past do not exist. Raw reports are deleted after 4 days by default, so a normal needs new collection.
- Saved raw reports for 22 to 25 December 2026 exist outside the repository. They contain callsigns and locators and must not enter the public repository.
- The tests cover only these 4 holiday days, with a magnetic storm. They contain no ordinary working day and no summer day.
- The gain of the new number is real but modest. On independent stations it agreed in 66% to 78% of the clear cases, the present number in 61% to 76%.
  - The ranges cover four groups with 20 to more than 80 stations and 301 to 830 clear cases each. 50% is a coin.
  - The new number showed a clear opposite direction in 7% to 16% of these cases, the present one in 11% to 25%.
- Most of the world keeps the present word. In the saved days, 216 of 259 blocks never reached 20 stations on any band. But 54% of all station counts lie where there are at least 20. Both figures count every station, so the real coverage is smaller.
- The rule for "closed" was wrong in 5.4% of the cases in the 7 places that the limits came from. In 7 other places it was wrong in 4.0%. On 20m in the first 7 places it was wrong in 10.3%.
- "Nobody there" is true when it appears, but it does not last long. In 32% of the cases a first station was heard within 30 minutes.
- The number per station stays imperfect. When more stations listen, each transmitting station also gets more reports.
- Only stations that somebody hears are counted, so a bad band also lowers the number of stations. On 20m at 18:00, from 22 to 24 December, the stations heard fell by 40%, but the stations that reported others only by 22%. This count used a slightly shifted block.
- New stations often get fewer reports than regular ones. On 20m from 08:00 to 08:30, from 22 to 23 December, the number for all stations fell by 15%. The 31 stations present in both half hours stayed almost the same (+1%).
- Counts of distinct stations cannot be added or scaled across time. The stored counts must therefore cover the same 30 minutes as R1.
- Reports without a known locator cannot be assigned to a cell, so "closed" rests only on reports with known locators.
- The unit of comparison stays the 6×6 block of squares that the present number uses. The block is fixed, and the operator can be at its edge.
- SSB stations do not appear in the feeds.
- The production server had 21 GB of free disk space (72% used) on 26 December 2026. The app used 1.4 GB of memory, and about 2 to 3.6 GB were available.

### Sources / Research

- `docs/ideation/2026-12-26-horstreporter-improvements-ideation.html`: the idea and the first measurements behind it.
- `docs/plans/2026-12-25-2139-feat-horst-kevin-no-show-plan.md`: the plan of the present proof for a missing path.
- `cmd/horstreporter/dx_conditions.go`: the present number is live reports with an end in the block, sent and received, divided by expected reports. The live count of distinct stations covers the live area and not the block, so the numbers for R1 and R2 are new.
- `cmd/horstreporter/dx_postgres.go`: the stored normals hold report counts only, without a day.
- `cmd/horstreporter/no_show.go`: the present proof that a path is closed, for missing usual paths on 80m to 20m.
- `cmd/horstreporter/prop_intel_v2.go` and `static/wspr-matrix.js`: the table cells, the silent mark and the blank cells.
- `static/cond-now.js`: the band word and the number in the dock.
- `docs/performance.md`: the costs of a walk over the history, and the outage of 23 December.

---

## Planning Contract

**Product Contract preservation:** changed, on decisions of the operator and on measurements. All IDs are stable. R4, R6, R9, R15, R16, R18, R19 and all Key Decisions from KD1 to KD6 keep their meaning.

- R1, R2: the counted stations and the limits are now numbers, because the measurements answer the open questions.
- R3, R7, R8, KD7 (new), AE8 (new): a thin area keeps its present word for good.
- R3, AE10 (new): "enough" and "high" are now numbers.
- R5: the phone app needs its own release.
- R7: an incomplete live window also shows the present word.
- R10, R11, R12, R13, AE4, AE6: the proof has numbers, and "closed" needs a path that is usually almost empty.
- R14, AE9 (new): a silent cell never says "closed", because 47% of such cells had a report in the next 30 minutes.
- R17: a size estimate is added.
- R20: the word is switched off until the test passes.
- R21 (new): "closed" has one meaning in all places.
- AE1, AE2: they speak of counted stations, and AE2 names the word.
- Success Criteria 1 and 2: independent stations, and only the 30 minutes after the moment.
- The table in the Problem Frame uses the real block of the app and the new measure.

### Key Technical Decisions

- KTD1. **A background goroutine counts stations from `hub.history`.** It reads only new messages by sequence number through `Hub.windowFromLocked`, as `callLocatorWalker` does. The ingest path does not change (R16). A database query over raw reports is the rejected way: on 23 December raw rows for 16 whole half hours were lost while the app kept its counts. Governs R6, R16.
- KTD2. **One state serves the live number and the stored half hours.** Per block, band, role and station the counter keeps the reports of each minute for the last 75 minutes. A live window and a closed half hour are both a sum over 30 such minutes, so they count in the same way.
  - The counter uses the filter of the present regional count: PSKReporter, FT8 or FT4, both locators known, band in scope.
  - A station is a hash of its callsign. The counter keeps no callsign.
- KTD3. **The number comes from three sums that can be added across blocks and squares.** The sums are the stations `n`, the stations with exactly one report `n1`, and the sent reports `R`. The number is `(R - n1) / (n - n1)`, and the counted stations are `n - n1`. The mean of all stations is the rejected way, because one receiver alone adds many stations that are heard only once. In the worst tenth of the cases it adds 25% to 38% of all stations. The median is worse in the test and cannot be added. Governs R1, R2.
- KTD4. **Two new tables hold the closed half hours.**
  - `dx_station_halfhour` has one row per block, slot of day, band and UTC day. It holds `n`, `n1`, `R` and the number of stations that reported others.
  - `dx_station_halfhour_coverage` has one row per UTC day and slot of day. It holds the covered minutes, the world total at the close, and the world total when the half hour had just ended.
  - A covered half hour without a block row means zero stations. A missing coverage row means unknown.
  - One transaction writes the rows of a half hour. The first write wins, so a restart never replaces a complete half hour with a partial one.
  - The counter closes a half hour 15 minutes after its end, which is well inside the 60 minutes of history.
  - Governs R6, R17.
- KTD5. **The usual value is the median over the newest 28 good days, with at least 10 days.** 28 days are four of each weekday, follow the season, and match `fromHereNormalDays`. The rows stay 35 days under the present retention flag for region tables, so lost days have a reserve. A live window that touches two half hours gets the mean of the two medians, weighted by time. Governs R7.
- KTD6. **A half hour is good only if it is complete.** It needs 30 covered minutes, no overlap with the restart gap, and at least 60% of the median world total for its slot of day. The reader applies the 60% rule, so a later correction needs no new data. The live window is made of 30 full minutes and ends at the last full minute before `evalNowFor(now, 30)`. It needs no overlap with the restart gap or with the time before `liveHistoryCompleteSince`, and at least 60% of the usual world total. The rule of 30 covered minutes does not apply to its newest 3 minutes, because the feed is normally one or two minutes behind. If this proof fails, the band shows its present word (R7).
- KTD7. **The world total just after the end is stored to measure late reports.** Reports of the newest minutes arrive late, so a live window can read lower than a closed half hour. The saved days hold no arrival times. This one column shows the size of the effect before the switch, and nothing else can show it afterward. U9 uses it.
- KTD8. **The new values travel in a separate top-level list `station_bands` in `/api/dx_conditions`.** Entries in `bands[]` exist only for bands with a live report in the area, so a dead band has no entry there. The present fields do not change (R18).
  - The list has its own window: 30 minutes that end at `evalNowFor(now, 30)`, for each selected time range.
  - Each entry names its meaning, `per_station` or `all_reports`. For `all_reports` it gives the reason: `learning`, `few_stations` or `incomplete`.
  - `/api/hot_bands` carries the same list when the request has `include`, because Horst-Kevin reads only that endpoint. The list comes from the counter and not from the lite evaluation.
  - A compiled-in constant switches the list off. The server then omits it, and each client shows the present word (R20).
- KTD9. **The reasons travel in a separate opt-in list `cell_reasons` in `/api/prop_intel/v2`.** Several readers treat each entry of `cells[]` as a path with reports. The request parameter is `reasons=1`. The list is absent when the server cannot judge, and it is empty when no cell has a reason. Governs R10 to R14.
- KTD10. **The proof for "closed" uses the area index and one shared walk.** The reports of the 7×7 squares come from `area_index.go` with radius 3. The active stations per band and region are the same for all operators, so one walk per 20 seconds serves all requests, as `noShowWorldMemo` does. The walk keeps the full number of stations without a cap. Each request counts its near stations per band and region from the area index and subtracts them from the number of that region.
- KTD11. **The feed guard uses the limits of the no-show check.** A lag above 600 seconds, an estimate without measured arrivals, or a world total below 60% of its median gives no reasons. The guard reads `pskrFeedLag.estimate` directly, because `evalNowFor` reports a broken feed as lag 0. The median comes from `almanac_ingest_slots`, which has its history already. Governs R13.
- KTD12. **The usual value of a path comes from `fromHereNormalsFor`.** The server asks for the whole present half hour and for the next one. Both must be below 1.0. The squares are those of the live area, as in the measurement, and not the 7×7 squares of the silence test. A path without a row counts as zero when the normals of the area are loaded. Normals that are not loaded, or that have fewer than 10 days, give a blank cell. Governs R10, R12.
- KTD13. **Horst-Kevin's text changes in one phrase.** His panel says "closed" for paths that are usually open, and 51% to 53% of these had a report within 30 minutes. The phrase becomes "no reports" in English and German, and the assistant uses the same words. The server field `closed`, his sign and his call rules stay. Governs R21.
- KTD14. **The replay tests read saved days from a directory outside the repository.** The variable `HORST_STATION_REPLAY` names it. The directory has the layout of the saved export. `raw/<UTC hour>.csv.gz` has the columns of `dx_raw_spots`. `baseline/region-<day>.csv.gz` and `baseline/almanac_ingest_slots.csv.gz` give the usual values of the paths. The usual value of a replayed day comes from the days before it. The files of `HORST_NO_SHOW_REPLAY` hold counts only and cannot serve these tests. The tests print counts only and never a callsign or a locator of a station.

### Size Estimate for R17

| Item | Basis | Estimate |
|---|---|---|
| Counter state | 19,500 to 23,300 station entries per hour measured, 75 one-minute counts each | 5 to 10 MB of memory |
| Work per pass | 122 ns per report measured, a pass every 30 seconds | about 2 ms, and about 0.3 s once after a start |
| Block rows | 603 to 895 per half hour measured, mean 785 | about 38,000 rows per day |
| Rows after 35 days | 38,000 rows per day | about 1.3 million rows, 0.15 to 0.3 GB with indexes |
| Write queue during a database outage | at most 48 half hours | below 10 MB of memory |

The row counts come from 10 complete half hours of 22 December. The sizes per row are estimates, and nothing was measured on the production database.
The production disk has about 6 GB until 80% use, which is the limit of the present disk guard.

### High-Level Technical Design

The first diagram shows the parts and the data flow.

```mermaid
flowchart TB
  H[hub.history] --> C[Station counter]
  C -->|closed half hours| Q[Write queue]
  Q --> P[(Two new tables)]
  P --> N[Usual values]
  C -->|last 30 minutes| W[Band reading]
  N --> W
  W --> D[dx_conditions]
  W --> K[hot_bands]
  D --> U[Dock row and details]
  D --> M[AI assistant]
  K --> L[Panel line]
  H --> X[Area index, 7x7]
  H --> R[Region activity, shared]
  B[(Region daily counts)] --> E[Cell reasons]
  X --> E
  R --> E
  E --> V[prop_intel v2]
  V --> T[Band and region table]
```

The second diagram shows the life of one half hour.

```mermaid
sequenceDiagram
  participant C as Counter
  participant Q as Queue
  participant DB as Postgres
  participant R as Reader
  C->>C: Count minutes 0 to 30
  C->>C: Note world total at the end
  Note over C: 15 minutes for late reports
  C->>Q: Block rows and coverage
  Q->>DB: One transaction, first write wins
  Note over Q,DB: On failure it stays queued
  R->>DB: 28 days for two slots
  R->>R: Drop bad half hours, take median
```

### Assumptions

- A report counts in the minute of its own time and not of its arrival. The present regional count works the same way.
- 5 stations near the operator that report others are enough for "still report others" in R3. This limit is the activity limit of R10 and has no test of its own.
- The words "lively" and "quiet" stay for the new meaning. The legend and the details explain the difference.
- The live area of the table gives the squares near the operator for R10 and R11. For a callsign with a known square it is the 3×3 squares around it. The centre of a country is not a known square.

### Sequencing

PR1 goes first and alone. The word becomes visible about 10 days after the start of the collection at the earliest, and only after PR3.
The reasons in the empty cells do not need the new tables, so they work as soon as PR2 is live.

### Risks

| Risk | Effect | Answer |
|---|---|---|
| The collection stops and nobody sees it, because nothing reads it yet | Lost days | `/api/stats` shows the last stored half hour and the queue, and the log names each failure (U2) |
| Late reports make the live number too low | False "quiet" words | KTD7 measures it before the switch (U9) |
| The limits come from 4 holiday days | Wrong words on ordinary days | The switch waits for other days (U9) |
| A few stations near the limit make the row change often | Restless rows | By chance alone, 5% of the words cross the limit with 20 to 30 stations. A longer view is a later decision |
| The walk for the region activity is slow at the evening peak | Slow table | One walk per 20 seconds for all users, measured with `scripts/measure-concurrency.mjs` (U7) |
| Each deployment loses the half hour of the restart | Slower start | Avoid deployments at the same hour each day while the first 10 days collect |

### Open Questions for the Implementation

- How long does the shared region walk take at production volume? The only number is 42 ms for 250,000 synthetic reports, and the real 30 minutes hold about 1.2 million.
- How large is the effect of late reports? The answer needs some days of KTD7 data.
- Does the text line under a band need more row height on a 360 px dock? The names of the axis labels stick out 8 px below the strip today.

---

## Implementation Units

### PR1: Station counts, collection and storage

Waits on: nothing.

### U1. Station counter over the history

- **Goal:** The process knows the stations and their reports for each block and band, in any 30 minutes of the recent history.
- **Requirements:** R1, R6, R16, R17
- **Dependencies:** None
- **Files:** `cmd/horstreporter/station_counts.go` (new), `cmd/horstreporter/station_counts_test.go` (new), `cmd/horstreporter/main.go`
- **Approach:**
  1. Build the state and the filter of KTD2. Derive the block with the cluster functions in `internal/maidenhead/maidenhead.go`.
  2. Read new messages with a walker pass every 30 seconds, as in KTD1. Count into the state in batches under a short lock.
  3. Keep the reports of the world per minute, for the coverage and the 60% rule.
  4. Offer a sum over 30 minutes for one block, and the same sum for all blocks for a closed half hour.
  5. Drop stations without a report in the last 75 minutes at each pass.
  6. Start the goroutine in `main.go` after the startup backfill, also when RBN and WSPR are off. If the history is swapped, empty the state and read it again.
- **Execution note:** Write the comparison with a plain reference count first. Then measure the memory and the time per pass with a benchmark, and record both in the pull request.
- **Patterns to follow:** `callLocatorWalker` in `cmd/horstreporter/call_locators.go`, `areaIndexKey.classify` in `cmd/horstreporter/area_index.go`, `keySet` in `cmd/horstreporter/match_band_event.go`
- **Test scenarios:**
  - Three stations in one block send 1, 2 and 5 reports in 30 minutes. The sum gives `n` 3, `n1` 1 and `R` 8, so the number is 3.5 with 2 counted stations.
  - A report with both ends in the block counts once as sent and once for the reporting station.
  - A WSPR report, an RBN report and a PSKReporter report without a sender locator arrive. None of them counts.
  - A mixed-case locator and an upper-case locator of the same square count in the same block.
  - 20,000 random synthetic messages arrive out of order. Each 30-minute sum equals the reference count from scratch.
  - Two passes run over the same history. The second pass changes nothing.
  - The history is swapped between two passes. The result equals a count of the new history alone.
  - A station is silent for 76 minutes. Its entry is gone after the next pass.
  - With `-race`, passes, appends and front drops run in parallel. No race is reported, and an old view keeps its content.
- **Verification:** The benchmark with 2 million synthetic reports per hour stays below 20 MB of state. `TestMQTTMessageStaysCompact` and the hub view tests pass without a change.

### U2. Tables, closing of half hours and visibility

- **Goal:** Each complete half hour reaches the database once, and an operator of the server sees when this stops.
- **Requirements:** R6, R17
- **Dependencies:** U1
- **Files:** `cmd/horstreporter/station_store.go` (new), `cmd/horstreporter/station_store_test.go` (new), `cmd/horstreporter/dx_postgres.go`, `cmd/horstreporter/main.go`, `cmd/horstreporter/server.go`, `cmd/horstreporter/almanac_fold_test.go`, `SCHEMA.md`, `docs/api.md`, `CLAUDE.md`
- **Approach:**
  1. Create the two tables of KTD4 with an ensure function. Choose a primary key that serves the read of one block and two slots, and an index on `day_index` for the prune.
  2. Note the world total at the first pass after the end of a half hour (KTD7).
  3. Close the half hour 15 minutes after its end. Count a minute as covered when it has reports and does not overlap `liveHistoryGapStart` to `liveHistoryGapEnd` or the time before `liveHistoryCompleteSince`.
  4. Put the half hour into a queue of at most 48. Write each one in its own transaction with a deadline. Keep it in the queue on failure and drop the oldest when the queue is full.
  5. Add both tables to the hourly prune of the region tables. They follow the plain cutoff and not the Almanac gate.
  6. Add the last stored half hour, the queue length and the number of dropped half hours to the Postgres block of `/api/stats`. Log each failure once per half hour.
- **Patterns to follow:** `ensureWsprRegionBaseline` and `FlushPending` in `cmd/horstreporter/wspr_climatology.go`, `pruneRegionBaselinesGated` in `cmd/horstreporter/dx_postgres.go`, injected writers in `cmd/horstreporter/dx_flush_test.go`
- **Test scenarios:**
  - Reports fill 08:00 to 08:30. At 08:44 nothing is queued, and at 08:45 one half hour with 30 covered minutes is queued.
  - A report for 08:29 arrives at 08:40. The world total at the close includes it, and the total at the end does not.
  - The restart gap covers 08:10 to 08:12. The coverage row holds 27 or 28 minutes and never 30.
  - The writer fails for 17 half hours and then works. All 17 arrive in their order, and none is lost.
  - The writer fails for 49 half hours. The oldest one is dropped, and the dropped number is 1.
  - The same half hour is written again with fewer minutes. The stored row does not change. This test uses a scratch database and is skipped without `HORST_TEST_POSTGRES_DSN`.
  - A block has only reporting stations and no transmitting station. Its row has `n` 0 and the number of reporting stations.
  - The prune runs with an unavailable Almanac gate. It still removes old rows from both new tables.
- **Verification:** After one hour in production, `/api/stats` shows a stored half hour that is less than 60 minutes old. The row count of one half hour is between 500 and 1,000. The process memory does not grow by more than 20 MB.

### PR2: The band word and the empty cells

Waits on: PR1, merge order only.

This group is separate because PR1 must reach production before the rest is ready.

### U3. Usual values, band reading and replay

- **Goal:** One function answers, for a block and a moment, which meaning applies to each band, with the word, the number and the note.
- **Requirements:** R1, R2, R3, R7, R20
- **Dependencies:** U1, U2
- **Files:** `cmd/horstreporter/station_reading.go` (new), `cmd/horstreporter/station_reading_test.go` (new), `cmd/horstreporter/station_replay_test.go` (new), `cmd/horstreporter/station_store.go`
- **Approach:**
  1. Read up to 35 days for one block and the one or two half hours of the window, with their coverage. Share the read through an `asyncCache` with the key block, half hours and UTC day.
  2. Select the good days (KTD6). Take the medians of the number, the counted stations and the reporting stations (KTD5). A good day without a row has zero stations and gives no number.
  3. Write the reading as a pure function of the live sums, the usual values and the completeness. Follow the diagram "State of a Band Row".
  4. Classify on the number rounded to 2 decimals, so that the word and the number never disagree.
  5. Write the replay for the first Success Criterion (KTD14). Compare half hours of different days in the same slot of day. Use a random half of the common stations as the reference and all other stations for both numbers.
- **Patterns to follow:** `fromHereNormalsFor` and `fromHereWindowSegments` in `cmd/horstreporter/prop_intel_fromhere.go`, `medianOf` in `cmd/horstreporter/no_show.go`, `classifyActivityLevel` in `cmd/horstreporter/dx_conditions.go`, `cmd/horstreporter/no_show_replay_test.go`
- **Test scenarios:**
  - The feed is 100 seconds late, so the newest 2 minutes have no reports. The live window is complete, and the band keeps the meaning `per_station`.
  - An empty minute in the middle of the live window gives the reason `incomplete`.
  - Covers AE1. Usual 40 stations with 100 reports each, now 68 stations with 100 each. The level is normal, the ratio is 1.0, and the note is "more".
  - Covers AE2. Usual 40 stations with 100 reports each, now 52 stations with 68 each. The level is below, the ratio is 0.68, and the note is "more".
  - Covers AE3. 20m has 10 good days and 160m has 9. 20m has the meaning `per_station`, and 160m has `all_reports` with the reason `learning`.
  - Covers AE8. 28 good days with a median of 6 stations and now 25. The meaning is `all_reports` with the reason `few_stations`.
  - Covers AE10. Usual 54 stations, now 8, and 12 stations report others. The level is weak.
  - Usual 54 stations, now 8, and 4 stations report others. The level is "too few".
  - Usual 25 stations, now 15, and 30 stations report others. The level is "too few", because 25 is not high.
  - Ratios of 1.39, 1.40, 0.72 and 0.71 give normal, above, normal and below.
  - Station counts of 124, 125, 81 and 80 against a usual 100 give no note, "more", no note and "fewer".
  - A window from 08:20 to 08:50 has the medians 60 and 90. The usual value is 80.
  - One half hour has 29 covered minutes and one has 59% of the median world total. Neither counts as a good day.
  - The live window overlaps the restart gap, or the live world total is 59% of the usual one. Each band has the reason `incomplete`.
  - The database does not answer in time. The function returns after a short wait with the reason `incomplete`, and the next call has the values.
- **Verification:** The replay runs on the saved days of December 2026 and prints the shares for both numbers per group of station counts. The result is near 66% to 78% for the new number and 61% to 76% for the present one.

### U4. The new list in the interface

- **Goal:** Clients can read the meaning, the word and the numbers of each band, and present clients see no change.
- **Requirements:** R1, R4, R7, R8, R18, R20
- **Dependencies:** U3
- **Files:** `cmd/horstreporter/dx_conditions.go`, `cmd/horstreporter/hot_bands.go`, `cmd/horstreporter/server.go`, `cmd/horstreporter/station_reading.go`, `cmd/horstreporter/station_reading_test.go`, `cmd/horstreporter/hot_bands_test.go`, `docs/api.md`
- **Approach:**
  1. Add the list of KTD8 to both responses in their handlers, after the evaluation. The evaluation and its lite mode do not change.
  2. Derive the block from the operator cluster that the evaluation uses, so that both numbers speak about the same block.
  3. Give each entry the band, the meaning, the reason, the level, the ratio, the note and the number of good days. Add the reports per station and the counted stations, both now and usually. Add the sent reports in total.
  4. For the meaning `all_reports`, omit all numbers of stations (R4).
  5. Return one entry for each band in scope, also for a band that `bands[]` does not have.
  6. Set the constant to off. Pass the switch as an argument to the builder, so that tests cover both states.
- **Patterns to follow:** the field `Area` in `dxConditionsResponse`, `parseHotBandsOptions` in `cmd/horstreporter/hot_bands.go`
- **Test scenarios:**
  - The switch is off. The JSON of both endpoints has no `station_bands` key and equals the present answer.
  - The switch is on and 80m has no live report. `bands[]` has no 80m, and `station_bands` has an 80m entry with the level weak.
  - Requests with 15, 30 and 60 minutes at the same moment return the same `station_bands` entries.
  - The switch changes from off to on. `activity_ratio`, `activity_level`, the score and `recommendations` do not change.
  - A `hot_bands` request without `include` has no `station_bands` key when the switch is on.
  - An entry with the meaning `all_reports` has a reason and no number of stations.
  - The feed runs 5 minutes late. The window of the list ends 5 minutes before the clock.
- **Verification:** `docs/api.md` describes each field, both meanings and the limits. The present tests for the activity level and for the hot bands pass without a change.

### U5. Band row, details and legend in the dock

- **Goal:** The operator sees the new word and can open an explanation for each band by mouse, tap or keyboard.
- **Requirements:** R1, R2, R3, R4, R8, R19
- **Dependencies:** U4
- **Files:** `static/band-word.js` (new), `test/band-word.test.js` (new), `static/cond-now.js`, `static/band-lab.js`, `static/wspr-matrix.js`, `static/index.html`, `static/style.css`, `static/info.md`, `static/info.fr.md`, `static/info.ja.md`, `test/cond-now.test.js`, `test/wspr-matrix.test.js`
- **Approach:**
  1. Put the choice of the texts into the pure module `static/band-word.js`: the word, the note, the short number and the detail lines. Add it to the modulepreload list in `static/index.html`.
  2. Let `getBandRow` pass the `station_bands` entry of the band. Without the list, or for `all_reports`, keep the present word and pair.
  3. For `per_station`, show the word, the note and the factor without a total. Show two decimals near ×1.4 and ×0.71, as `formatFactor` does near the present limits.
  4. Make the band name in the row header a button that opens one detail region below the table. Use the pattern of `renderDetail` in `static/home-compare-view.js`.
  5. Extend `captureFocus` and `restoreFocus`, so that a repaint keeps the focus on the band button. Add the new texts to `extras.key`.
  6. Explain both meanings in the legend, and correct the title of the time range select. The new word always covers 30 minutes.
- **Patterns to follow:** `home-compare-detail` in `static/home-compare-view.js`, `docs/solutions/conventions/keep-button-state-out-of-layout-and-text.md`
- **Test scenarios:**
  - Covers AE1. An entry with ratio 1.0 and the note "more" shows no word, "×1", and a note that more stations than usual are heard.
  - Covers AE2. An entry with ratio 0.68 and the note "more" shows "quiet", "×0.68" and the note.
  - Covers AE3. 20m has `per_station` and 160m has `learning` with 6 days. The 160m details say that 6 of 10 days are collected.
  - Covers AE8. The reason `few_stations` shows the present word. The details say that the area usually has too few stations.
  - A band without an entry in `bands[]` and with the level weak shows "weak" and not "no reports".
  - The answer has no `station_bands`. The row header equals the present one except for the button.
  - Enter and Space on the band button open and close the details. A click does the same, and `aria-expanded` follows.
  - A repaint with new numbers happens while the band button has the focus. The focus stays on that button.
  - Before the switch, the details name the meaning "all reports" and contain no number of stations.
- **Verification:** On a 375 px wide phone view, each row is readable and the details open with a tap. `test/index-modulepreload.test.js` passes.

### U6. Horst-Kevin's panel line and the AI assistant

- **Goal:** Both speak with the new word where it applies and say what it means.
- **Requirements:** R5, R9
- **Dependencies:** U4
- **Files:** `static/horst-kevin.js`, `static/band-line.js`, `static/band-line.test.js`, `static/horst-kevin.test.js`, `cmd/horstreporter/mcp.go`, `cmd/horstreporter/mcp_tools_normal.go`, `cmd/horstreporter/mcp_tools_compare.go`, `cmd/horstreporter/mcp_test.go`, `docs/api.md`
- **Approach:**
  1. Read the levels of the panel line from `station_bands` in the `hot_bands` answer. Keep `activity_level` for `all_reports` and for an answer without the list.
  2. Give the new meaning its own facts and reasons in English and German. "Busier than usual" and "fewer operators" are true only for all reports.
  3. Treat "too few" as a band without a level. Treat weak as bad news with its own text.
  4. Do not change the input of `reduce` or the reading of `holding[]` for the calls.
  5. In `band_conditions` and `whats_unusual`, follow the new number and name the meaning for each band. Add a row for a weak band that `bands[]` does not have.
  6. In `rank_bands` and `compare_areas`, keep all reports and say so in the summary. Update the glossary and the tool descriptions.
- **Test scenarios:**
  - 20m has the level below with `per_station`. The line says that stations get out worse than usual, and it does not mention fewer operators.
  - 20m has the level below with `all_reports`. The line equals the present text in both languages.
  - The same recorded polls run with and without `station_bands`. Horst-Kevin makes the same calls at the same times.
  - `band_conditions` with one band per meaning returns the meaning in each row, and `vs_normal` equals the ratio of that meaning.
  - `rank_bands` with the switch on gives the same order and numbers as with the switch off, and it names all reports.
  - `compare_areas` for two places, one with `per_station` and one without, uses all reports for both.
- **Verification:** The glossary explains both meanings. No text of the panel line contradicts the word in the dock for the same band.

### U7. Reasons for empty cells on the server

- **Goal:** The server names the cells that are closed or have nobody there, and says nothing when the proof is weak.
- **Requirements:** R10, R11, R12, R13, R14, R16
- **Dependencies:** None
- **Files:** `cmd/horstreporter/cell_reasons.go` (new), `cmd/horstreporter/cell_reasons_test.go` (new), `cmd/horstreporter/cell_reasons_replay_test.go` (new), `cmd/horstreporter/prop_intel_v2.go`, `cmd/horstreporter/no_show.go`, `cmd/horstreporter/no_show_handler.go`, `docs/api.md`, `docs/performance.md`
- **Approach:**
  1. Accept `reasons=1` only together with `from_here`, a known square and an area of at most 7×7 squares (KTD9).
  2. Check the feed first (KTD11). Split the world part out of `noShowHistory.baseline`, so that both checks share it.
  3. Read the near stations and the crossing reports from the area index with radius 3. If the index cannot serve the window, walk the window as `EvaluateAreaWindow` does.
  4. Build the shared region activity of KTD10. Do not count stations of the operator's own squares as far stations.
  5. End the 30 minutes at the feed head. Let the 60 minutes end at the clock, and count only minutes that the feed and the history cover.
  6. Decide each band and region with a pure function that follows the diagram "State of an Empty Cell".
  7. Use reports of all sources, also of those that the operator switched off. Give no reason to a cell with reports, and never "closed" to a silent cell.
- **Execution note:** Write the replay early. It confirms that the server code gives the measured error rate and not only the analysis tool.
- **Patterns to follow:** `noShowClosed` in `cmd/horstreporter/no_show.go`, `noShowGrid` and `noShowWorldMemo` in `cmd/horstreporter/no_show_handler.go`, `newRawRegionMemo` in `cmd/horstreporter/prop_intel.go`, `areaIndexCache.lookup` in `cmd/horstreporter/area_index.go`
- **Test scenarios:**
  - 30 stations are active in Europe, and 27 of them are in the operator's own squares. The number of far stations in Europe is 3, and the cell gets no reason.
  - Covers AE4. 5 stations near JO32 and 5 in Japan are active on 10m, no report crosses in 60 minutes, and the usual value is 0.4. The reason is closed.
  - The same case with a usual value of 1.0 in the next half hour gives no reason.
  - The same case with 4 stations at one end gives no reason.
  - Covers AE5. Only PSKReporter is selected, and one WSPR report crossed 50 minutes ago. No reason is given.
  - A report crosses from a square in the outer ring of the 7×7 squares. No reason is given.
  - Covers AE6. 5 near stations and no station in the Caribbean in 30 complete minutes. The reason is "nobody there".
  - One station in the Caribbean is active. No reason is given.
  - Covers AE7. The feed lag is 601 seconds. The answer has no `cell_reasons` key. With 590 seconds the key exists.
  - The process has no measured arrivals and the lag estimate is 0. The answer has no `cell_reasons` key.
  - The restart gap lies 10 minutes ago. No reason is given. With a gap of 5 minutes that ended 40 minutes ago, "closed" is possible again.
  - Covers AE9. A silent cell with a usual value of 40 has active stations at both ends. It keeps its mark and gets no reason.
  - A silent cell without a far station gets "nobody there".
  - A callsign resolves only to the centre of its country. The answer has no `cell_reasons` key.
  - Requests without `reasons=1` give the present answer byte for byte.
- **Verification:** The replay over the saved days and the same 14 places gives at most 10% wrong "closed" cells in total. The analysis gave 4.8%. The concurrency harness shows the cost of `reasons=1`, and `docs/performance.md` records it.

### U8. Reasons in the table and one meaning of "closed"

- **Goal:** The operator sees the reasons in each look and can read them by tap and keyboard.
- **Requirements:** R14, R15, R19, R21
- **Dependencies:** U5, U7
- **Files:** `static/wspr-matrix.js`, `static/wspr-matrix-looks.js`, `static/style.css`, `static/index.html`, `static/info.md`, `static/info.fr.md`, `static/info.ja.md`, `static/no-show.js`, `static/no-show.test.js`, `cmd/horstreporter/mcp_tools_normal.go`, `cmd/horstreporter/mcp_test.go`, `test/wspr-matrix.test.js`, `test/wspr-matrix-looks.test.js`, `CONCEPTS.md`
- **Approach:**
  1. Request `reasons=1` and add the reasons to the render key.
  2. In the "vs Normal" look, add one text line inside the strip cell, below the axis labels. Name the regions by their codes, without the hidden regions. Let the line wrap.
  3. In the Day and Trend looks, draw one of two different glyphs in the empty cell. Use the ink of the table with less contrast than the marks.
  4. Put cells with a reason into the keyboard grid with a class of their own. Enter, Space and a tap show the full sentence in the detail region of U5 and do not set the map filter.
  5. For a silent cell with "nobody there", keep the mark and add the reason to its name.
  6. Add the legend sentence of R15 to each look.
  7. Change the phrase of KTD13 in both languages and in `noShowItems`. Add "closed", "nobody there" and "reports per station" to `CONCEPTS.md`, and correct its no-show entry.
- **Patterns to follow:** `renderLookCell`, `stripRowHtml` and `onGridKeydown`, and the detail region of U5
- **Test scenarios:**
  - Covers AE4. The Day look draws the "closed" mark for 10m and Japan. Its accessible name contains "closed" and "digital and CW".
  - Covers AE6. The "vs Normal" look shows a line that names the Caribbean under "nobody there". The detail text says "no stations heard now".
  - Covers AE7. An answer without `cell_reasons` draws no mark and no text line.
  - Covers AE9. Horst-Kevin's section for a path with `closed: true` does not contain "closed" in English or "zu" in German.
  - Regions AN and KH6 have a reason. The text line does not name them.
  - The arrow keys move from a cell with reports to a cell with a reason and back. Enter on the reason opens the sentence, and the map filter does not change.
  - An empty cell without a reason stays outside the keyboard grid, as today.
  - A new answer with a different reason and the same `now` repaints the table.
  - A band in the "vs Normal" look with only a text line and no dots still shows its row.
- **Verification:** All three looks show the same reasons for the same answer. A check in the browser at a dock width of 360 px shows no overlap of the text line and the axis labels.

### PR3: The switch

Waits on: PR1 in production for at least 10 good days, and PR2 merged.

This group is separate because it needs data that PR1 collects in production during a set time.

### U9. Test on new days and switch on

- **Goal:** The new word is on for all users, with proof from days that no limit was chosen from.
- **Requirements:** R20
- **Dependencies:** U2, U3, U4, U5, U6
- **Files:** `cmd/horstreporter/station_reading.go`, `cmd/horstreporter/station_reading_test.go`, `docs/api.md`
- **Approach:**
  1. Run the word replay on at least 4 days after 25 December 2026, with at least 2 ordinary working days. The raw table holds 4 days, so the operator exports each day before it is deleted.
  2. Compare the two world totals of the coverage rows (KTD7). Take the median share that is missing just after the end. If it is more than 5%, end the live window earlier by this share of 30 minutes, rounded up to full minutes. For example, 8% gives 3 minutes. Then run the unit tests again and add a test for the new end of the window.
  3. If the first Success Criterion is met, set the constant to on.
  4. Write the results with their sample sizes next to the limits in `docs/api.md`. Write no callsign.
- **Test scenarios:**
  - The default answer of `/api/dx_conditions` contains `station_bands` for all bands in scope.
  - The replay on the new days meets both limits of the first Success Criterion.
- **Verification:** In production, a band with enough stations shows the new word, and a band in a thin area shows its present word. The details of both rows say why.

---

## Verification Contract

There is no remote check in this repository. The implementer runs each command and writes the result into the pull request.

| Command | Applies to | Proof |
|---|---|---|
| `go test ./...` | all units with Go files | All Go tests pass |
| `go test -race ./cmd/horstreporter/` | U1, U2, U3, U7 | The counter, the shared memos and the hub views have no data race |
| `npm run test:go:coverage` | U1 to U4, U6, U7 | The Go coverage stays above its floor |
| `npm run check` | U5, U6, U8 | Type check, frontend tests and coverage floor pass |
| `node scripts/measure-concurrency.mjs` | U1, U4, U7 | Time per endpoint, peak memory and ingest lock wait against the state before the change |
| `node scripts/profile-ui.mjs` | U8 | No new long tasks when the table repaints |
| `HORST_STATION_REPLAY=<directory> go test ./cmd/horstreporter -run 'TestStationReplay' -v` | U3, U9 | The word agrees with independent stations as the first Success Criterion says |
| `HORST_STATION_REPLAY=<directory> go test ./cmd/horstreporter -run 'TestCellReasonsReplay' -v` | U7 | At most 10% wrong "closed" cells |
| `HORST_NO_SHOW_REPLAY=<directory> go test ./cmd/horstreporter -run 'TestNoShowReplay' -v` | U7, U8 | The no-show decisions did not change |

- `npm run perf:gate:mercator` does not apply, because no unit changes the map.
- Tests in the repository use synthetic callsigns and locators only.
- The replay directory is outside the repository. No test writes into it, and no output contains a callsign.
- The dock and the table need a check in a real browser, at desktop width and at 375 px. The unit tests do not see layout.

---

## Definition of Done

| Scope | Done when |
|---|---|
| PR1 | U1 and U2 are verified, `/api/stats` in production shows fresh half hours, and the measured memory and row counts fit the size estimate |
| PR2 | U3 to U8 are verified, the word is off, the reasons are visible, and the replay of the empty cells is at most 10% |
| PR3 | U9 is verified, and the new word is visible in production |

- Each requirement has a passing test or a recorded check, and each acceptance example has a test with its ID.
- The present fields, the score, the hot band suggestions and the spoken calls give the same results as before.
- `docs/api.md`, `SCHEMA.md`, `CONCEPTS.md`, `CLAUDE.md` and the information pages describe the new behavior.
- `static/vendor/` has no change, and the program stays one binary.
- No callsign, no raw report and no export file is in the repository or in a pull request text.
- Code and files from abandoned attempts are removed.
