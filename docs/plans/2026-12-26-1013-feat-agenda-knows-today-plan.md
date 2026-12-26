---
title: Agenda That Knows Today - Plan
type: feat
date: 2026-12-26
topic: agenda-knows-today
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# Agenda That Knows Today - Plan

## Goal Capsule

- **Objective:** An operator knows which of the usual openings are worth waiting for today, and which open paths may end early.
- **Means:** The list of usual openings adds two signs: the last 5 days of the opening and the strength of the band now (KD1, KD3). One Go function makes every judgment (KTD1).
- **Authority order:** Requirements (R) decide product behavior. Technical decisions (KTD) decide how it is built. Units follow both.
- **Execution profile:** One pull request with units U1 to U8. No project rule asks for a split, and no part must run in production before another part. The replay test (U4) sets the switches for each band, so it ships in the same pull request.
- **Stop conditions:**
  - Stop and ask when the replay in U4 leaves no band with "doubtful" or no band with "may end early".
  - Stop and ask when a unit needs a new query on the request path that the KTDs do not name.
  - Do not loosen a limit in the Success Criteria to make a band pass.
- **Finish:** The implementer runs the Verification Contract and opens the pull request. The operator merges and deploys.

---

## Product Contract

### Summary

Each entry in the list of usual openings shows how strong the band is now compared with normal.
An entry that is usually open now says if the path is really open, and an open path can get the note "may end early".
A coming opening on the higher bands says "likely today" or "doubtful today" when the last 5 days and the band now allow it.

### Problem Frame

The Typical view lists the usual openings of the next 3 hours in two groups, "Open now, usually" and "Opens within 3 h".
Both groups come from the last 30 days.
On a weak day the list still says that 10m to North America opens at 14:00.
The tooltip of an entry in the first group says "open now" even when nothing gets through.

The app already has the facts of today in other views.
The operator must find them there and combine them with the list from memory.

Saved report counts show that this combination carries real information on the higher bands.
The tests used 16 areas on all inhabited continents and 19 days, 5 to 23 December 2026.
They judged each day only against the days before it, and left out paths to the operator's own region and to Hawaii.
"On time" means that the path was open in the first usual hour.

The first test took all openings and all counts from 3×3 squares. Each cell gives the share on time and the number of cases, by the rule of R5 and R20:

| Band | Doubtful, 60 min before | Doubtful, 120 min before | Likely, 60 min before | Likely, 120 min before |
|---|---|---|---|---|
| 20m | 35% of 189 | 37% of 167 | 87% of 864 | 88% of 881 |
| 17m | 26% of 294 | 27% of 281 | 92% of 1127 | 92% of 1205 |
| 15m | 28% of 168 | 31% of 176 | 93% of 1161 | 92% of 1170 |
| 12m | 11% of 572 | 10% of 573 | 87% of 615 | 87% of 613 |
| 10m | 12% of 635 | 12% of 634 | 85% of 534 | 86% of 545 |

The list itself uses one square for 13 of the 16 areas.
The second test therefore took the openings from the list and only the counts from 3×3 squares, as the app does:

| Band | All openings, on time | Doubtful, 60 min before | Doubtful, 120 min before | Likely, 60 min before | Likely, 120 min before |
|---|---|---|---|---|---|
| 20m | 88% of 3090 | 41% of 68 | 44% of 59 | 96% of 1460 | 95% of 1443 |
| 17m | 83% of 2517 | 25% of 199 | 24% of 203 | 96% of 1321 | 97% of 1433 |
| 15m | 88% of 2420 | 28% of 71 | 33% of 73 | 96% of 1440 | 96% of 1500 |
| 12m | 61% of 1841 | 13% of 363 | 13% of 363 | 91% of 672 | 91% of 723 |
| 10m | 56% of 1907 | 13% of 464 | 13% of 469 | 89% of 647 | 89% of 665 |

"Likely" holds on all five bands in both tests.
"Doubtful" holds with enough cases only on 12m and 10m in the second test.
On 20m it misses the limit, and on 17m and 15m it has too few cases or areas (R7).

An open path that is weak now, and that ended early on at least 3 of the last 5 days, often ends early again. "Early end" means that the path was not open in the last usual hour. The rows "End from the list" show what the app does:

| Squares and time before the usual end | All bands | 20m | 17m | 15m | 12m | 10m |
|---|---|---|---|---|---|---|
| All from 3×3, 90 min | 64% of 264 | 57% of 33 | 58% of 41 | 57% of 77 | 71% of 63 | 72% of 50 |
| All from 3×3, 120 min | 62% of 306 | 50% of 51 | 58% of 43 | 57% of 78 | 66% of 71 | 73% of 63 |
| End from the list, 90 min | 60% of 104 | 44% of 9 | 73% of 11 | 46% of 13 | 58% of 40 | 68% of 31 |
| End from the list, 120 min | 55% of 141 | 35% of 20 | 75% of 16 | 45% of 11 | 56% of 52 | 60% of 42 |

In the second test, 11% to 12% of all open paths ended early.
With 17m, 12m and 10m alone, the last two rows give 63% of 82 and 60% of 110.

### Key Decisions

