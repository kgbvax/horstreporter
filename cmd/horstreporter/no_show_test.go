package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const noShowTestDay = int64(20811) // 24 December 2026

func cellKey(band, region string) propIntelCellKey {
	return propIntelCellKey{band: band, region: region}
}

// steadyNoShowHistory has the same count in every half hour of the last 16
// days, today included, for every path, and a steady world.
func steadyNoShowHistory(paths map[propIntelCellKey]int64) *noShowHistory {
	h := &noShowHistory{Counts: map[propIntelCellKey]map[fromHereDaySlot]int64{}, World: map[fromHereDaySlot]int64{}}
	for d := noShowTestDay - 16; d <= noShowTestDay; d++ {
		for s := 0; s < SlotsOfDay; s++ {
			ds := fromHereDaySlot{Day: d, Slot: s}
			h.World[ds] = 1000
			for k, n := range paths {
				if h.Counts[k] == nil {
					h.Counts[k] = map[fromHereDaySlot]int64{}
				}
				h.Counts[k][ds] = n
			}
		}
	}
	return h
}

func noShowTestPaths() map[propIntelCellKey]int64 {
	out := map[propIntelCellKey]int64{cellKey("15m", "NA"): 50}
	for _, b := range noShowLowerBands {
		for _, r := range []string{"NA", "AS", "EU"} {
			out[cellKey(b, r)] = 100
		}
	}
	return out
}

var stormNow = geomagStorm{Available: true, Active: true, Index: "Kp", Value: 5.3}

// noShowScene is 18:07 UTC with every path at its usual level.
func noShowScene(storm geomagStorm, missingNow ...propIntelCellKey) noShowInput {
	paths := noShowTestPaths()
	in := noShowInput{Now: unixAt(noShowTestDay, 18, 7), Storm: storm, History: steadyNoShowHistory(paths), Live: map[propIntelCellKey]int{}, LiveWorld: 1000, Home: "EU"}
	for k, n := range paths {
		in.Live[k] = int(n)
	}
	for _, k := range missingNow {
		in.Live[k] = 18
	}
	return in
}

// gone makes the paths fail in the newest n complete half hours too.
func (in noShowInput) gone(n int, keys ...propIntelCellKey) noShowInput {
	for i := 0; i < n; i++ {
		abs := noShowNewestSlot(in.Now) - int64(i)
		for _, k := range keys {
			in.History.Counts[k][fromHereDaySlot{Day: abs / 48, Slot: int(abs % 48)}] = 0
		}
	}
	return in
}

