package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"horstreporter/internal/maidenhead"
	"horstreporter/internal/region"
)

// prop_intel.go implements the WSPR Propagation Intelligence engine: a per
// (band × region) nowcast of SSB/CW openness, rising slope, and atypical
// surge detection against a WSPR climatology. It supersedes the old FT8
// nowcast. The engine is stateless beyond the package-level dxBaseline
// singleton (for the FT8 cross-reference), wsprClimatology singleton (for
// the WSPR climatology z-score), and the hub.history ring.

// Tunable thresholds for the WSPR propagation-intelligence engine.
const (
	// propIntelNowcastWindowMin is the default nowcast window in minutes.
	propIntelNowcastWindowMin = 15
	// propIntelAtypicalZThreshold is the default z-score above which a cell
	// is flagged atypical. Operator-configurable via the surge_threshold
	// query parameter on /api/prop_intel.
	propIntelAtypicalZThreshold = 2.0
	// propIntelRisingSlopeThreshold is the ratio of second-half to first-half
	// rate above which a cell is flagged rising (e.g. 1.5 = 50% increase).
	propIntelRisingSlopeThreshold = 1.5
	// propIntelMinCoveredSec is the shortest covered span a cut-short window
	// needs for the rising flag and the surge rate (propIntelWindow).
	propIntelMinCoveredSec = 120
	// propIntelMinSampleDays is the minimum WSPR climatology sample-days
	// for the atypical z-score to be computed. Below this, no atypical flag.
	propIntelMinSampleDays = 3
	// propIntelMatureSampleDays is the sample-days at which confidence
	// reaches 1.0. Below this, confidence is discounted proportionally.
	propIntelMatureSampleDays = 30
	// propIntelRegionBaselineDaysBack is the lookback for regionCalendarStats.
	propIntelRegionBaselineDaysBack = 30
	// propIntelRegionBaselineCacheTTL is how long the climatology is cached.
	propIntelRegionBaselineCacheTTL int64 = 120
	// propIntelRegionBaselineNegCacheTTL bounds how long a failed query is
	// remembered before retrying Postgres.
	propIntelRegionBaselineNegCacheTTL int64 = 30
	// The FT8 climatology (propIntelEngine.loadFT8Baselines) aggregates 30 days
	// of dx_region_baseline_daily: 23M rows, 8-19 s on prod and ~1.4 GB of temp
	// spill, against the 1.5 s request deadline it used to run under, so it
	// timed out every time and the atypical-flavor cross-reference never had
	// data (and every refresh of /api/prop_intel/summary waited the 1.5 s out).
	// It now loads in the background, so requests never wait on it; the heavy
	// part is a 30-day climatology that moves slowly, so it is refreshed every
	// half hour.
	propIntelFT8BaselineTTL int64 = 1800
	// propIntelFT8RefreshTimeout is the background refresh deadline.
	propIntelFT8RefreshTimeout = 3 * time.Minute
	// propIntelFT8RetryAfter spaces out retries after a failed refresh.
	propIntelFT8RetryAfter int64 = 300
	// propIntelRegionBaselineQueryTimeout is the per-query deadline.
	propIntelRegionBaselineQueryTimeout = 1500 * time.Millisecond
	// propIntelRegionBaselineRefreshTimeout is the deadline of the background
	// refresh and warm-up: nobody is waiting on it, so it can ride out a cold
	// cache that a request-path deadline could not.
	propIntelRegionBaselineRefreshTimeout = 15 * time.Second
	// SSB/CW budget model constants (KTD8).
	// propIntelSSBFloorDb: SSB requires roughly +10 dB SNR/2500 Hz at 100W
	// reference power to be comfortably copied.
	propIntelSSBFloorDb = 10.0
	// propIntelCWFloorDb: CW can be copied below noise with a narrow filter
	// and a skilled ear; roughly -5 dB SNR/2500 Hz at 100W reference.
	propIntelCWFloorDb = -5.0
	// propIntelReferencePowerW is the assumed SSB/CW transmitter power for
	// the budget model. WSPR beacons run at much lower power (0.1–100W),
	// so the effective SNR for a 100W signal is:
	//   effective_snr = wspr_snr + (wspr_power_dbm - reference_power_dbm)
	// where reference_power_dbm = 10*log10(100W/1mW) = 50 dBm.
	propIntelReferencePowerW   = 100.0
	propIntelReferencePowerDbm = 50.0 // 10*log10(100W / 1mW)
)

// propIntelResponse is the JSON envelope returned by /api/prop_intel.
type propIntelResponse struct {
	QTH      string `json:"qth"`
	Minutes  int    `json:"minutes"`
	Now      int64  `json:"now"`
	FromHere bool   `json:"from_here"`
	// Bands lists only the bands with live spots in the window.
	Bands []string `json:"bands"`
	// BandOrder is the full canonical in-scope band list (160m…2m) so
	// clients (mobile app) can fill the full matrix canvas client-side.
	BandOrder []string `json:"band_order"`
	// Regions lists all 11 region codes, always in region.AllRegions() order.
	Regions []string `json:"regions"`
	// RegionNames maps region codes to operator-facing display names so
	// clients don't hardcode the mapping.
	RegionNames map[string]string `json:"region_names"`
	Cells       []propIntelCell   `json:"cells"`
}

// propIntelCell is one (band × region) row in the WSPR nowcast. Each cell
// carries independent signals: SSB/CW openness (from SNR+Power budget), a
// rising slope flag, and an atypical z-score against the WSPR climatology
// with a three-flavor FT8 cross-reference label.
type propIntelCell struct {
	Band   string `json:"band"`
	Region string `json:"region"`
	// SSBOpen / CWOpen: whether any WSPR path in this cell has enough
	// budget (SNR + TX power) to be audible on SSB / CW. Computed from the
	// best path in the cell.
	SSBOpen bool `json:"ssb_open"`
	CWOpen  bool `json:"cw_open"`
	// Rising: the WSPR path rate has a positive slope over the recent
	// sub-window (band is opening).
	Rising bool `json:"rising"`
	// Atypical: non-nil when the WSPR path rate z-scores above the WSPR
	// climatology mean for this (band × region × slot). Carries the
	// z-score, a confidence value (discounted during cold-start), and a
	// flavor label from the FT8 cross-reference.
	Atypical *AtypicalInfo `json:"atypical,omitempty"`
	// FromHere: true when the operator's QTH is one end of any path in
	// this cell.
	FromHere bool `json:"from_here"`
	// Sources: which ingest sources contributed to this cell (usually just
	// ["wspr"] in the WSPR-primary engine).
	Sources []string `json:"sources"`
	// SpotCount is the number of WSPR spots in the window for this cell.
	SpotCount int `json:"spot_count"`
}

