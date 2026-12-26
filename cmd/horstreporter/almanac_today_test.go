package main

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"horstreporter/internal/region"
)

// ---------------------------------------------------------------------------
// The last days
// ---------------------------------------------------------------------------

// nearPath reads f for JO32 and returns the lookup of 20m to NA.
func nearPath(t *testing.T, f *fakeAggStore, tier int) almanacPathDays {
	t.Helper()
	acc, err := readAlmanacAccum(context.Background(), f, "JO32", almanacWindowFor(aggTestNow.Unix()), false, tier)
	if err != nil {
		t.Fatal(err)
	}
	typ := computeAlmanacTypical(acc)
	if typ.Radius != 0 {
		t.Fatalf("radius %d, want a list of one square", typ.Radius)
	}
	for i := range typ.Lanes {
		if typ.Lanes[i].Band == "20m" && typ.Lanes[i].Region == "NA" {
			return almanacPathDays{typ: typ, lane: &typ.Lanes[i], today: acc.today(typ.Radius)}
		}
	}
	t.Fatal("no lane 20m/NA")
	return almanacPathDays{}
}

func nearWorld() *fakeAggStore {
	f := newAggWorld()
	win := almanacWindowFor(aggTestNow.Unix())
	f.activeAllBands("JO32", win.Start, win.Today, allSlots())
	return f
}

func TestAlmanacNearLookup(t *testing.T) {
	f := nearWorld()
	today := aggToday()
	// One report in the center and one beside it: on a folded day, yesterday
	// and today.
	for _, d := range []int64{today - 5, today - 1, today} {
		f.add("JO32", "20m", "NA", d, 20, 1)
		f.add("JO33", "20m", "NA", d, 20, 1)
	}
	f.add("JO34", "20m", "NA", today-4, 20, 9) // two squares away
	p := nearPath(t, f, -1)
	for d, want := range map[int64]almanacSeen{
		today - 7: almanacSeenUnknown, // not kept
		today - 6: almanacSeenClosed,
		today - 5: almanacSeenOpen,
		today - 4: almanacSeenClosed,
		today - 1: almanacSeenOpen,
		today:     almanacSeenOpen,
		today + 1: almanacSeenUnknown,
	} {
		if got := p.at(d*48 + 20); got != want {
			t.Errorf("day %+d: %d, want %d", d-today, got, want)
		}
	}
	if p.lane.N[20] != 0 {
		t.Errorf("the list counts one square: n=%d", p.lane.N[20])
	}
	if p.today.openNow("20m", "NA", 20) {
		t.Error("open_today keeps the squares of the list")
	}
}

func TestAlmanacNearUnknownDays(t *testing.T) {
	f := nearWorld()
	today := aggToday()
	f.lost[today-1] = true
	f.lost[today-3] = true
	p := nearPath(t, f, -1)
	for _, d := range []int64{today - 1, today - 3} {
		if got := p.at(d*48 + 20); got != almanacSeenUnknown {
			t.Errorf("lost day %+d: %d", d-today, got)
		}
	}
	// With a signal floor, days before the SNR collection say nothing.
	f = nearWorld()
	f.snrSince, f.hasSNRSince = today, true
	f.addSNR("JO32", "20m", "NA", today, 20, 2, -5)
	f.addSNR("JO32", "20m", "NA", today, 21, 2, -12)
	f.addSNR("JO32", "20m", "NA", today-2, 20, 2, -12)
	p = nearPath(t, f, 2) // −10 dB
	for abs, want := range map[int64]almanacSeen{
		(today-1)*48 + 20: almanacSeenUnknown,
		(today-2)*48 + 20: almanacSeenUnknown,
		today*48 + 20:     almanacSeenOpen,
		today*48 + 21:     almanacSeenClosed,
	} {
		if got := p.at(abs); got != want {
			t.Errorf("half hour %+d with a floor: %d, want %d", abs-today*48, got, want)
		}
	}
	// The judgment counts all reports, also on those days.
	p.any = true
	for abs, want := range map[int64]almanacSeen{
		(today-1)*48 + 20: almanacSeenClosed,
		(today-2)*48 + 20: almanacSeenOpen,
		today*48 + 20:     almanacSeenOpen,
		today*48 + 21:     almanacSeenOpen,
	} {
		if got := p.at(abs); got != want {
			t.Errorf("half hour %+d, all reports: %d, want %d", abs-today*48, got, want)
		}
	}
}

