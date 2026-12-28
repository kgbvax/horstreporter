package main

// mcp_tools_normal.go — MCP tool group A: conditions relative to the own
// normal (band_conditions, path_conditions, whats_unusual,
// today_vs_typical) and relative to earlier today and the season
// (band_timeline, seasonal_pattern).

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---------------------------------------------------------------------------
// Shared fetchers
// ---------------------------------------------------------------------------

// answerContext is the envelope every conditions answer carries.
type answerContext struct {
	QTH            string    `json:"qth"`
	GeneratedAt    int64     `json:"generated_at"`
	WindowMinutes  int       `json:"window_minutes,omitempty"`
	FeedLagSeconds int64     `json:"feed_lag_seconds"`
	Area           *liveArea `json:"area,omitempty"`
}

func mcpRings(r string) string {
	r = strings.ToLower(strings.TrimSpace(r))
	if r == "" {
		return "auto"
	}
	return r
}

func fetchDXConditions(ctx context.Context, qth string, minutes int, rings string, cwMinDb *int) (*dxConditionsResponse, error) {
	q := url.Values{"qth": {qth}, "rings": {mcpRings(rings)}}
	if minutes > 0 {
		q.Set("minutes", strconv.Itoa(minutes))
	}
	if cwMinDb != nil {
		q.Set("cw_min_db", strconv.Itoa(*cwMinDb))
	}
	return callAPI[dxConditionsResponse](ctx, dxConditionsHandler, "/api/dx_conditions", q)
}

type propV2Opts struct {
	minutes   int
	sources   string
	silent    bool
	normalDay bool
	trend     bool
	ssbMinDb  *int
	cwMinDb   *int
}

// fetchPropFromHere reads /api/prop_intel/v2 in the from-here view.
func fetchPropFromHere(ctx context.Context, qth string, o propV2Opts) (*propIntelV2Response, error) {
	q := url.Values{"qth": {qth}, "from_here": {"true"}, "rings": {"auto"}}
	src := strings.TrimSpace(o.sources)
	if src == "" {
		src = "pskr"
	}
	q.Set("sources", src)
	if o.minutes > 0 {
		q.Set("minutes", strconv.Itoa(o.minutes))
	}
	if o.silent {
		q.Set("silent", "1")
	}
	if o.normalDay {
		q.Set("normal_day", "1")
	}
	if o.trend {
		q.Set("trend", "1")
	}
	if o.ssbMinDb != nil {
		q.Set("ssb_min_db", strconv.Itoa(*o.ssbMinDb))
	}
	if o.cwMinDb != nil {
		q.Set("cw_min_db", strconv.Itoa(*o.cwMinDb))
	}
	return callAPI[propIntelV2Response](ctx, propIntelV2Handler, "/api/prop_intel/v2", q)
}

var (
	mcpBandRank   = map[string]int{}
	mcpRegionRank = map[string]int{}
)

func init() {
	for i, b := range propIntelBandOrder {
		mcpBandRank[b] = i
	}
	for i, r := range dxPulseAllRegions {
		mcpRegionRank[string(r)] = i
	}
}

func bandRank(b string) int {
	if i, ok := mcpBandRank[b]; ok {
		return i
	}
	return len(mcpBandRank)
}

func regionRank(r string) int {
	if i, ok := mcpRegionRank[r]; ok {
		return i
	}
	return len(mcpRegionRank)
}

func normBandArg(b string) string { return strings.ToLower(strings.TrimSpace(b)) }
func normRegionArg(r string) string {
	return strings.ToUpper(strings.TrimSpace(r))
}

// cellLive is the from-here live count comparable with expected: the
// PSKReporter spots behind expected when present, else the cell count.
func cellLive(c *propIntelV2Cell) int {
	if c.ExpectedSpots != nil {
		return *c.ExpectedSpots
	}
	return c.SpotCount
}

// cellVsNormal is live/expected, nil when there is no normal.
func cellVsNormal(c *propIntelV2Cell) *float64 {
	if c.Expected == nil || *c.Expected <= 0 {
		return nil
	}
	return ptrF(r2(float64(cellLive(c)) / *c.Expected))
}

func fmtRatio(x float64) string { return strconv.FormatFloat(r1(x), 'f', -1, 64) + "x" }

func feedNote(lag int64) string {
	if lag < 60 {
		return ""
	}
	return fmt.Sprintf(" PSKReporter feed is %d min late; the window was moved back.", (lag+30)/60)
}

// mcpBandModeRule explains dx_conditions' per-band mode (classifyMode).
func mcpBandModeRule() string {
	return fmt.Sprintf("band mode: a PSKReporter FT8/FT4 report counts as SSB-viable at >= %d dB and CW-viable at >= %d dB (2.5 kHz reference); "+
		"mode is ssb (or cw) when >= %.0f%% of the band's reports in the window are SSB- (or CW-) viable, digital otherwise (>= 3 reports); "+
		"ssb_share / cw_share are those shares", dxSSBViableMinDb, dxCWViableMinDb, dxModeShare*100)
}

// mcpPathModeRule explains prop_intel/v2's per-path open flags, with the
// profile floors (an ssb_min_db / cw_min_db override replaces the pskr/rbn
// floors and is echoed per source in evidence).
func pathModeRule() string {
	parts := make([]string, 0, len(propIntelSourceProfiles))
	f := func(p *float64) string {
		if p == nil {
			return "n/a"
		}
		return strconv.FormatFloat(*p, 'f', -1, 64) + " dB"
	}
	for _, p := range propIntelSourceProfiles {
		if p.HasTXPower {
			parts = append(parts, fmt.Sprintf("%s: best budget SNR (report SNR + 50 dBm - beacon power, i.e. scaled to 100 W) >= SSB %s / CW %s",
				p.PublicName, f(p.SSBFloorDb), f(p.CWFloorDb)))
			continue
		}
		s := fmt.Sprintf("%s: best report SNR >= SSB %s / CW %s", p.PublicName, f(p.SSBFloorDb), f(p.CWFloorDb))
		if p.DigitalFloorDb != nil {
			s += " / digital " + f(p.DigitalFloorDb)
		}
		parts = append(parts, s+" (sender power unknown, so an estimate)")
	}
	return "path open per mode: the strongest report in the window must reach the floor; " + strings.Join(parts, "; ") +
		". A path is ssb/cw-open when any active source says so"
}

// ---------------------------------------------------------------------------
// band_conditions
// ---------------------------------------------------------------------------

type mcpBandConditionsIn struct {
	QTH     string `json:"qth,omitempty" jsonschema:"operator's Maidenhead locator (e.g. JO32) or callsign; defaults to the server default"`
	Minutes int    `json:"minutes,omitempty" jsonschema:"window in minutes, default 20, max 180"`
	Rings   string `json:"rings,omitempty" jsonschema:"area around the qth: auto (default) or 0..30 grid squares"`
}

type mcpBandRow struct {
	Band        string  `json:"band"`
	VsNormal    float64 `json:"vs_normal"`
	Level       string  `json:"level"`
	ReachVs     float64 `json:"reach_vs_normal,omitempty"`
	ReachLevel  string  `json:"reach_level,omitempty"`
	Trend       string  `json:"trend"`
	SpotsPerMin float64 `json:"spots_per_min"`
	P90Km       int     `json:"p90_km"`
	MedianSNR   float64 `json:"median_snr"`
	Direction   string  `json:"direction,omitempty"`
	Regional    int     `json:"regional_spots"`
	Expected    float64 `json:"regional_expected"`
	Status      string  `json:"status"`
	Mode        string  `json:"mode"`
	SSBShare    float64 `json:"ssb_share"`
	CWShare     float64 `json:"cw_share"`
	Advice      string  `json:"advice,omitempty"`
	Widened     bool    `json:"area_widened,omitempty"`
	mcpBandMeaning
}