func TestEvaluateNoShowStates(t *testing.T) {
	calm := geomagStorm{Available: true}
	na20, na30, na40, as40 := cellKey("20m", "NA"), cellKey("30m", "NA"), cellKey("40m", "NA"), cellKey("40m", "AS")
	three := []propIntelCellKey{na20, na30, na40}
	scattered := []propIntelCellKey{na20, cellKey("30m", "AS"), cellKey("40m", "EU")}
	with := func(in noShowInput, f func(*noShowInput)) noShowInput { f(&in); return in }

	cases := []struct {
		name         string
		in           noShowInput
		state, paths string
		sign, radio  bool
		missing      int
	}{
		{"all usual", noShowScene(calm), noShowClear, noShowPathsOK, false, false, 0},
		{"storm, all usual", noShowScene(stormNow), noShowStormOnly, noShowPathsOK, true, false, 0},
		{"storm, two bands to one region", noShowScene(stormNow, na20, na30), noShowActive, noShowPathsOK, true, true, 2},
		{"storm, two bands to two regions", noShowScene(stormNow, na20, as40), noShowStormOnly, noShowPathsOK, true, false, 2},
		{"storm, three bands to three regions for 90 minutes", noShowScene(stormNow, scattered...).gone(3, scattered...), noShowActive, noShowPathsOK, true, true, 3},
		{"calm, one path", noShowScene(calm, na40), noShowUncertain, noShowPathsOK, false, false, 1},
		{"calm, three bands only now", noShowScene(calm, three...), noShowUncertain, noShowPathsOK, false, false, 3},
		{"calm, three bands for two half hours", noShowScene(calm, three...).gone(2, three...), noShowUncertain, noShowPathsOK, false, false, 3},
		{"calm, three bands for three half hours", noShowScene(calm, three...).gone(3, three...), noShowActive, noShowPathsOK, true, true, 3},
		{"no index, three bands for three half hours", noShowScene(geomagStorm{}, three...).gone(3, three...), noShowActive, noShowPathsOK, true, true, 3},
		{"calm, back now after three half hours", noShowScene(calm).gone(3, three...), noShowClear, noShowPathsOK, false, false, 0},
		{"calm, two bands for three half hours", noShowScene(calm, na20, na30).gone(3, na20, na30), noShowUncertain, noShowPathsOK, false, false, 2},
		{"storm, the whole area went quiet", with(noShowScene(stormNow, na20, na30), func(in *noShowInput) { clear(in.Live) }), noShowStormOnly, noShowPathsOK, true, false, 15},
		{"calm, the whole area went quiet", with(noShowScene(calm, three...).gone(3, three...), func(in *noShowInput) { clear(in.Live) }), noShowUncertain, noShowPathsOK, false, false, 15},
		{"feed low", with(noShowScene(calm, three...), func(in *noShowInput) { in.LiveWorld = 590 }), noShowBlind, noShowBlind, false, false, 0},
		{"feed low in a storm", with(noShowScene(stormNow, three...), func(in *noShowInput) { in.LiveWorld = 0 }), noShowStormOnly, noShowBlind, true, false, 0},
		{"feed late", with(noShowScene(calm, three...), func(in *noShowInput) { in.LagSec = 601 }), noShowBlind, noShowBlind, false, false, 0},
		{"no history", with(noShowScene(calm), func(in *noShowInput) { in.History = nil }), noShowBlind, noShowBlind, false, false, 0},
		{"nothing usual here", with(noShowScene(calm), func(in *noShowInput) {
			in.History = steadyNoShowHistory(map[propIntelCellKey]int64{na20: 9})
		}), noShowTooLittle, noShowTooLittle, false, false, 0},
		{"new server without history", with(noShowScene(calm), func(in *noShowInput) { in.History = newNoShowHistory(nil, nil) }), noShowTooLittle, noShowTooLittle, false, false, 0},
	}
	for _, c := range cases {
		got := evaluateNoShow(c.in)
		n := 0
		for _, b := range got.Paths.Missing {
			n += len(b.Regions)
		}
		if got.State != c.state || got.Paths.Status != c.paths || got.Sign != c.sign || got.NotYourRadio != c.radio || n != c.missing {
			t.Errorf("%s: state %s paths %s sign %v radio %v missing %d", c.name, got.State, got.Paths.Status, got.Sign, got.NotYourRadio, n)
		}
	}
}

