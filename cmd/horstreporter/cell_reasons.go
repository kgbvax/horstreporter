package main

import (
	"context"
	"hash/maphash"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"horstreporter/internal/maidenhead"
	"horstreporter/internal/region"
)

// Reasons for the empty cells of the from-here matrix (/api/prop_intel/v2 with
// reasons=1). An empty cell can mean a closed path, nobody at the far end, or
// too little to tell. Each reason needs its proof:
//
//   - closed: stations are active at both ends, no report of any source crosses,
//     also not from the squares around the area, and the path is usually almost
//     empty at this hour. Without the last condition half of such cells had a
//     report soon after.
//   - nobody: stations are active near the operator, and none in the region.
//
// The limits were measured on saved days, see TestCellReasonsReplay.

const (
	cellReasonClosed = "closed"
	cellReasonNobody = "nobody"

	cellMinStations    = 5   // active stations that make an end active
	cellMaxUsual       = 1.0 // usual reports per half hour, below: almost empty
	cellActiveMinutes  = 30  // span of the active stations
	cellSilentMinutes  = 60  // span without a report of any source
	cellCoveredMinutes = 45  // of these, minutes with a complete history
	cellCrossRadius    = liveAreaMaxRadius

	cellActivitySec = 20 // the shared walk is repeated after this many seconds

	cellRegionCount = 11 // len(region.AllRegions())
	cellNoRegion    = cellRegionCount
)

// cellReadWait is how long an answer waits for the usual values when everything
// else is ready. The reasons are an extra and must not hold back the matrix:
// the reads go on and fill the caches for the next poll. A var for tests.
var cellReadWait time.Duration

type cellReason struct {
	Band   string `json:"band"`
	Region string `json:"region"`
	Reason string `json:"reason"` // closed | nobody
}

// decideCellReason is the state table of an empty cell. near and far are the
// active stations at each end; crossed says that a report connected them,
// covered that the history can show it did not. usual is the usual number of
// reports per half hour, negative when it is not known.
func decideCellReason(near, far int, crossed, covered bool, usual float64, silent bool) string {
	switch {
	case near < cellMinStations:
		return ""
	case far == 0:
		return cellReasonNobody
	case far < cellMinStations || crossed || !covered || silent || usual < 0 || usual >= cellMaxUsual:
		return ""
	}
	return cellReasonClosed
}

// regionActivity is what is the same for every operator: how many stations were
// active per band and region, and how complete the reports are.
type regionActivity struct {
	now, from, head int64 // the active stations lie in [from, head], the feed's newest 30 minutes
	stations        [clusterBandSlots][cellRegionCount]int
	squares         map[uint16][]activeStationKey // the same stations by the square they were in
	pskrSquares     map[uint16][]activeStationKey // of these, the ones with a PSKReporter report
	world           float64                       // PSKReporter total of [from, head], unit of almanac_ingest_slots
	minutes         [cellSilentMinutes]int        // PSKReporter reports per full minute up to the clock
}

// activeStationKey is one station on one band. It can appear with more than one
// square or region, when its reports give different locators.
type activeStationKey struct {
	hash   uint64
	square uint16 // squareIndex
	band   uint8
	region uint8 // cellNoRegion for none
}

// squareIndex numbers the 32,400 grid squares.
func squareIndex(x, y int) uint16 { return uint16(x*180 + y) }

// eachSquare calls f with the index of each square of the block around the
// area's centre.
func (a *liveArea) eachSquare(radius int, f func(uint16)) {
	for x := max(0, a.x-radius); x <= min(179, a.x+radius); x++ {
		for y := max(0, a.y-radius); y <= min(179, a.y+radius); y++ {
			f(squareIndex(x, y))
		}
	}
}

var activeStationSeed = maphash.MakeSeed()

// activeStation is the key of a station, ok is false without a callsign or a
// square.
func activeStation(call, loc string, band, reg int, kb []byte) (k activeStationKey, ok bool) {
	b := appendUpperTrim(kb, call)
	x, y, ok := maidenhead.SquareXYFold(loc)
	if len(b) == 0 || !ok {
		return k, false
	}
	if reg < 0 {
		reg = cellNoRegion
	}
	return activeStationKey{hash: maphash.Bytes(activeStationSeed, b), square: squareIndex(x, y), band: uint8(band), region: uint8(reg)}, true
}