// mcpBandMeaning says what vs_normal and level compare. It is empty while the
// server has no station_bands: then both compare all reports.
type mcpBandMeaning struct {
	Meaning         string   `json:"meaning,omitempty"`        // per_station | all_reports
	MeaningReason   string   `json:"meaning_reason,omitempty"` // why all_reports: learning | few_stations | incomplete
	StationsNote    string   `json:"stations_note,omitempty"`  // more | fewer stations heard than usual
	PerStation      *float64 `json:"reports_per_station,omitempty"`
	UsualPerStation *float64 `json:"usual_reports_per_station,omitempty"`
	Stations        *int     `json:"stations,omitempty"`
	UsualStations   *int     `json:"usual_stations,omitempty"`
}

func bandMeaningFrom(e *stationBand) mcpBandMeaning {
	if e == nil {
		return mcpBandMeaning{}
	}
	return mcpBandMeaning{Meaning: e.Meaning, MeaningReason: e.Reason, StationsNote: e.Note, PerStation: e.PerStation,
		UsualPerStation: e.UsualPerStation, Stations: e.Stations, UsualStations: e.UsualStations}
}

type mcpBandConditionsOut struct {
	Summary string        `json:"summary"`
	Context answerContext `json:"context"`
	Overall string        `json:"overall"`
	Bands   []mcpBandRow  `json:"bands"`
}

func bandRowsFrom(resp *dxConditionsResponse) []mcpBandRow {
	rows := make([]mcpBandRow, 0, len(resp.Bands))
	listed := map[string]bool{}
	for i := range resp.Bands {
		b := &resp.Bands[i]
		row := mcpBandRow{
			Band: b.Band, VsNormal: r2(b.ActivityRatio), Level: b.ActivityLevel,
			ReachVs: r2(b.ReachRatio), ReachLevel: b.ReachLevel,
			Trend: b.Trend, SpotsPerMin: r2(b.SpotsPerMinute), P90Km: int(math.Round(b.P90DistanceKm)),
			MedianSNR: r1(b.MedianSnr), Direction: b.DominantDirection,
			Regional: b.RegionalSpots, Expected: r1(b.RegionalExpected),
			Status: b.Status, Mode: b.Mode, SSBShare: b.SSBViableShare, CWShare: b.CWViableShare,
			Advice: b.Recommendation, Widened: b.AreaWidened,
		}
		e := stationEntryFor(resp.StationBands, b.Band)
		row.mcpBandMeaning = bandMeaningFrom(e)
		if e != nil && e.Meaning == stationMeaningPerStation {
			row.Level, row.VsNormal = e.Level, 0
			if e.Ratio != nil {
				row.VsNormal = *e.Ratio
			}
		}
		listed[b.Band] = true
		rows = append(rows, row)
	}
	// A weak band often has no live report from the operator's squares.
	for i := range resp.StationBands {
		if e := &resp.StationBands[i]; e.Level == stationLevelWeak && !listed[e.Band] {
			rows = append(rows, mcpBandRow{Band: e.Band, Level: e.Level, mcpBandMeaning: bandMeaningFrom(e)})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return bandRank(rows[i].Band) < bandRank(rows[j].Band) })
	return rows
}

