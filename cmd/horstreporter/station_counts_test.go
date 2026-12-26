package main

import (
	"fmt"
	"math/rand"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"horstreporter/internal/maidenhead"
)

// stationTestStart is a full half hour, 2026-12-01 08:00 UTC.
const stationTestStart = int64(1796112000)

func stationTestHub(msgs ...MQTTMessage) *Hub {
	return &Hub{clients: map[*Client]bool{}, history: msgs}
}

func stationReport(t int64, tx, txLoc, rx, rxLoc string) MQTTMessage {
	return MQTTMessage{T: t, B: "20m", MD: "FT8", SC: tx, SL: txLoc, RC: rx, RL: rxLoc, RP: -10}
}

func stationTestSums(t *testing.T, c *stationCounter, locator string, start int64) [clusterBandSlots]stationSums {
	t.Helper()
	got, ok := c.blockSums(stationBlockIndex(locator), start)
	if !ok {
		t.Fatalf("no sums for %s from %d", locator, start)
	}
	return got
}

var station20m = feedBandIndex("20m")

func TestStationCountsSumOfOneBlock(t *testing.T) {
	h := stationTestHub()
	for i, reports := range []int{1, 2, 5} {
		for k := 0; k < reports; k++ {
			h.history = append(h.history, stationReport(stationTestStart+int64(k)*300, fmt.Sprintf("XX%dAAA", i), "JO32", "N0CALL", "FN31"))
		}
	}
	c := newStationCounter()
	c.pass(h, stationTestStart+1800)
	got := stationTestSums(t, c, "JO32", stationTestStart)[station20m]
	if want := (stationSums{Stations: 3, Once: 1, Reports: 8}); got != want {
		t.Fatalf("sums = %+v, want %+v", got, want)
	}
	if n := float64(got.Reports-got.Once) / float64(got.Stations-got.Once); n != 3.5 {
		t.Fatalf("reports per counted station = %v, want 3.5", n)
	}
	if got := stationTestSums(t, c, "FN31", stationTestStart)[station20m]; got != (stationSums{Reporters: 1}) {
		t.Fatalf("receiver's block = %+v, want one reporting station", got)
	}
}

func TestStationCountsBothEndsInOneBlock(t *testing.T) {
	c := newStationCounter()
	// JN08 and JO53 are the corners of the block of JO32.
	c.pass(stationTestHub(stationReport(stationTestStart, "XX1AAA", "JN08", "N0CALL", "JO53")), stationTestStart+1800)
	want := stationSums{Stations: 1, Once: 1, Reports: 1, Reporters: 1}
	if got := stationTestSums(t, c, "JO32", stationTestStart)[station20m]; got != want {
		t.Fatalf("sums = %+v, want %+v", got, want)
	}
}

func TestStationCountsFilter(t *testing.T) {
	base := stationReport(stationTestStart, "XX1AAA", "JO32", "N0CALL", "FN31")
	for name, change := range map[string]func(*MQTTMessage){
		"wspr":                func(m *MQTTMessage) { m.Source, m.MD = "wspr", "WSPR" },
		"rbn":                 func(m *MQTTMessage) { m.Source, m.MD = "rbn", "CW" },
		"rbn FT8":             func(m *MQTTMessage) { m.Source = "rbn" },
		"no sender locator":   func(m *MQTTMessage) { m.SL = " " },
		"no receiver locator": func(m *MQTTMessage) { m.RL = "" },
		"other mode":          func(m *MQTTMessage) { m.MD = "JS8" },
		"band out of scope":   func(m *MQTTMessage) { m.B = "70cm" },
		"clock far ahead":     func(m *MQTTMessage) { m.T = stationTestStart + 1800 + 600 },
		"too old":             func(m *MQTTMessage) { m.T = stationTestStart - 3*3600 },
	} {
		c := newStationCounter()
		m := base
		change(&m)
		c.pass(stationTestHub(m), stationTestStart+1800)
		rows, ok := c.allSums(stationTestStart)
		minutes, _ := c.minuteReports(stationTestStart)
		if !ok || len(rows) != 0 || sumInts(minutes[:]) != 0 {
			t.Errorf("%s: rows = %+v, world = %d, want none", name, rows, sumInts(minutes[:]))
		}
	}
}

