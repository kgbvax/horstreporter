---
title: Horst-Kevin Panel Line - Plan
type: feat
date: 2026-12-26
topic: horst-kevin-panel-line
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-ideate
execution: code
---

# Horst-Kevin Panel Line - Plan

## Goal Capsule

- **Objective:** An operator who opens Horst-Kevin's panel reads the most notable fact on the bands now, and the reason that he did not say it aloud.
- **Means:** One fact line and one reason line at the top of the panel, computed in the browser.
- **Product authority:** The operator who asked for it.
- **Execution profile:** One pull request with three units. No server change.
- **Stop conditions:** If a unit needs a change to when he speaks, stop and ask the operator.
- **Finish:** The executor runs the Verification Contract. The operator decides about merge and deployment.

## Product Contract

### Problem Frame

Horst-Kevin is mostly silent.
A silent dragon can mean four things: quiet bands, a usual opening that is no news, a limit that he reached, or a broken feed.
The operator cannot tell these apart.
The panel says "No calls this week. Quiet bands, or I was napping."
The real reasons exist in the code, but they go only to the browser console when the page has `?hk-trace`.

A live check on 25 December at 22:44 UTC shows the loss.
From JO32, 80m was above its normal activity and 30m was below it, although 30m is usually open to five regions at that hour.
The server sent no recommendation, so he had nothing to say.

### Requirements

**The fact**

- R1. The top of the panel shows one fact about the bands now, good or bad.
- R2. The fact names the band and says how it compares with its normal. If the Almanac knows them, it also names up to three regions to which the band is usually open at this hour.
- R3. The fact is about bands that Horst-Kevin comments on and that the operator has on.
- R4. He compares a band with its normal only when the server did that. An empty recommendation list, or a band without live reports, is not enough.
- R5. If he cannot see (bad feed, no answer, no QTH), the line says that and makes no statement about bands.
- R6. For the states `storm` and `no_show`, the existing section is the fact. For `blind`, the existing section replaces the text "I cannot see". For `uncertain` and `too_little`, the section stays and the fact line follows it.
- R6a. The fact line never repeats a band that the missing-paths section lists. In the states `storm` and `no_show` it can name an opening on such a band, because that is a way out.

**The reason**

- R7. One short sentence gives the reason that he is silent. It belongs to the fact, for example "It is usually open at this hour, so that is not news". It is never a guess: if no rule in his code held him back, he says that he saw no clear opening.
- R8. If he called the band in the last 10 minutes, the reason line says that he already said it.
- R9. The picture's tooltip uses the same reason in place of "napping". The storm and missing-paths sign keeps the tooltip while it is on.

**The voice**

- R10. All texts exist in English and German, in his voice. The three tones do not change them.
- R11. When he speaks aloud, and what he says aloud, does not change.

### Which fact wins

The first row that applies gives the fact and the reason.
If the missing-paths section lists bands and rows 4 to 7 do not apply, the section is the fact, as in row 2.
In rows 4 to 6, "I said that already" replaces the reason if he called that band in the last 10 minutes and it did not fade since.

| # | Situation | Fact (example) | Reason (example) |
|---|---|---|---|
| 1 | No QTH, no answer for 2 minutes, or the feed is late or incomplete | "I cannot see the bands right now." | "The reports come late." |
| 2 | State `storm` or `no_show` | the existing section | the row 4 reason with the band name if he follows an opening, else "Bad news stays in here. I do not shout it." |
| 3 | None of his bands is switched on | "You switched off all my bands." | none |
| 4 | An opening that he follows | "10m is opening." | "I want to see it again first", "You are on it", "I called six bands today, that is my limit" |
| 5 | Recommended by the server, but usually open | "20m is picking up." | "At this hour it usually reaches Europe. That is not news, that is Tuesday." |
| 6 | Above its normal | "80m is busier than usual." | usually open: as in row 5. Else: "I do not see a clear opening yet." |
| 7 | Below its normal and usually open | "30m is quieter than usual." | "Fewer reports can also mean fewer operators. I do not shout a guess." |
| 8 | At its normal and usually open | "40m is as usual." | "Nothing new, so I keep quiet." |
| 9 | Known Almanac, no band usually open, no band compared | "Usually nothing is open here at this hour." | "So I keep quiet." |
| 10 | At least one band compared with its normal | "Nothing worth shouting about on your bands." | "So I keep quiet." |
| 11 | All other cases | "Too few reports around you to compare." | "I do not guess." |