- KD1. **An entry shows the fact and the judgment.** Governs R1, R5. (session-settled: user-directed — chosen over a judgment alone, a fact alone, and a chance in percent: the operator wants to see both)
- KD2. **Entries that are usually open now show the real state and an early end.** Governs R3, R8. (session-settled: user-directed — chosen over the real state alone, and over a change of the coming openings only: a wrong "open now" misleads)
- KD3. **The last 5 days decide first, and the band now is the second sign.** Governs R5, R6. (session-settled: user-directed — chosen over the band now together with yesterday: more judgments, and surer ones)
- KD6. **"May end early" needs a weak path now and an early end on at least 3 of the last 5 days.** Governs R8. (session-settled: user-directed — chosen over a weak path now together with an early end yesterday: that rule was right in only 53% of the cases)
- KD4. **Bands without a passed test get no judgment.** Governs R7. (session-settled: user-directed — chosen over a judgment on all bands, and over no addition on these bands: on 40m and 30m the rule adds almost nothing)
- KD5. **The rule starts with the same limits for all areas.** Governs R5, R8. (session-settled: user-approved — chosen over a separate test for each area first: a later score can show where the rule fails)
- KD7. **Facts and judgments use the 3×3 squares around the operator.** Governs R21. Chosen over the squares of the list, because one square gives too few reports for a number on more than half of the openings.
- KD8. **A path that opens before its usual start is not doubtful.** Governs R20, R22. Chosen over a judgment from the last 5 days alone: 59% of such "doubtful" openings came on time.
- KD9. **Each judgment on each band has its own switch and its own test.** Governs R7. Chosen over one switch for each band, because one judgment can pass where the other fails.

### Requirements

**Facts of today**

- R1. Each entry shows the strength of its band now as a factor of normal, for example "×0.3".
- R2. The tooltip says that this number covers far paths without the operator's own region and can therefore differ from the number in the Conditions dock.
- R3. An entry in the group "Open now, usually" says one of three things: open now, closed now but open earlier today, or not open today. "Today" means since the usual start of this opening and not the UTC day. For an entry that is usually open all day, it means the last 24 hours.
- R4. If too few reports are usual at this time to calculate a factor, the entry shows no number and the tooltip gives the reason.
- R20. A coming opening whose path is open now says "already open". It never says "doubtful today", and it can still say "likely today".
- R21. All facts and judgments of today use the 3×3 squares around the operator, also when the list uses one square. The times and the "N of M days" of the list stay as they are.

**Judgment for coming openings**

- R5. A coming opening says "doubtful today" when it came on time on at most 2 of the last 5 days. It does not say so when its band is normal or strong now. It says "likely today" when it came on time on all of the last 5 days, unless its band is weak now.
- R6. In all other cases the entry shows no judgment. A missing number for the band does not prevent a judgment. Missing days do.
- R7. Only 20m, 17m, 15m, 12m and 10m can get judgments. Each band gets only those judgments that pass its own test in the Success Criteria. In all other cases the entry details say why there is no judgment. For a band without a passed test they say "no judgment on this band yet".
- R8. An open path says "may end early" when the path is weak now and ended early on at least 3 of the last 5 days.
- R9. A judgment for a coming opening appears at most 2 hours before the usual start. "May end early" appears from 2 hours until more than 1 hour before the usual end.
- R10. The entry details give the signs behind a judgment.
- R22. A day counts as on time when the path was open in the first usual hour. An earlier opening on that day changes nothing.
- R23. There is no judgment when the operator's place is only the center of a country. There is also no judgment for an entry that is usually open all day.

**The list and other places**

- R11. Entries keep their place and order. A doubtful opening is neither hidden nor moved.
- R12. The AI assistant gives the same facts and judgments for the usual openings. The next opening in the answer about missing paths, which Horst-Kevin's panel also shows, carries its judgment too.
- R13. The line "Now usually" of the phone widget leaves out paths that are not open now. When none of them is open, the line says that nothing usual is open now. Without current facts for the area, the widget shows its present text.
- R14. When the report feed is late or broken, the list and the assistant show no facts and no judgments about today. The phone widget then shows its present text.
- R15. The judgment is visible as words and not only as color, also for a screen reader.
- R16. Paths to the operator's own region get no judgment, because the test did not cover them.
- R17. When a minimum signal for CW or SSB is active, the entries also show the judgment, with a note that it counts all reports. (Changed on 26 December 2026. Before, there was no judgment with a minimum signal.)
- R18. Each entry keeps its present line and gets a second, quiet line with the number, the state and the judgment.
- R19. A tap, a click or the Enter key opens the entry details with the text of the tooltip.

### Judgment for a Coming Opening

```mermaid
flowchart TB
  A[Coming opening] --> B{Allowed by R7, R9, R16, R23?}
  B -->|no| X[Fact only]
  B -->|yes| C{On time on how many of 5 days?}
  C -->|at most 2| H{Path open now?}
  C -->|3 or 4, or a day is missing| X
  C -->|all 5| G{Band weak now?}
  H -->|yes| O[Already open]
  H -->|no| D{Band normal or strong?}
  D -->|yes| X
  D -->|no or not known| E[Doubtful today]
  G -->|yes| X
  G -->|no or not known| F[Likely today]
```

"Already open" is a fact. An entry shows it in every branch when the path is open now.

### Acceptance Examples

- AE1. A doubtful opening
  - **Covers:** R1, R5, R10
  - **Given:** 10m to North America usually opens in one hour. 10m runs at ×0.3, and this opening came on time on 1 of the last 5 days. The path is not open now.
  - **Then:** The entry shows "×0.3" and "doubtful today". The tooltip gives both signs.
- AE2. The signs disagree
  - **Covers:** R6
  - **Given:** 15m to Japan usually opens in one hour. 15m runs at ×0.4, and this opening came on time on all of the last 5 days.
  - **Then:** The entry shows "×0.4" and no judgment.
- AE3. A lower band
  - **Covers:** R1, R7
  - **Given:** 40m to Oceania usually opens in one hour, and 40m runs at ×0.4.
  - **Then:** The entry shows "×0.4" and no judgment. The entry details say "no judgment on this band yet".
- AE4. Usual but not today
  - **Covers:** R3
  - **Given:** 12m to South America is usually open now, and no report crossed the path since the usual start.
  - **Then:** The entry says that the path is not open today. The tooltip does not say "open now".
- AE5. An early end
  - **Covers:** R8, R9
  - **Given:** 12m to North America is open and weak, usually closes in 90 minutes, and ended early on 3 of the last 5 days.
  - **Then:** The entry says "may end early".
- AE6. Too far ahead
  - **Covers:** R9
  - **Given:** An opening on 10m usually starts in 2 hours and 30 minutes. 10m is weak, and the opening did not come on the last 5 days.
  - **Then:** The entry shows the number for the band and no judgment.