func TestStationCountsFoldCase(t *testing.T) {
	c := newStationCounter()
	c.pass(stationTestHub(
		stationReport(stationTestStart, "XX1AAA", "jo32KW", "N0CALL", "fn31"),
		stationReport(stationTestStart+60, "xx1aaa", "JO32", "N0CALL", "FN31"),
	), stationTestStart+1800)
	if got := stationTestSums(t, c, "JO32", stationTestStart)[station20m]; got != (stationSums{Stations: 1, Reports: 2}) {
		t.Fatalf("sums = %+v, want one station with 2 reports", got)
	}
}

func TestStationBlockIndex(t *testing.T) {
	seen := map[int]string{}
	for x := 0; x < 180; x++ {
		for y := 0; y < 180; y++ {
			loc := maidenhead.SquareXYToLocator(x, y)
			b := stationBlockIndex(loc)
			anchor, _ := maidenhead.ClusterAnchor(loc)
			if b < 0 || b >= stationBlockCount || stationBlockAnchor(b) != anchor {
				t.Fatalf("%s: block %d, want the one with anchor %s", loc, b, anchor)
			}
			seen[b] = anchor
		}
	}
	if len(seen) != stationBlockCount {
		t.Fatalf("%d blocks, want %d", len(seen), stationBlockCount)
	}
	if b := stationBlockIndex("ZZ99"); b != -1 {
		t.Fatalf("invalid locator: block %d", b)
	}
}

// randomStationHistory is out of order by up to jitter seconds and mixes all
// sources, modes and letter cases.
func randomStationHistory(rng *rand.Rand, n int, from, to, jitter int64) []MQTTMessage {
	locs := []string{"JO32", "jo32kw", "JO53", "JN08", "JO62", "FN31", "fn42", "PM95", " JO31 ", "", "ZZ99"}
	bands := []string{"20m", "40m", "2m", "70cm"}
	modes := []string{"FT8", "FT8", "FT4", "ft8", "CW", ""}
	sources := []string{"", "mqtt", "mqtt", "mqtt", "rbn", "wspr"}
	out := make([]MQTTMessage, n)
	for i := range out {
		out[i] = MQTTMessage{
			T:      from + (to-from)*int64(i)/int64(n) - rng.Int63n(jitter+1),
			B:      bands[rng.Intn(len(bands))],
			MD:     modes[rng.Intn(len(modes))],
			Source: sources[rng.Intn(len(sources))],
			SC:     fmt.Sprintf("XX%dAAA", rng.Intn(400)),
			RC:     fmt.Sprintf("N%dCALL", rng.Intn(150)),
			SL:     locs[rng.Intn(len(locs))],
			RL:     locs[rng.Intn(len(locs))],
		}
	}
	return out
}

// referenceStationSums counts a window from scratch, with strings and maps.
func referenceStationSums(msgs []MQTTMessage, start int64) (rows map[string]stationSums, world int) {
	type station struct{ block, band, call string }
	sent, made := map[station]int{}, map[station]int{}
	for _, m := range msgs {
		mode, band := strings.ToUpper(m.MD), normalizeBand(m.B)
		sl, rl := strings.ToUpper(strings.TrimSpace(m.SL)), strings.ToUpper(strings.TrimSpace(m.RL))
		if m.T < start || m.T >= start+1800 || m.Source == "rbn" || m.Source == "wspr" ||
			(mode != "FT8" && mode != "FT4" && mode != "") || sl == "" || rl == "" || inScopeBandIndex(band) < 0 {
			continue
		}
		world++
		if a, ok := maidenhead.ClusterAnchor(sl); ok {
			sent[station{a, band, m.SC}]++
		}
		if a, ok := maidenhead.ClusterAnchor(rl); ok {
			made[station{a, band, m.RC}]++
		}
	}
	rows = map[string]stationSums{}
	for k, n := range sent {
		s := rows[k.block+" "+k.band]
		s.Stations++
		s.Reports += n
		if n == 1 {
			s.Once++
		}
		rows[k.block+" "+k.band] = s
	}
	for k := range made {
		s := rows[k.block+" "+k.band]
		s.Reporters++
		rows[k.block+" "+k.band] = s
	}
	return rows, world
}

func checkStationSums(t *testing.T, c *stationCounter, msgs []MQTTMessage, start int64) {
	t.Helper()
	want, world := referenceStationSums(msgs, start)
	rows, ok := c.allSums(start)
	if !ok {
		t.Fatalf("window from %d is not held", start)
	}
	got := map[string]stationSums{}
	for _, r := range rows {
		got[stationBlockAnchor(r.Block)+" "+inScopeBandNames[r.Band]] = r.stationSums
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("window from %d:\n got %v\nwant %v", start, got, want)
	}
	minutes, _ := c.minuteReports(start)
	if sumInts(minutes[:]) != world {
		t.Fatalf("window from %d: world = %d, want %d", start, sumInts(minutes[:]), world)
	}
}

