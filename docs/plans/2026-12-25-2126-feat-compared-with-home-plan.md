---
title: Compared with Home - Plan
type: feat
date: 2026-12-25
topic: compared-with-home
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# Compared with Home - Plan

## Goal Capsule

- **Objective:** An operator who travels knows what the HF bands offer at the new place that home does not, and what is missing there.
- **Means:** A portrait of the current place in HorstReporter, led by a matrix of differences from the home place (KTD1, KTD3).
- **Product authority:** The operator who asked for it. The decisions below come from that dialogue.
- **Authority order:** The Product Contract wins on behavior. The Planning Contract wins on mechanism.
- **Execution profile:** One pull request with seven units. No schema change and no new stored data.
- **Stop conditions:** If an acceptance example fails with complete data in U7, stop and ask the operator.
- **Finish:** The executor runs the Verification Contract. The operator decides about commit, push and deployment.
- **Open blockers:** None.

---

## Product Contract

### Summary

HorstReporter gets a "Compared with home" portrait of the current place.
A matrix of bands and regions shows where the place has more or less than home at any hour of a normal day.
Each path opens into its daily curve at both places, with a likely reason and a mark for an unusual day.

### Problem Frame

An operator from Lengerich (JO32) knows from experience which bands reach which regions at which hour.
In Artà on Mallorca (JM19) or Morokulien (JO69), that experience fails.
The operator cannot tell a normal feature of the place from an event of the day.

HorstReporter describes one place at a time.
To find a difference, the operator must open two places in turn and compare them from memory.
The existing side-by-side tool (`compare_areas`) measures each area against its own normal.
It answers "is today unusual here". It does not answer "how does here differ from home".

Raw numbers mislead because the places have very different numbers of active stations.
The test data covers equal areas and leaves out some daytime paths.
It has 4.6 million reports per normal day around JO32, 1.0 million around JM19 and 0.6 million around JO69.
The Almanac rule "usually open" needs only two reports in a half hour.
A large area passes it on an almost closed band.
For example, it lists 20m to North America from Morokulien until 00:30 UTC.
Activity at 21:00 UTC is about 2% of the daily peak.

### Key Decisions

- **Portrait led by a matrix.** The operator wants to learn the place and see all bands at once. (session-settled: user-directed, chosen over a ranked list and a leading map: the matrix shows every band together.) Governs R4, R5.
- **Usable at the radio.** The operator named the moment on site and learning the place. A purely typical view is not enough. Governs R6, R12.
- **Compare at equal total activity, not raw counts or daily peaks.** Raw counts follow the number of stations. A comparison with each path's own daily peak shows only timing. In the test data, it calls some stronger paths weaker. Governs R7, R8.
- **Home is separate from the current place.** (session-settled: user-approved, chosen over the single remembered location: home stays fixed on a trip.) Governs R1, R2.
- **Silence on a busy band counts as missing.** Silence on a quiet band does not. A false "missing" costs trust, and a hidden one fails the objective. Governs R10.

### Requirements

**Places**

- R1. The operator sets and changes the home place in the comparison view. If the current place changes, home stays the same.
- R2. If a home is set and differs from the current place, the comparison is available. In all other cases the view says what is needed and offers the control from R1.
- R3. The comparison uses areas of equal size. The view names each area in terms that the operator recognizes.

**Matrix**

- R4. The matrix shows each HF band from 160m to 10m against each far-end region. Each path reads as more than home, less than home, about the same, or unknown.
- R5. The operator selects any half hour of the day, and the matrix shows the normal difference for that time.
- R6. The view opens at the current time.
- R7. The difference at a chosen time compares the normal reports of a path at both places. Before the comparison, both places are scaled to the same total activity over the normal day. A path that is nearly closed at both places reads as about the same.
- R8. The matrix also marks a path that is clearly stronger or weaker than at home over the whole normal day. It uses the scale from R7.
- R9. The difference from R7 is the primary sign of a cell. The marks from R8 and R12 are secondary, and all signs are distinguishable without color.
- R10. A path with almost no reports at one place has two readings. If the activity on the band at that place is high enough to expect reports, the path counts as weaker there. A path that is weaker at the current place reads as less than home. A path that is weaker at home reads as more than home. If the band has too little activity to expect reports, the path reads as unknown.
- R15. The total activity in R7 includes all regions and bands of the matrix at both places. It includes paths without reports at the current time.