// AtypicalInfo carries the atypical-surge detection result.
type AtypicalInfo struct {
	ZScore     float64 `json:"z_score"`
	Confidence float64 `json:"confidence"`
	Flavor     string  `json:"flavor"`
	// FT8CrossRef notes whether the FT8 cross-reference was available.
	// "available", "unavailable", or "" (not atypical).
	FT8CrossRef string `json:"ft8_cross_ref,omitempty"`
}

// propIntelEngine is the stateless evaluator. It holds no mutable state of
// its own; the dxBaseline singleton (for the FT8 cross-reference), the
// wsprClimatology singleton (for the WSPR climatology z-score), and hub.history
// are read per-request by the handler.
type propIntelEngine struct {
	// baseline is the DxBaselineEngine used for accessing the Postgres store
	// (FT8 regionCalendarStats for the atypical flavor cross-reference, U4).
	baseline *DxBaselineEngine

	// FT8 climatology cache for the atypical flavor cross-reference (U4).
	// Shared across requests; the map is read-only after swap.
	ft8CacheMu    sync.RWMutex
	ft8Cache      map[regionBaselineKey]regionCalendarStatRow
	ft8CacheAt    int64
	ft8CacheErrAt int64
	ft8Refreshing bool // a background refresh is in flight (guarded by ft8CacheMu)
	// queryFT8 replaces the store query (test seam; nil = the store's).
	queryFT8 func(ctx context.Context, st *dxPostgresStore, daysBack int, now int64) ([]regionCalendarStatRow, error)
}

// propIntel is the package-level singleton, mirroring dxBaseline. It is wired
// in main.go alongside dxBaseline so the handler can call it without nil
// checks (the handler still guards for safety).
var propIntel = &propIntelEngine{}

// propIntelCellKey indexes a (band × region) accumulator.
type propIntelCellKey struct {
	band   string
	region string
}

// propIntelCellAcc accumulates per-cell evidence during a window scan.
type propIntelCellAcc struct {
	// sources records which ingest tags contributed.
	sources map[string]struct{}
	// bestBudgetSNR tracks the highest effective SNR (adjusted for TX power)
	// seen in this cell, for SSB/CW viability flags.
	bestBudgetSNR float64
	// hasPower tracks whether any spot in the cell had a nonzero TXPower
	// (if none, SSB/CW flags can't be computed from this cell).
	hasPower bool
	// fromHere tracks whether the operator's QTH is one end of any path.
	fromHere bool
	// spotCount is the total number of WSPR spots in this cell.
	spotCount int
	// firstHalfSpots / secondHalfSpots count spots in the first and second
	// halves of the nowcast window, for the rising slope computation.
	firstHalfSpots  int
	secondHalfSpots int
}

