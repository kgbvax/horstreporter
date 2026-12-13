package main

// chase_check.go — GET /api/chase_check: "can I work these stations now, and
// in which mode?" for a list of callsigns in one call. The MCP tool
// chase_check (mcp_tools_chase.go) wraps this handler. It joins, per
// station, the live activity in the hub history (what who_heard gives), the
// DXCC entity and far-end region (cty.dat, or the station's own locator), and
// the path verdict from the operator's area for that band and region (the
// path_conditions rows, computed once per request).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"horstreporter/internal/cty"
	"horstreporter/internal/maidenhead"
	"horstreporter/internal/region"
)

const (
	chaseMaxCalls       = 50
	chaseDefaultMinutes = 30
	chaseMaxMinutes     = 60
	// mcpChaseNearRadius is the smallest near-area radius in grid squares:
	// receivers in the 3x3 block around the operator's square count as near.
	chaseNearRadius = 1
)

// mcpChasePhoneNote is the answer's standing caveat about phone stations.
const chasePhoneNote = "Phone (SSB) stations never appear in these feeds: PSKReporter carries FT8/FT4 and other digital modes, RBN CW/RTTY, WSPR beacons. " +
	"So 'not heard' together with an SSB-open path means: tune for it, not: off the air. " +
	"The ssb/cw path flags come from FT8/FT4 report SNR from your area to that region (see mode_rule); they are an estimate, not a QSO."

const (
	chaseStatusHeard       = "heard"
	chaseStatusTuneForIt   = "tune_for_it"
	chaseStatusDigitalOnly = "digital_only"
	chaseStatusNoPath      = "no_path"
	chaseStatusUnknown     = "unknown"
)

type chaseBand struct {
	Band          string   `json:"band"`
	Modes         []string `json:"modes"`
	Reports       int      `json:"reports"`
	Receivers     int      `json:"receivers"`
	NearReceivers int      `json:"near_receivers"`
	BestSNR       int      `json:"best_snr"`
	BestNearSNR   *int     `json:"best_near_snr,omitempty"`
	BestNearMode  string   `json:"best_near_mode,omitempty"`
	LastAgeSec    int64    `json:"last_age_s"`
}

type chaseHeard struct {
	Reports       int         `json:"reports"`
	Receivers     int         `json:"receivers"`
	NearReceivers int         `json:"near_receivers"`
	BestNearSNR   *int        `json:"best_near_snr,omitempty"`
	BestNearMode  string      `json:"best_near_mode,omitempty"`
	LastAgeSec    int64       `json:"last_age_s"`
	Bands         []chaseBand `json:"bands"`
}

type chaseStation struct {
	Call       string      `json:"call"`
	Band       string      `json:"band,omitempty"`
	Status     string      `json:"status"`
	Verdict    string      `json:"verdict"`
	Entity     string      `json:"entity,omitempty"`
	Prefix     string      `json:"prefix,omitempty"`
	Continent  string      `json:"continent,omitempty"`
	Region     string      `json:"region,omitempty"`
	RegionFrom string      `json:"region_from,omitempty"`
	Locator    string      `json:"locator,omitempty"`
	Heard      *chaseHeard `json:"heard,omitempty"`
	Paths      []pathRow   `json:"paths,omitempty"`
}

type chaseCheckResponse struct {
	Summary  string         `json:"summary"`
	Context  answerContext  `json:"context"`
	NearArea string         `json:"near_area,omitempty"`
	Note     string         `json:"note"`
	ModeRule string         `json:"mode_rule"`
	Stations []chaseStation `json:"stations"`
}

// ---------------------------------------------------------------------------
// One scan of the live history for every call
// ---------------------------------------------------------------------------

type chaseReq struct {
	call, band string
}

type chaseBandAcc struct {
	reports      int
	receivers    map[string]struct{}
	near         map[string]struct{}
	modes        map[string]struct{}
	bestSNR      int
	hasNear      bool
	bestNearSNR  int
	bestNearMode string
	lastT        int64
}

type chaseAcc struct {
	reports int
	loc     string
	locT    int64
	bands   map[string]*chaseBandAcc
}