- AE7. A late feed
  - **Covers:** R14
  - **Given:** The PSKReporter feed is too late to judge the present time.
  - **Then:** The list looks as it does without this work.
- AE8. Already open
  - **Covers:** R5, R20
  - **Given:** 10m to Africa usually opens in one hour and is open now. It came on time on 1 of the last 5 days, and 10m is weak.
  - **Then:** The entry says "already open" and not "doubtful today".
- AE9. Closed again, across midnight UTC
  - **Covers:** R3
  - **Given:** 20m to Oceania is usually open from 22:00 to 04:00 UTC. The path was open at 23:00 UTC and has no report in the last 30 minutes. It is 01:00 UTC.
  - **Then:** The entry says that the path is closed now but was open earlier today.
- AE10. A callsign without a known place
  - **Covers:** R23
  - **Given:** The operator entered a callsign, and the app knows only the center of its country.
  - **Then:** The entries show the facts and no judgment. The details say that the exact place is not known.
- AE11. Nothing usual is open
  - **Covers:** R13
  - **Given:** Two paths are usually open now, and neither of them is open. 40m to Oceania is next, at 21:00 UTC.
  - **Then:** The widget says that nothing usual is open now, and it names 40m to Oceania as next.

### Success Criteria

- A replay covers the 16 saved areas on different continents, at 60 and at 120 minutes before the usual start. At both times, at most 40% of the "doubtful" and at least 85% of the "likely" openings come on time. This applies to each band with that judgment.
- At each of the two times, such a test needs at least 200 cases, 8 areas and 15 days. With fewer it does not count.
- The replay uses the openings of the list and the counts from 3×3 squares, as the app does. It shows the results for each band and for each half of the test days. A band that misses a limit over all test days gets no such judgment. The halves only show how much the result depends on the period.
- The same replay also runs at 90 and at 120 minutes before the usual end. At both times, at least 60% of the paths with "may end early" end early, over all bands that show it. On each of these bands it is at least half. No minimum number of cases applies to this note, because no band reaches 200 cases in the saved days. On 17m the result rests on only 11 and 16 cases from 4 and 5 areas, and on 12m and 10m on 31 to 52 cases.
- An operator can say from one entry what is usual, what is true now and why the app gives its judgment.

### Scope Boundaries

**Deferred for later**

- A record of right and wrong judgments (see How This Work Fits Together).
- Judgments on 160m, 80m, 60m, 40m, 30m and 6m.
- Judgments in Horst-Kevin's spoken calls and in the phone widget.
- A chance in percent.

**Not part of this work**

- A forecast for tomorrow or for more than 2 hours.
- An alarm when an opening starts.
- Openings that are not usual. Other views show unusual paths.
- A forecast from openings in areas to the east. An earlier test found little gain, from 51% to 56% of the later deviation.

**Considered and not built**

- A wider area for the list itself. It changes the "N of M days" of every entry. An operator report that one square is too narrow changes this call.
- Separate limits for each area. KD5 excludes them until a score shows where the rule fails.

<!-- ce-section: work-relationships -->
### How This Work Fits Together

This plan covers one area: the list of usual openings.
The areas below are the present understanding and not a fixed roadmap. Each one gets its own requirements.

- Busy or better (`docs/plans/2026-12-26-1006-feat-busy-or-better-plan.md`)
  - Can proceed independently of this work.
  - This work uses the factor from all reports, as the test did. A change to reports per station needs a new test first.
- A link for every view
  - Can proceed independently of this work.
- Horst-Kevin's calls with a score
  - Can proceed independently of this work.
  - Enables a check of these judgments in other areas and other seasons, if it also records them.

### Dependencies and Assumptions

- The tables cover 16 areas and one winter month. No saved data covers another season.
- The good "doubtful" results on 12m and 10m come from one month of decline. The share of openings on time on these bands fell from about 87% to about 7% during the test days.
- In the first half of the test days, about half of the "doubtful" openings on 12m and 10m came anyway. The share was 38% to 53%, from 21 to 64 cases for each band, time and area size.
- "Likely" on 12m and 10m suffered from the same decline. In the second half of the test days, 70% to 74% came on time, from 109 to 138 cases.
- The rule for "may end early" was chosen on the same days that test it. Its result on new days is therefore probably worse.
- "May end early" passes only with a small margin. With openings from the list it reaches exactly 60% at 120 minutes on 17m, 12m and 10m together, and it fails with 20m and 15m.
- Neighboring paths and days are not independent. The real uncertainty is larger than the number of cases suggests.
- In the second test, 39% of the openings had no number for the band at 60 minutes, because too few far reports are usual.
- The two times before the start judge the same openings. They are not two separate proofs.
- The tests judge report counts. They therefore also contain the habits of operators, for example more activity on weekends.
- "Weak" in the tests means at most ×0.67 of the usual value. "Normal or strong" means more than that.
- Saved report counts exist outside the repository and must not enter the public repository.

### Sources / Research

- `static/almanac.js`: the list, its two groups and the tooltip with "open now".
- `cmd/horstreporter/almanac.go`: the usual openings and the present "open today" state.
- `cmd/horstreporter/almanac_consts.go`: a path counts as usual at 50% of the days, and as open with at least 2 reports in half an hour.
- `cmd/horstreporter/almanac_summary.go`: the text of the phone widget.
- `cmd/horstreporter/mcp_tools_normal.go`: the assistant's answer about today and a typical day, which already gives a factor per path.
- `cmd/horstreporter/no_show.go` and `cmd/horstreporter/no_show_handler.go`: the 3×3 squares, the 14-day history and the checks of the feed.
- `cmd/horstreporter/no_show_replay_test.go`: the pattern for a replay with data outside the repository.
- `docs/plans/2026-09-28-001-feat-qth-propagation-almanac-plan.md`: the decisions behind the list.
- `docs/ideation/2026-12-26-horstreporter-improvements-ideation.html`: the idea and the first test.