func TestAlmanacDaysOnTime(t *testing.T) {
	today := aggToday()
	add := func(f *fakeAggStore, slot int, back ...int64) {
		for _, b := range back {
			f.add("JO32", "20m", "NA", today-b, slot, 2)
		}
	}
	onTime := func(f *fakeAggStore, start int64) (int, bool) { return nearPath(t, f, -1).daysOnTime(start) }

	f := nearWorld()
	add(f, 29, 1, 3, 5) // 14:30
	if n, ok := onTime(f, today*48+28); !ok || n != 3 {
		t.Errorf("open in the second half hour of 14:00 on 3 days: %d %v", n, ok)
	}

	f = nearWorld()
	add(f, 26, 1, 2, 3, 4, 5) // 13:00
	if n, ok := onTime(f, today*48+28); !ok || n != 0 {
		t.Errorf("open only before the start: %d %v", n, ok)
	}

	f = nearWorld()
	add(f, 29, 1, 2, 3, 4, 5)
	f.ingest[aggIngestKey{today - 3, 28, almanacSeasonLayerPSKR}] = 0
	if n, ok := onTime(f, today*48+28); ok {
		t.Errorf("the feed was down on one day: %d, want not known", n)
	}

	// 23:30 today, start 00:30 tomorrow: today is the first of the five days.
	f = nearWorld()
	add(f, 1, 0, 4, 5)
	if n, ok := onTime(f, (today+1)*48+1); !ok || n != 2 {
		t.Errorf("start after midnight: %d %v, want 2 (today and four days ago)", n, ok)
	}
}

func TestAlmanacDaysEndedEarly(t *testing.T) {
	today := aggToday()
	f := nearWorld()
	// Usual end 00:00 UTC: the last hour is 23:00 to 00:00 of the day before.
	f.add("JO32", "20m", "NA", today-1, 46, 2)
	f.add("JO32", "20m", "NA", today-3, 47, 2)
	f.add("JO32", "20m", "NA", today-2, 45, 9) // 22:30: too early to count
	f.add("JO32", "20m", "NA", today-2, 0, 9)
	if n, ok := nearPath(t, f, -1).daysEndedEarly((today + 1) * 48); !ok || n != 3 {
		t.Errorf("ended early on %d %v, want 3", n, ok)
	}
	// Just after midnight an end at 00:30 needs the evening six days ago.
	f = nearWorld()
	for d := int64(1); d <= 6; d++ {
		f.add("JO32", "20m", "NA", today-d, 47, 2)
	}
	if n, ok := nearPath(t, f, -1).daysEndedEarly(today*48 + 1); !ok || n != 0 {
		t.Errorf("end at 00:30: early on %d %v, want 0", n, ok)
	}
}

func TestAlmanacOverlayRefreshUpdatesNear(t *testing.T) {
	f := nearWorld()
	s, clk, _ := newTestAlmanacService(f)
	before, err := s.get(context.Background(), "JO32", -1)
	if err != nil {
		t.Fatal(err)
	}
	today := aggToday()
	f.add("JO32", "20m", "NA", today, 25, 2)
	f.add("JO33", "20m", "NA", today-1, 40, 2)
	f.ingest[aggIngestKey{today, 24, almanacSeasonLayerPSKR}] = 0
	clk.advance(almanacTodayCacheTTL + time.Second)
	after, err := s.get(context.Background(), "JO32", -1)
	if err != nil {
		t.Fatal(err)
	}
	if after.typical != before.typical {
		t.Fatal("the masks must stay")
	}
	i := 0
	for after.typical.Lanes[i].Band != "20m" || after.typical.Lanes[i].Region != "NA" {
		i++
	}
	lane := &after.typical.Lanes[i]
	for abs, want := range map[int64][2]almanacSeen{
		today*48 + 25:     {almanacSeenClosed, almanacSeenOpen},
		(today-1)*48 + 40: {almanacSeenClosed, almanacSeenOpen},
		today*48 + 24:     {almanacSeenClosed, almanacSeenUnknown},
		(today-4)*48 + 40: {almanacSeenClosed, almanacSeenClosed},
	} {
		got := [2]almanacSeen{almanacPathDays{typ: before.typical, lane: lane, today: before.today}.at(abs), almanacPathDays{typ: after.typical, lane: lane, today: after.today}.at(abs)}
		if got != want {
			t.Errorf("half hour %+d: before and after %v, want %v", abs-today*48, got, want)
		}
	}
}