If a storm is active and the feed is also bad, the storm section stays first. It gives the reason too, so no line follows.
If two bands are in the same row, the band with more usual regions wins, then the shorter wavelength.
If the band of the last poll is still in the winning row, it stays, so that the line does not jump every 30 seconds.
A change of QTH or area clears the line. He then says "I am looking" until the first answer.

### Acceptance Examples

- AE1. **Given** the missing-paths state is `clear`, 80m is above normal and usually open, 30m is below normal, and the server sends no recommendation, **when** the operator opens the panel, **then** the fact is 80m, and the reason is that it is usually open at this hour.
- AE2. **Given** 20m is recommended as rising and usually open now, **when** the panel opens, **then** it names 20m as rising and gives "usually open" as the reason. No bubble appears.
- AE3. **Given** the daily limit is reached and 15m qualifies, **when** the panel opens, **then** it names 15m and the limit.
- AE4. **Given** the feed is 20 minutes late, **when** the panel opens, **then** it says one time that he cannot see, and it calls no band quiet.
- AE5. **Given** a storm sign and no followed opening, **when** the panel opens, **then** the storm section is first, and only the reason line follows it.
- AE6. **Given** the operator switched 30m off, **when** 30m is below normal, **then** the line does not name 30m.
- AE7. **Given** a storm sign and a 10m opening that he follows, **when** the panel opens, **then** the reason line names 10m.
- AE8. **Given** 12m is above normal, not usually open and not recommended, **when** the panel opens, **then** it says that 12m is busier than usual and that he sees no clear opening yet. It names no region.
- AE9. **Given** 30m has no live report and is thus not in the answer, **when** the panel opens, **then** the line does not call 30m silent.

### Scope Boundaries

- The replay of idea 3 prints each change of the no-show answer on the storm days. It does not replay his calls about openings, because the saved baseline does not hold the live recommendations.
- Not in this plan: "what did not open today", spoken bad news, the all-clear after a storm, and ratios such as "3 times normal". The server sends only a level (above, normal, below) for a band without a recommendation.
- A band without live reports gets no fact. The answer omits it for several reasons, and only one of them is silence. The missing-paths section covers the lower bands with a stricter rule.
- 60m stays out, because Horst-Kevin does not comment on it. The missing-paths section covers it.

## Planning Contract

### Key Technical Decisions

- KTD1. **The browser computes the line from three answers that it already loads.** `/api/hot_bands` returns `holding[]` with `activity_level` for each band in `include=`. The Almanac gives the usual regions of this half hour. `/api/no_show` gives the state and the feed quality. The only request change: `include=` names all bands of his set, not only the followed ones. The recommendations do not depend on `include=`, and `reduce()` reads `holding[]` only for bands with an episode, so his speech stays the same.
- KTD2. **`reduce()` gets one additive output, `why`.** One pass at the end computes it from the final state and the gate results. The order is `answered`, `said`, `cooldown`, `cap`, `confirming`, `min_gap`. A band of the Almanac gate gets `usual`. A band that is not open in this poll gets no code, also when the operator is on it. The codes do not come from the `note()` calls, because several situations write no note on later polls.
- KTD3. **The choice of the fact is a pure function in a new module `static/band-line.js`**, beside `static/no-show.js`. Input: recommendations, levels, usual shares and regions, `why`, no-show state, bands that are on, and the previous band. Output: `{row, band, regions, reason, untilMs}`. A second pure function turns this into text.
- KTD4. **Feed quality comes only from `/api/no_show`.** `paths.reason` `feed_late` and `feed_low` make him blind. `history` does not, because only the missing-paths records are unreadable then. The lag in the `hot_bands` answer is capped and is not a safe source. Without a no-show answer, row 7 does not apply.
- KTD5. **The line says "around you", never "from your square".** The level compares a fixed area of 6×6 squares, the list of live bands uses the live area, the Almanac widens by up to 2 squares, and the missing-paths rule uses 3×3 squares.
- KTD6. **"Usually" is the word for the Almanac rule.** The rule needs an open path on half of the days only, so "every day" is not allowed.

