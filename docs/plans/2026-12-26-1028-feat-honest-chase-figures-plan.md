---
title: Honest Chase Figures - Plan
type: feat
date: 2026-12-26
topic: honest-chase-figures
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# Honest Chase Figures - Plan

## Goal Capsule

- **Objective:** An operator can trust the chance that HorstReporter gives for a DX spot: a stated 40% comes true in about 4 of 10 cases.
- **Means:** A corrected formula replaces the percent rule of `chase_check` (KD1, KD3, KD6, KTD1). The logger logotter learns to read the new figures first (KD7).
- **Authority:** The requirements (R) decide the behavior. The technical decisions (KTD) decide the mechanism within them. A unit changes neither. The operator who asked for this work decides every change of a requirement.
- **Execution profile:** Two pull requests. PR1 changes logotter in the `opsotter` repository. PR2 changes the server in this repository. One pull request cannot span two repositories, and PR2 cannot merge before PR1 runs on the logger computer (R25).
- **Deployment:** Only the operator starts a deployment, for logotter and for the server.
- **Stop conditions:**
  - Stop before the merge of PR2 when JO32 misses a success criterion on unused days. Show the operator the result. Do not tune the formula on those days.
  - Stop when a step needs callsigns, locators of stations or saved raw reports inside a repository.
  - Stop when a change needs an edit in `dx_conditions.go` or `hot_bands.go` (KTD10).

---

## Product Contract

### Summary

The percent figure of `chase_check` becomes the chance that somebody in the operator's area hears the DX station.
It covers the next 30 minutes and assumes that the station is active and well heard somewhere, with at least 5 reports in that time.
It combines the live reports with the usual strength of the path to that world region at this hour.
It also uses whether somebody in the area heard this very station in the last 30 minutes.
The figures for CW and SSB follow it and are marked as estimates without a test.
A figure counts as confirmed only where the test has passed. No area has passed it yet.
The logger logotter changes first, so that its marks fit the new figures from the first day.

### Problem Frame

For a spot of a distant station (DX), `chase_check` answers if the area of that station can be reached now.
It gives a percent figure for FT8, CW and SSB.
The tool description says that these figures are provisional "while the tool is being calibrated". Nothing in the code does this calibration.

A replay of saved reports shows that the FT8 figure is far too high.
The replay used 13,300 cases from 22 to 25 December 2026, for the 3×3 squares around JO32.
It covered 80m to 10m, five hours of each day, and stations more than 3000 km away.
Each case is a station that at least 5 reports show as active in the next 30 minutes.
The reports of the station itself were left out of the evidence.

| Stated by the present rule (average) | Cases | Heard in the area in the next 30 minutes |
|---|---|---|
| 0% | 2,470 | 4% |
| 9% | 874 | 5% |
| 30% | 618 | 12% |
| 50% | 539 | 14% |
| 74% | 1,284 | 17% |
| 85% | 2,642 | 28% |
| 96% | 4,873 | 49% |

A higher figure does mean a better chance, so the live evidence has value. Only the numbers are wrong.

Corrected figures were tested on a day that was left out of the correction, one day after the other.
The Brier score is the average squared error between the stated chance and the result. A lower score is better.

| Rule | Brier score | Highest group: stated and heard |
|---|---|---|
| Present rule | 0.351 | 96% and 49% |
| Live reports, corrected | 0.166 | 53% and 52% |
| Live reports, usual daily counts and world region, corrected | 0.139 | 77% and 80% |

Without the world region as an input of its own, the third rule reached only 0.157. Its highest group of 220 cases stated 73% and came true in 66%.

In 1,864 cases, somebody in the area had heard the station in the 30 minutes before. 79% of these stations were heard again.
With this sign as an additional input, the score falls to 0.126, and 1,278 cases instead of 635 state 70% or more.

A second, larger replay compared about 15 forms of the correction on the same four days, with 12 areas.
For JO32 it used 22,018 cases from 39 hours. The present rule scored 0.338 there.
The chosen form scored 0.108 with the tested day left out:

| Stated by the chosen form (average) | Cases | Heard in the area in the next 30 minutes |
|---|---|---|
| 3% | 9,324 | 1% |
| 19% | 4,583 | 14% |
| 39% | 2,762 | 35% |
| 60% | 2,135 | 57% |
| 83% | 3,214 | 78% |

The worst group misses by 5 points. None of the 22 groups for single bands misses by more than 10 points.
The other days of JO32 and all other areas were part of that correction.
With JO32 left out completely, the score is 0.109 and the worst group misses by 7 points. Two of the 22 band groups then miss the limit of 10 points.

The logging program logotter in the operator's `opsotter` repository reads these figures for its chase queue. It colors a mark from 50% on.
Around JO32, 67% of the FT8 cases reach 50% today, and only 20% reach it with corrected figures.
Without a change, logotter loses most of its colored marks.

### Key Decisions

- KD1. **This work corrects one check first.** A score for all calls comes later. (session-settled: user-directed — chosen over a daily score for this check in addition, and over a score for all calls first: the wrong figures are visible now, and saved days are enough to correct them)
- KD2. **The percent figure means "heard near you".** Governs R1, R2. (session-settled: user-directed — chosen over a word without percent, and over both: reports can test exactly this statement)
- KD3. **The figure uses live reports and usual values.** Governs R3, R4. (session-settled: user-directed — chosen over live reports alone: these never state more than about 53%, so good and middling chances look alike)
- KD6. **A station that was just heard near the operator gets a better figure.** Governs R18. (session-settled: user-directed — chosen over a figure for the path between the two areas alone: it is the strongest sign for "heard near you")
- KD7. **logotter changes first, as a part of this plan.** Governs R19, R20, R21, R22, R23, R24, R25. (session-settled: user-directed — chosen over a later change in its own plan: the old limit of 50% hides good chances as soon as the figures are corrected)
- KD8. **Only tested areas count as confirmed.** Governs R13, R17. The reason: the same formula misses in 9 of 12 tested areas, and no property of an area predicts the miss.
- KD4. **CW and SSB stay as marked estimates.** Governs R6, R7. (session-settled: user-directed — chosen over a removal of the figures, and over a separate CW test now: programs that read the fields continue to work)
- KD5. **The present fields get the new meaning.** Governs R8. (session-settled: user-approved — chosen over additional fields: two different figures for one question confuse people and programs)

