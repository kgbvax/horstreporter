package main

import (
	"encoding/json"
	"math"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"horstreporter/internal/region"
)

func TestChaseCoefChance(t *testing.T) {
	c := chaseCoef{c0: -2, paths: 1}
	if p := c.chance(chaseFigureInput{pathSum: math.E*math.E - 1, region: "NA", band: "20m"}); math.Abs(p-0.5) > 1e-9 {
		t.Errorf("chance %v, want 0.5", p)
	}
	// A region without a name takes the average of the 11 values.
	c = chaseCoef{region: map[string]float64{"NA": -11}}
	if v := c.regionValue("??"); math.Abs(v+1) > 1e-9 {
		t.Errorf("average region value %v, want -1", v)
	}
}

// confirmJO32 lets JO32 count as tested, with the shared values. The shipped
// list and the own values change with each fit, and most tests are not about
// them.
func confirmJO32(t *testing.T) {
	squares, coef := chaseConfirmedSquares, chaseAreaCoef
	chaseConfirmedSquares, chaseAreaCoef = map[string]bool{"JO32": true}, nil
	t.Cleanup(func() { chaseConfirmedSquares, chaseAreaCoef = squares, coef })
}

func usualInput(paths, usual float64) chaseFigureInput {
	return chaseFigureInput{pathSum: paths, usual: usual, hasUsual: true, region: "NA", band: "20m"}
}

func TestChaseChanceFollowsTheUsualCount(t *testing.T) {
	weak, strong := chaseChance("JO32", usualInput(8, 2)), chaseChance("JO32", usualInput(8, 200))
	if weak > strong/2 {
		t.Errorf("usual count 2 gives %.3f, 200 gives %.3f: the first must be clearly lower", weak, strong)
	}
}

