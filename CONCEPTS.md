# Concepts

Shared domain vocabulary for this project — entities, named processes, and status concepts with project-specific meaning. Seeded with core domain vocabulary, then accretes as ce-compound and ce-compound-refresh process learnings; direct edits are fine. Glossary only, not a spec or catch-all.

## Spots & stations

### Spot
A single reception report: evidence that one station heard another on a band at a moment in time, carrying the reported signal strength and the two stations' grid locators. Spots are the atomic unit everything else is built from — the live map, the rolling history, and the DX scoring baseline all consume them.

The PSK Reporter feed omits fields that are already encoded in its message topic; a spot is only complete once those topic-derived fields are reconstructed. The PSK Reporter path keeps only FT8/FT4 spots — RBN and WSPR spots arrive on separate paths.

### Sender
The transmitting station in a Spot — the one whose signal was received.
*Avoid:* TX (used in code only).

### Receiver
The receiving, reporting station in a Spot — the one that heard the Sender and filed the report.
*Avoid:* RX, reporter (used in code only).

### Active receiver
An RBN receiver that is online and covers a band, also when it hears nothing there now. It covers a band when it reported a CW station on it in the last four days. Several receivers behind one call count as one station. The silence of an active receiver says something, the silence of any other receiver does not.

### SNR
The reported signal-to-noise ratio of a Spot, in dB. Used both as a strength filter (a viability floor below which a report is too weak to act on) and as a quality input to DX scoring. Higher is stronger; FT8/FT4 routinely decode well below 0 dB.

### Band
An amateur radio band a Spot was reported on (e.g. 20m, 40m). The app analyses a fixed in-scope set spanning the HF and low-VHF bands; out-of-scope microwave bands that occasionally arrive on the feeds are passed through for display but excluded from trend and hot-band analysis.

### Mode
The transmission mode of a Spot. The PSK Reporter ingest keeps only the FT8 and FT4 digital modes.

## Location & targeting

### QTH
The operator's own station — the point-of-view for all analysis (live spot matching, DX scoring, hot-band alerts, the map's projection center). Entered as a callsign or as a Maidenhead locator in the QTH field at the top of the UI; the engine derives the QTH locator (via the cty.dat DXCC centroid for callsigns) from it. "Target" is overloaded in ham radio — it can mean the DX station being chased or the operator's own station. We call the latter QTH to keep the meanings distinct; the DX being worked is just the remote station in a Spot.
*Avoid:* target (deprecated in code/API as of the QTH rename; `?target=` is no longer accepted — use `?qth=`).

### Home
The place whose propagation the operator knows from experience, used as the reference in the "vs Home" view of the Conditions dock. **QTH** is where the operator is now. Home stays the same when the QTH changes, and the comparison has meaning only when the two differ.

### Visit
A page start from an address whose view differs from the saved settings, for example a link from a friend or a bookmark. The view (QTH square, bands, panel, filters) shows at once, but nothing of it is saved until the operator selects "Keep this view". The opposite is the *own view*, which shows the saved settings. An address holds a QTH or a Home only as a 4-char Locator, never as a callsign or a city.

### Locator
A Maidenhead grid locator — the compact alphanumeric encoding of a station's position (e.g. JO32, FN31AB) used throughout instead of latitude/longitude.
*Avoid:* grid.

Precision varies by length: a 2-char field, a 4-char square, a 6-char subsquare. The 4-char square (2° longitude × 1° latitude) is the standard working resolution for matching, mapping and clustering. Some baseline keys collapse a square further to its 2×2 block anchor so neighbouring squares aggregate together.


### Surroundings
An option that expands a Locator QTH to also include its eight neighbouring grid squares, widening coverage when a single square is too sparse. Applies only when the QTH is a valid Locator.
*Avoid:* adjacent squares (UI label only).

### Near area
The circle around the **QTH** in which the reports of RBN receivers say what the operator can probably hear. It has a radius of 500, 750 or 1000 km: the smallest one with at least three **Active receivers** on the band. It is not the **Area of interest**, which is a block of grid squares.

### Area of interest
A configurable-size region around a home square (a ring radius in grid-square space) that matches any Spot whose Sender or Receiver falls inside it. Additive to QTH matching, it backs region-wide feeds rather than single-station tracking.

## DX

### DX
A long-distance contact or station — the distant end of a path worth chasing. The whole product orients around surfacing DX opportunity; a path counts as DX-grade once it is long enough to be intercontinental rather than local or regional.

### Audibility
Who hears a CW station now, seen from the **QTH**.
- **Near**: an RBN receiver in the **Near area** reported it.
- **Only far away**: receivers near the operator are active on the band, but only receivers outside the Near area reported it.
- **Unknown**: all other cases, for example no report, too few active receivers, or a gap in the reports.

