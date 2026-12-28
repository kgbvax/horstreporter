package main

import (
	"context"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"horstreporter/internal/maidenhead"
	"horstreporter/internal/region"
)

// No-show: a usual lower-band path from the operator's area that is far below
// its own normal now. evaluateNoShow decides, from counts alone, whether
// Horst-Kevin shows his sign and what he can say. It keeps no state between
// calls, so a restart or a fresh page gets the same answer. The limits were
// chosen and tested on saved days: see the no-show plan in docs/plans and
// TestNoShowReplay.

const (
	noShowWindowMinutes  = 30
	noShowHistoryDays    = 14
	noShowMinHistoryDays = 10
	noShowUsualMedian    = 10.0 // reports per half hour
	noShowOpenMin        = 3.0  // reports that make a half hour "open"
	noShowOpenShare      = 0.9
	noShowMissingShare   = 0.2
	noShowFeedMinShare   = 0.6 // of the world's usual reports; below it the feed is broken
	noShowAreaMinShare   = 0.4 // of the area's usual reports; below it the area itself went quiet
	noShowStormBands     = 2   // missing bands to one region during a storm
	noShowSustainedBands = 3   // missing bands with or without a storm ...
	noShowRecoveryBands  = 2   // the same after a storm, for the Atlantic path only
	noShowSustainedSlots = 3   // ... in this many complete half hours
	noShowSlotSettleSec  = 300 // a half hour is complete this long after its end
	noShowMaxLagSec      = 600
	noShowHealthyShare   = 0.5 // of the median: a path that works
	noShowNormalShare    = 0.8 // of the usual paths healthy: "looks normal"
	noShowWorksMin       = 10
	noShowBeaconMin      = 5
)

const (
	noShowClear      = "clear"
	noShowUncertain  = "uncertain"
	noShowStormOnly  = "storm"
	noShowRecovering = "recovery"
	noShowActive     = "no_show"
	noShowBlind      = "blind"
	noShowTooLittle  = "too_little"
	noShowPathsOK    = "ok"
)

// noShowLowerBands are the bands the test covers. The higher bands fade with
// the season and looked missing on most days.
var noShowLowerBands = []string{"80m", "60m", "40m", "30m", "20m"}

// noShowWayOutBands are the bands a way out can name.
var noShowWayOutBands = []string{"80m", "40m", "30m", "20m", "17m", "15m", "12m", "10m"}

type noShowPath struct {
	Region string  `json:"region"`
	Live   int     `json:"live"`
	Usual  float64 `json:"usual"`
	// Closed: beacons are active at both ends and nothing at all crosses.
	Closed bool `json:"closed"`
}

type noShowBand struct {
	Band    string       `json:"band"`
	Regions []noShowPath `json:"regions"`
}

type noShowPaths struct {
	// Status is ok, blind (feed late or low, or history not readable, see
	// Reason) or too_little (no usual path at this hour, which includes less
	// than 10 days of history, or no known square for the QTH).
	Status      string       `json:"status"`
	Reason      string       `json:"reason,omitempty"` // feed_late | feed_low | history | short_history | no_square
	Usual       int          `json:"usual"`
	LooksNormal bool         `json:"looks_normal"`
	AreaQuiet   bool         `json:"area_quiet"` // most of the area's usual reports are gone: no statement about the radio
	Missing     []noShowBand `json:"missing"`
}

type noShowOption struct {
	Band   string `json:"band"`
	Region string `json:"region"`
	Live   int    `json:"live"`
}

type noShowOpening struct {
	Band        string `json:"band"`
	Region      string `json:"region"`
	Start       string `json:"start"` // HH:MM UTC
	StartsInMin int    `json:"starts_in_min"`
	// Judgment is "likely" or "doubtful" today (judgeOpening), else absent.
	Judgment string `json:"judgment,omitempty"`
}

