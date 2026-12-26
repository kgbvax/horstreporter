package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The days that TestAgendaTodayReplay judges: 5 to 23 December 2026. The first
// one has 15 saved days before it.
const (
	agendaReplayFirst = int64(20792)
	agendaReplayLast  = int64(20810)
	// agendaReplayHalf starts the second half of the test days.
	agendaReplayHalf = agendaReplayFirst + 9
)

// The limits of the plan's Success Criteria.
const (
	agendaDoubtfulMaxShare  = 0.40 // on time, at most
	agendaLikelyMinShare    = 0.85 // on time, at least
	agendaEarlyMinShare     = 0.60 // ended early, over all bands that show it
	agendaEarlyBandMinShare = 0.50 // ... and on each of them
	agendaMinCases          = 200
	agendaMinAreas          = 8
	agendaMinDays           = 15
)

var (
	agendaReplayBands = []string{"20m", "17m", "15m", "12m", "10m"}
	// agendaReplayTimes: minutes before the usual start or end.
	agendaReplayTimes = map[string][2]int{
		almanacDoubtful:    {60, 120},
		almanacLikely:      {60, 120},
		almanacMayEndEarly: {90, 120},
	}
)

// agendaTally counts the cases of one judgment on one band at one time. hit is
// "came on time", or for almanacMayEndEarly "ended early".
type agendaTally struct {
	n, hit  int
	half    [2]struct{ n, hit int }
	perArea map[string]int
	days    map[int64]bool
}

func (a *agendaTally) add(area string, day int64, hit bool) {
	if a.perArea == nil {
		a.perArea, a.days = map[string]int{}, map[int64]bool{}
	}
	h := &a.half[0]
	if day >= agendaReplayHalf {
		h = &a.half[1]
	}
	a.n++
	h.n++
	if hit {
		a.hit++
		h.hit++
	}
	a.perArea[area]++
	a.days[day] = true
}

func agendaShare(hit, n int) float64 { return float64(hit) / float64(max(n, 1)) }

func (a *agendaTally) share() float64 { return agendaShare(a.hit, a.n) }

func (a *agendaTally) String() string {
	return fmt.Sprintf("%5.1f%% of %4d  areas %2d  days %2d  halves %3.0f%% of %d, %3.0f%% of %d", 100*a.share(), a.n, len(a.perArea), len(a.days),
		100*agendaShare(a.half[0].hit, a.half[0].n), a.half[0].n, 100*agendaShare(a.half[1].hit, a.half[1].n), a.half[1].n)
}

type agendaTallyKey struct {
	judgment, band string // judgment "" counts every opening or open path
	minutes        int
}

type agendaTallies map[agendaTallyKey]*agendaTally

func (t agendaTallies) at(judgment, band string, minutes int) *agendaTally {
	k := agendaTallyKey{judgment, band, minutes}
	if t[k] == nil {
		t[k] = &agendaTally{}
	}
	return t[k]
}

// verdict holds the switch table against the Success Criteria: wrong lists the
// switches that are on and must be off, idle those that are off and could be on.
func (t agendaTallies) verdict(switches map[string]almanacJudgeSwitch) (wrong, idle []string) {
	report := func(on, passes bool, judgment, band string) {
		switch {
		case on && !passes:
			wrong = append(wrong, band+" "+judgment)
		case !on && passes:
			idle = append(idle, band+" "+judgment)
		}
	}
	coming := func(judgment, band string) bool {
		for _, m := range agendaReplayTimes[judgment] {
			c := t.at(judgment, band, m)
			if c.n < agendaMinCases || len(c.perArea) < agendaMinAreas || len(c.days) < agendaMinDays {
				return false
			}
			if judgment == almanacDoubtful && c.share() > agendaDoubtfulMaxShare || judgment == almanacLikely && c.share() < agendaLikelyMinShare {
				return false
			}
		}
		return true
	}
	// The early end is judged over all bands that show it, and on each one.
	early := func(bands []string) bool {
		for _, m := range agendaReplayTimes[almanacMayEndEarly] {
			n, hit := 0, 0
			for _, b := range bands {
				c := t.at(almanacMayEndEarly, b, m)
				if c.n == 0 || c.share() < agendaEarlyBandMinShare {
					return false
				}
				n, hit = n+c.n, hit+c.hit
			}
			if agendaShare(hit, n) < agendaEarlyMinShare {
				return false
			}
		}
		return true
	}
	var shown []string
	for _, b := range agendaReplayBands {
		if switches[b].EndsEarly {
			shown = append(shown, b)
		}
	}
	for _, b := range agendaReplayBands {
		report(switches[b].Doubtful, coming(almanacDoubtful, b), almanacDoubtful, b)
		report(switches[b].Likely, coming(almanacLikely, b), almanacLikely, b)
		if !switches[b].EndsEarly {
			report(false, early(append(slices.Clone(shown), b)), almanacMayEndEarly, b)
		}
	}
	if len(shown) > 0 && !early(shown) {
		wrong = append(wrong, strings.Join(shown, "/")+" "+almanacMayEndEarly)
	}
	return wrong, idle
}