---

## Planning Contract

### Product Contract preservation

Product Contract changed. All IDs are stable, and new ones take the next unused number.

- KD6, R8 and AE5: "at least 3 of the last 5 days" replaces "yesterday", by the user's decision.
- Success Criteria: the 60% and 50% limits replace "five times as often". The minimum of 200 cases, 8 areas and 15 days replaces "at least five areas".
- KD7 and R21 (new): 3×3 squares for facts and judgments.
- KD8, R20, R22 and AE8 (new): early openings. The flowchart and AE1 follow.
- KD9 (new) and R7: one switch for each judgment on each band. R7 and AE3 carry the text for a band without a passed test.
- R3 and AE9 (new): "today" starts at the usual start of the opening.
- R23 and AE10 (new): no judgment for a country center or an all-day entry.
- R13 and AE11 (new): a text for the case that no usual path is open.
- Problem Frame and Dependencies: results from 16 areas replace the results from one area. The answered outstanding questions are gone.

### Key Technical Decisions

- KTD1. **One pure function judges.** `judgeOpening` in `cmd/horstreporter/almanac_judgment.go` (new) returns the state, the factor, the days on time, the judgment and a reason code. `almanacAgenda` calls it for each entry, so the list, the assistant, the no-show answer and the widget share one result. The function reads no clock, no cache and no database.
- KTD2. **The list gives the times, and the 3×3 squares give the counts.** The start and the length of an opening come from the lane at the radius of the list. The day facts come from ring levels 0 and 1 of `almanacAccum`, which already holds them. This needs no new query for the past days.
- KTD3. **Six complete days stay as bit masks.** The typical part keeps, for each lane and each of the last six days, 48 bits "open at 3×3". It also keeps 48 bits "feed alive" for each day and the feed median of each slot. That is about 5 KB for one area. The overlay keeps all slots of yesterday and today, with their feed totals. A lookup takes an absolute half-hour index and answers open, closed or not known. The five days count back from the date of the opening, so a start after 00:00 UTC uses today as its first day.
- KTD4. **The state comes from `hub.history`.** A path is open with at least `almanacOpenMinSpotsPSKR` reports in the last 30 minutes, up to the feed head. "Open earlier" reads the overlay from the usual start until now. `open_today` keeps its present meaning in the API, because clients read it. The web list stops using it.
- KTD5. **One number for each band.** The factor is (live + 3) / (median + 3) over all regions except the operator's own. The live window is the last 30 minutes, and the median covers the same clock window on the last 14 days. There is no number below a median of 10. The limit for "weak" is ×0.67, and the shown number is the judged number. The history comes from `noShowHistoryFor`, which uses the same 3×3 squares and the uncapped daily counts. The almanac record is not used, because it stops at 255 reports and gave factors that were wrong by up to 13 times.
- KTD6. **A path is weak by the same limit.** The value is (live + 1) / (median + 1) of the path itself, from the same live count and the same history.
- KTD7. **The facts have a status, and only `ok` shows them.** The feed rules are those of `noShowAt` and `evaluateNoShow`: a lag below 120 seconds counts as none. A lag up to 600 seconds moves the window back, and a longer lag gives no facts. World reports below 60% of normal also give no facts. In addition, the live window must start after both `liveHistoryCompleteSince` and `liveHistoryGapEnd`. A restart with or without a backfill therefore gives no false "not open" and no false low number. The no-show code has no such check. The status values are `ok`, `pending`, `feed_late`, `feed_low`, `history`, `short_history` and `restart`.
- KTD8. **A cold history never holds the list back.** The handler waits `fromHereWait` for the facts and then answers `pending` without a browser cache header. The browser asks again after 3 seconds, as the vs Home view does. An evaluation is shared for 20 seconds for each area and signal tier.
- KTD9. **The switches are constants, and the replay sets them.** The table stands in `cmd/horstreporter/almanac_consts.go` and has three switches for each band. The first positions below follow the second test. U4 confirms or changes them with the shipped code.
- KTD10. **The API change is additive.** Each agenda entry gets an object `today`, and the response gets an object `facts`. Codes stand in the JSON, and each surface has its own words.
- KTD11. **The browser only removes, it never judges.** Between two answers the clock moves entries. The browser then drops a judgment when the group of the entry changes or when R9 no longer allows it. It drops all facts of an answer that is 10 minutes old or older.
- KTD12. **The widget uses only memory.** Its request path reads no Postgres. The state needs a backed `pskrFeedLag.estimate` of at most 600 seconds and a complete live window by the rules of KTD7. A lag from 120 to 600 seconds moves the window back, as in the list. It cannot check the world total, because that needs the history.

First switch positions (KTD9):

| Band | Doubtful | Likely | May end early |
|---|---|---|---|
| 20m | off, 41% and 44% | on | off, 44% and 35% |
| 17m | off, 6 areas | on | on, 11 and 16 cases |
| 15m | off, 71 and 73 cases | on | off, 46% and 45% |
| 12m | on | on | on |
| 10m | on | on | on |

### High-Level Technical Design

The past days come from the almanac read, and the present comes from memory and the no-show history.

```mermaid
flowchart TB
  PG[(Daily counts)] --> ACC[almanacAccum]
  ACC --> TYP[Typical part, 6 day masks]
  ACC --> OVL[Overlay, 2 days]
  PG --> NSH[No-show history, 14 days]
  HUB[hub.history] --> LIVE[Live counts, 30 min]
  LAG[Feed lag] --> FACTS[Facts of now]
  NSH --> FACTS
  LIVE --> FACTS
  TYP --> AG[almanacAgenda]
  OVL --> AG
  FACTS --> AG
  AG --> J[judgeOpening]
  J --> WEB[Web list]
  J --> MCP[Assistant]
  J --> NOS[No-show answer]
  LIVE --> WID[Phone widget]
```

A request for the list with a cold history:

```mermaid
sequenceDiagram
  participant B as Browser
  participant H as Almanac handler
  participant F as Facts cache
  participant P as Postgres
  B->>H: GET /api/almanac
  H->>F: facts for the area
  F->>P: 14-day history
  H-->>B: list, facts pending
  P-->>F: rows
  B->>H: ask again after 3 s
  H->>F: facts for the area
  H-->>B: list with facts
```

Fields of `today` in an agenda entry:

| Field | Meaning |
|---|---|
| `state` | `open`, `open_earlier` or `not_open`. A coming entry has only `open` or `not_open`, and the browser shows words only for `open` ("already open"). The field is absent when the path is closed now, no half hour since the start was open and the feed was down in one of them |
| `band_factor` | the number of R1, absent below the minimum |
| `days_on_time` | 0 to 5 for a coming opening, absent with a missing day |
| `days_ended_early` | 0 to 5 for an ongoing opening, absent with a missing day |
| `path_weak` | true or false for an open path, absent without a history value |
| `judgment` | `likely`, `doubtful`, `may_end_early`, or absent |
| `reason` | code for a missing judgment |

Reason codes, in the order of the checks: `approximate_place`, `own_region`, `region_not_tested`, `all_day`, `band_not_tested`, `not_near`, `not_open`, `days_missing`, `already_open`, `signs_disagree` and `no_clear_sign`.
The check `band_not_tested` stops early only on a band without any switch for this kind of entry. When the rules give a judgment and only its own switch is off, the reason is also `band_not_tested`.

### Assumptions

- The tests used Hawaii neither as a target nor as an entry. The server therefore gives KH6 entries `region_not_tested`. The web list hides them already.
- The tests took the live value from one complete half hour. The app uses the last 30 minutes, with the median for the same clock window.
- The numbers of the second test come from a Python copy of the rules with a 14-day history. U4 repeats them with the Go code.

### Risks

| Risk | Handling |
|---|---|
| The switches rest on one month of decline | The details show the signs, and the limits stand in one table. A later score checks other seasons. |
| "May end early" passes without a margin | U4 decides with the shipped code. R7 turns the note off on a band that fails. |
| Another walk over `hub.history` for each area | One pass without allocation for each message, shared for 20 seconds, with a benchmark in U2. |
| More memory in 256 cached areas | About 5 KB of masks for each area. `TestAlmanacHeapUnder20MB` guards the read. |
| The list and the assistant answer differ | Both read `today` from the same agenda. |

### Open Questions

- Does "may end early" ship when the replay in U4 stays below 60% at 120 minutes? The default is no, by R7. The user decides before the merge if the default is not wanted.
- Does the phone widget draw `text` or `entries`? The app repository was not readable. This plan changes only `text`, so a widget that draws `entries` shows no change.
- How long does the 14-day history read take on the production server for a cold area? The answer decides only how often `pending` appears.

---

## Implementation Units

### U1. Day facts at 3×3

- **Goal:** The almanac cache can answer for each path if it was open in a given half hour of the last days.
- **Requirements:** R3, R21, R22, KTD2, KTD3
- **Dependencies:** None
- **Files:**
  - `cmd/horstreporter/almanac.go`
  - `cmd/horstreporter/almanac_store.go`
  - `cmd/horstreporter/almanac_today.go` (new)
  - `cmd/horstreporter/almanac_today_test.go` (new)
  - `cmd/horstreporter/almanac_test.go`
- **Approach:**
  1. Let `computeAlmanacTypical` fill the masks of KTD3 from ring levels 0 and 1, for the open counts of the tier.
  2. Let `almanacToday` hold yesterday and today at 3×3, next to its present values at the radius of the list. `openNow` keeps its present result.
  3. Let the read for the overlay alone in `readAlmanacAccum` also read the feed totals of yesterday and today. It is one small query in the same transaction.
  4. Add the lookup by absolute half-hour index. The overlay answers for yesterday and today, and the masks answer for older days.
  5. Add two pure helpers on top of the lookup: days on time for a start, and days with an early end for an end.
- **Patterns to follow:** `activeSlotDays`, `almanacIsAlive` and the fake store in `cmd/horstreporter/almanac_test.go`.
- **Test scenarios:**
  - A path has 1 report in the center square and 1 in a neighbor square in one half hour. The lookup says open, although the lane at radius 0 does not count the day.
  - A path has reports only in ring 2. The lookup says closed.
  - A start at 14:00 UTC was open at 14:30 only on 3 of 5 days and never on 2 days. The helper returns 3.
  - A day was open at 13:00 and closed from 14:00 to 15:00. For a start at 14:00 it does not count as on time (R22).
  - The feed was down in the first usual half hour on one of the 5 days. The helper returns "not known".
  - It is 23:30 UTC, and the opening starts at 00:30 UTC. The five days are today and the four days before it.
  - An opening ends at 00:00 UTC. The last usual hour lies on the day before, and the helper reads 23:00 to 00:00.
  - The overlay is refreshed alone. The answers for yesterday and today change, and the masks stay.
  - `TestAlmanacHeapUnder20MB` still passes.
- **Verification:** The lanes and `open_today` in `/api/almanac` are the same as before for the same data.

### U2. Facts of now

- **Goal:** One cached evaluation gives the live path counts, the band factors and the status of the facts for an area.
- **Requirements:** R1, R4, R14, R21, KTD4, KTD5, KTD6, KTD7, KTD8
- **Dependencies:** U1, because both units write the same new file
- **Files:**
  - `cmd/horstreporter/almanac_today.go` (new, from U1)
  - `cmd/horstreporter/almanac_today_test.go` (new, from U1)
  - `cmd/horstreporter/almanac_consts.go`
  - `cmd/horstreporter/no_show.go`