**One path**

- R11. A selected path shows the normal daily curves of both places together, with the chosen time marked. Each curve is a percentage of its own daily peak.
- R12. If today is clearly above or below the normal of the current place, the path has a mark at the current time.
- R13. If a reason follows from daylight, latitude or distance, a selected path shows it in one sentence. The sentence says that the reason is likely. Without such a basis, no reason appears.

**Honesty**

- R14. The view states that it uses FT8 and FT4 reports from about the last four weeks. It also states that an open path does not promise a phone contact.

### Key Flows

- F1. At the radio in a new place
  - **Trigger:** The operator changes the current place, for example to JM19. Home is JO32.
  - **Steps:** The operator opens the comparison. The matrix shows the current half hour. The operator sees what is more and less than at home, and which paths are unusual today. The operator selects one path and reads its two curves and the likely reason.
  - **Covered by:** R1, R2, R4, R6, R7, R10, R11, R12, R13
- F2. Learn the place
  - **Trigger:** The operator wants to know how a day at this place differs from home.
  - **Steps:** The operator moves through the hours and sees the matrix change. The operator selects paths that are much stronger or weaker over the whole day.
  - **Covered by:** R5, R7, R8, R11, R13

### Acceptance Examples

The figures come from the test data of 2026-12-25 with areas of 5 by 5 squares. That data left out some daytime paths, so the scaled figures are approximate. The normal values move as the four weeks move.

- AE1. **Covers R7.** **Given** home JO32 and current place JM19. **When** the time is 21:00 UTC, **then** 20m to North America reads as more than home. After scaling, the values are 654 and 24 reports per half hour.
- AE2. **Covers R7.** **Given** home JO32 and current place JO69. **When** the time is 21:00 UTC, **then** 20m to North America reads as about the same. The path is nearly closed at both places (about 2% and 1% of the daily peak). The Almanac still lists it as usually open.
- AE3. **Covers R8.** **Given** home JO32 and current place JO69. **When** the operator views 40m, **then** Japan is marked as stronger over the whole day. North America is marked as weaker. After scaling, the values are about 3.4 and 0.4 times home.
- AE4. **Covers R10.** **Given** a path with many reports at home and almost none at the current place. **When** the band is busy at the current place, **then** the path reads as less than home.
- AE5. **Covers R12.** **Given** that a path is normally active now at the current place. **When** almost no reports arrive today, **then** the path is marked as below normal today. Its normal difference from home stays visible.
- AE6. **Covers R2.** **Given** that the current place equals home. **When** the operator opens the comparison, **then** the view explains that a different place is needed.
- AE7. **Covers R10.** **Given** a path with many reports at home and almost none at the current place. **When** the band has very little activity at the current place, **then** the path reads as unknown.
- AE8. **Covers R7.** **Given** home JO32 and current place JM19. **When** the time is 00:30 UTC, **then** 40m to North America reads as more than home (about 1.9 times after scaling). The path is at 49% of its daily peak in JM19 and at 87% at home.

### Success Criteria

- The operator can name one thing that is extra and one thing that is missing at a new place within one minute.
- On the air, the marked differences match what the operator hears at Artà or Morokulien. The operator trusts them after a trip.

### Scope Boundaries

**Deferred for later**

- A map of the differences. It can become a second view.
- A look ahead to another month, such as Artà in July.
- A ranked list of differences in sentences.
- Comparison of more than two places at once.
- The mobile app and its widgets.

**Outside this work**

- Prediction for the operator's own antenna, power or local noise.
- Changes to the Almanac rule "usually open".

**Considered and not built**

- A rate limit for the new endpoint. The same query is already reachable through `prop_intel/v2`. Slow database reads after the release change this decision.
- A tool for the MCP endpoint. No requirement asks for it. An operator question to an assistant about two places changes this decision.

### Dependencies and Assumptions

- Normal values exist per far-end region, not per grid square. Raw reports are kept for 4 days by default. A normal map with finer detail needs new stored data.
- The normal daily curve of a path is the mean of the last 28 complete days. It is already available for areas of up to 7 by 7 squares.
- Assumption: activity follows propagation closely enough to compare places. Operator habits, such as local evening hours and contests, also shape the curves.
- The JM19 area of 5 by 5 squares includes Barcelona. It describes the western Mediterranean more than Mallorca alone.