// The verdict needs no saved data: it must name a band whose switch is on
// although its judgment misses a limit.
func TestAgendaReplayVerdict(t *testing.T) {
	// fill gives a judgment n cases on 19 days, share of them hits.
	fill := func(tl agendaTallies, judgment, band string, n, areas int, share float64) {
		for _, m := range agendaReplayTimes[judgment] {
			c := tl.at(judgment, band, m)
			*c = agendaTally{}
			for i := 0; i < n; i++ {
				c.add(strconv.Itoa(i%areas), agendaReplayFirst+int64(i%19), float64(i) < share*float64(n))
			}
		}
	}
	good := func() agendaTallies {
		tl := agendaTallies{}
		fill(tl, almanacDoubtful, "10m", 400, 16, 0.13)
		fill(tl, almanacLikely, "10m", 400, 16, 0.90)
		fill(tl, almanacMayEndEarly, "10m", 40, 5, 0.65)
		fill(tl, almanacLikely, "20m", 400, 16, 0.95)
		fill(tl, almanacDoubtful, "20m", 68, 16, 0.41)
		return tl
	}
	switches := map[string]almanacJudgeSwitch{"20m": {Likely: true}, "10m": {Doubtful: true, Likely: true, EndsEarly: true}}
	cases := []struct {
		name        string
		edit        func(agendaTallies, map[string]almanacJudgeSwitch)
		wrong, idle string
	}{
		{"all pass", func(agendaTallies, map[string]almanacJudgeSwitch) {}, "", ""},
		{"doubtful on for 20m", func(_ agendaTallies, s map[string]almanacJudgeSwitch) {
			s["20m"] = almanacJudgeSwitch{Doubtful: true, Likely: true}
		}, "20m doubtful", ""},
		{"likely below the limit", func(tl agendaTallies, _ map[string]almanacJudgeSwitch) {
			fill(tl, almanacLikely, "10m", 400, 16, 0.84)
		}, "10m likely", ""},
		{"too few cases", func(tl agendaTallies, _ map[string]almanacJudgeSwitch) {
			fill(tl, almanacDoubtful, "10m", 199, 16, 0.1)
		}, "10m doubtful", ""},
		{"too few areas", func(tl agendaTallies, _ map[string]almanacJudgeSwitch) {
			fill(tl, almanacDoubtful, "10m", 400, 7, 0.1)
		}, "10m doubtful", ""},
		{"early end below the limit", func(tl agendaTallies, _ map[string]almanacJudgeSwitch) {
			fill(tl, almanacMayEndEarly, "10m", 40, 5, 0.55)
		}, "10m may_end_early", ""},
		{"a passing switch is off", func(_ agendaTallies, s map[string]almanacJudgeSwitch) {
			s["10m"] = almanacJudgeSwitch{Doubtful: true, EndsEarly: true}
		}, "", "10m likely"},
	}
	for _, c := range cases {
		tl, sw := good(), map[string]almanacJudgeSwitch{}
		for b, s := range switches {
			sw[b] = s
		}
		c.edit(tl, sw)
		wrong, idle := tl.verdict(sw)
		if strings.Join(wrong, ",") != c.wrong || strings.Join(idle, ",") != c.idle {
			t.Errorf("%s: wrong %v idle %v", c.name, wrong, idle)
		}
	}
}

