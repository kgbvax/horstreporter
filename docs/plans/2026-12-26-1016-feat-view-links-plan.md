---
title: A Link for Every View - Plan
type: feat
date: 2026-12-26
topic: view-links
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-brainstorm
execution: code
---

# A Link for Every View - Plan

## Goal Capsule

- **Objective:** An operator can bookmark, move or share what HorstReporter shows, and the other person sees the same view at once.
- **Means:** The page address always describes the present view (KD1, KTD1, KTD5). An opened address starts as a visit in an in-memory layer above the saved settings (KD2, KTD3).
- **Authority:** The requirements (R) decide the behavior. The technical decisions (KTD) decide the mechanism within them. A unit changes neither. The operator who asked for this work decides every change of a requirement.
- **Execution profile:** One pull request with the units U1 to U8 in dependency order. No project rule asks for a separate part. No part must run in production before another part.
- **Finish:** The executor runs the Verification Contract. The operator decides about commit, push and deployment.
- **Stop conditions:**
  - Stop when a step writes more than four characters of a locator, a callsign or a city name into an address (R2, R3).
  - Stop when a visit changes a saved part of the view or the saved map section (R9).
  - Stop when Firefox or Safari loses the own-tab marker on a reload (KTD4). Show the operator the result before a different marker enters the plan.
- **Open blockers:** None.

---

## Product Contract

### Summary

The page address always contains the view: the square, the bands, the open panel, an opened detail and the filters that change the numbers.
Somebody who opens such an address sees the view at once as a visit.
The person's own settings stay untouched until the person keeps the view.

### Problem Frame

HorstReporter stores the locator, the bands, the open panel and the filters only in the browser.
The page address does not contain them.
An operator cannot bookmark "low bands from home" next to "high bands from the holiday place".
To show a view to a friend, the operator must describe each setting or send a screenshot.
A visitor without a saved locator sees a map without data and a hint to enter a locator first.

Some parts of the page already read their state from the address: the RBN and WSPR switches and an open replay.
Time travel is an optional function that most visitors do not see.

### Key Decisions

