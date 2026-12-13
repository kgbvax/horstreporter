package main

// chase_check.go — GET /api/chase_check: for each DX station of a cluster spot
// (one call on one band), is there evidence that the general area of the DX is
// reachable from the operator's general area now, and with what SNR?
//
// The answer rests on live PSKReporter FT8/FT4 reports only: every report on
// the band with one end in the operator's live area and the other end within
// chaseReachKm of the DX. A remote DX (a DXpedition) has few stations around
// it, so the reports are weighted by the distance of their far end from the DX
// and by age, and the answer says how much evidence there was. Reports of the
// DX station itself play no role. The MCP tool chase_check
// (mcp_tools_chase.go) wraps this handler.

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

	// chaseReachKm is how far from the DX a report's far end can lie and
	// still count as evidence for the DX's area.
	chaseReachKm = 2500.0
	// chaseFullWeightKm is the distance up to which a far end weighs 1; the
	// weight halves for each further chaseHalfKm.
	chaseFullWeightKm = 300.0
	chaseHalfKm       = 500.0
	// chaseOldestAgeWeight is the weight of a report at the start of the
	// window (a report from now weighs 1, the weight falls in a line).
	chaseOldestAgeWeight = 0.5
	// chaseStrengthScale: evidence strength is 1-exp(-E/scale), with E the
	// summed path weights (one near path 39 %, three 78 %, six 95 %).
	chaseStrengthScale = 2.0
	// chaseMaxDySquares is the largest latitude difference in squares
	// (1 degree, 111 km) at which a square can lie within chaseReachKm.
	chaseMaxDySquares = 24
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
}

type chaseStation struct {
	Call          string           `json:"call"`
	Band          string           `json:"band"`
	DX            *chaseDX         `json:"dx"`
	ConfidencePct *chaseConfidence `json:"confidence_pct"`
	SNRDb         *chaseSNR        `json:"snr_db"`
	Evidence      *chaseEvidence   `json:"evidence"`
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
	Stations       []chaseStation `json:"stations"`
}

// ---------------------------------------------------------------------------
// Confidence (pure)
// ---------------------------------------------------------------------------

// chaseSample is one path as the confidence sees it: its weight (distance of
// the far end from the DX times age) and the best SNR of its reports.
type chaseSample struct {
	weight float64
	snr    int
}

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

// chaseConfidenceOf turns the paths into a percent per mode: the evidence
// strength 1-exp(-E/scale) times the weighted share of paths whose best SNR
// reaches the mode floor. An FT8/FT4 decode is the proof for FT8, so its
// share is 1. No paths give 0 everywhere.
func chaseConfidenceOf(paths []chaseSample, cwFloor, ssbFloor int) chaseConfidence {
	var e, cw, ssb float64
	for _, p := range paths {
		e += p.weight
		if p.snr >= cwFloor {
			cw += p.weight
		}
		if p.snr >= ssbFloor {
			ssb += p.weight
		}
	}
	if e <= 0 {
		return chaseConfidence{}
	}
	strength := 1 - math.Exp(-e/chaseStrengthScale)
	pct := func(share float64) int { return int(math.Round(100 * strength * share)) }
	return chaseConfidence{FT8: pct(1), CW: pct(cw / e), SSB: pct(ssb / e)}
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
	km      float64
	bestSNR int
	newestT int64
	reports int
}

// chaseAcc collects the evidence of one entry.
type chaseAcc struct {
	dxLat, dxLon float64
	dxY          int
	// dist caches the distance from the DX to a square centre by square
	// index (x*180+y).
	dist   map[int]float64
	paths  map[chaseCellKey]*chasePathAcc
	near   map[string]struct{}
	dxToUs int
	usToDX int
}

func newChaseAcc(p chasePlace) *chaseAcc {
	return &chaseAcc{dxLat: p.lat, dxLon: p.lon, dxY: int(p.lat + 90),
		dist: map[int]float64{}, paths: map[chaseCellKey]*chasePathAcc{}, near: map[string]struct{}{}}
}

// reach is the distance from the DX to the centre of square (x, y) and
// whether it lies within chaseReachKm.
func (a *chaseAcc) reach(x, y int) (float64, bool) {
	if d := y - a.dxY; d > chaseMaxDySquares || d < -chaseMaxDySquares {
		return 0, false
	}
	key := x*180 + y
	km, ok := a.dist[key]
	if !ok {
		km = haversineKm(a.dxLat, a.dxLon, float64(y)-90+0.5, float64(x)*2-180+1)
		a.dist[key] = km
	}
	return km, km <= chaseReachKm
}

