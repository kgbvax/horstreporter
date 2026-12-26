---
title: Storm Recovery Message - Plan
type: feat
date: 2026-12-26
topic: storm-recovery
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# Storm Recovery Message - Plan

## Goal Capsule

- **Objective:** An operator who finds a weak path across the Atlantic in the days after a magnetic storm knows that the storm can still be the reason, and knows for how long.
- **Means:** Horst-Kevin's storm sign and panel get a recovery phase that depends on the strength of the storm.
- **Product authority:** The operator who asked for it. The decisions below come from that dialogue.
- **Open blockers:** None.

---

## Product Contract

### Summary

After a strong storm, Horst-Kevin keeps his sign for up to five more days.
After an ordinary storm, his sign goes off as today, his panel warns for two more days, and the sign returns only when paths are missing for 90 minutes.
The message appears only at places where the effect was measured.

### Problem Frame

The storm sign goes off 24 hours after the last Kp 5.
The weak nights that follow a storm begin at that moment.
The operator then sees a calm Kp, a poor band and no explanation.

Three years of WSPR data around JO32 (104 storms) show the size of the effect.
On 40m to North America, 47% of the nights in the two days after an ordinary storm were clearly weak, compared with 17% of calm nights.
In the five days after a strong storm, 66% were clearly weak.
"Clearly weak" means less than 75% of the normal number of reports.

The storm of 24 December 2026 is an example.
It reached Kp 5.3, and its sign went off on 25 December at 21:00 UTC.
On 26 December, before 14:15 UTC, two or more lower bands across the Atlantic were already missing for 90 minutes at six of eight tested places.

### Key Decisions

- **The strength of the storm decides what the operator sees.** (session-settled: user-directed — chosen over the panel alone and over a sign after every storm: the panel alone can miss a strong after-effect, and a sign after every storm is on for about a third of all nights.) Governs R1, R2, R4.
- **After an ordinary storm, the sign needs real evidence.** (session-settled: user-directed — chosen together with the longer sign after strong storms: an ordinary storm weakens only about every second night.) Governs R4, R5.
- **The evidence must last 90 minutes.** (session-settled: user-directed — chosen over 60 minutes and over no waiting time: they marked 16% and 40% of calm days, 90 minutes marked 8%.) Governs R5.
- **Only places with a measured effect see the message.** (session-settled: user-approved — chosen over a message for every place: southern Europe, Japan and Australia showed no clear loss.) Governs R9, R10.
- **The words stay careful.** The storm is a possible reason and not a proven cause. Governs R7.

### Definitions

- **Storm:** as in the [storm sign plan](2026-12-25-2139-feat-horst-kevin-no-show-plan.md). A storm ends when its sign goes off, 24 hours after the last interval at storm level.
- **Strength:** the highest Kp between the start and the end of the storm.
- **Ordinary storm:** a strength from 5- (published value 4.667) to 7+ (7.333).
- **Strong storm:** a strength of 8- (7.667) or more.
- **Recovery:** the time after the end of a storm. It lasts two days after an ordinary storm and five days after a strong one.
- **Covered place:** a square in Europe with its south edge at 50° north or higher, or a square in North America with its south edge at 40° north or higher.
- **Atlantic path:** the path from a covered place in Europe to North America, or from a covered place in North America to Europe.
- **Lower bands, usual path, missing path:** as in the storm sign plan.

### Requirements

**The sign**

- R1. During the recovery from a strong storm, the sign stays on without a gap after the end of the storm.
- R2. The sign of R1 stays on until the end of the five days, also when the paths look normal.
- R3. The recovery sign has its own label, so that the operator can tell it from a storm that is still active.
- R4. During the recovery from an ordinary storm, the sign is off until R5 applies.
- R5. During any recovery, the sign is on and the panel says "probably not your radio" while the Atlantic path is missing on the same two or more lower bands for three half hours in a row and still now.
- R6. The rules of the storm sign plan continue to apply during a recovery, for example its rule for three missing bands and its rule for an area that went quiet.

