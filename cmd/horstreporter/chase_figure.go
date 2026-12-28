package main

// chase_figure.go — the percent figure of chase_check: the chance that a
// station in the operator's area reports the DX station in the next 30
// minutes, given that the DX station is active and at least 5 reports show it
// in that time.
//
//	logit(p) = c0 + a*ln(1+T) + b*ln(1+U) + H*max(0, c - d*ln(1+T)) + region + band
//
// T is the sum of the path weights over all rings inside the limit in the last
// 30 minutes, U the usual count of the area for band and region in the
// predicted half hour, H is 1 when a station in the area reported the DX
// station on this band in the last 30 minutes. Without U a second set of values
// applies. An area with its own fit has its own two sets, every other area
// takes the shared ones. The values are in chase_figure_coef.go, the test that
// fits and grades them is TestChaseReplay.

import (
	"math"
	"math/bits"
	"time"

	"horstreporter/internal/region"
)

const (
	// chaseFigureVersion marks an answer whose figures have this meaning. An
	// answer without the field carries the old, uncorrected figures.
	chaseFigureVersion = 2
	// chaseFigureMinutes is the figure's own window, whatever window the
	// request asked for, and the length of the predicted time.
	chaseFigureMinutes = 30
	// chaseFigureMinKm: the values were fitted on stations farther than this.
	chaseFigureMinKm = 3000.0

	chaseFigureMeaning = "ft8 is the chance in percent that a station in your area reports this DX station in the next 30 minutes, if the DX station is active and at least 5 reports show it in that time. It is no promise for your own station. The cw and ssb figures are estimates without a test."

	chaseBasisUsual   = "usual"
	chaseBasisNoUsual = "no_usual"

	chaseNoFigureFeedLate = "feed_late"
	chaseNoFigureUnknown  = "unknown_station"
)

var chaseEstimatedModes = []string{"cw", "ssb"}

// chaseCoef is one set of correction values.
type chaseCoef struct {
	c0         float64
	paths      float64 // a: ln(1+T)
	usual      float64 // b: ln(1+U), 0 in the set without usual values
	heard      float64 // c: H
	heardPaths float64 // d: -H*ln(1+T)
	region     map[string]float64
	band       map[string]float64
}

// chaseCoefPair is the set with and the set without usual values.
type chaseCoefPair struct{ usual, noUsual chaseCoef }

// chaseFigureInput is everything the formula reads.
type chaseFigureInput struct {
	pathSum  float64
	usual    float64
	hasUsual bool
	heard    bool
	region   string // "??" when the server cannot name it
	band     string
}

// regionValue is the value of a region, the average of all regions for one
// that has no name: 0 lies far above most regions and would state too much.
func (c *chaseCoef) regionValue(reg string) float64 {
	if v, ok := c.region[reg]; ok {
		return v
	}
	all := region.AllRegions()
	var sum float64
	for _, r := range all {
		sum += c.region[string(r)]
	}
	return sum / float64(len(all))
}

// chance is the formula, between 0 and 1. A report from the area never lowers
// it: with very many paths the bonus of some sets would fall below 0.
func (c *chaseCoef) chance(in chaseFigureInput) float64 {
	lt := math.Log1p(in.pathSum)
	z := c.c0 + c.paths*lt + c.usual*math.Log1p(in.usual) + c.regionValue(in.region) + c.band[in.band]
	if in.heard {
		z += max(0, c.heard-c.heardPaths*lt)
	}
	return 1 / (1 + math.Exp(-z))
}

// chaseChance picks the set for the home square (centre of the area) and keeps
// the result where the rounded figure claims neither 0 nor 100.
func chaseChance(homeSquare string, in chaseFigureInput) float64 {
	pair, ok := chaseAreaCoef[homeSquare]
	if !ok {
		pair = &chaseCoefPair{chaseCoefUsual, chaseCoefNoUsual}
	}
	return pair.chance(in)
}

func (p *chaseCoefPair) chance(in chaseFigureInput) float64 {
	if in.hasUsual {
		return clampChaseChance(p.usual.chance(in))
	}
	return clampChaseChance(p.noUsual.chance(in))
}

func clampChaseChance(p float64) float64 { return math.Max(0.01, math.Min(0.99, p)) }

// chaseConfidenceOf is the answer per mode: the chance for FT8, and its product
// with the mode's share of the path evidence for CW and SSB. Without paths the
// shares, and so these two figures, are 0.
func chaseConfidenceOf(p float64, s chaseStrength) chaseConfidence {
	pct := func(share float64) int { return int(math.Round(100 * p * share)) }
	return chaseConfidence{FT8: pct(1), CW: pct(s.cwShare), SSB: pct(s.ssbShare)}
}

// chaseFigureInfo says what the figure rests on and whether a test covers it.
type chaseFigureInfo struct {
	Basis        string   `json:"basis"` // usual | no_usual
	Confirmed    bool     `json:"confirmed"`
	NotConfirmed []string `json:"not_confirmed"` // area | place | distance | band | region | no_usual
}