// ---------------------------------------------------------------------------
// Now
// ---------------------------------------------------------------------------

// factsNow is 18:07 UTC on a day of steadyNoShowHistory.
var factsNow = unixAt(noShowTestDay, 18, 7)

// factsScene has paths at their usual counts, except for those in live.
func factsScene(usual map[propIntelCellKey]int64, live map[propIntelCellKey]int) almanacFactsInput {
	return almanacFactsInput{At: factsNow, History: steadyNoShowHistory(usual), Live: live, LiveWorld: 1000, Home: "EU"}
}

func TestAlmanacFactsBandFactor(t *testing.T) {
	usual := map[propIntelCellKey]int64{cellKey("10m", "NA"): 12, cellKey("10m", "SA"): 5, cellKey("10m", "EU"): 500, cellKey("12m", "NA"): 9, cellKey("12m", "EU"): 80}
	in := factsScene(usual, map[propIntelCellKey]int{cellKey("10m", "NA"): 3, cellKey("10m", "SA"): 4, cellKey("10m", "EU"): 900, cellKey("12m", "NA"): 9})
	f := newAlmanacFacts(in)
	if f.Status != almanacFactsOK || f.bandFactor["10m"] != 0.5 {
		t.Errorf("7 reports of 17: %s %v, want ok and 0.5", f.Status, f.bandFactor)
	}
	if v, ok := f.bandFactor["12m"]; ok {
		t.Errorf("a median of 9 gives no factor, got %v", v)
	}
	if !f.pathWeak[cellKey("10m", "NA")] || f.pathWeak[cellKey("10m", "SA")] {
		t.Errorf("path (3+1)/(12+1) is weak and (4+1)/(5+1) is not: %v", f.pathWeak)
	}
	if _, ok := f.pathWeak[cellKey("15m", "NA")]; ok {
		t.Error("a path without history has no value")
	}

	// Below the floor the reports count for the factor, not for the state.
	k := cellKey("10m", "NA")
	in = factsScene(map[propIntelCellKey]int64{k: 17}, map[propIntelCellKey]int{k: 17})
	in.LiveAtFloor = map[propIntelCellKey]int{k: 5}
	if f := newAlmanacFacts(in); f.bandFactor["10m"] != 1 || f.live[k] != 5 || f.liveAny[k] != 17 || f.pathWeak[k] {
		t.Errorf("with a signal floor: %+v", f)
	}
}

