package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"horstreporter/internal/maidenhead"
	"horstreporter/internal/region"
)

// cellWorld is one moment for cellReasonsFor: a running feed, usual values and
// the live reports.
type cellWorld struct {
	now   int64
	lag   int64
	usual map[propIntelCellKey][2]float64 // reports in this and the next half hour
	days  int64                           // days with usual values
	world int64                           // usual world total per half hour
	msgs  []MQTTMessage
}

// newCellWorld has a feed that delivers in each minute, far from Europe.
func newCellWorld(now int64) *cellWorld {
	w := &cellWorld{now: now, lag: 60, days: 28, world: 60, usual: map[propIntelCellKey][2]float64{}}
	for m := now/60 - 70; m <= now/60; m++ {
		w.msgs = append(w.msgs, MQTTMessage{T: min(m*60, now), SC: "XX8AAA", SL: "QF56", RC: "XX9AAA", RL: "RF72", B: "2m", MD: "FT8"})
	}
	return w
}

// between adds n reports at second t, each from another station near a to
// another one near b.
func (w *cellWorld) between(n int, t int64, band, source, a, b string) {
	for i := 0; i < n; i++ {
		w.msgs = append(w.msgs, MQTTMessage{T: t, SC: fmt.Sprintf("XX%d%s", i, a), SL: a, RC: fmt.Sprintf("N%d%s", i, b), RL: b, B: band, MD: "FT8", Source: source})
	}
}

type fakeCellSource struct {
	rows  []fromHereCountRow
	world map[fromHereDaySlot]int64
}

func (f *fakeCellSource) FromHereCounts(context.Context, []string, []int, int64, int64) ([]fromHereCountRow, map[fromHereDaySlot]bool, error) {
	cov := map[fromHereDaySlot]bool{}
	for k := range f.world {
		cov[k] = true
	}
	return f.rows, cov, nil
}

func (f *fakeCellSource) IngestTotals(context.Context, []int, int64, int64) (map[fromHereDaySlot]int64, error) {
	return f.world, nil
}

func (w *cellWorld) install(t *testing.T) {
	t.Helper()
	msgs := slices.Clone(w.msgs)
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].T < msgs[j].T })
	withHubHistory(t, msgs)
	withRetention(t, 60)
	withCleanFeedLag(t)
	if w.lag >= 0 {
		feedArrivals(&pskrFeedLag, w.now-5, 500, w.lag, w.lag)
	}
	src := &fakeCellSource{world: map[fromHereDaySlot]int64{}}
	today, slot := utcDayIndex(w.now), utcSlotOfDay(w.now)
	for d := int64(1); d <= w.days; d++ {
		for s := 0; s < SlotsOfDay; s++ {
			src.world[fromHereDaySlot{Day: today - d, Slot: s}] = w.world
		}
		for k, usual := range w.usual {
			for i, v := range usual {
				// v reports on average, as whole reports on some of the days
				if n := int64(v*float64(d)) - int64(v*float64(d-1)); n > 0 {
					src.rows = append(src.rows, fromHereCountRow{Band: k.band, Region: k.region, Slot: (slot + i) % SlotsOfDay, Day: today - d, Count: n})
				}
			}
		}
	}
	withFromHereSource(t, src)
	saved := noShowStore
	noShowStore = func() noShowSource { return src }
	reset := func() { worldTotalsCache.reset(); sharedRegionActivity.reset(); sharedCrossings.reset() }
	reset()
	wait := cellReadWait
	cellReadWait = 5 * time.Second
	t.Cleanup(func() { noShowStore, cellReadWait = saved, wait; reset() })
	resetAreaIndex(t)
}

func cellReasonsFor(qth string, surroundings bool, requested *liveArea, cells []propIntelV2Cell, wallNow int64) *[]cellReason {
	return startCellReasons(qth, surroundings, requested, wallNow).finish(cells)
}

// reasons evaluates the moment for JO32, nil when the server cannot judge.
func (w *cellWorld) reasons(t *testing.T, cells ...propIntelV2Cell) map[propIntelCellKey]string {
	t.Helper()
	w.install(t)
	return reasonsOf(cellReasonsFor("JO32", true, nil, cells, w.now))
}

func reasonsOf(list *[]cellReason) map[propIntelCellKey]string {
	if list == nil {
		return nil
	}
	out := map[propIntelCellKey]string{}
	for _, r := range *list {
		out[cellKey(r.Band, r.Region)] = r.Reason
	}
	return out
}

