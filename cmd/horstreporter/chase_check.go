package main

// chase_check.go — GET /api/chase_check: for each DX station of a cluster spot
// (one call on one band), is there evidence that the general area of the DX is
// reachable from the operator's general area now, with what SNR, and how big is
// the chance that somebody near the operator hears the DX station
// (chase_figure.go)?
//
// The evidence rests on live PSKReporter FT8/FT4 reports only: every report on
// the band with one end in the operator's live area and the other end in the
// DX area. The DX area grows by rings of grid squares around the DX square
// (ring 0 is the DX square) until the summed path weights E reach
// chaseEvidenceTarget, but never past a third of the distance from the home
// area to the DX and never past chaseReachKm. When that limit stops the growth
// first, the answer marks the evidence as thin. The reports are weighted by
// the distance of their far end from the DX and by age. Reports of the DX
// station itself are not part of the evidence: they only tell whether the
// operator's area heard it (heard_near). The MCP tool chase_check (mcp_tools_chase.go)
// wraps this handler.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"horstreporter/internal/cty"
	"horstreporter/internal/maidenhead"
)

const (
	chaseMaxCalls       = 50
	chaseDefaultMinutes = 30
	chaseMaxMinutes     = 60

	// chaseReachKm is the largest radius of the DX area, and the distance
	// from the DX beyond which a far end weighs 0.
	chaseReachKm = 2500.0
	// chaseLimitShare: the DX area never grows past this share of the
	// distance from the home area to the DX.
	chaseLimitShare = 1.0 / 3.0
	// chaseEvidenceTarget is the E (summed path weights) at which the DX area
	// stops growing.
	chaseEvidenceTarget = 3.0
	// chaseFullWeightKm is the distance up to which a far end weighs 1; the
	// weight halves for each further chaseHalfKm.
	chaseFullWeightKm = 300.0
	chaseHalfKm       = 500.0
	// chaseOldestAgeWeight is the weight of a report at the start of the
	// window (a report from now weighs 1, the weight falls in a line).
	chaseOldestAgeWeight = 0.5
	// chaseDefaultCWFloorDb is the pskr CW floor of prop_intel/v2.
	chaseDefaultCWFloorDb = -18
)

// ---------------------------------------------------------------------------
// Response
// ---------------------------------------------------------------------------

type chaseDX struct {
	Locator    string `json:"locator"`
	From       string `json:"from"` // request | feed | qrz | dxcc
	Entity     string `json:"entity,omitempty"`
	DistanceKm int    `json:"distance_km"`
	BearingDeg int    `json:"bearing_deg"`
}

type chaseConfidence struct {
	FT8 int `json:"ft8"`
	CW  int `json:"cw"`
	SSB int `json:"ssb"`
}

type chaseSNR struct {
	Median int `json:"median"`
	Best   int `json:"best"`
}

type chaseEvidence struct {
	Paths          int  `json:"paths"`
	Reports        int  `json:"reports"`
	DXToUs         int  `json:"dx_to_us"`
	UsToDX         int  `json:"us_to_dx"`
	NearestKm      *int `json:"nearest_km"`
	MedianKm       *int `json:"median_km"`
	NewestAgeSec   *int `json:"newest_age_s"`
	StationsNearDX int  `json:"stations_near_dx"`
	// RadiusKm is the radius of the DX area that was used: the farthest square
	// centre of the last ring, measured from the DX square centre (0 is the
	// DX square alone). Thin is true when the limit stopped the growth before
	// E reached chaseEvidenceTarget.
	RadiusKm int  `json:"radius_km"`
	Thin     bool `json:"thin"`
}

// chaseHeard is the sign "heard near now": the reports of the DX station by
// receivers in the home area on this band in the figure's window.
type chaseHeard struct {
	Reports      int `json:"reports"`
	NewestAgeSec int `json:"newest_age_s"`
}

type chaseStation struct {
	Call string   `json:"call"`
	Band string   `json:"band"`
	DX   *chaseDX `json:"dx"`
	// ConfidencePct is null for an unknown station and while the feed is late;
	// NoFigureReason then says which.
	ConfidencePct  *chaseConfidence `json:"confidence_pct"`
	SNRDb          *chaseSNR        `json:"snr_db"`
	Evidence       *chaseEvidence   `json:"evidence"`
	HeardNear      *chaseHeard      `json:"heard_near"`
	Figure         *chaseFigureInfo `json:"figure"`
	NoFigureReason string           `json:"no_figure_reason,omitempty"`
}