### Outstanding Questions

Planning resolved the six questions that this section held:

- The limits are in KTD6.
- The rule for silence is in KTD7.
- The area size is in KTD4.
- The signs in one cell are in KTD8.
- The source of complete curves is in KTD1.
- The location in the dock is in KTD3.

### Sources and Research

- `cmd/horstreporter/prop_intel_fromhere.go` and `cmd/horstreporter/prop_intel_fromhere_detail.go`: normal values, the 28 reference days and the daily curve.
- `cmd/horstreporter/mcp_tools_compare.go`: the existing comparison of areas.
- `cmd/horstreporter/almanac_consts.go`: the "usually open" limits.
- `docs/api.md`, section `GET /api/prop_intel/v2`: the parameters `normal_day` and `silent`.
- `docs/plans/2026-09-28-002-feat-conditions-dock-plan.md`: the structure of the Conditions dock.

---

## Planning Contract

**Product Contract preservation:** Requirements unchanged. The Outstanding Questions now point to the decisions that resolve them.

### Key Technical Decisions

- KTD1. **A new endpoint returns the raw day curves of both places.** `GET /api/home_compare?qth=<current>&home=<home>` reuses `fromHereDayCurvesFor`, which already computes every band and region. The existing `prop_intel/v2` response drops paths that are quiet now, and its shape is a contract with the mobile app. Governs the data for R5, R7, R11, R15.
- KTD2. **The browser classifies the paths in a pure module.** The operator moves through 48 half hours, so a request per step is too slow. A module without DOM access keeps the rules testable.
- KTD3. **The comparison is a third horizon in the Conditions dock, next to Now and Typical.** (session-settled: user-approved, chosen over a separate window: the dock already owns visibility and polling.) Governs the placement for R2, R6.
- KTD4. **Both areas always have 5 by 5 squares.** (session-settled: user-approved, chosen over the adaptive area: `rings=auto` can give two different sizes.) The view shows no size, because the user found that it does not help. A callsign gets a line with its locator. A locator gets no line, because the dock title and the home field already show it. Implements R3.
- KTD5. **The place with the larger total is scaled down to the smaller total.** One factor serves all paths, and the other place keeps its raw values. Both totals cover the ten HF bands, all regions and all 48 slots. An exchange of the two places therefore gives the mirrored result. Implements R7, R15.
- KTD6. **The limits match the lively and quiet limits of the dock.** (session-settled: user-approved, chosen over a wider limit of 2: 1.5 also matches AE8.) The limits table below holds the values. Implements R4, R7, R8.
- KTD7. **Silence is judged against the activity of the band.** The expected count here is the raw home value of the path in that slot, times the band ratio. The band ratio is the raw band total here divided by the raw band total at home. If the band total of the other place is 0, the expected count is 0. The same rule applies to home with the places exchanged. Implements R10.
- KTD8. **One arrow is the main sign of a cell.** The arrow points up or down, and a double arrow marks a strong difference. An equal sign means about the same, an empty cell means nearly closed at both places, and a question mark means unknown. A small plus or minus in the corner shows the whole-day mark. A small dot above or below the arrow shows the today mark. Color repeats the arrow and never stands alone. Implements R9.
- KTD9. **A slow first load reports `pending`.** The day query can take about 20 seconds on a cold database. The handler waits a short time, returns `pending: true`, and the view asks again every 3 seconds. A pending answer carries `Cache-Control: no-store`, so that the browser does not repeat it from its cache. The existing server cache holds one entry per area and UTC day.
- KTD10. **The today mark uses the existing from-here view.** The view requests `prop_intel/v2` with `from_here=true`, `sources=pskr`, `rings=2`, `minutes=30` and `silent=1`. Its `qth` is the resolved square from the `home_compare` response, because the live view has no normal values for a callsign. That response already corrects for a late feed. Implements R12.
- KTD11. **Reasons follow three fixed rules.** (session-settled: user-approved, chosen over free text: a rule stays silent when it does not fit.) The reason table below holds the rules. Implements R13.
- KTD12. **Home is one value in the browser storage under `homeQth`.** The key is separate from `qth`, so a change of the current place cannot touch it. No server account exists. Implements R1.
- KTD13. **A slot with fewer than 3 covered days reads as unknown.** The curve code returns 0 for a slot without ingest, and that 0 looks like silence. The response therefore carries the covered days per slot. The value 3 is the existing `propIntelMinSampleDays`.