- **Approach:**
  1. Add a scan over a zero-copy window that counts PSKReporter reports for each band and region from the 3×3 squares. With a minimum signal it keeps two counts for each path: all reports, and the reports at or above the tier floor. The state uses the second count. The band factor and the path value always use all reports, because the 14-day history has no signal floor.
  2. Build the facts from plain values: the live counts, the world total, the `noShowHistory`, the feed time and the home region. This builder is pure, so the no-show code and the replay call it with their own values.
  3. Take the days and the path medians from `noShowHistory.baseline`. Add the median of the band sums over the same days.
  4. Read lag, history, live window and world total as `noShowAt` does, and add the restart check of KTD7. Wait for the history before you take a slot of the semaphore, and wait as long as the 20-second timeout of the read. The status `history` means that the read failed or that there is no store. While the read runs, callers get `pending`.
  5. Cache the result with `newAsyncCache` by square, tier and a step of 20 seconds. Limit parallel evaluations with a semaphore, as `noShowSlots` does.
- **Execution note:** Write the comparison with `scanPropIntelV2WindowMode` first. It proves that live counts and stored counts have the same unit.
- **Patterns to follow:** `noShowWorldTotal`, `noShowClosed`, `newFromHereMatcher` and `newRawRegionMemo`.
- **Test scenarios:**
  - With the floor −10 dB, a band has 17 far reports, a median of 17, and 5 reports at or above the floor. The factor is 1.0, and the state of each path uses only the reports at or above the floor.
  - The backfill was complete, `liveHistoryCompleteSince` is 60 minutes ago, and `liveHistoryGapEnd` is 10 minutes ago. The status is `restart`.
  - The history read takes 10 seconds. The status is `pending` until it ends and never `history`.
  - The scan and the count of `scanPropIntelV2WindowMode` for the profile `pskr` agree on a synthetic window with mixed-case locators and reports inside the area.
  - With the floor −10 dB, a report at −12 dB does not count and a report at −10 dB counts.
  - The scan allocates nothing for each message, checked with `testing.AllocsPerRun` on two window sizes.
  - A band has 7 far reports and a median of 17. The factor is 0.5.
  - A band has a median of 9. The factor is absent, and the status stays `ok`.
  - Reports to the operator's own region change neither the live value nor the median of the band.
  - The lag is 300 seconds. The live window and the clock window of the median both end 300 seconds earlier.
  - The lag is 700 seconds. The status is `feed_late`, and no history read starts.
  - The world total is 50% of its median. The status is `feed_low`.
  - The complete history starts 10 minutes ago. The status is `restart`.
  - The history has 9 usable days. The status is `short_history`.
  - The history read is slower than the wait. The answer is `pending`, and a later call gets `ok` from the same read.
  - A no-show answer and a list answer for one area in the same half hour cause one history read.
- **Verification:** `go test -race` passes. A benchmark over 250,000 messages takes no longer than `scanPropIntelV2WindowMode` with the same squares.

### U3. The judgment and the API

- **Goal:** Each agenda entry carries its facts and its judgment.
- **Requirements:** R3, R5, R6, R7, R8, R9, R10, R16, R17, R20, R22, R23, KTD1, KTD7, KTD8, KTD9, KTD10
- **Dependencies:** U1, U2
- **Files:**
  - `cmd/horstreporter/almanac_judgment.go` (new)
  - `cmd/horstreporter/almanac_judgment_test.go` (new)
  - `cmd/horstreporter/almanac_consts.go`
  - `cmd/horstreporter/almanac.go`
  - `cmd/horstreporter/almanac_handler.go`
  - `cmd/horstreporter/almanac_handler_test.go`
  - `cmd/horstreporter/almanac_preliminary_test.go`
  - `cmd/horstreporter/no_show_handler.go`
  - `docs/api.md`
  - `CLAUDE.md`
  - `CONCEPTS.md`
- **Approach:**
  1. Add the limits and the switch table to `cmd/horstreporter/almanac_consts.go`, with the replay named as their source.
  2. Write `judgeOpening` with the checks in the order of the reason codes. It takes the switch table as a value, so the replay can turn all switches on.
  3. Give `almanacAgenda` the absolute time and the facts. Without usable facts it returns the entries without `today`.
  4. Keep the present callers working. `noShowAt` passes no facts until U7.
  5. Add `today` and `facts` to the response. Send `Cache-Control: no-store` with `pending`.
  6. Document the fields, the status values and the reason codes in `docs/api.md`. Correct its outdated read budget of 4 seconds to 10 seconds in the same section.
  7. Add the new files to `CLAUDE.md`, and the terms "on time" and "early end" to `CONCEPTS.md`.
- **Execution note:** Implement `judgeOpening` test-first with a table of cases.
- **Test scenarios:**
  - 20m has 1 of 5 days on time, a factor of 0.4 and a closed path, and its switch for doubtful is off. There is no judgment, and the reason is `band_not_tested`.
  - The feed was down in one half hour since the start, and no other half hour was open. The state is absent.
  - Covers AE1. 10m, 60 minutes ahead, 1 of 5 days on time, factor 0.3, path closed. The judgment is `doubtful`.
  - Covers AE2. 15m, 5 of 5 days, factor 0.4. There is no judgment, and the reason is `signs_disagree`.
  - Covers AE3. 40m, 60 minutes ahead, factor 0.4. The factor is present, and the reason is `band_not_tested`.
  - Covers AE4. The start was 2 hours ago, and no half hour since then was open. The state is `not_open`.
  - Covers AE5. 12m, open, path value 0.5, 90 minutes before the end, 3 of 5 early ends. The judgment is `may_end_early`.
  - Covers AE6. 10m, 150 minutes ahead, 0 of 5 days. The reason is `not_near`.
  - Covers AE8. 10m, 1 of 5 days, weak band, path open. The state is `open`, and the reason is `already_open`.
  - Covers AE9. A window from 22:00 to 04:00 UTC, open at 23:00, no live reports at 01:00. The state is `open_earlier`.
  - Covers AE10. The place is a country center. The facts are present, and the reason is `approximate_place`.
  - A path was open at 20:00 UTC, and its window starts at 22:00 UTC. At 23:00 UTC the state is `not_open`.
  - 10m, 2 of 5 days, no factor. The judgment is `doubtful`. With 3 of 5 days there is none.
  - 20m, 5 of 5 days, path open. The judgment is `likely`, and the state is `open`.
  - 10m, 1 of 5 days, factor 0.68. The reason is `signs_disagree`. With 0.67 the judgment is `doubtful`.
  - 120 minutes before the start and before the end, a judgment is possible. At 121 minutes there is none.
  - 60 minutes before the end there is no `may_end_early`. At 61 minutes it is possible.
  - 12m, weak and open, with 2 of 5 early ends. There is no `may_end_early`.
  - One of the 5 days is not known. The reason is `days_missing`.
  - A request with `min_snr` gives the judgment, its days count all reports, and the state uses the floor.
  - A path to the home region gives `own_region`, and an all-day window gives `all_day`.
  - Covers AE7. The facts have the status `feed_late`. The agenda has no `today`, and all present fields are unchanged.
  - The handler answers `pending` with `no-store` on a cold history, and with `max-age=60` on a warm one.