type chaseFloors struct {
	CW  int `json:"cw"`
	SSB int `json:"ssb"`
}

type chaseCheckResponse struct {
	QTH            string         `json:"qth"`
	HomeArea       *liveArea      `json:"home_area,omitempty"`
	GeneratedAt    int64          `json:"generated_at"`
	WindowMinutes  int            `json:"window_minutes"`
	FeedLagSeconds int64          `json:"feed_lag_seconds"`
	FloorsDb       chaseFloors    `json:"floors_db"`
	FigureVersion  int            `json:"figure_version"`
	FigureMeaning  string         `json:"figure_meaning"`
	EstimatedModes []string       `json:"estimated_modes"`
	Stations       []chaseStation `json:"stations"`
}

// ---------------------------------------------------------------------------
// Path weights (pure)
// ---------------------------------------------------------------------------

// chaseDistWeight is the weight of a far end at km from the DX: 1 up to
// chaseFullWeightKm, then halving for each chaseHalfKm, 0 beyond chaseReachKm.
func chaseDistWeight(km float64) float64 {
	switch {
	case km > chaseReachKm:
		return 0
	case km <= chaseFullWeightKm:
		return 1
	}
	return math.Pow(0.5, (km-chaseFullWeightKm)/chaseHalfKm)
}

// chaseAgeWeight is 1 for a report at the window end and chaseOldestAgeWeight
// at the window start.
func chaseAgeWeight(ageSec, windowSec int64) float64 {
	if windowSec <= 0 {
		return 1
	}
	f := float64(ageSec) / float64(windowSec)
	f = math.Max(0, math.Min(1, f))
	return 1 - (1-chaseOldestAgeWeight)*f
}