func TestAlmanacFactsStatus(t *testing.T) {
	k := cellKey("10m", "NA")
	cases := []struct {
		name string
		edit func(*almanacFactsInput)
		want string
	}{
		{"fine", func(*almanacFactsInput) {}, almanacFactsOK},
		{"late feed", func(in *almanacFactsInput) { in.LagSec = 601 }, almanacFactsFeedLate},
		{"half the world's reports", func(in *almanacFactsInput) { in.LiveWorld = 500 }, almanacFactsFeedLow},
		{"no history", func(in *almanacFactsInput) { in.History = nil }, almanacFactsHistory},
		{"live history complete for 10 minutes", func(in *almanacFactsInput) { in.CompleteFrom = in.At - 600 }, almanacFactsRestart},
		{"live history complete for 30 minutes", func(in *almanacFactsInput) { in.CompleteFrom = in.At - 1800 }, almanacFactsOK},
		{"9 usable days", func(in *almanacFactsInput) {
			for d := noShowTestDay - noShowHistoryDays; d < noShowTestDay-9; d++ {
				for s := 0; s < SlotsOfDay; s++ {
					in.History.World[fromHereDaySlot{Day: d, Slot: s}] = 0
				}
			}
		}, almanacFactsShortHistory},
	}
	for _, c := range cases {
		in := factsScene(map[propIntelCellKey]int64{k: 20}, map[propIntelCellKey]int{k: 20})
		c.edit(&in)
		f := newAlmanacFacts(in)
		if f.Status != c.want || f.usable() != (c.want == almanacFactsOK) {
			t.Errorf("%s: %s, want %s", c.name, f.Status, c.want)
		}
	}
	var none *almanacFacts
	if none.usable() || none.info() != nil {
		t.Error("no facts are not usable")
	}
}

func TestScanAlmanacLiveMatchesBaselineCount(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	now := int64(1_794_410_000)
	msgs := randomWindowMsgs(rng, 30000, now-1800, now)
	far := []string{"FN42aa", "pm95xx", "QF22", "GG66gg", "KG33", "RF80", "ZZ99", "", "jo33AA", "JO32bb"}
	for i := range msgs {
		if i%2 == 0 {
			msgs[i].SL, msgs[i].RL = []string{"JO32we", "jo31aa", "Jo41", " JO33 "}[rng.Intn(4)], far[rng.Intn(len(far))]
		}
		if i%4 == 0 {
			msgs[i].SL, msgs[i].RL = msgs[i].RL, msgs[i].SL
		}
		msgs[i].Source = []string{"", "mqtt", "wspr", "rbn"}[rng.Intn(4)]
		if i%11 == 0 {
			msgs[i].T = now - 7200
		}
	}
	squares := noShowSquares("JO32")
	from := now - 1800
	_, _, _, want, _ := scanPropIntelV2WindowMode(msgs, []propIntelSourceProfile{propIntelProfilesByName["pskr"]}, squares, nil, now, from, from, true, 0)
	got, atFloor := scanAlmanacLive(msgs, squares, from, now, nil)
	if !reflect.DeepEqual(got, want) || atFloor != nil {
		t.Errorf("live count %v, the from-here scan counts %v", got, want)
	}
	regions := map[string]bool{}
	for k := range want {
		regions[k.region] = true
	}
	if !regions[string(region.NA)] || !regions[string(region.EU)] || len(regions) < 5 {
		t.Errorf("too few regions for a comparison: %v", regions)
	}
}

func TestScanAlmanacLiveFloor(t *testing.T) {
	k := cellKey("20m", "NA")
	floor := -10
	msgs := []MQTTMessage{
		{T: 100, SL: "JO32aa", RL: "FN42aa", B: "20m", RP: -12},
		{T: 100, SL: "JO32aa", RL: "FN42aa", B: "20m", RP: -10},
		{T: 300, SL: "JO32aa", RL: "FN42aa", B: "20m", RP: 5}, // after the window
	}
	all, atFloor := scanAlmanacLive(msgs, noShowSquares("JO32"), 0, 200, &floor)
	if all[k] != 2 || atFloor[k] != 1 {
		t.Errorf("all %d, at the floor %d, want 2 and 1", all[k], atFloor[k])
	}
}

func TestScanAlmanacLiveAllocatesNothingPerMessage(t *testing.T) {
	small := v2Window(2_000, 15)
	large := make([]MQTTMessage, 0, 20*len(small))
	for i := 0; i < 20; i++ {
		large = append(large, small...)
	}
	squares := noShowSquares("JO32")
	now := time.Now().Unix()
	allocs := func(h []MQTTMessage) float64 {
		return testing.AllocsPerRun(3, func() { scanAlmanacLive(h, squares, now-1800, now, nil) })
	}
	if a, b := allocs(small), allocs(large); b > a+2 {
		t.Errorf("%v allocations for %d messages, %v for %d", a, len(small), b, len(large))
	}
}

