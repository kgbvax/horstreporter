---
title: Horst-Kevin Storm Sign and No-Show Call - Plan
type: feat
date: 2026-12-25
topic: horst-kevin-no-show
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# Horst-Kevin Storm Sign and No-Show Call - Plan

## Goal Capsule

- **Objective:** An operator whose radio seems useless learns at one look, before or as it happens, that the cause is probably outside the station.
- **Means:** A silent sign on Horst-Kevin and an explanation in his panel, driven by the magnetic index and by missing paths.
- **Product authority:** The operator who asked for it. The decisions below come from that dialogue.
- **Open blockers:** None.

---

## Product Contract

### Summary

Horst-Kevin shows a silent sign when a magnetic storm is reported or when usual paths are missing on several bands.
His panel says what is missing, what still works, and whether there is a storm.
He does not speak bad news aloud.

### Problem Frame

On 24 December 2026 the operator tried the radio, found it useless, and did not know that there was a magnetic storm.
The app knew that activity was low, but Horst-Kevin receives only good news, and a filter hides most of that on bands that are usually open.

The storm was public knowledge long before the evening.
NOAA announced a possible storm on 22 December and reported Kp 6 at 06:01 UTC on 24 December.
Around JO32, the lower bands to North America collapsed at about 17:00 to 17:30 UTC.

A message that arrives after the operator has found the problem has no value.
In the operator's words, information that comes 90 minutes later is worthless.

### Key Decisions

- **The storm warns first.** A reported storm shows the sign before any path fails. (session-settled: user-directed — chosen over a sign that waits for missing paths: a late message is worthless.) Governs R1, R2, R3.
- **Silent sign and panel, no speech.** (session-settled: user-directed — chosen over the panel alone and over speech on bad evenings: the panel alone would not have reached the operator.) Governs R4, R5.
- **No waiting time during a storm.** A known storm makes it unlikely that missing paths are chance. (session-settled: user-directed — chosen over a 90-minute confirmation for every case.) Governs R6.
- **Several bands, not one.** Without a storm, one missing path is too common to be a sign. (session-settled: user-directed — chosen over a sign for any missing path and over two levels of sign.) Governs R7, R8.
- **Beacons choose the words, not the time.** Governs R11.
- **The storm is context, not a proven cause.** Governs R13.
- **No comparison with other areas.** (session-settled: user-directed — chosen over a "north, south and overseas" comparison: it describes the area and not the station.)

### Definitions

- **Lower bands:** 80m, 60m, 40m, 30m and 20m.
- **Usual path:** a lower band to one far-end region that had at least 10 reports in the median of the previous 14 days at the same half hour, and that was open (at least 3 reports) on at least 90% of those days.
- **Missing path:** a usual path that now has at most 20% of that median.
- **Storm:** Kp 5 or more in the last 24 hours. Kp 5 starts at the published value 4.667 ("5-").
  Kp covers three hours. GFZ publishes a preliminary value while they run and corrects it until they end. At storm level the preliminary value counts at once. For the hours without a complete Kp interval, the half-hour index Hp30 also counts, on the same scale.

These values are the tested starting point. The replay in the success criteria can change them.

### Requirements

**The sign**

- R1. When a storm is reported, Horst-Kevin shows the sign, also when no path is missing.
- R2. During a storm without missing paths, the panel says that long paths on the lower bands can fail. It does not say that the bands are bad.
- R3. During a storm without missing paths, the panel also says that the usual paths from the operator's area look normal, if the data supports it.
- R4. The sign is a visible change of Horst-Kevin himself, without a speech bubble, a sound or a desktop notification.
- R5. A click on Horst-Kevin with the sign opens the panel with the explanation at the top.
- R6. During a storm, two or more missing lower bands to the same region change the message at the next update, without a confirmation time.
- R7. The panel shows a missing path at the next update, and marks it as not certain while R6 and R8 do not apply. Without a storm, the sign stays off.
- R8. With or without a storm, the sign appears when paths are missing on three or more lower bands for three half hours in a row.
- R9. The sign ends when no storm is active and the condition in R8 no longer holds. A path that is still missing stays in the panel as not certain.

**The message**