func medianInt(v []int) int {
	s := append([]int(nil), v...)
	sort.Ints(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return int(math.Round(float64(s[n/2-1]+s[n/2]) / 2))
}

// ---------------------------------------------------------------------------
// DX placement
// ---------------------------------------------------------------------------

var serverCtyFallback struct {
	once sync.Once
	r    *cty.Resolver
}

// serverCty is the server's cty.dat resolver (the one -cty-path configured on
// the baseline engine), or the embedded copy when there is none.
func serverCty() *cty.Resolver {
	if e := dxBaseline; e != nil {
		e.mu.RLock()
		r := e.ctyResolver
		e.mu.RUnlock()
		if r != nil {
			return r
		}
	}
	serverCtyFallback.once.Do(func() { serverCtyFallback.r = loadCtyResolver("") })
	return serverCtyFallback.r
}

type chaseReq struct {
	call, band, locator string
}

// chasePlace is where the DX is: its position, and how we know it.
type chasePlace struct {
	lat, lon float64
	locator  string
	from     string
	entity   string
}

// chaseResolveDX places the DX: the locator of the request, else the call's
// locator from the callsign cache (PSKReporter / WSPR reports, QRZ), else the
// centroid of its cty.dat entity. ok is false when none of them knows it.
func chaseResolveDX(r chaseReq, ctyRes *cty.Resolver, now int64) (chasePlace, bool) {
	ent, _, entOK := ctyRes.Resolve(r.call)
	p := chasePlace{}
	if entOK {
		p.entity = ent.Name
	}
	switch {
	case r.locator != "":
		p.locator, p.from = r.locator, "request"
	default:
		if loc, st := callLocators.resolve(r.call, now); st.ok() && maidenhead.IsLocator(strings.ToUpper(loc)) {
			p.locator, p.from = strings.ToUpper(loc), "feed"
			if st == resolveQRZ {
				p.from = "qrz"
			}
		}
	}
	if p.locator != "" {
		p.lat, p.lon = maidenhead.ToLatLng(p.locator)
		return p, true
	}
	if entOK && (ent.Lat != 0 || ent.Lon != 0) {
		p.lat, p.lon, p.from = ent.Lat, ent.Lon, "dxcc"
		p.locator = maidenhead.FromLatLng(ent.Lat, ent.Lon, 4)
		return p, true
	}
	return p, false
}

// ---------------------------------------------------------------------------
// One scan of the live history for every entry
// ---------------------------------------------------------------------------

// chaseCellKey is one propagation sample: a pair of grid squares, the home
// end and the far end (square index x*180+y). Many stations in the same two
// squares are one sample, not many.
type chaseCellKey struct{ home, far int }

type chasePathAcc struct {
	km      float64 // distance of the far square centre from the DX
	ring    int     // ring of the far square around the DX square
	bestSNR int
	newestT int64
	reports int
	dxToUs  int
	usToDX  int
}

// chaseWindow is a span of report times, both ends included.
type chaseWindow struct{ from, end int64 }

func (w chaseWindow) holds(t int64) bool { return t >= w.from && t <= w.end }

// chaseGeo is the DX area of one entry.
type chaseGeo struct {
	dxLat, dxLon float64
	dxX, dxY     int
	// maxRing is the last ring the limit allows; radii[r] is the radius of
	// ring r in km.
	maxRing int
	radii   []float64
	// dist caches the distance from the DX to the centre of each square of the
	// largest block, plus 1 km (0 = not measured yet).
	dist []float64
}

// chaseAcc collects the evidence of one entry in one window.
type chaseAcc struct {
	chaseGeo
	// call is the DX station: its own reports never count as evidence.
	call  string
	paths map[chaseCellKey]*chasePathAcc
	// near maps a station to the smallest ring in which it was active.
	near map[string]int
	// fig collects what the figure needs in the figure's own window. It is the
	// accumulator itself while both windows are the same.
	fig *chaseAcc
	// heard and heardT are the reports of the DX station by receivers in the
	// home area and the time of the newest one. Only fig counts them.
	heard  int
	heardT int64
}

// chaseLimitKm is the largest radius of the DX area for a DX at distKm from
// the home area.
func chaseLimitKm(distKm float64) float64 {
	return math.Min(chaseReachKm, distKm*chaseLimitShare)
}

// chaseRingRadiusKm is the radius of ring r around square (x, y): the distance
// from the square centre to the farthest corner square of the block.
func chaseRingRadiusKm(x, y, r int) float64 {
	cLat, cLon := float64(y)-90+0.5, float64(x)*2-180+1
	var far float64
	for _, dx := range [2]int{-r, r} {
		for _, dy := range [2]int{-r, r} {
			cy := min(179, max(0, y+dy))
			cx := ((x+dx)%180 + 180) % 180
			far = math.Max(far, haversineKm(cLat, cLon, float64(cy)-90+0.5, float64(cx)*2-180+1))
		}
	}
	return far
}

// newChaseAcc starts the entry of a DX place. limitKm caps the radius of the
// DX area (see chaseLimitKm). The caller sets call.
func newChaseAcc(p chasePlace, limitKm float64) *chaseAcc {
	a := &chaseAcc{chaseGeo: chaseGeo{dxLat: p.lat, dxLon: p.lon,
		dxX: min(179, max(0, int((p.lon+180)/2))), dxY: min(179, max(0, int(p.lat+90)))}, paths: map[chaseCellKey]*chasePathAcc{}, near: map[string]int{}}
	a.fig = a
	for r := 0; r < 90; r++ {
		km := chaseRingRadiusKm(a.dxX, a.dxY, r)
		if r > 0 && km > limitKm {
			break
		}
		a.radii = append(a.radii, km)
	}
	a.maxRing = len(a.radii) - 1
	a.dist = make([]float64, (2*a.maxRing+1)*(2*a.maxRing+1))
	return a
}

// splitFigure gives the figure an accumulator of its own, for a request whose
// window is not the figure's.
func (a *chaseAcc) splitFigure() {
	a.fig = &chaseAcc{chaseGeo: a.chaseGeo, call: a.call, paths: map[chaseCellKey]*chasePathAcc{}}
}

// reach is the distance from the DX to the centre of square (x, y), its ring
// around the DX square. ok is false beyond the limit.
func (a *chaseGeo) reach(x, y int) (km float64, ring int, ok bool) {
	dx, dy := x-a.dxX, y-a.dxY
	if dy > a.maxRing || dy < -a.maxRing {
		return 0, 0, false // most squares of the world end here
	}
	if dx > 90 {
		dx -= 180
	} else if dx < -90 {
		dx += 180
	}
	ring = max(absInt(dx), absInt(dy))
	if ring > a.maxRing {
		return 0, 0, false
	}
	at := &a.dist[(dx+a.maxRing)*(2*a.maxRing+1)+dy+a.maxRing]
	if *at == 0 {
		*at = 1 + haversineKm(a.dxLat, a.dxLon, float64(y)-90+0.5, float64(x)*2-180+1)
	}
	return *at - 1, ring, true
}

// noteNear records that station call was active in the given ring.
func (a *chaseAcc) noteNear(call string, ring int) {
	if r, ok := a.near[call]; !ok || ring < r {
		a.near[call] = ring
	}
}

// addPath counts one report between the home area and the DX area.
func (a *chaseAcc) addPath(k chaseCellKey, km float64, ring int, usToDX bool, m *MQTTMessage) {
	p := a.paths[k]
	if p == nil {
		p = &chasePathAcc{km: km, ring: ring, bestSNR: m.RP}
		a.paths[k] = p
	}
	if usToDX {
		p.usToDX++
	} else {
		p.dxToUs++
	}
	p.reports++
	p.bestSNR = max(p.bestSNR, m.RP)
	p.newestT = max(p.newestT, m.T)
}

// chaseScope is where and when a scan looks: the operator's area, the wall
// clock, the window of the shown evidence and the window of the figure.
type chaseScope struct {
	home       *liveArea
	now        int64
	shown, fig chaseWindow
}

// chaseScan walks hist once and adds every PSKReporter report on a wanted band
// inside a window to the entries of that band. A report of the entry's own DX
// station goes to the sign "heard near" and nowhere else. The result says when
// the feed reported anything, on any band. The per-message work allocates only
// when a path (square pair) or a station is new.
func chaseScan(hist []MQTTMessage, accs []*chaseAcc, bands []string, sc chaseScope) (seen chaseFeedSeen) {
	home := sc.home
	byBand := map[string][]int{}
	for i, a := range accs {
		if a != nil {
			byBand[bands[i]] = append(byBand[bands[i]], i)
		}
	}
	for i := range hist {
		m := &hist[i]
		inShown, inFig := sc.shown.holds(m.T), sc.fig.holds(m.T)
		newer := m.T > seen.newest && m.T <= sc.now
		if !inShown && !inFig && !newer {
			continue
		}
		if sourceTypeForMessage(*m) != "mqtt" {
			continue
		}
		if newer {
			seen.newest = m.T
		}
		if inFig {
			seen.note(m.T - sc.fig.from)
		}
		if !inShown && !inFig {
			continue
		}
		idxs, ok := byBand[normalizeBand(m.B)]
		if !ok {
			continue
		}
		sx, sy, sok := maidenhead.SquareXYFold(m.SL)
		rx, ry, rok := maidenhead.SquareXYFold(m.RL)
		homeS := sok && absInt(sx-home.x) <= home.Radius && absInt(sy-home.y) <= home.Radius
		homeR := rok && absInt(rx-home.x) <= home.Radius && absInt(ry-home.y) <= home.Radius
		// matchCall finds more than an equal call only in a call with a slash.
		slashS, slashR := strings.IndexByte(m.SC, '/') >= 0, strings.IndexByte(m.RC, '/') >= 0
		for _, ai := range idxs {
			a := accs[ai]
			var kmS, kmR float64
			var ringS, ringR int
			var nearS, nearR bool
			if sok {
				kmS, ringS, nearS = a.reach(sx, sy)
			}
			if rok {
				kmR, ringR, nearR = a.reach(rx, ry)
			}
			if !homeR && !nearS && !nearR {
				continue
			}
			if a.call != "" {
				// Before any use of the reach: the sign also counts when the
				// locator in the report is far from the assumed place.
				if m.SC == a.call || slashS && matchCall(m.SC, a.call) {
					if homeR && inFig {
						a.fig.heard++
						a.fig.heardT = max(a.fig.heardT, m.T)
					}
					continue
				}
				if m.RC == a.call || slashR && matchCall(m.RC, a.call) {
					continue
				}
			}
			if inShown {
				if nearS && m.SC != "" {
					a.noteNear(m.SC, ringS)
				}
				if nearR && m.RC != "" {
					a.noteNear(m.RC, ringR)
				}
			}
			var km float64
			var ring int
			var k chaseCellKey
			usToDX := false
			switch {
			case homeS && nearR:
				km, ring, k, usToDX = kmR, ringR, chaseCellKey{sx*180 + sy, rx*180 + ry}, true
			case homeR && nearS:
				km, ring, k = kmS, ringS, chaseCellKey{rx*180 + ry, sx*180 + sy}
			default:
				continue
			}
			if inShown {
				a.addPath(k, km, ring, usToDX, m)
			}
			if inFig && a.fig != a {
				a.fig.addPath(k, km, ring, usToDX, m)
			}
		}
	}
	return seen
}

// chaseStrength is what the figure takes from the paths: the sum of the path
// weights over every ring inside the limit (it only rises with more reports,
// unlike the E of the ring that was used), and the weighted share of the paths
// in the used ring whose best SNR reaches the floor of a mode.
type chaseStrength struct {
	pathSum           float64
	cwShare, ssbShare float64
}

// chaseResult turns one accumulator into the station's answer blocks. It
// grows the DX area ring by ring and stops at the first ring where E, the sum
// of the path weights, reaches chaseEvidenceTarget. When the limit comes first
// the evidence is thin. Everything in the answer counts the paths and stations
// inside the ring that was used.
func chaseResult(a *chaseAcc, end int64, windowSec int64, cwFloor, ssbFloor int) (chaseStrength, *chaseSNR, *chaseEvidence) {
	type weighted struct {
		p *chasePathAcc
		w float64
	}
	all := make([]weighted, 0, len(a.paths))
	perRing := make([]float64, a.maxRing+1)
	var st chaseStrength
	for _, p := range a.paths {
		w := chaseDistWeight(p.km) * chaseAgeWeight(max(0, end-p.newestT), windowSec)
		all = append(all, weighted{p, w})
		perRing[p.ring] += w
		st.pathSum += w
	}
	used, thin, e := a.maxRing, true, 0.0
	for r, w := range perRing {
		if e += w; e >= chaseEvidenceTarget-1e-9 {
			used, thin = r, false
			break
		}
	}
	ev := &chaseEvidence{RadiusKm: int(math.Round(a.radii[used])), Thin: thin}
	for _, r := range a.near {
		if r <= used {
			ev.StationsNearDX++
		}
	}
	var usedSum float64
	snrs := make([]int, 0, len(all))
	kms := make([]int, 0, len(all))
	var newest int64
	best := math.MinInt
	for _, c := range all {
		if c.p.ring > used {
			continue
		}
		usedSum += c.w
		if c.p.bestSNR >= cwFloor {
			st.cwShare += c.w
		}
		if c.p.bestSNR >= ssbFloor {
			st.ssbShare += c.w
		}
		snrs = append(snrs, c.p.bestSNR)
		kms = append(kms, int(math.Round(c.p.km)))
		ev.Reports += c.p.reports
		ev.DXToUs += c.p.dxToUs
		ev.UsToDX += c.p.usToDX
		newest = max(newest, c.p.newestT)
		best = max(best, c.p.bestSNR)
	}
	if usedSum > 0 {
		st.cwShare /= usedSum
		st.ssbShare /= usedSum
	}
	ev.Paths = len(snrs)
	if ev.Paths == 0 {
		return st, nil, ev
	}
	sort.Ints(kms)
	ev.NearestKm = ptrInt(kms[0])
	ev.MedianKm = ptrInt(medianInt(kms))
	ev.NewestAgeSec = ptrInt(int(max(0, end-newest)))
	return st, &chaseSNR{Median: medianInt(snrs), Best: best}, ev
}

// ---------------------------------------------------------------------------
// The whole calculation, without clock, hub and caches
// ---------------------------------------------------------------------------

// chaseSpot is one placed DX station on one band.
type chaseSpot struct {
	call, band string
	place      chasePlace
	distKm     float64 // from the centre of the home area
}

// chaseInput is what one evaluation reads. The handler fills it from the live
// server, TestChaseReplay from saved reports.
type chaseInput struct {
	chaseScope
	hist              []MQTTMessage
	usual             *chaseUsual // nil: no usual values
	feedLate          bool        // see chaseFeedLate
	cwFloor, ssbFloor int
}

// chaseReading is the result for one spot. conf and info are nil without a
// figure; in holds the inputs of the formula in both cases.
type chaseReading struct {
	in    chaseFigureInput
	conf  *chaseConfidence
	info  *chaseFigureInfo
	heard *chaseHeard
	snr   *chaseSNR
	ev    *chaseEvidence
}

// chaseEvaluate reads the evidence of every spot in one scan and makes the
// figures. late says that the reports are too old for a figure.
func chaseEvaluate(in chaseInput, spots []chaseSpot) (out []chaseReading, late bool) {
	accs := make([]*chaseAcc, len(spots))
	bands := make([]string, len(spots))
	for i, s := range spots {
		accs[i], bands[i] = newChaseAcc(s.place, chaseLimitKm(s.distKm)), s.band
		accs[i].call = s.call
		if in.shown != in.fig {
			accs[i].splitFigure()
		}
	}
	seen := chaseScan(in.hist, accs, bands, in.chaseScope)
	late = in.feedLate || seen.broken(in.now)

	out = make([]chaseReading, len(spots))
	for i, a := range accs {
		r := &out[i]
		var st chaseStrength
		st, r.snr, r.ev = chaseResult(a, in.shown.end, in.shown.end-in.shown.from, in.cwFloor, in.ssbFloor)
		if a.fig != a {
			st, _, _ = chaseResult(a.fig, in.fig.end, in.fig.end-in.fig.from, in.cwFloor, in.ssbFloor)
		}
		if a.fig.heard > 0 {
			r.heard = &chaseHeard{Reports: a.fig.heard, NewestAgeSec: int(max(0, in.fig.end-a.fig.heardT))}
		}
		// The usual counts are stored by the region of the 4-character square.
		reg := string(regionFromLocatorCached(spots[i].place.locator))
		r.in = chaseFigureInput{pathSum: st.pathSum, heard: r.heard != nil, region: reg, band: spots[i].band}
		r.in.usual, r.in.hasUsual = in.usual.count(spots[i].band, reg)
		if late {
			continue
		}
		conf := chaseConfidenceOf(chaseChance(in.home.Centre, r.in), st)
		r.conf, r.info = &conf, chaseFigureInfoOf(r.in, in.home.Centre, spots[i].place.from, spots[i].distKm)
	}
	return out, late
}

func ptrInt(x int) *int { return &x }

// ---------------------------------------------------------------------------
// /api/chase_check
// ---------------------------------------------------------------------------

// chaseInputError is a request the service rejects with 400.
type chaseInputError struct{ msg string }

func (e *chaseInputError) Error() string { return e.msg }

func chaseInputErrorf(format string, a ...any) error {
	return &chaseInputError{msg: fmt.Sprintf(format, a...)}
}

// chaseCheckParams is one validated /api/chase_check request.
type chaseCheckParams struct {
	qth      string
	calls    []chaseReq
	minutes  int
	ssbMinDb *int
	cwMinDb  *int
}

// parseChaseCalls reads the calls parameter: comma-separated entries of
// CALL:band or CALL:band:LOCATOR (the parameter may repeat). The band is
// required, the locator is optional. Empty entries are skipped and duplicates
// dropped; more than chaseMaxCalls entries is an error.
func parseChaseCalls(vals []string) ([]chaseReq, error) {
	var entries []string
	for _, v := range vals {
		for _, e := range strings.Split(v, ",") {
			if e = strings.TrimSpace(e); e != "" {
				entries = append(entries, e)
			}
		}
	}
	if len(entries) == 0 {
		return nil, chaseInputErrorf("calls is required: pass at least one entry CALL:band, for example 3Y0K:20m")
	}
	if len(entries) > chaseMaxCalls {
		return nil, chaseInputErrorf("at most %d calls per request (got %d); split the list", chaseMaxCalls, len(entries))
	}
	reqs := make([]chaseReq, 0, len(entries))
	seen := map[chaseReq]bool{}
	for _, e := range entries {
		parts := strings.Split(e, ":")
		if len(parts) > 3 {
			return nil, chaseInputErrorf("entry %q: use CALL:band or CALL:band:LOCATOR", e)
		}
		r := chaseReq{call: strings.ToUpper(strings.TrimSpace(parts[0]))}
		if r.call == "" {
			return nil, chaseInputErrorf("every entry in calls needs a call")
		}
		if len(parts) < 2 || strings.TrimSpace(parts[1]) == "" {
			return nil, chaseInputErrorf("entry %q needs a band: use CALL:band, for example %s:20m", e, r.call)
		}
		r.band = normBandArg(parts[1])
		if _, ok := mcpBandRank[r.band]; !ok {
			return nil, chaseInputErrorf("unknown band %q for %s; use one of %s", strings.TrimSpace(parts[1]), r.call, strings.Join(propIntelBandOrder, ", "))
		}
		if len(parts) == 3 {
			r.locator = strings.ToUpper(strings.TrimSpace(parts[2]))
			if !maidenhead.IsLocator(r.locator) {
				return nil, chaseInputErrorf("locator %q for %s is not a Maidenhead locator (for example JD15 or JD15ab)", strings.TrimSpace(parts[2]), r.call)
			}
		}
		if !seen[r] {
			seen[r] = true
			reqs = append(reqs, r)
		}
	}
	return reqs, nil
}

// optIntParam reads an optional integer query parameter.
func optIntParam(q map[string][]string, name string) (*int, error) {
	v := ""
	if vs := q[name]; len(vs) > 0 {
		v = strings.TrimSpace(vs[0])
	}
	if v == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return nil, chaseInputErrorf("%s must be a whole number", name)
	}
	return &n, nil
}