func bandConditionsSummary(qth string, minutes int, rows []mcpBandRow, lag int64) string {
	var above, below, normal, weak, perStation, allReports []string
	for _, r := range rows {
		switch r.Meaning {
		case stationMeaningPerStation:
			perStation = append(perStation, r.Band)
		case stationMeaningAllReports:
			allReports = append(allReports, r.Band+" ("+r.MeaningReason+")")
		}
		switch r.Level {
		case activityLevelAbove:
			above = append(above, r.Band+" "+fmtRatio(r.VsNormal))
		case activityLevelBelow:
			below = append(below, r.Band+" "+fmtRatio(r.VsNormal))
		case activityLevelNormal:
			normal = append(normal, r.Band)
		case stationLevelWeak:
			weak = append(weak, r.Band)
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s, last %d min vs normal for this hour:", qth, minutes)
	if len(above) > 0 {
		sb.WriteString(" above " + strings.Join(above, ", ") + ";")
	}
	if len(normal) > 0 {
		sb.WriteString(" normal " + strings.Join(normal, ", ") + ";")
	}
	if len(below) > 0 {
		sb.WriteString(" below " + strings.Join(below, ", ") + ";")
	}
	if len(weak) > 0 {
		sb.WriteString(" weak " + strings.Join(weak, ", ") + " (far fewer stations heard than usual);")
	}
	if len(above)+len(below)+len(normal)+len(weak) == 0 {
		sb.WriteString(" no band has enough reports to compare;")
	}
	var ssb, cw []string
	for _, r := range rows {
		switch r.Mode {
		case "ssb":
			ssb = append(ssb, fmt.Sprintf("%s (%.0f%% of reports >= %d dB)", r.Band, r.SSBShare*100, dxSSBViableMinDb))
		case "cw":
			cw = append(cw, fmt.Sprintf("%s (%.0f%% >= %d dB)", r.Band, r.CWShare*100, dxCWViableMinDb))
		}
	}
	out := strings.TrimSuffix(sb.String(), ";") + "."
	if len(perStation) > 0 {
		out += " Reports per station (last 30 min): " + strings.Join(perStation, ", ") + "."
	}
	if len(allReports) > 0 {
		out += " All reports, so more operators also raise it: " + strings.Join(allReports, ", ") + "."
	}
	if len(ssb) > 0 {
		out += " Strong enough for SSB: " + strings.Join(ssb, ", ") + "."
	}
	if len(cw) > 0 {
		out += " Strong enough for CW: " + strings.Join(cw, ", ") + "."
	}
	if len(ssb)+len(cw) == 0 && len(rows) > 0 {
		out += " No band is strong enough for SSB or CW by the band mode rule (digital only)."
	}
	return out + feedNote(lag)
}

func mcpBandConditions(ctx context.Context, in mcpBandConditionsIn) (mcpBandConditionsOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpBandConditionsOut{}, err
	}
	resp, err := fetchDXConditions(ctx, qth, in.Minutes, in.Rings, nil)
	if err != nil {
		return mcpBandConditionsOut{}, err
	}
	rows := bandRowsFrom(resp)
	return mcpBandConditionsOut{
		Summary: bandConditionsSummary(resp.QTH, resp.WindowMinutes, rows, resp.FeedLagSeconds),
		Context: answerContext{QTH: resp.QTH, GeneratedAt: resp.GeneratedAt, WindowMinutes: resp.WindowMinutes,
			FeedLagSeconds: resp.FeedLagSeconds, Area: resp.Area},
		Overall: strings.TrimSpace(resp.Condition + " " + resp.Trend),
		Bands:   rows,
	}, nil
}

// ---------------------------------------------------------------------------
// path_conditions
// ---------------------------------------------------------------------------

type mcpPathConditionsIn struct {
	QTH      string `json:"qth,omitempty" jsonschema:"operator's Maidenhead locator or callsign; defaults to the server default"`
	Band     string `json:"band,omitempty" jsonschema:"only this band, e.g. 20m"`
	Region   string `json:"region,omitempty" jsonschema:"only this far-end region code: EU NA SA AF AS JA OC VK KH6 CAR AN"`
	Sources  string `json:"sources,omitempty" jsonschema:"comma list of pskr, rbn, wspr; default pskr (the only source with a from-here normal)"`
	Minutes  int    `json:"minutes,omitempty" jsonschema:"window in minutes, default 15, max 180"`
	SSBMinDb *int   `json:"ssb_min_db,omitempty" jsonschema:"own SSB floor in dB (-10..30) replacing the pskr default 0; like the web app's Min SNR"`
	CWMinDb  *int   `json:"cw_min_db,omitempty" jsonschema:"own CW floor in dB (-40..20) replacing the pskr -18 / rbn +8 defaults"`
}

// mcpEvidence is one source's numbers behind a path's open flags.
type pathEvidence struct {
	Source       string   `json:"source"`
	Reports      int      `json:"reports"`
	Basis        string   `json:"basis"`
	BestSNRDb    *float64 `json:"best_snr_db,omitempty"`
	SSBFloorDb   *float64 `json:"ssb_floor_db,omitempty"`
	CWFloorDb    *float64 `json:"cw_floor_db,omitempty"`
	SSB          *bool    `json:"ssb,omitempty"`
	CW           *bool    `json:"cw,omitempty"`
	UnknownPower bool     `json:"unknown_power,omitempty"`
}

type pathRow struct {
	Band     string         `json:"band"`
	Region   string         `json:"region"`
	Live     int            `json:"live"`
	Expected *float64       `json:"expected,omitempty"`
	VsNormal *float64       `json:"vs_normal,omitempty"`
	Z        *float64       `json:"z,omitempty"`
	Open     bool           `json:"open"`
	SSB      bool           `json:"ssb"`
	CW       bool           `json:"cw"`
	Rising   bool           `json:"rising,omitempty"`
	Silent   bool           `json:"silent,omitempty"`
	Sources  []string       `json:"sources,omitempty"`
	Evidence []pathEvidence `json:"evidence,omitempty"`
}

type mcpPathConditionsOut struct {
	Summary string        `json:"summary"`
	Context answerContext `json:"context"`
	Paths   []pathRow     `json:"paths"`
}

func pathRowFrom(c *propIntelV2Cell) pathRow {
	row := pathRow{
		Band: c.Band, Region: c.Region, Live: cellLive(c), VsNormal: cellVsNormal(c),
		Open: c.Open, SSB: c.SSBOpen, CW: c.CWOpen, Rising: c.Rising, Silent: c.Silent,
		Sources: c.ActiveSources,
	}
	if c.Expected != nil {
		row.Expected = ptrF(r1(*c.Expected))
	}
	if c.Atypical != nil {
		row.Z = ptrF(r1(c.Atypical.ZScore))
	}
	for _, sc := range c.PerSource {
		row.Evidence = append(row.Evidence, pathEvidence{
			Source: sc.Source, Reports: sc.SpotCount, Basis: sc.OpenBasis, BestSNRDb: sc.BestSNRDb,
			SSBFloorDb: sc.SSBFloorDb, CWFloorDb: sc.CWFloorDb, SSB: sc.SSBOpen, CW: sc.CWOpen, UnknownPower: sc.UnknownPower,
		})
	}
	return row
}

func filterPathRows(resp *propIntelV2Response, band, region string) []pathRow {
	band, region = normBandArg(band), normRegionArg(region)
	rows := make([]pathRow, 0, len(resp.Cells))
	for i := range resp.Cells {
		c := &resp.Cells[i]
		if band != "" && c.Band != band {
			continue
		}
		if region != "" && c.Region != region {
			continue
		}
		rows = append(rows, pathRowFrom(c))
	}
	sort.Slice(rows, func(i, j int) bool {
		if bandRank(rows[i].Band) != bandRank(rows[j].Band) {
			return bandRank(rows[i].Band) < bandRank(rows[j].Band)
		}
		return regionRank(rows[i].Region) < regionRank(rows[j].Region)
	})
	return rows
}

func pathSummary(qth string, rows []pathRow, lag int64) string {
	open, silent, ssb, cw := 0, 0, 0, 0
	type top struct {
		label string
		v     float64
	}
	var tops []top
	for _, r := range rows {
		if r.Open {
			open++
		}
		if r.SSB {
			ssb++
		}
		if r.CW {
			cw++
		}
		if r.Silent {
			silent++
		}
		if r.VsNormal != nil && r.Live >= 5 {
			tops = append(tops, top{r.Band + " " + r.Region, *r.VsNormal})
		}
	}
	sort.Slice(tops, func(i, j int) bool { return tops[i].v > tops[j].v })
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s from here: %d paths with reports, %d open (%d strong enough for SSB, %d for CW)", qth, len(rows)-silent, open, ssb, cw)
	if silent > 0 {
		fmt.Fprintf(&sb, ", %d usually open but silent now", silent)
	}
	if len(tops) > 0 {
		n := min(3, len(tops))
		parts := make([]string, 0, n)
		for _, t := range tops[:n] {
			parts = append(parts, t.label+" "+fmtRatio(t.v))
		}
		sb.WriteString("; strongest vs normal: " + strings.Join(parts, ", "))
	}
	return sb.String() + "." + feedNote(lag)
}

func mcpPathConditions(ctx context.Context, in mcpPathConditionsIn) (mcpPathConditionsOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpPathConditionsOut{}, err
	}
	resp, err := fetchPropFromHere(ctx, qth, propV2Opts{minutes: in.Minutes, sources: in.Sources, silent: true, ssbMinDb: in.SSBMinDb, cwMinDb: in.CWMinDb})
	if err != nil {
		return mcpPathConditionsOut{}, err
	}
	rows := filterPathRows(resp, in.Band, in.Region)
	return mcpPathConditionsOut{
		Summary: pathSummary(resp.QTH, rows, resp.FeedLagSeconds),
		Context: answerContext{QTH: resp.QTH, GeneratedAt: resp.Now, WindowMinutes: resp.Minutes,
			FeedLagSeconds: resp.FeedLagSeconds, Area: resp.Area},
		Paths: rows,
	}, nil
}

// ---------------------------------------------------------------------------
// whats_unusual
// ---------------------------------------------------------------------------

type mcpUnusualIn struct {
	QTH            string  `json:"qth,omitempty" jsonschema:"operator's Maidenhead locator or callsign; defaults to the server default"`
	SurgeThreshold float64 `json:"surge_threshold,omitempty" jsonschema:"z-score for a path surge, default 2"`
}

type mcpUnusualItem struct {
	Kind     string   `json:"kind"`
	Priority int      `json:"priority"`
	Band     string   `json:"band,omitempty"`
	Region   string   `json:"region,omitempty"`
	Reason   string   `json:"reason"`
	VsNormal *float64 `json:"vs_normal,omitempty"`
	Live     *float64 `json:"live,omitempty"`
	Expected *float64 `json:"expected,omitempty"`
	Z        *float64 `json:"z,omitempty"`
	// Meaning is what vs_normal of a band compares: per_station or all_reports.
	// Empty for a path and while the server has no station_bands.
	Meaning string `json:"meaning,omitempty"`
}