const cellTestNow = stationTestStart + 10*60

// tenToJapan is AE4: 10m is active at both ends and the path is usually empty.
func tenToJapan(here, there int, usual [2]float64) *cellWorld {
	w := newCellWorld(cellTestNow)
	w.between(here, w.now-600, "10m", "", "JO32", "IO91")
	w.between(there, w.now-900, "10m", "", "PM95", "QF56")
	w.usual[cellKey("10m", "JA")] = usual
	return w
}

func TestCellReasonClosed(t *testing.T) {
	ja := cellKey("10m", "JA")
	cases := []struct {
		name string
		w    func() *cellWorld
		want string
	}{
		{"AE4", func() *cellWorld { return tenToJapan(5, 5, [2]float64{0.4, 0.4}) }, "closed"},
		{"usual in the next half hour", func() *cellWorld { return tenToJapan(5, 5, [2]float64{0.4, 1}) }, ""},
		{"usual in this half hour", func() *cellWorld { return tenToJapan(5, 5, [2]float64{1, 0.4}) }, ""},
		{"never seen", func() *cellWorld { return tenToJapan(5, 5, [2]float64{}) }, "closed"},
		{"4 stations here", func() *cellWorld { return tenToJapan(4, 5, [2]float64{0.4, 0.4}) }, ""},
		{"4 stations there", func() *cellWorld { return tenToJapan(5, 4, [2]float64{0.4, 0.4}) }, ""},
		{"nine days of usual values", func() *cellWorld {
			w := tenToJapan(5, 5, [2]float64{0.4, 0.4})
			w.days = 9
			return w
		}, ""},
		{"AE5: a WSPR report 50 minutes ago", func() *cellWorld {
			w := tenToJapan(5, 5, [2]float64{0.4, 0.4})
			w.between(1, w.now-50*60, "10m", "wspr", "JO32", "PM95")
			return w
		}, ""},
		{"a report 61 minutes ago", func() *cellWorld {
			w := tenToJapan(5, 5, [2]float64{0.4, 0.4})
			w.between(1, w.now-61*60, "10m", "wspr", "JO32", "PM95")
			return w
		}, "closed"},
		{"a report from the outer ring of the 7x7 squares", func() *cellWorld {
			w := tenToJapan(5, 5, [2]float64{0.4, 0.4})
			w.between(1, w.now-300, "10m", "", "PM95", "jo65")
			return w
		}, ""},
		{"a report from outside the 7x7 squares", func() *cellWorld {
			w := tenToJapan(5, 5, [2]float64{0.4, 0.4})
			w.between(1, w.now-300, "10m", "", "PM95", "JO76")
			return w
		}, "closed"},
		{"stations that were active 35 minutes ago", func() *cellWorld {
			w := tenToJapan(5, 0, [2]float64{0.4, 0.4})
			w.between(5, w.now-35*60, "10m", "", "PM95", "QF56")
			return w
		}, "nobody"},
	}
	for _, c := range cases {
		got := c.w().reasons(t)
		if got == nil || got[ja] != c.want {
			t.Errorf("%s: %q (list %v), want %q", c.name, got[ja], got != nil, c.want)
		}
	}
}

func TestCellReasonStationsCountInEachRole(t *testing.T) {
	w := newCellWorld(cellTestNow)
	// Three transmitters and two receivers of three networks at each end, one
	// of them twice.
	for i, src := range []string{"", "wspr", "rbn", "", ""} {
		here, there := MQTTMessage{SC: fmt.Sprintf("XX%dAAA", i), SL: "JO32", RC: "N0CALL", RL: "FN31"}, MQTTMessage{SC: fmt.Sprintf("XX%dBBB", i), SL: "PM95", RC: "N0CALL", RL: "FN31"}
		for _, m := range []MQTTMessage{here, there, here} {
			if i >= 3 {
				m.SC, m.SL, m.RC, m.RL = m.RC, m.RL, m.SC, m.SL
			}
			m.T, m.B, m.Source, m.MD = w.now-300, "10m", src, "FT8"
			w.msgs = append(w.msgs, m)
		}
	}
	if got := w.reasons(t)[cellKey("10m", "JA")]; got != "closed" {
		t.Errorf("5 stations at each end: %q", got)
	}
	w.msgs = slices.DeleteFunc(w.msgs, func(m MQTTMessage) bool { return m.SC == "XX2AAA" })
	if got := w.reasons(t)[cellKey("10m", "JA")]; got != "" {
		t.Errorf("4 stations here: %q", got)
	}
}