// chaseScan walks hist once and adds every PSKReporter report on a wanted
// band to the entries of that band. home is the operator's area. Reports
// older than cutoff or newer than end are skipped. The per-message work
// allocates only when a path (square pair) or a station is new.
func chaseScan(hist []MQTTMessage, accs []*chaseAcc, bands []string, home *liveArea, cutoff, end int64) {
	byBand := map[string][]int{}
	for i, a := range accs {
		if a != nil {
			byBand[bands[i]] = append(byBand[bands[i]], i)
		}
	}
	for i := range hist {
		m := &hist[i]
		if m.T < cutoff || m.T > end {
			continue
		}
		if sourceTypeForMessage(*m) != "mqtt" {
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
		for _, ai := range idxs {
			a := accs[ai]
			var kmS, kmR float64
			var nearS, nearR bool
			if sok {
				kmS, nearS = a.reach(sx, sy)
			}
			if rok {
				kmR, nearR = a.reach(rx, ry)
			}
			if nearS && m.SC != "" {
				a.near[m.SC] = struct{}{}
			}
			if nearR && m.RC != "" {
				a.near[m.RC] = struct{}{}
			}
			var km float64
			var k chaseCellKey
			switch {
			case homeS && nearR:
				km, k = kmR, chaseCellKey{sx*180 + sy, rx*180 + ry}
				a.usToDX++
			case homeR && nearS:
				km, k = kmS, chaseCellKey{rx*180 + ry, sx*180 + sy}
				a.dxToUs++
			default:
				continue
			}
			p := a.paths[k]
			if p == nil {
				p = &chasePathAcc{km: km, bestSNR: m.RP}
				a.paths[k] = p
			}
			p.reports++
			p.bestSNR = max(p.bestSNR, m.RP)
			p.newestT = max(p.newestT, m.T)
		}
	}
}

// chaseResult turns one accumulator into the station's answer blocks.
func chaseResult(a *chaseAcc, end int64, windowSec int64, cwFloor, ssbFloor int) (*chaseConfidence, *chaseSNR, *chaseEvidence) {
	ev := &chaseEvidence{Paths: len(a.paths), DXToUs: a.dxToUs, UsToDX: a.usToDX, StationsNearDX: len(a.near)}
	if len(a.paths) == 0 {
		return &chaseConfidence{}, nil, ev
	}
	samples := make([]chaseSample, 0, len(a.paths))
	snrs := make([]int, 0, len(a.paths))
	kms := make([]int, 0, len(a.paths))
	var newest int64
	best := math.MinInt
	for _, p := range a.paths {
		age := max(0, end-p.newestT)
		samples = append(samples, chaseSample{weight: chaseDistWeight(p.km) * chaseAgeWeight(age, windowSec), snr: p.bestSNR})
		snrs = append(snrs, p.bestSNR)
		kms = append(kms, int(math.Round(p.km)))
		ev.Reports += p.reports
		newest = max(newest, p.newestT)
		best = max(best, p.bestSNR)
	}
	sort.Ints(kms)
	ev.NearestKm = ptrInt(kms[0])
	ev.MedianKm = ptrInt(medianInt(kms))
	ev.NewestAgeSec = ptrInt(int(max(0, end-newest)))
	conf := chaseConfidenceOf(samples, cwFloor, ssbFloor)
	return &conf, &chaseSNR{Median: medianInt(snrs), Best: best}, ev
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
		Stations: make([]chaseStation, len(p.calls))}

	places := make([]chasePlace, len(p.calls))
	accs := make([]*chaseAcc, len(p.calls))
	bands := make([]string, len(p.calls))
	for i, r := range p.calls {
		out.Stations[i] = chaseStation{Call: r.call, Band: r.band}
		bands[i] = r.band
		pl, placed := chaseResolveDX(r, ctyRes, wall)
		if !placed {
			continue
		}
		places[i] = pl
		accs[i] = newChaseAcc(pl)
		out.Stations[i].DX = &chaseDX{Locator: pl.locator, From: pl.from, Entity: pl.entity,
			DistanceKm: int(math.Round(haversineKm(homeLat, homeLon, pl.lat, pl.lon))),
			BearingDeg: int(math.Round(bearingDegrees(homeLat, homeLon, pl.lat, pl.lon))) % 360}
	}

	// One zero-copy view of the live history, scanned once for every entry.
	windowSec := int64(minutes) * 60
	hist, release := snapshotHubHistoryWindow(end, minutes)
	chaseScan(hist, accs, bands, home, end-windowSec, end)
	release()

	for i, a := range accs {
		if a == nil {
			continue
		}
		st := &out.Stations[i]
		st.ConfidencePct, st.SNRDb, st.Evidence = chaseResult(a, end, windowSec, cwFloor, ssbFloor)
	}
	return &out, nil
}

// chaseSummary is the one-sentence form of the answer for the MCP tool.
func chaseSummary(r *chaseCheckResponse) string {
	var parts []string
	for _, s := range r.Stations {
		label := s.Call + " " + s.Band
		switch {
		case s.DX == nil:
			parts = append(parts, label+": unknown station, no position")
		case s.Evidence.Paths == 0:
			parts = append(parts, fmt.Sprintf("%s: no path evidence (%d stations near it were active)", label, s.Evidence.StationsNearDX))
		default:
			parts = append(parts, fmt.Sprintf("%s: FT8 %d%%, CW %d%%, SSB %d%% (median %d dB, %d paths, nearest %d km)",
				label, s.ConfidencePct.FT8, s.ConfidencePct.CW, s.ConfidencePct.SSB, s.SNRDb.Median, s.Evidence.Paths, *s.Evidence.NearestKm))
		}
	}
	return fmt.Sprintf("%d stations from %s, last %d min; %s.", len(r.Stations), r.QTH, r.WindowMinutes, strings.Join(parts, "; ")) + feedNote(r.FeedLagSeconds)
}