func TestStationCountsMatchReference(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	now := stationTestStart + 7*60 + 20
	msgs := randomStationHistory(rng, 20_000, now-76*60, now, 600)
	h, c := stationTestHub(), newStationCounter()
	// Many passes while the history grows and loses its front, as in production.
	for i := 0; i < len(msgs); {
		n := min(1+rng.Intn(700), len(msgs)-i)
		h.history = append(h.history, msgs[i:i+n]...)
		i += n
		c.pass(h, now-76*60+76*60*int64(i)/int64(len(msgs)))
		if len(h.history) > 9000 {
			h.dropFrontLocked(4000)
		}
	}
	for start := now/60*60 - 75*60; start+1800 <= now; start += 60 {
		checkStationSums(t, c, msgs, start)
	}
	// The window may end in the current minute, but not start before the kept ones.
	checkStationSums(t, c, msgs, now/60*60-29*60)
	if _, ok := c.allSums(now/60*60 - 76*60); ok {
		t.Fatal("a window that starts 76 minutes ago is not complete any more")
	}

	// The reports of a block are the ones the present regional count uses.
	start := stationTestStart - 1800
	k := areaIndexKey{clusterOK: true}
	k.cx, k.cy, _ = maidenhead.SquareXY("JN08")
	var regional [clusterBandSlots]int
	for i := range msgs {
		if msgs[i].T < start || msgs[i].T >= start+1800 {
			continue
		}
		if _, slot, n := k.classify(&msgs[i]); n > 0 {
			regional[slot] += n
		}
	}
	sent := stationTestSums(t, c, "JN08", start)
	for band := range regional {
		received := 0
		for i := range msgs {
			m := &msgs[i]
			if m.T >= start && m.T < start+1800 && sourceFeedsClusterBaseline(m.Source) && !isNonConditionsMode(m.MD) &&
				strings.TrimSpace(m.SL) != "" && feedBandIndex(m.B) == band && maidenhead.InCluster(strings.TrimSpace(m.RL), k.cx, k.cy) {
				received++
			}
		}
		if regional[band] != sent[band].Reports+received {
			t.Fatalf("%s: regional count %d, sent %d + received %d", inScopeBandNames[band], regional[band], sent[band].Reports, received)
		}
	}
}

func TestStationCountsSecondPassChangesNothing(t *testing.T) {
	now := stationTestStart + 1800
	msgs := randomStationHistory(rand.New(rand.NewSource(2)), 3000, stationTestStart, now, 60)
	h, c := stationTestHub(msgs...), newStationCounter()
	if n := c.pass(h, now); n != len(msgs) {
		t.Fatalf("first pass read %d messages, want %d", n, len(msgs))
	}
	if n := c.pass(h, now); n != 0 {
		t.Fatalf("second pass read %d messages, want 0", n)
	}
	checkStationSums(t, c, msgs, stationTestStart)
}

func TestStationCountsStartAgainAfterSwap(t *testing.T) {
	now := stationTestStart + 1800
	rng := rand.New(rand.NewSource(3))
	h, c := stationTestHub(randomStationHistory(rng, 2000, stationTestStart, now, 60)...), newStationCounter()
	c.pass(h, now)
	other := randomStationHistory(rng, 2500, stationTestStart, now, 60)
	h.replaceHistoryLocked(append([]MQTTMessage(nil), other...))
	c.pass(h, now)
	checkStationSums(t, c, other, stationTestStart)
}

func TestStationCountsNotReadyBeforeFirstPass(t *testing.T) {
	c := newStationCounter()
	c.advanceLocked((stationTestStart + 1800) / 60)
	if _, ok := c.blockSums(0, stationTestStart); ok {
		t.Fatal("sums before the first pass must not count as known")
	}
}

func TestStationCountsDropSilentStation(t *testing.T) {
	h, c := stationTestHub(stationReport(stationTestStart, "XX1AAA", "JO32", "N0CALL", "FN31")), newStationCounter()
	stations := func() (n int) {
		for _, b := range c.blocks {
			n += len(b)
		}
		return n
	}
	c.pass(h, stationTestStart+75*60)
	if stations() != 2 {
		t.Fatalf("after 75 minutes: %d stations, want 2", stations())
	}
	c.pass(h, stationTestStart+76*60)
	if stations() != 0 {
		t.Fatalf("after 76 minutes: %d stations, want 0", stations())
	}
}