func TestCellReasonNobody(t *testing.T) {
	car := cellKey("10m", "CAR")
	w := tenToJapan(5, 5, [2]float64{})
	got := w.reasons(t)
	if got[car] != "nobody" {
		t.Errorf("AE6: %q", got[car])
	}
	if got[cellKey("20m", "CAR")] != "" {
		t.Error("nobody near the operator is on 20m: nothing can be said")
	}
	w.between(1, w.now-600, "10m", "wspr", "FK52", "QF56")
	if got := w.reasons(t); got[car] != "" {
		t.Errorf("one station in the Caribbean: %q", got[car])
	}
}

// The operator's own stations are no proof that somebody is at the far end.
func TestCellReasonOwnRegion(t *testing.T) {
	eu := cellKey("10m", "EU")
	w := newCellWorld(cellTestNow)
	for i := 0; i < 27; i++ {
		w.msgs = append(w.msgs, MQTTMessage{T: w.now - 600, SC: fmt.Sprintf("XX%dAAA", i), SL: "JO32", RC: "N0CALL", RL: "FN31", B: "10m"})
	}
	far := func(n int) {
		for i := 0; i < n; i++ {
			w.msgs = append(w.msgs, MQTTMessage{T: w.now - 500, SC: fmt.Sprintf("XX%dBBB", i), SL: "KN34", RC: "N0CALL", RL: "FN31", B: "10m"})
		}
	}
	if got := w.reasons(t); got[eu] != "nobody" {
		t.Errorf("27 stations here and none elsewhere in Europe: %q", got[eu])
	}
	far(3)
	if got := w.reasons(t); got[eu] != "" {
		t.Errorf("3 stations elsewhere in Europe: %q", got[eu])
	}
	far(5) // the same three and two more
	if got := w.reasons(t); got[eu] != "closed" {
		t.Errorf("5 stations elsewhere in Europe: %q", got[eu])
	}
}

func TestCellReasonFeedGuard(t *testing.T) {
	base := func() *cellWorld { return tenToJapan(5, 5, [2]float64{0.4, 0.4}) }
	late := func(lag int64) *cellWorld {
		w := base()
		w.lag = lag
		// The feed head: stations in its last 30 minutes.
		w.between(5, w.now-1500, "10m", "", "JO32", "IO91")
		w.between(5, w.now-1500, "10m", "", "PM95", "QF56")
		w.msgs = slices.DeleteFunc(w.msgs, func(m MQTTMessage) bool { return m.T > w.now-lag })
		return w
	}
	if late(615).reasons(t) != nil {
		t.Error("AE7: a feed 615 seconds late must give no list")
	}
	if got := late(585).reasons(t); got[cellKey("10m", "JA")] != "closed" {
		t.Errorf("a feed 585 seconds late: %v", got)
	}
	w := base()
	w.lag = -1
	if w.reasons(t) != nil {
		t.Error("without measured arrivals the feed can be broken")
	}
	w = base()
	w.world = 100 // the live 30 minutes have about 2 per minute, plus 30
	total := noShowWorldTotal(w.msgs, w.now-1800, w.now)
	for share, want := range map[float64]bool{0.61: true, 0.59: false} {
		w.world = int64(total / share)
		if got := w.reasons(t) != nil; got != want {
			t.Errorf("world total at %v of the usual one: list %v", share, got)
		}
	}
	w = base()
	w.days = 0
	if w.reasons(t) != nil {
		t.Error("without a usual world total nothing shows that the feed is whole")
	}
}

func TestCellReasonFeedLagLimit(t *testing.T) {
	// The tracker measures in steps of 15 seconds: 600 is on time, 615 is not.
	for lag, want := range map[int64]bool{590: true, 600: true, 616: false} {
		w := tenToJapan(5, 5, [2]float64{})
		w.lag = lag
		if got := w.reasons(t) != nil; got != want {
			t.Errorf("lag %d: list %v, want %v", lag, got, want)
		}
	}
}

