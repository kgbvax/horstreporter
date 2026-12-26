package main

import (
	"context"
	"math"
	"slices"
	"strconv"
	"time"
)

// The band word from the reports per station.
//
// The word of dx_conditions compares all reports with their usual number, so a
// weekend with more operators reads "above" although nobody gets out better.
// This reading compares the sent reports per station near the operator
// (station_counts.go) with their median over the last weeks at the same time
// of day (station_store.go). Where that comparison is not possible, the entry
// says so and the clients keep the word from all reports.

const (
	// stationReadDays is how far back the counts are read, stationNormalDays
	// how many good days of them make the usual value. The difference replaces
	// lost days.
	stationReadDays   = 35
	stationNormalDays = fromHereNormalDays
	stationMinDays    = 10

	stationEnough        = 20 // counted stations for a word
	stationHigh          = 40 // usual number whose fall below stationEnough is at least a halving
	stationWeakReporters = 5  // stations that still report others on a weak band

	stationAboveRatio = 1.40
	stationBelowRatio = 0.71
	stationMoreRatio  = 1.25 // counted stations against their usual number
	stationFewerRatio = 0.80

	// stationOpenMinutes: the newest minutes of a live window can still be
	// empty, because the feed is normally a minute or two behind.
	stationOpenMinutes = 3
)

const (
	stationMeaningPerStation = "per_station"
	stationMeaningAllReports = "all_reports"

	stationReasonLearning    = "learning"
	stationReasonFewStations = "few_stations"
	stationReasonIncomplete  = "incomplete"

	// A per_station entry has one of these levels or above / normal / below.
	stationLevelWeak   = "weak"
	stationLevelTooFew = "too_few"

	stationNoteMore  = "more"
	stationNoteFewer = "fewer"
)

// stationWordLive switches the new word on for everybody. It stays off until
// the word has passed its test on ordinary days: then station_bands is not in
// any answer and each client shows its present word.
const stationWordLive = false

// stationWordOn is stationWordLive, a var for tests.
var stationWordOn = stationWordLive

// stationHistoryWait is how long a request waits for a cache miss. The read
// goes on and fills the cache for the next poll. A var for tests.
var stationHistoryWait = 500 * time.Millisecond

// stationBand is one entry of station_bands. With the meaning all_reports it
// has no number of stations: those would explain a word that is not theirs.
type stationBand struct {
	Band    string `json:"band"`
	Meaning string `json:"meaning"`
	Reason  string `json:"reason,omitempty"` // all_reports only
	Level   string `json:"level,omitempty"`  // per_station only
	// Ratio is PerStation / UsualPerStation; absent for weak and too_few.
	Ratio *float64 `json:"ratio,omitempty"`
	Note  string   `json:"note,omitempty"` // more | fewer stations than usual
	// GoodDays is the number of days behind the usual values.
	GoodDays        int      `json:"good_days"`
	PerStation      *float64 `json:"reports_per_station,omitempty"`
	UsualPerStation *float64 `json:"usual_reports_per_station,omitempty"`
	Stations        *int     `json:"stations,omitempty"` // heard at least twice
	UsualStations   *int     `json:"usual_stations,omitempty"`
	SentReports     *int     `json:"sent_reports,omitempty"` // of all stations
}

// counted is the number of stations that count: heard at least twice.
func (s stationSums) counted() int { return s.Stations - s.Once }

// perStation is the sent reports per counted station; ok is false without one.
func (s stationSums) perStation() (v float64, ok bool) {
	if s.counted() <= 0 {
		return 0, false
	}
	return float64(s.Reports-s.Once) / float64(s.counted()), true
}

// stationCoverage is a row of dx_station_halfhour_coverage.
type stationCoverage struct {
	Minutes int
	World   int64
}

// stationHistory holds the stored half hours of one block.
type stationHistory struct {
	Rows     map[fromHereDaySlot]*[clusterBandSlots]stationSums
	Coverage map[fromHereDaySlot]stationCoverage
}

func newStationHistory() *stationHistory {
	return &stationHistory{Rows: map[fromHereDaySlot]*[clusterBandSlots]stationSums{}, Coverage: map[fromHereDaySlot]stationCoverage{}}
}

func (h *stationHistory) add(k fromHereDaySlot, band int, s stationSums) {
	r := h.Rows[k]
	if r == nil {
		r = new([clusterBandSlots]stationSums)
		h.Rows[k] = r
	}
	r[band] = s
}