type noShowResponse struct {
	QTH            string `json:"qth"`
	Grid4          string `json:"grid4,omitempty"`
	GeneratedAt    int64  `json:"generated_at"`
	FeedLagSeconds int64  `json:"feed_lag_seconds"`
	WindowMinutes  int    `json:"window_minutes"`
	State          string `json:"state"`
	Sign           bool   `json:"sign"`
	NotYourRadio   bool   `json:"not_your_radio"`
	// GapUntil is set only when the sign is on for the past alone: the live
	// window does not meet the no_show rule, but the complete half hours up to
	// then do.
	GapUntil int64       `json:"gap_until,omitempty"`
	Storm    geomagStorm `json:"storm"`
	// Recovery is the time after a storm, nil during one, without one and at
	// places where no lasting effect was measured.
	Recovery    *geomagRecovery `json:"recovery,omitempty"`
	Paths       noShowPaths     `json:"paths"`
	WorksNow    *noShowOption   `json:"works_now,omitempty"`
	NextOpening *noShowOpening  `json:"next_opening,omitempty"`
	// OpeningsUnknown: the Almanac was not readable, so a missing next_opening
	// does not mean that there is none.
	OpeningsUnknown bool `json:"openings_unknown,omitempty"`
}

// noShowHistory holds the area's half-hour counts per path and the world's
// half-hour totals (almanac_ingest_slots, same counting unit).
type noShowHistory struct {
	Counts map[propIntelCellKey]map[fromHereDaySlot]int64
	World  map[fromHereDaySlot]int64
}

func newNoShowHistory(rows []fromHereCountRow, world map[fromHereDaySlot]int64) *noShowHistory {
	h := &noShowHistory{Counts: map[propIntelCellKey]map[fromHereDaySlot]int64{}, World: world}
	for _, r := range rows {
		k := propIntelCellKey{band: r.Band, region: r.Region}
		m := h.Counts[k]
		if m == nil {
			m = map[fromHereDaySlot]int64{}
			h.Counts[k] = m
		}
		m[fromHereDaySlot{Day: r.Day, Slot: r.Slot}] += r.Count
	}
	return h
}

// weighted sums m over the window's segments on the given day.
func weighted(m map[fromHereDaySlot]int64, segs []windowSegment, day int64) float64 {
	var v float64
	for _, s := range segs {
		v += float64(m[fromHereDaySlot{Day: day + s.DayOffset, Slot: s.Slot}]) * s.Weight
	}
	return v
}

// medianOf is the plain median, the mean of the two middle values for an even
// count: the one the rule was tested with (percentileFloat takes the lower).
func medianOf(v []float64) float64 {
	n := len(v)
	if n == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(v))
	return (s[(n-1)/2] + s[n/2]) / 2
}

// noShowBaseline is what is normal for one window of the day.
type noShowBaseline struct {
	days   []int64 // history days with a working feed in this window
	world  float64 // median world total
	median map[propIntelCellKey]float64
	usual  map[propIntelCellKey]bool // lower-band usual paths
}

// worldBaseline reads the previous 14 days of the world's totals for a window
// ending on day: the median, and the days with a working feed. A day on which
// the feed was down says nothing about the paths and is left out.
func worldBaseline(world map[fromHereDaySlot]int64, segs []windowSegment, day int64) (days []int64, median float64) {
	worlds := make([]float64, 0, noShowHistoryDays)
	for d := day - noShowHistoryDays; d < day; d++ {
		if w := weighted(world, segs, d); w > 0 {
			worlds = append(worlds, w)
		}
	}
	median = medianOf(worlds)
	if median <= 0 {
		return nil, median
	}
	for d := day - noShowHistoryDays; d < day; d++ {
		if weighted(world, segs, d) >= noShowFeedMinShare*median {
			days = append(days, d)
		}
	}
	return days, median
}

