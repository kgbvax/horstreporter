package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"horstreporter/internal/region"
)

// almanac_today.go holds what the agenda knows about today. The first half
// answers from the Almanac read whether a path was open in a given half hour
// of the last days. The second half reads the present: live reports of the
// last 30 minutes against the 14-day history of the no-show code. Both use
// the 3×3 squares around the operator, also when the list uses one square:
// one square gives too few reports for most openings.

// almanacNearLevel is the highest ring level of the 3×3 squares.
const almanacNearLevel = 1

// ---------------------------------------------------------------------------
// The last days
// ---------------------------------------------------------------------------

// almanacSeen is what is known about a path in one half hour.
type almanacSeen int8

const (
	almanacSeenUnknown almanacSeen = iota // the feed was down, or the day is not kept
	almanacSeenClosed
	almanacSeenOpen
)

// almanacFeedDays describes the feed on the last almanacMaskDays complete
// days, First being the oldest. Median is each slot's usual ingest total, by
// which the overlay judges its own days. With an SNR floor, Alive leaves out
// the days before the SNR collection; AliveAny is without that rule.
type almanacFeedDays struct {
	First    int64
	Alive    [almanacMaskDays]uint64
	AliveAny [almanacMaskDays]uint64
	Median   [almanacSlotsPerDay]float64
	// YesterdayLost: yesterday is a lost day, which the overlay cannot see.
	YesterdayLost bool
}

// almanacNear is yesterday (index 0) and today (1) at 3×3, from the overlay.
type almanacNear struct {
	today int64 // UTC day index, 0 = no data
	open  map[almanacLaneKey][2]uint64
	any   map[almanacLaneKey][2]uint64 // the same without an SNR floor
	feed  [2][almanacSlotsPerDay]int64
	// known: with an SNR floor, the day has SNR data.
	known [2]bool
}

// openBits marks the half hours of accumulator day di in which the 3×3
// squares had at least k spots in counts: a.openCounts() (at or above the
// floor, if there is one) or a.counts (all).
func (a *almanacAccum) openBits(counts []uint16, bi, ri, di int) (bits uint64) {
	for s := 0; s < almanacSlotsPerDay; s++ {
		n := 0
		for lv := 0; lv <= almanacNearLevel; lv++ {
			n += int(counts[a.countIdx(lv, bi, ri, di, s)])
		}
		if n >= almanacOpenMinSpotsPSKR {
			bits |= 1 << s
		}
	}
	return bits
}

func (a *almanacAccum) fillOpen3x3(lanes []almanacLane) {
	for i := range lanes {
		l := &lanes[i]
		for d := range l.Open3x3 {
			bi, ri, di := almanacBandIndex[l.Band], a.regIdx[l.Region], almanacWindowDays-almanacMaskDays+d
			l.Open3x3[d] = a.openBits(a.openCounts(), bi, ri, di)
			l.Any3x3[d] = a.openBits(a.counts, bi, ri, di)
		}
	}
}

func (a *almanacAccum) feedDays() almanacFeedDays {
	f := almanacFeedDays{
		First:         a.win.Today - almanacMaskDays,
		Median:        almanacFeedMedians(&a.ingest),
		YesterdayLost: a.lost[almanacWindowDays-1],
	}
	alive := almanacAliveMask(&a.ingest, &a.lost)
	for d := range f.Alive {
		di := almanacWindowDays - almanacMaskDays + d
		for s, ok := range alive[di] {
			if ok {
				f.AliveAny[d] |= 1 << s
			}
		}
		if a.tier < 0 || a.snrKnown(di) {
			f.Alive[d] = f.AliveAny[d]
		}
	}
	return f
}

func (a *almanacAccum) near() almanacNear {
	n := almanacNear{today: a.win.Today, open: map[almanacLaneKey][2]uint64{}, any: map[almanacLaneKey][2]uint64{}}
	for i := range n.feed {
		di := almanacWindowDays - 1 + i
		n.feed[i] = a.ingest[di]
		n.known[i] = a.tier < 0 || a.snrKnown(di)
	}
	for bi, band := range almanacInScopeBands {
		for ri, reg := range a.regions {
			days := func(counts []uint16) [2]uint64 {
				return [2]uint64{a.openBits(counts, bi, ri, almanacWindowDays-1), a.openBits(counts, bi, ri, almanacWindowDays)}
			}
			if bits := days(a.counts); bits != [2]uint64{} {
				n.any[almanacLaneKey{band, reg}] = bits
				n.open[almanacLaneKey{band, reg}] = days(a.openCounts())
			}
		}
	}
	return n
}