### Requirements

**Meaning of the figure**

- R1. The FT8 figure is the chance in percent that a station in the operator's area reports the DX station in the next 30 minutes. It assumes that the DX station is active and well heard somewhere, with at least 5 reports in 30 minutes.
- R2. The answer and its description state this meaning and this assumption. They also say that the figure is no promise for the operator's own station. The description says what happens with 1 to 4 reports: the figure is then far too high.

**Calculation**

- R3. The FT8 figure combines the present live evidence with the usual strength of the path. The usual strength is that between the area and the world region of the DX station, at this hour on this band. The world region is also an input of its own.
- R18. The FT8 figure also uses whether a station in the operator's area reported the DX station on this band in the last 30 minutes. The answer shows this as a separate fact, and R12 shows its results for both cases.
- R4. Without usual values, the figure comes from the other inputs alone, corrected for this case, and the answer says so. The same applies to a region that the server cannot name.
- R5. Without live evidence, the FT8 figure comes from the other inputs and is no longer a plain 0. If nobody near the operator reported the station either, it is a small chance. The answer continues to show if the region is silent or active.
- R27. When the report feed is more than 10 minutes late or broken, the answer gives no figure and says why. For shorter delays, the present shift of the time window stays.
- R6. The CW and SSB figures are the corrected FT8 figure multiplied by the present share for the mode. Without live evidence they stay 0.
- R7. The answer marks the CW and SSB figures as an estimate without a test.
- R15. The live evidence about the area leaves out all reports of the DX station itself, as the documentation already promises. Today the server counts them.
- R16. The figures always use the live reports of the last 30 minutes. That time window is their own. The parameter for another time window changes only the evidence and the signal strength that the answer shows.

**Interface**

- R8. The names and the range of the present fields stay the same.
- R9. The signal strength, the evidence and all other parts of the answer stay as they are. The exceptions are R15, R27 and the statements that R2, R4, R7, R13, R18 and R26 add.
- R26. The answer carries a marker field that says that its figures have the new meaning. An answer without the field has the old meaning.
- R10. The interface documentation and the assistant's glossary describe the new meaning, the test and its limits, and no longer say "provisional".
- R11. One request with 50 stations stays about as fast as today.

**Test**

- R12. A repeatable test runs the server's own calculation on saved raw reports and on the saved daily counts of the days before. It shows the stated and the real share for each group, for all bands together and for each band. It also shows the result for stations with 1 to 4 reports, and for stations with and without the sign from R18.
- R17. The test runs for JO32 and for at least five other areas, among them areas with few receivers.
- R13. The new figures go live only after this test meets the Success Criteria for JO32 on days that were not used for the correction. A figure counts as confirmed only for an area on the list of areas whose own test passed. The list is empty until such a test passes.
- R28. The answer shows every other figure too, but marks it as "not confirmed" and says why. This applies to:
  - all other areas,
  - stations closer than 3000 km,
  - 160m, 60m, 6m and the bands above 6m,
  - a region that the server cannot name,
  - figures without usual values, until their own test passes.
- R14. The operator can repeat the test with later saved days and renew the correction from them.

**logotter**

- R19. logotter recognizes the new figures by the marker field of R26. Without the field, its marks, texts and limits stay as they are today.
- R20. With the marker, logotter colors a mark from a new, lower limit on. The limit follows the measured shares of the new figures.
- R21. With the marker, logotter shows the note that the CW and SSB figures are estimates without a test.
- R22. With the marker, the "rare chance" mark no longer rests on the color limit. It rests on the reports that show an open path now, and on the few usual days as today.
- R23. With the marker, logotter shows the FT8 figure also when no path exists but a station near the operator just reported the DX station. It says that this report is the reason.
- R24. When the server gives no figure, logotter shows the reason that the server states.
- R25. logotter with these changes runs on the logger computer before the server with the marker goes live.

### Acceptance Examples

- AE1. Strong live evidence on a usually weak path
  - **Covers:** R3
  - **Given:** The present rule states 96%, but this path usually has few reports at this hour.
  - **Then:** The figure is clearly below that of a path with the same live evidence and many usual reports.
- AE2. No live evidence
  - **Covers:** R5
  - **Given:** No report connects the area and the region of the DX station, and 12 stations are active in that region. Nobody near the operator reported the station itself in the last 30 minutes.
  - **Then:** The figure is a few percent, and the answer shows the 12 active stations and 0 paths.
- AE3. An SSB spot
  - **Covers:** R6, R7
  - **Given:** The corrected FT8 figure is 60%, and one third of the path evidence is strong enough for SSB.
  - **Then:** The SSB figure is 20% and is marked as an estimate without a test.
- AE4. An area without usual values
  - **Covers:** R4
  - **Given:** The stored counts hold too few days for this area.
  - **Then:** The figure comes from the other inputs alone, and the answer says so.
- AE6. A station that was just heard
  - **Covers:** R18, R15
  - **Given:** Two stations in the same square have the same path evidence. Somebody near the operator reported only the first one in the last 30 minutes.
  - **Then:** The first station gets the higher figure. The path evidence of both answers stays the same.
- AE5. An unknown station
  - **Covers:** R9
  - **Given:** The server cannot place the DX station.
  - **Then:** The answer has no figure, as today.
- AE7. logotter before and after the change of the server
  - **Covers:** R19, R20, R26
  - **Given:** An FT8 row has a figure of 40%, and logotter already has its changes.
  - **Then:** Without the marker, the mark is not colored, as today. With the marker, it is colored.
- AE8. A station heard nearby without a path
  - **Covers:** R18, R23
  - **Given:** The answer has the marker, 0 paths and a report of the station near the operator 4 minutes ago. Its FT8 figure is 45%.
  - **Then:** The FT8 row in logotter shows 45% instead of "No path". Its tooltip names the report from 4 minutes ago.
- AE9. A late report feed
  - **Covers:** R27, R24
  - **Given:** The reports reach the server 11 minutes late.
  - **Then:** The answer has no figure and names the late feed as the reason. logotter shows this reason and not "could not place this station".