### Limits

"Here" is the current place. "Raw" values are reports per half hour as received. "Scaled" values follow KTD5. The ratio is (scaled here + 1) / (scaled home + 1), so that small counts do not produce large ratios. The rules apply in this order, and the first match wins.

| Order | Condition in the chosen slot | Reading |
|---|---|---|
| 1 | The slot has fewer than 3 covered days, or the total of one place is 0 | Unknown |
| 2 | The raw values here and at home are both below 5 | About the same (nearly closed) |
| 3 | Both places are below 3% of their own daily peak, and both scaled values are below 30 | About the same (nearly closed) |
| 4 | The raw value of one place is below 5, and KTD7 expects fewer than 5 there | Unknown |
| 5 | The ratio is at least 3 | More than home, strong |
| 6 | The ratio is at least 1.5 | More than home |
| 7 | The ratio is at most 1/3 | Less than home, strong |
| 8 | The ratio is at most 1/1.5 | Less than home |
| 9 | All other cases | About the same |

If the total of one place is 0, no factor exists and no whole-day mark appears.
In row 3, a place without any report all day counts as below 3%. Row 3 has the limit of 30 because 3% of a very busy path is still hundreds of reports.

The whole-day mark compares the scaled daily totals of a path. It appears at a ratio of at least 2 or at most 1/2, if one place has at least 50 scaled reports per day. If the raw daily total of one place is below 50, and KTD7 on daily totals also expects fewer than 50 there, no mark appears.
The today mark compares live with expected reports. It appears at a ratio of at least 1.5 or at most 1/1.5, if one of the two values is at least 10.

These rules gave the correct reading for AE1, AE2, AE3 and AE8 on the test data. In that data, 34% of the half hours at JM19 and 32% at JO69 show a difference. An exchange of the places gave the mirrored reading in every slot.

### Reasons

The rules apply in this order. A rule gives a reason only when the observed difference has the direction that the rule predicts. Distances and solar angles use the center of the two areas and one representative point per region. The solar angle uses the date 14 days before today, which is the middle of the reference period.

| Order | Rule | Bands | Predicts more here |
|---|---|---|---|
| 1 | Daylight: the sun is up at only one of the two places | 20m to 10m | The sun is up here |
| 1 | Darkness: the sun is up at only one of the two places | 160m to 40m | The sun is down here |
| 2 | Distance: the region is at least 1000 km nearer to one place | All | The region is nearer to here |
| 3 | Latitude: the places are at least 5 degrees of latitude apart | 30m to 10m | Here is nearer to the equator |

The representative points are a simplification, because a region is large. The word "likely" covers that.

| Region | Latitude | Longitude |
|---|---|---|
| EU | 50 | 10 |
| NA | 40 | -95 |
| SA | -15 | -58 |
| AF | 0 | 20 |
| AS | 45 | 90 |
| JA | 36 | 138 |
| OC | -5 | 160 |
| VK | -25 | 134 |
| KH6 | 21 | -157 |
| CAR | 18 | -72 |
| AN | -80 | 0 |

The distance rule does not apply to the region that contains either place. The opposite case predicts less here. Cells that read as about the same or unknown get no reason.

### High-Level Technical Design

```mermaid
flowchart TB
  H[Home control in the view] --> S[homeQth in browser storage]
  Q[Current place from the stream] --> V[Compare view in the dock]
  S --> V
  V -->|every 3 s while pending| E[GET /api/home_compare]
  E --> C[Day curve cache, one entry per area and UTC day]
  C --> D[(dx_region_baseline_daily)]
  E -->|curves of both places| M[Compare module: scale, limits, reasons]
  V -->|current slot only| T[GET /api/prop_intel/v2]
  M --> X[Matrix]
  T --> X
  X -->|selected path| P[Two curves and the likely reason]
```

The view has these states:

```mermaid
stateDiagram-v2
  [*] --> NeedsPlace: no current place
  [*] --> NeedsHome: no home stored
  [*] --> Loading: both places are set
  NeedsPlace --> NeedsHome: place arrives, no home
  NeedsPlace --> Loading: place arrives, home is set
  NeedsHome --> SamePlace: home equals the current square
  NeedsHome --> Loading: home is set
  SamePlace --> Loading: either place changes
  Loading --> Loading: pending
  Loading --> Ready: both curves arrive
  Loading --> SamePlace: server reports the same square
  Loading --> Failed: invalid place or no data
  Failed --> Loading: either place changes or retry
  Ready --> Loading: either place changes
  Ready --> SamePlace: places become equal
  Ready --> Ready: new UTC day, curves load in the background
```

### Assumptions

- The production database serves the day query for 25 squares within the existing limit of 60 seconds. The earlier test requests for the same area size succeeded.
- One total per place is a fair scale. A place with many stations on one band only distorts it, and U7 looks for that case.

### Sequencing

U1 and U2 are independent. U3 needs U1. U4 needs U2 and U3. U5 and U6 need U4. U7 is last.

### Risks

- **Two cold queries at the same time.** A first request reads two areas. The cache shares one query per area between all users, and `prop_intel/v2` already allows the same query for any locator. This plan adds no new limit.
- **Operator habits look like propagation.** A local evening with many operators raises the count. The statement from R14 and the word "likely" from R13 cover this limit.
- **A narrow dock.** The matrix has 11 region columns and the dock can be 360 pixels wide. If the matrix does not fit, it scrolls inside its own container.

---

## Implementation Units

### U1. Endpoint for the curves of two places

- **Goal:** One request returns the complete normal day curves of the current place and home.
- **Requirements:** R3, R5, R7, R15, KTD1, KTD4, KTD9, KTD13
- **Dependencies:** None
- **Files:** `cmd/horstreporter/home_compare.go` (new), `cmd/horstreporter/home_compare_test.go` (new), `cmd/horstreporter/prop_intel_fromhere_detail.go`, `cmd/horstreporter/main.go`, `docs/api.md`
- **Approach:**
  1. Resolve both places with the area resolver of the Almanac, so that locators and callsigns work and an approximate location is known.
  2. Start the fetch for both areas, then wait for both within one shared short time.
  3. Extend the day curve result with the covered days per slot. The `prop_intel/v2` output stays the same.
  4. Return the ten HF bands only. Each path has 48 values per place, and a path that exists at one place only has zeros at the other.
  5. Return the resolved square, the radius, the approximate flag and the area size in kilometers for each place. Return the UTC day of the curves too.
  6. Give the day curve lookup a variant that tells a running query from a failed one. `fromHereDayCurvesFor` returns nil for both, and it keeps its present result.
  7. Name the failing place and the reason in each 400 and 404 answer.
  8. Send `Retry-After: 60` with a 503 after a failed query, because the cache keeps a failure for 60 seconds.
- **Patterns to follow:** `almanac_handler.go` for the mapping of errors to status codes, and `prop_intel_fromhere_detail_test.go` for the fake source.
- **Test scenarios:**
  - A request with JM19 and JO32 and a fake source returns both places with radius 2 and 25 squares each.
  - A path that is silent now is present in the response.
  - A path that only home has returns 48 zeros for the current place.
  - The 6m and 2m curves of the source are absent from the response.
  - A source that blocks returns `pending: true` with status 200 and `Cache-Control: no-store`. A later request returns the curves.
  - One place that is ready and one that is not returns `pending: true` without partial curves.
  - A missing or malformed `qth` or `home` returns 400. A callsign that nobody can locate returns 404. Both name the failing place.
  - A server without Postgres returns 503. A source that fails returns 503 with `Retry-After: 60`, and not `pending`.
  - Two locators in the same square return 400 with a reason that the view can recognize.
  - A slot without covered days returns 0 covered days.
  - The existing `prop_intel/v2` tests pass without changes.
- **Verification:** The endpoint returns a complete response for two places, and `docs/api.md` describes it.

### U2. Compare rules as a pure module