// goodDays returns the newest good days of a half hour before day, and the
// median world total of its complete days. A good day has 30 covered minutes
// and at least 60% of that median: with less, the feed was broken.
func (h *stationHistory) goodDays(slot int, day int64) (days []int64, world float64) {
	var full []int64
	var worlds []float64
	for d := day - 1; d >= day-stationReadDays; d-- {
		if c := h.Coverage[fromHereDaySlot{Day: d, Slot: slot}]; c.Minutes >= stationWindowMinutes {
			full = append(full, d)
			worlds = append(worlds, float64(c.World))
		}
	}
	world = medianOf(worlds)
	for _, d := range full {
		if len(days) < stationNormalDays && float64(h.Coverage[fromHereDaySlot{Day: d, Slot: slot}].World) >= noShowFeedMinShare*world {
			days = append(days, d)
		}
	}
	return days, world
}

// stationUsual is what is usual for one band in one window of the day.
type stationUsual struct {
	Days       int // good days
	NumberDays int // of these, the days that gave a number
	PerStation float64
	Stations   float64
	Reporters  float64
}

// usual returns the usual values of a window that ends on endDay. A window that
// touches two half hours gets the mean of both medians, weighted by time.
func (h *stationHistory) usual(segs []windowSegment, endDay int64) (out [clusterBandSlots]stationUsual, world float64) {
	for i, seg := range segs {
		days, w := h.goodDays(seg.Slot, endDay+seg.DayOffset)
		world += w * seg.Weight
		for b := range out {
			var number, stations, reporters []float64
			for _, d := range days {
				var s stationSums // a good day without a row had no station
				if r := h.Rows[fromHereDaySlot{Day: d, Slot: seg.Slot}]; r != nil {
					s = r[b]
				}
				if v, ok := s.perStation(); ok {
					number = append(number, v)
				}
				stations = append(stations, float64(s.counted()))
				reporters = append(reporters, float64(s.Reporters))
			}
			u := &out[b]
			if i == 0 {
				u.Days, u.NumberDays = len(days), len(number)
			}
			u.Days, u.NumberDays = min(u.Days, len(days)), min(u.NumberDays, len(number))
			u.PerStation += medianOf(number) * seg.Weight
			u.Stations += medianOf(stations) * seg.Weight
			u.Reporters += medianOf(reporters) * seg.Weight
		}
	}
	return out, world
}

// readStationBand is the state table of the band word: live sums and usual
// values in, one entry out. complete says that both can be trusted.
func readStationBand(band string, now stationSums, u stationUsual, complete bool) stationBand {
	out := stationBand{Band: band, Meaning: stationMeaningAllReports, GoodDays: u.Days}
	switch {
	case !complete:
		out.Reason = stationReasonIncomplete
		return out
	case u.Days < stationMinDays:
		out.Reason = stationReasonLearning
		return out
	case u.Stations < stationEnough:
		out.Reason = stationReasonFewStations
		return out
	case u.NumberDays < stationMinDays:
		out.Reason, out.GoodDays = stationReasonLearning, u.NumberDays
		return out
	}
	out.Meaning = stationMeaningPerStation
	stations, usualStations, sent, usualNumber := now.counted(), int(math.Round(u.Stations)), now.Reports, round1(u.PerStation)
	out.Stations, out.UsualStations, out.SentReports, out.UsualPerStation = &stations, &usualStations, &sent, &usualNumber
	if stations < stationEnough {
		out.Level = stationLevelTooFew
		if u.Stations >= stationHigh && now.Reporters >= stationWeakReporters {
			out.Level = stationLevelWeak
		}
		return out
	}
	number, _ := now.perStation()
	// The level follows the published ratio, so that the two never disagree.
	ratio := round2(number / u.PerStation)
	number = round1(number)
	out.Ratio, out.PerStation = &ratio, &number
	switch {
	case ratio >= stationAboveRatio:
		out.Level = activityLevelAbove
	case ratio <= stationBelowRatio:
		out.Level = activityLevelBelow
	default:
		out.Level = activityLevelNormal
	}
	switch v := float64(stations); {
	case v >= stationMoreRatio*u.Stations:
		out.Note = stationNoteMore
	case v <= stationFewerRatio*u.Stations:
		out.Note = stationNoteFewer
	}
	return out
}

// liveWindowComplete reports whether hub.history holds all reports of a live
// window: minutes are the reports of the world per minute from start. The
// newest ones may still be empty.
func liveWindowComplete(start int64, minutes []int) bool {
	for i, n := range minutes {
		if n == 0 && i < len(minutes)-stationOpenMinutes {
			return false
		}
	}
	end := start + int64(len(minutes))*60
	segs := liveSegments(start, end)
	return start >= liveHistoryCompleteSince.Load() && len(segs) == 1 && segs[0] == [2]int64{start, end}
}

// stationWindowStart is the first second of the live window at wall-clock
// second wallNow: 30 full minutes, up to where the feed is (feed_lag.go). It
// does not depend on the time range of a request.
func stationWindowStart(wallNow int64) int64 {
	end, _, _ := evalNowFor(wallNow, stationWindowMinutes)
	return (end/60 - stationWindowMinutes) * 60
}