// gatedNoShowSource is a history that is read once gate is closed.
type gatedNoShowSource struct {
	fakeNoShowSource
	gate  chan struct{}
	reads atomic.Int32
}

func (g *gatedNoShowSource) FromHereCounts(ctx context.Context, grids []string, slots []int, from, to int64) ([]fromHereCountRow, map[fromHereDaySlot]bool, error) {
	g.reads.Add(1)
	select {
	case <-g.gate:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	return g.fakeNoShowSource.FromHereCounts(ctx, grids, slots, from, to)
}

// steadyFactsSource has the same counts in every half hour up to now; open
// tells whether its reads return at once.
func steadyFactsSource(now int64, usual map[propIntelCellKey]int64, world int64, open bool) *gatedNoShowSource {
	g := &gatedNoShowSource{gate: make(chan struct{})}
	g.world = map[fromHereDaySlot]int64{}
	today := utcDayIndex(now)
	for d := today - 16; d <= today; d++ {
		for s := 0; s < SlotsOfDay; s++ {
			g.world[fromHereDaySlot{Day: d, Slot: s}] = world
			for k, n := range usual {
				g.rows = append(g.rows, fromHereCountRow{Band: k.band, Region: k.region, Slot: s, Day: d, Count: n})
			}
		}
	}
	if open {
		close(g.gate)
	}
	return g
}

// withFacts installs src as the history and clears every cache and clock that
// the facts read.
func withFacts(t *testing.T, src noShowSource) {
	t.Helper()
	withNoShow(t, src, nil)
	withCleanFeedLag(t)
	since, gap := liveHistoryCompleteSince.Load(), liveHistoryGapEnd.Load()
	reset := func() {
		almanacFactsCache.reset()
		noShowWorld.mu.Lock()
		noShowWorld.key = 0
		noShowWorld.mu.Unlock()
	}
	liveHistoryCompleteSince.Store(0)
	liveHistoryGapEnd.Store(0)
	reset()
	t.Cleanup(func() {
		reset()
		liveHistoryCompleteSince.Store(since)
		liveHistoryGapEnd.Store(gap)
	})
}

// liveReports are n reports on band between JO32 and Boston in the last 25
// minutes before now, oldest first.
func liveReports(now int64, n int, band string) []MQTTMessage {
	out := make([]MQTTMessage, n)
	for i := range out {
		out[i] = MQTTMessage{T: now - 1500 + int64(i)*1500/int64(n), SC: "XX1AAA", SL: "JO32AA", RC: "XX2BBB", RL: "FN42AA", B: band, MD: "FT8", RP: -5}
	}
	return out
}

func TestAlmanacFactsForSharesOneHistoryRead(t *testing.T) {
	k := cellKey("10m", "NA")
	src := steadyFactsSource(factsNow, map[propIntelCellKey]int64{k: 17}, 40, false)
	withHubHistory(t, liveReports(factsNow, 30, "10m"))
	withFacts(t, src)
	for i := 0; i < 3; i++ {
		if f := almanacFactsFor("JO32", -1, factsNow+int64(i)*noShowAnswerSec, 5*time.Millisecond); f.Status != almanacFactsPending {
			t.Fatalf("while the history is read: %s, want pending", f.Status)
		}
	}
	close(src.gate)
	f := almanacFactsFor("JO32", -1, factsNow, 5*time.Second)
	if f.Status != almanacFactsOK || f.live[k] != 30 || f.bandFactor["10m"] != 1.65 || f.At != factsNow || f.liveAny[k] != 30 {
		t.Fatalf("after the read: %+v", f)
	}
	// The no-show answer for the same half hour uses the same read.
	if got := noShowAt(context.Background(), "JO32", factsNow); got.Paths.Reason == "history" {
		t.Errorf("no-show: %+v", got.Paths)
	}
	if n := src.reads.Load(); n != 1 {
		t.Errorf("%d history reads, want 1", n)
	}
	if f := almanacFactsFor("JO32", 4, factsNow, 5*time.Second); f.live[k] != 0 || f.liveAny[k] != 30 || f.bandFactor["10m"] != 1.65 {
		t.Errorf("with a floor of 0 dB: %+v", f)
	}
	// A copy for a country center leaves the shared facts alone.
	if c := f.forPlace(true); !c.Approximate || f.Approximate {
		t.Error("forPlace must copy")
	}
}

func TestAlmanacFactsForStatus(t *testing.T) {
	k := cellKey("10m", "NA")
	usual := map[propIntelCellKey]int64{k: 17}
	history := liveReports(factsNow, 30, "10m")
	get := func() *almanacFacts { return almanacFactsFor("JO32", -1, factsNow, 5*time.Second) }

	t.Run("no store", func(t *testing.T) {
		withFacts(t, nil)
		if f := get(); f.Status != almanacFactsHistory {
			t.Errorf("%s", f.Status)
		}
	})
	t.Run("the read fails", func(t *testing.T) {
		src := steadyFactsSource(factsNow, usual, 40, true)
		src.err = errors.New("down")
		withFacts(t, src)
		if f := get(); f.Status != almanacFactsHistory {
			t.Errorf("%s", f.Status)
		}
	})
	t.Run("restart gap after a complete backfill", func(t *testing.T) {
		withFacts(t, steadyFactsSource(factsNow, usual, 40, true))
		withHubHistory(t, history)
		liveHistoryCompleteSince.Store(factsNow - 3600)
		if f := get(); f.Status != almanacFactsOK {
			t.Fatalf("a complete hour: %s", f.Status)
		}
		liveHistoryGapEnd.Store(factsNow - 600)
		if f := get(); f.Status != almanacFactsRestart {
			t.Errorf("%s", f.Status)
		}
	})
	t.Run("300 seconds late", func(t *testing.T) {
		src := steadyFactsSource(factsNow, nil, 30, true)
		// Live window 17:32 to 18:02: 28 of its 30 minutes lie in the half
		// hour from 17:30. On time it would be 23 minutes.
		for d := noShowTestDay - 16; d < noShowTestDay; d++ {
			src.rows = append(src.rows, fromHereCountRow{Band: "10m", Region: "NA", Slot: 35, Day: d, Count: 300})
		}
		withFacts(t, src)
		late := append(liveReports(factsNow-300, 137, "10m"), liveReports(factsNow+1400, 50, "10m")...)
		withHubHistory(t, late) // the last 50 lie after the window
		feedArrivals(&pskrFeedLag, factsNow-2, 500, 300, 900)
		f := get()
		if f.LagSec < 280 || f.LagSec > 400 || f.At != factsNow-f.LagSec {
			t.Fatalf("lag %d, window end %d", f.LagSec, factsNow-f.At)
		}
		median := 300 * float64(unixAt(noShowTestDay, 18, 0)-(f.At-1800)) / 1800
		n := 0
		for _, m := range late {
			if m.T >= f.At-1800 && m.T <= f.At {
				n++
			}
		}
		if want := round2((float64(n) + 3) / (median + 3)); f.Status != almanacFactsOK || f.live[k] != n || f.bandFactor["10m"] != want {
			t.Errorf("%s, live %d of %d, factor %v, want %v", f.Status, f.live[k], n, f.bandFactor["10m"], want)
		}
	})
	t.Run("700 seconds late", func(t *testing.T) {
		src := steadyFactsSource(factsNow, usual, 40, true)
		withFacts(t, src)
		feedArrivals(&pskrFeedLag, factsNow-2, 500, 700, 900)
		if f := get(); f.Status != almanacFactsFeedLate || src.reads.Load() != 0 {
			t.Errorf("%s with %d history reads", f.Status, src.reads.Load())
		}
	})
}

func benchAlmanacWindow(b *testing.B, scan func(h []MQTTMessage, squares []string, from, to int64)) {
	h := v2Window(250_000, 30)
	now := time.Now().Unix()
	squares := noShowSquares("JO32")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		scan(h, squares, now-1800, now)
	}
}