- AE10. A near station
  - **Covers:** R28
  - **Given:** The operator is in JO32, and the DX station is 1500 km away on 20m.
  - **Then:** The answer has a figure, marks it as "not confirmed" and names the distance as the reason.

### Success Criteria

All criteria apply to JO32, to stations more than 3000 km away with at least 5 reports, and to 80m to 10m.
The groups are 0 to 10%, 10 to 30%, 30 to 50%, 50 to 70% and 70 to 100%.
The days from 22 to 25 December 2026 served to find the correction, so they do not count. The test must repeat on days that were not used.

- On those days, the real share differs from the stated one by at most 7 percentage points in each group with at least 300 cases.
- On the same days, the Brier score is at most 0.15.
- At least one group with at least 300 cases states 70% or more, so that good chances stay visible.
- For each band, the real share differs from the stated one by at most 10 percentage points in each group with at least 300 cases.

### Scope Boundaries

**Deferred for later**

- A running score for the calls of the server: missing paths, storms, the judgments of the list of usual openings, and this check.
- A daily test of this check on the server with stored results.
- A separate CW test with the reports of the CW skimmers (RBN).
- A public page with hit rates.
- An own form for stations closer than 3000 km. The best try for JO32 still missed by 12 points.

**Not part of this work**

- Grades for Horst-Kevin's dares. The browser already grades them for one person.
- A chance that the operator completes a contact.
- A tested figure for SSB. No feed contains SSB stations.

**Considered and not built**

- The number of receivers as an input or as the sign for a similar area. It gave no gain when usual values exist, and the misses do not follow it.
- Usual values of yesterday as a bridge while the new day loads. The figure then comes from the other inputs for a short time, and the answer says so. Reports of visible jumps after 00:00 UTC change this decision.
- A match of a requested call with a suffix, for example `/P`, to reports without it. The server compares calls as it does elsewhere. Wrong figures for such calls change this decision.

<!-- ce-section: work-relationships -->
### How This Work Fits Together

This plan covers one area: the figures of `chase_check`.
The areas below are the present understanding and not a fixed roadmap. Each one gets its own requirements.

- A running score for all calls
  - Shares the way to grade a statement with this work.
  - Still to decide: which statements it covers and where the results appear.
- Agenda that knows today (`docs/plans/2026-12-26-1013-feat-agenda-knows-today-plan.md`)
  - Can proceed independently of this work.
  - Enables a second use of a running score, because it also makes judgments that can be graded.
- Busy or better (`docs/plans/2026-12-26-1006-feat-busy-or-better-plan.md`)
  - Can proceed independently of this work.
- logotter in the `opsotter` repository
  - Its marks are a part of this plan (KD7), and its other functions are not.
  - The replay confirms the new limit for its marks before the server goes live.

### Dependencies and Assumptions

- The replay rebuilt the present calculation in a simplified form. The numbers in this document can change a little when the server's own calculation runs in the test (R12).
- Four winter days, one of them Christmas Day and one with a magnetic storm, are the only basis of the correction. The same days also served to select its form, so the scores are a little too good.
- The server was down from 23 December 22:00 UTC to about 06:00 UTC on 24 December. No raw reports exist for that time.
- The 12 areas share the same days and largely the same DX stations. They are not independent tests.
- Other areas differ clearly. With their own reports in the correction, 9 of 12 areas still miss the limit of 7 points. The worst misses are 26 points around CM87 and 18 points around PM95.
- The results for single bands are noisy. In many of these groups the uncertainty is 4 to 8 points.
- For stations with 1 to 4 reports, the figure is far too high. One replay stated 17% on average, and 3% were heard. A second one with 7,162 cases gave 18% and 2.5%.
- The figure without usual values scored 0.110 for JO32. One of its 23 band groups missed the limit, 30m with 58% stated and 46% heard.
- The replay placed each DX station by its own locator. A station that the server places at the center of its country was not tested.
- The cases are stations active on FT8 or FT4. No list of real DX spots was tested, and such spots are often CW or SSB.
- For stations closer than 3000 km, the correction states too little. Around JO32 a stated 20% came true in 47% of 1,842 cases.
- "Heard in the area" depends on how many receivers the area has. An area with few receivers has lower real chances for the same path.
- By default, the server keeps raw reports for 4 days and daily counts for 35 days. Both must be saved in time for a later test. The reports of 26 December 2026 start to disappear on 30 December at 00:00 UTC.
- The saved raw reports exist outside the repository. They contain callsigns and locators and must not enter the public repository. Only the resulting correction values enter it.
- `chase_check` is a public interface. Programs that nobody knows about can read the figures too.

### Sources / Research

- `cmd/horstreporter/chase_check.go`: the present evidence, its weights and the rule for the figure.
- `cmd/horstreporter/mcp_tools_chase.go`: the tool description with the word "provisional".
- `docs/api.md`: the public description of the interface.
- `docs/ideation/2026-12-26-horstreporter-improvements-ideation.html` (not yet on the main branch): the idea "Calls with a score".
- `logotter/internal/app/chasepath.go` in the `opsotter` repository: the marks and their limit of 50%.
- `logotter/internal/app/chaserare.go` in the `opsotter` repository: the "rare chance" mark, which needs a colored mark today.

---

## Planning Contract

Product Contract preservation: changed with the decisions of 26 December 2026. Everything else keeps its meaning.

| ID | Change | Why |
|---|---|---|
| R2 | Names the result with 1 to 4 reports. | The condition of at least 5 reports stays a statement. |
| R4 | Includes regions that the server cannot name. | They never have usual values. |
| R5, R27 | R27 takes the late feed out of R5 and sets 10 minutes. | In the first replay, the worst group missed by 10 points at 10 minutes and by 12 at 20 minutes. |
| R9 | Lists the new exceptions. | R26 and R27 add to the answer. |
| R13, R28 | R13 names a list of confirmed areas. R28 names all figures that are not confirmed. | No property of an area predicts a miss. |
| R16 | Says that the time window is the figure's own. | No change of meaning. |
| R19 to R26 | New: logotter, the order and the marker. | KD7 moved this work into the plan. |
| KD7, KD8 | New. | They record the two decisions above. |
| AE7 to AE10 | New. | They show the new requirements. |
| Scope, open questions | The logotter item is no longer deferred. The answered questions are gone. | R19 to R28 and the KTDs hold the answers. |
| Success Criteria | Count only on unused days and name the groups. | The first four days selected the form. |