- R10. The panel names the missing regions and bands, with one entry for each band, and says that the cause is probably not the operator's radio when R6 or R8 applies.
- R11. The panel says "closed" only when WSPR beacons support it. In all other cases it says that far less is heard than usual.
- R12. The panel names a path that works now or the next usual opening. If there is none, it says so.
- R13. The panel states the storm as a fact with its time and strength, and never as the proven cause.
- R14. All texts exist in English and German, in Horst-Kevin's voice.

**Trust**

- R15. If the report feed is late, broken or incomplete, Horst-Kevin makes no statement about missing paths and says that he cannot see.
- R16. If the magnetic index is not available, the storm parts are absent and R7 and R8 still work.
- R17. If the area has too little data for usual paths, the panel says that, and does not say that the bands are normal.
- R18. The current state is present in the first answer after the operator opens the app. It does not depend on how long the page was open.
- R19. The browser and the MCP tools give the same answer for the same place and time.

### States

```mermaid
flowchart TB
  A[No storm, no missing path: no sign] -->|storm reported| B[Storm: sign and warning]
  A -->|a path is missing| C[Not certain: panel only]
  C -->|3 lower bands, 3 half hours| D[Sign: probably not your radio]
  C -->|storm reported| B
  B -->|2 lower bands to one region missing| D
  D -->|paths back, storm active| B
  D -->|paths back, no storm| A
  D -->|no storm, R8 ends, a path still missing| C
  B -->|24 hours after the last Kp 5| A
```

The diagram leaves out feed problems. R15 applies in every state.

### Acceptance Examples

- AE1. **Covers R1, R2, R3.** **Given** Kp 6 was reported this morning and all usual paths are present, **when** the operator opens the app at noon, **then** the sign is visible, and the panel warns about the evening and says that the paths look normal now.
- AE2. **Covers R6, R10, R13.** **Given** a storm is active, **when** 20m and 30m to North America become missing, **then** the next update says that America is missing on 20m and 30m, that it is probably not the radio, and that there is a storm.
- AE3. **Covers R7.** **Given** no storm is active, **when** only 40m to North America is missing, **then** the panel shows it as not certain and the sign stays off.
- AE4. **Covers R11.** **Given** 40m to North America is missing and the beacon data is not clear, **when** the operator reads the panel, **then** it does not contain the word "closed".
- AE5. **Covers R15.** **Given** almost no reports arrive from any region, as on 17 December from 16:30 to 18:30 UTC, **when** the panel updates, **then** it says that he cannot see, and no path is called missing.
- AE6. **Covers R18.** **Given** the paths failed an hour ago, **when** the operator opens the app for the first time that day, **then** the sign and the message are there at once.
- AE7. **Covers R16.** **Given** the magnetic index cannot be read, **when** three lower bands are missing for three half hours, **then** the sign appears without a storm statement.

### Success Criteria

- In a replay of 24 December for JO32, the storm sign is present before 17:00 UTC, and the message about North America is present by 18:00 UTC.
- In a replay of the other saved days, the message "probably not your radio" appears on at most one day in 20 for JO32 and for JM19. Feed failures do not count, because R15 must remove them.
- The replay covers days that were not used to choose the values in Definitions.

### Scope Boundaries

**Deferred for later**

- Spoken bad news. It needs a replay that shows about one or fewer calls on an ordinary day.
- 10m, 12m and 15m. They faded over the past weeks and looked missing almost every day in the test.
- An "all clear" message and a storm history over several days.
- The general status line in the panel for ordinary evenings.

**Not part of this work**

- A forecast of which path will fail.
- Ionosonde data, solar wind data and the hamqsl ratings.
- A change to the FT8 baseline. WSPR and RBN stay outside it.

### Dependencies / Assumptions

- The rule was tested on 35 days of half-hour data (20 November to 24 December 2026), with the first 14 days as history. Only 24 December had a storm in the tested days, so the storm rule has weak proof. A second storm on 28 and 29 November falls in the history days.
- The threshold of Kp 5 and the 24 hours are assumptions from that one storm. In more active months the sign can appear often enough to lose its value.
- Reports in the test were counted in half hours. A shorter window was not tested.
- The raw reports have a gap from 23 December 22:14 to 24 December 06:36 UTC. The storm evening is complete.
- The magnetic index is preliminary when it is published, and it can change later.