- **Verification:** The present agenda tests pass with unchanged expectations for the present fields.

### U4. Replay with the shipped code

- **Goal:** A test runs the shipped rules over saved days and proves or changes the switch table.
- **Requirements:** R7, KTD9, all measured Success Criteria
- **Dependencies:** U3
- **Files:**
  - `cmd/horstreporter/almanac_replay_test.go` (new)
  - `cmd/horstreporter/almanac_consts.go`
  - `CLAUDE.md`
- **Approach:**
  1. Add `TestAgendaTodayReplay`. It skips unless `HORST_AGENDA_REPLAY` names a directory outside the repository.
  2. Read one file `rings-<square>.csv` for each area with ring, band, slot, region, day and count. Read `ingest.csv` as `TestNoShowReplay` does.
  3. Feed `almanacAccum` for each test day with the days before it, and take the real list from it. Build the history and the live counts from rings 0 and 1.
  4. Judge at 60 and 120 minutes before each start, and at 90 and 120 minutes before each end. Use the last complete half hour as the live window. Turn all switches on for the measurement.
  5. Print cases, areas, days and shares for each band, judgment, time and half of the test days.
  6. Fail when a switch is on and its judgment misses the Success Criteria. Report a switch that is off although its judgment passes.
  7. Set the switch table to the result, and correct the numbers in this plan when they differ.
- **Execution note:** Create the input files from the saved counts for each square outside the repository. The present replay files hold 3×3 sums without a ring and are not sufficient.
- **Patterns to follow:** `TestNoShowReplay` in `cmd/horstreporter/no_show_replay_test.go`.
- **Test scenarios:**
  - Without the environment variable the test skips.
  - With 16 areas and 35 days it judges 19 days, 5 to 23 December.
  - With the first switch positions, the shares lie close to the second test in the Problem Frame. A larger difference gets an explanation before the merge.
  - With "doubtful" turned on for 20m, the test fails and names the band.
- **Verification:** The replay passes with the committed switch table. The pull request text contains its summary, without callsigns.

### U5. The list in the browser

- **Goal:** Each entry shows a second line and opens its details.
- **Requirements:** R1, R2, R3, R4, R7, R10, R11, R14, R15, R17, R18, R19, R20, KTD8, KTD11
- **Dependencies:** U3
- **Files:**
  - `static/almanac.js`
  - `static/style.css`
  - `static/info.md`
  - `static/info.fr.md`
  - `static/info.ja.md`
  - `test/almanac.test.js`
- **Approach:**
  1. Write the words in one place: one function gives the second line, and one gives the full details. The tooltip and the details share the second function.
  2. Put a real button with `aria-expanded` and `aria-controls` into each row. The details open below the row, so the list needs no floating box.
  3. Let the second line span the grid row in a quiet color. Keep the first line as it is.
  4. Take "open now" in the tooltip from `today.state` and no longer from the group of the entry. Draw the outline of an open bar only for an open path. Without facts, keep the present text and outline.
  5. Let `retimeAgenda` drop judgments and old facts by KTD11.
  6. Keep the open entry by band, region and start slot over each new render. Extend `captureFocus` and `restoreFocus`, and let `updateNowLines` use them.
  7. Ask again after 3 seconds while the status is `pending`, and only while the panel is visible.
  8. Add one sentence about today's facts to the Typical line of the three info files.
- **Patterns to follow:** `PENDING_RETRY_MS` in `static/home-compare-view.js` and the buttons in `static/settings-panels.js`.
- **Test scenarios:**
  - A coming entry with `not_open` and `likely` shows "likely today" and not "not open today".
  - Covers AE1. The second line reads "×0.3" and "doubtful today". The details name the band factor and "on time on 1 of the last 5 days".
  - Covers AE3. The details of the 40m entry read "no judgment on this band yet".
  - Covers AE4. The entry reads "not open today", and its tooltip does not contain "open now".
  - Covers AE7. An answer without `today` renders the same rows as before this work, with no second line.
  - Covers AE8. The entry reads "already open" without "doubtful today".
  - An entry without a factor shows no "×", and its details say that too few reports are usual.
  - The details name the far paths and the difference from the Conditions dock (R2).
  - Two entries, the second one likely. The order is the same as without judgments.
  - An upcoming entry with `doubtful` starts 1 minute later on the clock of the browser. The judgment is gone, and the state stays.
  - An entry with `may_end_early` reaches 60 minutes before its end. The note is gone.
  - Quiet refreshes fail for 10 minutes. The facts and judgments are gone, and the list stays.
  - A click and the Enter key open the details, and a second one closes them.
  - The minute tick renders the list again. The details stay open, and the focus stays on the button.
  - An answer with `pending` causes one new request after 3 seconds. Hiding the panel stops it.
- **Verification:** `npm run check` passes. A look at 360 px and at phone width shows no cut second line. On a phone the button is at least 40 px high.