// Evaluate computes the per-(band × region) WSPR nowcast for the given QTH and
// history window. The engine:
//  1. Resolves the QTH to a qthSet.
//  2. Scans WSPR spots only, resolving each spot's remote end to a region.
//  3. Computes SSB/CW openness from the best path budget (SNR + TX power).
//  4. Computes the rising slope from the first/second half spot counts.
//  5. Computes the atypical z-score against the WSPR climatology.
//  6. Tags from-here cells where the operator's QTH is one end.
func (e *propIntelEngine) Evaluate(qth string, surroundings bool, minutes int, cwMinDb int, history []MQTTMessage, now int64, atypicalThreshold float64) propIntelResponse {
	qth = normalizeQTHToken(qth)
	if minutes <= 0 {
		minutes = propIntelNowcastWindowMin
	}
	if minutes > maxDxWindowMinutes {
		minutes = maxDxWindowMinutes
	}

	resp := propIntelResponse{
		QTH:         qth,
		Minutes:     minutes,
		Now:         now,
		Bands:       []string{},
		BandOrder:   append([]string(nil), propIntelBandOrder...),
		Regions:     allRegionStrings(),
		RegionNames: regionDisplayNames(),
		Cells:       []propIntelCell{},
	}

	if qth == "" {
		return resp
	}

	qthSet := maidenhead.QTHSquares(qth, surroundings)

	cutoff, midpoint, slotScale, trendOK := propIntelWindow(now, minutes, 0)

	acc, bandsSeen := scanPropIntelWindow(history, qthSet, now, cutoff, midpoint)

	resp.Bands = inScopeBandsOrdered(bandsSeen)
	slot := utcSlotOfDay(now)

	// Load the WSPR climatology for the atypical z-score.
	var wsprClim map[regionBaselineKey]wsprRegionCalendarStatRow
	if wsprClimatology != nil {
		ctx, cancel := context.WithTimeout(context.Background(), propIntelRegionBaselineQueryTimeout)
		rows := wsprClimatology.RegionCalendarStats(ctx, propIntelRegionBaselineDaysBack, now)
		cancel()
		wsprClim = make(map[regionBaselineKey]wsprRegionCalendarStatRow)
		for _, r := range rows {
			// Only the current slot is looked up below.
			if r.SlotOfDay != slot {
				continue
			}
			wsprClim[regionBaselineKey{r.Band, r.Region, r.SlotOfDay}] = r
		}
	}

	// Load the FT8 climatology for the atypical flavor cross-reference (U4).
	ft8Clim := e.loadFT8Baselines(now)
	e.ft8CacheMu.RLock()
	ft8At := e.ft8CacheAt
	e.ft8CacheMu.RUnlock()

	cells := make([]propIntelCell, 0, len(acc))
	// Use cwMinDb from the query param when valid; else use the default.
	cwFloor := float64(propIntelCWFloorDb)
	if cwMinDb >= -40 && cwMinDb <= 20 {
		cwFloor = float64(cwMinDb)
	}
	for key, cell := range acc {
		// SSB/CW flags from the best path budget.
		ssbOpen := cell.hasPower && cell.bestBudgetSNR >= propIntelSSBFloorDb
		cwOpen := cell.hasPower && cell.bestBudgetSNR >= cwFloor

		// Rising slope: second half rate > first half rate * threshold.
		rising := false
		if !trendOK {
			// Too little of the window is covered to compare its halves.
		} else if cell.firstHalfSpots > 0 {
			ratio := float64(cell.secondHalfSpots) / float64(cell.firstHalfSpots)
			rising = ratio >= propIntelRisingSlopeThreshold
		} else if cell.secondHalfSpots > 0 {
			// No first-half spots but second-half spots → definitely rising.
			rising = true
		}

		// Atypical z-score against the WSPR climatology.
		// The climatology Mean is the average per-day count for this (band,
		// region, slot). Scale the live count to a per-slot extrapolation
		// (spotCount * 30 min / covered span) so the z-score compares
		// like-for-like.
		var atypical *AtypicalInfo
		if base, ok := wsprClim[regionBaselineKey{key.band, key.region, slot}]; ok && trendOK {
			if base.StdDev > 0 && base.SampleDays >= propIntelMinSampleDays {
				liveRate := float64(cell.spotCount) * slotScale
				z := (liveRate - base.Mean) / base.StdDev
				if z >= atypicalThreshold {
					conf := atypicalConfidence(base.SampleDays)
					flavor, ft8Ref := assignFlavor(key.band, key.region, slot, ft8Clim, ft8TodaySlotFraction(ft8At, now))
					atypical = &AtypicalInfo{
						ZScore:      round3(z),
						Confidence:  round3(conf),
						Flavor:      flavor,
						FT8CrossRef: ft8Ref,
					}
				}
			}
		}

		cells = append(cells, propIntelCell{
			Band:      key.band,
			Region:    key.region,
			SSBOpen:   ssbOpen,
			CWOpen:    cwOpen,
			Rising:    rising,
			Atypical:  atypical,
			FromHere:  cell.fromHere,
			Sources:   sortedSources(cell.sources),
			SpotCount: cell.spotCount,
		})
	}

	sort.Slice(cells, func(i, j int) bool {
		if cells[i].Band != cells[j].Band {
			return cells[i].Band < cells[j].Band
		}
		return cells[i].Region < cells[j].Region
	})

	resp.Cells = cells
	return resp
}

// atypicalConfidence computes the confidence value from the WSPR climatology
// sample depth. Scales from 0.3 at 1 day to 1.0 at propIntelMatureSampleDays.
func atypicalConfidence(sampleDays int) float64 {
	if sampleDays >= propIntelMatureSampleDays {
		return 1.0
	}
	if sampleDays <= 0 {
		return 0.3
	}
	return 0.3 + 0.7*float64(sampleDays)/float64(propIntelMatureSampleDays)
}

// assignFlavor reads the FT8 climatology for the same (band, region, slot) and
// assigns one of three atypical flavors per R8. When the FT8 climatology is
// unavailable, returns "atypical-wspr-only" with ft8Ref "unavailable" (R9).
//
// todayFrac is how much of today's slot base.Today had seen when the cached
// climatology was loaded (ft8TodaySlotFraction): the cache refreshes every
// 30 minutes, so Today can be a partial slot, or a slot that had not started.
// The full-slot mean and stddev are scaled to that fraction; below
// ft8MinTodaySlotFraction there is too little of the slot to call FT8 busy or
// silent, and the flavor stays "atypical-wspr-only".
func assignFlavor(band, regionCode string, slot int, ft8Clim map[regionBaselineKey]regionCalendarStatRow, todayFrac float64) (flavor, ft8Ref string) {
	base, ok := ft8Clim[regionBaselineKey{band, regionCode, slot}]
	if !ok || base.SampleDays < propIntelMinSampleDays || base.StdDev <= 0 {
		return "atypical-wspr-only", "unavailable"
	}
	if todayFrac < ft8MinTodaySlotFraction {
		return "atypical-wspr-only", "available"
	}
	if todayFrac > 1 {
		todayFrac = 1
	}
	mean := base.Mean * todayFrac
	sd := base.StdDev * math.Sqrt(todayFrac)
	// FT8 is "atypical" if its today count z-scores above the FT8 climatology.
	if base.Today > 0 && sd > 0 {
		ft8Z := (float64(base.Today) - mean) / sd
		if ft8Z >= propIntelAtypicalZThreshold {
			return "atypical-both", "available"
		}
	}
	// FT8 effectively absent (no activity today or far below typical).
	if base.Today == 0 || (mean > 0 && float64(base.Today) < mean*0.1) {
		return "atypical-wspr-silent-ft8", "available"
	}
	return "atypical-wspr-only", "available"
}

// ft8MinTodaySlotFraction is the least of the current slot (1/6 = 5 min) the
// cached FT8 Today count must cover before assignFlavor reads it.
const ft8MinTodaySlotFraction = 1.0 / 6.0

// ft8TodaySlotFraction is the fraction of now's 30-minute slot that had
// elapsed when the FT8 climatology was loaded at loadedAt: 0 when the load
// predates the slot (its Today row for this slot is empty or yesterday's).
func ft8TodaySlotFraction(loadedAt, now int64) float64 {
	const slotSec = 1800
	slotStart := now - ((now%slotSec)+slotSec)%slotSec
	if loadedAt <= slotStart || loadedAt > now {
		return 0
	}
	return float64(loadedAt-slotStart) / slotSec
}