// chaseScan walks hist once and aggregates the reports of every requested
// call, keyed like reqs. RBN and WSPR store the reporting station first, so
// their sender is RC and their receiver SC (as in whoHeardScan). near (may
// be nil) decides which receivers count as near the operator.
func chaseScan(hist []MQTTMessage, reqs []chaseReq, near *liveArea, cutoff, now int64) []chaseAcc {
	accs := make([]chaseAcc, len(reqs))
	byCall := make(map[string][]int, len(reqs))
	for i, r := range reqs {
		byCall[r.call] = append(byCall[r.call], i)
	}
	for i := range hist {
		m := &hist[i]
		if m.T < cutoff || m.T > now {
			continue
		}
		src := sourceTypeForMessage(*m)
		snd, rcv, sl, rl := m.SC, m.RC, m.SL, m.RL
		if isReporterFirstSource(src) {
			snd, rcv, sl, rl = m.RC, m.SC, m.RL, m.SL
		}
		// ToUpper does not allocate for an already upper-case call.
		idxs, ok := byCall[strings.ToUpper(strings.TrimSpace(snd))]
		if !ok {
			continue
		}
		b := normalizeBand(m.B)
		for _, ri := range idxs {
			if reqs[ri].band != "" && reqs[ri].band != b {
				continue
			}
			a := &accs[ri]
			a.reports++
			if l := strings.TrimSpace(sl); l != "" && m.T >= a.locT {
				a.loc, a.locT = l, m.T
			}
			if a.bands == nil {
				a.bands = map[string]*chaseBandAcc{}
			}
			ba := a.bands[b]
			if ba == nil {
				ba = &chaseBandAcc{receivers: map[string]struct{}{}, near: map[string]struct{}{}, modes: map[string]struct{}{}, bestSNR: m.RP}
				a.bands[b] = ba
			}
			ba.reports++
			ba.bestSNR = max(ba.bestSNR, m.RP)
			ba.lastT = max(ba.lastT, m.T)
			mode := strings.ToUpper(strings.TrimSpace(m.MD))
			if mode != "" {
				ba.modes[mode] = struct{}{}
			}
			rc := strings.ToUpper(strings.TrimSpace(rcv))
			if rc == "" {
				rc = "?"
			}
			ba.receivers[rc] = struct{}{}
			if near != nil && near.contains(rl) {
				ba.near[rc] = struct{}{}
				if !ba.hasNear || m.RP > ba.bestNearSNR {
					ba.hasNear, ba.bestNearSNR, ba.bestNearMode = true, m.RP, mode
				}
			}
		}
	}
	return accs
}

// heardFrom turns one accumulator into the answer's activity block (nil when
// the station was not reported).
func (a *chaseAcc) heardFrom(now int64) *chaseHeard {
	if a.reports == 0 {
		return nil
	}
	h := &chaseHeard{Reports: a.reports, Bands: make([]chaseBand, 0, len(a.bands))}
	receivers, near := map[string]struct{}{}, map[string]struct{}{}
	var lastT int64
	for b, ba := range a.bands {
		row := chaseBand{Band: b, Reports: ba.reports, Receivers: len(ba.receivers), NearReceivers: len(ba.near),
			BestSNR: ba.bestSNR, LastAgeSec: max(0, now-ba.lastT), Modes: make([]string, 0, len(ba.modes))}
		for md := range ba.modes {
			row.Modes = append(row.Modes, md)
		}
		sort.Strings(row.Modes)
		if ba.hasNear {
			row.BestNearSNR, row.BestNearMode = ptrInt(ba.bestNearSNR), ba.bestNearMode
			if h.BestNearSNR == nil || ba.bestNearSNR > *h.BestNearSNR {
				h.BestNearSNR, h.BestNearMode = ptrInt(ba.bestNearSNR), ba.bestNearMode
			}
		}
		for rc := range ba.receivers {
			receivers[rc] = struct{}{}
		}
		for rc := range ba.near {
			near[rc] = struct{}{}
		}
		lastT = max(lastT, ba.lastT)
		h.Bands = append(h.Bands, row)
	}
	h.Receivers, h.NearReceivers, h.LastAgeSec = len(receivers), len(near), max(0, now-lastT)
	sort.Slice(h.Bands, func(i, j int) bool { return bandRank(h.Bands[i].Band) < bandRank(h.Bands[j].Band) })
	return h
}

