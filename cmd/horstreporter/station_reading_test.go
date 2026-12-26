package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// stationDays is a history with one entry per day for the half hours of
// segment slots: every day complete, with the given counts for 20m.
func stationDays(days int, slots []int, day int64, sums stationSums) *stationHistory {
	h := newStationHistory()
	for d := day - int64(days); d < day; d++ {
		for _, s := range slots {
			k := fromHereDaySlot{Day: d, Slot: s}
			h.Coverage[k] = stationCoverage{Minutes: 30, World: 1000}
			h.add(k, station20m, sums)
		}
	}
	return h
}

// evenSums are n stations with reports each, none heard only once.
func evenSums(n, reports, reporters int) stationSums {
	return stationSums{Stations: n, Reports: n * reports, Reporters: reporters}
}

func usualOf(t *testing.T, h *stationHistory, slot int, day int64, band int) stationUsual {
	t.Helper()
	u, _ := h.usual([]windowSegment{{Slot: slot, Weight: 1}}, day)
	return u[band]
}

func TestStationBandStates(t *testing.T) {
	const day, slot = int64(20800), 16
	read := func(now, usual stationSums) stationBand {
		return readStationBand("20m", now, usualOf(t, stationDays(28, []int{slot}, day, usual), slot, day, station20m), true)
	}
	cases := []struct {
		name       string
		now, usual stationSums
		level      string
		ratio      float64 // 0: absent
		note       string
	}{
		{"AE1 only the crowd grew", evenSums(68, 100, 30), evenSums(40, 100, 30), "normal", 1, "more"},
		{"AE2 a hidden loss", evenSums(52, 68, 30), evenSums(40, 100, 30), "below", 0.68, "more"},
		{"AE10 a band that fails", evenSums(8, 50, 12), evenSums(54, 100, 30), "weak", 0, ""},
		{"nobody left to report others", evenSums(8, 50, 4), evenSums(54, 100, 30), "too_few", 0, ""},
		{"the usual number is not high", evenSums(15, 50, 30), evenSums(25, 100, 30), "too_few", 0, ""},
		{"no station at all", stationSums{Reporters: 5}, evenSums(40, 100, 30), "weak", 0, ""},
		{"1.39", evenSums(100, 139, 30), evenSums(100, 100, 30), "normal", 1.39, ""},
		{"1.40", evenSums(100, 140, 30), evenSums(100, 100, 30), "above", 1.4, ""},
		{"0.72", evenSums(100, 72, 30), evenSums(100, 100, 30), "normal", 0.72, ""},
		{"0.71", evenSums(100, 71, 30), evenSums(100, 100, 30), "below", 0.71, ""},
		{"124 stations", evenSums(124, 100, 30), evenSums(100, 100, 30), "normal", 1, ""},
		{"125 stations", evenSums(125, 100, 30), evenSums(100, 100, 30), "normal", 1, "more"},
		{"81 stations", evenSums(81, 100, 30), evenSums(100, 100, 30), "normal", 1, ""},
		{"80 stations", evenSums(80, 100, 30), evenSums(100, 100, 30), "normal", 1, "fewer"},
	}
	for _, c := range cases {
		got := read(c.now, c.usual)
		if got.Meaning != stationMeaningPerStation || got.Reason != "" || got.Level != c.level || got.Note != c.note || got.GoodDays != 28 {
			t.Errorf("%s: %+v, want level %s and note %q", c.name, got, c.level, c.note)
		}
		if (got.Ratio == nil) != (c.ratio == 0) || (got.Ratio != nil && *got.Ratio != c.ratio) || (got.Ratio == nil) != (got.PerStation == nil) {
			t.Errorf("%s: ratio %v, per station %v, want %v", c.name, got.Ratio, got.PerStation, c.ratio)
		}
		if got.Stations == nil || *got.Stations != c.now.counted() || got.UsualStations == nil || *got.UsualStations != c.usual.counted() || got.SentReports == nil || *got.SentReports != c.now.Reports {
			t.Errorf("%s: numbers %+v", c.name, got)
		}
	}

	// Stations heard only once count neither as stations nor with their report.
	got := read(stationSums{Stations: 60, Once: 20, Reports: 4020, Reporters: 9}, evenSums(40, 100, 30))
	if *got.Ratio != 1 || got.Note != "" || *got.Stations != 40 || *got.SentReports != 4020 {
		t.Errorf("stations heard once: %+v", got)
	}
}