// countRegionActivity walks the window once. A station counts with each source
// and in each role.
func countRegionActivity(win historyWindow, head, now int64) *regionActivity {
	a := &regionActivity{now: now, from: head - cellActiveMinutes*60, head: head, squares: map[uint16][]activeStationKey{}, pskrSquares: map[uint16][]activeStationKey{}}
	firstMinute := now/60 - cellSilentMinutes
	regions := newRawRegionMemo()
	seen := make(map[activeStationKey]bool, 1<<15) // true with a PSKReporter report
	var kb [32]byte
	for i := range win.msgs {
		m := &win.msgs[i]
		pskr := isPSKRSource(m.Source)
		if i := m.T/60 - firstMinute; pskr && i >= 0 && i < cellSilentMinutes {
			a.minutes[i]++
		}
		if m.T < a.from || m.T > a.head {
			continue
		}
		band := feedBandIndex(m.B)
		if band < 0 {
			continue
		}
		sl, rl := strings.TrimSpace(m.SL), strings.TrimSpace(m.RL)
		sr, rr := regions.get(sl), regions.get(rl)
		if pskr {
			a.world += float64(regionBaselineKeyCount(sl, rl, sr, rr))
		}
		for _, end := range [2]struct {
			call, loc string
			reg       int
		}{{m.SC, sl, sr}, {m.RC, rl, rr}} {
			if k, ok := activeStation(end.call, end.loc, band, end.reg, kb[:0]); ok {
				seen[k] = seen[k] || pskr
			}
		}
	}
	inRegion := make(map[activeStationKey]struct{}, len(seen))
	for k, pskr := range seen {
		a.squares[k.square] = append(a.squares[k.square], k)
		if pskr {
			a.pskrSquares[k.square] = append(a.pskrSquares[k.square], k)
		}
		k.square = 0
		if _, dup := inRegion[k]; !dup && k.region != cellNoRegion {
			inRegion[k] = struct{}{}
			a.stations[k.band][k.region]++
		}
	}
	return a
}

// complete reports whether the 30 minutes of the active stations have all their
// reports.
func (a *regionActivity) complete() bool {
	first := cellSilentMinutes - cellActiveMinutes - int(a.now/60-a.head/60)
	if first < 0 {
		return false
	}
	return liveWindowComplete((a.head/60-cellActiveMinutes)*60, a.minutes[first:first+cellActiveMinutes])
}

// covered reports whether a silent hour would show in the history.
func (a *regionActivity) covered() bool {
	return stationCoveredMinutes((a.now/60-cellSilentMinutes)*60, a.minutes[:]) >= cellCoveredMinutes
}

// regionActivityMemo shares the walk between all requests of 20 seconds, like
// noShowWorldMemo. The result is never changed after it is stored.
type regionActivityMemo struct {
	mu  sync.Mutex
	key int64
	val *regionActivity
}

var sharedRegionActivity regionActivityMemo

func (m *regionActivityMemo) get(win historyWindow, head, now int64) *regionActivity {
	m.mu.Lock()
	defer m.mu.Unlock()
	if key := now / cellActivitySec; m.val == nil || key != m.key {
		m.key, m.val = key, countRegionActivity(win, head, now)
	}
	return m.val
}

func (m *regionActivityMemo) reset() {
	m.mu.Lock()
	m.val = nil
	m.mu.Unlock()
}

// areaActivity is what differs between operators.
type areaActivity struct {
	near    [clusterBandSlots]int                   // active stations in the operator's area
	nearIn  [clusterBandSlots][cellRegionCount]int  // the same stations by their region
	crossed [clusterBandSlots][cellRegionCount]bool // a report connects the 7x7 squares with the region
}

// anyNear reports whether a band has enough stations near the operator for a
// reason.
func (h *areaActivity) anyNear() bool {
	return slices.Max(h.near[:]) >= cellMinStations
}

// countNear counts the stations of the operator's area from the shared walk, so
// that they can be subtracted from the stations of their region.
func (h *areaActivity) countNear(area *liveArea, a *regionActivity) {
	seen, seenIn := map[activeStationKey]struct{}{}, map[activeStationKey]struct{}{}
	area.eachSquare(area.Radius, func(sq uint16) {
		for _, k := range a.squares[sq] {
			k.square = 0
			if _, dup := seenIn[k]; !dup && k.region != cellNoRegion {
				seenIn[k] = struct{}{}
				h.nearIn[k.band][k.region]++
			}
			k.region = 0
			if _, dup := seen[k]; !dup {
				seen[k] = struct{}{}
				h.near[k.band]++
			}
		}
	})
}

// squareCrossings holds, for one square, when the newest report that connects
// it with a region was made, per band.
type squareCrossings struct {
	newest int64
	at     [clusterBandSlots][cellRegionCount]uint32
}

// crossingLog holds the crossings of all squares. The 7x7 squares of an
// operator in Europe or North America have a quarter of the world's reports, so
// a walk over them for each request is too slow. The log reads each message
// once, for all operators. Its size depends on the number of active squares
// (about 0.6 kB each) and not on the number of operators.
type crossingLog struct {
	mu      sync.Mutex
	lastSeq uint64 // newest message that was read, 0 = none
	pruned  int64
	squares map[uint16]*squareCrossings
}