// sortedSources returns the source tags as a sorted slice.
func sortedSources(s map[string]struct{}) []string {
	if len(s) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// allRegionStrings returns the 11-region list as strings.
func allRegionStrings() []string {
	out := make([]string, 0, len(region.AllRegions()))
	for _, r := range region.AllRegions() {
		out = append(out, string(r))
	}
	return out
}

// propIntelBandOrder is the canonical in-scope band list in HF→VHF order
// (160m…2m). Shared by inScopeBandsOrdered and the band_order response
// field so the mobile app can fill the full matrix canvas client-side.
var propIntelBandOrder = []string{"160m", "80m", "60m", "40m", "30m", "20m", "17m", "15m", "12m", "10m", "6m", "4m", "2m"}

// inScopeBandsOrdered returns the in-scope bands that appear in `seen`, in the
// canonical HF→VHF order (160m…2m), so the response band list is stable.
func inScopeBandsOrdered(seen map[string]struct{}) []string {
	out := make([]string, 0, len(seen))
	for _, b := range propIntelBandOrder {
		if _, ok := seen[b]; ok {
			out = append(out, b)
		}
	}
	return out
}

// mean returns the arithmetic mean of a float64 slice.
func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}

// regionFromLocatorCache memoizes internal/region.FromLocator per locator
// string (ce-optimize prop-latency): the per-message window scan calls it for
// every in-scope message, and the locator→region math (centroid + point-in-
// region) is pure, so each distinct locator only needs to be solved once per
// process. Keys are full locators (not prefixes) so boundary behavior is
// byte-identical to the uncached call; the cap bounds memory (active station
// locators are ~10k in practice; entries are a string header + a byte).
var regionFromLocatorCacheMu sync.RWMutex
var regionFromLocatorCache = make(map[string]region.Region)

const regionFromLocatorCacheCap = 1 << 16

func regionFromLocatorCached(loc string) region.Region {
	regionFromLocatorCacheMu.RLock()
	r, ok := regionFromLocatorCache[loc]
	regionFromLocatorCacheMu.RUnlock()
	if ok {
		return r
	}
	r = region.FromLocator(loc)
	regionFromLocatorCacheMu.Lock()
	if len(regionFromLocatorCache) >= regionFromLocatorCacheCap {
		// Reset instead of LRU: a pathological locator churn just pays the
		// solve cost again; correctness is unaffected.
		regionFromLocatorCache = make(map[string]region.Region, regionFromLocatorCacheCap/2)
	}
	regionFromLocatorCache[loc] = r
	regionFromLocatorCacheMu.Unlock()
	return r
}

// regionFromRawLocatorCached is regionFromLocatorCached for a locator as it
// arrives on the feed (mixed case, already trimmed): the raw spelling is
// cached beside the upper-case one, so the upper-cased copy is made once per
// distinct spelling instead of once per message.
func regionFromRawLocatorCached(raw string) region.Region {
	regionFromLocatorCacheMu.RLock()
	r, ok := regionFromLocatorCache[raw]
	regionFromLocatorCacheMu.RUnlock()
	if ok {
		return r
	}
	up := strings.ToUpper(raw)
	r = regionFromLocatorCached(up)
	if up != raw {
		regionFromLocatorCacheMu.Lock()
		if len(regionFromLocatorCache) >= regionFromLocatorCacheCap {
			regionFromLocatorCache = make(map[string]region.Region, regionFromLocatorCacheCap/2)
		}
		regionFromLocatorCache[strings.Clone(raw)] = r
		regionFromLocatorCacheMu.Unlock()
	}
	return r
}

// propIntelCoveredStart is the start of the part of a window beginning at
// cutoff that hub.history can hold at wall-clock time now: the history keeps
// liveHistoryRetentionMinutes and nothing from before
// liveHistoryCompleteSince (a restart that could not backfill). shift is the
// feed-lag shift the scan adds to PSKReporter spot times (0: none).
func propIntelCoveredStart(cutoff, now, shift int64) int64 {
	if liveHistoryRetentionMinutes > 0 {
		if r := now - int64(liveHistoryRetentionMinutes)*60 + shift; r > cutoff {
			cutoff = r
		}
	}
	if since := liveHistoryCompleteSince.Load(); since > 0 && since+shift > cutoff && since+shift < now {
		cutoff = since + shift
	}
	return cutoff
}

// propIntelWindow is the scan window of a nowcast over the last `minutes`
// before now, cut to what hub.history covers (propIntelCoveredStart). The
// halves of the rising flag and the 30-minute surge-rate scale follow the
// covered span: with the requested one, a 120-minute window had an empty
// first half (every cell rising) and a 180-minute window divided 60 minutes
// of spots by 180. trendOK is false when a cut-short window covers less than
// propIntelMinCoveredSec: too little for either figure.
func propIntelWindow(now int64, minutes int, shift int64) (cutoff, midpoint int64, slotScale float64, trendOK bool) {
	requested := now - int64(minutes)*60
	cutoff = propIntelCoveredStart(requested, now, shift)
	span := now - cutoff
	midpoint = cutoff + span/2
	if span <= 0 {
		return cutoff, midpoint, 0, false
	}
	return cutoff, midpoint, 1800.0 / float64(span), cutoff == requested || span >= propIntelMinCoveredSec
}