### Sources / Research

Test results on the saved days, for the squares around each place:

| Rule | JO32, 24 December | JO32, 20 other days | JM19, 24 December | JM19, 20 other days |
|---|---|---|---|---|
| Two lower bands to one region, storm active | from 17:30 UTC | 0 days | one half hour, not in the evening | 0 days |
| Same rule without storm data | from 17:30 UTC | 10 days | same | 9 days |

Without a storm, three lower bands for three half hours marked one of the 20 other JO32 days. That was 17 December, a feed failure that also affected JM19.
From JM19, North America was mostly near its normal level on the storm evening, so R1 to R3 carry the value there.

The final rule (KTD1 to KTD5) was then replayed on six places that were not used to choose the values: IO91, JN58, KP20, FN31, CM87 and PM95.
On the 20 days without a storm it marked zero days for all eight places. On 24 December it marked all eight. For JO32 the evening message starts with the half hour that ends at 18:00 UTC.
The total of all reports in a half hour stayed at or above 77% of its median on every day, except during the feed failure on 17 December (0% to 34%).

- `cmd/horstreporter/hot_bands.go:35`: Horst-Kevin's source has only positive kinds.
- `static/horst-kevin.js:607`: the filter for usually open bands.
- `cmd/horstreporter/prop_intel_fromhere_detail.go:265`: the existing "silent" flag needs zero reports, so it misses a path that is only far below normal.
- `cmd/horstreporter/prop_intel_fromhere.go:33`: the existing normal uses the mean of 28 days. The tested rule uses the median of 14 days.
- `cmd/horstreporter/feed_lag.go:38`: a feed that is more than 30 minutes late counts as broken, and the time window then stays at the current time.
- `cmd/horstreporter/mcp_tools_normal.go:495`: `whats_unusual` already reports silent paths to MCP clients.
- `git show f273d97^:cmd/horstreporter/sw_ingest.go`: the removed NOAA reader.
- `docs/plans/2026-12-25-2126-feat-compared-with-home-plan.md`: separate work that also marks days that are not normal.

---

## Planning Contract

**Product Contract preservation:** Storm in Definitions is more exact (the 4.667 limit and the half-hour index until Kp is published). The four planning questions are resolved in KTD1, KTD3, KTD6 and KTD8. Three requirements are more exact after the plan review: R7 also covers a storm, R8 also applies during a storm, and R9 names the end condition that an answer without stored state can give.

### Key Technical Decisions

- KTD1. **GFZ Potsdam gives the index, Kp first and Hp30 for the hours that Kp does not cover yet.** One poller reads both series every 10 minutes, keeps them in memory and loads the last 27 hours at the start (R18). NOAA alerts are text messages that need parsing, and the replay data is GFZ data. Instantiates the "storm warns first" decision for R1. (session-settled: user-directed — chosen over a sign that waits for missing paths: a late message is worthless.)
- KTD2. **The answer is computed for each request from data that already exists, without stored state.** Live counts come from `hub.history`. Past half hours and the 14-day history come from `dx_region_baseline_daily`. A restart or a new page thus gives the same answer (R18, R19).
- KTD3. **The live window is 30 minutes.** It is the tested unit, and it moves with each request, so a collapse shows before the clock half hour ends. For R3, the paths "look normal" when none is missing and at least 80% of the usual paths have half of their median or more.
- KTD4. **R8 uses the three newest complete half hours plus the live window.** The same path must be missing in all of them. This is the tested rule, and the live window makes sure that the path is still missing. A half hour is complete when the feed head is 5 minutes past its end, so that late reports are in.
- KTD5. **The feed guard compares all reports of the world with their 14-day median, and refuses below 60%.** It covers a stopped feed, a restart and a broken connection with one test. A feed that is more than 10 minutes late is also refused, because `evalNowFor` moves the window into the past. The same 60% test applies to each complete half hour. The live total uses the unit of `almanac_ingest_slots.spot_total`: the number of keys that `dxPulseRegionBaselineKeysForSpot` gives for each PSKReporter spot. History days that fail the test do not count as history.
- KTD6. **"Closed" needs WSPR activity at both ends and no crossing.** In the live window, WSPR reports on that band must touch the operator's area and the far region (at least 5 each, not from each other), and no report of any source (FT8/FT4, RBN, WSPR) may connect the two. `wspr_region_baseline_daily` has no grid column, so a WSPR normal for the area does not exist.
- KTD7. **The area is always the 3×3 squares around the operator.** That is the tested area. The adaptive live area can grow when reports fall, so an event could change the place that is compared. The endpoint ignores the map's `surroundings` and `rings` choices, so the browser and MCP agree (R19). A callsign is resolved to a square by the Almanac service.
- KTD8. **The sign is a badge and a ring on the dragon picture.** While the sign is on, its ring replaces the ring that marks a hot band, and the badge has a glyph, so color is not the only signal. The title and the label for screen readers name the reason. When the picture is not in view (sidebar hidden, narrow screen, or scrolled out of the sidebar), the same badge appears as a small button at the map corner. (session-settled: user-directed — chosen over the panel alone and over speech: the panel alone would not have reached the operator.) Instantiates R4 and R5.
- KTD10. **The way out has limits.** "Works now" needs at least 10 live reports and half of the median of that path. The next opening is never a path that is missing now. During a storm the text says that the storm can prevent it.
- KTD9. **The server sends facts and a state, the browser writes the sentences.** Language and voice live in the browser today. MCP writes its own short English sentence from the same facts.