func BenchmarkAlmanacLiveScan(b *testing.B) {
	benchAlmanacWindow(b, func(h []MQTTMessage, squares []string, from, to int64) { scanAlmanacLive(h, squares, from, to, nil) })
}

// BenchmarkAlmanacLiveScanReference is the scan that the no-show code uses.
func BenchmarkAlmanacLiveScanReference(b *testing.B) {
	pskr := []propIntelSourceProfile{propIntelProfilesByName["pskr"]}
	benchAlmanacWindow(b, func(h []MQTTMessage, squares []string, from, to int64) {
		scanPropIntelV2WindowMode(h, pskr, squares, nil, to, from, from, true, 0)
	})
}

// ---------------------------------------------------------------------------
// The API
// ---------------------------------------------------------------------------

func TestAlmanacHandlerFacts(t *testing.T) {
	now := aggTestNow.Unix()
	savedWait := fromHereWait
	t.Cleanup(func() { fromHereWait = savedWait })
	fromHereWait = 5 * time.Millisecond
	src := steadyFactsSource(now, map[propIntelCellKey]int64{cellKey("20m", "NA"): 17}, 40, false)
	withHubHistory(t, liveReports(now, 30, "20m"))
	withFacts(t, src)
	s, _, _ := newTestAlmanacService(populatedAggWorld())

	rec := almanacGet(s, "JO32")
	if cc := rec.Header().Get("Cache-Control"); rec.Code != 200 || cc != "no-store" || !strings.Contains(rec.Body.String(), `"facts":{"status":"pending"`) || strings.Contains(rec.Body.String(), `"today":`) {
		t.Fatalf("cold history: %d %s %s", rec.Code, cc, rec.Body.String())
	}
	close(src.gate)
	fromHereWait = 5 * time.Second
	rec = almanacGet(s, "JO32")
	body := rec.Body.String()
	if cc := rec.Header().Get("Cache-Control"); cc != "max-age=60" || !strings.Contains(body, `"facts":{"status":"ok"`) {
		t.Fatalf("warm history: %s %s", cc, body)
	}
	// 20m to NA usually opens at 13:00, in 30 minutes, came on none of the last
	// 5 days (the fixture stops there) and is open now.
	if want := `"today":{"state":"open","band_factor":1.65,"days_on_time":0,"reason":"already_open"}`; !strings.Contains(body, want) {
		t.Errorf("entry without %s: %s", want, body)
	}

	// A callsign that gives only the center of its country (AE10).
	s.resolve = func(string) (almanacArea, error) {
		return almanacArea{Grid4: "JO32", Source: qthSourceDXCC}, nil
	}
	body = almanacGet(s, "N0CALL").Body.String()
	if !strings.Contains(body, `"band_factor":1.65`) || !strings.Contains(body, `"reason":"approximate_place"`) {
		t.Errorf("country center: %s", body)
	}
}

// Without usable facts the answer differs only by the facts object (AE7).
func TestAlmanacHandlerLateFeed(t *testing.T) {
	now := aggTestNow.Unix()
	withFacts(t, steadyFactsSource(now, map[propIntelCellKey]int64{cellKey("20m", "NA"): 17}, 40, true))
	feedArrivals(&pskrFeedLag, now-2, 500, 700, 900)
	s, _, _ := newTestAlmanacService(populatedAggWorld())
	body := almanacGet(s, "JO32").Body.String()
	resp, ok := s.warm(almanacArea{Grid4: "JO32", Source: qthSourceLocator})
	if !ok || resp.Facts != nil || len(resp.Agenda) == 0 {
		t.Fatalf("the widget path asks for no facts: %+v", resp)
	}
	want, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	i := strings.Index(body, `,"facts":{"status":"feed_late"`)
	if i < 0 {
		t.Fatalf("no late feed in %s", body)
	}
	if got := body[:i] + "}"; got != string(want) {
		t.Errorf("the present fields changed:\n%s\n%s", got, want)
	}
}