func TestCellReasonGaps(t *testing.T) {
	ja := cellKey("10m", "JA")
	gap := func(startAgo, endAgo int64) map[propIntelCellKey]string {
		w := tenToJapan(5, 5, [2]float64{0.4, 0.4})
		w.install(t)
		setLiveHistory(t, w.now-3*3600, w.now-startAgo*60, w.now-endAgo*60)
		return reasonsOf(cellReasonsFor("JO32", true, nil, nil, w.now))
	}
	if gap(12, 10) != nil {
		t.Error("a restart gap 10 minutes ago must give no list")
	}
	if got := gap(45, 40); got[ja] != "closed" {
		t.Errorf("a gap of 5 minutes that ended 40 minutes ago: %v", got)
	}
	got := gap(55, 38)
	if got == nil || got[ja] != "" || got[cellKey("10m", "CAR")] != "nobody" {
		t.Errorf("a gap of 17 minutes hides reports, but not who is active now: %v", got)
	}

	// Minutes without any report are a gap too.
	w := tenToJapan(5, 5, [2]float64{0.4, 0.4})
	w.msgs = slices.DeleteFunc(w.msgs, func(m MQTTMessage) bool { return m.T/60 == w.now/60-20 })
	if w.reasons(t) != nil {
		t.Error("an empty minute 20 minutes ago must give no list")
	}
}

func TestCellReasonOfCells(t *testing.T) {
	ja, car := cellKey("10m", "JA"), cellKey("10m", "CAR")
	w := tenToJapan(5, 5, [2]float64{})
	got := w.reasons(t, propIntelV2Cell{Band: "10m", Region: "JA", Silent: true}, propIntelV2Cell{Band: "10m", Region: "CAR", Silent: true})
	if got[ja] != "" || got[car] != "nobody" {
		t.Errorf("silent cells: %v", got)
	}
	got = w.reasons(t, propIntelV2Cell{Band: "10m", Region: "JA", SpotCount: 1}, propIntelV2Cell{Band: "10m", Region: "CAR", SpotCount: 1})
	if got[ja] != "" || got[car] != "" || got == nil {
		t.Errorf("cells with reports: %v", got)
	}
	// AE9: a path with 40 usual reports and active stations at both ends.
	w = tenToJapan(5, 5, [2]float64{40, 40})
	for _, silent := range []bool{true, false} {
		if got := w.reasons(t, propIntelV2Cell{Band: "10m", Region: "JA", Silent: silent}); got == nil || got[ja] != "" {
			t.Errorf("AE9: %v", got)
		}
	}
}

func TestCellReasonAreas(t *testing.T) {
	w := tenToJapan(5, 5, [2]float64{0.4, 0.4})
	w.install(t)
	saved := almanacSvc
	t.Cleanup(func() { almanacSvc = saved })
	almanacSvc = &almanacService{resolve: func(string) (almanacArea, error) {
		return almanacArea{Grid4: "JO32", Source: qthSourceDXCC}, nil
	}}
	if cellReasonsFor("XX1AAA", true, nil, nil, w.now) != nil {
		t.Error("the centre of a country is not the operator's square")
	}
	almanacSvc.resolve = func(string) (almanacArea, error) {
		return almanacArea{Grid4: "JO32", Source: qthSourceLocator}, nil
	}
	if got := reasonsOf(cellReasonsFor("XX1AAA", true, nil, nil, w.now)); got[cellKey("10m", "JA")] != "closed" {
		t.Errorf("a callsign with a known square: %v", got)
	}
	if cellReasonsFor("JO32", true, explicitLiveArea("JO32", 4), nil, w.now) != nil {
		t.Error("an area above 7x7 squares has no usual values")
	}
	if got := reasonsOf(cellReasonsFor("JO32", true, explicitLiveArea("JO32", 3), nil, w.now)); got[cellKey("10m", "JA")] != "closed" {
		t.Errorf("7x7 squares: %v", got)
	}
}

func TestCellReasonRegionCount(t *testing.T) {
	regions := region.AllRegions()
	if len(regions) != cellRegionCount {
		t.Fatalf("cellRegionCount is %d, there are %d regions", cellRegionCount, len(regions))
	}
	for i, r := range regions {
		if regionIndex[r] != i {
			t.Fatalf("%s has index %d, want %d", r, regionIndex[r], i)
		}
	}
}