**The message**

- R7. During a recovery, the panel says that a storm ended, how strong it was, and that the Atlantic path on 40m and 80m can still be weak until a named day.
- R8. The panel shows a missing path at the next update, before the 90 minutes of R5 are complete, and marks it as not certain.
- R9. The recovery message and the recovery sign appear only for a covered place.
- R10. At all other places, the app behaves as it does today.
- R11. If the usual paths look normal during a recovery, the panel says so.
- R12. All texts exist in English and German, in Horst-Kevin's voice. He does not speak the message aloud.

**Several storms and missing data**

- R13. A new storm replaces the recovery with the storm message.
- R14. After that new storm, the recovery continues until the later of two times: the end of the recovery from the earlier storm and the end of the recovery from the new storm.
- R15. Only complete Kp intervals decide the strength and start a recovery. A storm that only the half-hour index Hp30 showed has no recovery.
- R16. If the magnetic index is not available, the recovery message is absent, and the rules for missing paths continue to work.
- R17. If the report feed is late or broken, or the place has too little data, the recovery message stays, and the panel makes no statement about paths.
- R18. The answer does not depend on how long the page was open or when the server started.
- R19. The browser and the MCP tools give the same answer for the same place and time.

### States

```mermaid
flowchart TB
  S[Storm: sign on] -->|24 h after the last Kp 5, strength 8- or more| G[Strong recovery: sign on, up to 5 days]
  S -->|24 h after the last Kp 5, strength below 8-| O[Ordinary recovery: panel only, up to 2 days]
  O -->|Atlantic path missing for 90 minutes| M[Sign on: probably not your radio]
  G -->|Atlantic path missing for 90 minutes| M
  M -->|path back| R[Back to the recovery before]
  G -->|time over| N[No recovery]
  O -->|time over| N
  G -->|new Kp 5| S
  O -->|new Kp 5| S
```

The diagram applies to covered places.
After a new storm, the later end of both recoveries applies (R14).
A new Kp 5 also ends the state "probably not your radio" of a recovery.

### Acceptance Examples

- AE1. **Covers R4, R7.** **Given** the storm of 24 December with strength 5.3 and an operator in JO32, **when** the operator opens the app on 26 December at 08:00 UTC and no path is missing, **then** the sign is off, and the panel says that 40m and 80m to North America can be weak until 27 December.
- AE2. **Covers R1, R2, R11.** **Given** a storm with strength 8.3 that ended two days ago, **when** all usual paths look normal, **then** the sign is on, and the panel names the last day and says that the paths look normal.
- AE3. **Covers R5, R8.** **Given** an ordinary recovery, **when** 40m and 30m to North America are missing for 30 minutes, **then** the panel shows them as not certain and the sign is off. **When** they are missing for three half hours and still now, **then** the sign is on.
- AE4. **Covers R5.** **Given** an ordinary recovery, **when** two lower bands to Japan are missing for three half hours, **then** the sign stays off.
- AE5. **Covers R9, R10.** **Given** a recovery, **when** an operator in JM19 (southern Europe) opens the app, **then** there is no recovery message and no recovery sign.
- AE6. **Covers R14.** **Given** a strong storm ended one day ago, **when** an ordinary storm follows and ends one day later, **then** the recovery ends five days after the end of the strong storm.
- AE7. **Covers R17.** **Given** a strong recovery, **when** the report feed is broken, **then** the sign and the recovery message stay, and no path is called missing.
- AE8. **Covers R18.** **Given** a strong storm ended four days ago, **when** the server starts again, **then** the sign is on at the first complete answer after the index was read.

### Success Criteria