func TestChaseConfidenceOf(t *testing.T) {
	for name, c := range map[string]struct {
		p    float64
		s    chaseStrength
		want chaseConfidence
	}{
		"a third for SSB":     {0.60, chaseStrength{pathSum: 3, cwShare: 1, ssbShare: 1.0 / 3}, chaseConfidence{FT8: 60, CW: 60, SSB: 20}},
		"no paths":            {0.45, chaseStrength{}, chaseConfidence{FT8: 45}},
		"never 0 for FT8":     {clampChaseChance(0.0001), chaseStrength{}, chaseConfidence{FT8: 1}},
		"never 100 for FT8":   {clampChaseChance(0.9999), chaseStrength{cwShare: 1}, chaseConfidence{FT8: 99, CW: 99}},
		"no usual, no report": {chaseChance("JO32", usualInput(0, 0)), chaseStrength{}, chaseConfidence{FT8: 1}},
	} {
		if got := chaseConfidenceOf(c.p, c.s); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}

// All shipped sets: more evidence never lowers a figure, and the sign raises it.
func TestChaseShippedSetsAreMonotone(t *testing.T) {
	sums := []float64{0, 0.1, 0.5, 1, 2, 3, 5, 10, 30, 100, 300, 1000}
	sets := map[string]*chaseCoef{"usual": &chaseCoefUsual, "no usual": &chaseCoefNoUsual}
	for area, p := range chaseAreaCoef {
		sets[area+" usual"], sets[area+" no usual"] = &p.usual, &p.noUsual
	}
	for name, c := range sets {
		for _, b := range append(slices.Clone(propIntelBandOrder), "") {
			for _, r := range append(region.AllRegions(), region.Unknown) {
				in := chaseFigureInput{region: string(r), band: b}
				prev, prevHeard := -1.0, -1.0
				for _, s := range sums {
					in.pathSum, in.heard = s, false
					p := c.chance(in)
					in.heard = true
					h := c.chance(in)
					if p < prev || h < prevHeard || h < p || s <= 10 && h == p {
						t.Fatalf("%s %s %s sum %v: %v after %v, heard %v after %v", name, b, r, s, p, prev, h, prevHeard)
					}
					prev, prevHeard = p, h
				}
				in.pathSum, in.heard, prev = 2, false, -1
				for _, in.usual = range sums {
					if p := c.chance(in); p < prev {
						t.Fatalf("%s %s %s usual %v: %v after %v", name, b, r, in.usual, p, prev)
					} else {
						prev = p
					}
				}
			}
		}
		for _, r := range region.AllRegions() {
			if _, ok := c.region[string(r)]; !ok {
				t.Errorf("%s: no value for region %s", name, r)
			}
		}
		if len(c.region) != len(region.AllRegions()) || len(c.band) != 8 {
			t.Errorf("%s: %d regions, %d bands", name, len(c.region), len(c.band))
		}
	}
}

// An area with its own values uses them, and its neighbour the shared ones.
func TestChaseChancePicksTheSetOfTheArea(t *testing.T) {
	own := &chaseCoefPair{usual: chaseCoef{c0: 1}, noUsual: chaseCoef{c0: -1}}
	saved := chaseAreaCoef
	chaseAreaCoef = map[string]*chaseCoefPair{"JO32": own}
	t.Cleanup(func() { chaseAreaCoef = saved })
	in := usualInput(8, 20)
	if got, want := chaseChance("JO32", in), own.usual.chance(in); got != want {
		t.Errorf("own set: %v, want %v", got, want)
	}
	if got, want := chaseChance("JO31", in), chaseCoefUsual.chance(in); got != want {
		t.Errorf("neighbour: %v, want %v", got, want)
	}
	in.usual, in.hasUsual = 0, false
	if got, want := chaseChance("JO32", in), own.noUsual.chance(in); got != want {
		t.Errorf("own set without usual values: %v, want %v", got, want)
	}
}

func TestChaseFigureInfo(t *testing.T) {
	confirmJO32(t)
	ok := chaseFigureInput{hasUsual: true, region: "NA", band: "20m"}
	with := func(f func(*chaseFigureInput)) chaseFigureInput { in := ok; f(&in); return in }
	for name, c := range map[string]struct {
		in   chaseFigureInput
		home string
		km   float64
		want []string
	}{
		"confirmed":      {ok, "JO32", 6000, []string{}},
		"neighbour":      {ok, "JO31", 6000, []string{"area"}},
		"near":           {ok, "JO32", 1500, []string{"distance"}},
		"60m":            {with(func(in *chaseFigureInput) { in.band = "60m" }), "JO32", 6000, []string{"band"}},
		"no usual":       {with(func(in *chaseFigureInput) { in.hasUsual = false }), "JO32", 6000, []string{"no_usual"}},
		"unknown region": {with(func(in *chaseFigureInput) { in.hasUsual, in.region = false, "??" }), "JO32", 12000, []string{"region", "no_usual"}},
	} {
		got := chaseFigureInfoOf(c.in, c.home, "feed", c.km)
		if !reflect.DeepEqual(got.NotConfirmed, c.want) || got.Confirmed != (len(c.want) == 0) || (got.Basis == chaseBasisUsual) != c.in.hasUsual {
			t.Errorf("%s: %+v, want %v", name, got, c.want)
		}
	}
	if got := chaseFigureInfoOf(ok, "JO32", "dxcc", 6000); got.Confirmed || !reflect.DeepEqual(got.NotConfirmed, []string{"place"}) {
		t.Errorf("a station at the centre of its country: %+v", got)
	}
	if raw, _ := json.Marshal(chaseFigureInfoOf(ok, "JO32", "feed", 6000)); string(raw) != `{"basis":"usual","confirmed":true,"not_confirmed":[]}` {
		t.Errorf("JSON: %s", raw)
	}
}

// 12:40 UTC predicts 12:40 to 13:10: two thirds of the slot of 12:30, one
// third of the slot of 13:00.
func TestChaseUsualAt(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 40, 0, 0, time.UTC).Unix()
	day := fromHereDaySums{
		sums:    []fromHereSlotSum{{Band: "20m", Region: "NA", Slot: 25, Sum: 300}, {Band: "20m", Region: "NA", Slot: 26, Sum: 600}},
		covered: map[int]int{25: 10, 26: 10},
	}
	u := chaseUsualAt(day, now)
	if n, ok := u.count("20m", "NA"); !ok || math.Abs(n-40) > 1e-9 {
		t.Errorf("usual count %v %v, want 40", n, ok)
	}
	if n, ok := u.count("20m", "JA"); !ok || n != 0 {
		t.Errorf("a cell without reports is a real 0: %v %v", n, ok)
	}
	if _, ok := u.count("20m", "??"); ok {
		t.Error("a region without a name has no usual count")
	}
	day.covered[26] = propIntelMinSampleDays - 1
	if chaseUsualAt(day, now) != nil {
		t.Error("too few covered days must count as missing")
	}
	// At the half hour one slot counts alone, so the next slot does not matter.
	if n, ok := chaseUsualAt(day, now-600).count("20m", "NA"); !ok || n != 30 {
		t.Errorf("at 12:30: %v %v, want 30", n, ok)
	}
	// 23:50 reaches into the first slot of the next day.
	day.covered = map[int]int{47: 3, 0: 3}
	day.sums = []fromHereSlotSum{{Band: "20m", Region: "NA", Slot: 47, Sum: 9}, {Band: "20m", Region: "NA", Slot: 0, Sum: 90}}
	if n, _ := chaseUsualAt(day, now+(11*60+10)*60).count("20m", "NA"); math.Abs(n-21) > 1e-9 {
		t.Errorf("at 23:50: %v, want 21", n)
	}
}

