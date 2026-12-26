package main

import (
	"hash/maphash"
	"strings"
	"sync"
	"time"

	"horstreporter/internal/maidenhead"
)

// Station counts per 6x6 block and band.
//
// Whether a band does well for the stations near an operator needs the reports
// per transmitting station, not the total alone: more operators on the air also
// give more reports. Counts of distinct stations cannot be added or scaled
// across time, so the counter keeps, per block, band, role and station, the
// reports of each minute. A live window and a closed half hour
// (station_store.go) are then both a sum over 30 such minutes and count in the
// same way.
//
// The ingest path stays untouched: one goroutine reads the new messages of
// hub.history by sequence number, like callLocatorWalker. The filter is that of
// the regional count (areaIndexKey.classify).
//
// A report counts in the minute of its own time, not of its arrival.

const (
	stationWindowMinutes = 30
	// stationKeepMinutes is how far back a sum may start. A half hour is closed
	// 15 to 40 minutes after its end (up to 70 minutes back) and the live window
	// of a late feed starts up to 60 minutes back.
	stationKeepMinutes = 75
	// stationFutureMinutes admits the clock differences of reporters. A report
	// dated later than that is left out, else one bad clock would push the
	// whole ring forward.
	stationFutureMinutes = 1
	// stationRingMinutes: the minute before the kept ones is still there while
	// the current minute has just started.
	stationRingMinutes = stationKeepMinutes + stationFutureMinutes + 2

	stationBlocksPerAxis = 180 / maidenhead.ClusterSide
	stationBlockCount    = stationBlocksPerAxis * stationBlocksPerAxis

	stationWalkInterval = 30 * time.Second
)

// Roles of a station in a report.
const (
	stationTx = iota // was heard
	stationRx        // reported others
)

// stationKey names a station within a block. The callsign is only kept as a
// hash: nothing here needs to know who it is.
type stationKey struct {
	hash uint64
	kind uint8 // band index * 2 + role
}

// stationMinutes holds the reports of one station, indexed by unix minute
// modulo the ring length.
type stationMinutes struct {
	n    [stationRingMinutes]uint16
	last int32 // newest minute with a report
}

// stationSums are the counts of one block and band over a window. The reports
// per station are (Reports-Once)/(Stations-Once): a station that was heard only
// once says little, and a single receiver can add many of them.
type stationSums struct {
	Stations  int // stations that were heard
	Once      int // of these, the ones with exactly one report
	Reports   int // reports of these stations
	Reporters int // stations that reported others
}

// stationBlockSums is one block and band of a sum over all blocks.
type stationBlockSums struct {
	Block int // index, see stationBlockAnchor
	Band  int // index into inScopeBandNames
	stationSums
}

type stationCounter struct {
	// Used by pass only, which runs on one goroutine.
	lastSeq uint64
	swaps   uint64

	seed maphash.Seed

	mu     sync.Mutex
	head   int64 // newest minute of the ring
	blocks [stationBlockCount]map[stationKey]*stationMinutes
	world  [stationRingMinutes]int32 // reports that pass the filter, all blocks
	// ready is false until the first pass over a history has finished: sums
	// before that miss reports.
	ready bool
}

func newStationCounter() *stationCounter {
	return &stationCounter{seed: maphash.MakeSeed()}
}

// stationCounts is the counter of the running process.
var stationCounts = newStationCounter()

// stationBlockIndex returns the index of the 6x6 block that holds a locator in
// any letter case, or -1.
func stationBlockIndex(locator string) int {
	x, y, ok := maidenhead.SquareXYFold(locator)
	if !ok {
		return -1
	}
	ax, ay := maidenhead.ClusterAnchorXY(x, y)
	return ax/maidenhead.ClusterSide*stationBlocksPerAxis + ay/maidenhead.ClusterSide
}

// stationBlockAnchor is the anchor square of a block index, the same text as
// dx_baseline_cluster.cluster_anchor.
func stationBlockAnchor(block int) string {
	return maidenhead.SquareXYToLocator(block/stationBlocksPerAxis*maidenhead.ClusterSide, block%stationBlocksPerAxis*maidenhead.ClusterSide)
}