### High-Level Technical Design

```mermaid
flowchart LR
  GFZ[GFZ Kp + Hp30] -->|10 min| G[geomag series in memory]
  H[hub.history 30 min] --> E[no-show evaluation]
  DB[(dx_region_baseline_daily\nalmanac_ingest_slots)] -->|cached per half hour| E
  A[Almanac agenda] -->|next usual opening| E
  G --> E
  E --> API["/api/no_show"]
  API --> K[Horst-Kevin sign and panel]
  API --> M[MCP whats_unusual]
```

The evaluation decides in this order:

| Feed and history | Storm | Paths | `state` | Sign |
|---|---|---|---|---|
| good | yes | 2 or more lower bands to one region missing now | `no_show` | yes |
| good | any | the same paths missing now and for 3 half hours, on 3 or more lower bands | `no_show` | yes |
| any | yes | otherwise, or not known | `storm` | yes |
| good | no | one or more missing | `uncertain` | no |
| good | no | none missing | `clear` | no |
| feed bad or history not readable | no | not known | `blind` | no |
| good, but no usual path at this hour | no | not known | `too_little` | no |

`paths.status` (`ok`, `blind`, `too_little`) is a separate field, so a storm answer can also say that he cannot see.

### Assumptions

- A deploy without a flag change activates the poller. `-geomag-enable=false` turns it off.
- The poll sends no operator data to GFZ. The panel names GFZ Potsdam as the source, as CC BY 4.0 requires.
- The index counts as not available when no poll succeeded for 6 hours.

### Risks

- The storm rule is proven on one storm. The replay test (U2) stays in the repository, so later data can be checked with the shipped code.
- A path near the 20% limit can switch the message at each update. A second limit for "back" would need stored state or more test data.
- Hp30 or a preliminary Kp can start a storm that the final Kp value takes back. The sign then ends.
- The rule counts reports, not stations. If the usual paths of the area together have less than 40% of their usual reports, the answer does not clear the radio (`area_quiet`). During the storm of 24 December, the lowest value in a half hour with two or more missing paths was 44%. The limit thus has a small margin and is based on one storm.
- A much stronger storm can push the world total below the 60% guard. He then says that he cannot see, and the storm sign stays.
- The endpoint adds one scan of 30 minutes of history per area. The answer is cached for 20 seconds per area, and the browser asks at most once per minute.

---

## Implementation Units

### U1. Magnetic index poller

- **Goal:** The storm state is known in memory.
- **Requirements:** R1, R13, R16, R18, KTD1.
- **Files:** `cmd/horstreporter/geomag.go`, `cmd/horstreporter/geomag_test.go`, `cmd/horstreporter/main.go`.
- **Approach:** Package URL variable for tests, `http.Client` with a timeout, `io.LimitReader`. The storm decision is a pure function of the two series and the time. It returns the strength, the interval and the index name.
- **Test scenarios:** Kp 4.667 counts and 4.333 does not. Kp 5.333 from 03:00 is a storm until 06:00 the next day and not after. Hp30 5.0 after the last Kp interval counts. Hp30 5.0 inside a published Kp interval of 4 does not. An empty or old series is "not available". A server error keeps the old series.