func chaseFigureInfoOf(in chaseFigureInput, homeSquare, dxFrom string, distKm float64) *chaseFigureInfo {
	f := &chaseFigureInfo{Basis: chaseBasisUsual, NotConfirmed: []string{}}
	why := func(when bool, reason string) {
		if when {
			f.NotConfirmed = append(f.NotConfirmed, reason)
		}
	}
	if !in.hasUsual {
		f.Basis = chaseBasisNoUsual
	}
	_, bandFitted := chaseCoefUsual.band[in.band]
	why(!chaseConfirmedSquares[homeSquare], "area")
	why(dxFrom == "dxcc", "place") // country centre: no replay case was placed like that
	why(distKm <= chaseFigureMinKm, "distance")
	why(!bandFitted, "band")
	why(!region.Region(in.region).IsValid(), "region")
	why(!in.hasUsual, "no_usual")
	f.Confirmed = len(f.NotConfirmed) == 0
	return f
}

// ---------------------------------------------------------------------------
// Usual counts
// ---------------------------------------------------------------------------

// chaseUsual holds the usual count of an area per band and region in the half
// hour that the figure predicts. A nil value means that there are none.
type chaseUsual struct {
	byCell map[propIntelCellKey]float64
}

// chaseUsualAt reads the half hour from now on out of the area's day sums. It
// weighs the two slots this half hour touches by their overlap, so the figure
// does not jump at a slot change. Too few covered days in a touched slot
// give nil. A cell without reports on enough days is a real 0.
func chaseUsualAt(day fromHereDaySums, now int64) *chaseUsual {
	segs := fromHereWindowSegments(now+chaseFigureMinutes*60, chaseFigureMinutes)
	for _, s := range segs {
		if day.covered[s.Slot] < propIntelMinSampleDays {
			return nil
		}
	}
	u := &chaseUsual{byCell: map[propIntelCellKey]float64{}}
	for key, slots := range computeFromHereDayCurves(day.sums, day.covered).ByCell {
		for _, s := range segs {
			u.byCell[key] += slots[s.Slot] * s.Weight
		}
	}
	return u
}

// count is the usual count of a cell, ok=false when it is not known.
func (u *chaseUsual) count(band, reg string) (n float64, ok bool) {
	if u == nil || !bandInScope(band) || !region.Region(reg).IsValid() {
		return 0, false
	}
	return u.byCell[propIntelCellKey{band: band, region: reg}], true
}

// chaseUsualFor reads the usual counts of the home area. It waits at most
// fromHereDayWait: a slower fetch goes on and serves the next request.
func chaseUsualFor(home *liveArea, now int64) *chaseUsual {
	e := fromHereDayEntry(fromHereAreaGrids(home.Centre, true, home), now)
	if e == nil || !e.wait(fromHereDayWait) {
		return nil
	}
	return chaseUsualAt(e.val, now)
}

// ---------------------------------------------------------------------------
// Late feed
// ---------------------------------------------------------------------------

// chaseFeedLate reports whether the live reports are too old or too few for a
// figure: the feed runs more than noShowMaxLagSec late, or more than that is
// missing from the figure's window after a restart. It reads the measured lag,
// because evalNowFor returns 0 for a feed more than feedLagMaxSec behind. What
// the reports show about the feed is in chaseFeedSeen.
func chaseFeedLate(now int64, fig chaseWindow) bool {
	if lag, _ := pskrFeedLag.estimate(now); lag > noShowMaxLagSec {
		return true
	}
	from := min(fig.end, max(fig.from, liveHistoryCompleteSince.Load()))
	missing := fig.end - fig.from
	for _, s := range liveSegments(from, fig.end) {
		missing -= s[1] - s[0]
	}
	return missing > noShowMaxLagSec
}

// chaseFeedSeen is what one scan learns about the PSKReporter feed itself.
type chaseFeedSeen struct {
	newest  int64  // time of the newest report up to now, 0 = none
	minutes uint32 // bit i: a report in minute i of the figure's window
}

// note records a report sec seconds after the start of the figure's window.
func (s *chaseFeedSeen) note(sec int64) {
	s.minutes |= 1 << uint(min(sec/60, chaseFigureMinutes-1))
}

// broken reports whether the reports themselves show a feed that is too old or
// too incomplete for a figure. The age of the newest report covers a server
// that has not measured any arrival. The empty minutes cover an outage of the
// feed that ended: the lag is small again and no restart marker exists, but
// the hole stays in the window. The feed carries hundreds of reports per
// second, so an empty minute is a hole and no quiet time.
func (s chaseFeedSeen) broken(now int64) bool {
	empty := chaseFigureMinutes - bits.OnesCount32(s.minutes)
	return now-s.newest > noShowMaxLagSec || empty*60 > noShowMaxLagSec
}

func chaseFigureWindow(now int64) chaseWindow {
	end, _, _ := evalNowFor(now, chaseFigureMinutes)
	return chaseWindow{from: end - int64(chaseFigureMinutes*time.Minute/time.Second), end: end}
}