func ptrInt(x int) *int { return &x }

// ---------------------------------------------------------------------------
// Entity, region and near area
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

// chaseNearArea is the block of squares whose receivers count as "near you":
// the live area the path answer used, at least the 3x3 block around its
// centre square; without one, the 3x3 block around the qth's square (a
// callsign qth is placed by its cty.dat entity centroid).
func chaseNearArea(a *liveArea, qth string, ctyRes *cty.Resolver) *liveArea {
	if a != nil {
		if x, y, ok := maidenhead.SquareXY(a.Centre); ok {
			return &liveArea{Centre: a.Centre, BaseRadius: a.BaseRadius, Radius: max(a.Radius, chaseNearRadius), Widened: a.Widened, x: x, y: y}
		}
	}
	if loc, _, ok := resolveQTHLocator(qth, ctyRes); ok {
		return explicitLiveArea(strings.ToUpper(loc), chaseNearRadius)
	}
	return nil
}

// chaseRegion places the station: by its own reported locator (the same
// locator-to-region rule prop_intel/v2 applies to a path's far end), else by
// its cty.dat entity centroid.
func chaseRegion(loc string, ent cty.Entity, entOK bool) (reg, from string) {
	if loc != "" {
		if r := regionFromLocatorCached(strings.ToUpper(loc)); r != region.Unknown {
			return string(r), "locator"
		}
	}
	if entOK && (ent.Lat != 0 || ent.Lon != 0) {
		if r := region.FromLatLng(ent.Lat, ent.Lon); r != region.Unknown {
			return string(r), "dxcc"
		}
	}
	return "", ""
}

// ---------------------------------------------------------------------------
// Verdicts
// ---------------------------------------------------------------------------

// chasePathSSB applies the band plan on top of the path flag: 30m carries no
// phone (as rank_bands), so its ssb flag never suggests SSB.
func chasePathSSB(r *pathRow) bool {
	_, excluded := modeExcludedBands["ssb"][r.Band]
	return r.SSB && !excluded
}

// chasePathText is one path's mode verdict in words.
func chasePathText(r *pathRow) string {
	ssb := chasePathSSB(r)
	switch {
	case ssb && r.CW:
		return "SSB and CW open"
	case ssb:
		return "SSB open"
	case r.CW && r.SSB:
		return "CW open (no SSB on " + r.Band + ")"
	case r.CW:
		return "CW open, too weak for SSB"
	case r.Open:
		return "open for FT8/FT4 only"
	case r.Silent:
		return "usually open, silent now"
	}
	return "not open"
}

func joinBands(rows []pathRow, keep func(*pathRow) bool) []string {
	var out []string
	for i := range rows {
		if keep(&rows[i]) {
			out = append(out, rows[i].Band)
		}
	}
	return out
}

func fmtAge(sec int64) string {
	if sec < 90 {
		return fmt.Sprintf("%d s ago", sec)
	}
	return fmt.Sprintf("%d min ago", (sec+30)/60)
}