// readStationBands returns the entry of each in-scope band for one block and
// the live window from start. hist is nil while the stored days are not
// readable.
func readStationBands(c *stationCounter, hist *stationHistory, block int, start int64) []stationBand {
	end := start + stationWindowMinutes*60
	live, okSums := c.blockSums(block, start)
	minutes, okMinutes := c.minuteReports(start)
	complete := hist != nil && okSums && okMinutes && liveWindowComplete(start, minutes[:])
	var usual [clusterBandSlots]stationUsual
	if hist != nil {
		var world float64
		usual, world = hist.usual(fromHereWindowSegments(end, stationWindowMinutes), utcDayIndex(end))
		complete = complete && float64(sumInts(minutes[:])) >= noShowFeedMinShare*world
	}
	out := make([]stationBand, 0, clusterBandSlots)
	for i, band := range inScopeBandNames {
		out = append(out, readStationBand(band, live[i], usual[i], complete))
	}
	return out
}

// stationBandsFor is station_bands for an operator's cluster (the block of the
// present word too), nil when the switch is off or the cluster is not known.
func stationBandsFor(on bool, cluster string, wallNow int64) []stationBand {
	block := stationBlockIndex(cluster)
	if !on || block < 0 {
		return nil
	}
	start := stationWindowStart(wallNow)
	hist := stationHistoryFor(stationBlockAnchor(block), start+stationWindowMinutes*60)
	return readStationBands(stationCounts, hist, block, start)
}

// stationHistorySource is what the usual values come from: Postgres, or a fake
// in tests.
type stationHistorySource interface {
	StationHistory(ctx context.Context, anchor string, slots []int, dayFrom, dayTo int64) (*stationHistory, error)
}

// stationHistoryStore returns the production source, nil without Postgres.
var stationHistoryStore = func() stationHistorySource {
	if st, ok := fromHereSource().(*dxPostgresStore); ok && st != nil {
		return st
	}
	return nil
}

// StationHistory reads the stored half hours of one block for one or two slots
// of the day, with their coverage.
func (s *dxPostgresStore) StationHistory(ctx context.Context, anchor string, slots []int, dayFrom, dayTo int64) (*stationHistory, error) {
	if s == nil || s.pool == nil {
		return nil, errNoFromHereStore
	}
	out := newStationHistory()
	rows, err := s.pool.Query(ctx, `
		SELECT day_index, slot_of_day, covered_minutes, world_reports
		FROM dx_station_halfhour_coverage
		WHERE slot_of_day = ANY($1::int[]) AND day_index BETWEEN $2 AND $3
	`, slots, dayFrom, dayTo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k fromHereDaySlot
		var c stationCoverage
		if err := rows.Scan(&k.Day, &k.Slot, &c.Minutes, &c.World); err != nil {
			return nil, err
		}
		out.Coverage[k] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// After the coverage: a half hour that is written between the two reads has
	// rows without coverage and is not used, never the other way round.
	rows, err = s.pool.Query(ctx, `
		SELECT day_index, slot_of_day, band, stations, stations_once, sent_reports, reporting_stations
		FROM dx_station_halfhour
		WHERE cluster_anchor = $1 AND slot_of_day = ANY($2::int[]) AND day_index BETWEEN $3 AND $4
	`, anchor, slots, dayFrom, dayTo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k fromHereDaySlot
		var band string
		var v stationSums
		if err := rows.Scan(&k.Day, &k.Slot, &band, &v.Stations, &v.Once, &v.Reports, &v.Reporters); err != nil {
			return nil, err
		}
		if b := inScopeBandIndex(band); b >= 0 {
			out.add(k, b, v)
		}
	}
	return out, rows.Err()
}

var stationHistoryCache = newAsyncCache[*stationHistory](256, 20*time.Second, "station history")

// stationHistoryFor reads the stored days for the half hours of the window that
// ends at end. nil: no store, or no answer within stationHistoryWait.
func stationHistoryFor(anchor string, end int64) *stationHistory {
	src := stationHistoryStore()
	if src == nil {
		return nil
	}
	today := utcDayIndex(end)
	var slots []int
	key := anchor + "|" + strconv.FormatInt(today, 10)
	for _, s := range fromHereWindowSegments(end, stationWindowMinutes) {
		slots = append(slots, s.Slot)
		key += "|" + strconv.Itoa(s.Slot)
	}
	e := stationHistoryCache.get(key, func(ctx context.Context) (*stationHistory, error) {
		// One day more for a window that began before midnight.
		return src.StationHistory(ctx, anchor, slots, today-stationReadDays-1, today-1)
	})
	if !e.wait(stationHistoryWait) {
		return nil
	}
	return e.val
}

// stationEntryFor finds the entry of a band, nil when there is none.
func stationEntryFor(entries []stationBand, band string) *stationBand {
	if i := slices.IndexFunc(entries, func(e stationBand) bool { return e.Band == band }); i >= 0 {
		return &entries[i]
	}
	return nil
}