- **Goal:** Two sets of curves become a reading, a whole-day mark and a likely reason for each path and slot.
- **Requirements:** R4, R7, R8, R10, R13, R15, KTD2, KTD5, KTD6, KTD7, KTD11, KTD13
- **Dependencies:** None
- **Files:** `static/home-compare.js` (new), `test/home-compare.test.js` (new)
- **Approach:** The module takes the endpoint response and returns plain objects. It has no DOM access and no clock of its own. The Limits and Reasons tables are the only source of the values.
- **Execution note:** Write the acceptance examples as failing tests first. The Appendix holds their numbers.
- **Patterns to follow:** The exported pure functions of `static/cond-now.js`, and the solar and distance helpers in `static/utils.js`.
- **Test scenarios:**
  - Covers AE1. 20m to North America from JM19 in slot 42 reads as more than home, strong.
  - Covers AE2. The same path from JO69 in slot 42 reads as about the same.
  - Covers AE3. From JO69, 40m to Japan has the whole-day mark for stronger, and 40m to North America has the mark for weaker.
  - Covers AE4. Home has 100 reports in the slot, the current place has none, and the band is busy there. The path reads as less than home.
  - Covers AE7. The same path on a band with almost no activity at the current place reads as unknown and has no whole-day mark.
  - Covers AE8. 40m to North America from JM19 in slot 1 reads as more than home.
  - The exchange of the two places turns more into less and keeps unknown as unknown, for each slot of a pair with different totals.
  - Here 0, home 30, factor 0.1425 and a band ratio of 0.1425 read as unknown, not as nearly closed.
  - Here 0, home 20, factor 0.1425 and a band ratio of 0.5 read as less than home.
  - Here 275 against 126 at home after scaling, both below 3% of their daily peak, reads as more than home.
  - Ratios of exactly 1.5 and 3 fall into rows 6 and 5 of the limits table.
  - A slot with 2 covered days reads as unknown, and a slot with 3 does not.
  - Home or current place with a total of 0 gives unknown for each path, no whole-day mark and no division by zero.
  - The scale includes a path that is silent in the chosen slot.
  - 20m to North America from JM19 in slot 42 gets the latitude reason with a December date.
  - Africa from JM19 gets the distance reason, because it is about 1240 km nearer than from JO32. South America on 20m in slot 42 is about 990 km nearer and gets the latitude reason.
  - A path that is weaker here although the place is further south gets no latitude reason.
  - A 30m path never gets the daylight reason.
  - A cell that reads as about the same gets no reason.
- **Verification:** All acceptance examples about readings pass without a browser.

### U3. Home setting and the third horizon

- **Goal:** The operator opens the comparison in the dock, sets a home, and sees the correct state.
- **Requirements:** R1, R2, R3, R14, KTD3, KTD4, KTD9, KTD12
- **Dependencies:** U1
- **Files:** `static/home-compare-view.js` (new), `static/cond-dock.js`, `static/index.html`, `static/app.js`, `static/style.css`, `test/home-compare-view.test.js` (new), `test/cond-dock.test.js`
- **Approach:**
  1. Add the third radio button with the label "vs Home". Its stored value is `home`.
  2. Keep the dock as the only owner of visibility. The view fetches and polls only while it is visible.
  3. Put the home field above the matrix, with a control that takes the current place as home.
  4. Follow the current place of the stream (`panelQth` and its event), not the typed text.
  5. Show where a callsign is located and the statement from R14 in the view.
  6. Drop a late response for an old pair of places.
  7. When either place changes, remove the old cells, curves and today marks at once. Show a loading text that says that the first load can take about 20 seconds.
  8. Store a new home only after the server accepts it. An error about the current place appears in the view and not at the home field.
  9. If a location is approximate, say so in its label, as the Typical view does.
  10. When the UTC day differs from the day of the loaded curves, request them again. Keep the matrix until the new curves arrive.
- **Patterns to follow:** `setAlmanacVisible` and the request token in `static/almanac.js`. The dock comment in `static/cond-dock.js` describes the ownership rule. `docs/solutions/conventions/keep-button-state-out-of-layout-and-text.md` applies to the controls.
- **Test scenarios:**
  - Covers AE6. Home and current place in the same square show the text that a different place is needed, and no request starts.
  - Without a stored home, the view shows the home field and starts no request.
  - A saved home survives a change of the current place and a reload.
  - An invalid home shows an error at the field and keeps the last valid home.
  - A pending response leads to a new request after 3 seconds, and closing the dock stops the requests.
  - A response for an old current place does not replace the view of the new one.
  - A 503 shows a retry control and says that a new attempt helps after about a minute.
  - A valid home with a current place that nobody can locate shows the error in the view and keeps the stored home.
  - With a stored home and no current place, the view asks for the current place and starts no request.
  - A callsign that the server resolves to the same square shows the text that a different place is needed.
  - While a new pair is pending, no reading of the old pair is visible.
  - An approximate home shows "approximate location" in its label.
  - A clock that passes 00:00 UTC leads to one new request, and the matrix stays visible.
  - The stored horizon `home` returns after a reload, and an unknown value falls back to Now.
  - The Now and Typical pipelines are off while the comparison is visible.
  - The view shows the FT8 and FT4 statement, and a line with the locator for a callsign.