// almanacPathDays looks one lane up by absolute half hours (since 1970).
type almanacPathDays struct {
	typ   *almanacTypical
	lane  *almanacLane
	today *almanacToday // can be nil
	// any counts all spots, also when the list has an SNR floor.
	any bool
}

// at tells whether the path was open in half hour abs. The overlay answers for
// yesterday and today, because it is newer, the masks for the days before.
func (p almanacPathDays) at(abs int64) almanacSeen {
	day, s := abs/almanacSlotsPerDay, int(abs%almanacSlotsPerDay)
	days := &p.typ.Days
	key := almanacLaneKey{p.lane.Band, p.lane.Region}
	var alive, open bool
	if p.today != nil && p.today.near.today > 0 && (day == p.today.near.today || day == p.today.near.today-1) {
		n := &p.today.near
		i := int(day - n.today + 1)
		lost := i == 0 && days.YesterdayLost
		alive = (p.any || n.known[i]) && almanacIsAlive(n.feed[i][s], lost, days.Median[s])
		bits := n.open
		if p.any {
			bits = n.any
		}
		open = bits[key][i]>>s&1 == 1
	} else if d := day - days.First; days.First > 0 && d >= 0 && d < almanacMaskDays {
		aliveBits, openBits := &days.Alive, &p.lane.Open3x3
		if p.any {
			aliveBits, openBits = &days.AliveAny, &p.lane.Any3x3
		}
		alive = aliveBits[d]>>s&1 == 1
		open = openBits[d]>>s&1 == 1
	}
	switch {
	case !alive:
		return almanacSeenUnknown
	case open:
		return almanacSeenOpen
	}
	return almanacSeenClosed
}

// openInHour tells for each of the almanacJudgeDays days before the hour that
// starts at half hour abs whether the path was open in that hour. ok is false
// when the feed was down in one of the half hours.
func (p almanacPathDays) openInHour(abs int64) (days int, ok bool) {
	for i := int64(1); i <= almanacJudgeDays; i++ {
		a, b := p.at(abs-i*almanacSlotsPerDay), p.at(abs-i*almanacSlotsPerDay+1)
		if a == almanacSeenUnknown || b == almanacSeenUnknown {
			return 0, false
		}
		if a == almanacSeenOpen || b == almanacSeenOpen {
			days++
		}
	}
	return days, true
}

// daysOnTime counts the last days on which the path was open in the first
// usual hour of an opening that starts at half hour start. An earlier opening
// on such a day changes nothing (R22).
func (p almanacPathDays) daysOnTime(start int64) (int, bool) { return p.openInHour(start) }

// daysEndedEarly counts the last days on which the path was not open in the
// last usual hour of an opening that ends at half hour end (exclusive).
func (p almanacPathDays) daysEndedEarly(end int64) (int, bool) {
	open, ok := p.openInHour(end - 2)
	return almanacJudgeDays - open, ok
}

// openSince tells whether the path was open in some half hour from from until
// Unix second now. feedNow is the end of the live window: it covers a half
// hour that had not ended by then, so its low feed total means nothing.
func (p almanacPathDays) openSince(from, now, feedNow int64) almanacSeen {
	seen := almanacSeenClosed
	for abs := from; abs <= now/1800; abs++ {
		switch p.at(abs) {
		case almanacSeenOpen:
			return almanacSeenOpen
		case almanacSeenUnknown:
			if (abs+1)*1800 <= feedNow {
				seen = almanacSeenUnknown
			}
		}
	}
	return seen
}

// ---------------------------------------------------------------------------
// Now
// ---------------------------------------------------------------------------

// Status of the facts. Only ok shows them.
const (
	almanacFactsOK           = "ok"
	almanacFactsPending      = "pending"       // the history is still being read
	almanacFactsFeedLate     = "feed_late"     // the feed is more than 10 minutes late
	almanacFactsFeedLow      = "feed_low"      // far fewer reports than usual worldwide
	almanacFactsHistory      = "history"       // the history cannot be read
	almanacFactsShortHistory = "short_history" // fewer than 10 usable days
	almanacFactsRestart      = "restart"       // the live window has a hole after a restart
)

// almanacFacts is the present of one area. It is shared between requests:
// read only.
type almanacFacts struct {
	Status string
	At     int64 // end of the live window (feed time)
	LagSec int64
	Home   string // the operator's own region
	// Approximate: the place is only the center of a country.
	Approximate bool

	// live counts the reports that reach the signal floor, if there is one,
	// liveAny all of them.
	live       map[propIntelCellKey]int
	liveAny    map[propIntelCellKey]int
	bandFactor map[string]float64
	pathWeak   map[propIntelCellKey]bool
}