// scanPropIntelWindow walks the history window once for the v1 nowcast and
// accumulates the WSPR cells per (band, region) and the bands seen. Same
// array-indexed, allocation-free scan as the v2 engine's.
func scanPropIntelWindow(history []MQTTMessage, qthSet []string, now, cutoff, midpoint int64) (map[propIntelCellKey]*propIntelCellAcc, map[string]struct{}) {
	nBands, nRegions := len(inScopeBandNames), len(region.AllRegions())
	cells := make([]*propIntelCellAcc, nBands*nRegions)
	regions := newRawRegionMemo()
	pm := newPropRemoteMatcher(qthSet, nil)

	for i := range history {
		m := &history[i]
		if m.T > now || m.T < cutoff {
			continue
		}
		// WSPR spots only — the old FT8 nowcast is retired (R12).
		if m.Source != "wspr" {
			continue
		}
		bi := feedBandIndex(m.B)
		if bi < 0 {
			continue
		}
		// Resolve the remote end: SC/SL = receiver, RC/RL = transmitter for
		// WSPR (opposite of the FT8 convention). If the operator's QTH matches
		// one end, the remote is the other end; otherwise (global mesh view)
		// the receiver locator (SL) is the region key — "where the path
		// landed". Shared with the v2 engine via propIntelRemote (receiverSide
		// "sc" = this exact behavior).
		remoteLoc, _, matchedEnd := pm.resolve(m, "sc")
		ri := regions.get(remoteLoc)
		if ri < 0 {
			continue
		}

		cell := cells[bi*nRegions+ri]
		if cell == nil {
			cell = &propIntelCellAcc{
				sources: map[string]struct{}{"wspr": {}},
			}
			cells[bi*nRegions+ri] = cell
		}
		cell.spotCount++

		// SSB/CW budget: effective_snr = wspr_snr + (ref_power_dbm - tx_power_dbm)
		// TXPower is in dBm (wspr.live convention). The reference is 100W = 50 dBm.
		// A 20W beacon (43 dBm) at SNR +5 dB has effective SNR = 5 + (50-43) = +12 dB
		// (the path would carry a 100W signal 7 dB stronger than the beacon).
		if m.TXPower > 0 {
			effectiveSNR := float64(m.RP) + propIntelReferencePowerDbm - float64(m.TXPower)
			// bestBudgetSNR starts at 0: seed it from the first powered spot so a
			// cell whose paths are all below 0 dB effective is not read as open.
			if !cell.hasPower || effectiveSNR > cell.bestBudgetSNR {
				cell.bestBudgetSNR = effectiveSNR
			}
			cell.hasPower = true
		}

		// From-here: check if the operator's QTH is one end of this path.
		if !cell.fromHere && matchedEnd {
			cell.fromHere = true
		}

		// Rising slope: first vs second half of the window.
		if m.T < midpoint {
			cell.firstHalfSpots++
		} else {
			cell.secondHalfSpots++
		}
	}

	acc := make(map[propIntelCellKey]*propIntelCellAcc)
	bandsSeen := make(map[string]struct{})
	allRegions := region.AllRegions()
	for bi := 0; bi < nBands; bi++ {
		for ri := 0; ri < nRegions; ri++ {
			if cell := cells[bi*nRegions+ri]; cell != nil {
				acc[propIntelCellKey{band: inScopeBandNames[bi], region: string(allRegions[ri])}] = cell
				bandsSeen[inScopeBandNames[bi]] = struct{}{}
			}
		}
	}
	return acc, bandsSeen
}

// regionMemo is a per-request front for regionFromLocatorCached. The window
// scans resolve a region for every in-scope message, and with many concurrent
// requests the shared cache's RWMutex reader count became a contended cache
// line (RLock/RUnlock were ~25% of API CPU). A request touches only a few
// thousand distinct locators, so each one goes to the shared cache once and
// then hits this unsynchronised map. Not safe for concurrent use.
type regionMemo map[string]region.Region

func newRegionMemo() regionMemo { return make(regionMemo, 1024) }

func (m regionMemo) get(loc string) region.Region {
	if r, ok := m[loc]; ok {
		return r
	}
	r := regionFromLocatorCached(loc)
	m[loc] = r
	return r
}

// regionIndex maps a region to its position in region.AllRegions().
var regionIndex = func() map[region.Region]int {
	m := make(map[region.Region]int)
	for i, r := range region.AllRegions() {
		m[r] = i
	}
	return m
}()

// rawRegionMemo resolves a locator exactly as it arrives on the feed (mixed
// case, untrimmed padding already removed by the caller) to its region index,
// -1 when the locator is empty, malformed or in no region. It is the v2 window
// scan's front for regionFromLocatorCached: keyed by the raw string, so the
// per-message upper-cased copy is only made once per distinct locator.
type rawRegionMemo map[string]int8

func newRawRegionMemo() rawRegionMemo { return make(rawRegionMemo, 1024) }

func (m rawRegionMemo) get(raw string) int {
	if i, ok := m[raw]; ok {
		return int(i)
	}
	idx := -1
	if up := strings.ToUpper(raw); up != "" && maidenhead.IsLocator(up) {
		if reg := regionFromLocatorCached(up); reg != region.Unknown {
			if i, ok := regionIndex[reg]; ok {
				idx = i
			}
		}
	}
	m[raw] = int8(idx)
	return idx
}

// regionBaselineKey indexes regionCalendarStats rows by (band, region, slot).
type regionBaselineKey struct {
	band   string
	region string
	slot   int
}

// loadFT8Baselines fetches the FT8 per-(band × region × slot) climatology
// from Postgres for the atypical flavor cross-reference (U4). Returns an
// empty map when no store is configured.
func (e *propIntelEngine) loadFT8Baselines(now int64) map[regionBaselineKey]regionCalendarStatRow {
	if e == nil || e.baseline == nil {
		return nil
	}
	e.ft8CacheMu.RLock()
	cached, at := e.ft8Cache, e.ft8CacheAt
	e.ft8CacheMu.RUnlock()
	if cached != nil && now-at < propIntelFT8BaselineTTL {
		return cached
	}
	// Stale or cold: refresh in the background and answer with what there is
	// (nil before the first load lands, which assignFlavor reads as
	// "unavailable"). The query takes seconds; a request must not wait on it.
	e.refreshFT8Async(now)
	return cached
}