Audibility describes reports and is no promise. A near receiver can have a better antenna than the operator.

### WSPR
A Weak Signal Propagation Reporter spot — a one-way beacon transmission (a low-power transmitter heard by a receiver) ingested from the wspr.live ClickHouse feed. WSPR is a **propagation reference**: beacons run continuously at low power, so WSPR shows whether a path is open at all even when nobody is actively operating (the gap FT8 leaves on dead bands, off-peak hours, and during contests). WSPR SNR is on the same 2500 Hz scale as FT8 but stations transmit at wildly varying power (0.1–100 W+), so raw SNR conflates station capability with propagation — WSPR is therefore kept **out** of the FT8-calibrated conditions baseline (like RBN) and feeds the live stream, activity chart, and a per-band "path open" viability floor instead.

### DXCC entity
The country or territory a callsign belongs to under the ARRL DXCC list — resolved from a callsign-prefix table with an online lookup fallback, and attached to RBN spots as country name and ISO code.

## DX condition scoring

### DX Potential Score
A 0–100 estimate of how worthwhile a band looks right now for the QTH, produced by comparing current viable activity against a historical Baseline for the same context. Surfaced per-band and as an overall roll-up. It is a probability hint, not a guarantee — always confirmed on-air.

### Baseline
The historical model of normal band activity that current conditions are scored against, accumulated continuously from observed spots and exposed with depth metadata (history span and event count) so a reader can judge how trustworthy a comparison is.