### Reason codes

| Code | Meaning | Source |
|---|---|---|
| `answered` | the operator is on the band | episode |
| `said` | he spoke about the band in the last 10 minutes | episode and call list |
| `usual` | the Almanac gate dropped it, or the Almanac calls it usual | gate result, `band-line.js` |
| `confirming` | the episode is not confirmed | episode |
| `cooldown`, `min_gap` | too soon after the last call, with the end time | state |
| `cap` | daily limit | state |
| `no_clear_opening` | above normal, but not recommended | `band-line.js` |

### Risks

- The levels change at the limits 1.5 and 0.67, so a band can move between rows. The rule about the band of the last poll limits this. If the line still jumps in the browser check, require two polls before a change.
- The Almanac normally arrives after the first poll. The line then changes one time. If the Almanac request fails, the page asks again after 30 minutes, and until then the line makes no "usually" statement. A faster retry would also change when he speaks, so it is not in this plan.
- "Busier than usual" counts reports. A contest also raises them. The text thus says "busier" and not "open wider".

## Implementation Units

### U1. Reason codes from the reducer

- **Files:** `static/horst-kevin.js`, `static/horst-kevin.test.js`
- **Requirements:** R7, R8, R11
- **Approach:** Add `why` to the return value. Compute it in one pass at the end (KTD2).
- **Test scenarios:** Each code appears in its situation, also on the second and third poll. All existing reducer tests pass without a change, which shows that his speech is the same.

### U2. Fact and text module

- **Files:** `static/band-line.js`, `static/band-line.test.js`, `static/index.html` (preload hint)
- **Requirements:** R1 to R8, R6a, R10
- **Test scenarios:** AE1 to AE9. Each row of the table wins at the right time. A missing Almanac gives no regions and no "usually" statement. `low_sample` and `no_baseline` never count as compared. The previous band stays while its row still wins. Every text exists in both languages, and region names reuse the forms in `no-show.js`.

### U3. Panel and tooltip

- **Files:** `static/horst-kevin.js`, `static/horst-kevin.test.js`, `static/style.css`, `CLAUDE.md`
- **Requirements:** R1, R5, R6, R9, R11
- **Approach:** Ask for all bands in `include=`. Store the levels with their QTH and area. Compute the line again when the Almanac or the no-show answer arrives, without a call of `reduce()`. Show the line below the storm section and above the statistics. Keep the last good poll time, so that the line says "no answer" after 2 minutes without data. Replace the three fixed tooltips with the reason text. Remove "or I was napping" from the empty call list.
- **Test scenarios:** The panel shows fact and reason after one poll. A failed poll changes the line to "cannot see" after 2 minutes. The storm section hides the fact but not the reason. An Almanac that arrives late updates the line. A change of language updates the line at once, and a change of QTH clears it at once. Four assertions in `static/horst-kevin.test.js` expect no `include=` or only `20m`, and they change with KTD1. The demo mode shows no live fact.

## Verification Contract

- `npm run check` passes, with the coverage limit.
- `npm run test:go:coverage` passes (no backend change is expected).
- A browser check with example answers shows rows 1 to 11 in the light and dark theme, at 1280×800 and 375×667.
- A read-only check against the live server for JO32, JM19 and JO69 gives a line that agrees with the levels of the server at that time.

## Definition of Done

- All requirements and acceptance examples hold.
- His spoken lines did not change.
- The pull request shows all lines in both languages, so that the operator can judge the voice.