// baseline reads the previous 14 days for a window ending on day.
func (h *noShowHistory) baseline(segs []windowSegment, day int64) noShowBaseline {
	b := noShowBaseline{median: map[propIntelCellKey]float64{}, usual: map[propIntelCellKey]bool{}}
	b.days, b.world = worldBaseline(h.World, segs, day)
	if len(b.days) < noShowMinHistoryDays {
		return b
	}
	vals := make([]float64, len(b.days))
	for k, m := range h.Counts {
		open := 0
		for i, d := range b.days {
			vals[i] = weighted(m, segs, d)
			if vals[i] >= noShowOpenMin {
				open++
			}
		}
		med := medianOf(vals)
		b.median[k] = med
		if med >= noShowUsualMedian && float64(open) >= noShowOpenShare*float64(len(b.days)) && slices.Contains(noShowLowerBands, k.band) {
			b.usual[k] = true
		}
	}
	return b
}

// bandMedians is each band's median of the reports to all regions but home, on
// the given days of a baseline.
func (h *noShowHistory) bandMedians(segs []windowSegment, days []int64, home string) map[string]float64 {
	sums := map[string][]float64{}
	for k, m := range h.Counts {
		if k.region == home {
			continue
		}
		v := sums[k.band]
		if v == nil {
			v = make([]float64, len(days))
			sums[k.band] = v
		}
		for i, d := range days {
			v[i] += weighted(m, segs, d)
		}
	}
	out := make(map[string]float64, len(sums))
	for band, v := range sums {
		out[band] = medianOf(v)
	}
	return out
}

// slotSegments is the window of the complete half hour with the absolute
// index abs (half hours since 1970).
func slotSegments(abs int64) (segs []windowSegment, day int64) {
	return []windowSegment{{Slot: int(abs % SlotsOfDay), Weight: 1}}, abs / SlotsOfDay
}

// missingInSlot returns the paths missing in one complete half hour, nil when
// its feed was down or the history is too short, and whether the whole area was
// quiet then (see AreaQuiet).
func (h *noShowHistory) missingInSlot(abs int64) (missing map[propIntelCellKey]bool, areaQuiet bool) {
	segs, day := slotSegments(abs)
	b := h.baseline(segs, day)
	if len(b.days) < noShowMinHistoryDays || weighted(h.World, segs, day) < noShowFeedMinShare*b.world {
		return nil, false
	}
	missing = map[propIntelCellKey]bool{}
	reports, usual := 0.0, 0.0
	for k := range b.usual {
		n := weighted(h.Counts[k], segs, day)
		reports += n
		usual += b.median[k]
		if n <= noShowMissingShare*b.median[k] {
			missing[k] = true
		}
	}
	return missing, reports < noShowAreaMinShare*usual
}

// noShowNewestSlot is the newest complete half hour at feed time now.
func noShowNewestSlot(now int64) int64 { return (now-noShowSlotSettleSec)/1800 - 1 }

// noShowInput is one moment, as counts.
type noShowInput struct {
	Now       int64 // end of the live window (feed time)
	Storm     geomagStorm
	Recovery  *geomagRecovery // nil: none, or not at this place
	History   *noShowHistory  // nil: not readable
	Live      map[propIntelCellKey]int
	LiveWorld float64
	LagSec    int64 // how late the feed runs
	Home      string
	// Closed answers from the live reports whether a missing path is closed;
	// NextOpening finds the next usual opening that skip does not exclude.
	// Both can be nil.
	Closed      func(missing []propIntelCellKey) map[propIntelCellKey]bool
	NextOpening func(skip map[propIntelCellKey]bool, prefer map[string]bool) *noShowOpening
}