A baseline bucket is one aggregated count keyed by the context a spot occurred in: Band, Slot-of-day, Distance tier, and SNR tier. Two scopes of bucket are kept, and scoring falls back through them in order: **grid-cluster** (the operator's 6×6 Grid cluster), then **global** (all reporters worldwide). The cluster tier gives operators a baseline scoped to their part of the world instead of the global average, so "unusual opening" detection is accurate for their location.

### Grid cluster
A 6×6 block of Maidenhead squares (12° longitude × 6° latitude, ~900 cover the globe) anchored by its bottom-left square — the granularity the cluster baseline is keyed on. Small enough to distinguish US East Coast from West Coast, large enough that hundreds of reporters contribute in populated areas, so the baseline reaches statistical significance. A cluster is named by its anchor: Berlin (JO62) → cluster `JN68`, New York (FN31) → `EM86`. Coarser than a Locator block (2×2) and finer than a DXPulse region (11 global areas). Derived per Evaluate call from the QTH: a locator maps directly to its cluster anchor; a callsign is resolved via its DXCC entity centroid → anchor → anchor.

### Reports per station
The reports that the stations of a **Grid cluster** got for their own signals in 30 minutes, divided by the number of these stations. Only stations that were heard at least twice count. It says how well stations get out. In contrast to the number of all reports, it does not grow only because more operators are active. The band word compares it with its median at the same **Slot-of-day**.

### Meaning of a band word
What a word such as "above" compares. "Per station" compares the **Reports per station**. "All reports" compares the number of reports, and applies where the first comparison is not possible. The meaning is always given with the word, because the two can disagree.

### Weak band
A band on which far fewer stations than usual are heard, although stations of the same area still report others. The band itself is then poor. Without such reports, the state is "too few", which is no judgment.

### Slot-of-day
A 30-minute window of the UTC day (48 per day) used as the time dimension of a Baseline bucket. Day-of-week is intentionally collapsed — propagation patterns repeat daily, not weekly — so all observations for the same slot across days aggregate together.

### Distance tier
A coarse bucket of path length, from local through intercontinental, used to key Baseline buckets so a band's typical reach can be compared without storing every exact distance.

### SNR tier
A coarse bucket of signal strength used to key Baseline buckets — the SNR analogue of a Distance tier.

### Confidence
How trustworthy a Score is given the available evidence, expressed as a percentage. Driven by present-sample support and Baseline depth: thin live data or a shallow baseline lowers confidence and also discounts the band's effective Score weight.

### Condition status
The compact green / yellow / red / grey classification of a band or the overall result. Green, yellow and red rank a band against its own Baseline quantiles; grey means insufficient data rather than poor conditions. A human-readable label (Excellent / Good / Fair / Poor) is derived from the same status.

### Long-haul ratio
The fraction of a band's current matched paths that are DX-grade (intercontinental) rather than short-haul — the primary signal that a band is open to distant stations rather than merely busy locally. Also surfaced as "DX ratio".

### Trend
The short-term direction of a band's recent activity — rising, falling, or stable — derived by comparing the first and second halves of a recent per-band activity sparkline (a normalised mini time-series of quality-weighted spot counts).

 
### Hot bands
A recommender that surfaces a few bands worth attention right now for the QTH, each tagged by why: a "surprise" opening on a normally quiet band, a "dx_surge" of unusually long paths, or a "rising" trend. Bands the operator is already on are suppressed.

### No-show
A path that is open on almost every day at this **Slot-of-day**, but now has far fewer reports than its normal for the QTH. Horst-Kevin's panel and the AI assistant report it. A no-show is never called "closed", because such a path is usually open at this hour, and about half of these paths have a report again within 30 minutes. When WSPR beacons are active at both ends and also fail, the text says so.

### Reason for an empty cell
Why the matrix has no report for a band and region.
- **Closed**: stations are active at both ends, no report connected them for an hour, and the path is usually almost empty at this hour. The word has this one meaning in all places. It refers to digital and CW reports, not to SSB.
- **Nobody there**: stations are active near the operator, and no station of the region is heard now. It does not say that nobody is on the air.

Without proof there is no reason. In contrast to a **No-show**, an empty cell is a path that is not expected to be open.

### Almanac
The planned from-your-QTH view of *typical* propagation. For each region and band, it shows the Slot-of-day windows in which the path was usually open, expressed as "opened N of M days". It also shows how those windows shift month by month. It describes what is usual, not what is happening now, so it is distinct from the live DX Potential Score and the prop_intel nowcast. "P(open)" is not used for it, because that name belongs to the nowcast.

### Forecast
What the propagation model VOACAP expects for the next 24 hours, for each hour and band from 80m to 10m. Its input is the **effective sunspot number**: the number that fits what ionosondes around the world measured in the last 24 hours. So it describes the ionosphere of today, and later hours assume that this state stays. Without that number, the forecast is for a typical day of the month, and the page says so. A local surprise opening is never in it. The levels are **likely** (a chance of 70% or more), **possible** (30% or more) and **unlikely**. The page shows no percentages, because those of VOACAP are too high. In contrast, the **Almanac** shows what stations really reported on the last days.

### Difference from the forecast
The reports of the last 30 minutes against the Forecast, for one band and per block of 6×6 squares.
- **Heard as forecast**: there are reports, and the forecast is not "unlikely".
- **Better than forecast**: there are at least two reports, and the forecast is "unlikely".
- **Likely, but not heard**: the forecast is "likely" in the whole block, at least five stations are active at both ends, and no report connects them.

All other blocks stay blank. An empty block mostly means that nobody is there.

### Opened N of M days
The Almanac statistic. A slot is *open* on a day when it reaches a fixed spot floor between the QTH's area and the region. M counts the days on which the QTH's area was active on that band. A cell with too few active days reads as "not enough data", never as "closed". With an SNR floor (the Min SNR slider, snapped to a 5 dB tier from −20 to 0 dB) only spots at or above the floor count toward the spot floor, and days before SNR data was collected drop out of both N and M, so they read as unknown rather than closed.

### On time
A usual opening came on time on a day when its path was open in the first usual hour. An earlier opening on that day changes nothing. The agenda of the Almanac counts this over the last 5 days before it calls an opening "likely today" or "doubtful today".

### Early end
A usual opening ended early on a day when its path was not open in the last usual hour. The agenda of the Almanac counts this over the last 5 days before it says that an open path "may end early".

### SNR share
For an Almanac slot with an SNR floor: of all spots with a real SNR report over the slot's observed days, the share that reached the floor, pooled across days rather than averaged per day. Spots without an SNR report are left out. It says how reliably the path carried a signal strong enough for the chosen mode, beyond whether it opened at all.

### Seasonal record
The permanent per-area, month × slot × band × region counts that the Almanac's seasonal view reads. Each day is folded in before the daily region baseline prunes it. A WSPR-archive layer, kept separate and labelled, can backfill it.

### Complete day
A day in the Seasonal record that is proven to hold every counted report. A day gets this mark when its stored sum equals the daily baseline table, and that table equals the totals counted on arrival. A day without the mark can have counts that stop at 255 per cell, so do not compare its totals with a complete day.

## Time navigation

### Session Ring
A client-side, in-memory ring buffer of raw Spot copies received over the live SSE stream during the current page session (6-hour depth with a count cap; session-only, never persisted). It lets timeline playback re-slice already-received windows with zero archive fetches and lets filter narrowing re-slice instead of refetch. Coverage is tracked in derived spot-time (t = receive wall clock − ageSeconds at receipt), so the connect-time history dump back-fills its hour and only content gaps longer than the dump depth create real misses that fall through to `/api/history`.

### Playhead
The virtual "now" of timeline replay — the data-time the renderers are showing. Timeline moments emit the spots inside a trailing window ending at the playhead, with spot ages derived from it rather than wall clock. In timeline mode the Playhead (not wall clock) is also the time basis for the grayline terminator.