func TestEvaluateNoShowRecovery(t *testing.T) {
	ordinary := func(in noShowInput) noShowInput {
		in.Storm = geomagStorm{Available: true}
		in.Recovery = &geomagRecovery{Region: "NA", Value: 5.3, Ended: in.Now - 3600, Until: in.Now + 86400}
		return in
	}
	strong := func(in noShowInput) noShowInput {
		in = ordinary(in)
		in.Recovery.Value, in.Recovery.SignUntil = 8.3, in.Recovery.Until
		return in
	}
	with := func(in noShowInput, f func(*noShowInput)) noShowInput { f(&in); return in }
	calm := geomagStorm{}
	na30, na40, as30, as40 := cellKey("30m", "NA"), cellKey("40m", "NA"), cellKey("30m", "AS"), cellKey("40m", "AS")
	three := []propIntelCellKey{as30, as40, cellKey("20m", "AS")}

	cases := []struct {
		name         string
		in           noShowInput
		state, paths string
		sign, radio  bool
		missing      int
	}{
		{"ordinary, all usual", ordinary(noShowScene(calm)), noShowRecovering, noShowPathsOK, false, false, 0},
		{"strong, all usual", strong(noShowScene(calm)), noShowRecovering, noShowPathsOK, true, false, 0},
		{"two Atlantic bands only now", ordinary(noShowScene(calm, na30, na40)), noShowRecovering, noShowPathsOK, false, false, 2},
		{"two Atlantic bands for two half hours", ordinary(noShowScene(calm, na30, na40).gone(2, na30, na40)), noShowRecovering, noShowPathsOK, false, false, 2},
		{"two Atlantic bands for three half hours", ordinary(noShowScene(calm, na30, na40).gone(3, na30, na40)), noShowActive, noShowPathsOK, true, true, 2},
		{"the same after a strong storm", strong(noShowScene(calm, na30, na40).gone(3, na30, na40)), noShowActive, noShowPathsOK, true, true, 2},
		{"two Atlantic bands, back now", ordinary(noShowScene(calm).gone(3, na30, na40)), noShowRecovering, noShowPathsOK, false, false, 0},
		{"another band in each half hour", ordinary(noShowScene(calm, na30, na40).gone(3, na30)), noShowRecovering, noShowPathsOK, false, false, 2},
		{"two bands to Asia for three half hours", ordinary(noShowScene(calm, as30, as40).gone(3, as30, as40)), noShowRecovering, noShowPathsOK, false, false, 2},
		{"one Atlantic band and one to Asia", ordinary(noShowScene(calm, na30, as40).gone(3, na30, as40)), noShowRecovering, noShowPathsOK, false, false, 2},
		{"three bands to Asia for three half hours", ordinary(noShowScene(calm, three...).gone(3, three...)), noShowActive, noShowPathsOK, true, true, 3},
		{"the whole area went quiet", with(ordinary(noShowScene(calm).gone(3, na30, na40)), func(in *noShowInput) { clear(in.Live) }), noShowRecovering, noShowPathsOK, false, false, 15},
		{"feed low", with(strong(noShowScene(calm, na30, na40)), func(in *noShowInput) { in.LiveWorld = 0 }), noShowRecovering, noShowBlind, true, false, 0},
		{"feed late", with(ordinary(noShowScene(calm)), func(in *noShowInput) { in.LagSec = 601 }), noShowRecovering, noShowBlind, false, false, 0},
		{"nothing usual here", with(strong(noShowScene(calm)), func(in *noShowInput) {
			in.History = steadyNoShowHistory(map[propIntelCellKey]int64{na40: 9})
		}), noShowRecovering, noShowTooLittle, true, false, 0},
	}
	for _, c := range cases {
		got := evaluateNoShow(c.in)
		n := 0
		for _, b := range got.Paths.Missing {
			n += len(b.Regions)
		}
		if got.State != c.state || got.Paths.Status != c.paths || got.Sign != c.sign || got.NotYourRadio != c.radio || n != c.missing || got.Recovery == nil {
			t.Errorf("%s: state %s paths %s sign %v radio %v missing %d recovery %v", c.name, got.State, got.Paths.Status, got.Sign, got.NotYourRadio, n, got.Recovery)
		}
	}
}