- In a replay of the storm of 24 December for JO32, the recovery starts on 25 December at 21:00 UTC and ends on 27 December at 21:00 UTC.
- In a replay of calm days that were not used here, the test in R5 applies on at most one day in 10, as the mean over the eight tested places.
- A strong storm is tested with stored Kp values of a real one, for example May 2024, because the saved report days contain no strong storm.

### Scope Boundaries

**Deferred for later**

- A sign after a strong storm that ends early when the paths look normal.
- A message for more places. It needs more storms in the FT8 record.
- Recovery times for each band.
- An "all clear" message at the end of a recovery.

**Not part of this work**

- A forecast of new storms.
- Messages about solar flares.
- A change to the rules during an active storm.

### Dependencies / Assumptions

- The two-day value is well supported around JO32 on 80m and less on 40m. The measure chosen before the test divides by the reports inside Europe, and it did not confirm the 40m effect for ordinary storms.
- The five-day value rests on 10 strong storms, with four to six usable nights for each day. One of them recovered within two nights.
- Outside the JO32 area, the effect rests on one autumn with 10 storms, none of them strong. The limits of 50° and 40° north are the edges of the tested areas and not measured borders.
- The 90 minutes were chosen on 21 calm days in December 2026. The replay did not include the condition "still now" of R5, and 26 December was not complete. The conditions on the bands fell during that month.
- The sign was on for about 20% of all nights in the three years. R1 adds about 4%.
- The server reads about 30 hours of index history today. R14 and R18 need the values of more than one week.

### Sources / Research

Effect of the storms since August 2026 on 40m, for whole days. Each value compares the reports with the normal level of the same place, which is the median of its calm days. The basis is 10 storms:

| Place | Storm days | Days 1 and 2 after | Days 3 and 4 after | Calm days |
|---|---|---|---|---|
| Northern Europe to North America | 58% | 69% | 84% | 98% |
| Central Europe (40° to 50°) to North America | 84% | 87% | 94% | 100% |
| Southern Europe to North America | 93% | 93% | 103% | 100% |
| Northeastern US to Europe | 70% | 78% | 93% | 99% |
| Western US to Europe | 35% | 57% | 84% | 93% |
| Japan to Europe | 87% | 97% | 87% | 93% |
| Australia to Europe | 92% | 92% | 94% | 103% |

Replay of the rule for the sign: calm days with at least one hit, out of 21 (2 to 22 December 2026). Two or more lower bands to one region are missing:

| Place | Any region, one half hour | Atlantic path, one half hour | Atlantic path, 60 minutes | Atlantic path, 90 minutes |
|---|---|---|---|---|
| JO32 | 11 | 7 | 5 | 3 |
| IO91 | 18 | 4 | 2 | 1 |
| JO62 | 14 | 10 | 4 | 2 |
| JO65 | 13 | 10 | 5 | 1 |
| KP20 | 15 | 10 | 0 | 0 |
| FN31 | 18 | 6 | 4 | 4 |
| EN61 | 15 | 11 | 5 | 3 |
| CN87 | 13 | 9 | 2 | 0 |
| Share of all days | 70% | 40% | 16% | 8% |

- [Ideation document](../ideation/2026-12-26-database-discoveries-ideation.html), idea 1: the three-year test, its rules and its control.
- [Storm sign plan](2026-12-25-2139-feat-horst-kevin-no-show-plan.md): the current rules. This work replaces its deferred item "a storm history over several days" in part.
- `cmd/horstreporter/geomag.go:22`: the index history is 30 hours long.
- `cmd/horstreporter/geomag.go:23`: a storm ends 24 hours after its last interval.
- `cmd/horstreporter/no_show.go:32`: the test during a storm uses two bands without a waiting time.
- GFZ Potsdam publishes the Kp values (CC BY 4.0).

---

## Planning Contract

**Product Contract preservation:** R2 is more exact, because a chain of storms can have two end times (KTD3). The two questions left for planning are resolved in KTD2 and KTD6. No other requirement changed.

### Key Technical Decisions

