package main

import "slices"

// almanac_judgment.go decides what an agenda entry says about today. One pure
// function makes every judgment, so the web list, the MCP assistant and the
// no-show answer always agree. The JSON carries codes; each surface has its
// own words.

// State of the path now.
const (
	almanacStateOpen        = "open"
	almanacStateOpenEarlier = "open_earlier" // closed now, open since the usual start
	almanacStateNotOpen     = "not_open"
)

const (
	almanacLikely      = "likely"
	almanacDoubtful    = "doubtful"
	almanacMayEndEarly = "may_end_early"
)

// Reasons for a missing judgment, in the order of the checks.
const (
	almanacReasonApproximate  = "approximate_place"
	almanacReasonOwnRegion    = "own_region"
	almanacReasonRegion       = "region_not_tested"
	almanacReasonAllDay       = "all_day"
	almanacReasonBand         = "band_not_tested"
	almanacReasonNotNear      = "not_near"
	almanacReasonNotOpen      = "not_open"
	almanacReasonDaysMissing  = "days_missing"
	almanacReasonAlreadyOpen  = "already_open"
	almanacReasonSignsDiffer  = "signs_disagree"
	almanacReasonNoClearSigns = "no_clear_sign"
)

// almanacUntestedRegions were no target in the replay.
var almanacUntestedRegions = []string{"KH6"}