// plainAreaActivity is areaActivity by one walk over the window for one area.
func plainAreaActivity(win historyWindow, area *liveArea, a *regionActivity) *areaActivity {
	out := &areaActivity{}
	cross := liveArea{Radius: cellCrossRadius, x: area.x, y: area.y}
	regions := newRawRegionMemo()
	seen := map[string]bool{}
	for _, m := range win.msgs {
		band := feedBandIndex(m.B)
		if m.T < a.now-3600 || band < 0 {
			continue
		}
		for _, end := range [2][3]string{{m.SC, m.SL, m.RL}, {m.RC, m.RL, m.SL}} {
			reg, other := regions.get(end[1]), regions.get(end[2])
			if cross.contains(end[1]) && other >= 0 {
				out.crossed[band][other] = true
			}
			if m.T < a.from || m.T > a.head || !area.contains(end[1]) {
				continue
			}
			call := strings.ToUpper(end[0])
			if k := fmt.Sprint(band, call); !seen[k] {
				seen[k] = true
				out.near[band]++
			}
			if k := fmt.Sprint(band, call, reg); reg >= 0 && !seen[k] {
				seen[k] = true
				out.nearIn[band][reg]++
			}
		}
	}
	return out
}

// The shared walk and the shared log give each operator what a walk of his own
// gives, also when the log only reads the new messages.
func TestCellAreaActivityEqualsPlainWalk(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	now := cellTestNow
	squares := []string{"JO32", "jo33ab", "JO31", "JO65", "JO76", "KN34", "FN31", "EM12", "PM95", "AA00", "RR99", "AR09", "", "XX"}
	bands := []string{"20m", "10m", "2m", "11m"}
	msgs := make([]MQTTMessage, 6000)
	for i := range msgs {
		msgs[i] = MQTTMessage{T: now - 4200 + int64(i)*4200/6000 - rnd.Int63n(600), B: bands[rnd.Intn(4)], MD: "FT8",
			SC: fmt.Sprintf("xx%daaa", rnd.Intn(40)), SL: squares[rnd.Intn(len(squares))],
			RC: fmt.Sprintf("XX%dAAA", rnd.Intn(40)), RL: squares[rnd.Intn(len(squares))]}
	}
	var log crossingLog
	for _, step := range []struct {
		name     string
		from, to int
		at       int64
	}{
		{"first window", 0, 4000, now - 1400}, {"new messages", 500, 4500, now - 1050}, {"an older snapshot", 500, 4200, now - 1050},
		{"a gap", 5000, 5200, now - 560}, {"all", 5000, 6000, now},
	} {
		win := historyWindow{msgs: msgs[step.from:step.to], firstSeq: uint64(step.from + 1), hubFirst: 1}
		a := countRegionActivity(win, step.at, step.at)
		for _, sq := range []string{"JO32", "FN31", "AA00", "RR99", "PM95"} {
			for radius := 0; radius <= cellCrossRadius; radius++ {
				x, y, _ := maidenhead.SquareXY(sq)
				area := &liveArea{Centre: sq, Radius: radius, x: x, y: y}
				got, want := newAreaActivity(win, area, a, &log), plainAreaActivity(win, area, a)
				if step.name == "an older snapshot" {
					// The log knows more than this snapshot.
					want.crossed = plainAreaActivity(historyWindow{msgs: msgs[500:4500]}, area, a).crossed
				}
				if !want.anyNear() {
					want.crossed = got.crossed // not needed, not read
				}
				if *got != *want {
					t.Errorf("%s, %s radius %d:\ngot  %+v\nwant %+v", step.name, sq, radius, *got, *want)
				}
			}
		}
	}
}

// Requests at the same time share the walk and the log (run with -race). They
// must not take a place in the area index from dx_conditions and hot_bands.
func TestCellReasonsConcurrent(t *testing.T) {
	w := tenToJapan(8, 9, [2]float64{0.4, 0.4})
	w.install(t)
	want := mustJSON(t, cellReasonsFor("JO32", true, nil, nil, w.now))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%4 == 0 {
				sharedRegionActivity.reset()
				sharedCrossings.reset()
			}
			if got, _ := json.Marshal(cellReasonsFor("JO32", true, nil, nil, w.now)); !strings.Contains(string(got), `"closed"`) {
				t.Errorf("%s, want %s", got, want)
			}
		}()
	}
	wg.Wait()
	if n := len(areaIdx.m); n != 0 {
		t.Errorf("%d entries in the area index, want none", n)
	}
}

// slowCellSource answers when release is closed.
type slowCellSource struct {
	fakeCellSource
	release chan struct{}
	totals  atomic.Int32
}

func (s *slowCellSource) FromHereCounts(ctx context.Context, g []string, slots []int, from, to int64) ([]fromHereCountRow, map[fromHereDaySlot]bool, error) {
	<-s.release
	return s.fakeCellSource.FromHereCounts(ctx, g, slots, from, to)
}