// pass counts the history messages appended since the last pass and forgets
// what is too old. After the history was swapped it starts from nothing. It
// returns how many messages it read.
func (c *stationCounter) pass(h *Hub, now int64) int {
	h.RLock()
	high, swaps := h.highSeqLocked(), h.swaps
	idx := 0
	if swaps == c.swaps && c.lastSeq > h.baseSeq {
		idx = int(c.lastSeq - h.baseSeq)
	}
	view := h.windowFromLocked(idx)
	h.RUnlock()

	c.mu.Lock()
	if swaps != c.swaps {
		c.clearLocked()
	}
	c.advanceLocked(now / 60)
	c.mu.Unlock()
	c.lastSeq, c.swaps = high, swaps

	// Batches, so that a reader of the counts only ever waits for one.
	const batch = 4096
	var kb [64]byte
	for start := 0; start < len(view); start += batch {
		end := min(start+batch, len(view))
		c.mu.Lock()
		for i := start; i < end; i++ {
			c.addLocked(&view[i], kb[:0])
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	c.ready = true
	c.mu.Unlock()
	return len(view)
}

func (c *stationCounter) clearLocked() {
	clear(c.blocks[:])
	clear(c.world[:])
	c.head = 0
	c.ready = false
}

// advanceLocked moves the ring to the current minute, empties the minutes it
// enters and drops the stations without a report in the kept minutes.
func (c *stationCounter) advanceLocked(nowMinute int64) {
	head := nowMinute + stationFutureMinutes
	if head <= c.head {
		return
	}
	from := max(c.head+1, head-stationRingMinutes+1)
	c.head = head
	for m := from; m <= head; m++ {
		c.world[m%stationRingMinutes] = 0
	}
	for b, stations := range c.blocks {
		for k, s := range stations {
			if nowMinute-int64(s.last) > stationKeepMinutes {
				delete(stations, k)
				continue
			}
			for m := from; m <= head; m++ {
				s.n[m%stationRingMinutes] = 0
			}
		}
		if len(stations) == 0 {
			c.blocks[b] = nil // a map keeps its size when its keys go
		}
	}
}

func (c *stationCounter) addLocked(m *MQTTMessage, kb []byte) {
	minute := m.T / 60
	if minute > c.head || minute <= c.head-stationRingMinutes {
		return
	}
	sl, rl := strings.TrimSpace(m.SL), strings.TrimSpace(m.RL)
	if sl == "" || rl == "" || !sourceFeedsClusterBaseline(m.Source) || isNonConditionsMode(m.MD) {
		return
	}
	band := feedBandIndex(m.B)
	if band < 0 {
		return
	}
	c.world[minute%stationRingMinutes]++
	c.addStationLocked(stationBlockIndex(sl), band, stationTx, appendUpperTrim(kb, m.SC), minute)
	c.addStationLocked(stationBlockIndex(rl), band, stationRx, appendUpperTrim(kb, m.RC), minute)
}

func (c *stationCounter) addStationLocked(block, band, role int, call []byte, minute int64) {
	if block < 0 || len(call) == 0 {
		return
	}
	k := stationKey{hash: maphash.Bytes(c.seed, call), kind: uint8(band*2 + role)}
	s := c.blocks[block][k]
	if s == nil {
		s = &stationMinutes{}
		if c.blocks[block] == nil {
			c.blocks[block] = make(map[stationKey]*stationMinutes)
		}
		c.blocks[block][k] = s
	}
	if n := &s.n[minute%stationRingMinutes]; *n < 1<<16-1 {
		*n++
	}
	s.last = max(s.last, int32(minute))
}

// holdsLocked reports whether the ring still has the whole window that starts
// at unix second start.
func (c *stationCounter) holdsLocked(start int64) bool {
	return c.ready && start/60 >= c.head-stationFutureMinutes-stationKeepMinutes && start/60+stationWindowMinutes-1 <= c.head
}

func (c *stationCounter) blockSumsLocked(block int, startMinute int64) (out [clusterBandSlots]stationSums) {
	for k, s := range c.blocks[block] {
		if int64(s.last) < startMinute {
			continue
		}
		n := 0
		for m := startMinute; m < startMinute+stationWindowMinutes; m++ {
			n += int(s.n[m%stationRingMinutes])
		}
		if n == 0 {
			continue
		}
		o := &out[k.kind/2]
		if k.kind%2 == stationRx {
			o.Reporters++
			continue
		}
		o.Stations++
		o.Reports += n
		if n == 1 {
			o.Once++
		}
	}
	return out
}

// blockSums sums the 30 minutes from unix second start (a full minute) for one
// block, per in-scope band. ok is false when the counter does not hold these
// minutes. Whether the reports of these minutes are complete is a question for
// minuteReports and the restart gap.
func (c *stationCounter) blockSums(block int, start int64) (out [clusterBandSlots]stationSums, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if block < 0 || block >= stationBlockCount || !c.holdsLocked(start) {
		return out, false
	}
	return c.blockSumsLocked(block, start/60), true
}

// allSums is blockSums for every block and band with a station.
func (c *stationCounter) allSums(start int64) (rows []stationBlockSums, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.holdsLocked(start) {
		return nil, false
	}
	for block := range c.blocks {
		if c.blocks[block] == nil {
			continue
		}
		for band, s := range c.blockSumsLocked(block, start/60) {
			if s.Stations > 0 || s.Reporters > 0 {
				rows = append(rows, stationBlockSums{Block: block, Band: band, stationSums: s})
			}
		}
	}
	return rows, true
}

// minuteReports returns the reports of the whole world in each of the 30
// minutes from unix second start.
func (c *stationCounter) minuteReports(start int64) (out [stationWindowMinutes]int, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.holdsLocked(start) {
		return out, false
	}
	for i := range out {
		out[i] = int(c.world[(start/60+int64(i))%stationRingMinutes])
	}
	return out, true
}

// runStationCounts counts forever and hands the closed half hours to q, which
// is nil without Postgres.
func runStationCounts(h *Hub, c *stationCounter, q *stationHalfHourQueue) {
	var closer stationHalfHourCloser
	for {
		now := time.Now().Unix()
		c.pass(h, now)
		if q != nil {
			for _, hh := range closer.due(c, now, stationFeedLag(now)) {
				q.put(hh)
			}
		}
		time.Sleep(stationWalkInterval)
	}
}