// The live window slides, so one path that is back for a moment ends the state,
// but the sign waits for the next complete half hour.
func TestNoShowSignHold(t *testing.T) {
	calm := geomagStorm{Available: true}
	na20, na30, na40 := cellKey("20m", "NA"), cellKey("30m", "NA"), cellKey("40m", "NA")
	three := []propIntelCellKey{na20, na30, na40}
	var all []propIntelCellKey
	for k := range noShowTestPaths() {
		all = append(all, k)
	}
	with := func(in noShowInput, f func(*noShowInput)) noShowInput { f(&in); return in }
	recovery := func(signUntil int64) func(*noShowInput) {
		return func(in *noShowInput) {
			in.Recovery = &geomagRecovery{Region: "NA", Value: 5.3, Ended: in.Now - 3600, Until: in.Now + 86400, SignUntil: signUntil}
		}
	}
	weak := func(in *noShowInput) {
		for k := range in.Live {
			in.Live[k] = 45
		}
	}
	const until = 18 // UTC, the end of the newest complete half hour at 18:07

	cases := []struct {
		name  string
		in    noShowInput
		state string
		sign  bool
		held  bool
	}{
		{"one of three bands is back now", noShowScene(calm, na20, na30).gone(3, three...), noShowUncertain, true, true},
		{"nothing is missing now, but the paths are weak", with(noShowScene(calm).gone(3, three...), weak), noShowClear, true, true},
		{"the paths look normal now", noShowScene(calm).gone(3, three...), noShowClear, false, false},
		{"three bands for only two half hours", noShowScene(calm, na20, na30).gone(2, three...), noShowUncertain, false, false},
		{"back in the newest complete half hour too", with(noShowScene(calm, na20, na30).gone(4, three...), func(in *noShowInput) {
			abs := noShowNewestSlot(in.Now)
			in.History.Counts[na40][fromHereDaySlot{Day: abs / 48, Slot: int(abs % 48)}] = 100
		}), noShowUncertain, false, false},
		{"the rule still applies: no hold", noShowScene(calm, three...).gone(3, three...), noShowActive, true, false},
		{"the paths are not usual at this hour any more", with(noShowScene(calm).gone(3, three...), func(in *noShowInput) {
			weak(in)
			for _, k := range three {
				for d := noShowTestDay - 16; d <= noShowTestDay; d++ {
					in.History.Counts[k][fromHereDaySlot{Day: d, Slot: 36}] = 0
					in.History.Counts[k][fromHereDaySlot{Day: d, Slot: 37}] = 0
				}
			}
			in.Now = unixAt(noShowTestDay, 18, 34)
		}), noShowClear, false, false},
		{"the area is quiet now", with(noShowScene(calm).gone(3, three...), func(in *noShowInput) { clear(in.Live) }), noShowUncertain, false, false},
		{"the area was quiet in the half hours before", noShowScene(calm, na20, na30).gone(3, all...), noShowUncertain, false, false},
		{"feed low", with(noShowScene(calm).gone(3, three...), func(in *noShowInput) { in.LiveWorld = 0 }), noShowBlind, false, false},
		{"after a storm, one of two Atlantic bands is back", with(noShowScene(calm, na30).gone(3, na30, na40), recovery(0)), noShowRecovering, true, true},
		{"the same without a storm before", noShowScene(calm, na30).gone(3, na30, na40), noShowUncertain, false, false},
		{"the same after a strong storm, which has a sign anyway", with(noShowScene(calm, na30).gone(3, na30, na40), recovery(1<<40)), noShowRecovering, true, false},
	}
	for _, c := range cases {
		got, gap := evaluateNoShow(c.in), int64(0)
		if c.held {
			gap = unixAt(noShowTestDay, until, 0)
		}
		if got.State != c.state || got.Sign != c.sign || got.GapUntil != gap || got.NotYourRadio != (c.state == noShowActive) {
			t.Errorf("%s: state %s sign %v gap until %d, want %s %v %d", c.name, got.State, got.Sign, got.GapUntil, c.state, c.sign, gap)
		}
	}
}

func TestNoShowRecoveryAtCoveredPlaces(t *testing.T) {
	for grid4, far := range map[string]string{
		"JO32": "NA", "JO30": "NA", "IO91": "NA", "FN31": "EU", "FN20": "EU", "CN87": "EU",
		"JN59": "", "JM19": "", "FM29": "", "EL96": "", "PM95": "", "QF56": "", "": "",
	} {
		got := noShowRecovery(grid4, &geomagRecovery{Value: 5.3})
		if (got == nil) != (far == "") || (got != nil && got.Region != far) {
			t.Errorf("%s: %+v, want region %q", grid4, got, far)
		}
	}
	if got := noShowRecovery("JO32", nil); got != nil {
		t.Errorf("without a recovery: %+v", got)
	}
}

func TestNoShowFeedFailureIsNotAMissingHalfHour(t *testing.T) {
	keys := []propIntelCellKey{cellKey("20m", "NA"), cellKey("30m", "NA"), cellKey("40m", "NA")}
	in := noShowScene(geomagStorm{Available: true}, keys...).gone(3, keys...)
	abs := noShowNewestSlot(in.Now) - 1
	in.History.World[fromHereDaySlot{Day: abs / 48, Slot: int(abs % 48)}] = 100
	if got := evaluateNoShow(in); got.State != noShowUncertain {
		t.Errorf("a half hour without a feed proves nothing: %s", got.State)
	}
}