func parseChaseCheckParams(r *http.Request) (chaseCheckParams, error) {
	q := r.URL.Query()
	p := chaseCheckParams{qth: strings.ToUpper(strings.TrimSpace(q.Get("qth")))}
	if p.qth == "" {
		return p, chaseInputErrorf("qth is required: the operator's Maidenhead locator (for example JO32) or callsign")
	}
	var err error
	if p.calls, err = parseChaseCalls(q["calls"]); err != nil {
		return p, err
	}
	if m, err := strconv.Atoi(strings.TrimSpace(q.Get("minutes"))); err == nil {
		p.minutes = m
	}
	if p.ssbMinDb, err = optIntParam(q, "ssb_min_db"); err != nil {
		return p, err
	}
	if p.cwMinDb, err = optIntParam(q, "cw_min_db"); err != nil {
		return p, err
	}
	return p, nil
}

// chaseCheckHandler serves GET /api/chase_check.
func chaseCheckHandler(w http.ResponseWriter, r *http.Request) {
	p, err := parseChaseCheckParams(r)
	if err == nil {
		var resp *chaseCheckResponse
		if resp, err = computeChaseCheck(r.Context(), p); err == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			json.NewEncoder(w).Encode(resp)
			return
		}
	}
	var in *chaseInputError
	if errors.As(err, &in) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