// chaseVerdict sets Status and Verdict from the station's activity and paths.
func chaseVerdict(st *chaseStation, minutes int) {
	where := ""
	if st.Band != "" {
		where = " on " + st.Band
	}
	if h := st.Heard; h != nil {
		st.Status = chaseStatusHeard
		parts := make([]string, 0, len(h.Bands))
		for _, b := range h.Bands {
			parts = append(parts, b.Band+" "+strings.Join(b.Modes, "/"))
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "Heard on %s, last report %s, by %d receivers", strings.Join(parts, ", "), fmtAge(h.LastAgeSec), h.Receivers)
		if h.NearReceivers > 0 && h.BestNearSNR != nil {
			fmt.Fprintf(&sb, " (%d near you, best %d dB %s)", h.NearReceivers, *h.BestNearSNR, h.BestNearMode)
		} else {
			sb.WriteString(" (none near you)")
		}
		sb.WriteString(".")
		if st.Region == "" {
			sb.WriteString(" Region unknown, so no path verdict.")
		} else {
			paths := make([]string, 0, len(h.Bands))
			byBand := map[string]*pathRow{}
			for i := range st.Paths {
				byBand[st.Paths[i].Band] = &st.Paths[i]
			}
			for _, b := range h.Bands {
				if r := byBand[b.Band]; r != nil {
					paths = append(paths, b.Band+" "+chasePathText(r))
				} else {
					paths = append(paths, b.Band+" no reports from your area")
				}
			}
			fmt.Fprintf(&sb, " Path from here to %s: %s.", st.Region, strings.Join(paths, "; "))
		}
		st.Verdict = sb.String()
		return
	}
	notHeard := fmt.Sprintf("Not in the feeds%s for %d min.", where, minutes)
	if st.Region == "" {
		st.Status = chaseStatusUnknown
		st.Verdict = notHeard + " Unknown prefix (no cty.dat entity) and no locator, so no region and no path verdict."
		return
	}
	ssb := joinBands(st.Paths, chasePathSSB)
	cw := joinBands(st.Paths, func(r *pathRow) bool { return r.CW })
	open := joinBands(st.Paths, func(r *pathRow) bool { return r.Open })
	switch {
	case len(ssb) > 0 || len(cw) > 0:
		st.Status = chaseStatusTuneForIt
		var parts []string
		if len(ssb) > 0 {
			parts = append(parts, "SSB-open on "+strings.Join(ssb, ", "))
		}
		if len(cw) > 0 {
			parts = append(parts, "CW-open on "+strings.Join(cw, ", "))
		}
		st.Verdict = fmt.Sprintf("%s Path from here to %s: %s. Phone stations never reach the feeds, so tune for it.", notHeard, st.Region, strings.Join(parts, "; "))
	case len(open) > 0:
		st.Status = chaseStatusDigitalOnly
		st.Verdict = fmt.Sprintf("%s Path from here to %s open for FT8/FT4 only on %s: too weak for SSB or CW.", notHeard, st.Region, strings.Join(open, ", "))
	default:
		st.Status = chaseStatusNoPath
		st.Verdict = fmt.Sprintf("%s No path from here to %s%s is open now.", notHeard, st.Region, where)
	}
}