func TestNoShowUsualPath(t *testing.T) {
	k := cellKey("40m", "NA")
	segs := []windowSegment{{Slot: 36, Weight: 1}}
	usualWith := func(edit func(h *noShowHistory)) bool {
		h := steadyNoShowHistory(noShowTestPaths())
		edit(h)
		return h.baseline(segs, noShowTestDay).usual[k]
	}
	zero := func(h *noShowHistory, days ...int64) {
		for _, d := range days {
			h.Counts[k][fromHereDaySlot{Day: noShowTestDay - d, Slot: 36}] = 0
		}
	}
	if !usualWith(func(h *noShowHistory) { zero(h, 1) }) {
		t.Error("open on 13 of 14 days is usual")
	}
	if usualWith(func(h *noShowHistory) { zero(h, 1, 2) }) {
		t.Error("open on 12 of 14 days is not usual")
	}
	if !usualWith(func(h *noShowHistory) {
		zero(h, 1, 2)
		h.World[fromHereDaySlot{Day: noShowTestDay - 1, Slot: 36}] = 0
		h.World[fromHereDaySlot{Day: noShowTestDay - 2, Slot: 36}] = 100
	}) {
		t.Error("days on which the feed was down do not count against a path")
	}
	h := steadyNoShowHistory(noShowTestPaths())
	if h.baseline(segs, noShowTestDay).usual[cellKey("15m", "NA")] {
		t.Error("15m is not a lower band")
	}
}

func TestNoShowMessageParts(t *testing.T) {
	na20, na30 := cellKey("20m", "NA"), cellKey("30m", "NA")
	in := noShowScene(stormNow, na20, na30, cellKey("20m", "AS"))
	in.Live[na20] = 0
	in.Closed = func(m []propIntelCellKey) map[propIntelCellKey]bool { return map[propIntelCellKey]bool{na20: true} }
	got := evaluateNoShow(in)
	if len(got.Paths.Missing) != 2 || got.Paths.Missing[0].Band != "30m" || got.Paths.Missing[1].Band != "20m" || len(got.Paths.Missing[1].Regions) != 2 {
		t.Fatalf("one entry per band, low band first: %+v", got.Paths.Missing)
	}
	for _, r := range got.Paths.Missing[1].Regions {
		if r.Closed != (r.Region == "NA") {
			t.Errorf("closed flag of %+v", r)
		}
	}
	if w := got.WorksNow; w == nil || w.Region != "NA" && w.Region != "AS" || w.Live < 100 {
		t.Errorf("the way out keeps a missing region: %+v", got.WorksNow)
	}
	if got.Paths.LooksNormal {
		t.Error("missing paths do not look normal")
	}

	weak := noShowScene(stormNow)
	for k := range weak.Live {
		weak.Live[k] = weak.Live[k] / 4
	}
	if g := evaluateNoShow(weak); g.Paths.LooksNormal || g.State != noShowStormOnly {
		t.Errorf("a quarter of usual is not missing and not normal: %+v", g.Paths)
	}
	if !evaluateNoShow(noShowScene(stormNow)).Paths.LooksNormal {
		t.Error("everything at its median looks normal")
	}

	// Nothing works: the next opening, and none when only a missing path opens.
	dark := noShowScene(stormNow, na20, na30)
	for k := range dark.Live {
		dark.Live[k] = 5
	}
	agenda := []almanacAgendaEntry{
		{Band: "20m", Region: "NA", Start: "19:00", StartsInMin: 50, Status: almanacStatusUpcoming},
		{Band: "80m", Region: "EU", Start: "18:30", StartsInMin: 23, Status: almanacStatusOngoing},
	}
	dark.NextOpening = func(skip map[propIntelCellKey]bool, prefer map[string]bool) *noShowOpening {
		return noShowNextOpening(agenda, skip, prefer)
	}
	if g := evaluateNoShow(dark); g.WorksNow != nil || g.NextOpening != nil {
		t.Errorf("no way out expected: %+v %+v", g.WorksNow, g.NextOpening)
	}
	agenda = append(agenda,
		almanacAgendaEntry{Band: "17m", Region: "OC", Start: "20:00", StartsInMin: 110, Status: almanacStatusUpcoming},
		almanacAgendaEntry{Band: "17m", Region: "NA", Start: "22:00", StartsInMin: 230, Status: almanacStatusUpcoming})
	if g := evaluateNoShow(dark); g.NextOpening == nil || g.NextOpening.Region != "NA" || g.NextOpening.Start != "22:00" {
		t.Errorf("an opening to the missing region comes first: %+v", g.NextOpening)
	}
}