func TestStationBandKeepsAllReports(t *testing.T) {
	const day, slot = int64(20800), 16
	band160 := feedBandIndex("160m")
	now := evenSums(50, 100, 30)
	noNumbers := func(name string, b stationBand, reason string, days int) {
		t.Helper()
		if b.Meaning != stationMeaningAllReports || b.Reason != reason || b.GoodDays != days {
			t.Errorf("%s: %+v, want all_reports, %s, %d days", name, b, reason, days)
		}
		if b.Level != "" || b.Note != "" || b.Ratio != nil || b.PerStation != nil || b.UsualPerStation != nil || b.Stations != nil || b.UsualStations != nil || b.SentReports != nil {
			t.Errorf("%s: carries numbers: %+v", name, b)
		}
	}

	// AE3: ten good days, on one of which nobody was on 160m.
	h := stationDays(10, []int{slot}, day, evenSums(40, 100, 30))
	for d := day - 9; d < day; d++ {
		h.add(fromHereDaySlot{Day: d, Slot: slot}, band160, evenSums(40, 100, 30))
	}
	if b := readStationBand("20m", now, usualOf(t, h, slot, day, station20m), true); b.Meaning != stationMeaningPerStation || b.GoodDays != 10 {
		t.Errorf("AE3 20m: %+v", b)
	}
	noNumbers("AE3 160m", readStationBand("160m", now, usualOf(t, h, slot, day, band160), true), stationReasonLearning, 9)
	h = stationDays(9, []int{slot}, day, evenSums(40, 100, 30))
	noNumbers("nine good days", readStationBand("20m", now, usualOf(t, h, slot, day, station20m), true), stationReasonLearning, 9)

	// AE8: a thin area stays with all reports, also on a busy day.
	h = stationDays(28, []int{slot}, day, evenSums(6, 100, 30))
	noNumbers("AE8", readStationBand("20m", evenSums(25, 100, 30), usualOf(t, h, slot, day, station20m), true), stationReasonFewStations, 28)
	noNumbers("a band that is never used", readStationBand("2m", stationSums{}, usualOf(t, h, slot, day, feedBandIndex("2m")), true), stationReasonFewStations, 28)

	noNumbers("incomplete", readStationBand("20m", now, usualOf(t, h, slot, day, station20m), false), stationReasonIncomplete, 28)
}

func TestStationUsualGoodDays(t *testing.T) {
	const day, slot = int64(20800), 16
	h := stationDays(35, []int{slot}, day, evenSums(40, 100, 30))
	short, low := fromHereDaySlot{Day: day - 1, Slot: slot}, fromHereDaySlot{Day: day - 2, Slot: slot}
	h.Coverage[short] = stationCoverage{Minutes: 29, World: 1000}
	h.Coverage[low] = stationCoverage{Minutes: 30, World: 590}
	h.Coverage[fromHereDaySlot{Day: day - 3, Slot: slot}] = stationCoverage{Minutes: 30, World: 600}
	delete(h.Coverage, fromHereDaySlot{Day: day - 4, Slot: slot}) // unknown
	h.Coverage[fromHereDaySlot{Day: day, Slot: slot}] = stationCoverage{Minutes: 30, World: 1000}
	days, world := h.goodDays(slot, day)
	if len(days) != 28 || days[0] != day-3 || days[1] != day-5 || days[27] != day-31 || world != 1000 {
		t.Fatalf("good days %v, world %v", days, world)
	}

	// Zero stations on a good day without a row lower the usual number of
	// stations, but say nothing about the reports per station.
	h = stationDays(12, []int{slot}, day, evenSums(40, 100, 30))
	for d := day - 7; d < day; d++ {
		delete(h.Rows, fromHereDaySlot{Day: d, Slot: slot})
	}
	if u := usualOf(t, h, slot, day, station20m); u.Days != 12 || u.NumberDays != 5 || u.Stations != 0 || u.PerStation != 100 {
		t.Errorf("usual %+v", u)
	}
}