var sharedCrossings crossingLog

func (l *crossingLog) reset() {
	l.mu.Lock()
	l.lastSeq, l.pruned, l.squares = 0, 0, nil
	l.mu.Unlock()
}

func (l *crossingLog) noteLocked(loc string, band, reg int, t int64) {
	x, y, ok := maidenhead.SquareXYFold(loc)
	if !ok || reg < 0 {
		return
	}
	s := l.squares[squareIndex(x, y)]
	if s == nil {
		s = &squareCrossings{}
		l.squares[squareIndex(x, y)] = s
	}
	s.newest = max(s.newest, t)
	s.at[band][reg] = max(s.at[band][reg], uint32(t))
}

// crossed reads the messages of the window that are new, and returns which
// bands and regions a report of the silent span connects with the 7x7 squares.
func (l *crossingLog) crossed(win historyWindow, area *liveArea, now int64) (out [clusterBandSlots][cellRegionCount]bool) {
	since := now - cellSilentMinutes*60
	l.mu.Lock()
	defer l.mu.Unlock()
	// A window without sequence numbers, the first one, or a gap after a time
	// without requests: read all of it.
	if win.firstSeq == 0 || l.squares == nil || win.firstSeq > l.lastSeq+1 {
		l.squares, l.lastSeq, l.pruned = map[uint16]*squareCrossings{}, 0, now
		if win.firstSeq != 0 {
			l.lastSeq = win.firstSeq - 1
		}
	}
	next := 0
	if win.firstSeq != 0 {
		next = int(l.lastSeq + 1 - win.firstSeq)
	}
	regions := newRawRegionMemo()
	for i := next; i < len(win.msgs); i++ {
		m := &win.msgs[i]
		band := feedBandIndex(m.B)
		if m.T < since || band < 0 {
			continue
		}
		sl, rl := strings.TrimSpace(m.SL), strings.TrimSpace(m.RL)
		l.noteLocked(sl, band, regions.get(rl), m.T)
		l.noteLocked(rl, band, regions.get(sl), m.T)
	}
	if win.firstSeq != 0 {
		l.lastSeq = max(l.lastSeq, win.firstSeq+uint64(len(win.msgs))-1)
	}
	if now-l.pruned >= 600 {
		l.pruned = now
		for k, s := range l.squares {
			if s.newest < since {
				delete(l.squares, k)
			}
		}
	}
	area.eachSquare(cellCrossRadius, func(sq uint16) {
		s := l.squares[sq]
		if s == nil || s.newest < since {
			return
		}
		for b := range s.at {
			for r, t := range s.at[b] {
				if int64(t) >= since {
					out[b][r] = true
				}
			}
		}
	})
	return out
}

func newAreaActivity(win historyWindow, area *liveArea, a *regionActivity, log *crossingLog) *areaActivity {
	h := &areaActivity{}
	if h.countNear(area, a); h.anyNear() {
		h.crossed = log.crossed(win, area, a.now)
	}
	return h
}

// cellReasonsAt decides every band and region without a report. cells holds the
// paths the client gets, true for a silent one. usual returns the usual reports
// per half hour, negative when they are not known.
func cellReasonsAt(here *areaActivity, a *regionActivity, cells map[propIntelCellKey]bool, usual func(propIntelCellKey) float64) []cellReason {
	out := []cellReason{}
	covered := a.covered()
	for b, band := range inScopeBandNames {
		if here.near[b] < cellMinStations {
			continue
		}
		for r, reg := range region.AllRegions() {
			k := propIntelCellKey{band: band, region: string(reg)}
			silent, present := cells[k]
			if present && !silent {
				continue
			}
			far := a.stations[b][r] - here.nearIn[b][r]
			if reason := decideCellReason(here.near[b], far, here.crossed[b][r], covered, usual(k), silent); reason != "" {
				out = append(out, cellReason{Band: band, Region: string(reg), Reason: reason})
			}
		}
	}
	return out
}

// cellReasonArea is the operator's area for the reasons: the live area of the
// matrix, or the 3x3 squares around a callsign with a known square. nil when the
// square is not known or the area is wider than the 7x7 squares of the test.
func cellReasonArea(qth string, surroundings bool, area *liveArea) *liveArea {
	if area != nil {
		if area.Radius > cellCrossRadius {
			return nil
		}
		return area
	}
	radius := 0
	if surroundings || !maidenhead.IsLocator(qth) {
		radius = 1
	}
	grid4 := noShowGrid(qth)
	x, y, ok := maidenhead.SquareXY(grid4)
	if !ok {
		return nil
	}
	return &liveArea{Centre: grid4, BaseRadius: radius, Radius: radius, x: x, y: y}
}