- KTD1. **The recovery is a pure function of the Kp series and the time, next to `stormAt`.** It needs no stored state, so a restart and a new page give the same answer (R18). Complete Kp intervals at storm level that are at most 24 hours apart form one storm. Hp30 has no part in it (R15).
- KTD2. **The poller reads 16 days of Kp and still 30 hours of Hp30.** Five days of recovery, one day until the sign ends and ten days for a chain of storms fit in 16 days. 128 values in memory are cheap. The table `geomag_kp` of the open pull request 22 is not used, because the feature must also work without Postgres. `fetchGeomagIndex` gets the same `from, to` signature as in that pull request, so that the two changes merge easily.
- KTD3. **Each storm keeps its own recovery end.** The answer names the latest end (R14). The sign of R1 is on while the five days of any strong storm run. If an ordinary storm ends later, the panel continues without the sign. The recovery object therefore has two times: `until` for the message and `sign_until` for the sign of R1.
- KTD4. **The recovery is a separate object in the answer and a new state `recovery`.** `storm.active` keeps its meaning. Readers that must learn the new state: `renderSign` in `static/horst-kevin.js` (the picture), `pickBandLine` in `static/band-line.js` (the line below the section), and the text about `no_show` in `cmd/horstreporter/mcp.go`. The object is absent outside covered places (R9, R10) and during a storm (R13).
- KTD5. **R5 reuses the test for three complete half hours plus the live window.** Only the condition changes: two lower bands to the far side of the Atlantic instead of three bands to any region. The quiet-area rule and the feed guard apply without a change (R6, R17). (session-settled: user-directed — chosen over 60 minutes and over no waiting time: they marked 16% and 40% of calm days, 90 minutes marked 8%.)
- KTD6. **The recovery sign keeps the storm picture and has its own label.** The label is the title and the text for screen readers. A second picture has no agreed meaning yet.
- KTD7. **A place is covered by its square and its region.** The south edge of the square is at 50° or higher in region `EU`, or at 40° or higher in region `NA`. `noShowAt` decides this from the square alone, before it looks at the feed or the history, so that a late feed does not remove the recovery (R17). (session-settled: user-approved — chosen over a message for every place: southern Europe, Japan and Australia showed no clear loss.)
- KTD8. **The strength decides the sign.** (session-settled: user-directed — chosen over the panel alone and over a sign after every storm: a panel alone can miss a strong after-effect, and a sign after every storm is on for about a third of all nights.)

### State order

The first row that applies decides:

| Condition | `state` | Sign |
|---|---|---|
| paths judged, and the rules of the storm sign plan or R5 apply | `no_show` | yes |
| storm active | `storm` | yes |
| recovery active | `recovery` | only during the five days after a strong storm |
| everything else | as today | as today |

### Assumptions

- GFZ answers a request for 16 days as it answers one for 30 hours. A request for three years worked on 26 December.
- A later correction of a Kp value can start, change or end a recovery. The answer follows the corrected value.

### Risks

- Pull request 22 and the uncommitted work in `feat/agenda-knows-today` change the same files. The changes are in different functions, so a small conflict is possible.
- Many ordinary storms in a row keep the panel message on for most days. The sign stays off in that case.

---

## Implementation Units

### U1. Recovery from the Kp series

- **Goal:** The server knows whether a recovery runs, how strong the storm was and when the recovery ends.
- **Requirements:** R1, R2, R4, R13 to R16, R18, KTD1 to KTD3.
- **Files:** `cmd/horstreporter/geomag.go`, `cmd/horstreporter/geomag_test.go`.
- **Approach:** Add `recoveryAt(now)` on the series. It returns nothing while a storm is active, when the index is not available, and when no recovery runs.
- **Test scenarios:** The Kp values of 24 December give an ordinary recovery from 25 December 21:00 UTC to 27 December 21:00 UTC. The real values of May 2024 give a strong one of five days. Kp 7.333 is ordinary and 7.667 is strong. An interval below storm level starts nothing. Two intervals 23 hours apart are one storm, and two intervals 40 hours apart are two storms. A strong storm followed by an ordinary one keeps the later end (AE6). A running Kp interval does not start a recovery. A storm that only Hp30 shows has none. An old series gives none. The poll asks for 16 days of Kp and 30 hours of Hp30.