### U2. No-show evaluation

- **Goal:** One pure function turns counts, history and storm into the state table above.
- **Requirements:** R6 to R12, R15, R17, KTD2 to KTD6.
- **Dependencies:** U1.
- **Files:** `cmd/horstreporter/no_show.go`, `cmd/horstreporter/no_show_test.go`, `cmd/horstreporter/no_show_replay_test.go`.
- **Approach:** Reuse `scanPropIntelV2WindowMode` for the live counts, `fromHereWindowSegments` for the history of the window, and `FromHereCounts` for the rows. Add a store read for the ingest totals.
- **Test scenarios:** Each row of the state table. AE2 to AE5 and AE7. A path that opened on 12 of 14 days is not usual. Two missing bands to different regions during a storm stay `storm`. One band missing to two regions gives one entry. "Closed" only with activity at both ends and no crossing. A path at 18 of 100 reports is never "closed". A storm with a bad feed is `storm` with `blind` paths. A storm with one missing path lists it and does not say that the paths look normal. Way out: same region first, then another continent, then the next opening that is not a missing path, then none.
- **Replay:** A test that runs only when an environment variable names a local directory with exported counts. It checks the first two success criteria with the shipped function. The data stays outside the repository.

### U3. Endpoint and MCP

- **Goal:** `/api/no_show?qth=` and `whats_unusual` give the same answer.
- **Requirements:** R18, R19, KTD7, KTD9.
- **Dependencies:** U2.
- **Files:** `cmd/horstreporter/no_show_handler.go`, `cmd/horstreporter/no_show_handler_test.go`, `cmd/horstreporter/main.go`, `cmd/horstreporter/mcp_tools_normal.go`, `cmd/horstreporter/mcp.go`, `cmd/horstreporter/mcp_test.go`, `docs/api.md`, `CLAUDE.md`.
- **Test scenarios:** 400 without a QTH. No Postgres gives a storm answer with `blind` paths. A storm without missing paths gives `sign: true` (AE1). `whats_unusual` puts a no-show and a storm first and carries the same object.

### U4. Sign and panel

- **Goal:** The operator sees the sign and reads the explanation.
- **Requirements:** R1 to R5, R7, R9 to R17, KTD8, KTD9.
- **Dependencies:** U3.
- **Files:** `static/no-show.js`, `static/no-show.test.js`, `static/horst-kevin.js`, `static/horst-kevin.test.js`, `static/style.css`.
- **Panel height:** The panel gets a height limit and its body scrolls, so the heading, the explanation and the close button stay visible on a small screen.
- **Approach:** `no-show.js` has the texts and a pure function from answer and language to panel lines. `horst-kevin.js` fetches, sets the badge and puts the section first. `reduce()` does not change.
- **Test scenarios:** The sentence for "closed" has its own text, and it appears only with beacon support (AE4). Each state has text in both languages. The sign appears for `storm` and `no_show` only, without a bubble. When the last answer is 5 minutes old, the panel drops all path statements and says that he cannot see. The storm sign stays until the storm end time in that answer. A QTH change drops the old answer. The panel is open at the section after a click.

---

## Verification Contract

| Check | Command |
|---|---|
| Go tests | `nice go test ./...` |
| Go coverage floor | `npm run test:go:coverage` |
| Frontend types, tests, coverage floor | `npm run check` |
| Replay on saved days | `HORST_NO_SHOW_REPLAY=<directory> go test -run TestNoShowReplay ./cmd/horstreporter` |
| Browser | A local server on another port, never the live service |

## Definition of Done

- All checks in the Verification Contract pass, and the first two success criteria are shown by the replay test.
- The replay on 25 to 27 December waits for the second data export on 28 December. The pull request says so.
- No exported data, callsign or place list of real stations is in the repository.
- `docs/api.md` describes the endpoint and the flag.