### Key Technical Decisions

- KTD1. **A logistic formula gives the FT8 figure.** It uses all path weights inside the limit, the usual count, the sign "heard near now", the region and the band. The present sum stops at the first full ring, so it can fall when more reports arrive. The sum over all rings only rises. Governed by R3, R5, R18.
- KTD2. **The correction values are Go constants with two sets.** One set is for figures with usual values, the other for figures without them. A Go file is typed and needs no new embed. The replay test fits both sets again before go-live. The values in the Appendix are only the starting point. Governed by R4, R14.
- KTD3. **The usual count comes from the from-here day curves.** `fromHereDayEntry` reads all bands and regions of an area with one query per day and keeps the result. Its value holds the sums and the number of covered days for each slot. `fromHereDayCurvesFor` drops the covered days, so the check waits on the entry itself, as `home_compare.go` does. A request waits at most `fromHereDayWait` and then uses the second set. The value belongs to the half hour that the figure predicts, from now to 30 minutes later. It weighs the two slots that this half hour touches by their overlap. This is a linear interpolation, so the figure does not jump at a slot change. The interpolation is not tested yet, because the replays used only times at the half hour, where one slot counts alone. U7 tests it. Governed by R3, R4, R11.
- KTD4. **One pure function makes the figures, for the server and for the test.** The caller passes the history view, the home area, the usual counts and the end of the window. The handler and the replay call the same code. Governed by R12.
- KTD5. **The figures have their own accumulator for 30 minutes.** Its window ends at `evalNowFor(wall, 30)`, and its age weights use this end and 30 minutes. The window of the request can end at another time, because a 60-minute window never shifts for a late feed. The history gets one scan over both time windows. The second accumulator exists only when the requested window differs from 30 minutes. Governed by R16, R11.
- KTD6. **Reports of the DX station go to the sign and never to the evidence.** The scan compares calls with `matchCall`, in both roles, before the reach test. A report with the DX station as sender and a receiver in the home area sets the sign. It works also when the locator in the report is far from the assumed place. Governed by R15, R18.
- KTD7. **The late-feed rule reads the measured delay directly.** It uses `pskrFeedLag.estimate` and `noShowMaxLagSec`, as `noShowAt` does. `evalNowFor` returns a delay of 0 for a feed that is more than 30 minutes behind, so it cannot serve here. The feed also counts as broken when the newest PSKReporter report in the view is older than 10 minutes. The same applies when more than 10 minutes of the 30-minute window are missing after a restart. `liveHistoryCompleteSince`, `liveHistoryGapStart` and `liveHistoryGapEnd` give the missing part. This covers a server that measured no arrivals yet and a server that started a moment ago. Governed by R27.
- KTD8. **New fields add to the answer, and `confidence_pct` becomes null without a figure.** The field is already null for an unknown station, so the shape stays the same. The table below lists the new fields. Governed by R2, R7, R8, R26.
- KTD9. **The confirmed areas are a list of home squares.** The list belongs to the correction values and holds the center square of each area that passed. It is empty until a test passes. A neighbor square is not confirmed, even when its area overlaps. Governed by R13, R28.
- KTD10. **The calculation stays in its own files.** `dx_conditions.go` and `hot_bands.go` do not change. `CLAUDE.md` forbids path scoring in the shared conditions analytics, and U8 makes `chase_check` an explicit exception there.
- KTD11. **An unknown region uses the second set and the average region value of the fit.** A region value of 0 is far above that of most regions, so it states too much. A band without its own value gets 0. Governed by R4, R28.
- KTD12. **The FT8 figure lies between 1 and 99.** The formula never reaches 0 or 100, and rounding must not claim it. This keeps R5 true for very small chances. The CW and SSB figures can be 0 (R6).
- KTD13. **logotter colors a mark from 30% on.** In the first replay for JO32, 35% of the FT8 cases stated 30% or more, and 61% of them were real. The value is the implementer's constant, one for all modes. The replay confirms it before the server goes live. Inherits KD7, governed by R20.
- KTD14. **"Rare chance" needs two paths or a report nearby.** The mode of the row also needs at least half of the FT8 figure. Both conditions follow from the present rule: 50% needs a path weight of about 1.4 and a mode share of at least one half. The limit of 20% of the usual days stays. Governed by R22.

### High-Level Technical Design

The figure and the shown evidence share one scan of the live history.

```mermaid
flowchart TB
  Q[Request] --> S[One scan]
  H[(Live history)] --> S
  S --> T[Path weights]
  S --> G[Heard near now]
  S --> E[Shown evidence]
  D[(Day curves)] --> U[Usual count]
  T --> F{Feed late?}
  F -->|over 10 min| N[Reason only]
  F -->|no| X[Formula]
  U --> C{Usual known?}
  C -->|yes| A[Set 1]
  C -->|no| B[Set 2]
  G --> X
  A --> X
  B --> X
  X --> P[FT8 figure]
  P --> M[CW and SSB]
  P --> K[Confirmed or not]
```

With a late feed, the answer still shows the evidence. Only the figures are missing.

The formula in both forms:

```text
logit(p) = c0 + a*ln(1+T) + b*ln(1+U) + H*max(0, c - d*ln(1+T)) + region + band

T  sum of the path weights over all rings inside the limit, last 30 minutes
U  usual count of the area for band and region in the predicted half hour
H  1 when a station in the area reported the DX on this band, else 0

without usual values: other coefficients and no term with U
```

The new fields of the answer:

| Field | Place | Content |
|---|---|---|
| `figure_version` | answer | 2. The marker of R26. |
| `figure_meaning` | answer | One sentence for R1, R2 and R7. |
| `estimated_modes` | answer | `cw` and `ssb` |
| `heard_near` | station | `{"reports": 3, "newest_age_s": 240}` with whole numbers, or null when nobody near the operator reported the station. `newest_age_s` counts seconds, as in `evidence`. U1 and U6 use the same sample answer with these names in their tests |
| `figure.basis` | station | `usual` or `no_usual` |
| `figure.confirmed` | station | true or false |
| `figure.not_confirmed` | station | List of `area`, `distance`, `band`, `region`, `no_usual` |
| `no_figure_reason` | station | `feed_late` or `unknown_station`, absent with a figure |