func TestStationUsualOfTwoHalfHours(t *testing.T) {
	end := stationTestStart + 50*60 // the window is 08:20 to 08:50
	day := utcDayIndex(end)
	h := stationDays(28, []int{16}, day, evenSums(30, 60, 12))
	for k, v := range stationDays(20, []int{17}, day, evenSums(60, 90, 24)).Rows {
		h.Rows[k], h.Coverage[k] = v, stationCoverage{Minutes: 30, World: 4000}
	}
	u, world := h.usual(fromHereWindowSegments(end, 30), day)
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if got := u[station20m]; got.Days != 20 || !near(got.PerStation, 80) || !near(got.Stations, 50) || !near(got.Reporters, 20) || !near(world, 3000) {
		t.Errorf("usual %+v, world %v", got, world)
	}

	// 23:45 to 00:15: the first half hour lies on the day before.
	end = (day+1)*86400 + 15*60
	h = newStationHistory()
	for i := int64(1); i <= 12; i++ {
		for _, k := range []fromHereDaySlot{{Day: day - i, Slot: 47}, {Day: day + 1 - i, Slot: 0}} {
			h.Coverage[k] = stationCoverage{Minutes: 30, World: 1000}
			h.add(k, station20m, evenSums(40, 100, 30))
		}
	}
	h.Coverage[fromHereDaySlot{Day: day, Slot: 47}] = stationCoverage{Minutes: 30, World: 1000} // the live window itself
	if u, _ := h.usual(fromHereWindowSegments(end, 30), day+1); u[station20m].Days != 12 || u[station20m].Stations != 40 {
		t.Errorf("over midnight: %+v", u[station20m])
	}
}

type fakeStationHistory struct {
	h      *stationHistory
	anchor string // the only block with values, "" = every block
	delay  time.Duration
	err    error
}

func (f *fakeStationHistory) StationHistory(_ context.Context, anchor string, _ []int, _, _ int64) (*stationHistory, error) {
	time.Sleep(f.delay)
	if f.anchor != "" && f.anchor != anchor {
		return newStationHistory(), f.err
	}
	return f.h, f.err
}

func withStationHistory(t *testing.T, src stationHistorySource) {
	t.Helper()
	saved, wait := stationHistoryStore, stationHistoryWait
	stationHistoryStore = func() stationHistorySource { return src }
	stationHistoryCache.reset()
	t.Cleanup(func() {
		stationHistoryStore, stationHistoryWait = saved, wait
		stationHistoryCache.reset()
	})
}

// stationLive counts n stations of JO32 on 20m, each heard in every minute of
// [from, to) in which skip is false.
func stationLive(n int, from, to int64, skip func(minute int64) bool) *stationCounter {
	h := stationTestHub()
	for m := from; m < to; m += 60 {
		for i := 0; i < n && !skip((m-from)/60); i++ {
			h.history = append(h.history, stationReport(m, fmt.Sprintf("XX%dAAA", i), "JO32", "N0CALL", "FN31"))
		}
	}
	c := newStationCounter()
	c.pass(h, to)
	return c
}

func TestStationBandsLiveWindow(t *testing.T) {
	withRetention(t, 60)
	withCleanFeedLag(t)
	wallNow := stationTestStart + 1800
	block := stationBlockIndex("JO32")
	never := func(int64) bool { return false }
	hist := stationDays(28, []int{15, 16}, utcDayIndex(wallNow), evenSums(40, 30, 0))
	read := func(c *stationCounter, h *stationHistory, now int64) stationBand {
		t.Helper()
		bands := readStationBands(c, h, block, stationWindowStart(now))
		if len(bands) != clusterBandSlots {
			t.Fatalf("%d entries, want one per band", len(bands))
		}
		return *stationEntryFor(bands, "20m")
	}
	incomplete := func(name string, b stationBand) {
		t.Helper()
		if b.Reason != stationReasonIncomplete {
			t.Errorf("%s: %+v, want incomplete", name, b)
		}
	}
	full := stationLive(40, stationTestStart-1800, wallNow, never)

	// 40 stations × 30 minutes are 1200 reports of the world, 1000 are usual.
	setLiveHistory(t, stationTestStart-3600, 0, 0)
	if b := read(full, hist, wallNow+59); b.Meaning != stationMeaningPerStation || *b.Ratio != 1 {
		t.Errorf("complete window: %+v", b)
	}
	for minute, want := range map[int64]string{28: stationMeaningPerStation, 27: stationMeaningPerStation, 26: stationMeaningAllReports} {
		late := stationLive(40, stationTestStart, wallNow, func(m int64) bool { return m >= minute })
		if b := read(late, hist, wallNow); b.Meaning != want {
			t.Errorf("reports up to minute %d: %+v, want %s", minute, b, want)
		}
	}
	incomplete("an empty minute in the middle", read(stationLive(40, stationTestStart, wallNow, func(m int64) bool { return m == 12 }), hist, wallNow))
	incomplete("no stored days", read(full, nil, wallNow))
	incomplete("a counter that has not started", read(newStationCounter(), hist, wallNow))

	for _, c := range []struct {
		world int64
		want  string
	}{{2000, stationMeaningPerStation}, {2034, stationMeaningAllReports}} { // 1200 are 60% and 59%
		h := stationDays(28, []int{16}, utcDayIndex(wallNow), evenSums(40, 30, 0))
		for k := range h.Coverage {
			h.Coverage[k] = stationCoverage{Minutes: 30, World: c.world}
		}
		if b := read(full, h, wallNow); b.Meaning != c.want {
			t.Errorf("usual world total %d: %+v, want %s", c.world, b, c.want)
		}
	}

	setLiveHistory(t, stationTestStart-3600, stationTestStart+600, stationTestStart+630)
	incomplete("the restart gap", read(full, hist, wallNow))
	setLiveHistory(t, stationTestStart+60, 0, 0)
	incomplete("a history that begins later", read(full, hist, wallNow))

	// A feed that runs 5 minutes late moves the window by 5 minutes.
	setLiveHistory(t, stationTestStart-3600, 0, 0)
	feedArrivals(&pskrFeedLag, wallNow-5, 500, 300, 300)
	if got, want := stationWindowStart(wallNow), stationTestStart-300; got != want {
		t.Errorf("late feed: window from %d, want %d", got, want)
	}
	if b := read(full, hist, wallNow); b.Meaning != stationMeaningPerStation {
		t.Errorf("late feed: %+v", b)
	}
}