- **Verification:** The operator can set home, switch places and see each state from the state diagram.

### U4. Difference matrix with time control

- **Goal:** The matrix shows the readings for the current half hour and for any other half hour.
- **Requirements:** R4, R5, R6, R8, R9, KTD6, KTD8
- **Dependencies:** U2, U3
- **Files:** `static/home-compare-view.js`, `static/style.css`, `test/home-compare-view.test.js`
- **Approach:**
  1. Show all ten HF bands and all regions. The band rail does not filter this view, because the scale and the portrait cover all bands.
  2. Add a slider with 48 steps in local time and a button that returns to now. The view follows the clock until the operator moves the slider. Each time the view becomes visible, it returns to the current slot.
  3. Give each cell a text label with the reading, both scaled values and the marks. The label says that the values are scaled.
  4. Let each cell receive the focus and be selected, also a nearly closed or unknown one. `static/wspr-matrix.js` skips empty cells.
  5. Add a legend that explains each sign.
- **Patterns to follow:** The keyboard grid of `static/wspr-matrix.js` and the local time rotation of `static/almanac.js`.
- **Test scenarios:**
  - The view opens at the slot of the current time. At 21:10 UTC that is slot 42.
  - A move of the slider changes the cells without a new request.
  - The slider shows local time, and a zone with an offset of 5 hours 45 minutes rounds to the nearest slot.
  - When the clock passes a half hour, the view moves on. After a manual move, it stays until the view is hidden and shown again.
  - Each reading has its own sign and its own text label without the use of color.
  - The whole-day mark stays the same at each slider position.
  - Arrow keys move the focus between cells, including a nearly closed one, and Enter selects a path.
  - For AE8, the label gives about 1862 reports here and about 960 at home after scaling.
  - A band that the rail hides still has a row.
- **Verification:** Screenshots in light and dark mode and at a dock width of 360 pixels show readable signs without page overflow.

### U5. Detail of one path

- **Goal:** A selected path shows its two daily curves and a likely reason.
- **Requirements:** R11, R13, KTD11
- **Dependencies:** U4
- **Files:** `static/home-compare-view.js`, `static/style.css`, `test/home-compare-view.test.js`
- **Approach:** Draw both curves as SVG below the matrix, each as a percentage of its own daily peak. Mark the chosen time. Use the local time axis of the slider. Say in words what the scaled values are, because the curves show only timing. The selection stays inside this view and does not filter the map.
- **Test scenarios:**
  - A selected path draws two curves with a legend that names both places.
  - The slider moves the time marker in the curves. In a zone other than UTC, the first step puts the marker at the left edge.
  - A place without reports on the path shows a flat curve and the text "almost no reports".
  - A path with a matching rule shows one sentence with the word "likely". A path without a match shows no reason.
  - A second activation of the same cell closes the detail.
  - A change of the current place keeps the selected path and redraws it from the new data.
- **Verification:** For 40m to North America from JM19 in slot 1, the detail explains why a lower percentage is still more than home.

### U6. Today mark at the current time

- **Goal:** The matrix marks the paths that are unusual today at the current place.
- **Requirements:** R6, R12, KTD8, KTD10
- **Dependencies:** U4
- **Files:** `static/home-compare.js`, `static/home-compare-view.js`, `test/home-compare.test.js`, `test/home-compare-view.test.js`
- **Approach:** Request the live view only while the matrix shows the current slot. Refresh it once per minute. If this request fails, the matrix stays and the marks are absent, with a short note. If no cell in the response has an expected value, show the same note and ask once more after a few seconds.
- **Test scenarios:**
  - Covers AE5. A path with 40 expected and 1 live report gets the mark for below normal, and its arrow stays.
  - A path with 40 expected and 80 live reports gets the mark for above normal.
  - A path with 6 expected and 0 live reports gets no mark.
  - A cell without an expected value gets no mark.
  - A move of the slider away from now removes all today marks. The return to now restores them.
  - A failed live request leaves the arrows and shows the note.
  - A response without any expected value shows the note and starts one early retry.
  - With a callsign as the current place, the live request carries the resolved square.