// stationBandItem is the item of a band that is judged by the reports per
// station, ok is false when it is not unusual.
func stationBandItem(e *stationBand) (it mcpUnusualItem, ok bool) {
	it = mcpUnusualItem{Kind: "band_quiet", Band: e.Band, Meaning: e.Meaning, VsNormal: e.Ratio, Live: e.PerStation, Expected: e.UsualPerStation}
	switch e.Level {
	case stationLevelWeak:
		it.Live, it.Expected = ptrF(float64(*e.Stations)), ptrF(float64(*e.UsualStations))
		it.Reason = fmt.Sprintf("%s is weak: only %d stations of this area are heard, usually %d, while others are still reported from here", e.Band, *e.Stations, *e.UsualStations)
		return it, true
	case activityLevelAbove:
		it.Kind = "band_busy"
	case activityLevelBelow:
	default:
		return it, false
	}
	it.Reason = fmt.Sprintf("%s: %s the usual reports per station (%.0f vs %.0f, %d stations heard, usually %d)", e.Band, fmtRatio(*e.Ratio), *e.PerStation, *e.UsualPerStation, *e.Stations, *e.UsualStations)
	return it, true
}

type mcpUnusualOut struct {
	Summary string           `json:"summary"`
	Context answerContext    `json:"context"`
	Items   []mcpUnusualItem `json:"items"`
	// NoShow is the /api/no_show answer: magnetic storm and missing usual paths.
	NoShow   *mcpNoShow `json:"no_show,omitempty"`
	Warnings []string   `json:"warnings,omitempty"`
}

// Priority of each kind (lower first). "no_show" and the storm kinds come first: they
// tell that a dead band is probably not the operator's station.
var mcpUnusualPriority = map[string]int{
	"no_show": -2, "storm": -1, "storm_recovery": -1,
	"surprise": 0, "dx_surge": 1, "path_surge": 2, "rising": 3, "band_busy": 4, "silent": 5, "path_missing": 5, "band_quiet": 6,
}

const mcpHFBands = "160m,80m,60m,40m,30m,20m,17m,15m,12m,10m,6m"

func mcpWhatsUnusual(ctx context.Context, in mcpUnusualIn) (mcpUnusualOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpUnusualOut{}, err
	}
	threshold := in.SurgeThreshold
	if threshold <= 0 {
		threshold = 2
	}
	var (
		wg     sync.WaitGroup
		hot    *hotBandsResponse
		paths  *propIntelV2Response
		conds  *dxConditionsResponse
		e1, e2 error
		e3, e4 error
		noShow *noShowResponse
	)
	wg.Add(4)
	go func() {
		defer wg.Done()
		noShow, e4 = callAPI[noShowResponse](ctx, noShowHandler, "/api/no_show", url.Values{"qth": {qth}})
	}()
	go func() {
		defer wg.Done()
		q := url.Values{"qth": {qth}, "rings": {"auto"}, "bands": {mcpHFBands}, "max": {"12"}}
		hot, e1 = callAPI[hotBandsResponse](ctx, hotBandsHandler, "/api/hot_bands", q)
	}()
	go func() {
		defer wg.Done()
		paths, e2 = fetchPropFromHere(ctx, qth, propV2Opts{silent: true})
	}()
	go func() {
		defer wg.Done()
		conds, e3 = fetchDXConditions(ctx, qth, 0, "auto", nil)
	}()
	wg.Wait()

	out := mcpUnusualOut{Context: answerContext{QTH: qth}}
	for _, e := range []error{e1, e2, e3, e4} {
		if e != nil {
			out.Warnings = append(out.Warnings, e.Error())
		}
	}
	if hot == nil && paths == nil && conds == nil && noShow == nil {
		return mcpUnusualOut{}, fmt.Errorf("no data: %s", strings.Join(out.Warnings, "; "))
	}

	if noShow != nil {
		out.NoShow = mcpNoShowFrom(noShow)
		out.Items = append(out.Items, noShowItems(noShow)...)
		if noShow.Paths.Status == noShowBlind {
			out.Warnings = append(out.Warnings, "usual paths cannot be judged ("+noShow.Paths.Reason+"): low activity can be a feed fault")
		}
	}
	flagged := map[string]bool{}
	if hot != nil {
		out.Context.GeneratedAt, out.Context.FeedLagSeconds, out.Context.Area = hot.GeneratedAt, hot.FeedLagSeconds, hot.Area
		for _, r := range hot.Recommendations {
			it := mcpUnusualItem{Kind: r.Kind, Band: r.Band, Reason: r.Reason, VsNormal: ptrF(r2(r.ActivityRatio))}
			out.Items = append(out.Items, it)
			flagged[r.Band] = true
		}
	}
	if paths != nil {
		if out.Context.GeneratedAt == 0 {
			out.Context.GeneratedAt, out.Context.FeedLagSeconds, out.Context.Area = paths.Now, paths.FeedLagSeconds, paths.Area
		}
		names := regionDisplayNames()
		var silent []mcpUnusualItem
		for i := range paths.Cells {
			c := &paths.Cells[i]
			exp := 0.0
			if c.Expected != nil {
				exp = *c.Expected
			}
			switch {
			case c.Silent:
				silent = append(silent, mcpUnusualItem{Kind: "silent", Band: c.Band, Region: c.Region,
					Reason: fmt.Sprintf("%s to %s usually has about %.0f reports from here at this hour, none now", c.Band, names[c.Region], exp),
					Live:   ptrF(0), Expected: ptrF(r1(exp))})
			case c.Atypical != nil && c.Atypical.ZScore >= threshold:
				live := float64(cellLive(c))
				out.Items = append(out.Items, mcpUnusualItem{Kind: "path_surge", Band: c.Band, Region: c.Region,
					Reason:   fmt.Sprintf("%s to %s: %.0f reports vs %.1f usual (z=%.1f)", c.Band, names[c.Region], live, exp, c.Atypical.ZScore),
					VsNormal: cellVsNormal(c), Live: ptrF(live), Expected: ptrF(r1(exp)), Z: ptrF(r1(c.Atypical.ZScore))})
			}
		}
		sort.Slice(silent, func(i, j int) bool { return *silent[i].Expected > *silent[j].Expected })
		if len(silent) > 8 {
			silent = silent[:8]
		}
		out.Items = append(out.Items, silent...)
	}
	if conds != nil {
		if out.Context.GeneratedAt == 0 {
			out.Context.GeneratedAt, out.Context.FeedLagSeconds, out.Context.Area = conds.GeneratedAt, conds.FeedLagSeconds, conds.Area
		}
		out.Context.WindowMinutes = conds.WindowMinutes
		for i := range conds.Bands {
			b := &conds.Bands[i]
			meaning := ""
			if e := stationEntryFor(conds.StationBands, b.Band); e != nil {
				if meaning = e.Meaning; meaning == stationMeaningPerStation {
					continue // below
				}
			}
			switch {
			case b.ActivityLevel == activityLevelAbove && !flagged[b.Band]:
				out.Items = append(out.Items, mcpUnusualItem{Kind: "band_busy", Band: b.Band, Meaning: meaning,
					Reason:   fmt.Sprintf("%s activity %s normal (%d reports vs %.0f expected)", b.Band, fmtRatio(b.ActivityRatio), b.RegionalSpots, b.RegionalExpected),
					VsNormal: ptrF(r2(b.ActivityRatio)), Live: ptrF(float64(b.RegionalSpots)), Expected: ptrF(r1(b.RegionalExpected))})
			case b.ActivityLevel == activityLevelBelow:
				out.Items = append(out.Items, mcpUnusualItem{Kind: "band_quiet", Band: b.Band, Meaning: meaning,
					Reason:   fmt.Sprintf("%s activity only %s normal (%d reports vs %.0f expected)", b.Band, fmtRatio(b.ActivityRatio), b.RegionalSpots, b.RegionalExpected),
					VsNormal: ptrF(r2(b.ActivityRatio)), Live: ptrF(float64(b.RegionalSpots)), Expected: ptrF(r1(b.RegionalExpected))})
			}
		}
		for i := range conds.StationBands {
			e := &conds.StationBands[i]
			// A band without a live report from here is only unusual when weak.
			live := slices.ContainsFunc(conds.Bands, func(b dxBandCondition) bool { return b.Band == e.Band })
			if e.Meaning != stationMeaningPerStation || (!live && e.Level != stationLevelWeak) {
				continue
			}
			if it, ok := stationBandItem(e); ok && !(it.Kind == "band_busy" && flagged[e.Band]) {
				out.Items = append(out.Items, it)
			}
		}
		if len(conds.StationBands) > 0 {
			for i := range out.Items {
				if k := out.Items[i].Kind; k == "surprise" || k == "dx_surge" || k == "rising" {
					out.Items[i].Meaning = stationMeaningAllReports
				}
			}
		}
	}
	for i := range out.Items {
		out.Items[i].Priority = mcpUnusualPriority[out.Items[i].Kind]
	}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		return bandRank(a.Band) < bandRank(b.Band)
	})
	if out.Items == nil {
		out.Items = []mcpUnusualItem{}
	}
	out.Summary = unusualSummary(qth, out.Items, out.Context.FeedLagSeconds)
	if noShow != nil && noShow.Paths.Status == noShowBlind {
		out.Summary += " The usual paths cannot be judged now, so low activity can be a feed fault."
	}
	return out, nil
}