func TestStationHistorySlowDatabase(t *testing.T) {
	end := stationTestStart + 1800
	src := &fakeStationHistory{h: newStationHistory(), delay: 150 * time.Millisecond}
	withStationHistory(t, src)
	stationHistoryWait = 10 * time.Millisecond
	started := time.Now()
	if stationHistoryFor("JN08", end) != nil {
		t.Fatal("a slow read must not block the request")
	}
	if d := time.Since(started); d > 100*time.Millisecond {
		t.Errorf("waited %v", d)
	}
	stationHistoryWait = 5 * time.Second
	if stationHistoryFor("JN08", end) != src.h {
		t.Fatal("the next call must have the values of the first read")
	}
	withStationHistory(t, nil)
	stationHistoryStore = func() stationHistorySource { return nil }
	if stationHistoryFor("JN08", end) != nil {
		t.Fatal("no store, no history")
	}
}

// withStationWord sets up one moment for the handlers: the seeded 15m band of
// JO62 in the present figures, and in the station counts 20m with 60 stations
// at their usual 40 with half the reports each, 15m with too few days, and 80m
// with nobody heard where usually 54 stations are, while others are reported.
func withStationWord(t *testing.T, now int64, on bool) {
	t.Helper()
	baseline, counts, word := dxBaseline, stationCounts, stationWordOn
	t.Cleanup(func() { dxBaseline, stationCounts, stationWordOn = baseline, counts, word })
	dxBaseline, stationWordOn = seedHotBandsRisingEngine(now), on
	withHubHistory(t, seededHotBandsHistory(now))
	resetAreaIndex(t)
	withCleanFeedLag(t)
	setLiveHistory(t, now-3*3600, 0, 0)

	h := stationTestHub()
	for m := now/60 - 60; m <= now/60+1; m++ {
		for i := 0; i < 60; i++ {
			h.history = append(h.history, stationReport(m*60, fmt.Sprintf("XX%dAAA", i), "JO62", "N0CALL", "FN31"))
		}
	}
	for i := 0; i < 12; i++ {
		heard := stationReport(now-600, "N0CALL", "FN31", fmt.Sprintf("XX%dBBB", i), "JO62")
		heard.B = "80m"
		h.history = append(h.history, heard)
	}
	stationCounts = newStationCounter()
	stationCounts.pass(h, now)

	today := utcDayIndex(now)
	hist := newStationHistory()
	for d := today - 36; d <= today; d++ {
		for slot := 0; slot < SlotsOfDay; slot++ {
			k := fromHereDaySlot{Day: d, Slot: slot}
			hist.Coverage[k] = stationCoverage{Minutes: 30, World: 1800}
			hist.add(k, station20m, evenSums(40, 60, 20))
			hist.add(k, feedBandIndex("80m"), evenSums(54, 30, 20))
			if d >= today-4 {
				hist.add(k, feedBandIndex("15m"), evenSums(40, 30, 20))
			}
		}
	}
	withStationHistory(t, &fakeStationHistory{h: hist, anchor: "JN68"})
}

