package main

import (
	"reflect"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestJudgeOpening(t *testing.T) {
	all := almanacJudgeSwitch{Doubtful: true, Likely: true, EndsEarly: true}
	likelyOnly := almanacJudgeSwitch{Likely: true}
	none := almanacJudgeSwitch{}
	// coming opens in 60 minutes and is closed now; ongoing is open and weak
	// and ends in 90 minutes.
	coming := func(days int, factor *float64) almanacOpening {
		return almanacOpening{Region: "NA", Home: "EU", MinutesTo: 60, Days: &days, BandFactor: factor}
	}
	ongoing := func(early int) almanacOpening {
		return almanacOpening{Region: "NA", Home: "EU", Ongoing: true, MinutesTo: 90, Live: 2, Days: &early, PathWeak: ptr(true)}
	}
	with := func(o almanacOpening, edit func(*almanacOpening)) almanacOpening { edit(&o); return o }
	openNow := func(o *almanacOpening) { o.Live, o.LiveAny = 2, 2 }
	in := func(minutes int) func(*almanacOpening) { return func(o *almanacOpening) { o.MinutesTo = minutes } }

	cases := []struct {
		name                    string
		o                       almanacOpening
		sw                      almanacJudgeSwitch
		state, judgment, reason string
	}{
		{"AE1: 1 of 5 days, weak band", coming(1, ptr(0.3)), all, "not_open", almanacDoubtful, ""},
		{"AE2: 5 of 5 days, weak band", coming(5, ptr(0.4)), likelyOnly, "not_open", "", almanacReasonSignsDiffer},
		{"AE3: a band without a switch", coming(1, ptr(0.4)), none, "not_open", "", almanacReasonBand},
		{"AE6: too far ahead", with(coming(0, ptr(0.3)), in(150)), all, "not_open", "", almanacReasonNotNear},
		{"AE8: already open", with(coming(1, ptr(0.3)), openNow), all, "open", "", almanacReasonAlreadyOpen},
		{"AE10: country center", with(coming(1, ptr(0.3)), func(o *almanacOpening) { o.Approximate = true }), all, "not_open", "", almanacReasonApproximate},
		{"doubtful is switched off", coming(1, ptr(0.4)), likelyOnly, "not_open", "", almanacReasonBand},
		{"likely is switched off", coming(5, nil), almanacJudgeSwitch{Doubtful: true}, "not_open", "", almanacReasonBand},
		{"2 of 5 days, no factor", coming(2, nil), all, "not_open", almanacDoubtful, ""},
		{"3 of 5 days, no factor", coming(3, nil), all, "not_open", "", almanacReasonNoClearSigns},
		{"4 of 5 days, strong band", coming(4, ptr(2.0)), all, "not_open", "", almanacReasonNoClearSigns},
		{"5 of 5 days, no factor", coming(5, nil), all, "not_open", almanacLikely, ""},
		{"5 of 5 days and open", with(coming(5, ptr(1.0)), openNow), likelyOnly, "open", almanacLikely, ""},
		{"factor 0.68", coming(1, ptr(0.68)), all, "not_open", "", almanacReasonSignsDiffer},
		{"factor 0.67", coming(1, ptr(0.67)), all, "not_open", almanacDoubtful, ""},
		{"one report is not open", with(coming(1, nil), func(o *almanacOpening) { o.Live = 1 }), all, "not_open", almanacDoubtful, ""},
		{"120 minutes ahead", with(coming(1, nil), in(120)), all, "not_open", almanacDoubtful, ""},
		{"121 minutes ahead", with(coming(1, nil), in(121)), all, "not_open", "", almanacReasonNotNear},
		{"a day is missing", with(coming(0, nil), func(o *almanacOpening) { o.Days = nil }), all, "not_open", "", almanacReasonDaysMissing},
		{"open only below the signal floor", with(coming(1, nil), func(o *almanacOpening) { o.LiveAny = 2 }), all, "not_open", "", almanacReasonAlreadyOpen},
		{"likely, open only below the signal floor", with(coming(5, nil), func(o *almanacOpening) { o.LiveAny = 2 }), all, "not_open", almanacLikely, ""},
		{"ongoing only below the signal floor", with(ongoing(3), func(o *almanacOpening) { o.Live, o.LiveAny, o.Since = 0, 2, almanacSeenClosed }), all, "not_open", "", almanacReasonNotOpen},
		{"own region", with(coming(1, nil), func(o *almanacOpening) { o.Region = "EU" }), all, "not_open", "", almanacReasonOwnRegion},
		{"Hawaii", with(coming(1, nil), func(o *almanacOpening) { o.Region = "KH6" }), all, "not_open", "", almanacReasonRegion},
		{"the place comes first", with(coming(1, nil), func(o *almanacOpening) { o.Region, o.Approximate = "EU", true }), none, "not_open", "", almanacReasonApproximate},

		{"AE5: weak, 3 early ends", ongoing(3), all, "open", almanacMayEndEarly, ""},
		{"weak, 2 early ends", ongoing(2), all, "open", "", almanacReasonSignsDiffer},
		{"not weak, 5 early ends", with(ongoing(5), func(o *almanacOpening) { o.PathWeak = ptr(false) }), all, "open", "", almanacReasonSignsDiffer},
		{"no path value", with(ongoing(5), func(o *almanacOpening) { o.PathWeak = nil }), all, "open", "", almanacReasonNoClearSigns},
		{"neither sign", with(ongoing(0), func(o *almanacOpening) { o.PathWeak = ptr(false) }), all, "open", "", almanacReasonNoClearSigns},
		{"early end is switched off", ongoing(3), likelyOnly, "open", "", almanacReasonBand},
		{"a coming switch alone does not count", with(coming(1, nil), in(300)), almanacJudgeSwitch{EndsEarly: true}, "not_open", "", almanacReasonBand},
		{"120 minutes before the end", with(ongoing(3), in(120)), all, "open", almanacMayEndEarly, ""},
		{"121 minutes before the end", with(ongoing(3), in(121)), all, "open", "", almanacReasonNotNear},
		{"61 minutes before the end", with(ongoing(3), in(61)), all, "open", almanacMayEndEarly, ""},
		{"60 minutes before the end", with(ongoing(3), in(60)), all, "open", "", almanacReasonNotNear},
		{"closed, open before", with(ongoing(3), func(o *almanacOpening) { o.Live, o.Since = 0, almanacSeenOpen }), all, "open_earlier", "", almanacReasonNotOpen},
		{"AE4: never open", with(ongoing(3), func(o *almanacOpening) { o.Live, o.Since = 0, almanacSeenClosed }), all, "not_open", "", almanacReasonNotOpen},
		{"closed, the feed was down", with(ongoing(3), func(o *almanacOpening) { o.Live = 0 }), all, "", "", almanacReasonNotOpen},
		{"all day", with(ongoing(0), func(o *almanacOpening) { o.AllDay, o.Days = true, nil }), all, "open", "", almanacReasonAllDay},
	}
	for _, c := range cases {
		got := judgeOpening(c.o, c.sw)
		if got.State != c.state || got.Judgment != c.judgment || got.Reason != c.reason {
			t.Errorf("%s: %q %q %q, want %q %q %q", c.name, got.State, got.Judgment, got.Reason, c.state, c.judgment, c.reason)
		}
		// The facts stand beside every judgment and every reason.
		if got.BandFactor != c.o.BandFactor {
			t.Errorf("%s: the factor is lost", c.name)
		}
		days, other := got.DaysOnTime, got.DaysEndedEarly
		if c.o.Ongoing {
			days, other = other, days
		}
		if days != c.o.Days || other != nil {
			t.Errorf("%s: days %v and %v", c.name, got.DaysOnTime, got.DaysEndedEarly)
		}
		if (got.PathWeak != nil) != (c.o.Ongoing && got.State == almanacStateOpen && c.o.PathWeak != nil) {
			t.Errorf("%s: path_weak %v", c.name, got.PathWeak)
		}
	}
}

// Judgments exist only where the plan allows them.
func TestAlmanacJudgeSwitchesBands(t *testing.T) {
	for band := range almanacJudgeSwitches {
		if bandRank(band) < bandRank("20m") {
			t.Errorf("%s is no band of R7", band)
		}
	}
	if almanacJudgeSwitches["20m"].Doubtful || almanacJudgeSwitches["40m"] != (almanacJudgeSwitch{}) {
		t.Error("20m doubtful and all of 40m failed the test")
	}
}

// agendaScene is one lane whose feed always ran. Paths are closed on every
// half hour that openAt does not name.
type agendaScene struct {
	typ   *almanacTypical
	today *almanacToday
	facts *almanacFacts
}

const agendaSceneDay = noShowTestDay

func newAgendaScene(band string, slots []int, openAt ...int64) agendaScene {
	l := usualLane(slots, 24, 30)
	l.Band = band
	typ := &almanacTypical{}
	near := almanacNear{today: agendaSceneDay, known: [2]bool{true, true}}
	typ.Days.First = agendaSceneDay - almanacMaskDays
	for d := range typ.Days.Alive {
		typ.Days.Alive[d] = 1<<almanacSlotsPerDay - 1
		typ.Days.AliveAny[d] = typ.Days.Alive[d]
	}
	for s := range typ.Days.Median {
		typ.Days.Median[s] = 1000
		near.feed[0][s], near.feed[1][s] = 1000, 1000
	}
	var bits [2]uint64
	for _, abs := range openAt {
		if i := abs/48 - agendaSceneDay + 1; i >= 0 {
			bits[i] |= 1 << (abs % 48)
		} else {
			l.Open3x3[abs/48-typ.Days.First] |= 1 << (abs % 48)
			l.Any3x3[abs/48-typ.Days.First] |= 1 << (abs % 48)
		}
	}
	near.open = map[almanacLaneKey][2]uint64{{band, "NA"}: bits}
	near.any = near.open
	typ.Lanes = []almanacLane{l}
	return agendaScene{typ, &almanacToday{near: near}, &almanacFacts{Status: almanacFactsOK, Home: "EU", live: map[propIntelCellKey]int{}}}
}

func (s agendaScene) entry(t *testing.T, now int64) almanacAgendaEntry {
	t.Helper()
	s.facts.At = now
	ag := almanacAgenda(s.typ, s.today, now, s.facts)
	if len(ag) != 1 || ag[0].Today == nil {
		t.Fatalf("agenda %+v", ag)
	}
	return ag[0]
}

func TestAlmanacAgendaStateSinceUsualStart(t *testing.T) {
	day := agendaSceneDay
	night := append(slotRange(44, 47), slotRange(0, 7)...) // 22:00 to 04:00
	state := func(s agendaScene, now int64) string { return s.entry(t, now).Today.State }

	// AE9: open at 23:00, no reports now at 01:00.
	if got := state(newAgendaScene("20m", night, (day-1)*48+46), unixAt(day, 1, 0)); got != almanacStateOpenEarlier {
		t.Errorf("open at 23:00: %q", got)
	}
	// Open at 20:00, before the usual start.
	if got := state(newAgendaScene("20m", night, day*48+40), unixAt(day, 23, 0)); got != almanacStateNotOpen {
		t.Errorf("open only before the start: %q", got)
	}
	down := newAgendaScene("20m", night)
	down.today.near.feed[0][45] = 0
	if got := state(down, unixAt(day, 1, 0)); got != "" {
		t.Errorf("the feed was down for half an hour: %q, want no state", got)
	}
	down = newAgendaScene("20m", night, (day-1)*48+46)
	down.today.near.feed[0][45] = 0
	if got := state(down, unixAt(day, 1, 0)); got != almanacStateOpenEarlier {
		t.Errorf("the feed was down, but the path was open at 23:00: %q", got)
	}
	// The running half hour has few reports so far: that is no broken feed.
	fresh := newAgendaScene("20m", night)
	fresh.today.near.feed[1][2] = 5
	if got := state(fresh, unixAt(day, 1, 1)); got != almanacStateNotOpen {
		t.Errorf("one minute into the half hour: %q", got)
	}
	live := newAgendaScene("20m", night)
	live.facts.live[cellKey("20m", "NA")] = 2
	if got := state(live, unixAt(day, 1, 0)); got != almanacStateOpen {
		t.Errorf("two reports in the last 30 minutes: %q", got)
	}

	// An all-day path: "today" is the last 24 hours.
	if got := state(newAgendaScene("20m", allSlots(), (day-1)*48+31), unixAt(day, 15, 0)); got != almanacStateOpenEarlier {
		t.Errorf("all day, open 23.5 hours ago: %q", got)
	}
	e := newAgendaScene("20m", allSlots(), (day-1)*48+30).entry(t, unixAt(day, 15, 0))
	if e.Today.State != almanacStateNotOpen || e.Today.Reason != almanacReasonAllDay || e.Today.DaysEndedEarly != nil {
		t.Errorf("all day, open 24 hours ago: %+v", e.Today)
	}
}

func TestAlmanacAgendaJudgments(t *testing.T) {
	day := agendaSceneDay
	k := cellKey("10m", "NA")
	slots := slotRange(28, 35) // 14:00 to 18:00
	// On time yesterday only.
	s := newAgendaScene("10m", slots, (day-1)*48+29)
	s.facts.bandFactor = map[string]float64{"10m": 0.3}
	want := almanacEntryToday{State: almanacStateNotOpen, BandFactor: ptr(0.3), DaysOnTime: ptr(1), Judgment: almanacDoubtful}
	if got := s.entry(t, unixAt(day, 13, 0)); !reflect.DeepEqual(*got.Today, want) {
		t.Errorf("60 minutes before the start: %+v", got.Today)
	}
	if got := s.entry(t, unixAt(day, 11, 59)).Today; got.Reason != almanacReasonNotNear {
		t.Errorf("121 minutes before the start: %+v", got)
	}

	// Three early ends: on time in the last hour on two days only.
	s = newAgendaScene("10m", slots, (day-1)*48+34, (day-4)*48+35)
	s.facts.live[k] = 2
	s.facts.pathWeak = map[propIntelCellKey]bool{k: true}
	want = almanacEntryToday{State: almanacStateOpen, DaysEndedEarly: ptr(3), PathWeak: ptr(true), Judgment: almanacMayEndEarly}
	if got := s.entry(t, unixAt(day, 16, 30)); !reflect.DeepEqual(*got.Today, want) {
		t.Errorf("90 minutes before the end: %+v", got.Today)
	}

	// With a signal floor the state counts the reports at the floor, and the
	// judgment and its days count all reports: here no report of the last days
	// reached the floor.
	s = newAgendaScene("10m", slots, (day-1)*48+29, (day-2)*48+29, (day-3)*48+28, (day-4)*48+28, (day-5)*48+29)
	s.typ.Lanes[0].Open3x3, s.typ.Days.Alive = [almanacMaskDays]uint64{}, [almanacMaskDays]uint64{}
	s.today.near.open, s.today.near.known = nil, [2]bool{}
	s.facts.liveAny = map[propIntelCellKey]int{k: 9}
	want = almanacEntryToday{State: almanacStateNotOpen, DaysOnTime: ptr(5), Judgment: almanacLikely}
	if got := s.entry(t, unixAt(day, 13, 0)); !reflect.DeepEqual(*got.Today, want) {
		t.Errorf("with a signal floor: %+v", got.Today)
	}

	// Facts change neither the entries nor their order, and without usable
	// facts there is no today.
	two := newAgendaScene("10m", slots)
	later := two.typ.Lanes[0]
	later.Region, later.N = "SA", usualLane(slotRange(30, 35), 29, 30).N
	two.typ.Lanes = append([]almanacLane{later}, two.typ.Lanes...)
	now := unixAt(day, 13, 0)
	with := almanacAgenda(two.typ, two.today, now, two.facts)
	two.facts.Status = almanacFactsFeedLate
	without := almanacAgenda(two.typ, two.today, now, two.facts)
	for i := range with {
		if with[i].Today == nil || without[i].Today != nil {
			t.Errorf("entry %d: today %v and %v", i, with[i].Today, without[i].Today)
		}
		with[i].Today = nil
	}
	if len(with) != 2 || !reflect.DeepEqual(with, without) {
		t.Errorf("facts changed the list: %+v %+v", with, without)
	}
}