// mcpNoShow is the /api/no_show answer without the word "closed", which means a
// path that is usually empty at this hour. These paths are usually open.
type mcpNoShow struct {
	noShowResponse
	Paths mcpNoShowPaths `json:"paths"`
}

type mcpNoShowPaths struct {
	noShowPaths
	Missing []mcpNoShowBand `json:"missing"`
}

type mcpNoShowBand struct {
	Band    string          `json:"band"`
	Regions []mcpNoShowPath `json:"regions"`
}

type mcpNoShowPath struct {
	Region string  `json:"region"`
	Live   int     `json:"live"`
	Usual  float64 `json:"usual"`
	// BeaconsFailToo is noShowPath.Closed.
	BeaconsFailToo bool `json:"beacons_fail_too"`
}

func mcpNoShowFrom(n *noShowResponse) *mcpNoShow {
	out := &mcpNoShow{noShowResponse: *n, Paths: mcpNoShowPaths{noShowPaths: n.Paths, Missing: []mcpNoShowBand{}}}
	for _, b := range n.Paths.Missing {
		band := mcpNoShowBand{Band: b.Band}
		for _, r := range b.Regions {
			band.Regions = append(band.Regions, mcpNoShowPath{Region: r.Region, Live: r.Live, Usual: r.Usual, BeaconsFailToo: r.Closed})
		}
		out.Paths.Missing = append(out.Paths.Missing, band)
	}
	return out
}

// noShowItems words the no-show answer for a model: the storm as a fact, the
// missing paths, and never the storm as the proven cause.
func noShowItems(n *noShowResponse) []mcpUnusualItem {
	var items []mcpUnusualItem
	if n.Storm.Active {
		items = append(items, mcpUnusualItem{Kind: "storm", Reason: fmt.Sprintf(
			"magnetic storm: %s %.1f from %s to %s UTC (%s); long paths on the lower bands can fail",
			n.Storm.Index, n.Storm.Value, time.Unix(n.Storm.From, 0).UTC().Format("2 Jan 15:04"), time.Unix(n.Storm.To, 0).UTC().Format("15:04"), n.Storm.Source)})
	}
	names := regionDisplayNames()
	if r := n.Recovery; r != nil {
		const layout = "2 Jan 15:04"
		items = append(items, mcpUnusualItem{Kind: "storm_recovery", Reason: fmt.Sprintf(
			"a magnetic storm (up to Kp %.1f) ended at %s UTC; paths to %s on 40m and 80m can still be weak until %s UTC; a possible reason, not a proven cause (%s)",
			r.Value, time.Unix(r.Ended, 0).UTC().Format(layout), names[r.Region], time.Unix(r.Until, 0).UTC().Format(layout), r.Source)})
	}
	if n.GapUntil > 0 {
		items = append(items, mcpUnusualItem{Kind: "path_missing", Reason: fmt.Sprintf(
			"usual paths were missing on several lower bands for at least 90 minutes until %s UTC; they look better now, but not normal", time.Unix(n.GapUntil, 0).UTC().Format("15:04"))})
	}
	if len(n.Paths.Missing) == 0 {
		return items
	}
	parts := make([]string, 0, len(n.Paths.Missing))
	for _, b := range n.Paths.Missing {
		var to []string
		for _, r := range b.Regions {
			// Never "closed": the path is usually open at this hour.
			if r.Closed {
				to = append(to, fmt.Sprintf("%s (no reports, usual %.0f, the beacons fail too)", names[r.Region], r.Usual))
				continue
			}
			to = append(to, fmt.Sprintf("%s (%d reports, usual %.0f, far below usual)", names[r.Region], r.Live, r.Usual))
		}
		parts = append(parts, b.Band+" to "+strings.Join(to, ", "))
	}
	list := strings.Join(parts, "; ")
	switch {
	case n.State == noShowActive:
		return append(items, mcpUnusualItem{Kind: "no_show", Reason: "usual paths are missing on several lower bands, probably not the operator's radio: " + list})
	case n.Paths.AreaQuiet:
		list = "nearly all usual reports of this area are gone; the bands or one busy local station that stopped can explain it: " + list
	default:
		list = "usual paths far below normal, not certain: " + list
	}
	return append(items, mcpUnusualItem{Kind: "path_missing", Reason: list})
}

func unusualSummary(qth string, items []mcpUnusualItem, lag int64) string {
	if len(items) == 0 {
		return qth + ": nothing flagged as unusual (no surge, silent path or band far from its normal)." + feedNote(lag)
	}
	n := min(4, len(items))
	parts := make([]string, 0, n)
	for _, it := range items[:n] {
		parts = append(parts, it.Reason)
	}
	s := fmt.Sprintf("%s: %d unusual items. %s", qth, len(items), strings.Join(parts, "; "))
	if len(items) > n {
		s += "; ..."
	}
	return s + "." + feedNote(lag)
}

// ---------------------------------------------------------------------------
// today_vs_typical
// ---------------------------------------------------------------------------

type mcpTodayIn struct {
	QTH        string `json:"qth,omitempty" jsonschema:"operator's Maidenhead locator or callsign; defaults to the server default"`
	HoursAhead int    `json:"hours_ahead,omitempty" jsonschema:"list usual openings that start within this many hours, default 12, max 12"`
	MinSNR     *int   `json:"min_snr,omitempty" jsonschema:"SNR floor in dB for the almanac (-40..30), snapped to -20/-15/-10/-5/0; absent = any SNR"`
}