// evaluateNoShow applies the state table of the plan.
func evaluateNoShow(in noShowInput) noShowResponse {
	out := noShowResponse{GeneratedAt: in.Now, WindowMinutes: noShowWindowMinutes, Storm: in.Storm, Recovery: in.Recovery}
	out.Paths.Missing = []noShowBand{}
	// unlessStorm sets the state that a storm or its recovery replaces.
	unlessStorm := func(state string) {
		switch {
		case in.Storm.Active:
			out.State, out.Sign = noShowStormOnly, true
		case in.Recovery != nil:
			out.State, out.Sign = noShowRecovering, in.Recovery.SignUntil > 0
		default:
			out.State = state
		}
	}
	// Without usable paths a storm or its recovery is all that can be said.
	quiet := func(status, reason string) noShowResponse {
		out.Paths.Status, out.Paths.Reason = status, reason
		unlessStorm(status)
		return out
	}
	if in.LagSec > noShowMaxLagSec {
		return quiet(noShowBlind, "feed_late")
	}
	if in.History == nil {
		return quiet(noShowBlind, "history")
	}
	base := in.History.baseline(fromHereWindowSegments(in.Now, noShowWindowMinutes), utcDayIndex(in.Now))
	if base.world > 0 && in.LiveWorld < noShowFeedMinShare*base.world {
		return quiet(noShowBlind, "feed_low")
	}
	if len(base.days) < noShowMinHistoryDays {
		return quiet(noShowTooLittle, "short_history")
	}
	if len(base.usual) == 0 {
		return quiet(noShowTooLittle, "")
	}

	missing := map[propIntelCellKey]bool{}
	healthy := 0
	areaLive, areaUsual := 0.0, 0.0
	for k := range base.usual {
		live := float64(in.Live[k])
		areaLive += live
		areaUsual += base.median[k]
		if live <= noShowMissingShare*base.median[k] {
			missing[k] = true
		}
		if live >= noShowHealthyShare*base.median[k] {
			healthy++
		}
	}
	out.Paths.Status, out.Paths.Usual = noShowPathsOK, len(base.usual)
	out.Paths.LooksNormal = len(missing) == 0 && float64(healthy) >= noShowNormalShare*float64(len(base.usual))

	// When nearly everything is gone, short paths too, one busy station that
	// stopped explains it as well as the bands do, and it can be the operator's
	// own. Then the radio is not cleared.
	out.Paths.AreaQuiet = areaLive < noShowAreaMinShare*areaUsual
	perRegion := map[string]int{}
	regions := map[string]bool{}
	for k := range missing {
		perRegion[k.region]++
		regions[k.region] = true
	}
	stormNoShow := false
	for _, n := range perRegion {
		stormNoShow = stormNoShow || (in.Storm.Active && n >= noShowStormBands)
	}
	switch {
	case !out.Paths.AreaQuiet && (stormNoShow || in.History.lastingNoShow(missing, noShowNewestSlot(in.Now), in.Recovery)):
		out.State, out.Sign, out.NotYourRadio = noShowActive, true, true
	case len(missing) > 0:
		unlessStorm(noShowUncertain)
	default:
		unlessStorm(noShowClear)
	}
	// The live window slides, so one path near the limit switches the rule every
	// few minutes. The sign waits for the next complete half hour, or until the
	// paths look normal. In the storm of December 2026 one half hour was enough:
	// longer waits mostly added sign time.
	if !out.Sign && !out.Paths.AreaQuiet && !out.Paths.LooksNormal {
		out.GapUntil = in.History.gapUntil(in.Now, base.usual, in.Recovery)
		out.Sign = out.GapUntil > 0
	}
	if len(missing) == 0 {
		return out
	}

	keys := make([]propIntelCellKey, 0, len(missing))
	for k := range missing {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].band != keys[j].band {
			return bandRank(keys[i].band) < bandRank(keys[j].band)
		}
		if a, b := base.median[keys[i]], base.median[keys[j]]; a != b {
			return a > b
		}
		return keys[i].region < keys[j].region
	})
	var closed map[propIntelCellKey]bool
	if in.Closed != nil {
		closed = in.Closed(keys)
	}
	for _, k := range keys {
		n := len(out.Paths.Missing)
		if n == 0 || out.Paths.Missing[n-1].Band != k.band {
			out.Paths.Missing = append(out.Paths.Missing, noShowBand{Band: k.band})
			n++
		}
		b := &out.Paths.Missing[n-1]
		b.Regions = append(b.Regions, noShowPath{Region: k.region, Live: in.Live[k], Usual: r1(base.median[k]), Closed: closed[k]})
	}
	out.WorksNow = noShowWorksNow(in, base, missing, regions)
	if out.WorksNow == nil && in.NextOpening != nil {
		out.NextOpening = in.NextOpening(missing, regions)
	}
	return out
}