- KD1. **The address is always current.** Governs R1, R4, R5. (session-settled: user-directed — chosen over a "Copy link" button with a clean address, and over a mix of both: a bookmark or a copy works at any time)
- KD2. **An opened address is a visit.** Governs R7 to R12, R18, R19. (session-settled: user-directed — chosen over overwriting the saved settings, and over a visit for the locator only: a friend must not lose the own settings)
- KD3. **The address holds only four characters of a locator.** Governs R2, R3. (session-settled: user-directed — chosen over the locator as entered, and over a question for each link: a longer locator can point to a home)
- KD4. **Filters that change the numbers belong to the view, the map section does not.** Governs R1, R6. (session-settled: user-directed — chosen over an address with the map section, and over the basic parts only: both people must see the same numbers)
- KD5. **The Back button keeps its present behavior.** Governs R5. (session-settled: user-directed — chosen over one view back: the history stays short)
- KD6. **The map moves once to the linked square.** Governs R6, R9. (session-settled: user-directed — chosen over a map that stays where it is: the linked square can lie outside the person's own map section)

### Requirements

**Address**

- R1. The address contains these parts of the view:
  - the square of the operator
  - the selected bands and a band that is shown alone
  - the open panel and an opened band and region detail
  - the maximum spot age of the map and the time range of the Conditions panel
  - the minimum signal with its mode, and the setting for adjacent squares
  - the RBN and WSPR switches of the map, and the sources of the band and region table
  - the home place and a selected time, if "Compared with home" is open
- R2. A locator in the address, also that of the home place, has four characters. For a city from the city search, the address contains its square and not its name.
- R3. If the operator entered a callsign, the address contains the square of that station and not the callsign. The square comes from locators in reports, and never from the center of the country. If the page does not know that square, the address contains no view and the page says so.
- R4. The address changes with each change of the view, without a reload of the page.
- R5. A change of the view adds no step to the browser history.
- R6. These settings are not in the address:
  - the map position and the zoom (R9 says how a visit starts)
  - the projection, the map style, the labels and dark mode
  - the look of the band and region table and its heat colors
  - Horst-Kevin's settings

**Visit**

- R7. An address that differs from the saved settings opens as a visit and starts at once, also for a person without saved settings. The help for first visitors does not open over it. A 2m band in the address is visible during the visit, also without DK3JF mode.
- R18. An opened detail and a selected time are not saved settings. They alone do not start a visit, and "Keep this view" does not save them.
- R8. During a visit, a small line says that the view comes from a link. It offers "Keep this view" and, if the person has saved settings, "Back to my view". The line has its own place at the top of the screen and covers nothing. It stays visible, also on a phone with an open panel.
- R9. During a visit, no change of a part from R1 changes the saved settings. When a visit starts, the map moves once to the linked square and keeps its zoom. The saved map position and zoom stay unchanged, and the person's own map section returns after the visit.
- R10. "Keep this view" saves the view as the person's own settings and ends the visit. It changes the saved home place only if the address contains one. If the view contains the 2m band, it also turns DK3JF mode on.
- R11. If the square in the address contains the saved place, the page uses the saved place and does not count it as a difference. This applies to a saved callsign and to the saved home place. "Keep this view" then leaves the saved place unchanged.
- R19. Horst-Kevin ignores visits. During a visit, he saves nothing about calls and dares, and he sends no desktop notifications.
- R12. An address without a square opens the saved settings, as today.

**Compatibility and errors**

- R13. Other parts of the address that are missing use the standard value, not the saved value of the person who opens it. Parts that the page cannot read are treated as missing. This also applies to a band that is shown alone but is not selected.
- R14. If the square in the address is not valid, the page starts with the saved settings and says briefly that the link is not readable.
- R15. The present addresses for the RBN and WSPR switches and for a replay continue to work. The address of an open replay also turns the time travel function on for the person who opens it. As today, it opens a replay of the most recent minutes of the same length, and not the old hour.
- R16. An address from this version stays readable in later versions.
- R17. A tab that showed the person's own view opens as the own view again after a reload or a restart of the browser. This is also true if the settings changed in another tab.

### Key Flows

- F1. Share a view
  - **Trigger:** The operator wants to show a view to a friend.
  - **Steps:** The operator copies the address and sends it. The friend opens it and sees the same square, bands, panel and filters with the live data of that moment. The map shows the linked square. The friend selects "Back to my view" and sees the own settings again.
  - **Covered by:** R1, R7, R8, R9
- F2. Move to another device
  - **Trigger:** The operator wants the present view on the phone.
  - **Steps:** The operator opens the address on the phone and selects "Keep this view". The phone starts with this view from then on.
  - **Covered by:** R7, R10
- F3. Use a bookmark
  - **Trigger:** The operator selects the bookmark "low bands from home" in the browser.
  - **Steps:** The page starts as a visit with the low bands. The normal band selection stays saved.
  - **Covered by:** R7, R9

### Acceptance Examples

- AE1. A reload of the own page
  - **Covers:** R7, R11
  - **Given:** The operator saved a callsign whose station is in JO32, and the home place JO32KB. The address contains JO32 for both and the saved filters.
  - **When:** The operator reloads the page.
  - **Then:** The page uses the callsign and JO32KB, and shows no line about a link.
- AE2. A friend with own settings
  - **Covers:** R7, R9
  - **Given:** The friend saved JN58 and all bands. The address contains JO32, 80m and 40m.
  - **When:** The friend opens it, adds 20m, and later opens HorstReporter without a link.
  - **Then:** The second start shows JN58 and all bands.
- AE3. A new visitor
  - **Covers:** R7, R8
  - **Given:** The browser has no saved settings.
  - **When:** The visitor opens an address with JO32.
  - **Then:** The view starts at once. The line offers "Keep this view" and no "Back to my view".
- AE4. A missing part
  - **Covers:** R13
  - **Given:** The address contains no minimum signal, and the person who opens it saved a strict one.
  - **Then:** The view uses the standard minimum signal, and the saved one stays.
- AE5. A wrong square
  - **Covers:** R14
  - **Given:** The address contains ZZ99 as the square.
  - **Then:** The page starts with the saved settings and a short note.
- AE6. A callsign as own place
  - **Covers:** R3
  - **Given:** The operator entered a callsign whose station is in JO32.
  - **Then:** The address contains JO32 and not the callsign.
- AE7. Two tabs
  - **Covers:** R17
  - **Given:** Two tabs show the own view. The operator changes the bands in the second tab.
  - **When:** The operator reloads the first tab.
  - **Then:** The first tab shows the own view with the new bands and no line about a link.
- AE8. The map of a visit
  - **Covers:** R6, R9
  - **Given:** The friend saved a map section over North America with zoom 5. The address contains JO32.
  - **When:** The friend opens the address, moves the map, and selects "Back to my view".
  - **Then:** The visit starts with JO32 in the middle and zoom 5. Afterwards, the map shows the saved section over North America.
- AE9. An old replay link
  - **Covers:** R15
  - **Given:** The address contains a replay of one hour from yesterday. The time travel function of the person is off.
  - **When:** The person opens the address.
  - **Then:** The page shows a replay of the most recent hour.
- AE10. A view with 2m
  - **Covers:** R7, R10
  - **Given:** DK3JF mode of the person is off. The address contains 2m and 6m.
  - **When:** The person selects "Keep this view" and starts the page again.
  - **Then:** DK3JF mode is on, and 2m and 6m are selected.
- AE11. A callsign without a known square
  - **Covers:** R3
  - **Given:** The operator entered a callsign that no report with a locator contains.
  - **Then:** The address contains no view and no callsign. A note at the callsign field says so.

### Success Criteria

- Two browsers with different saved settings show the same bands, panel, filters and numbers for the same address at the same time. If the sender uses a callsign, the other person sees the reports of the whole square and not only those of the station. A person with a saved callsign in that square sees the reports of the own station.
- After any number of opened links without "Keep this view", all saved parts from R1 are the same as before. The saved map position and zoom are also the same.
- No address contains more than four characters of a locator or a callsign.

### Scope Boundaries

**Deferred for later**

- A button that copies or shares the address.
- Short links and preview pictures for messengers.
- Links that open directly in the phone app.
- Names for saved views inside the page.

**Not part of this work**

- A link that freezes the data of the present moment. A replay link does not do this either (R15).
- Accounts or settings that follow a person between devices by themselves.
- One step back per view with the Back button.

**Considered and not built**

- A repeated question for the square of an unknown callsign. The page asks at each start of the live data. Reports from operators who wait for the address change this decision.
- A forced write of the address when the page closes. A change in the last 300 ms before that is missing in the address. Reports of lost changes change this decision.
- A referrer rule in the page. Current browsers send only the server name to the map tile server by default. A map tile server that receives a square changes this decision.

<!-- ce-section: work-relationships -->
### How This Work Fits Together

This plan covers one area: the address of a view.
The areas below are the present understanding and not a fixed roadmap. Each one gets its own requirements.

- Busy or better (`docs/plans/2026-12-26-1006-feat-busy-or-better-plan.md`)
  - Can proceed independently of this work.
- Agenda that knows today (`docs/plans/2026-12-26-1013-feat-agenda-knows-today-plan.md`)
  - Can proceed independently of this work.
- Horst-Kevin's calls with a score
  - Can proceed independently of this work.
  - Still to decide: whether a call links to the view that shows its reason.

### Dependencies and Assumptions

- The square of the operator becomes visible in the address bar, in the browser history and in screenshots. The operator accepts this with KD1 and KD3.
- If "Compared with home" is open, the address also contains the square of the home place. A shared link then shows that the operator is not at home.
- The web server receives the address of an opened link, so its access record can contain the square. The page already sends the locator to the server to get the data.
- The page shortens the operator's own locator to four characters at each start. This fails today if the fifth or sixth character is S to X. This work repairs it (KTD2).
- The page saves the home place and a callsign as entered.
- The server knows the square of a callsign only from reports of the last 7 days that it received since its last start. After a start, it can also read the saved reports of the last hour. A square that the browser saved earlier stays usable.

### Sources / Research

- `static/app.js`: the start from the saved locator, the saved bands, and the two switches that already use the address.
- `static/cond-dock.js`, `static/wspr-matrix.js`, `static/band-lab.js` and `static/home-compare-view.js`: the saved state of the panels and filters.
- `static/timeline.js`: the present address of a replay. It changes the address without a new step in the history. A restored replay uses only its length (`maybeRestoreTimelineFromURL`, `enterTimeline`).
- `static/place-search.js` and `cmd/horstreporter/places.go`: the city search. It puts a locator with four characters into the field, so the live data never start with a city name.
- `cmd/horstreporter/call_locators.go`: the squares of callsigns from reports.
- `docs/ideation/2026-12-26-horstreporter-improvements-ideation.html`: the idea.

---

## Planning Contract

**Product Contract preservation:** These entries changed after the planning decisions. All other requirements and examples keep their text.

| Entry | Change | Reason |
|---|---|---|
| KD6 (new), R6, R9, F1 | The map moves once to the linked square, and the own section returns after the visit | The operator decided it |
| KD2 | Governs R18 and R19 too | The two rules describe visits |
| R2 | A city gives its square, not its name | The city search arrived after the first version |
| R3 | The square comes from reports and never from the center of the country | The page has no source for it today, and the country center is wrong |
| R6 | Names the table look and the heat colors | They change no number and were missing in both lists |
| R8 | The visit line covers nothing | The line is part of the page layout |
| R10 | "Keep this view" with 2m turns DK3JF mode on | Without the mode, 2m disappears at the next start |
| R13 | A shown-alone band that is not selected counts as missing | The page refuses this combination |
| R15 | A replay link opens the most recent minutes | This is the present behavior, and the old text promised more |
| R19 (new) | Horst-Kevin ignores visits | A friend's square is not the own place |
| AE8 to AE11 (new) | Examples for R3, R6, R9, R10 and R15 | They show the changed rules |

### Key Technical Decisions

- KTD1. **The address uses explicit parts and a version number.** The Address format table holds all parts. The writer always writes every part that applies, also when it has the standard value. The version selects the table of standard values for missing parts. A later change of a standard value therefore does not change an old link. Governs R1, R13, R16.
- KTD2. **Addresses have their own strict square check.** It accepts exactly `[A-R]{2}[0-9]{2}` in upper or lower case. `normalizeQth` cannot do this, because it accepts ZZ99 as a callsign. The writer cuts a locator of 4, 6 or 8 characters to its square before the check. `normalizeQth` gets `[A-X]` for the fifth and sixth character. Today it reads 252 of the 576 possible endings (44%) as callsigns, for example JO32WE. Governs R2, R14.
- KTD3. **One module owns all saves, with an in-memory layer for a visit.** `static/settings-store.js` offers get, set and remove. During a visit, the layer holds every key of the Overlay keys table. A read returns the layer value, and a write stays in the layer. All other keys go to `localStorage`. The present readers then apply a linked view without changes of their logic. A replaced `Storage.prototype` was rejected, because it is hidden and does not work with the storage mocks of the tests. Governs R7, R9, R11, R19.
- KTD4. **`history.state` marks an own tab.** At the start, an own tab writes `view: 'own'` into `history.state`. A reload with this marker uses the saved settings without a comparison. An opened link has no marker. `sessionStorage` cannot do this, because it stays when a link opens in the same tab. Tests covered only Chromium 156. Governs R17.
- KTD5. **One function writes the address.** `updateAddress` in `static/view-address.js` changes the query with `replaceState`. It keeps `history.state`, the path and unknown parameters. The three present writers pass `null` as state and erase the marker, so they use this function too. A change of the view starts one delay of about 300 ms, and the last change counts. Governs R4, R5, R15.
- KTD6. **The live data cover the longer of spot age and Conditions time range.** The stream asks for this window, and a change of the window restarts it. Today a tab holds up to 60 minutes that a new tab with the same address does not get. The time range has the same effect as the spot age, because the Now charts read the same spots. This serves the first success criterion.
- KTD7. **A small endpoint gives the square of a callsign.** `GET /api/call_square?call=` reads only feed entries of `callLocators` for the exact call. It returns four characters, or an empty square if none is known. It uses no QRZ answer, no country center and no home entry for a portable call. The walker that fills the cache starts always, not only with RBN. Governs R3, R11.
- KTD8. **The browser saves the square together with its callsign.** The new key `placeSquares` holds the squares of the current callsign and the home callsign only. The comparison at the start needs them before any request. An unknown answer keeps the saved square. Without a saved square, the address counts as a visit. Governs R3, R11.
- KTD9. **The visit line is a page row above the present layout.** The sidebar, the map and the dock move into one wrapper with their present order. The body becomes a column with the visit line and the wrapper. The phone sheet of the dock fills the wrapper, so it cannot cover the line. Governs R8.
- KTD10. **The visit sets the start center of the map in the layer.** `loadConfig` then reads the center of the linked square and the saved zoom. No later movement of the map is necessary, and no map event reaches the saved keys. Governs KD6, R9.
- KTD11. **"Keep this view" and "Back to my view" end with one page load.** Both write the own marker first. "Back" removes the view from the address. After the load, all modules read the saved settings, and the own map section returns. This avoids a second path that changes each module while it runs. The live data load again. Governs R8, R9, R10.
- KTD12. **The map filter and the open detail are two parts.** A detail in Now filters the map and stays active when another panel opens. The part `filter` holds it independently of the panel. The part `detail` holds the detail of Typical or Compared with home. One shared part loses the map filter when Typical has its own detail. Governs R1, R18.
- KTD13. **A detail or time from the address waits for its panel.** The page keeps it as pending until the panel can show it. The address writer includes a pending value, so an early write does not remove it. A change of the panel by the person drops it. Governs R1, R18.
- KTD14. **Moves of old keys run before the comparison.** The store moves `target`, the old dock switches, `dk3jxModeEnabled` and `surroundings` once at the start. The old `surroundings` key wins today at every start, so "Keep this view" fails for it. Governs R10, R11.
- KTD15. **"Saved settings" means a saved place.** Each start already writes several keys, also for a person who never used the page. Only a saved place shows that an own view exists. Governs R7, R8.

### Address format

The order of the table is the order in the address. All values use only letters, digits and the characters `.`, `-` and `_`.

| Part | Values | Standard in version 1 | Written when |
|---|---|---|---|
| `v` | `1` | `1`. An unknown number counts as the latest known version | always |
| `qth` | square with four characters | no view (R12) | always |
| `bands` | names with dots between them, or `none` | 80m, 40m, 20m, 17m, 15m, 12m, 10m, 6m | always |
| `solo` | one selected band | none | a band is shown alone |
| `age` | 1 to 60 minutes | 15 | always |
| `snr` | `none`, or `ssb` or `cw` with a limit from -30 to 10 | `ssb0` | always |
| `adj` | `0`, `1` | `0` | always |
| `panel` | `closed`, `now`, `typical`, `home`, `forecast` | `closed` | always |
| `range` | 15, 30, 60 | 15 | always |
| `src` | `wspr`, `pskr`, `rbn` with dots between them | all three | always |
| `filter` | band and region, for example `20m.NA` | none | the Now detail filters the map |
| `detail` | band and region | none | Typical or home shows a detail |
| `home` | square with four characters | none | the home panel is open and the square is known |
| `at` | UTC half hour, for example `1430` | now | the home panel shows a selected time |
| `include_rbn`, `include_wspr` | `true`, `false`, also `1`, `0` | `true` | always |

An example is `/?v=1&qth=JO32&bands=80m.40m&age=15&snr=ssb-15&adj=0&panel=now&range=15&src=wspr.pskr.rbn&include_rbn=true&include_wspr=true`.

Rules for parts that do not fit together:

- `home` counts only with `panel=home`, and `at` only with `panel=home` or `panel=forecast`. `detail` counts only with `panel=typical`, `panel=home` or `panel=forecast`.
- `voacap=area` or `voacap=diff` is the VOACAP layer on the map (added in January 2027). An address without the part has no layer, so version 1 stays as it is.
- A detail for a band that is not selected is valid, because the tables show all bands.
- An unknown band or region makes only its own part missing. In `bands` and `src`, unknown names drop out. If no known name remains, the part counts as missing.
- `src` always contains `pskr`, because the page keeps this source on.
- The same square for `qth` and `home` is valid. The panel already has a state for it.
- The parts `tl`, `t0`, `t1` and `spd` stay with `static/timeline.js`. The parts `timetravel`, `hk-demo` and `hk-trace` keep their meaning.

### Overlay keys

| Group | Keys | At the start of a visit | "Keep this view" |
|---|---|---|---|
| Place | `qth`, `placeSquares` | address, or the saved place in the same square (R11) | writes, unless the saved place stays (R11) |
| Bands | `enable-<band>`, `selectedBand` | address | writes |
| 2m | `dk3jfModeEnabled` | `true` if the address has 2m, otherwise the saved value | writes `true` if the view has 2m |
| Filters | `minutes`, and in `horst-ui-state`: `qth`, `minutes`, `minSnr`, `ssbMinDb`, `cwMinDb`, `surroundings` | address. The limit of the inactive signal mode keeps the saved value | writes, except the inactive limit |
| Panels | `condDockOpen`, `condHorizon`, `bandLabTimeRangeMinutes`, `wsprMatrixSources` | address, with an explicit `false` for a closed panel. `panel=typical` is the saved value `usual` of `condHorizon`. A closed panel keeps the saved `condHorizon` | writes, but a closed panel does not change `condHorizon` |
| Switches | `rbnSpotsVisible`, `wsprSpotsVisible` | address | writes |
| Home | `homeQth` | address, or the saved home in the same square, or none (R13) | writes only if the address has a home (R10) |
| Map section | `mapCenter`, `mapZoom`, `azimuthZoom`, `azimuthHorizonKm` | center of the square, saved zoom | not written |
| Horst-Kevin | `hk:calls`, `hk:grudges` | empty | not written |
| Help | `infoShown` | `true`, so that the help stays closed | not written |

`horst-ui-state` holds view fields and other fields in one value, and the page writes it at every start. During a visit, the store keeps the view fields in the layer. It saves the other fields together with the saved view fields.

### High-Level Technical Design

```mermaid
flowchart TB
  A[Page address] --> F[view-address.js]
  F --> S[settings-store.js]
  L[(localStorage)] <--> S
  H[history.state] --> S
  S --> M[Page modules]
  S --> B[Svelte controls]
  M --> V[view-link.js]
  B --> V
  V -->|300 ms delay| F
  F -->|replaceState| A
  V -->|callsign| E["/api/call_square"]
  E --> C[callLocators]
  W[Walker over hub.history] --> C
  V --> N[Visit line and notes]
```

`app.js` imports `settings-store.js` first. The decision below is therefore complete before another module reads a setting.

```mermaid
flowchart TB
  O[Page start] --> M0[Move old keys]
  M0 --> Q{qth in the address?}
  Q -->|no| OWN[Own view]
  Q -->|not valid| BAD[Own view and note]
  Q -->|valid| K{Own marker?}
  K -->|yes| OWN
  K -->|no| D{Same as the saved view?}
  D -->|yes| OWN
  D -->|no| VIS[Visit with layer]
  VIS -->|Keep: save the view| P[Own marker and page load]
  VIS -->|Back: empty address| P
  P --> OWN
```

The comparison uses the parts that the address format gives. It leaves out `filter`, `detail`, `at` and the replay parts (R18). It compares `home` only if the address contains it.

An own tab takes `filter`, `detail`, `at` and a replay from its address and all other parts from the saved settings. This also applies to `include_rbn` and `include_wspr`. Without the marker and without a square, these two switches win over the saved value for that page load, as today.

### Assumptions

- The PSKReporter and WSPR feeds show the square of most callsigns that transmit or report. No measurement gives the share of page users with an unknown callsign.
- The endpoint makes no new data public. PSKReporter shows the same locators, and `/api/chase_check` already uses this cache.
- The callsign cache at its limit of 250,000 calls needs about 27 MB of heap. This value comes from one synthetic Go measurement with locators of six characters. Servers with RBN already carry this cache.
- A browser loads `index.html` once for each new address, because its cache key contains the query. The modules stay cached.

### Risks

- **A module that saves without the store changes saved settings during a visit.** The guard test in U3 fails on every direct access outside the store.
- **The Svelte bundle builds separately.** An import of the store creates a second layer inside the bundle. The bundle therefore reads the store from `window.__horstSettings`, like the present `__horst` hooks.
- **The wrapper from KTD9 changes the page layout.** The sidebar and the phone sheet use absolute positions. U6 checks them on a phone and on a desktop.
- **Firefox and Safari can treat `history.state` differently.** The Verification Contract names the manual checks. A lost marker shows a wrong visit line, and the saved settings stay safe.
- **The walker reads the live history on servers without RBN.** It reads only new messages through a zero-copy view every 30 seconds. It holds the cache lock in batches of 4,096 messages. The ingest path stays unchanged.
- **A longer Conditions time range loads more data.** The server already allows 60 minutes for each stream.

### Deferred to Implementation

- The exact text of the notes and of the visit line. R3, R8 and R14 fix their content.
- The names of the small functions that open a detail in `static/almanac.js` and `static/home-compare-view.js`.

---

## Implementation Units

### U1. Endpoint for the square of a callsign

- **Goal:** The server answers which square a callsign has in reports.
- **Requirements:** R3, R11, KTD7
- **Dependencies:** None
- **Files:** `cmd/horstreporter/call_square.go` (new), `cmd/horstreporter/call_square_test.go` (new), `cmd/horstreporter/call_locators.go`, `cmd/horstreporter/call_locators_test.go`, `cmd/horstreporter/main.go`, `docs/api.md`
- **Approach:**
  1. Add a read method to `callLocatorCache` that returns the square of a fresh feed entry for the exact call. `resolve` stays unchanged, because RBN and `/api/chase_check` need its other sources.
  2. Add the handler and register it beside `placesHandler`. The answer has the fields `call` and `square`, and `Cache-Control: no-store`.
  3. Move the start of `startCallLocatorWalker` out of the RBN branch in `main.go`, behind the backfill. Start it exactly once. The QRZ worker stays in the RBN branch.
  4. Keep the calls and squares out of the log.
- **Patterns to follow:** `placesHandler` in `cmd/horstreporter/places.go`, and `lookupLocked` in `cmd/horstreporter/call_locators.go`.
- **Test scenarios:**
  - A feed entry for XX1AAA with JO32WE gives `square: "JO32"`. The full locator does not appear in the answer.
  - The request `call=xx1aaa` gives the same answer.
  - An entry from QRZ gives an empty square with status 200.
  - An unknown call with a known country prefix gives an empty square.
  - XX1AAA/P gives an empty square if only XX1AAA has an entry.
  - A feed entry older than 7 days gives an empty square.
  - A missing call, a call without a digit and a call of 200 characters give status 400.
  - A walker pass over a synthetic history with an MQTT report makes the reporter and the sender known. RBN is off in this test.
- **Verification:** A server without `-rbn-enable` answers for a call that its live history contains. `docs/api.md` describes the endpoint.

### U2. Address format and strict square check

- **Goal:** Pure functions turn an address into a view and a view into an address.
- **Requirements:** R1, R2, R13, R14, R16, KTD1, KTD2, KTD5, KTD12
- **Dependencies:** None
- **Files:** `static/view-address.js` (new), `test/view-address.test.js` (new), `static/app.js`, `static/index.html`, `test/app.qth-restart.test.js`
- **Approach:**
  1. Write the parser, the builder and the version 1 table of standard values. The module imports nothing, so that every other module can use it.
  2. Return one of three results for the square: absent, not valid, or a square.
  3. Add `updateAddress` and the delayed `scheduleAddress`. A caller registers the function that supplies the view.
  4. Correct the locator rule of `normalizeQth` in `static/app.js`. Move the function into the new module, so that a test can call it.
  5. Add the module to the `modulepreload` list.
- **Execution note:** Write the format examples as failing tests first. This format is a public interface from the first release on.
- **Patterns to follow:** The exported pure functions in `static/live-area.js`, and the check for equal addresses in `syncTimelineURL`.
- **Test scenarios:**
  - A view with every part goes through the builder and the parser and comes back equal.
  - A fixed version 1 address string gives a fixed view object. This test stays for later versions (R16).
  - Covers AE4. An address without `snr` gives `ssb` with the limit 0.
  - Covers AE5. `qth=ZZ99` is not valid. `qth=JO32WE`, `qth=JO3` and an empty `qth` are not valid either.
  - `qth=jo32` gives JO32.
  - `bands=none` gives an empty set, and a missing `bands` gives the eight standard bands.
  - `solo=20m` with `bands=80m` counts as missing.
  - `snr=ssb-31`, `age=0`, `age=61`, `range=45` and `at=1410` count as missing.
  - `filter=20m.XX` counts as missing, and the other parts stay.
  - `normalizeQth` returns JO32 for JO32WE, JO32XX and JO32KB, and keeps XX1AAA/P.
  - The band and region lists equal those of `static/index.html` and `WSPR_REGIONS`.
  - `updateAddress` keeps `history.state`, the path `/index.html` and `hk-demo=1`.
  - Five changes in 100 ms cause one `replaceState` call. An unchanged address causes none.
- **Verification:** The format table and the tests agree part by part.

### U3. One store for all saves

- **Goal:** Every save and every read of a setting goes through one module, with the present behavior.
- **Requirements:** R9, KTD3, KTD14
- **Dependencies:** None
- **Files:** `static/settings-store.js` (new), `src/settings.js` (new), `test/settings-store.test.js` (new), `test/settings-store-guard.test.js` (new), `static/index.html`, `static/app.js`, `static/config.js`, `static/map.js`, `static/cond-dock.js`, `static/wspr-matrix.js`, `static/band-lab.js`, `static/home-compare-view.js`, `static/ui.js`, `static/info-dialog.js`, `static/horst-kevin.js`, `static/utils.js`, `static/perf.js`, `static/azimuth-runtime.js`, `src/store.js`, `src/main.js`, `src/TargetInput.svelte`, `src/Projection.svelte`, `test/cond-dock.test.js`
- **Approach:**
  1. Write get, set and remove. Look up `localStorage` at each call, because the tests replace it.
  2. Replace each direct access in the listed files. Keep the `try` blocks where a blocked storage must not stop the page.
  3. Move the four moves of old keys into the store (KTD14). `migrateLegacyState` moves there from `static/cond-dock.js`.
  4. Set `window.__horstSettings` in the store. `src/settings.js` hands it to the Svelte files.
  5. Add the module to the `modulepreload` list, and import it first in `static/app.js`.
- **Execution note:** Keep this unit free of visit logic. The present test suite then shows that nothing changed.
- **Patterns to follow:** `test/index-modulepreload.test.js` for a test that scans the source files.
- **Test scenarios:**
  - The guard test finds no `localStorage` or `sessionStorage` access in `static/` and `src/` outside the store. Comments, `static/vendor/`, `static/dist/` and test files are excluded.
  - The guard test fails for a sample text with `window.localStorage.getItem('x')`.
  - A saved `target` JO42 becomes `qth` JO42, and `target` disappears.
  - A saved `surroundings` of `true` moves into `horst-ui-state` and disappears. The person turns the switch off, and it stays off after a reload.
  - The old dock switches give the same result as the present tests of `migrateLegacyState` expect.
  - A `localStorage` that throws on each access leaves the page usable.
  - The place before a city name stays saved while the person types "Palma" into the field.
- **Verification:** All present frontend tests pass. Only the storage access and the place of the moved functions change in them.

### U4. Visit decision and in-memory layer

- **Goal:** An opened address starts as an own view or as a visit, and a visit changes no saved setting.
- **Requirements:** R6, R7, R9, R11, R12, R13, R14, R15, R17, R18, R19, KTD4, KTD8, KTD10, KTD15
- **Dependencies:** U2, U3
- **Files:** `static/settings-store.js`, `static/app.js`, `static/horst-kevin.js`, `static/band-lab.js`, `test/settings-store.test.js`, `test/app.view-link.test.js` (new), `static/horst-kevin.test.js`, `test/info-dialog.test.js`
- **Approach:**
  1. Build the saved view from the saved keys and the standard values of the page. The store is the only place that resolves these standard values. `initBandLab` reads its first time range from there.
  2. Run the decision from the second diagram once, when the module loads.
  3. Fill the layer from the Overlay keys table. Give `horst-ui-state` the split write.
  4. Write the own marker for an own view before any other address change.
  5. Remember if the tab had the marker before step 4. Let `initRbnSpotsToggle` and `initWsprSpotsToggle` read the address only if the tab had no marker at the page start and the address has no square.
  6. Turn time travel on if `readTimelineURL` finds a replay. The restored replay keeps its present rule (R15).
  7. Return false from `nagsActive` during a visit. The layer already covers the calls and grudges.
- **Patterns to follow:** The address setup before the import in `static/timeline.test.js`, and `vi.resetModules` in `test/app.dk3jf.test.js`.
- **Test scenarios:**
  - Covers AE1. Saved are XX1AAA with the square JO32 and the home JO32KB. The address has JO32 for both, and there is no marker. The result is an own view that reads XX1AAA and JO32KB.
  - Covers AE2. Saved is JN58 with all bands. An address with JO32, 80m and 40m opens, and the person adds 20m. `localStorage` still holds JN58 and all bands.
  - Covers AE3. An empty storage and an address with JO32 give a visit. The help stays closed, and `infoShown` is not saved.
  - Covers AE4. A saved limit of `cw` 0 stays saved, and the visit reads `ssb` 0.
  - Covers AE5. ZZ99 gives the own view with the "not readable" result.
  - Covers AE7. A marked tab with old bands in its address reads the new saved bands.
  - Covers AE8. A saved center over North America and zoom 5 give a start center in JO32 with zoom 5. A `moveend` event during the visit leaves both saved keys unchanged.
  - Covers AE9. A replay address from yesterday opens a replay with one hour that ends now.
  - An address that differs only in `filter`, `detail` or `at` is an own view.
  - A saved callsign without a saved square gives a visit.
  - A visit from an address without `home` reads no home. A home that the person enters then stays in the layer.
  - A change of the map style during a visit is saved. The saved spot age in the same key stays.
  - `?include_rbn=false` without a square hides RBN and does not change the saved value.
  - A marked tab with `include_rbn=false` in its address follows a saved `true`.
  - An address with 2m shows the 2m row while the saved DK3JF mode stays off.
  - An unanswered dare during a visit changes neither `hk:calls` nor `hk:grudges`. With allowed notifications, no `Notification` starts.
- **Verification:** A snapshot of `localStorage` for all keys of the Overlay keys table is equal before and after a visit.

### U5. Address follows the view

- **Goal:** The address describes the present view after each change, and a linked detail or time opens.
- **Requirements:** R1, R2, R3, R4, R5, R12, R15, R18, KTD5, KTD8, KTD12, KTD13
- **Dependencies:** U1, U2, U4
- **Files:** `static/view-link.js` (new), `test/view-link.test.js` (new), `static/index.html`, `static/style.css`, `static/app.js`, `static/settings-store.js`, `static/timeline.js`, `static/timeline.test.js`, `static/cond-dock.js`, `static/wspr-matrix.js`, `static/almanac.js`, `static/home-compare-view.js`, `test/almanac.test.js`, `test/home-compare-view.test.js`, `test/wspr-matrix.test.js`
- **Approach:**
  1. Collect the view from the live controls and module states. Another tab can change the saved keys, so do not read the view from storage.
  2. Take the place from `state.streamQth`. Text in the field never reaches the address. This also keeps out city names. Before the first start of the live data, `state.streamQth` is empty. Until then, the writer leaves the view parts of the address unchanged. A test makes a store write 400 ms before the first start and expects the same address.
  3. Let the store call `scheduleAddress` after a write to a view key. Add calls for the start of a new place, the three details and the selected time.
  4. Route the RBN switch, the WSPR switch and `syncTimelineURL` through `updateAddress`.
  5. For a callsign, use the saved square at once and ask `/api/call_square` at each start of the live data. Without a saved square, remove the view from the address until the answer arrives. The switches `include_rbn` and `include_wspr` stay, as today.
  6. Ask for the home callsign too when the home panel opens, and when the saved home changes while the panel is open. If its square is unknown, write no `home`.
  7. If the square is unknown, show a note below the place field (R3).
  8. Add functions that set a detail or a time from outside. They do not move the keyboard focus. The Typical panel opens a detail only after its first answer.
- **Patterns to follow:** `STREAM_QTH_EVENT` in `static/state.js`, and `openDrilldown` in `static/almanac.js`.
- **Test scenarios:**
  - Covers AE6. XX1AAA with the answer JO32 gives `qth=JO32`. The text XX1AAA is not in the address.
  - Covers AE11. An empty answer without a saved square gives an address without view parts, and the note is visible.
  - A change from JN58 to XX1AAA without a saved square removes `qth=JN58` before the answer arrives.
  - A failed request keeps the saved square of the callsign.
  - A late answer for an old callsign does not change the address of the new one.
  - The person types "Palma" and does not start. The address stays unchanged. After the choice, it contains the square of the city.
  - Each part of R1 changes once through its control, and each time only its parts of the address change. `history.length` stays the same.
  - A Now detail and an open Typical detail give `filter` and `detail` with different values.
  - An address with `panel=typical&detail=20m.NA` keeps the detail through the first write. The detail opens after the first Almanac answer.
  - An address with `panel=home&at=1430` shows the half hour from 14:30 UTC, and "Now" removes `at`.
  - A switch from Typical to Now before the answer drops the pending detail.
  - A replay writes and removes only its own parts. The view parts and the marker stay.
- **Verification:** A copied address opens the same view in a second browser profile for each part of R1.

### U6. Visit line, "Keep this view" and "Back to my view"

- **Goal:** A person sees that the view comes from a link and ends the visit in one click.
- **Requirements:** R8, R9, R10, R11, R14, KTD9, KTD11, KTD15
- **Dependencies:** U4, U5
- **Files:** `static/index.html`, `static/style.css`, `static/view-link.js`, `static/settings-store.js`, `test/view-link.test.js`, `test/settings-store.test.js`
- **Approach:**
  1. Add the visit line as the first row of the body, and the wrapper from KTD9 around the sidebar, the map and the dock. The fixed elements stay outside the wrapper.
  2. Show the line before the map starts, so that the map gets its final size at once.
  3. Write "Keep this view" from the Overlay keys table, then set the marker and load the page.
  4. If the view has 2m and the mode is off, say in the button hint that DK3JF mode turns on.
  5. Use the same row for the note of R14, with a close button. Remove the unreadable view from the address.
  6. Write all texts with `textContent`. No text from the address appears in the line.
- **Patterns to follow:** The button and border tokens at the top of `static/style.css`, and `role="status"` of `#place-status`.
- **Test scenarios:**
  - Covers AE3. Without a saved place, the line has "Keep this view" and no "Back to my view".
  - Covers AE8. "Back to my view" leaves all saved keys unchanged and loads the page with the marker and without view parts.
  - Covers AE10. "Keep this view" with 2m and 6m saves DK3JF mode as on.
  - "Keep this view" without 2m leaves the saved DK3JF mode unchanged.
  - "Keep this view" with a saved callsign in the same square leaves the callsign unchanged.
  - "Keep this view" with the closed panel leaves the saved home unchanged. With an open home panel and JO62, it saves JO62.
  - "Keep this view" saves the changes of the visit too, for example an added 20m.
  - "Keep this view" does not save the map section, the detail or the time.
  - ZZ99 shows the note, and the close button removes it.
  - The help dialog makes the line inert, like the rest of the page.
- **Verification:** The line is visible at 360 and 1280 pixels, in light and dark, with the dock open and closed. It covers no control. A theme change needs no page load.

### U7. Same time window for sender and friend

- **Goal:** A tab with a changed spot age holds the same reports as a new tab with the same address.
- **Requirements:** R4, R7, KTD6
- **Dependencies:** None
- **Files:** `static/app.js`, `test/app.stream-resume.test.js`
- **Approach:**
  1. Ask the stream for the longer of `#minutes` and the Conditions time range. `getCurrentMaxSpotAgeSeconds` already gives this value.
  2. Extend `streamFilterNeedsReconnect` with this window, so that a finished replay also picks up a change.
  3. Restart on the `change` event of `#minutes` and `#band-lab-time-range`. The `input` event of a moving slider starts nothing.
  4. Keep the spots on the screen during the restart. The present resume rule already asks for a complete window if the minutes differ.
- **Patterns to follow:** `window.__horstSnrThresholdChange` in `static/app.js`, because the Svelte bundle creates the slider later.
- **Test scenarios:**
  - A released slider from 15 to 60 opens one new stream with `minutes=60` and without `since`.
  - Ten `input` events without a `change` event open no stream.
  - A time range of 60 with a spot age of 15 opens a stream with `minutes=60`. The map still shows only 15 minutes.
  - A spot age change from 15 to 30 with a time range of 60 opens no new stream.
  - A change during a replay opens no stream until the replay ends.
  - A change without a running stream starts nothing.
- **Verification:** After a change from 15 to 60, the spot count equals the count of a new tab with the same address. Reports that arrive between the two reads are the only difference.

### U8. Browser tests and documents

- **Goal:** The complete flows hold in a real browser, and the project documents name the new parts.
- **Requirements:** R1 to R19, F1, F2, F3
- **Dependencies:** U1, U2, U3, U4, U5, U6, U7
- **Files:** `e2e/view-links.spec.js` (new), `CLAUDE.md`, `CONCEPTS.md`, `docs/api.md`
- **Approach:** The browser tests use the built page without a backend and answer `/api/call_square` themselves. They catch the load order of the modules, `history.state` and storage between tabs. They do not catch wrong server answers, which U1 covers. Describe the endpoint, the three modules and the store rule in `CLAUDE.md`. Add the term Visit to `CONCEPTS.md`.
- **Patterns to follow:** `e2e/snr.spec.js`.
- **Test scenarios:**
  - Covers F1. A browser context with saved JN58 opens the address of another context, sees the same controls, selects "Back to my view" and sees JN58.
  - Covers F2. An empty context opens an address, selects "Keep this view" and starts later without an address in the kept view.
  - Covers F3. A visit with low bands leaves the saved bands unchanged in the next normal start.
  - Covers AE7. Two tabs of one context show the own view. The second changes the bands, the first reloads and shows them without a visit line.
  - A link in an own tab gives a visit. The Back button returns to the own view.
  - A phone viewport with the open dock shows the visit line above the sheet.
  - The Back button after ten view changes leaves the page in one step.
- **Verification:** All scenarios pass in Chromium, and the three documents match the code.

---

## Verification Contract

| Gate | Command | Applies to |
|---|---|---|
| All backend tests | `go test ./...` | U1 |
| Hub views and callsign walker with race detection | `go test -race -v ./cmd/horstreporter/ -run Hub`, then the same with `-run CallLocator` and `-run CallSquare`. Each command must run at least one test | U1 |
| Backend coverage floor | `npm run test:go:coverage` | U1 |
| Load with 16 clients, compared with the present main branch. U1 adds a callsign walker pass every 30 seconds to `cmd/horstreporter/concurrency_harness_test.go`, because the harness does not run `main.go` | `node scripts/measure-concurrency.mjs` | U1 |
| Frontend types, tests and coverage floor | `npm run check` | U2 to U7 |
| Preload hints for the new modules | `npm test -- test/index-modulepreload.test.js` | U2, U3, U5 |
| Browser tests in Chromium | `npm run test:e2e` | U2 to U8 |
| Drawing speed of the Mercator map | `npm run perf:gate:mercator` | U3, U4, U6 |
| Manual look on a phone and a desktop size, light and dark | `go run ./cmd/horstreporter -dev -port 8080` after `npm run build` | U5 to U7 |

The browser tests need the Playwright browser on the computer.

Manual checks in Firefox and Safari, on a desktop and on iOS:

1. Open a link in an own tab. The visit line appears.
2. Select the Back button of the browser. The own view appears without the line.
3. Change a band and reload the own tab. The own view appears without the line.
4. Restart the browser with its saved tabs. The own tab stays an own view.
5. Duplicate an own tab. Record whether the copy is an own view.
6. Move the spot age slider for 10 seconds. The browser reports no `replaceState` error, and the address has the last value.

The marker was tested in Chromium 156 with a small test page only. The executor records the version of each browser. Checks that need an absent device go to the operator as open.

This plan changes no rule that `TestNoShowReplay` checks, so it needs no replay of saved days. Tests use synthetic callsigns, squares and reports. Real callsigns and saved raw reports never enter the repository. A later replay reads a directory outside the repository that an environment variable names.

---

## Definition of Done

- Each requirement R1 to R19 has a passing test or a named manual check in the Verification Contract.
- AE1 to AE11 hold in the tests.
- No address in a test contains a callsign, a city name or more than four characters of a locator.
- The guard test permits a direct storage access only in `static/settings-store.js`.
- The endpoint answers without RBN, and the walker runs exactly once with RBN.
- The manual checks in Firefox and Safari have a recorded result, or the executor named them to the operator as open.
- `docs/api.md`, `CLAUDE.md` and `CONCEPTS.md` describe the endpoint, the modules, the store rule and the term Visit.
- `static/vendor/` is unchanged, and the server stays one binary with embedded files.
- No abandoned code from earlier attempts remains in the change.