type mcpTodayRow struct {
	Band        string   `json:"band"`
	Region      string   `json:"region"`
	Status      string   `json:"status"`
	Start       string   `json:"start_utc"`
	End         string   `json:"end_utc"`
	StartsInMin int      `json:"starts_in_min"`
	UsualDays   string   `json:"usual_days"`
	UsualShare  float64  `json:"usual_share"`
	OpenToday   bool     `json:"open_today"`
	Live        *int     `json:"live,omitempty"`
	Expected    *float64 `json:"expected,omitempty"`
	VsNormal    *float64 `json:"vs_normal,omitempty"`
	OpenNow     bool     `json:"open_now"`
	// The facts and the judgment of today, as in the web list; absent without
	// usable facts. BandVsNormal is the whole band, VsNormal this path.
	State          string   `json:"state,omitempty"`
	BandVsNormal   *float64 `json:"band_vs_normal,omitempty"`
	DaysOnTime     *int     `json:"days_on_time,omitempty"`
	DaysEndedEarly *int     `json:"days_ended_early,omitempty"`
	PathWeak       *bool    `json:"path_weak,omitempty"`
	Judgment       string   `json:"judgment,omitempty"`
	Reason         string   `json:"no_judgment_reason,omitempty"`
}

type mcpExtraPath struct {
	Band     string   `json:"band"`
	Region   string   `json:"region"`
	Live     int      `json:"live"`
	VsNormal *float64 `json:"vs_normal,omitempty"`
}

type mcpTodayOut struct {
	Summary  string         `json:"summary"`
	Context  answerContext  `json:"context"`
	Almanac  string         `json:"almanac_area"`
	Openings []mcpTodayRow  `json:"openings"`
	Unusual  []mcpExtraPath `json:"open_now_not_usual"`
	Warnings []string       `json:"warnings,omitempty"`
}

// mcpNoFactsWarning says why the answer has no facts of today, "" when it has.
func mcpNoFactsWarning(facts *almanacFactsInfo) string {
	if facts == nil || facts.Status == almanacFactsOK {
		return ""
	}
	why := map[string]string{
		almanacFactsPending:      "the 14-day history is still being read; ask again in some seconds",
		almanacFactsFeedLate:     fmt.Sprintf("the PSKReporter feed is %d minutes late", (facts.FeedLagSeconds+30)/60),
		almanacFactsFeedLow:      "the PSKReporter feed brings far fewer reports than usual worldwide",
		almanacFactsHistory:      "the 14-day history cannot be read",
		almanacFactsShortHistory: "there are fewer than 10 usable days of history",
		almanacFactsRestart:      "the server started a short time ago, and the last 30 minutes are not complete",
	}[facts.Status]
	return "no state and no judgment of today: " + why
}

func mcpTodayVsTypical(ctx context.Context, in mcpTodayIn) (mcpTodayOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpTodayOut{}, err
	}
	hours := in.HoursAhead
	if hours <= 0 || hours > 12 {
		hours = 12
	}
	var (
		wg    sync.WaitGroup
		alm   *almanacResponse
		paths *propIntelV2Response
		e1    error
		e2    error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		q := url.Values{"qth": {qth}}
		if in.MinSNR != nil {
			q.Set("min_snr", strconv.Itoa(*in.MinSNR))
		}
		almanacSvc.awaitFacts(qth, in.MinSNR, noShowHistoryWait)
		alm, e1 = callAPI[almanacResponse](ctx, almanacHandler, "/api/almanac", q)
	}()
	go func() {
		defer wg.Done()
		paths, e2 = fetchPropFromHere(ctx, qth, propV2Opts{})
	}()
	wg.Wait()
	if e1 != nil {
		return mcpTodayOut{}, e1
	}
	out := mcpTodayOut{Context: answerContext{QTH: qth, GeneratedAt: alm.GeneratedAt}, Openings: []mcpTodayRow{}, Unusual: []mcpExtraPath{}}
	out.Almanac = fmt.Sprintf("%s radius %d (%d squares), %s..%s", alm.Area.Grid4, alm.Area.Radius, len(alm.Area.Squares), alm.Window.StartDay, alm.Window.EndDay)
	cells := map[string]*propIntelV2Cell{}
	if e2 != nil {
		out.Warnings = append(out.Warnings, e2.Error())
	} else {
		out.Context.FeedLagSeconds, out.Context.Area, out.Context.WindowMinutes = paths.FeedLagSeconds, paths.Area, paths.Minutes
		for i := range paths.Cells {
			c := &paths.Cells[i]
			cells[c.Band+"|"+c.Region] = c
		}
	}
	if w := mcpNoFactsWarning(alm.Facts); w != "" {
		out.Warnings = append(out.Warnings, w)
	} else if in.MinSNR != nil {
		out.Warnings = append(out.Warnings, "judgment, days_on_time, days_ended_early, path_weak and band_vs_normal count all reports, not only those at or above min_snr: likely means that the path opens, not that signals reach min_snr")
	}
	ongoing := map[string]bool{}
	for _, a := range alm.Agenda {
		if a.Status != "ongoing" && a.StartsInMin > hours*60 {
			continue
		}
		row := mcpTodayRow{
			Band: a.Band, Region: a.Region, Status: a.Status, Start: a.Start, End: a.End,
			StartsInMin: a.StartsInMin, UsualDays: fmt.Sprintf("%d of %d", a.PeakN, a.PeakM),
			OpenToday: a.OpenToday,
		}
		if a.PeakM > 0 {
			row.UsualShare = r2(float64(a.PeakN) / float64(a.PeakM))
		}
		if c := cells[a.Band+"|"+a.Region]; c != nil {
			live := cellLive(c)
			row.Live, row.VsNormal, row.OpenNow = &live, cellVsNormal(c), c.Open
			if c.Expected != nil {
				row.Expected = ptrF(r1(*c.Expected))
			}
		}
		if t := a.Today; t != nil {
			// The state judges the same reports as the web list does.
			row.OpenNow = t.State == almanacStateOpen
			row.State, row.BandVsNormal, row.PathWeak = t.State, t.BandFactor, t.PathWeak
			row.DaysOnTime, row.DaysEndedEarly = t.DaysOnTime, t.DaysEndedEarly
			row.Judgment, row.Reason = t.Judgment, t.Reason
		}
		if a.Status == "ongoing" {
			ongoing[a.Band+"|"+a.Region] = true
			if row.Live == nil {
				zero := 0
				row.Live = &zero
			}
		}
		out.Openings = append(out.Openings, row)
	}
	for key, c := range cells {
		if ongoing[key] || !c.Open || cellLive(c) < 5 {
			continue
		}
		out.Unusual = append(out.Unusual, mcpExtraPath{Band: c.Band, Region: c.Region, Live: cellLive(c), VsNormal: cellVsNormal(c)})
	}
	sort.Slice(out.Unusual, func(i, j int) bool { return out.Unusual[i].Live > out.Unusual[j].Live })
	if len(out.Unusual) > 10 {
		out.Unusual = out.Unusual[:10]
	}
	out.Summary = todaySummary(qth, out, in.MinSNR != nil)
	return out, nil
}

// todayWords are the state and the judgment of a row in words. floored: the
// request has a minimum SNR, which the judgment does not use.
func todayWords(r mcpTodayRow, floored bool) []string {
	var out []string
	switch {
	case r.State == almanacStateOpen && r.Status == almanacStatusOngoing:
		out = append(out, "open now")
	case r.State == almanacStateOpen:
		out = append(out, "already open")
	case r.State == almanacStateOpenEarlier:
		out = append(out, "closed now, open earlier today")
	case r.State == almanacStateNotOpen && r.Status == almanacStatusOngoing:
		out = append(out, "not open today")
	}
	words := map[string]string{almanacLikely: "likely today", almanacDoubtful: "doubtful today", almanacMayEndEarly: "may end early"}[r.Judgment]
	if words != "" && floored {
		words += " (any signal)"
	}
	if words != "" {
		out = append(out, words)
	}
	return out
}