func chaseGet(t *testing.T, q url.Values) chaseCheckResponse {
	t.Helper()
	var out chaseCheckResponse
	if rec := getChaseCheck(t, q); json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	return out
}

// coveredDays is a source with the same number of covered days in each slot
// and the same count for North America on 20m.
func coveredDays(days int) *fakeDaySource {
	f := &fakeDaySource{covered: map[int]int{}}
	for s := 0; s < almanacSeasonSlotsPerDay; s++ {
		f.covered[s] = days
		f.sums = append(f.sums, fromHereSlotSum{Band: "20m", Region: "NA", Slot: s, Sum: int64(100 * days)})
	}
	return f
}

func TestChaseCheckBasis(t *testing.T) {
	confirmJO32(t)
	withHubHistory(t, chaseHistory(time.Now().Unix()))
	q := url.Values{"qth": {"JO32"}, "calls": {"W1AW:20m:FN31,3Y0XX:20m:JD15,EA8XX:20m:IL18"}}

	withFromHereDaySource(t, coveredDays(2))
	if f := chaseGet(t, q).Stations[0].Figure; f == nil || f.Basis != "no_usual" || f.Confirmed || !slices.Equal(f.NotConfirmed, []string{"no_usual"}) {
		t.Errorf("2 covered days: %+v", f)
	}
	withFromHereDaySource(t, coveredDays(3))
	st := chaseGet(t, q).Stations
	if f := st[0].Figure; f == nil || f.Basis != "usual" || !f.Confirmed {
		t.Errorf("3 covered days: %+v", f)
	}
	// Bouvet lies in no region.
	if f := st[1].Figure; f == nil || f.Basis != "no_usual" || f.Confirmed || !slices.Contains(f.NotConfirmed, "region") {
		t.Errorf("Bouvet: %+v", f)
	}
	if st[1].ConfidencePct == nil {
		t.Error("a region without a name still has a figure")
	}
	// The same request from the neighbour square.
	q.Set("qth", "JO31")
	if f := chaseGet(t, q).Stations[0].Figure; f == nil || f.Confirmed || !slices.Equal(f.NotConfirmed, []string{"area"}) {
		t.Errorf("JO31: %+v", f)
	}
	// 1500 km away.
	if f := chaseGet(t, url.Values{"qth": {"JO32"}, "calls": {"EA1XX:20m:IM68"}}).Stations[0]; f.DX.DistanceKm > 3000 || !slices.Equal(f.Figure.NotConfirmed, []string{"distance"}) {
		t.Errorf("near station: %+v %+v", f.DX, f.Figure)
	}
}

// The answer takes the own values of the home area, also for a longer locator
// in lower case, and the shared ones next to it.
func TestChaseCheckUsesTheSetOfTheHomeArea(t *testing.T) {
	confirmJO32(t)
	sure := chaseCoefPair{usual: chaseCoef{c0: 50}, noUsual: chaseCoef{c0: 50}}
	chaseAreaCoef = map[string]*chaseCoefPair{"JO32": &sure}
	withHubHistory(t, chaseHistory(time.Now().Unix()))
	ft8 := func(qth string) int {
		return chaseGet(t, url.Values{"qth": {qth}, "calls": {"W1AW:20m:FN31"}}).Stations[0].ConfidencePct.FT8
	}
	if own, longer, next := ft8("JO32"), ft8("jo32ab"), ft8("JO31"); own != 99 || longer != 99 || next == 99 {
		t.Errorf("JO32 %d, jo32ab %d, JO31 %d: want 99, 99 and less", own, longer, next)
	}
}

// A slow source does not hold the request, and its answer serves the next one.
func TestChaseCheckSlowUsualValues(t *testing.T) {
	withHubHistory(t, chaseHistory(time.Now().Unix()))
	src := coveredDays(3)
	src.delay = 2 * time.Second
	withFromHereDaySource(t, src)
	q := url.Values{"qth": {"JO32"}, "calls": {"W1AW:20m:FN31"}}
	start := time.Now()
	first := chaseGet(t, q).Stations[0]
	if d := time.Since(start); d > 1500*time.Millisecond || first.Figure.Basis != "no_usual" {
		t.Errorf("first answer after %v: %+v", d, first.Figure)
	}
	time.Sleep(time.Until(start.Add(src.delay + 200*time.Millisecond)))
	if second := chaseGet(t, q).Stations[0]; second.Figure.Basis != "usual" {
		t.Errorf("second answer: %+v", second.Figure)
	}
}