// lastingNoShow is the no_show rule that needs no storm: the same of these
// paths are also missing in the complete half hours up to newest.
func (h *noShowHistory) lastingNoShow(missing map[propIntelCellKey]bool, newest int64, recovery *geomagRecovery) bool {
	if h.sustained(missing, newest, noShowSustainedBands) {
		return true
	}
	if recovery == nil {
		return false
	}
	atlantic := maps.Clone(missing)
	maps.DeleteFunc(atlantic, func(k propIntelCellKey, _ bool) bool { return k.region != recovery.Region })
	return h.sustained(atlantic, newest, noShowRecoveryBands)
}

// gapUntil is the end of the newest complete half hour when the complete half
// hours alone meet the no_show rule, else 0. Only paths that are usual now count:
// one that closes at this hour is not a gap. It reads the history, so the held
// sign needs no memory of earlier answers.
func (h *noShowHistory) gapUntil(now int64, usual map[propIntelCellKey]bool, recovery *geomagRecovery) int64 {
	newest := noShowNewestSlot(now)
	missing, areaQuiet := h.missingInSlot(newest)
	maps.DeleteFunc(missing, func(k propIntelCellKey, _ bool) bool { return !usual[k] })
	if areaQuiet || !h.lastingNoShow(missing, newest, recovery) {
		return 0
	}
	return (newest + 1) * 1800
}

// sustained reports whether the same paths were also missing in the complete
// half hours up to newest, on at least minBands lower bands.
func (h *noShowHistory) sustained(missing map[propIntelCellKey]bool, newest int64, minBands int) bool {
	enough := func(keep map[propIntelCellKey]bool) bool {
		bands := map[string]bool{}
		for k := range keep {
			bands[k.band] = true
		}
		return len(bands) >= minBands
	}
	keep := missing
	for i := int64(0); enough(keep) && i < noShowSustainedSlots; i++ {
		slot, _ := h.missingInSlot(newest - i)
		next := map[propIntelCellKey]bool{}
		for k := range keep {
			if slot[k] {
				next[k] = true
			}
		}
		keep = next
	}
	return enough(keep)
}

// noShowWorksNow is the best path that works: another band to a missing
// region, then another continent, then the home continent.
func noShowWorksNow(in noShowInput, base noShowBaseline, missing map[propIntelCellKey]bool, regions map[string]bool) *noShowOption {
	var best *noShowOption
	bestClass := 0
	for k, live := range in.Live {
		if live < noShowWorksMin || missing[k] || float64(live) < noShowHealthyShare*base.median[k] || !slices.Contains(noShowWayOutBands, k.band) {
			continue
		}
		class := 1
		switch {
		case regions[k.region]:
			class = 3
		case k.region != in.Home:
			class = 2
		}
		better := best == nil || class > bestClass
		if !better && class == bestClass {
			better = live > best.Live || (live == best.Live && k.band+k.region < best.Band+best.Region)
		}
		if better {
			best, bestClass = &noShowOption{Band: k.band, Region: k.region, Live: live}, class
		}
	}
	return best
}