// almanacEntryToday is the today object of an agenda entry.
type almanacEntryToday struct {
	// State is absent when the path is closed now, no half hour since the
	// usual start was open and the feed was down in one of them.
	State string `json:"state,omitempty"`
	// BandFactor is the band now as a factor of normal, over all regions but
	// the operator's own. Absent when too few reports are usual.
	BandFactor *float64 `json:"band_factor,omitempty"`
	// DaysOnTime (coming) and DaysEndedEarly (ongoing) count 0 to 5 of the
	// last 5 days; absent when the feed was down on one of them.
	DaysOnTime     *int `json:"days_on_time,omitempty"`
	DaysEndedEarly *int `json:"days_ended_early,omitempty"`
	// PathWeak: an open path has far fewer reports than usual.
	PathWeak *bool  `json:"path_weak,omitempty"`
	Judgment string `json:"judgment,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// almanacOpening is what judgeOpening knows about one entry.
type almanacOpening struct {
	Region, Home    string
	Ongoing, AllDay bool
	// MinutesTo is the time to the usual start, or for an ongoing opening to
	// its usual end.
	MinutesTo   int
	Approximate bool
	Live        int         // reports on the path in the last 30 minutes that reach the signal floor, if there is one
	LiveAny     int         // the same without a signal floor
	Since       almanacSeen // ongoing: open in a half hour since the usual start
	BandFactor  *float64
	// Days counts all reports, also with a signal floor. It is the number of the last 5 days on which the path came on time,
	// or for an ongoing opening on which it ended early; nil when not known.
	Days     *int
	PathWeak *bool
}

// judgeOpening gives the state, the facts and the judgment of one entry. It
// reads no clock, no cache and no database.
func judgeOpening(o almanacOpening, sw almanacJudgeSwitch) almanacEntryToday {
	open := o.Live >= almanacOpenMinSpotsPSKR
	out := almanacEntryToday{BandFactor: o.BandFactor}
	switch {
	case open:
		out.State = almanacStateOpen
	case o.Ongoing && o.Since == almanacSeenOpen:
		out.State = almanacStateOpenEarlier
	case !o.Ongoing || o.Since == almanacSeenClosed:
		out.State = almanacStateNotOpen
	}
	if o.Ongoing {
		out.DaysEndedEarly = o.Days
		if open {
			out.PathWeak = o.PathWeak
		}
	} else {
		out.DaysOnTime = o.Days
	}
	out.Judgment, out.Reason = judgeSigns(o, open, sw)
	return out
}

// judgeSigns returns a judgment or the reason why there is none. The signs of
// a judgment count all reports, because the rules were tested only that way;
// with a signal floor it says that the path opens, not that signals reach the
// floor. Only "may end early" also needs a path that is open at the floor.
func judgeSigns(o almanacOpening, open bool, sw almanacJudgeSwitch) (judgment, reason string) {
	tested := sw.Doubtful || sw.Likely
	near := o.MinutesTo <= almanacJudgeAheadMin
	if o.Ongoing {
		tested = sw.EndsEarly
		near = near && o.MinutesTo > almanacEndStopMin
	}
	switch {
	case o.Approximate:
		return "", almanacReasonApproximate
	case o.Region == o.Home:
		return "", almanacReasonOwnRegion
	case slices.Contains(almanacUntestedRegions, o.Region):
		return "", almanacReasonRegion
	case o.AllDay:
		return "", almanacReasonAllDay
	case !tested:
		return "", almanacReasonBand
	case !near:
		return "", almanacReasonNotNear
	case o.Ongoing && !open:
		return "", almanacReasonNotOpen
	case o.Days == nil:
		return "", almanacReasonDaysMissing
	}
	// give returns a judgment only when it passed its test on this band.
	give := func(on bool, judgment string) (string, string) {
		if !on {
			return "", almanacReasonBand
		}
		return judgment, ""
	}
	if o.Ongoing {
		early := *o.Days >= almanacEarlyEndMinDays
		weak := o.PathWeak != nil && *o.PathWeak
		switch {
		case early && weak:
			return give(sw.EndsEarly, almanacMayEndEarly)
		case o.PathWeak != nil && early != weak:
			return "", almanacReasonSignsDiffer
		}
		return "", almanacReasonNoClearSigns
	}
	// A missing band factor does not prevent a judgment (R6).
	bandWeak := o.BandFactor != nil && *o.BandFactor <= almanacWeakMax
	bandNormal := o.BandFactor != nil && !bandWeak
	switch {
	case *o.Days <= almanacDoubtfulMaxDays && o.LiveAny >= almanacOpenMinSpotsPSKR:
		return "", almanacReasonAlreadyOpen
	case *o.Days <= almanacDoubtfulMaxDays && bandNormal, *o.Days == almanacJudgeDays && bandWeak:
		return "", almanacReasonSignsDiffer
	case *o.Days <= almanacDoubtfulMaxDays:
		return give(sw.Doubtful, almanacDoubtful)
	case *o.Days == almanacJudgeDays:
		return give(sw.Likely, almanacLikely)
	}
	return "", almanacReasonNoClearSigns
}

// almanacOpeningFor collects the facts of window w at Unix second now. The
// window comes from the list, the counts from the 3×3 squares. facts must be
// usable.
func almanacOpeningFor(p almanacPathDays, w almanacSlotWindow, now int64, facts *almanacFacts) almanacOpening {
	const n = almanacSlotsPerDay
	key := propIntelCellKey{band: p.lane.Band, region: p.lane.Region}
	o := almanacOpening{
		Region:      p.lane.Region,
		Home:        facts.Home,
		Approximate: facts.Approximate,
		Live:        facts.live[key],
		LiveAny:     facts.liveAny[key],
	}
	if v, ok := facts.bandFactor[key.band]; ok {
		o.BandFactor = &v
	}
	if v, ok := facts.pathWeak[key]; ok {
		o.PathWeak = &v
	}
	nowAbs := now / 1800
	nowSlot := int(nowAbs % n)
	o.Ongoing = w.contains(nowSlot)
	o.AllDay = w.Len >= n
	all := p
	all.any = true
	var days int
	var known bool
	var target int64 // the half hour that MinutesTo counts to
	switch {
	case o.AllDay:
		// Usually open all day: "today" is the last 24 hours.
		o.Since = p.openSince(nowAbs-n+1, now, facts.At)
		return o
	case o.Ongoing:
		start := nowAbs - int64((nowSlot-w.Start+n)%n)
		target = start + int64(w.Len)
		o.Since = p.openSince(start, now, facts.At)
		days, known = all.daysEndedEarly(target)
	default:
		target = nowAbs + int64((w.Start-nowSlot+n)%n)
		days, known = all.daysOnTime(target)
	}
	o.MinutesTo = int(target*almanacSlotMinutes - now/60)
	if known {
		o.Days = &days
	}
	return o
}