### U6. The assistant

- **Goal:** `today_vs_typical` gives the same facts and judgments as the list.
- **Requirements:** R12, R14, R17
- **Dependencies:** U3
- **Files:**
  - `cmd/horstreporter/mcp_tools_normal.go`
  - `cmd/horstreporter/mcp_test.go`
  - `docs/api.md`
- **Approach:**
  1. Copy `today` from the agenda into `mcpTodayRow`. Name the factor `band_vs_normal`, because `vs_normal` already means the path.
  2. With usable facts, take `open_now` from the state. The path values from `prop_intel/v2` stay as they are.
  3. Ask for the facts with the longer wait `noShowHistoryWait` before the tool calls the handler, so the first answer already has them.
  4. Without usable facts, leave the new fields out and add a warning with the reason.
  5. Put state and judgment as words into `todaySummary`, and extend the description of the tool.
- **Test scenarios:**
  - An ongoing entry with `not_open` gives `open_now: false`, and the summary says "not open today".
  - An upcoming entry with `likely` gives the word in the row and in the summary.
  - The feed is 700 seconds late. The rows have no new fields, and the warnings name the late feed.
  - A request with `min_snr` returns facts and no judgment.
  - Without Postgres the tool returns the same error as before.
- **Verification:** For one area and time, the assistant and `/api/almanac` give the same state and judgment for each entry.

### U7. The next opening in the no-show answer

- **Goal:** The next opening carries its judgment, and Horst-Kevin's panel says it.
- **Requirements:** R12
- **Dependencies:** U3
- **Files:**
  - `cmd/horstreporter/no_show.go`
  - `cmd/horstreporter/no_show_handler.go`
  - `cmd/horstreporter/no_show_test.go`
  - `static/no-show.js`
  - `static/no-show.test.js`
  - `docs/api.md`
- **Approach:**
  1. Build the facts in `noShowAt` from the values that it already has: `History`, `Live`, `LiveWorld` and `Home`. This adds no scan and no read.
  2. Pass them to `almanacAgenda`, and copy the judgment into `noShowOpening` as an optional field.
  3. Add one short sentence for "likely" and one for "doubtful" to the English and German texts. The choice of the opening stays as it is.
- **Test scenarios:**
  - The next opening is 10m to North America in 60 minutes with `doubtful`. The answer carries the field, and both languages say it.
  - The next opening is on 40m. The field is absent, and the text is the same as before.
  - A late opening with a judgment does not move before an earlier one without a judgment.
  - An answer older than 5 minutes still drops the next opening with its judgment.
- **Verification:** `TestNoShowReplay` gives the same result as before.

### U8. The phone widget

- **Goal:** "Now usually" names only paths that are open now.
- **Requirements:** R13, R14, KTD12
- **Dependencies:** U2
- **Files:**
  - `cmd/horstreporter/almanac_summary.go`
  - `cmd/horstreporter/prop_intel_test.go`
  - `docs/api.md`
- **Approach:**
  1. Get the live counts of the 3×3 squares from memory with the checks of KTD12.
  2. Filter the ongoing entries first, and then keep the first three.
  3. When no usual path is open, start the text with "Nothing usual open now". The part "Next" stays.
  4. Leave `entries` and all other fields as they are.
- **Test scenarios:**
  - The backfill was complete, but the restart gap ended 10 minutes ago. The widget shows its present text.
  - Four paths are usual now, and the first is closed. The text names the other three.
  - Covers AE11. Two paths are usual, and none is open. The text is "Nothing usual open now. Next: 40m OC ~21:00".
  - The feed is 700 seconds late, or fewer than 50 reports arrived in the last two minutes. The text is the present one.
  - The live history is complete for only 10 minutes. The text is the present one.
  - No path is usual in the next 12 hours. The text is the present "Nothing usually open in the next 12 h".
  - The request causes no store read, as `TestPropIntelSummaryAlmanacWarm` checks.
- **Verification:** With a cold almanac cache the body is identical to the present one.

---

## Verification Contract

| Command or check | Applies to | Proves |
|---|---|---|
| `go test ./...` | U1 to U8 | all backend rules and API shapes |
| `go test -race ./cmd/horstreporter/` | U2, U3, U7, U8 | shared caches and views of `hub.history`, with `hub_view_test.go` |
| `HORST_AGENDA_REPLAY=<dir> go test ./cmd/horstreporter -run TestAgendaTodayReplay -v` | U4 | the switch table against the Success Criteria |
| `HORST_NO_SHOW_REPLAY=<dir> go test ./cmd/horstreporter -run TestNoShowReplay -v` | U2, U7 | the no-show answer is unchanged |
| `npm run check` | U5, U7 | type check, browser tests and the coverage floor of `static/` |
| `npm run test:go:coverage` | U1 to U8 | the coverage floor of `cmd/horstreporter` |
| `node scripts/measure-concurrency.mjs` before and after | U2, U7, U8 | no loss in requests per second, peak memory or ingest wait |
| A look at the dock with `go run ./cmd/horstreporter -dev -port 8080` and Postgres | U5 | second line, details, keyboard and phone width |

The replay data stays outside the repository. Tests in the repository use synthetic counts and invented callsigns only.
The Mercator performance check does not apply, because this work does not touch the map.

---

## Definition of Done

- All units meet their Verification lines, and all commands in the Verification Contract pass.
- The replay with the shipped code passes with the committed switch table, and its summary stands in the pull request text.
- The numbers in the Problem Frame and in KTD9 agree with the replay, or the text names the difference.
- Without usable facts, the list, the assistant and the widget behave as they do today.
- The ingest path and `MQTTMessage` are unchanged, and no file under `static/vendor/` changed.
- `docs/api.md`, `CLAUDE.md` and `CONCEPTS.md` describe the new fields, files and terms.
- The repository contains no callsigns from saved reports and no saved counts.
- Code from abandoned attempts is removed from the change.