func TestNoShowClosed(t *testing.T) {
	k := cellKey("40m", "NA")
	many := func(n int, m MQTTMessage) []MQTTMessage {
		out := make([]MQTTMessage, n)
		for i := range out {
			out[i] = m
			out[i].T = 100
		}
		return out
	}
	here := many(5, MQTTMessage{SL: "JO32aa", RL: "JO50aa", B: "40m", Source: "wspr"})
	there := many(5, MQTTMessage{SL: "FN42aa", RL: "EM73aa", B: "40m", Source: "wspr"})
	cross := MQTTMessage{T: 100, SL: "JO31aa", RL: "FN42aa", B: "40m"}
	cases := []struct {
		name string
		h    []MQTTMessage
		want bool
	}{
		{"active at both ends, nothing crosses", append(append([]MQTTMessage{}, here...), there...), true},
		{"one FT8 report crosses", append(append([]MQTTMessage{cross}, here...), there...), false},
		{"no beacon in the area", there, false},
		{"no beacon in the region", here, false},
		{"beacons on another band", many(20, MQTTMessage{SL: "JO32aa", RL: "JO50aa", B: "20m", Source: "wspr"}), false},
	}
	for _, c := range cases {
		if got := noShowClosed(c.h, noShowSquares("JO32"), 0, 200, []propIntelCellKey{k})[k]; got != c.want {
			t.Errorf("%s: closed %v", c.name, got)
		}
	}
}

// The feed guard compares the live total with almanac_ingest_slots, so both
// must count alike.
func TestNoShowWorldTotalMatchesBaselineUnit(t *testing.T) {
	h := []MQTTMessage{
		{T: 100, SL: "JO32we", RL: "FN42aa", B: "20m"},
		{T: 100, SL: "jo32we", RL: "JO32aa", B: "20m"},
		{T: 100, SL: "JO32", RL: "", B: "40m"},
		{T: 100, SL: "PM95", RL: "QF56", B: "15m"},
		{T: 100, SL: "OI33", RL: "JO32", B: "20m"}, // Jakarta: a square in no region
		{T: 100, SL: "ZZ99", RL: "JO32", B: "15m"},
	}
	want := 0
	for _, m := range h {
		want += len(dxPulseRegionBaselineKeysForSpot(m.T, m.B, m.SL, m.RL))
	}
	extra := append(h, MQTTMessage{T: 100, SL: "JO32", RL: "FN42", B: "20m", Source: "wspr"}, MQTTMessage{T: 900, SL: "JO32", RL: "FN42", B: "20m"})
	if got := noShowWorldTotal(extra, 0, 200); got != float64(want) {
		t.Errorf("world total %v, the baseline counts %d", got, want)
	}
}

type fakeNoShowSource struct {
	rows  []fromHereCountRow
	world map[fromHereDaySlot]int64
	err   error
}

func (f *fakeNoShowSource) FromHereCounts(context.Context, []string, []int, int64, int64) ([]fromHereCountRow, map[fromHereDaySlot]bool, error) {
	return f.rows, nil, f.err
}

func (f *fakeNoShowSource) IngestTotals(context.Context, []int, int64, int64) (map[fromHereDaySlot]int64, error) {
	return f.world, f.err
}

func withNoShow(t *testing.T, src noShowSource, storm *geomagSeries) {
	t.Helper()
	savedStore, savedStorm := noShowStore, geomagLatest.Load()
	reset := func() { noShowHistoryCache.reset(); noShowAnswers.reset() }
	noShowStore = func() noShowSource { return src }
	geomagLatest.Store(storm)
	reset()
	t.Cleanup(func() { noShowStore = savedStore; geomagLatest.Store(savedStorm); reset() })
}

func getNoShow(t *testing.T, query string) (int, noShowResponse) {
	t.Helper()
	rec := httptest.NewRecorder()
	noShowHandler(rec, httptest.NewRequest(http.MethodGet, "/api/no_show"+query, nil))
	var out noShowResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, out
}