The order of the work until go-live:

```mermaid
flowchart TB
  L[PR1 logotter] --> LD[Deploy logotter]
  D[Save new days] --> R[Replay on new days]
  C[Build PR2] --> R
  R --> O{Criteria met?}
  O -->|no| X[Stop, ask operator]
  O -->|yes| M[Merge PR2]
  LD --> M
  M --> S[Deploy server]
```

### Assumptions

- The export of the days 22 to 25 December stays available outside the repository.
- The logger computer asks for the figures without a time window, so its evidence and figures cover the same 30 minutes.
- Programs that read JSON ignore fields that they do not know.

### Risks

- Two unused days give few cases for some bands. A band group can miss its limit by chance. More saved days are the answer, not a change of the formula.
- The correction comes from one week in winter. In another season it can be wrong. R14 gives the way to repeat it.
- The saved reports do not contain their time of arrival. The replay sees reports that the live server did not have yet, so live figures rest on slightly less evidence.
- A delay below 10 minutes also costs accuracy. In the first replay, the worst group missed by 6 points without delay, 9 points at 5 minutes and 10 points at 10 minutes.
- For a short time after 00:00 UTC, and after a change of the area size, the usual values load again. The figure then comes from the second set and can jump.
- A program that reads `confidence_pct` without a check for null fails when the feed is late. The summary function `chaseSummary` has this fault and gets its fix in U6.

### Open Questions

Both questions belong to the implementation and do not block it.

- Does the replay on unused days confirm the 30% of KTD13? If not, the constant changes in PR1 or in a small follow-up before the server goes live.
- Does logotter also show "not confirmed" (R28) in its tooltip? No requirement asks for it. The default is no. It mainly concerns stations closer than 3000 km.

---

## Implementation Units

### PR1: logotter reads the new answer

Target repo: `opsotter`. All paths in this group are relative to it.

Waits on: nothing. The group starts from the current main branch.

### U1. Path marks for the new figures

- **Goal:** logotter shows fitting marks for answers with the marker and behaves as today without it.
- **Requirements:** R19, R20, R21, R23, R24, AE7, AE8, AE9
- **Dependencies:** none
- **Files:**
  - `logotter/internal/conditions/chasecheck.go`
  - `logotter/internal/conditions/chasecheck_test.go`
  - `logotter/internal/app/chasepath.go`
  - `logotter/internal/app/chasepath_test.go`
  - `logotter/internal/stationsim/http.go`
  - `logotter/internal/stationsim/sim_test.go`
  - `logotter/frontend/src/help.md`
  - `logotter/internal/gioui/assets/help.md`
- **Approach:**
  1. Read the new fields of the answer (KTD8) and keep `figure_version` with each stored mark.
  2. Choose the limit by the marker: `chasePathGood` stays for old answers, and a second constant holds the value of KTD13.
  3. For a row that uses the FT8 figure, show the figure when `heard_near` is set and no path exists. A CW or phone row keeps "No path" or "No data", because its figure is 0 (R6). Its tooltip adds the report nearby.
  4. Add one tooltip line for R21 and one for the report nearby.
  5. Replace the note "could not place this station" by the stated reason when `no_figure_reason` is `feed_late`.
  6. Let the simulator send the new fields, so that the demo shows the new marks.
  7. Describe the new meaning of the bar in both copies of the help text.
- **Patterns to follow:** `pathMark` makes all words in Go, and both windows show them unchanged. No page code changes. Write each new text by the simple-english rule in the `AGENTS.md` of that repository.
- **Test scenarios:**
  - Covers AE7. An FT8 row with 40% and 5 paths, no marker: status `weak`. The same answer with `figure_version` 2: status `good`.
  - An FT8 row with 29% and the marker: status `weak`. With 30%: status `good`.
  - Covers AE8. The marker, 0 paths, `heard_near` 4 minutes old, FT8 45%, FT8 row: mark "FT8 45 %", and the tooltip names the report.
  - The same answer for a phone row: mark "No path", and the tooltip names the report nearby.
  - The marker, 0 paths, no `heard_near`, FT8 3%: mark "No path", as today.
  - A CW row with the marker: the tooltip has the line about estimates. Without the marker the line is absent.
  - Covers AE9. The station has a place, no figures and the reason `feed_late`: no mark, and the note names the late reports.
  - The station has no place: the note "could not place this station", as today.
  - All cases of `TestPathMarkWords` without the marker: no change of any word.
- **Verification:** The present tests pass without an edit of their expected texts. The demo shows a colored mark at 40% with the marker.

### U2. A new basis for "rare chance"

- **Goal:** The "rare chance" mark still appears after the correction, because it no longer depends on a high figure.
- **Requirements:** R19, R22
- **Dependencies:** U1
- **Files:**
  - `logotter/internal/app/chaserare.go`
  - `logotter/internal/app/chaserare_test.go`
- **Approach:** For an answer with the marker, `chaseRareRowsLocked` applies KTD14 instead of the test for status `good`. For an answer without it, the present test stays.
- **Patterns to follow:** The gate in `chaseRareRowsLocked` and the table test `TestChaseRareChanceGate`.
- **Test scenarios:**
  - The marker, a CW row, 5 paths, FT8 12%, CW 10%, open on 4 of 30 days: rare chance.
  - The same row with 1 path and no report nearby: no rare chance.
  - The marker, an FT8 row, 0 paths, a report nearby, open on 4 of 30 days: rare chance.
  - The marker, a phone row, 5 paths, FT8 40%, SSB 5%: no rare chance.
  - The marker, 5 paths, open on 7 of 30 days: no rare chance.
  - No marker, a CW row with 40%: no rare chance, as today.
- **Verification:** All present cases of the gate test pass without the marker.

### PR2: the server gives corrected figures

Target repo: `horstreporter`. All paths in this group are relative to it.

Waits on: PR1, which must be deployed on the logger computer before this group merges. The work itself does not wait.

This group stays separate because it belongs to another repository and must not merge before PR1 is deployed.

### U3. Save unused days