// almanacFactsInfo is the facts object of /api/almanac.
type almanacFactsInfo struct {
	Status string `json:"status"`
	// AsOf is the end of the 30-minute live window.
	AsOf           int64 `json:"as_of"`
	FeedLagSeconds int64 `json:"feed_lag_seconds"`
}

func (f *almanacFacts) usable() bool { return f != nil && f.Status == almanacFactsOK }

func (f *almanacFacts) info() *almanacFactsInfo {
	if f == nil {
		return nil
	}
	return &almanacFactsInfo{Status: f.Status, AsOf: f.At, FeedLagSeconds: f.LagSec}
}

// forPlace returns a copy that knows whether the place is approximate: the
// facts are cached by square, and two requests can reach it in two ways.
func (f *almanacFacts) forPlace(approximate bool) *almanacFacts {
	c := *f
	c.Approximate = approximate
	return &c
}

// almanacFactsInput is one moment of one area, as counts.
type almanacFactsInput struct {
	At     int64 // end of the live window (feed time)
	LagSec int64
	// CompleteFrom: the live history has no hole after this second.
	CompleteFrom int64
	History      *noShowHistory // nil: not readable
	Live         map[propIntelCellKey]int
	// LiveAtFloor counts only the reports at or above the signal floor; nil
	// without a floor. The factors always use Live, because the history has
	// no signal floor.
	LiveAtFloor map[propIntelCellKey]int
	LiveWorld   float64
	Home        string
}

// status checks what needs no history.
func (in *almanacFactsInput) status() string {
	switch {
	case in.LagSec > noShowMaxLagSec:
		return almanacFactsFeedLate
	case in.At-noShowWindowMinutes*60 < in.CompleteFrom:
		return almanacFactsRestart
	}
	return almanacFactsOK
}

// newAlmanacFacts judges one moment. It is pure: the no-show code and the
// replay call it with their own values.
func newAlmanacFacts(in almanacFactsInput) *almanacFacts {
	f := &almanacFacts{Status: in.status(), At: in.At, LagSec: in.LagSec, Home: in.Home}
	if f.Status != almanacFactsOK {
		return f
	}
	if in.History == nil {
		f.Status = almanacFactsHistory
		return f
	}
	segs := fromHereWindowSegments(in.At, noShowWindowMinutes)
	base := in.History.baseline(segs, utcDayIndex(in.At))
	if base.world > 0 && in.LiveWorld < noShowFeedMinShare*base.world {
		f.Status = almanacFactsFeedLow
		return f
	}
	if len(base.days) < noShowMinHistoryDays {
		f.Status = almanacFactsShortHistory
		return f
	}
	f.live, f.liveAny = in.Live, in.Live
	if in.LiveAtFloor != nil {
		f.live = in.LiveAtFloor
	}
	liveBand := map[string]int{}
	for k, n := range in.Live {
		if k.region != in.Home {
			liveBand[k.band] += n
		}
	}
	// Rounded here, so that the number shown is the number judged.
	f.bandFactor = map[string]float64{}
	for band, median := range in.History.bandMedians(segs, base.days, in.Home) {
		if median >= almanacBandMinMedian {
			f.bandFactor[band] = round2((float64(liveBand[band]) + almanacBandSmooth) / (median + almanacBandSmooth))
		}
	}
	f.pathWeak = make(map[propIntelCellKey]bool, len(base.median))
	for k, median := range base.median {
		f.pathWeak[k] = (float64(in.Live[k])+almanacPathSmooth)/(median+almanacPathSmooth) <= almanacWeakMax
	}
	return f
}

// scanAlmanacLive counts the PSKReporter reports of [from, to] between squares
// and each region per band, in the unit of dx_region_baseline_daily (as
// scanPropIntelV2WindowMode does for the profile pskr). atFloor counts those
// with an SNR of at least *floor; it is nil without a floor. One pass, no
// allocation per message.
func scanAlmanacLive(history []MQTTMessage, squares []string, from, to int64, floor *int) (all, atFloor map[propIntelCellKey]int) {
	allRegions := region.AllRegions()
	nRegions := len(allRegions)
	type tally struct{ all, atFloor int }
	counts := make([]tally, len(inScopeBandNames)*nRegions)
	minSNR := 0
	if floor != nil {
		minSNR = *floor
	}
	receiverSide := propIntelProfilesByName["pskr"].ReceiverSide
	area := newFromHereMatcher(squares, nil)
	regions := newRawRegionMemo()
	for i := range history {
		m := &history[i]
		if m.T < from || m.T > to || (m.Source != "" && m.Source != "mqtt") {
			continue
		}
		bi := feedBandIndex(m.B)
		if bi < 0 {
			continue
		}
		a, b := area.ends(m, receiverSide)
		for _, end := range [2]string{a, b} {
			if end == "" {
				continue
			}
			ri := regions.get(end)
			if ri < 0 {
				continue
			}
			c := &counts[bi*nRegions+ri]
			c.all++
			if m.RP >= minSNR {
				c.atFloor++
			}
		}
	}
	all = map[propIntelCellKey]int{}
	if floor != nil {
		atFloor = map[propIntelCellKey]int{}
	}
	for i, c := range counts {
		if c.all == 0 {
			continue
		}
		k := propIntelCellKey{band: inScopeBandNames[i/nRegions], region: string(allRegions[i%nRegions])}
		all[k] = c.all
		if floor != nil && c.atFloor > 0 {
			atFloor[k] = c.atFloor
		}
	}
	return all, atFloor
}