// noShowNextOpening picks the next opening from the Almanac agenda: to a
// missing region first, then the earliest one. It carries its judgment of
// today, but the judgment does not change the choice.
func noShowNextOpening(agenda []almanacAgendaEntry, skip map[propIntelCellKey]bool, prefer map[string]bool) *noShowOpening {
	var first *almanacAgendaEntry
	for i := range agenda {
		e := &agenda[i]
		if e.Status != almanacStatusUpcoming || skip[propIntelCellKey{band: e.Band, region: e.Region}] || !slices.Contains(noShowWayOutBands, e.Band) {
			continue
		}
		if first == nil || (prefer[e.Region] && !prefer[first.Region]) {
			first = e
		}
	}
	if first == nil {
		return nil
	}
	out := &noShowOpening{Band: first.Band, Region: first.Region, Start: first.Start, StartsInMin: first.StartsInMin}
	if first.Today != nil {
		out.Judgment = first.Today.Judgment
	}
	return out
}

// noShowWorldTotal counts the window's PSKReporter reports in the unit of
// almanac_ingest_slots.spot_total: one per region-baseline key of a spot
// (dxPulseRegionBaselineKeysForSpot), without building the keys.
func noShowWorldTotal(history []MQTTMessage, from, to int64) float64 {
	regions := newRawRegionMemo()
	n := 0
	for i := range history {
		m := &history[i]
		if m.T < from || m.T > to || !isPSKRSource(m.Source) || feedBandIndex(m.B) < 0 {
			continue
		}
		sl, rl := strings.TrimSpace(m.SL), strings.TrimSpace(m.RL)
		n += regionBaselineKeyCount(sl, rl, regions.get(sl), regions.get(rl))
	}
	return float64(n)
}

func isPSKRSource(source string) bool { return source == "" || source == "mqtt" }

// regionBaselineKeyCount is how many region-baseline keys one report has. A key
// needs a square at one end and a region (index, -1 for none) at the other.
func regionBaselineKeyCount(sl, rl string, sRegion, rRegion int) (n int) {
	_, _, okS := maidenhead.SquareXYFold(sl)
	_, _, okR := maidenhead.SquareXYFold(rl)
	fromS := okS && rRegion >= 0
	fromR := okR && sRegion >= 0
	if fromS {
		n++
	}
	if fromR && !(fromS && strings.EqualFold(sl[:4], rl[:4])) {
		n++
	}
	return n
}

// noShowClosed tells for each missing path whether it can be called closed:
// WSPR beacons are active in the area and in the far region on that band, and
// no report of any source connects the two.
func noShowClosed(history []MQTTMessage, squares []string, from, to int64, missing []propIntelCellKey) map[propIntelCellKey]bool {
	type tally struct{ here, there, cross int }
	type path struct {
		region int
		t      tally
	}
	var byBand [len(inScopeBandNames)][]*path
	paths := make(map[propIntelCellKey]*path, len(missing))
	for _, k := range missing {
		bi := inScopeBandIndex(k.band)
		ri, ok := regionIndex[region.Region(k.region)]
		if bi < 0 || !ok {
			continue
		}
		p := &path{region: ri}
		paths[k] = p
		byBand[bi] = append(byBand[bi], p)
	}
	area := newFromHereMatcher(squares, nil)
	regions := newRawRegionMemo()
	for i := range history {
		m := &history[i]
		if m.T < from || m.T > to {
			continue
		}
		bi := feedBandIndex(m.B)
		if bi < 0 || len(byBand[bi]) == 0 {
			continue
		}
		sl, rl := strings.TrimSpace(m.SL), strings.TrimSpace(m.RL)
		sIn, rIn := area.inArea(sl, ""), area.inArea(rl, "")
		beacon := m.Source == "wspr"
		if !sIn && !rIn && !beacon {
			continue
		}
		sr, rr := regions.get(sl), regions.get(rl)
		for _, p := range byBand[bi] {
			switch {
			case (sIn && rr == p.region) || (rIn && sr == p.region):
				p.t.cross++
			case !beacon:
			case sIn || rIn:
				p.t.here++
			case sr == p.region || rr == p.region:
				p.t.there++
			}
		}
	}
	out := map[propIntelCellKey]bool{}
	for k, p := range paths {
		out[k] = p.t.cross == 0 && p.t.here >= noShowBeaconMin && p.t.there >= noShowBeaconMin
	}
	return out
}