- **Verification:** The marks agree with the live and expected reports of the same cell in a response with the parameters from KTD10. The Now view can differ, because it uses another area and window.

### U7. Proof with complete data and documentation

- **Goal:** The limits hold on complete daily curves, and the project documents describe the feature.
- **Requirements:** R7, R8, R10, KTD5, KTD6, KTD7, and both Success Criteria
- **Dependencies:** U1, U2, U4, U5, U6
- **Files:** `scripts/check-home-compare.mjs` (new), `docs/api.md`, `CLAUDE.md`, `CONCEPTS.md`, `docs/plans/2026-12-25-2126-feat-compared-with-home-plan.md`
- **Approach:**
  1. Write a script that takes a server address, reads the pairs JO32 with JM19 and JO32 with JO69, and applies the module from U2.
  2. Print the share of each reading, the band totals, the factor and the result of each acceptance example.
  3. Run it against a server that has the production baseline. If no such server is available before the deployment, run it directly after the deployment and report the gap.
  4. Look for one band that dominates the factor and turns most other cells into one direction. If this happens, report it to the operator before a change of KTD5.
  5. Replace the approximate figures in the acceptance examples with the complete ones.
- **Test expectation:** none -- the script is a measurement, and U2 tests the rules that it applies.
- **Verification:** All acceptance examples hold on complete data. Between 15% and 50% of the half hours show a difference for both pairs. The operator looks at both matrices and names one extra and one missing path per place.

---

## Verification Contract

| Gate | Command | Applies to |
|---|---|---|
| Backend tests with race detection | `go test -race ./cmd/horstreporter/` | U1 |
| All backend tests | `go test ./...` | U1 |
| Backend coverage floor | `npm run test:go:coverage` | U1 |
| Frontend types, tests and coverage floor | `npm run check` | U2 to U6 |
| Preload hints for the new modules | `npm test -- test/index-modulepreload.test.js` | U3 |
| View in a real browser, light and dark, 360 pixel dock | `go run ./cmd/horstreporter -dev -port 8080` with a baseline database | U3 to U6 |
| Limits on complete data | `node scripts/check-home-compare.mjs <server address>` | U7 |

---

## Definition of Done

- Each requirement R1 to R15 has a passing test or a named manual look in the Verification Contract.
- AE1 to AE8 hold in the tests. U7 confirmed the examples with figures on complete data, or the executor reported to the operator that this step waits for the deployment.
- `prop_intel/v2`, the Now view and the Typical view behave as before.
- The closed dock starts no request for the comparison.
- `docs/api.md`, `CLAUDE.md` and `CONCEPTS.md` describe the endpoint, the modules and the term Home.
- No abandoned code from earlier attempts remains in the change.

---

## Appendix

### Numbers for the acceptance tests

The values are reports per half hour from the test data of 2026-12-25. They come from paths that both responses contained.

| Current place | Path | Slot (UTC) | Here: slot, peak, day | Home: slot, peak, day |
|---|---|---|---|---|
| JM19 | 20m to North America | 42 (21:00) | 653.6, 3566.6, 35862 | 111.4, 13822.7, 146320 |
| JM19 | 30m to North America | 42 (21:00) | 662.4, 681.1, 14357 | 293.2, 962.8, 22139 |
| JM19 | 40m to North America | 1 (00:30) | 1861.6, 3791.6, 61292 | 4409.0, 5055.8, 108270 |
| JO69 | 20m to North America | 42 (21:00) | 23.9, 1352.9, 13335 | 111.4, 13822.7, 146320 |
| JO69 | 40m to Japan | 42 (21:00) | 67.6, 165.3, 2653 | 298.2, 423.4, 5443 |
| JO69 | 40m to North America | 1 (00:30) | 123.9, 365.8, 5785 | 4409.0, 5055.8, 108270 |

| Pair | Total here | Total home | Factor for home |
|---|---|---|---|
| JM19 and JO32 | 967,395 | 4,442,809 | 0.2177 |
| JO69 and JO32 | 586,332 | 4,114,118 | 0.1425 |

The home totals differ because each pair counts only the paths that both responses contained. The new endpoint removes this difference.