func todaySummary(qth string, out mcpTodayOut, floored bool) string {
	var now, next []string
	for _, r := range out.Openings {
		if r.Status == "ongoing" {
			s := fmt.Sprintf("%s %s (usual %s days", r.Band, r.Region, r.UsualDays)
			switch {
			case r.VsNormal != nil:
				s += ", now " + fmtRatio(*r.VsNormal) + " normal"
			case r.State == "" && r.Live != nil && *r.Live == 0:
				s += ", silent now"
			}
			for _, w := range todayWords(r, floored) {
				s += ", " + w
			}
			now = append(now, s+")")
		} else if len(next) < 3 {
			s := fmt.Sprintf("%s %s at %s UTC", r.Band, r.Region, r.Start)
			if w := todayWords(r, floored); len(w) > 0 {
				s += " (" + strings.Join(w, ", ") + ")"
			}
			next = append(next, s)
		}
	}
	var sb strings.Builder
	sb.WriteString(qth + ": ")
	if len(now) == 0 {
		sb.WriteString("no path is usually open at this hour")
	} else {
		sb.WriteString("usually open now: " + strings.Join(now, ", "))
	}
	if len(next) > 0 {
		sb.WriteString("; next: " + strings.Join(next, ", "))
	}
	if len(out.Unusual) > 0 {
		parts := make([]string, 0, 3)
		for _, u := range out.Unusual[:min(3, len(out.Unusual))] {
			parts = append(parts, u.Band+" "+u.Region)
		}
		sb.WriteString("; open now but not usual: " + strings.Join(parts, ", "))
	}
	return sb.String() + "." + feedNote(out.Context.FeedLagSeconds)
}

// ---------------------------------------------------------------------------
// band_timeline
// ---------------------------------------------------------------------------

type mcpTimelineIn struct {
	QTH    string `json:"qth,omitempty" jsonschema:"operator's Maidenhead locator or callsign; defaults to the server default"`
	Band   string `json:"band" jsonschema:"band, e.g. 20m"`
	Region string `json:"region,omitempty" jsonschema:"far-end region code; absent = all regions summed"`
}

type mcpTimelineOut struct {
	Summary         string        `json:"summary"`
	Context         answerContext `json:"context"`
	Band            string        `json:"band"`
	Region          string        `json:"region,omitempty"`
	TrendBinMinutes int           `json:"trend_bin_minutes"`
	Trend           []int         `json:"trend"`
	Last30Live      int           `json:"last30_live"`
	SlotMinutes     int           `json:"slot_minutes"`
	NowSlot         int           `json:"now_slot"`
	NormalDay       []float64     `json:"normal_day,omitempty"`
	NormalNow       *float64      `json:"normal_now,omitempty"`
	VsNormalLast30  *float64      `json:"vs_normal_last30,omitempty"`
	PeakUTC         string        `json:"normal_peak_utc,omitempty"`
	HoursToPeak     *float64      `json:"hours_to_peak,omitempty"`
	Direction       string        `json:"direction"`
	NormalPending   bool          `json:"normal_day_pending,omitempty"`
}

func mcpBandTimeline(ctx context.Context, in mcpTimelineIn) (mcpTimelineOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpTimelineOut{}, err
	}
	band, region := normBandArg(in.Band), normRegionArg(in.Region)
	if _, ok := mcpBandRank[band]; !ok {
		return mcpTimelineOut{}, fmt.Errorf("unknown band %q; use one of %s", in.Band, strings.Join(propIntelBandOrder, ", "))
	}
	resp, err := fetchPropFromHere(ctx, qth, propV2Opts{silent: true, normalDay: true, trend: true})
	if err != nil {
		return mcpTimelineOut{}, err
	}
	out := mcpTimelineOut{
		Context: answerContext{QTH: resp.QTH, GeneratedAt: resp.Now, WindowMinutes: resp.Minutes, FeedLagSeconds: resp.FeedLagSeconds, Area: resp.Area},
		Band:    band, Region: region, TrendBinMinutes: resp.TrendBinMinutes, SlotMinutes: 30,
	}
	if out.TrendBinMinutes == 0 {
		out.TrendBinMinutes = 5
	}
	var normal []float64
	var trend []int
	for i := range resp.Cells {
		c := &resp.Cells[i]
		if c.Band != band || (region != "" && c.Region != region) {
			continue
		}
		if len(c.NormalDay) > 0 {
			if normal == nil {
				normal = make([]float64, len(c.NormalDay))
			}
			for s := range c.NormalDay {
				if s < len(normal) {
					normal[s] += c.NormalDay[s]
				}
			}
		}
		if len(c.Trend) > 0 {
			if trend == nil {
				trend = make([]int, len(c.Trend))
			}
			for s := range c.Trend {
				if s < len(trend) {
					trend[s] += c.Trend[s]
				}
			}
		}
	}
	if trend == nil {
		trend = make([]int, 12)
	}
	out.Trend = trend
	binsPer30 := max(1, 30/out.TrendBinMinutes)
	for i := max(0, len(trend)-binsPer30); i < len(trend); i++ {
		out.Last30Live += trend[i]
	}
	trendNow := resp.TrendNow
	if trendNow == 0 {
		trendNow = time.Now().Unix()
	}
	u := time.Unix(trendNow, 0).UTC()
	nowMin := u.Hour()*60 + u.Minute()
	out.NowSlot = nowMin / 30
	out.Direction = trendDirection(trend)
	if normal == nil {
		out.NormalPending = true
	} else {
		out.NormalDay = make([]float64, len(normal))
		peak := 0
		for s, v := range normal {
			out.NormalDay[s] = r1(v)
			if v > normal[peak] {
				peak = s
			}
		}
		if out.NowSlot < len(normal) {
			nn := normal[out.NowSlot]
			out.NormalNow = ptrF(r1(nn))
			if nn > 0 {
				out.VsNormalLast30 = ptrF(r2(float64(out.Last30Live) / nn))
			}
		}
		out.PeakUTC = almanacHHMM(peak)
		d := peak*30 + 15 - nowMin
		if d < 0 {
			d += 24 * 60
		}
		out.HoursToPeak = ptrF(r1(float64(d) / 60))
	}
	out.Summary = timelineSummary(out)
	return out, nil
}

// trendDirection compares the newer half of the bins with the older half.
func trendDirection(trend []int) string {
	h := len(trend) / 2
	if h == 0 {
		return "flat"
	}
	var a, b int
	for i, v := range trend {
		if i < h {
			a += v
		} else {
			b += v
		}
	}
	switch {
	case a+b < 6:
		return "too_few_reports"
	case float64(b) >= 1.5*float64(a):
		return "rising"
	case float64(b) <= 0.67*float64(a):
		return "falling"
	}
	return "flat"
}

func timelineSummary(o mcpTimelineOut) string {
	where := o.Band
	if o.Region != "" {
		where += " to " + o.Region
	}
	s := fmt.Sprintf("%s from %s: %d reports in the last 30 min, %s over the last hour", where, o.Context.QTH, o.Last30Live, strings.ReplaceAll(o.Direction, "_", " "))
	if o.VsNormalLast30 != nil {
		s += fmt.Sprintf(", %s the normal for this half hour (%.1f)", fmtRatio(*o.VsNormalLast30), *o.NormalNow)
	}
	if o.HoursToPeak != nil {
		s += fmt.Sprintf("; normally peaks at %s UTC (in %.1f h)", o.PeakUTC, *o.HoursToPeak)
	}
	if o.NormalPending {
		s += "; the normal-day curve is still loading, ask again in a minute"
	}
	return s + "." + feedNote(o.Context.FeedLagSeconds)
}