func (s *slowCellSource) IngestTotals(ctx context.Context, slots []int, from, to int64) (map[fromHereDaySlot]int64, error) {
	s.totals.Add(1)
	<-s.release
	return s.fakeCellSource.IngestTotals(ctx, slots, from, to)
}

// The matrix waits for its own normals only. The reasons come with a later poll.
func TestCellReasonsDoNotHoldBackTheMatrix(t *testing.T) {
	serve := func(near int) (get func() (string, time.Duration), src *slowCellSource) {
		w := tenToJapan(near, 5, [2]float64{})
		shift := time.Now().Unix() - w.now
		w.now += shift
		for i := range w.msgs {
			w.msgs[i].T += shift
		}
		w.install(t)
		cellReadWait = 0
		src = &slowCellSource{fakeCellSource: *fromHereSource().(*fakeCellSource), release: make(chan struct{})}
		withFromHereSource(t, src)
		noShowStore = func() noShowSource { return src }
		fromHereWait = 300 * time.Millisecond
		return func() (string, time.Duration) {
			start, rec := time.Now(), httptest.NewRecorder()
			propIntelV2Handler(rec, httptest.NewRequest(http.MethodGet, "/api/prop_intel/v2?sources=pskr&qth=JO32&surroundings=true&from_here=true&reasons=1", nil))
			return rec.Body.String(), time.Since(start)
		}, src
	}

	get, src := serve(5)
	if body, took := get(); took > 550*time.Millisecond || strings.Contains(body, "cell_reasons") {
		t.Errorf("slow database: %v, want one wait of %v and no reasons: %s", took, fromHereWait, body)
	}
	close(src.release)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if body, _ := get(); strings.Contains(body, `"region":"JA","reason":"closed"`) {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the reads did not fill the caches: %s", body)
		}
	}

	get, src = serve(4)
	close(src.release)
	if body, _ := get(); !strings.Contains(body, `"cell_reasons":[]`) || src.totals.Load() != 0 {
		t.Errorf("4 stations near the operator: %d reads for a reason that is not possible: %s", src.totals.Load(), body)
	}
}

func TestPropIntelV2ReasonsParameter(t *testing.T) {
	w := tenToJapan(5, 5, [2]float64{})
	shift := time.Now().Unix() - w.now
	w.now += shift
	for i := range w.msgs {
		w.msgs[i].T += shift
	}
	w.install(t)
	get := func(query string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		propIntelV2Handler(rec, httptest.NewRequest(http.MethodGet, "/api/prop_intel/v2?sources=pskr&"+query, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", query, rec.Code)
		}
		return rec.Body.String()
	}
	with := get("qth=JO32&surroundings=true&from_here=true&reasons=1")
	var out struct {
		Cells   []propIntelV2Cell `json:"cells"`
		Reasons []cellReason      `json:"cell_reasons"`
	}
	if err := json.Unmarshal([]byte(with), &out); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(out.Reasons, cellReason{Band: "10m", Region: "JA", Reason: "closed"}) {
		t.Errorf("reasons: %+v", out.Reasons)
	}
	for _, c := range out.Cells {
		if slices.ContainsFunc(out.Reasons, func(r cellReason) bool { return r.Band == c.Band && r.Region == c.Region }) {
			t.Errorf("a cell with reports has a reason: %+v", c)
		}
	}
	for _, query := range []string{"qth=JO32&from_here=true", "qth=JO32&from_here=true&reasons=0", "qth=JO32&reasons=1"} {
		if strings.Contains(get(query), "cell_reasons") {
			t.Errorf("%s: cell_reasons in the answer", query)
		}
	}
	// The rest of the answer is the present one, byte for byte.
	i := strings.Index(with, `,"cell_reasons":`)
	if plain := get("qth=JO32&surroundings=true&from_here=true"); i < 0 || strings.TrimSpace(plain) != with[:i]+"}" {
		t.Errorf("without reasons=1:\n%s\nwith:\n%s", plain, with)
	}
	// Judged, and no cell has a reason: an empty list, not a missing key.
	w = newCellWorld(w.now)
	w.install(t)
	if got := get("qth=JO32&from_here=true&reasons=1"); !strings.Contains(got, `"cell_reasons":[]`) {
		t.Errorf("no reasons: %s", got)
	}
}