// computeChaseCheck answers one validated request.
func computeChaseCheck(_ context.Context, p chaseCheckParams) (*chaseCheckResponse, error) {
	minutes := p.minutes
	if minutes <= 0 {
		minutes = chaseDefaultMinutes
	}
	minutes = min(minutes, chaseMaxMinutes)
	cwFloor, ssbFloor := chaseDefaultCWFloorDb, dxSSBViableMinDb
	if p.cwMinDb != nil {
		cwFloor = *p.cwMinDb
	}
	if p.ssbMinDb != nil {
		ssbFloor = *p.ssbMinDb
	}

	ctyRes := serverCty()
	loc, _, ok := resolveQTHLocator(p.qth, ctyRes)
	if !ok {
		return nil, chaseInputErrorf("qth %q is neither a Maidenhead locator nor a callsign with a known entity", p.qth)
	}
	loc = strings.ToUpper(loc)

	wall := time.Now().Unix()
	end, lag, _ := evalNowFor(wall, minutes)
	home := liveAreaFor(loc[:4], true, wall)
	if home == nil {
		home = explicitLiveArea(loc, 1)
	}
	if home == nil {
		return nil, chaseInputErrorf("qth %q has no usable locator", p.qth)
	}
	homeLat, homeLon := maidenhead.ToLatLng(home.Centre)

	out := chaseCheckResponse{QTH: p.qth, HomeArea: home, GeneratedAt: wall, WindowMinutes: minutes,
		FeedLagSeconds: lag, FloorsDb: chaseFloors{CW: cwFloor, SSB: ssbFloor},
		FigureVersion: chaseFigureVersion, FigureMeaning: chaseFigureMeaning, EstimatedModes: chaseEstimatedModes,
		Stations: make([]chaseStation, len(p.calls))}

	spots := make([]chaseSpot, 0, len(p.calls))
	at := make([]int, 0, len(p.calls)) // station index of each spot
	for i, r := range p.calls {
		out.Stations[i] = chaseStation{Call: r.call, Band: r.band}
		pl, placed := chaseResolveDX(r, ctyRes, wall)
		if !placed {
			out.Stations[i].NoFigureReason = chaseNoFigureUnknown
			continue
		}
		distKm := haversineKm(homeLat, homeLon, pl.lat, pl.lon)
		spots, at = append(spots, chaseSpot{call: r.call, band: r.band, place: pl, distKm: distKm}), append(at, i)
		out.Stations[i].DX = &chaseDX{Locator: pl.locator, From: pl.from, Entity: pl.entity,
			DistanceKm: int(math.Round(distKm)),
			BearingDeg: int(math.Round(bearingDegrees(homeLat, homeLon, pl.lat, pl.lon))) % 360}
	}
	if len(spots) == 0 {
		return &out, nil
	}

	in := chaseInput{
		chaseScope: chaseScope{home: home, now: wall,
			shown: chaseWindow{from: end - int64(minutes)*60, end: end}, fig: chaseFigureWindow(wall)},
		usual: chaseUsualFor(home, wall), cwFloor: cwFloor, ssbFloor: ssbFloor,
	}
	in.feedLate = chaseFeedLate(wall, in.fig)
	// One zero-copy view of the live history over both windows, scanned once
	// for every entry.
	from := min(in.shown.from, in.fig.from)
	hist, release := snapshotHubHistoryWindow(from+int64(chaseMaxMinutes)*60, chaseMaxMinutes)
	in.hist = hist
	readings, late := chaseEvaluate(in, spots)
	release()

	for i, r := range readings {
		st := &out.Stations[at[i]]
		st.ConfidencePct, st.SNRDb, st.Evidence, st.HeardNear, st.Figure = r.conf, r.snr, r.ev, r.heard, r.info
		if late {
			st.NoFigureReason = chaseNoFigureFeedLate
		}
	}
	return &out, nil
}