func chaseSummary(qth string, minutes int, sts []chaseStation, lag int64) string {
	groups := map[string][]string{}
	for _, s := range sts {
		label := s.Call
		if s.Status == chaseStatusHeard && s.Heard != nil {
			bands := make([]string, 0, len(s.Heard.Bands))
			for _, b := range s.Heard.Bands {
				bands = append(bands, b.Band)
			}
			label += " " + strings.Join(bands, "/")
		}
		groups[s.Status] = append(groups[s.Status], label)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d stations from %s, last %d min", len(sts), qth, minutes)
	for _, g := range []struct{ status, text string }{
		{chaseStatusHeard, "heard"},
		{chaseStatusTuneForIt, "not heard but path SSB/CW-open (tune for it)"},
		{chaseStatusDigitalOnly, "not heard, path open for FT8/FT4 only"},
		{chaseStatusNoPath, "not heard, no open path"},
		{chaseStatusUnknown, "unknown prefix"},
	} {
		if l := groups[g.status]; len(l) > 0 {
			fmt.Fprintf(&sb, "; %s: %s", g.text, strings.Join(l, ", "))
		}
	}
	return sb.String() + "." + feedNote(lag)
}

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

// parseChaseCalls reads the calls parameter: comma-separated entries of CALL
// or CALL:band (the parameter may repeat). Empty entries are skipped and
// duplicates dropped; more than chaseMaxCalls entries is an error.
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
		return nil, chaseInputErrorf("calls is required: pass at least one callsign")
	}
	if len(entries) > chaseMaxCalls {
		return nil, chaseInputErrorf("at most %d calls per request (got %d); split the list", chaseMaxCalls, len(entries))
	}
	reqs := make([]chaseReq, 0, len(entries))
	seen := map[chaseReq]bool{}
	for _, e := range entries {
		call, band, _ := strings.Cut(e, ":")
		r := chaseReq{call: strings.ToUpper(strings.TrimSpace(call)), band: normBandArg(band)}
		if r.call == "" {
			return nil, chaseInputErrorf("every entry in calls needs a call")
		}
		if r.band != "" {
			if _, ok := mcpBandRank[r.band]; !ok {
				return nil, chaseInputErrorf("unknown band %q for %s; use one of %s", strings.TrimSpace(band), r.call, strings.Join(propIntelBandOrder, ", "))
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
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	resp, err := computeChaseCheck(r.Context(), p)
	if err != nil {
		var apiErr *mcpAPIError
		if errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 {
			http.Error(w, apiErr.Body, apiErr.Status)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	json.NewEncoder(w).Encode(resp)
}

// computeChaseCheck answers one validated request.
func computeChaseCheck(ctx context.Context, p chaseCheckParams) (*chaseCheckResponse, error) {
	qth, reqs := p.qth, p.calls
	minutes := p.minutes
	if minutes <= 0 {
		minutes = chaseDefaultMinutes
	}
	minutes = min(minutes, chaseMaxMinutes)

	// path_conditions once for the whole list, indexed by band and region.
	resp, err := fetchPropFromHere(ctx, qth, propV2Opts{minutes: minutes, silent: true, ssbMinDb: p.ssbMinDb, cwMinDb: p.cwMinDb})
	if err != nil {
		return nil, err
	}
	rows := filterPathRows(resp, "", "")
	byRegion := map[string][]pathRow{}
	for _, r := range rows {
		byRegion[r.Region] = append(byRegion[r.Region], r)
	}

	ctyRes := serverCty()
	near := chaseNearArea(resp.Area, qth, ctyRes)

	// One zero-copy view of the live history, scanned once for every call.
	now := time.Now().Unix()
	hist, release := snapshotHubHistoryWindow(now, minutes)
	accs := chaseScan(hist, reqs, near, now-int64(minutes)*60, now)
	release()

	out := chaseCheckResponse{
		Context: answerContext{QTH: resp.QTH, GeneratedAt: resp.Now, WindowMinutes: minutes,
			FeedLagSeconds: resp.FeedLagSeconds, Area: resp.Area},
		Note:     chasePhoneNote,
		ModeRule: pathModeRule(),
		Stations: make([]chaseStation, 0, len(reqs)),
	}
	if near != nil {
		out.NearArea = fmt.Sprintf("%s +%d squares", near.Centre, near.Radius)
	}
	for i, r := range reqs {
		st := chaseStation{Call: r.call, Band: r.band, Heard: accs[i].heardFrom(now), Locator: accs[i].loc}
		ent, _, entOK := ctyRes.Resolve(r.call)
		if entOK {
			st.Entity, st.Prefix, st.Continent = ent.Name, ent.PrimaryPrefix, ent.Continent
		}
		st.Region, st.RegionFrom = chaseRegion(st.Locator, ent, entOK)
		if st.Region != "" {
			st.Paths = chasePaths(byRegion[st.Region], r.band, st.Heard)
		}
		chaseVerdict(&st, minutes)
		out.Stations = append(out.Stations, st)
	}
	out.Summary = chaseSummary(resp.QTH, minutes, out.Stations, resp.FeedLagSeconds)
	return &out, nil
}

// chasePaths picks the station's path rows from its region's rows: the
// requested band; else the bands it was heard on; else every band where the
// path is open in some mode.
func chasePaths(rows []pathRow, band string, h *chaseHeard) []pathRow {
	keep := func(r *pathRow) bool { return r.Open || r.SSB || r.CW }
	switch {
	case band != "":
		keep = func(r *pathRow) bool { return r.Band == band }
	case h != nil:
		heard := map[string]bool{}
		for _, b := range h.Bands {
			heard[b.Band] = true
		}
		keep = func(r *pathRow) bool { return heard[r.Band] }
	}
	var out []pathRow
	for i := range rows {
		if keep(&rows[i]) {
			out = append(out, rows[i])
		}
	}
	return out
}