- **Goal:** Raw reports and daily counts of days after 25 December 2026 exist outside the repository.
- **Requirements:** R13, R14
- **Dependencies:** none
- **Files:** none in a repository. The export script lies outside, at `/home/io/wr/storm-2026-12/export.sh` on the operator's machine.
- **Approach:**
  1. The user timer `horst-storm-export.timer` runs the script in the mode `export` on 28 December 2026 at 05:00 UTC. Make sure that this run succeeded. If it failed, the operator runs the script before 00:00 UTC on 30 December.
  2. The script then holds 26 and 27 December complete, with the daily counts.
  3. The script ends with 27 December by its fixed dates. For later days, make a copy outside the repository and change the dates in the copy.
  4. Check that the script reports no incomplete hour for the new days.
- **Execution note:** Do this first. The server deletes raw reports after 4 days, and nothing can bring them back.
- **Test scenarios:** Test expectation: none -- the unit saves data and changes no code.
- **Verification:** 48 raw files for 26 and 27 December exist, each with rows. A file with only a header is a gap and is written down.

### U4. Pure calculation and clean evidence

- **Goal:** One function gets history, area and time, and returns evidence without the reports of the DX station. It also returns the sign "heard near now".
- **Requirements:** R15, R16, R18, R9, AE6
- **Dependencies:** none
- **Files:**
  - `cmd/horstreporter/chase_check.go`
  - `cmd/horstreporter/chase_check_test.go`
- **Approach:**
  1. Split `computeChaseCheck` into the part that reads clock, hub and caches, and the pure part of KTD4.
  2. Give each `chaseAcc` the call of its DX station and apply KTD6 in `chaseScan`.
  3. Skip such a report completely for this entry, also for `stations_near_dx`.
  4. Add the accumulator of KTD5 and the sum of the path weights over all rings.
- **Execution note:** Add rows with reports of the DX station to the test history first. The present test data has none.
- **Patterns to follow:** The zero-copy view of `snapshotHubHistoryWindow`. The scan stays free of allocations per message, except for a new path or station.
- **Test scenarios:**
  - A request with `minutes=60` and one with `minutes=30` over the same history, with a feed delay of 8 minutes. The inputs of the figure are equal, and the evidence differs.
  - Covers AE6. Two stations in one square, and only the first one was reported by a home receiver: the paths of both answers are equal, and only the first one has the sign.
  - The DX station reports a home station: no path, no sign.
  - The DX station reports a third station near itself: `stations_near_dx` stays unchanged.
  - A home station reported the DX station 40 minutes ago, with `minutes=60`: no sign.
  - A home station reported the DX station on 40m, and the request is for 20m: no sign.
  - A request with `minutes=60` and one with `minutes=30` over the same history: equal inputs for the figure, different evidence.
  - A report from `W1AW/P` for the request `W1AW`: treated as the DX station.
  - The rings hold 3 path weights inside and 2 outside: the shown evidence stops at the inner rings, and the sum for the figure is 5.
- **Verification:** The present evidence tests pass, except where R15 changes a count.

### U5. The formula and its inputs

- **Goal:** The FT8 figure comes from the corrected formula, and the CW and SSB figures follow it.
- **Requirements:** R1, R3, R4, R5, R6, R13, R28, AE1, AE2, AE3, AE4, AE10
- **Dependencies:** U4
- **Files:**
  - `cmd/horstreporter/chase_figure.go` (new)
  - `cmd/horstreporter/chase_figure_coef.go` (new)
  - `cmd/horstreporter/chase_figure_test.go` (new)
  - `cmd/horstreporter/chase_check.go`
  - `cmd/horstreporter/chase_check_test.go`
- **Approach:**
  1. Put the formula, the choice of the set and the reasons for "not confirmed" into `chase_figure.go`.
  2. Put both sets, the days of the fit and the confirmed squares into `chase_figure_coef.go`. Start with the values of the Appendix.
  3. Build the area squares with `fromHereAreaGrids` and read the curves by KTD3. `fromHereWindowSegments` already gives the slots and their weights.
  4. Count a slot with fewer than `propIntelMinSampleDays` covered days as missing. A cell without reports on enough days is a real 0.
  5. Replace `chaseConfidenceOf`. Keep its share for CW and SSB, taken from the paths in the ring that is used.
- **Patterns to follow:** `home_compare.go` for the use of the day curves, and `fromHereDaySource` as the place for a fake source in tests.
- **Test scenarios:**
  - Test values with c0 = -2, a = 1 and all others 0, and a sum of e² - 1: the figure is 50%.
  - Covers AE1. Equal live evidence, usual count 2 and 200: the first figure is clearly lower.
  - Covers AE2. No path, no sign, 12 active stations, North America: the figure is from 1% to 5%, and the evidence shows 0 paths and 12 stations.
  - No path and no usual reports to North America: the figure is 1% and not 0% (KTD12).
  - Covers AE3. An FT8 figure of 60% and an SSB share of one third: 20%.
  - No path but the sign is set: the FT8 figure is higher than without it, and CW and SSB are 0.
  - Covers AE4. A fake source with 2 covered days: basis `no_usual`. With 3 days: basis `usual`.
  - A source that answers after 2 seconds: basis `no_usual` within the wait of KTD3. The next request has basis `usual`.
  - Now is 12:40 UTC: the usual count weighs the slot of 12:30 with two thirds and the slot of 13:00 with one third.
  - Bouvet, a region without a name: basis `no_usual`, not confirmed, reason `region`.
  - Covers AE10. JO32 and a DX station at 1500 km on 20m: not confirmed, reason `distance`.
  - JO32 on the list, 6000 km, 20m, usual values present: confirmed. The same from JO31: not confirmed, reason `area`.
  - JO32 and 60m: not confirmed, reason `band`.
  - Both shipped sets: a figure never falls when the path sum or the usual count rises. The sign raises it for every path sum up to 1000.
- **Verification:** No test needs a database. The files `dx_conditions.go` and `hot_bands.go` have no change.

### U6. Answer, late feed and summary

- **Goal:** The answer carries the marker and its statements, and gives no figure when the feed is late or broken.
- **Requirements:** R2, R5, R7, R8, R9, R11, R26, R27, AE5, AE9
- **Dependencies:** U5
- **Files:**
  - `cmd/horstreporter/chase_check.go`
  - `cmd/horstreporter/chase_check_test.go`
  - `cmd/horstreporter/mcp_tools_chase.go`
  - `cmd/horstreporter/mcp_chase_test.go`