const noShowWorldSQL = `
	SELECT day_index, slot_of_day, spot_total
	FROM almanac_ingest_slots
	WHERE layer = $1
	  AND slot_of_day = ANY($2::int[])
	  AND day_index BETWEEN $3 AND $4`

// IngestTotals reads the world's PSKReporter totals for the slots and days.
func (s *dxPostgresStore) IngestTotals(ctx context.Context, slots []int, dayFrom, dayTo int64) (map[fromHereDaySlot]int64, error) {
	if s == nil || s.pool == nil {
		return nil, errNoFromHereStore
	}
	rows, err := s.pool.Query(ctx, noShowWorldSQL, almanacSeasonLayerPSKR, slots, dayFrom, dayTo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[fromHereDaySlot]int64{}
	for rows.Next() {
		var k fromHereDaySlot
		var n int64
		if err := rows.Scan(&k.Day, &k.Slot, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

// noShowSource is what the history comes from: Postgres, or a fake in tests.
type noShowSource interface {
	fromHereCountsSource
	IngestTotals(ctx context.Context, slots []int, dayFrom, dayTo int64) (map[fromHereDaySlot]int64, error)
}

// noShowStore returns the production source, nil without Postgres.
var noShowStore = func() noShowSource {
	if st, ok := fromHereSource().(*dxPostgresStore); ok && st != nil {
		return st
	}
	return nil
}

var noShowHistoryCache = newAsyncCache[*noShowHistory](128, 20*time.Second, "no-show history")

// noShowHistoryFor reads the half hours that evaluateNoShow needs at now: the
// two that the live window touches and the newest complete ones, for the
// history days and today. The entry changes when one of the half hours does.
func noShowHistoryFor(squares []string, now int64, wait time.Duration) *noShowHistory {
	src := noShowStore()
	if src == nil || len(squares) == 0 {
		return nil
	}
	newest := noShowNewestSlot(now)
	slotSet := map[int]bool{}
	for _, s := range fromHereWindowSegments(now, noShowWindowMinutes) {
		slotSet[s.Slot] = true
	}
	for i := int64(0); i < noShowSustainedSlots; i++ {
		slotSet[int((newest-i)%SlotsOfDay)] = true
	}
	slots := slices.Sorted(maps.Keys(slotSet))
	key := strings.Join(squares, ",") + "|" + itoa(int(newest))
	for _, s := range slots {
		key += "|" + itoa(s)
	}
	today := utcDayIndex(now)
	// The oldest half hour can lie on yesterday, and the live window can too.
	dayFrom := today - noShowHistoryDays - 1
	e := noShowHistoryCache.get(key, func(ctx context.Context) (*noShowHistory, error) {
		rows, _, err := src.FromHereCounts(ctx, squares, slots, dayFrom, today)
		if err != nil {
			return nil, err
		}
		world, err := src.IngestTotals(ctx, slots, dayFrom, today)
		if err != nil {
			return nil, err
		}
		return newNoShowHistory(rows, world), nil
	})
	if !e.wait(wait) {
		return nil
	}
	return e.val
}

// noShowSquares is the tested area: the 3×3 squares around the operator.
func noShowSquares(grid4 string) []string { return maidenhead.QTHSquares(grid4, true) }

// noShowRecovery is the recovery r at one square, with the far end of its
// Atlantic path. It is nil where no lasting effect of a storm was measured:
// everywhere but Europe from 50° and North America from 40° north.
func noShowRecovery(grid4 string, r *geomagRecovery) *geomagRecovery {
	_, y, ok := maidenhead.SquareXY(grid4)
	if r == nil || !ok {
		return nil
	}
	out := *r
	switch home, south := regionFromLocatorCached(grid4), y-90; {
	case home == region.EU && south >= 50:
		out.Region = string(region.NA)
	case home == region.NA && south >= 40:
		out.Region = string(region.EU)
	default:
		return nil
	}
	return &out
}