func TestNoShowHandler(t *testing.T) {
	now := time.Now().Unix()
	storm := &geomagSeries{Kp: []geomagSample{{Start: now - 6*3600, Value: 5.333}}, FetchedAt: now}
	withNoShow(t, nil, storm)
	if code, _ := getNoShow(t, ""); code != http.StatusBadRequest {
		t.Errorf("without a QTH: %d", code)
	}
	if _, got := getNoShow(t, "?qth=JO32we"); got.State != noShowStormOnly || !got.Sign || got.Paths.Status != noShowBlind || got.Grid4 != "JO32" || got.QTH != "JO32WE" {
		t.Errorf("without Postgres the storm still shows: %+v", got)
	}
	if _, got := getNoShow(t, "?qth=N0CALL"); got.Paths.Status != noShowTooLittle || !got.Sign {
		t.Errorf("a callsign without a square: %+v", got)
	}

	// The recovery needs neither the history nor the feed.
	over := &geomagSeries{Kp: []geomagSample{{Start: now - 40*3600, Value: 8.333}}, FetchedAt: now}
	withNoShow(t, nil, over)
	if _, got := getNoShow(t, "?qth=JO32"); got.State != noShowRecovering || !got.Sign || got.Recovery == nil || got.Recovery.Region != "NA" || got.Paths.Status != noShowBlind {
		t.Errorf("recovery without Postgres: %+v", got)
	}
	if _, got := getNoShow(t, "?qth=JM19"); got.State != noShowBlind || got.Sign || got.Recovery != nil {
		t.Errorf("recovery at a place without a measured effect: %+v", got)
	}

	withNoShow(t, &fakeNoShowSource{err: errors.New("down")}, nil)
	if _, got := getNoShow(t, "?qth=JO32"); got.State != noShowBlind || got.Paths.Reason != "history" || got.Sign {
		t.Errorf("unreadable history: %+v", got)
	}

	// End to end: 40m and 30m to North America usually carry 40 reports, the
	// feed runs, and only Europe is heard.
	src := &fakeNoShowSource{world: map[fromHereDaySlot]int64{}}
	today := utcDayIndex(now)
	for d := today - 16; d <= today; d++ {
		for s := 0; s < SlotsOfDay; s++ {
			src.world[fromHereDaySlot{Day: d, Slot: s}] = 60
			for _, k := range []propIntelCellKey{cellKey("40m", "NA"), cellKey("30m", "NA"), cellKey("40m", "EU")} {
				src.rows = append(src.rows, fromHereCountRow{Band: k.band, Region: k.region, Slot: s, Day: d, Count: 40})
				if k.region == "EU" {
					src.rows[len(src.rows)-1].Count = 80
				}
			}
		}
	}
	var history []MQTTMessage
	for i := 0; i < 80; i++ {
		history = append(history, MQTTMessage{T: now - 1500 + int64(i)*15, SC: "DL1AAA", SL: "JO32AA", RC: "G4ABC", RL: "IO91AA", B: "40m", MD: "FT8", RP: -3})
	}
	withHubHistory(t, history)
	withNoShow(t, src, storm)
	_, got := getNoShow(t, "?qth=JO32&surroundings=false&rings=5")
	if got.State != noShowActive || !got.NotYourRadio || len(got.Paths.Missing) != 2 {
		t.Fatalf("no-show expected: %+v", got)
	}
	if got.WorksNow == nil || *got.WorksNow != (noShowOption{Band: "40m", Region: "EU", Live: 80}) {
		t.Errorf("way out: %+v", got.WorksNow)
	}

	// MCP carries the same answer and puts it first.
	res, out := mcpCall(t, mcpTestSession(t, "JO32"), "whats_unusual", map[string]any{})
	if res.IsError {
		t.Fatal(mcpErrText(res))
	}
	items := out["items"].([]any)
	if items[0].(map[string]any)["kind"] != "no_show" || items[1].(map[string]any)["kind"] != "storm" {
		t.Errorf("first items: %v %v", items[0], items[1])
	}
	if n := out["no_show"].(map[string]any); n["state"] != noShowActive {
		t.Errorf("no_show object: %v", n)
	}
	// The assistant never reads "closed" for a usual path (R21), nowhere in the
	// answer. The rest of the object is that of /api/no_show.
	paths := out["no_show"].(map[string]any)["paths"].(map[string]any)
	if missing := paths["missing"].([]any); len(missing) != 2 || paths["status"] != "ok" ||
		missing[0].(map[string]any)["regions"].([]any)[0].(map[string]any)["beacons_fail_too"] == nil {
		t.Errorf("no_show paths: %v", paths)
	}
	if all := mustJSON(t, out) + mcpErrText(res); strings.Contains(all, "closed") {
		t.Errorf("the answer calls a usual path closed: %s", all)
	}
}