- **Approach:**
  1. Add the fields of KTD8.
  2. Apply KTD7 before the formula. Keep evidence and signal strength in the answer.
  3. Let `chaseSummary` handle an absent figure and a figure without paths. It names the figure, the report nearby and "not confirmed".
  4. Measure the request time (see Verification Contract).
- **Patterns to follow:** `noShowAt` for the delay, and `feed_lag_test.go` for arrivals in tests.
- **Test scenarios:**
  - `liveHistoryCompleteSince` lies 5 minutes ago and the newest report is 1 minute old. There are no figures, and the reason is `feed_late`.
  - A delay of 9 minutes: figures are present. Covers AE9. A delay of 11 minutes: no figures, and the reason is `feed_late`.
  - A delay of 45 minutes: no figures, although `evalNowFor` reports a delay of 0.
  - No measured arrivals and a newest report of 2 minutes ago: figures are present. With 12 minutes: no figures.
  - Covers AE5. An unknown station: the present null fields and the reason `unknown_station`.
  - Every answer has `figure_version` 2, the sentence with the meaning, and `cw` and `ssb` as estimated modes.
  - The names and the range of the present fields stay the same for an answer with figures.
  - The summary for paths without figures: a sentence with the reason and no crash.
  - The summary for a station with no path and a report nearby: it names the figure and the report.
  - Requests run while reports arrive, with the race detector: no finding.
- **Verification:** The handler and the MCP tool give the same figures for one request.

### U7. Replay, fit and the decision to go live

- **Goal:** A repeatable test fits the values, grades them on unused days and shows for which areas they hold.
- **Requirements:** R12, R13, R14, R17, R20, R25
- **Dependencies:** U3, U5, U6
- **Files:**
  - `cmd/horstreporter/chase_replay_test.go` (new)
  - `cmd/horstreporter/chase_figure_coef.go` (new, from U5)
- **Approach:**
  1. `TestChaseReplay` reads the directory that `HORST_CHASE_REPLAY` names. It needs the folders `raw` and `baseline` of the export. Without the variable, the test skips.
  2. It turns the raw rows into history messages and calls the pure function of KTD4. The area comes from `resolveLiveAreaFrom`, the usual counts from `computeFromHereDayCurves`.
  3. It takes the cases as the Product Contract defines them, at 15 and at 45 minutes past each hour in addition to the half hour. For each area and time it draws at most 600 far cases, 250 cases closer than 3000 km and 200 cases with 1 to 4 reports, with a fixed random seed. The areas run in parallel. The output names these limits. The two extra times test the interpolation of KTD3.
  4. Without a fit request, it grades every saved day that is not a day of the fit. JO32 must meet all four criteria, or the test fails. Other areas only print their result.
  5. It prints the tables of R12, and for JO32 the share and the truth of figures of 30% or more.
  6. `HORST_CHASE_REPLAY_FIT` holds a list of days. With it, the test fits both sets on these days with all areas and prints them as Go constants.
  7. Fit on 22 to 25 December, take over the constants, then grade on 26 and 27 December. This test failed, see First Test and Second Fit.
  8. Add an area to the confirmed squares only when it meets all four criteria on unused days. Remove `no_usual` from the reasons only when the second set meets them too.
- **Execution note:** Grade the unused days once with the final constants. A fit that includes them needs new unused days.
- **Patterns to follow:** `TestNoShowReplay` in `no_show_replay_test.go`.
- **Test scenarios:**
  - No variable: the test skips.
  - A generated directory with invented calls and squares, two hours long: the reader gives the expected cases and results.
  - A case whose station has 4 reports in the next 30 minutes: it counts only in the table for 1 to 4 reports.
  - A half hour without raw reports: it gives no cases and no false "not heard".
  - Invented cases drawn from known coefficients: the fit finds each value within its error range.
  - Twelve areas, among them KG33, GG66 and MK82 with few receivers: each one prints its result (R17).
- **Verification:** The output for unused days is in the pull request, with numbers only. It has no callsign and no locator of a station. The list of confirmed squares matches this output.

### U8. Descriptions

- **Goal:** Every description of the figure says what it means, how it was tested and where it does not hold.
- **Requirements:** R2, R10, R28
- **Dependencies:** U6, U7
- **Files:**
  - `docs/api.md`
  - `cmd/horstreporter/mcp_tools_chase.go`
  - `cmd/horstreporter/mcp.go`
  - `cmd/horstreporter/mcp_test.go`
  - `CLAUDE.md`
  - `CONCEPTS.md`
- **Approach:**
  1. In `docs/api.md`, replace the confidence rule, the zero for missing paths and the sentence that the endpoint reads no Postgres data. Add the new fields, the test result, its days and its limits.
  2. In the tool description, remove "provisional" and state the meaning, the 5 reports and the result with 1 to 4 reports.
  3. Add an entry to the assistant's glossary in `mcp.go`.
  4. In `CLAUDE.md`, name the exception next to the ban on path scoring. `chase_check` states a figure per station in its own files and adds nothing to `dx_conditions.go` or `hot_bands.go`.
  5. In `CLAUDE.md`, list the new files and the replay with its variable.
  6. In `CONCEPTS.md`, add the chase figure and separate it from Confidence.
- **Test scenarios:**
  - The tool list: the description of `chase_check` has no "provisional" and names the 30 minutes and the 5 reports.
  - The glossary resource: it has an entry for `chase_check`.
- **Verification:** The rule and the numbers in `docs/api.md` match the shipped constants and the output of U7.

---

## First Test and Second Fit

The test on 26 and 27 December ran on 28 December 2026 and failed for JO32. Eight groups missed a limit, and all five groups for all bands stated too much:

| Stated on average | Came true | Cases |
|---|---|---|
| 3% | 1% | 41,306 |
| 18% | 10% | 15,610 |
| 39% | 30% | 9,287 |
| 60% | 53% | 7,753 |
| 83% | 79% | 11,844 |

The operator then chose own correction values for each area. The two tested days joined the fit, so they do not count as a test any more.

The form was chosen before any new day was read. The values were fitted on three of the six days and graded on the other three, in all 20 combinations:

| Form | Missed limits per area | Worst group, all bands | JO32 meets all limits |
|---|---|---|---|
| Shared values | 7.1 | 12.2 points | 0 of 20 |
| Own offset only | 4.2 | 8.4 points | 0 of 20 |
| Own offset and slopes | 3.6 | 6.7 points | 0 of 20 |
| Own full set, pull 100 toward the shared one (chosen) | 2.7 | 6.6 points | 8 of 20 |
| The same with own slopes for each band | 2.6 | 6.7 points | 9 of 20 |

A pull between 10 and 300 gives almost the same result. Own slopes for each band need 16 more values per set and bring no clear gain, so they stay out.

The next test uses 28, 29 and 30 December 2026. The values, the areas and the Success Criteria stay as they are until then. If JO32 fails again, the figures do not go live, and the operator decides. Another area joins the confirmed squares only when it meets all criteria on these days.

---

## Verification Contract

Commands for PR2, from the root of this repository:

| Check | Command | Passes when |
|---|---|---|
| Server tests | `go test ./...` | all tests pass |
| History views under load | `go test -race -run HubWindow ./cmd/horstreporter` and `go test -race -run Chase ./cmd/horstreporter` | tests run in both commands, no race, all tests pass |
| Go coverage floor | `npm run test:go:coverage` | the floor in `.coverage-baseline.json` holds |
| Page check | `npm run check` | it passes, although no page file changes |
| Fit | `HORST_CHASE_REPLAY=<directory> HORST_CHASE_REPLAY_FIT=2026-12-22,2026-12-23,2026-12-24,2026-12-25,2026-12-26,2026-12-27 go test -v -count=1 -timeout 8h -run TestChaseReplay ./cmd/horstreporter` | it prints the shared pair and the pair of each area |
| Grade | `HORST_CHASE_REPLAY=<directory> go test -v -count=1 -timeout 8h -run TestChaseReplay ./cmd/horstreporter` | JO32 meets all Success Criteria on unused days |
| Concurrency | `node scripts/measure-concurrency.mjs` | no worse than before for the present endpoints |
| Request time (R11) | a Go benchmark with 50 stations on 5 bands and 750,000 synthetic reports, before and after | at most 10% slower on the same computer |

`scripts/measure-concurrency.mjs` does not call `chase_check`, so the benchmark carries the proof for R11.

Commands for PR1, in the folder `logotter` of the `opsotter` repository:

| Check | Command | Passes when |
|---|---|---|
| Page | `cd frontend && npm ci && npm test && npm run check && npm run build` | all pass, and the page is built for the Go tests |
| Go | `go vet ./... && go test ./... -race` | all tests pass |
| Windows builds | the two `go build` commands in `logotter/CLAUDE.md` | both binaries build |

The saved days hold callsigns. They stay outside both repositories, and so do all files that a replay writes.

---

## Definition of Done

- PR1 is merged, and the operator has deployed logotter to the logger computer.
- The replay on unused days meets all Success Criteria for JO32 with the shipped constants.
- The replay confirmed the limit of KTD13, or the constant changed before go-live.
- The operator saw the result of the replay before the merge of PR2.
- All commands of the Verification Contract pass.
- The answer has the marker, and no description says "provisional".
- `dx_conditions.go`, `hot_bands.go` and `static/` have no change.
- Neither repository contains saved reports, callsigns from them or locators of stations.
- Code from tries that did not work is gone, also the old percent rule and its test.

| Unit | Done when |
|---|---|
| U1 | Old answers give the old marks word for word, and new answers give the new marks. |
| U2 | The present gate test passes, and the new cases pass. |
| U3 | The files for 26 and 27 December are complete, or their gaps are known. |
| U4 | Reports of the DX station change only the sign. |
| U5 | The figure follows both sets, and the reasons for "not confirmed" are correct. |
| U6 | A late feed gives a reason, and the summary handles it. |
| U7 | The constants and the confirmed squares match the printed result. |
| U8 | All descriptions match the behavior. |

---

## Appendix

### Starting values for the fit

These values come from a separate replay with all 12 areas and all four days. That replay used its own program and not the server's code. They have no test of their own on other days. U7 replaces them.

| Value | With usual values | Without usual values |
|---|---|---|
| c0 | -1.855 | -2.123 |
| a | 0.610 | 0.940 |
| b | 0.344 | none |
| c | 2.765 | 2.906 |
| d | 0.289 | 0.315 |
| Region NA | -3.522 | -2.263 |
| Region SA | -1.133 | -0.178 |
| Region AF | -0.851 | 0.173 |
| Region AS | -1.993 | -0.775 |
| Region JA | -2.622 | -1.741 |
| Region OC | -0.345 | 0.039 |
| Region VK | -1.187 | -0.240 |
| Region KH6 | -0.307 | 0.071 |
| Region CAR | -0.913 | -0.338 |
| Region AN | 0.581 | 0.776 |
| Region EU | -3.751 | -2.614 |
| Band 80m | 0.050 | -0.081 |
| Band 40m | -0.548 | -0.545 |
| Band 30m | 0.661 | 0.550 |
| Band 20m | -0.411 | -0.370 |
| Band 17m | 0.300 | 0.240 |
| Band 15m | -0.082 | -0.035 |
| Band 12m | 0.709 | 0.723 |
| Band 10m | -0.679 | -0.481 |

The fit is a logistic regression with a ridge penalty of 3. The regions AN and KH6 had few cases.

### Results for each area

The formula with one set for all areas, each area in the fit, the tested day left out. The limit is 7 points for the worst group.

| Area | Worst group, points real minus stated | Band groups over 10 points |
|---|---|---|
| CM87 | +26 | 5 of 15 |
| FN31 | +2 | 1 of 22 |
| GG66 | -15 | 5 of 14 |
| IO91 | +7 | 2 of 23 |
| JM19 | -12 | 1 of 15 |
| JO32 | -5 | 0 of 22 |
| KG33 | -5 | 0 of 13 |
| KP20 | -8 | 0 of 17 |
| MK82 | +16 | 0 of 12 |
| PM95 | -18 | 8 of 21 |
| QF22 | +8 | 2 of 17 |
| RF80 | +8 | 0 of 12 |

Only JO32 meets all four criteria. KG33 has no group of at least 300 cases that states 70% or more. IO91 lies just above the limit before rounding.