// chaseSummary is the one-sentence form of the answer for the MCP tool.
func chaseSummary(r *chaseCheckResponse) string {
	var parts []string
	for _, s := range r.Stations {
		if s.DX == nil {
			parts = append(parts, s.Call+" "+s.Band+": unknown station, no position")
			continue
		}
		figure := "no figure because the report feed is late or incomplete"
		if c := s.ConfidencePct; c != nil {
			figure = fmt.Sprintf("FT8 %d%%, CW %d%%, SSB %d%%", c.FT8, c.CW, c.SSB)
		}
		var words []string
		if ev := s.Evidence; ev.Paths == 0 {
			words = append(words, fmt.Sprintf("no path evidence within %d km (%d stations near it were active)", ev.RadiusKm, ev.StationsNearDX), figure)
		} else {
			thin := ""
			if ev.Thin {
				thin = ", thin evidence"
			}
			words = append(words, fmt.Sprintf("%s (median %d dB, %d paths, nearest %d km, radius %d km%s)", figure, s.SNRDb.Median, ev.Paths, *ev.NearestKm, ev.RadiusKm, thin))
		}
		if h := s.HeardNear; h != nil {
			words = append(words, fmt.Sprintf("heard near you %d min ago", h.NewestAgeSec/60))
		}
		if f := s.Figure; f != nil && !f.Confirmed {
			words = append(words, "not confirmed ("+strings.Join(f.NotConfirmed, ", ")+")")
		}
		parts = append(parts, s.Call+" "+s.Band+": "+strings.Join(words, ", "))
	}
	return fmt.Sprintf("%d stations from %s, last %d min; %s.", len(r.Stations), r.QTH, r.WindowMinutes, strings.Join(parts, "; ")) + feedNote(r.FeedLagSeconds)
}