// agendaReplayArea is one area's saved counts.
type agendaReplayArea struct {
	square  string
	rows    map[int64][]agendaReplayRow // by day
	history *noShowHistory              // 3×3 squares
}

type agendaReplayRow struct {
	ring, slot   int
	band, region string
	count        int64
}

// open tells whether the 3×3 squares had enough reports in half hour abs.
func (a *agendaReplayArea) open(k propIntelCellKey, abs int64) bool {
	return a.history.Counts[k][fromHereDaySlot{Day: abs / 48, Slot: int(abs % 48)}] >= almanacOpenMinSpotsPSKR
}

// TestAgendaTodayReplay runs the shipped agenda over saved days and holds the
// switch table against the Success Criteria of the agenda plan. It is skipped
// unless HORST_AGENDA_REPLAY names a directory (outside the repository) with
//
//	rings-<square>.csv  ring,band,slot,region,day,count (ring 0 to 2)
//	ingest.csv          day,slot,layer,spot_total
//
// The list, the last days and the 14-day history are built from the days
// before each moment. The live window is the last complete half hour. All
// switches are on for the measurement; -v prints every share.
func TestAgendaTodayReplay(t *testing.T) {
	dir := os.Getenv("HORST_AGENDA_REPLAY")
	if dir == "" {
		t.Skip("HORST_AGENDA_REPLAY is not set")
	}
	readCSV := func(name string) [][]string {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	num := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	world := map[fromHereDaySlot]int64{}
	for _, r := range readCSV("ingest.csv") {
		world[fromHereDaySlot{Day: num(r[0]), Slot: int(num(r[1]))}] = num(r[3])
	}
	files, _ := filepath.Glob(filepath.Join(dir, "rings-*.csv"))
	if len(files) == 0 {
		t.Fatal("no area files")
	}
	allOn := map[string]almanacJudgeSwitch{}
	for _, b := range agendaReplayBands {
		allOn[b] = almanacJudgeSwitch{Doubtful: true, Likely: true, EndsEarly: true}
	}
	tallies := agendaTallies{}
	days := map[int64]bool{}
	reasons := map[string]int{}
	for _, f := range files {
		area := &agendaReplayArea{square: filepath.Base(f)[6:10], rows: map[int64][]agendaReplayRow{}}
		var near []fromHereCountRow
		for _, r := range readCSV(filepath.Base(f)) {
			row := agendaReplayRow{ring: int(num(r[0])), band: r[1], slot: int(num(r[2])), region: r[3], count: num(r[5])}
			day := num(r[4])
			area.rows[day] = append(area.rows[day], row)
			if row.ring <= almanacNearLevel {
				near = append(near, fromHereCountRow{Band: row.band, Region: row.region, Slot: row.slot, Day: day, Count: row.count})
			}
		}
		area.history = newNoShowHistory(near, world)
		// A start after midnight is judged on the evening before.
		for day := agendaReplayFirst - 1; day <= agendaReplayLast; day++ {
			replayAgendaDay(area, day, world, allOn, tallies, days, reasons)
		}
	}
	t.Logf("%d areas, %d days", len(files), len(days))
	for _, judgment := range []string{"", almanacDoubtful, almanacLikely, almanacMayEndEarly} {
		times := agendaReplayTimes[judgment]
		if judgment == "" {
			times = [2]int{60, 120}
		}
		for _, m := range times {
			for _, b := range agendaReplayBands {
				t.Logf("%-13s %3d min %s: %s", judgment, m, b, tallies.at(judgment, b, m))
			}
		}
	}
	for _, m := range agendaReplayTimes[almanacMayEndEarly] {
		var shown, all agendaTally
		for _, b := range agendaReplayBands {
			c := tallies.at(almanacMayEndEarly, b, m)
			all.n, all.hit = all.n+c.n, all.hit+c.hit
			if almanacJudgeSwitches[b].EndsEarly {
				shown.n, shown.hit = shown.n+c.n, shown.hit+c.hit
			}
			open := tallies.at("open path", b, m)
			t.Logf("open path     %3d min %s: %s", m, b, open)
		}
		t.Logf("may_end_early %3d min: all bands %.1f%% of %d, bands that show it %.1f%% of %d", m, 100*all.share(), all.n, 100*shown.share(), shown.n)
	}
	t.Logf("60 min before the start, without a judgment: %v", reasons)
	wrong, idle := tallies.verdict(almanacJudgeSwitches)
	for _, s := range wrong {
		t.Errorf("%s is on and misses its limits", s)
	}
	for _, s := range idle {
		t.Logf("%s is off although it passes", s)
	}
	if want := int(agendaReplayLast - agendaReplayFirst + 1); len(days) != want {
		t.Errorf("%d test days, want %d", len(days), want)
	}
}

// replayAgendaDay judges at each half hour of one day and counts how the
// openings went. The data of the whole day is loaded: the agenda reads only
// half hours that lie in the past.
func replayAgendaDay(area *agendaReplayArea, day int64, world map[fromHereDaySlot]int64, switches map[string]almanacJudgeSwitch, tallies agendaTallies, days map[int64]bool, reasons map[string]int) {
	acc := newAlmanacAccum(area.square, almanacWindowFor(day*86400), -1)
	for d := day - almanacWindowDays; d <= day; d++ {
		for _, r := range area.rows[d] {
			acc.addTailRow(r.ring, r.band, r.region, d, r.slot, r.count, 0, 0)
		}
		for s := 0; s < almanacSlotsPerDay; s++ {
			acc.addIngest(d, s, world[fromHereDaySlot{Day: d, Slot: s}])
		}
	}
	typ := computeAlmanacTypical(acc)
	overlay := acc.today(typ.Radius)
	home := string(regionFromLocatorCached(area.square))
	alive := func(abs int64) bool {
		s := int(abs % 48)
		return almanacIsAlive(world[fromHereDaySlot{Day: abs / 48, Slot: s}], false, typ.Days.Median[s])
	}
	for s := int64(0); s < almanacSlotsPerDay; s++ {
		nowAbs := day*almanacSlotsPerDay + s
		now := nowAbs * 1800
		last := fromHereDaySlot{Day: (nowAbs - 1) / 48, Slot: int((nowAbs - 1) % 48)}
		live := map[propIntelCellKey]int{}
		for k, m := range area.history.Counts {
			live[k] = int(m[last])
		}
		facts := newAlmanacFacts(almanacFactsInput{At: now, History: area.history, Live: live, LiveWorld: float64(world[last]), Home: home})
		for _, e := range almanacAgendaWith(typ, overlay, now, facts, switches) {
			if e.Today == nil || !slices.Contains(agendaReplayBands, e.Band) || e.Region == home || e.AllDay || slices.Contains(almanacUntestedRegions, e.Region) {
				continue
			}
			k := propIntelCellKey{band: e.Band, region: e.Region}
			// The hour that decides: the first one, or the last one.
			hour, minutes, wanted := nowAbs+int64(e.StartsInMin/30), e.StartsInMin, agendaReplayTimes[almanacLikely]
			if e.Status == almanacStatusOngoing {
				start := nowAbs - (s-int64(e.StartSlot)+48)%48
				hour = start + int64(e.LenSlots) - 2
				minutes, wanted = int(hour+2-nowAbs)*30, agendaReplayTimes[almanacMayEndEarly]
			}
			target := hour / 48
			if e.Status == almanacStatusOngoing {
				target = (hour + 2) / 48
			}
			if !slices.Contains(wanted[:], minutes) || target < agendaReplayFirst || target > agendaReplayLast || !alive(hour) || !alive(hour+1) {
				continue
			}
			open := area.open(k, hour) || area.open(k, hour+1)
			if e.Status == almanacStatusOngoing {
				if e.Today.State == almanacStateOpen {
					tallies.at("open path", e.Band, minutes).add(area.square, target, !open)
				}
				if e.Today.Judgment == almanacMayEndEarly {
					tallies.at(almanacMayEndEarly, e.Band, minutes).add(area.square, target, !open)
				}
				continue
			}
			days[target] = true
			tallies.at("", e.Band, minutes).add(area.square, target, open)
			if e.Today.Judgment != "" {
				tallies.at(e.Today.Judgment, e.Band, minutes).add(area.square, target, open)
			} else if minutes == 60 {
				reasons[e.Today.Reason]++
			}
		}
	}
}