// ---------------------------------------------------------------------------
// seasonal_pattern
// ---------------------------------------------------------------------------

type mcpSeasonIn struct {
	QTH    string `json:"qth,omitempty" jsonschema:"operator's Maidenhead locator or callsign; defaults to the server default"`
	Band   string `json:"band" jsonschema:"band 160m..10m"`
	Region string `json:"region" jsonschema:"far-end region code: EU NA SA AF AS JA OC VK KH6 CAR AN"`
	MinSNR *int   `json:"min_snr,omitempty" jsonschema:"SNR floor in dB (-40..30); absent = any SNR"`
}

type mcpSeasonMonth struct {
	Month       string   `json:"month"`
	Status      string   `json:"status"`
	Year        int      `json:"year,omitempty"`
	Layer       string   `json:"layer,omitempty"`
	Days        int      `json:"days"`
	OpenWindows []string `json:"usually_open_utc"`
	PeakUTC     string   `json:"peak_utc,omitempty"`
	PeakShare   float64  `json:"peak_share,omitempty"`
}

type mcpSeasonOut struct {
	Summary string           `json:"summary"`
	QTH     string           `json:"qth"`
	Area    string           `json:"area"`
	Band    string           `json:"band"`
	Region  string           `json:"region"`
	Months  []mcpSeasonMonth `json:"months"`
}

// seasonWindows turns n/m slot arrays into "HH:MM-HH:MM" windows where the
// slot is known (m >= mMin) and usually open (n/m >= almanacUsuallyShare).
func seasonWindows(n, m *[almanacSlotsPerDay]uint8, mMin int) (wins []string, peak int, peakShare float64) {
	peak = -1
	open := make([]bool, almanacSlotsPerDay)
	for s := 0; s < almanacSlotsPerDay; s++ {
		if int(m[s]) < mMin || m[s] == 0 {
			continue
		}
		share := float64(n[s]) / float64(m[s])
		if share >= almanacUsuallyShare {
			open[s] = true
		}
		if share > peakShare {
			peak, peakShare = s, share
		}
	}
	wins = []string{}
	for s := 0; s < almanacSlotsPerDay; {
		if !open[s] {
			s++
			continue
		}
		e := s
		for e < almanacSlotsPerDay && open[e] {
			e++
		}
		wins = append(wins, almanacHHMM(s)+"-"+almanacHHMM(e%almanacSlotsPerDay))
		s = e
	}
	return wins, peak, peakShare
}

func mcpSeasonalPattern(ctx context.Context, in mcpSeasonIn) (mcpSeasonOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpSeasonOut{}, err
	}
	q := url.Values{"qth": {qth}, "band": {normBandArg(in.Band)}, "region": {normRegionArg(in.Region)}}
	if in.MinSNR != nil {
		q.Set("min_snr", strconv.Itoa(*in.MinSNR))
	}
	resp, err := callAPI[almanacSeasonResponse](ctx, almanacSeasonHandler, "/api/almanac/season", q)
	if err != nil {
		return mcpSeasonOut{}, err
	}
	out := mcpSeasonOut{QTH: resp.QTH, Band: resp.Band, Region: resp.Region,
		Area: fmt.Sprintf("%s radius %d", resp.Area.Grid4, resp.Area.Radius)}
	var best []string
	for _, m := range resp.Months {
		row := mcpSeasonMonth{Month: m.Name, Status: m.Status, Days: m.Days, OpenWindows: []string{}}
		if m.Year != nil {
			row.Year = *m.Year
		}
		if m.Layer != nil {
			row.Layer = *m.Layer
		}
		if m.Status == "ok" && m.N != nil && m.M != nil {
			mMin := resp.MMin
			if m.MMin != nil {
				mMin = *m.MMin
			}
			wins, peak, share := seasonWindows(m.N, m.M, mMin)
			row.OpenWindows = wins
			if peak >= 0 {
				row.PeakUTC, row.PeakShare = almanacHHMM(peak), r2(share)
			}
			if len(wins) > 0 {
				best = append(best, fmt.Sprintf("%s %s", m.Name, strings.Join(wins, ",")))
			}
		}
		out.Months = append(out.Months, row)
	}
	if len(best) == 0 {
		out.Summary = fmt.Sprintf("%s %s to %s: no month on record with a usual opening.", out.QTH, out.Band, out.Region)
	} else {
		out.Summary = fmt.Sprintf("%s %s to %s usually open (UTC): %s.", out.QTH, out.Band, out.Region, strings.Join(best, "; "))
	}
	return out, nil
}

// ---------------------------------------------------------------------------

func registerMCPNormalTools(s *mcp.Server) {
	mcpAddTool(s, "band_conditions", "Bands vs their normal",
		"Every band from the operator's area, compared with its own normal for this time of day: vs_normal ratio and level, reach vs normal, trend, spots per minute, 90th-percentile distance. When a row has a meaning, it says what vs_normal compares: per_station (do stations get out better or worse) or all_reports (more operators also raise it). Use for an overview of the bands now.",
		mcpBandConditions)
	mcpAddTool(s, "path_conditions", "Paths (band x region) vs normal",
		"Band x far-end region cells from the operator's area: live reports, the usual count for this clock window (expected), vs_normal, z-score, open flags per mode (ssb, cw), and silent paths (usually open, nothing now). Filter by band and/or region. No feed reports phone, so the ssb flag is derived from FT8/FT4 SNR: it is set when the strongest report on the path reaches 0 dB. Use it to answer 'can I work a station in region X on band Y in SSB or CW?', for example for a DX spot or a chase list.",
		mcpPathConditions)
	mcpAddTool(s, "whats_unusual", "What is unusual right now",
		"One ranked list of what is out of the ordinary now: surprise openings, DX surges, rising bands, path surges (z-score), busy bands, usually-open paths that are silent, and quiet or weak bands. When a band item has a meaning, vs_normal compares the reports per station (per_station) or all reports (all_reports). A magnetic storm, the days after one, and usual paths that are missing on several lower bands come first; no_show has the details, and its paths.status says when the feed is too poor to judge. Start here for 'anything worth getting on the air for?'.",
		mcpWhatsUnusual)
	mcpAddTool(s, "today_vs_typical", "Today vs a typical day",
		"The paths that are usually open at this hour or open within the next hours (30-day almanac, 'n of m days'), each with how it is doing right now vs its normal, plus paths open now that are not usually open. state says what is true today: open, open_earlier (closed now, but open since the usual start) or not_open. judgment is likely or doubtful for an opening that starts within 2 hours, and may_end_early for an open path; it comes from the last 5 days (days_on_time, days_ended_early) and from the band now (band_vs_normal) or the path now (path_weak). Without a judgment, no_judgment_reason says why: do not make your own. With min_snr, state counts only the reports at or above it; the judgment still counts all reports. Without usable facts of today these fields are missing and warnings says why.",
		mcpTodayVsTypical)
	mcpAddTool(s, "band_timeline", "One band: last hour vs the normal day",
		"For one band (optionally one region): the last hour in 5-minute bins, the normal 48 half-hour curve of the UTC day, how the last 30 minutes compare with the normal for this half hour, and when the band normally peaks.",
		mcpBandTimeline)
	mcpAddTool(s, "seasonal_pattern", "Season: month x hour record",
		"For one band and region from the operator's area: per calendar month, the UTC windows that are usually open (from the seasonal almanac record), with the peak half hour.",
		mcpSeasonalPattern)
}