// refreshFT8Async reloads the FT8 climatology from Postgres in the background:
// one refresh at a time, none within propIntelFT8RetryAfter of a failure.
func (e *propIntelEngine) refreshFT8Async(now int64) {
	if e == nil || e.baseline == nil {
		return
	}
	e.baseline.mu.RLock()
	st := e.baseline.store
	e.baseline.mu.RUnlock()
	if st == nil {
		return
	}
	e.ft8CacheMu.Lock()
	if e.ft8Refreshing || (e.ft8CacheErrAt != 0 && now-e.ft8CacheErrAt >= 0 && now-e.ft8CacheErrAt < propIntelFT8RetryAfter) {
		e.ft8CacheMu.Unlock()
		return
	}
	e.ft8Refreshing = true
	e.ft8CacheMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), propIntelFT8RefreshTimeout)
		defer cancel()
		var rows []regionCalendarStatRow
		var err error
		if e.queryFT8 != nil {
			rows, err = e.queryFT8(ctx, st, propIntelRegionBaselineDaysBack, now)
		} else {
			rows, err = st.regionCalendarStats(ctx, propIntelRegionBaselineDaysBack, now)
		}
		var out map[regionBaselineKey]regionCalendarStatRow
		if err == nil {
			out = make(map[regionBaselineKey]regionCalendarStatRow, len(rows))
			for _, r := range rows {
				out[regionBaselineKey{r.Band, r.Region, r.SlotOfDay}] = r
			}
		}
		e.ft8CacheMu.Lock()
		defer e.ft8CacheMu.Unlock()
		e.ft8Refreshing = false
		if err != nil {
			logDebug("FT8 climatology refresh failed (keeping the previous copy): %v", err)
			e.ft8CacheErrAt = now
			return
		}
		e.ft8Cache, e.ft8CacheAt, e.ft8CacheErrAt = out, now, 0
	}()
}

// WarmFT8 starts the first FT8 climatology load in the background.
func (e *propIntelEngine) WarmFT8() { e.refreshFT8Async(time.Now().Unix()) }

// propIntelRegionDisplayNames maps the 11-region codes to the display names
// used in surge labels (e.g., "tune to 10m, surge to Caribbean"). The codes
// follow region.AllRegions(); the names follow the operator-facing convention
// used in the existing WSPR matrix panel.
var propIntelRegionDisplayNames = map[string]string{
	"EU":  "Europe",
	"NA":  "North America",
	"SA":  "South America",
	"AF":  "Africa",
	"AS":  "Asia",
	"OC":  "Oceania",
	"AN":  "Antarctica",
	"JA":  "Japan",
	"VK":  "Australia",
	"KH6": "Hawaii",
	"CAR": "Caribbean",
}

// regionDisplayName returns the display name for a region code, falling back
// to the code itself if unknown.
func regionDisplayName(code string) string {
	if name, ok := propIntelRegionDisplayNames[code]; ok {
		return name
	}
	return code
}

// regionDisplayNames returns a copy of the full code→name map, suitable for
// embedding in a response (callers must not retain or mutate the original).
func regionDisplayNames() map[string]string {
	out := make(map[string]string, len(propIntelRegionDisplayNames))
	for k, v := range propIntelRegionDisplayNames {
		out[k] = v
	}
	return out
}

// propIntelParams holds the query parameters shared by the /api/prop_intel
// and /api/prop_intel/summary handlers.
type propIntelParams struct {
	qth               string
	surroundings      bool
	minutes           int
	cwMinDb           int
	atypicalThreshold float64
	fromHere          bool
	// v2-only floor overrides from the global Min SNR control. nil = use the
	// per-source profile floors (also the effective v1 behavior: v1 never
	// reads these fields).
	cwOverride  *int
	ssbOverride *int
}