func TestStationBandsInTheHandlers(t *testing.T) {
	now := time.Now().Unix()
	get := func(h http.HandlerFunc, path string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		delete(out, "generated_at")
		return out
	}
	const dx, hot = "/api/dx_conditions?qth=JO62QM&minutes=", "/api/hot_bands?qth=JO62QM&minutes=15"

	withStationWord(t, now, false)
	offDX, offHot := get(dxConditionsHandler, dx+"15"), get(hotBandsHandler, hot+"&include=15m,20m")
	for _, off := range []map[string]any{offDX, offHot} {
		if _, ok := off["station_bands"]; ok {
			t.Fatal("switch off: station_bands in the answer")
		}
	}

	stationWordOn = true
	onDX, onHot := get(dxConditionsHandler, dx+"15"), get(hotBandsHandler, hot+"&include=15m,20m")
	list := mustJSON(t, onDX["station_bands"])
	if n := len(onDX["station_bands"].([]any)); n != clusterBandSlots {
		t.Fatalf("%d entries, want one for each band", n)
	}
	if got := mustJSON(t, onHot["station_bands"]); got != list {
		t.Errorf("hot_bands differs from dx_conditions:\n%s\n%s", got, list)
	}
	if _, ok := get(hotBandsHandler, hot)["station_bands"]; ok {
		t.Error("hot_bands without include: station_bands in the answer")
	}
	for _, minutes := range []string{"30", "60"} {
		if got := mustJSON(t, get(dxConditionsHandler, dx+minutes)["station_bands"]); got != list {
			t.Errorf("minutes=%s changes the list:\n%s\n%s", minutes, got, list)
		}
	}
	// Nothing else depends on the switch.
	delete(onDX, "station_bands")
	delete(onHot, "station_bands")
	if mustJSON(t, onDX) != mustJSON(t, offDX) || mustJSON(t, onHot) != mustJSON(t, offHot) {
		t.Error("the switch changes another field")
	}

	bands := stationBandsFor(true, "JN68", now)
	for band, want := range map[string]string{
		"20m":  `{"band":"20m","good_days":28,"level":"below","meaning":"per_station","note":"more","ratio":0.5,"reports_per_station":30,"sent_reports":1800,"stations":60,"usual_reports_per_station":60,"usual_stations":40}`,
		"80m":  `{"band":"80m","good_days":28,"level":"weak","meaning":"per_station","sent_reports":0,"stations":0,"usual_reports_per_station":30,"usual_stations":54}`,
		"160m": `{"band":"160m","good_days":28,"meaning":"all_reports","reason":"few_stations"}`,
	} {
		if got := mustJSON(t, stationEntryFor(bands, band)); got != want {
			t.Errorf("%s: %s, want %s", band, got, want)
		}
	}
	for _, b := range onDX["bands"].([]any) {
		if b.(map[string]any)["band"] == "80m" {
			t.Error("80m has no live report and must not be in bands[]")
		}
	}
	if stationBandsFor(true, "", now) != nil {
		t.Error("an unknown cluster has a list")
	}
}

// It needs a scratch database, see stationTestStore.
func TestStationHistoryAgainstPostgres(t *testing.T) {
	s, ctx := stationTestStore(t), context.Background()
	sums := stationSums{Stations: 3, Once: 1, Reports: 8, Reporters: 2}
	if err := s.writeStationHalfHour(ctx, stationHalfHour{Start: stationTestStart, CoveredMinutes: 30, World: 1000, Rows: []stationBlockSums{
		{Block: stationBlockIndex("JO32"), Band: station20m, stationSums: sums},
		{Block: stationBlockIndex("FN31"), Band: station20m, stationSums: stationSums{Reporters: 4}},
	}}); err != nil {
		t.Fatal(err)
	}
	day, jo := utcDayIndex(stationTestStart), stationBlockAnchor(stationBlockIndex("JO32"))
	hist, err := s.StationHistory(ctx, jo, []int{16, 17}, day-1, day)
	if err != nil {
		t.Fatal(err)
	}
	key := fromHereDaySlot{Day: day, Slot: 16}
	if len(hist.Coverage) != 1 || hist.Coverage[key] != (stationCoverage{Minutes: 30, World: 1000}) {
		t.Errorf("history coverage = %+v", hist.Coverage)
	}
	if len(hist.Rows) != 1 || hist.Rows[key][station20m] != sums {
		t.Errorf("history rows = %+v, want only the ones of JO32", hist.Rows)
	}
	for name, read := range map[string]func() (*stationHistory, error){
		"another half hour": func() (*stationHistory, error) { return s.StationHistory(ctx, jo, []int{17}, day-1, day) },
		"earlier days":      func() (*stationHistory, error) { return s.StationHistory(ctx, jo, []int{16}, day-9, day-1) },
	} {
		if h, err := read(); err != nil || len(h.Coverage) != 0 || len(h.Rows) != 0 {
			t.Errorf("%s: %+v, %v, want nothing", name, h, err)
		}
	}
}