func (a *liveArea) squares() []string {
	if a.Radius == 0 {
		return []string{a.Centre}
	}
	return maidenhead.SquaresWithinRings(a.Centre, a.Radius)
}

// cellReasonsRequest is one request whose reads are on the way.
type cellReasonsRequest struct {
	activity   *regionActivity
	here       *areaActivity
	this, next func(time.Duration) *fromHereNormals
	usualWorld func(time.Duration) float64
}

// currentRegionActivity is the shared walk for now, with the history that it
// read. nil when the feed is late or broken, or when reports of the last 30
// minutes are missing: silence then proves nothing.
func currentRegionActivity(wallNow int64) (*regionActivity, historyWindow) {
	// evalNowFor reports a broken feed as on time, so ask the tracker.
	lag, measured := pskrFeedLag.estimate(wallNow)
	if !measured || lag > noShowMaxLagSec {
		return nil, historyWindow{}
	}
	if lag < feedLagApplyMinSec {
		lag = 0
	}
	win := snapshotHubHistoryWindowSeq(wallNow, cellSilentMinutes)
	activity := sharedRegionActivity.get(win, wallNow-lag, wallNow)
	if !activity.complete() {
		return nil, win
	}
	return activity, win
}

// startCellReasons does what needs no database and starts the reads, only when
// the request can get a reason. nil when the server cannot judge: the feed is
// late or broken, reports of the last 30 minutes are missing, or the operator's
// square is not known. Call it before the wait for the normals of the matrix,
// so that both reads run at the same time.
func startCellReasons(qth string, surroundings bool, requested *liveArea, wallNow int64) *cellReasonsRequest {
	area := cellReasonArea(normalizeQTHToken(qth), surroundings, requested)
	if area == nil {
		return nil
	}
	activity, win := currentRegionActivity(wallNow)
	if activity == nil {
		return nil
	}
	q := &cellReasonsRequest{activity: activity, here: newAreaActivity(win, area, activity, &sharedCrossings)}
	if q.here.anyNear() {
		// Both half hours of the usual values, and the usual world total.
		squares, halfHour := area.squares(), wallNow-wallNow%1800
		q.this = startFromHereNormals(squares, halfHour+1800, 30)
		q.next = startFromHereNormals(squares, halfHour+3600, 30)
		q.usualWorld = startUsualWorldTotal(activity.head, cellActiveMinutes)
	}
	return q
}

// finish returns the reasons for the cells of the answer, nil when the server
// cannot judge. A read that is not over yet counts as not known.
func (q *cellReasonsRequest) finish(cells []propIntelV2Cell) *[]cellReason {
	if q == nil {
		return nil
	}
	if !q.here.anyNear() {
		return &[]cellReason{}
	}
	usualWorld := q.usualWorld(cellReadWait)
	if usualWorld <= 0 || q.activity.world < noShowFeedMinShare*usualWorld {
		return nil
	}
	present := make(map[propIntelCellKey]bool, len(cells))
	for i := range cells {
		present[propIntelCellKey{band: cells[i].Band, region: cells[i].Region}] = cells[i].Silent
	}
	out := cellReasonsAt(q.here, q.activity, present, usualPathReports(q.this(cellReadWait), q.next(cellReadWait)))
	return &out
}

// usualPathReports is the larger of the usual numbers of this and the next half
// hour, negative when one of them is not known.
func usualPathReports(this, next *fromHereNormals) func(propIntelCellKey) float64 {
	known := this != nil && next != nil && min(this.SampleDays, next.SampleDays) >= noShowMinHistoryDays
	return func(k propIntelCellKey) float64 {
		if !known {
			return -1
		}
		return max(this.ByCell[k].Expected, next.ByCell[k].Expected)
	}
}

var worldTotalsCache = newAsyncCache[map[fromHereDaySlot]int64](8, 20*time.Second, "world totals")

// startUsualWorldTotal starts the read of the median PSKReporter total of the
// window that ends at end. The result waits for it, 0 when it is not known.
func startUsualWorldTotal(end int64, minutes int) func(wait time.Duration) float64 {
	src := noShowStore()
	if src == nil {
		return func(time.Duration) float64 { return 0 }
	}
	segs, today := fromHereWindowSegments(end, minutes), utcDayIndex(end)
	key := strconv.FormatInt(today, 10)
	var slots []int
	for _, s := range segs {
		slots = append(slots, s.Slot)
		key += "|" + strconv.Itoa(s.Slot)
	}
	e := worldTotalsCache.get(key, func(ctx context.Context) (map[fromHereDaySlot]int64, error) {
		return src.IngestTotals(ctx, slots, today-noShowHistoryDays-1, today-1)
	})
	return func(wait time.Duration) float64 {
		if !e.wait(wait) {
			return 0
		}
		_, median := worldBaseline(e.val, segs, today)
		return median
	}
}