func TestNoShowItemsRecovery(t *testing.T) {
	end := unixAt(noShowTestDay, 21, 0)
	n := &noShowResponse{State: noShowRecovering, Recovery: &geomagRecovery{Region: "NA", Value: 5.3, Ended: end, Until: end + 2*86400, Source: geomagSource}}
	items := noShowItems(n)
	if len(items) != 1 || items[0].Kind != "storm_recovery" {
		t.Fatalf("items: %+v", items)
	}
	for _, want := range []string{"Kp 5.3", "24 Dec 21:00", "North America", "26 Dec 21:00", "not a proven cause"} {
		if !strings.Contains(items[0].Reason, want) {
			t.Errorf("%q is not in %q", want, items[0].Reason)
		}
	}
	if _, ok := mcpUnusualPriority["storm_recovery"]; !ok {
		t.Error("storm_recovery has no priority")
	}
}

// The next opening carries its judgment, and the judgment does not choose it.
func TestNoShowNextOpeningJudgment(t *testing.T) {
	day := agendaSceneDay
	none := map[propIntelCellKey]bool{}
	next := func(ag ...almanacAgendaEntry) *noShowOpening { return noShowNextOpening(ag, none, nil) }

	// 10m to NA usually opens at 14:00 and came on none of the last days.
	doubtful := newAgendaScene("10m", slotRange(28, 33)).entry(t, unixAt(day, 13, 0))
	got := next(doubtful)
	if got == nil || got.Judgment != almanacDoubtful || got.StartsInMin != 60 {
		t.Fatalf("%+v", got)
	}
	if b, _ := json.Marshal(got); !strings.Contains(string(b), `"judgment":"doubtful"`) {
		t.Errorf("%s", b)
	}
	earlier := newAgendaScene("40m", slotRange(27, 33)).entry(t, unixAt(day, 13, 0))
	got = next(earlier, doubtful)
	if got == nil || got.Band != "40m" {
		t.Fatalf("the earlier opening comes first: %+v", got)
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), "judgment") {
		t.Errorf("40m gets no judgment: %s", b)
	}
}

// /api/no_show builds the facts from its own values: no second history read.
func TestNoShowAnswerJudgesNextOpening(t *testing.T) {
	now := aggTestNow.Unix()
	// 40m to NA is missing. 20m to NA usually opens in 30 minutes.
	src := steadyFactsSource(now, map[propIntelCellKey]int64{cellKey("40m", "NA"): 40, cellKey("20m", "NA"): 5}, 40, true)
	history := liveReports(now, 45, "40m")
	for i := range history {
		history[i].SL = "IO91AA" // the feed runs, but not from this area
	}
	withHubHistory(t, history)
	withFacts(t, src)
	f := populatedAggWorld()
	today := utcDayIndex(now)
	for d := today - 6; d < today; d++ {
		for s := 26; s < 36; s++ {
			f.add("JO32", "20m", "NA", d, s, 3)
		}
	}
	svc, _, _ := newTestAlmanacService(f)
	if _, err := svc.get(context.Background(), "JO32", -1); err != nil {
		t.Fatal(err)
	}
	withAlmanacSvc(t, svc)
	got := noShowAt(context.Background(), "JO32", now)
	if got.NextOpening == nil || got.NextOpening.Band != "20m" || got.NextOpening.Judgment != almanacLikely {
		t.Fatalf("next opening %+v in %+v", got.NextOpening, got)
	}
	if n := src.reads.Load(); n != 1 {
		t.Errorf("%d history reads, want 1", n)
	}
}