// No path, no sign, 12 active stations in the region: a few percent, and the
// answer shows both numbers.
func TestChaseCheckSilentPathIsASmallChance(t *testing.T) {
	now := time.Now().Unix()
	h := chaseFeedRunning(now, 30*60, 0)
	for i := 0; i < 6; i++ {
		c := string(rune('A' + i))
		h = append(h, MQTTMessage{T: now - 60, SC: "W1A" + c, SL: "FN31AA", RC: "W2A" + c, RL: "FN20AA", B: "20m", MD: "FT8"})
	}
	withHubHistory(t, h)
	withFromHereDaySource(t, coveredDays(3))
	st := chaseGet(t, url.Values{"qth": {"JO32"}, "calls": {"XX1AAA:20m:FN31"}}).Stations[0]
	if st.Evidence.Paths != 0 || st.Evidence.StationsNearDX != 12 {
		t.Fatalf("evidence: %+v", st.Evidence)
	}
	if c := *st.ConfidencePct; c.FT8 < 1 || c.FT8 > 5 || c.CW != 0 || c.SSB != 0 {
		t.Errorf("figure: %+v", c)
	}
	withHubHistory(t, append(h, MQTTMessage{T: now - 240, SC: "XX1AAA", SL: "FN31AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: 3}))
	heard := chaseGet(t, url.Values{"qth": {"JO32"}, "calls": {"XX1AAA:20m:FN31"}})
	if h := heard.Stations[0]; h.ConfidencePct.FT8 <= st.ConfidencePct.FT8 || h.ConfidencePct.CW != 0 || h.ConfidencePct.SSB != 0 || h.HeardNear == nil || h.Evidence.Paths != 0 {
		t.Errorf("heard near: %+v %+v", h.ConfidencePct, h.HeardNear)
	}
	if s := chaseSummary(&heard); !strings.Contains(s, "no path evidence") || !strings.Contains(s, "FT8 ") || !strings.Contains(s, "heard near you 4 min ago") {
		t.Errorf("summary %q", s)
	}
}

func TestChaseCheckAnswerFields(t *testing.T) {
	confirmJO32(t)
	now := time.Now().Unix()
	withHubHistory(t, append(chaseHistory(now), MQTTMessage{T: now - 240, SC: "W1AW", SL: "FN31AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: 3}))
	body := getChaseCheck(t, url.Values{"qth": {"JO32"}, "calls": {"W1AW:20m:FN31,Q1ZZZ:20m"}}).Body.String()
	for _, want := range []string{
		`"figure_version":2`, `"figure_meaning":"ft8 is the chance`, `"estimated_modes":["cw","ssb"]`,
		`"confidence_pct":{"ft8":`, `"heard_near":{"reports":1,"newest_age_s":24`, `"figure":{"basis":"no_usual","confirmed":false,"not_confirmed":["no_usual"]}`,
		`"heard_near":null,"figure":null,"no_figure_reason":"unknown_station"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("answer lacks %s: %s", want, body)
		}
	}
	if strings.Count(body, "no_figure_reason") != 1 {
		t.Errorf("a station with a figure has no reason: %s", body)
	}
	for _, want := range []string{"30 minutes", "at least 5 reports", "no promise for your own station", "estimates without a test"} {
		if !strings.Contains(chaseFigureMeaning, want) {
			t.Errorf("the meaning lacks %q", want)
		}
	}
}

func TestChaseCheckLateFeed(t *testing.T) {
	withRetention(t, 60)
	withCleanFeedLag(t)
	now := time.Now().Unix()
	since, gapStart, gapEnd := liveHistoryCompleteSince.Load(), liveHistoryGapStart.Load(), liveHistoryGapEnd.Load()
	t.Cleanup(func() {
		liveHistoryCompleteSince.Store(since)
		liveHistoryGapStart.Store(gapStart)
		liveHistoryGapEnd.Store(gapEnd)
	})
	const min = int64(60)
	for name, c := range map[string]struct {
		lag      int64 // measured delay, 0 = no arrivals measured
		newest   int64 // age of the newest report
		complete int64 // the history is complete since this many seconds, 0 = always
		gap      [2]int64
		outage   [2]int64 // the feed was silent between these ages, without a restart
		late     bool
	}{
		"on time":                    {newest: 2 * min},
		"9 minutes late":             {lag: 9 * min, newest: 9 * min},
		"11 minutes late":            {lag: 11 * min, newest: 9 * min, late: true},
		"45 minutes late":            {lag: 45 * min, newest: 9 * min, late: true},
		"nothing newer than 12 min":  {newest: 12 * min, late: true},
		"started 5 minutes ago":      {newest: min, complete: 5 * min, late: true},
		"started 25 minutes ago":     {newest: min, complete: 25 * min},
		"restart gap of 5 minutes":   {newest: min, gap: [2]int64{15 * min, 10 * min}},
		"restart gap of 12 minutes":  {newest: min, gap: [2]int64{20 * min, 8 * min}, late: true},
		"a gap before the window":    {newest: min, gap: [2]int64{55 * min, 35 * min}},
		"a clock that runs too fast": {newest: -20 * min, late: true},
		// The feed is back and its reports are young again.
		"feed outage of 27 minutes":             {lag: min / 2, newest: min / 2, outage: [2]int64{28 * min, min}, late: true},
		"feed outage of 15 minutes":             {lag: min / 2, newest: min / 2, outage: [2]int64{20 * min, 5 * min}, late: true},
		"feed outage of 8 minutes":              {lag: min / 2, newest: min / 2, outage: [2]int64{20 * min, 12 * min}},
		"an outage before the window":           {lag: min / 2, newest: min / 2, outage: [2]int64{55 * min, 31 * min}},
		"outage of 12 minutes, no lag measured": {newest: min / 2, outage: [2]int64{20 * min, 8 * min}, late: true},
	} {
		pskrFeedLag.reset()
		if c.lag > 0 {
			feedArrivals(&pskrFeedLag, now-1, 1000, c.lag, c.lag+min)
		}
		feed := chaseFeedRunning(now, 59*min, max(c.newest, 0))
		if c.newest < 0 {
			feed = nil
		}
		if c.outage[0] > 0 {
			feed = append(chaseFeedRunning(now, 59*min, c.outage[0]), chaseFeedRunning(now, c.outage[1], c.newest)...)
		}
		withHubHistory(t, append(feed, []MQTTMessage{{T: now - 29*min, SC: "W2XX", SL: "FN20AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: -10},
			{T: now - c.newest, SC: "W2XX", SL: "FN20AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: -10}}...))
		liveHistoryCompleteSince.Store(0)
		if c.complete > 0 {
			liveHistoryCompleteSince.Store(now - c.complete)
		}
		liveHistoryGapStart.Store(0)
		liveHistoryGapEnd.Store(0)
		if c.gap[0] > 0 {
			liveHistoryGapStart.Store(now - c.gap[0])
			liveHistoryGapEnd.Store(now - c.gap[1])
		}
		out := chaseGet(t, url.Values{"qth": {"JO32"}, "calls": {"W1AW:20m:FN31"}})
		st := out.Stations[0]
		if got := st.NoFigureReason == "feed_late"; got != c.late || (st.ConfidencePct == nil) != c.late || (st.Figure == nil) != c.late {
			t.Errorf("%s: late %v, want %v (%+v %q)", name, got, c.late, st.ConfidencePct, st.NoFigureReason)
		}
		if st.DX == nil || st.Evidence == nil {
			t.Errorf("%s: the place and the evidence stay", name)
		}
		if s := chaseSummary(&out); c.late != strings.Contains(s, "no figure because the report feed is late") {
			t.Errorf("%s: summary %q", name, s)
		}
	}
}

// The figure does not depend on reports without an end in the home area, which
// is what lets the replay leave them out. The late-feed rule reads the reports
// that the replay keeps for it.
func TestChaseFigureNeedsOnlyHomeReports(t *testing.T) {
	home := explicitLiveArea("JO32", 1)
	all := chaseHistory(chaseTestNow)
	all = append(all, chaseFeedRunning(chaseTestNow-10, 29*60, 0)...) // a second report in the same minutes
	some := chaseReplayHist(all, home)
	if len(some) >= len(all) {
		t.Fatal("nothing to leave out")
	}
	spots := []chaseSpot{chaseSpotAt("W1AW", "20m", "FN31"), chaseSpotAt("W2XX", "20m", "FN20")}
	in := chaseTestInput(chaseTestNow, nil)
	in.hist = all
	a, lateA := chaseEvaluate(in, spots)
	in.hist = some
	b, lateB := chaseEvaluate(in, spots)
	if lateA || lateB {
		t.Fatalf("late: %v with all reports, %v with some", lateA, lateB)
	}
	for i := range a {
		if a[i].in != b[i].in || *a[i].conf != *b[i].conf {
			t.Errorf("%s: %+v and %+v", spots[i].call, a[i].in, b[i].in)
		}
	}
}