const (
	// almanacHistoryWait is a little longer than the timeout of the history
	// read itself, so a slow read never looks like a failed one.
	almanacHistoryWait = 21 * time.Second
	// almanacFactsTimeout also leaves time to wait for a free slot.
	almanacFactsTimeout = 40 * time.Second
)

var almanacFactsCache = newAsyncCache[*almanacFacts](256, almanacFactsTimeout, "almanac facts")

// almanacFactsSlots limits the evaluations of different areas that walk the
// live window at once.
var almanacFactsSlots = make(chan struct{}, 3)

// liveHistoryCompleteFrom is the second from which the live history has no
// hole: the start of the complete history or the end of the restart gap.
func liveHistoryCompleteFrom() int64 {
	return max(liveHistoryCompleteSince.Load(), liveHistoryGapEnd.Load())
}

// almanacLiveNow counts the live reports of one square from memory only, for
// the phone widget. ok is false when they cannot tell whether a path is open:
// the feed is late or has too few arrivals, or the window has a hole. It
// cannot check the world total, because its usual value is in Postgres.
func almanacLiveNow(grid4 string, wallNow int64) (live map[propIntelCellKey]int, ok bool) {
	lag, backed := pskrFeedLag.estimate(wallNow)
	if lag < feedLagApplyMinSec {
		lag = 0
	}
	in := almanacFactsInput{At: wallNow - lag, LagSec: lag, CompleteFrom: liveHistoryCompleteFrom()}
	if !backed || in.status() != almanacFactsOK {
		return nil, false
	}
	history, release := snapshotPropIntelHistory(in.At, noShowWindowMinutes)
	defer release()
	live, _ = scanAlmanacLive(history, noShowSquares(grid4), in.At-noShowWindowMinutes*60, in.At, nil)
	return live, true
}

// almanacFactsFor returns the facts of one square at wall-clock second wallNow
// for an SNR tier (-1 = any SNR), and pending when they are not there within
// wait. One evaluation is shared for noShowAnswerSec seconds.
func almanacFactsFor(grid4 string, tier int, wallNow int64, wait time.Duration) *almanacFacts {
	lag, _ := pskrFeedLag.estimate(wallNow)
	if lag < feedLagApplyMinSec {
		lag = 0
	}
	in := almanacFactsInput{
		At:           wallNow - min(lag, noShowMaxLagSec),
		LagSec:       lag,
		CompleteFrom: liveHistoryCompleteFrom(),
		Home:         string(regionFromLocatorCached(grid4)),
	}
	if in.status() != almanacFactsOK || noShowStore() == nil {
		return newAlmanacFacts(in)
	}
	key := strings.Join([]string{grid4, strconv.Itoa(tier), strconv.FormatInt(wallNow/noShowAnswerSec, 10)}, "|")
	e := almanacFactsCache.get(key, func(ctx context.Context) (*almanacFacts, error) {
		squares := noShowSquares(grid4)
		// The history first: a slow read must not hold a slot.
		in.History = noShowHistoryFor(squares, in.At, almanacHistoryWait)
		if in.History == nil {
			return newAlmanacFacts(in), nil
		}
		select {
		case almanacFactsSlots <- struct{}{}:
			defer func() { <-almanacFactsSlots }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		from := in.At - noShowWindowMinutes*60
		history, release := snapshotPropIntelHistory(in.At, noShowWindowMinutes)
		defer release()
		var floor *int
		if tier >= 0 {
			floor = &almanacSNRTierFloors[tier]
		}
		in.Live, in.LiveAtFloor = scanAlmanacLive(history, squares, from, in.At, floor)
		in.LiveWorld = noShowWorld.total(history, from, in.At)
		return newAlmanacFacts(in), nil
	})
	if e.wait(wait) {
		return e.val
	}
	status := almanacFactsPending
	if e.failed() && !errors.Is(e.err, context.DeadlineExceeded) {
		status = almanacFactsHistory
	}
	return &almanacFacts{Status: status, At: in.At, LagSec: lag, Home: in.Home}
}