### U2. State and rule in the evaluation

- **Goal:** The answer has the state `recovery`, the sign follows the strength, and R5 works.
- **Requirements:** R1, R2, R4 to R6, R8 to R11, R17, R19, KTD4, KTD5, KTD7.
- **Dependencies:** U1.
- **Files:** `cmd/horstreporter/no_show.go`, `cmd/horstreporter/no_show_handler.go`, `cmd/horstreporter/no_show_test.go`, `cmd/horstreporter/no_show_replay_test.go`, `docs/api.md`, `CLAUDE.md`.
- **Test scenarios:** AE1 to AE5 and AE7 as rows of the state table. Two bands for two half hours stay `recovery`. Two bands to two regions stay `recovery`. A quiet area is never `no_show`. A bad feed keeps the recovery. A late feed and an unreadable history keep the recovery through the handler. JO32, JO30 and FN31 are covered. JN58, JM19, EL96 and PM95 are not.
- **Replay:** The replay prints the recovery on the days after the storm. It also counts the calm days on which R5 applies as if a recovery ran, and fails above one day in 10 as the mean over the covered places.

### U3. MCP

- **Goal:** `whats_unusual` names the recovery from the same answer.
- **Requirements:** R7, R19.
- **Dependencies:** U2.
- **Files:** `cmd/horstreporter/mcp_tools_normal.go`, `cmd/horstreporter/mcp.go`, `cmd/horstreporter/no_show_test.go`, `docs/api.md`.
- **Test scenarios:** A recovery gives one item of the kind `storm_recovery` with the strength and the end, and it does not call the storm a proven cause. Without a recovery there is no such item.

### U4. Sign and panel

- **Goal:** The operator sees the sign after a strong storm and reads the recovery message.
- **Requirements:** R3, R7, R8, R11, R12, R17, KTD6.
- **Dependencies:** U2.
- **Files:** `static/no-show.js`, `static/no-show.test.js`, `static/horst-kevin.js`, `static/horst-kevin.test.js`, `static/band-line.js`, `static/band-line.test.js`.
- **Approach:** The texts and the choice of lines stay in `no-show.js`. When the last answer is old, the message stays until `until` and the sign until `sign_until`, as a storm does today. In a recovery with the sign, the line below the section follows the rule of the storm sign. In a recovery without the sign, that line never says "nothing new".
- **Test scenarios:** Each text exists in English and German. An ordinary recovery shows the panel section without a sign. A strong one shows the sign with its own label. The message names the last day in the time zone of the browser. From North America the text names Europe. A missing path in a recovery is "not certain". An old answer keeps the recovery and drops the paths. The section names GFZ Potsdam. The picture is the storm picture. An old answer switches the sign off at `sign_until`. The line below the section has one test with the sign and one without it.

---

## Verification Contract

| Check | Command |
|---|---|
| Go tests | `nice go test ./...` |
| Go coverage floor | `npm run test:go:coverage` |
| Frontend types, tests, coverage floor | `npm run check` |
| Replay on saved days | `HORST_NO_SHOW_REPLAY=<directory> go test -run TestNoShowReplay ./cmd/horstreporter` |
| Browser | A local server on another port with a test answer, never the live service |

## Definition of Done

- All checks in the Verification Contract pass.
- The replay for JO32 shows the recovery from 25 December 21:00 UTC.
- The replay on days that were not used here waits for the next data export. The pull request says so.
- `docs/api.md` describes the new state and the new object.
- No callsign and no exported data is in the repository.