// Run with -race: the counter reads zero-copy views while the ingest appends
// and the prune drops the front.
func TestStationCountsConcurrentWithIngest(t *testing.T) {
	h, c := stationTestHub(), newStationCounter()
	now := stationTestStart + 1800
	stop := make(chan struct{})
	var wg sync.WaitGroup
	loop := func(f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					f()
				}
			}
		}()
	}
	i := 0
	loop(func() {
		h.Lock()
		for k := 0; k < 50; k++ {
			h.history = append(h.history, stationReport(stationTestStart+int64(i%1800), fmt.Sprintf("XX%dAAA", i%200), "JO32", "N0CALL", "FN31"))
			i++
		}
		if len(h.history) > 4000 {
			h.dropFrontLocked(len(h.history) / 2)
		}
		h.Unlock()
	})
	loop(func() { c.pass(h, now) })
	loop(func() { c.blockSums(stationBlockIndex("JO32"), stationTestStart) })
	loop(func() { c.allSums(stationTestStart) })

	h.RLock()
	for len(h.history) < 100 {
		h.RUnlock()
		time.Sleep(time.Millisecond)
		h.RLock()
	}
	view := h.windowFromLocked(0)
	h.RUnlock()
	before := append([]MQTTMessage(nil), view...)
	time.Sleep(300 * time.Millisecond)
	close(stop)
	wg.Wait()
	for i := range view {
		if view[i] != before[i] {
			t.Fatalf("message %d of an old view changed", i)
		}
	}
}

func TestStationMinutesStayCompact(t *testing.T) {
	// 160 bytes is a Go allocation size class; one byte more costs 176.
	if s := unsafe.Sizeof(stationMinutes{}); s > 160 {
		t.Fatalf("stationMinutes is %d bytes, want at most 160", s)
	}
}

// BenchmarkStationCounter feeds 80 minutes at 2 million reports per hour, a
// busy hour of the real feed with about 25,000 station entries, in passes of
// 30 seconds. It reports the state size and the time of one such pass.
func BenchmarkStationCounter(b *testing.B) {
	const perPass, passes = 2_000_000 / 120, 160
	rng := rand.New(rand.NewSource(4))
	type end struct{ call, loc string }
	mk := func(n int, prefix string) []end {
		out := make([]end, n)
		for i := range out {
			out[i] = end{fmt.Sprintf("%s%dAA", prefix, i), maidenhead.SquareXYToLocator(rng.Intn(180), rng.Intn(180))}
		}
		return out
	}
	tx, rx := mk(7000, "XX"), mk(800, "N")
	heap := func() float64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return float64(m.HeapAlloc)
	}
	h := stationTestHub(make([]MQTTMessage, perPass)...)
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		b.StopTimer()
		c := newStationCounter()
		before := heap()
		var spent, slowest time.Duration
		for p := 0; p < passes; p++ {
			from := stationTestStart + int64(p)*30
			for i := range h.history { // nobody else reads this hub
				s, r := tx[rng.Intn(len(tx))], rx[rng.Intn(len(rx))]
				m := stationReport(from+int64(i*30/perPass), s.call, s.loc, r.call, r.loc)
				m.B = inScopeBandNames[(len(s.call)+int(s.loc[2])+rng.Intn(2)*3)%clusterBandSlots]
				h.history[i] = m
			}
			h.baseSeq += perPass
			c.lastSeq = h.baseSeq
			b.StartTimer()
			start := time.Now()
			c.pass(h, from+30)
			d := time.Since(start)
			b.StopTimer()
			spent += d
			slowest = max(slowest, d)
		}
		entries := 0
		for _, bl := range c.blocks {
			entries += len(bl)
		}
		b.ReportMetric((heap()-before)/1e6, "state-MB")
		b.ReportMetric(float64(entries), "stations")
		b.ReportMetric(float64(spent.Microseconds())/passes/1000, "ms/pass")
		b.ReportMetric(float64(slowest.Microseconds())/1000, "ms/slowest-pass")
		start := time.Now()
		c.allSums(stationTestStart + 45*60)
		b.ReportMetric(float64(time.Since(start).Microseconds())/1000, "ms/all-blocks")
		b.StartTimer()
	}
}