// parsePropIntelParams resolves and validates the shared query parameters
// (qth, minutes, cw_min_db, surge_threshold, from_here). Returns ok=false
// when qth is missing.
func parsePropIntelParams(r *http.Request) (propIntelParams, bool) {
	p := propIntelParams{
		minutes:           propIntelNowcastWindowMin,
		cwMinDb:           defaultDxCwViableMinDb,
		atypicalThreshold: propIntelAtypicalZThreshold,
	}
	p.qth, p.surroundings = resolveQTHQuery(r)
	if p.qth == "" {
		return p, false
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("minutes")); raw != "" {
		if m, err := strconv.Atoi(raw); err == nil && m > 0 {
			p.minutes = m
		}
	}
	if p.minutes > maxDxWindowMinutes {
		p.minutes = maxDxWindowMinutes
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("cw_min_db")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			p.cwMinDb = v
			// Shared clamp with v1's Evaluate range: only sane values become
			// v2 floor overrides.
			if v >= -40 && v <= 20 {
				p.cwOverride = &v
			}
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("ssb_min_db")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= -10 && v <= 30 {
			p.ssbOverride = &v
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("surge_threshold")); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil && v > 0 {
			p.atypicalThreshold = v
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("from_here")); raw == "true" {
		p.fromHere = true
	}
	return p, true
}

// snapshotPropIntelHistory returns a read-only view of the hub.history window
// from `now - minutes` to `now` (zero-copy, see snapshotHubHistoryWindow). The
// returned release func is a no-op kept for call-site symmetry. The `now` must be
// the same value passed to Evaluate so the window and the evaluation agree.
func snapshotPropIntelHistory(now int64, minutes int) ([]MQTTMessage, func()) {
	return snapshotHubHistoryWindow(now, minutes)
}

// applyFromHere stamps the from_here flag on the response and, when set,
// filters the cells down to those where the operator's QTH is one end.
func (resp propIntelResponse) applyFromHere(fromHere bool) propIntelResponse {
	resp.FromHere = fromHere
	if !fromHere {
		return resp
	}
	filtered := make([]propIntelCell, 0, len(resp.Cells))
	kept := make(map[string]struct{}, len(resp.Bands))
	for _, c := range resp.Cells {
		if c.FromHere {
			filtered = append(filtered, c)
			kept[c.Band] = struct{}{}
		}
	}
	resp.Cells = filtered
	// Bands lists what the cells cover; the summary headline counts it, so
	// drop the bands whose only cells were filtered out.
	bands := make([]string, 0, len(kept))
	for _, b := range resp.Bands {
		if _, ok := kept[b]; ok {
			bands = append(bands, b)
		}
	}
	resp.Bands = bands
	return resp
}

// propIntelHandler is the HTTP handler for /api/prop_intel. It follows the
// dxConditionsHandler pattern: resolve QTH, parse minutes/cw_min_db/
// surroundings, snapshot hub.history, call the engine, JSON-encode.
// The `surge_threshold` query parameter overrides the default atypical
// z-score threshold. The `from_here` query parameter filters to cells where
// the operator's QTH is one end of any path.
func propIntelHandler(w http.ResponseWriter, r *http.Request) {
	propIntelAccounting.requests.Add(1)
	p, ok := parsePropIntelParams(r)
	if !ok {
		propIntelAccounting.errors.Add(1)
		http.Error(w, "qth required", http.StatusBadRequest)
		return
	}

	now := time.Now().Unix()
	historyCopy, release := snapshotPropIntelHistory(now, p.minutes)
	defer release()

	engine := propIntel
	resp := engine.Evaluate(p.qth, p.surroundings, p.minutes, p.cwMinDb, historyCopy, now, p.atypicalThreshold)
	resp = resp.applyFromHere(p.fromHere)

	// Count atypical detection events per request.
	for _, c := range resp.Cells {
		if c.Atypical != nil {
			propIntelAccounting.surgesDetected.Add(1)
			break
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// Flag bits for the summary grid cell bitmask. The widget renders badges
// straight from the bitmask without any engine knowledge.
const (
	propIntelFlagSSB      = 1 << 0
	propIntelFlagCW       = 1 << 1
	propIntelFlagRising   = 1 << 2
	propIntelFlagAtypical = 1 << 3
	propIntelFlagFromHere = 1 << 4
)

// propIntelSummaryResponse is the compact /api/prop_intel/summary payload:
// a precomputed widget glance (headline + top bands + intensity grid) so the
// iOS widget extension never reimplements the engine or the chip ramp.
type propIntelSummaryResponse struct {
	Now     int64  `json:"now"`
	QTH     string `json:"qth"`
	Minutes int    `json:"minutes"`
	// FromHere echoes the from_here query param (cells were filtered to it).
	FromHere bool `json:"from_here"`
	// Headline is the single most newsworthy cell, rendered as text.
	Headline string `json:"headline"`
	// HeadlineKind is "atypical", "rising", or "quiet".
	HeadlineKind string              `json:"headline_kind"`
	TopBands     []propIntelTopBand  `json:"top_bands"`
	Grid         []propIntelGridCell `json:"grid"`
	// Almanac is the optional "usually open now / next" glance for the QTH
	// (U6, KTD10): served only from a warm Almanac cache, omitted when cold.
	Almanac *propIntelSummaryAlmanac `json:"almanac,omitempty"`
}

// propIntelTopBand aggregates one band's cells for the widget band list.
type propIntelTopBand struct {
	Band string `json:"band"`
	// Regions are the region codes with live spots, busiest first.
	Regions []string `json:"regions"`
	// SSB/CW: any path in this band is open for the mode.
	SSB bool `json:"ssb"`
	CW  bool `json:"cw"`
	// Rising: any cell in this band is rising.
	Rising bool `json:"rising"`
	// Spots is the total spot count across the band's regions.
	Spots int `json:"spots"`
}

// propIntelGridCell is one live (band × region) cell in compact form.
type propIntelGridCell struct {
	Band string `json:"b"`
	// Region code (see region_names on /api/prop_intel for display names).
	Region string `json:"r"`
	// Intensity is spot_count / max cell count in the response, rounded to
	// 2 decimals — the widget's chip-ramp input.
	Intensity float64 `json:"i"`
	// Flags is the OR of the propIntelFlag* bits.
	Flags int `json:"f"`
}

// propIntelSummarize reduces a full prop_intel response to the compact
// widget payload. Deterministic: the engine returns cells sorted by
// (band, region), and every tiebreak below is stable.
func propIntelSummarize(resp propIntelResponse) propIntelSummaryResponse {
	sum := propIntelSummaryResponse{
		Now:          resp.Now,
		QTH:          resp.QTH,
		Minutes:      resp.Minutes,
		FromHere:     resp.FromHere,
		HeadlineKind: "quiet",
		TopBands:     []propIntelTopBand{},
		Grid:         []propIntelGridCell{},
	}
	if len(resp.Cells) == 0 {
		sum.Headline = "No WSPR paths in the window"
		return sum
	}

	maxCount := 0
	for _, c := range resp.Cells {
		if c.SpotCount > maxCount {
			maxCount = c.SpotCount
		}
	}
	for _, c := range resp.Cells {
		var flags int
		if c.SSBOpen {
			flags |= propIntelFlagSSB
		}
		if c.CWOpen {
			flags |= propIntelFlagCW
		}
		if c.Rising {
			flags |= propIntelFlagRising
		}
		if c.Atypical != nil {
			flags |= propIntelFlagAtypical
		}
		if c.FromHere {
			flags |= propIntelFlagFromHere
		}
		intensity := 0.0
		if maxCount > 0 {
			intensity = round2(float64(c.SpotCount) / float64(maxCount))
		}
		sum.Grid = append(sum.Grid, propIntelGridCell{
			Band:      c.Band,
			Region:    c.Region,
			Intensity: intensity,
			Flags:     flags,
		})
	}

	// Per-band aggregation for the top-bands list.
	type bandAcc struct {
		spots   int
		regions map[string]int
		ssb     bool
		cw      bool
		rising  bool
	}
	bands := make(map[string]*bandAcc)
	for _, c := range resp.Cells {
		acc := bands[c.Band]
		if acc == nil {
			acc = &bandAcc{regions: make(map[string]int)}
			bands[c.Band] = acc
		}
		acc.spots += c.SpotCount
		acc.regions[c.Region] += c.SpotCount
		acc.ssb = acc.ssb || c.SSBOpen
		acc.cw = acc.cw || c.CWOpen
		acc.rising = acc.rising || c.Rising
	}
	// Busiest bands first, then canonical order for ties.
	bandList := make([]string, 0, len(bands))
	for b := range bands {
		bandList = append(bandList, b)
	}
	sort.Slice(bandList, func(i, j int) bool {
		if bands[bandList[i]].spots != bands[bandList[j]].spots {
			return bands[bandList[i]].spots > bands[bandList[j]].spots
		}
		return bandList[i] < bandList[j]
	})
	for _, b := range bandList {
		if len(sum.TopBands) == 4 {
			break
		}
		acc := bands[b]
		regions := make([]string, 0, len(acc.regions))
		for reg := range acc.regions {
			regions = append(regions, reg)
		}
		sort.Slice(regions, func(i, j int) bool {
			if acc.regions[regions[i]] != acc.regions[regions[j]] {
				return acc.regions[regions[i]] > acc.regions[regions[j]]
			}
			return regions[i] < regions[j]
		})
		sum.TopBands = append(sum.TopBands, propIntelTopBand{
			Band:    b,
			Regions: regions,
			SSB:     acc.ssb,
			CW:      acc.cw,
			Rising:  acc.rising,
			Spots:   acc.spots,
		})
	}

	// Headline: atypical beats rising beats quiet (same precedence as the
	// surge push labels). Highest confidence wins; ties break on z-score.
	var bestAtypical, bestRising *propIntelCell
	for i := range resp.Cells {
		c := &resp.Cells[i]
		if c.Atypical != nil {
			if bestAtypical == nil ||
				c.Atypical.Confidence > bestAtypical.Atypical.Confidence ||
				(c.Atypical.Confidence == bestAtypical.Atypical.Confidence && c.Atypical.ZScore > bestAtypical.Atypical.ZScore) {
				bestAtypical = c
			}
		}
		if c.Rising {
			// Prefer open paths (a rising open cell is actionable), then
			// the busier cell.
			if bestRising == nil ||
				(c.SSBOpen || c.CWOpen) && !(bestRising.SSBOpen || bestRising.CWOpen) ||
				((c.SSBOpen || c.CWOpen) == (bestRising.SSBOpen || bestRising.CWOpen) && c.SpotCount > bestRising.SpotCount) {
				bestRising = c
			}
		}
	}
	switch {
	case bestAtypical != nil:
		sum.HeadlineKind = "atypical"
		sum.Headline = fmt.Sprintf("%s atypical surge to %s (z=%.1f)",
			bestAtypical.Band, regionDisplayName(bestAtypical.Region), bestAtypical.Atypical.ZScore)
	case bestRising != nil:
		sum.HeadlineKind = "rising"
		sum.Headline = fmt.Sprintf("%s rising toward %s",
			bestRising.Band, regionDisplayName(bestRising.Region))
	default:
		sum.Headline = fmt.Sprintf("%d bands active, none rising", len(resp.Bands))
	}
	return sum
}

// propIntelSummaryCacheTTL bounds how long a summarized response is served
// from cache. Widget refreshes land every ~15 minutes, so the TTL mostly
// guards against WidgetKit timeline-reload bursts.
const propIntelSummaryCacheTTL = 60 * time.Second

// propIntelSummaryCacheMaxEntries bounds the summary cache.
const propIntelSummaryCacheMaxEntries = 256

// propIntelSummaryKey is the parsed parameters the summary depends on, so
// their order and spelling in the query string do not matter.
type propIntelSummaryKey struct {
	qth                    string
	surroundings, fromHere bool
	minutes, cwMinDb       int
	atypicalThreshold      float64
}

// propIntelSummaryEntry is one cached response. Its mutex is held while the
// response is computed, so concurrent misses share one computation.
type propIntelSummaryEntry struct {
	mu   sync.Mutex
	body []byte
	at   time.Time
}

var propIntelSummaryCache = struct {
	mu sync.Mutex
	m  map[propIntelSummaryKey]*propIntelSummaryEntry
}{m: make(map[propIntelSummaryKey]*propIntelSummaryEntry)}

func propIntelSummaryEntryFor(k propIntelSummaryKey) *propIntelSummaryEntry {
	propIntelSummaryCache.mu.Lock()
	defer propIntelSummaryCache.mu.Unlock()
	e := propIntelSummaryCache.m[k]
	if e == nil {
		if len(propIntelSummaryCache.m) >= propIntelSummaryCacheMaxEntries {
			clear(propIntelSummaryCache.m)
		}
		e = &propIntelSummaryEntry{}
		propIntelSummaryCache.m[k] = e
	}
	return e
}

// propIntelSummaryBody returns the encoded summary for p, from cache while it
// is younger than the TTL.
func propIntelSummaryBody(p propIntelParams) ([]byte, error) {
	e := propIntelSummaryEntryFor(propIntelSummaryKey{
		qth:               normalizeQTHToken(p.qth),
		surroundings:      p.surroundings,
		fromHere:          p.fromHere,
		minutes:           p.minutes,
		cwMinDb:           p.cwMinDb,
		atypicalThreshold: p.atypicalThreshold,
	})
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.body != nil && time.Since(e.at) < propIntelSummaryCacheTTL {
		return e.body, nil
	}

	now := time.Now().Unix()
	historyCopy, release := snapshotPropIntelHistory(now, p.minutes)
	resp := propIntel.Evaluate(p.qth, p.surroundings, p.minutes, p.cwMinDb, historyCopy, now, p.atypicalThreshold)
	release()
	resp = resp.applyFromHere(p.fromHere)

	sum := propIntelSummarize(resp)
	// Warm-cache only: never reads Postgres or calls QRZ (KTD10).
	sum.Almanac = propIntelSummaryAlmanacFor(p.qth)
	body, err := json.Marshal(sum)
	if err != nil {
		return nil, err
	}
	e.body, e.at = body, time.Now()
	return body, nil
}

// propIntelSummaryHandler serves /api/prop_intel/summary: the same engine
// and parameters as /api/prop_intel, reduced to the compact widget payload
// and cached for 60s. The widget extension fetches this directly when the
// data shared by the app is stale.
func propIntelSummaryHandler(w http.ResponseWriter, r *http.Request) {
	propIntelAccounting.requests.Add(1)
	p, ok := parsePropIntelParams(r)
	if !ok {
		propIntelAccounting.errors.Add(1)
		http.Error(w, "qth required", http.StatusBadRequest)
		return
	}

	body, err := propIntelSummaryBody(p)
	if err != nil {
		propIntelAccounting.errors.Add(1)
		http.Error(w, "encode error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "max-age=60")
	w.Write(body)
}
