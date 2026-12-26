package main

// mcp_tools_compare.go — MCP tool group B: conditions relative to other
// areas (compare_areas) and to other bands (rank_bands).

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---------------------------------------------------------------------------
// compare_areas
// ---------------------------------------------------------------------------

const mcpMaxCompareAreas = 5

type mcpCompareIn struct {
	QTHs    []string `json:"qths" jsonschema:"2 to 5 Maidenhead locators or callsigns to compare"`
	Band    string   `json:"band,omitempty" jsonschema:"only this band, e.g. 20m"`
	Minutes int      `json:"minutes,omitempty" jsonschema:"window in minutes, default 20, max 180"`
}

type mcpAreaInfo struct {
	QTH            string    `json:"qth"`
	FeedLagSeconds int64     `json:"feed_lag_seconds"`
	Area           *liveArea `json:"area,omitempty"`
	Error          string    `json:"error,omitempty"`
}

type mcpAreaCell struct {
	QTH         string  `json:"qth"`
	VsNormal    float64 `json:"vs_normal"`
	Level       string  `json:"level"`
	SpotsPerMin float64 `json:"spots_per_min"`
	P90Km       int     `json:"p90_km"`
	ReachLevel  string  `json:"reach_level,omitempty"`
}

type mcpCompareBand struct {
	Band   string        `json:"band"`
	Areas  []mcpAreaCell `json:"areas"`
	Leader string        `json:"best_vs_normal,omitempty"`
}

type mcpCompareOut struct {
	Summary string           `json:"summary"`
	Areas   []mcpAreaInfo    `json:"areas"`
	Bands   []mcpCompareBand `json:"bands"`
}

// comparable: the level is a real comparison against the normal.
func comparableLevel(l string) bool {
	return l == activityLevelAbove || l == activityLevelNormal || l == activityLevelBelow
}

func mcpCompareAreas(ctx context.Context, in mcpCompareIn) (mcpCompareOut, error) {
	seen := map[string]bool{}
	var qths []string
	for _, q := range in.QTHs {
		q = strings.ToUpper(strings.TrimSpace(q))
		if q != "" && !seen[q] {
			seen[q] = true
			qths = append(qths, q)
		}
	}
	if len(qths) < 2 || len(qths) > mcpMaxCompareAreas {
		return mcpCompareOut{}, fmt.Errorf("give 2 to %d distinct qths, got %d", mcpMaxCompareAreas, len(qths))
	}
	resps := make([]*dxConditionsResponse, len(qths))
	errs := make([]error, len(qths))
	var wg sync.WaitGroup
	for i, q := range qths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resps[i], errs[i] = fetchDXConditions(ctx, q, in.Minutes, "auto", nil)
		}()
	}
	wg.Wait()

	out := mcpCompareOut{Bands: []mcpCompareBand{}}
	byBand := map[string]*mcpCompareBand{}
	ok := 0
	for i, q := range qths {
		info := mcpAreaInfo{QTH: q}
		if errs[i] != nil {
			info.Error = errs[i].Error()
			out.Areas = append(out.Areas, info)
			continue
		}
		ok++
		r := resps[i]
		info.FeedLagSeconds, info.Area = r.FeedLagSeconds, r.Area
		out.Areas = append(out.Areas, info)
		for j := range r.Bands {
			b := &r.Bands[j]
			if in.Band != "" && b.Band != normBandArg(in.Band) {
				continue
			}
			cb := byBand[b.Band]
			if cb == nil {
				cb = &mcpCompareBand{Band: b.Band}
				byBand[b.Band] = cb
			}
			cb.Areas = append(cb.Areas, mcpAreaCell{QTH: q, VsNormal: r2(b.ActivityRatio), Level: b.ActivityLevel,
				SpotsPerMin: r2(b.SpotsPerMinute), P90Km: int(math.Round(b.P90DistanceKm)), ReachLevel: b.ReachLevel})
		}
	}
	if ok == 0 {
		return mcpCompareOut{}, fmt.Errorf("no area answered: %s", out.Areas[0].Error)
	}
	var lines []string
	for _, cb := range byBand {
		best, bestV := "", -1.0
		for _, a := range cb.Areas {
			if comparableLevel(a.Level) && a.VsNormal > bestV {
				best, bestV = a.QTH, a.VsNormal
			}
		}
		cb.Leader = best
		out.Bands = append(out.Bands, *cb)
	}
	sort.Slice(out.Bands, func(i, j int) bool { return bandRank(out.Bands[i].Band) < bandRank(out.Bands[j].Band) })
	for _, cb := range out.Bands {
		if cb.Leader == "" {
			continue
		}
		parts := make([]string, 0, len(cb.Areas))
		for _, a := range cb.Areas {
			if comparableLevel(a.Level) {
				parts = append(parts, a.QTH+" "+fmtRatio(a.VsNormal))
			}
		}
		if len(parts) > 1 {
			lines = append(lines, cb.Band+": "+strings.Join(parts, " / "))
		}
	}
	if len(lines) == 0 {
		out.Summary = "No band has enough reports in two or more of the areas to compare them against their normals."
	} else {
		out.Summary = "Each area vs its own normal, all reports: " + strings.Join(lines, "; ") + "."
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// rank_bands
// ---------------------------------------------------------------------------

type mcpRankIn struct {
	QTH      string `json:"qth,omitempty" jsonschema:"operator's Maidenhead locator or callsign; defaults to the server default"`
	Mode     string `json:"mode,omitempty" jsonschema:"ssb, cw or ft8 (default ft8): which open flag counts"`
	SSBMinDb *int   `json:"ssb_min_db,omitempty" jsonschema:"own SSB floor in dB (-10..30) replacing the pskr default 0"`
	CWMinDb  *int   `json:"cw_min_db,omitempty" jsonschema:"own CW floor in dB (-40..20) replacing the pskr -18 / rbn +8 defaults"`
}

type mcpRankRow struct {
	Rank        int      `json:"rank"`
	Band        string   `json:"band"`
	Score       float64  `json:"score"`
	OpenRegions []string `json:"open_regions"`
	LiveReports int      `json:"live_reports"`
	VsNormal    float64  `json:"vs_normal"`
	Level       string   `json:"level"`
	SpotsPerMin float64  `json:"spots_per_min"`
	BestSNRDb   *float64 `json:"best_snr_db,omitempty"`
	FloorDb     *float64 `json:"floor_db,omitempty"`
}

type mcpRankOut struct {
	Summary  string        `json:"summary"`
	Context  answerContext `json:"context"`
	Mode     string        `json:"mode"`
	Basis    string        `json:"basis"`
	Bands    []mcpRankRow  `json:"bands"`
	Excluded []string      `json:"excluded,omitempty"`
	Notes    []string      `json:"notes,omitempty"`
	Warnings []string      `json:"warnings,omitempty"`
}

// modeExcludedBands lists the bands on which a mode is not used at all,
// so rank_bands leaves them out. 30m carries no phone in any IARU region's
// band plan (CW and narrow digital modes only).
var modeExcludedBands = map[string]map[string]string{
	"ssb": {"30m": "30m: no SSB (IARU band plans allow only CW and narrow digital modes)"},
}

// mcpModeBandNotes are caveats for bands where a mode is allowed but
// restricted.
var mcpModeBandNotes = map[string]map[string]string{
	"ssb": {"60m": "60m: SSB is limited to channels or a narrow segment and low power in many countries; check your licence"},
}

const mcpRankBasis = "score = number of far-end regions open for the mode from here + log2(vs_normal) clamped to -2..2 (0 when the band has no usable normal); ties by live reports; vs_normal compares all reports, for each band"

func mcpRankBands(ctx context.Context, in mcpRankIn) (mcpRankOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpRankOut{}, err
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "ft8"
	}
	sources := "pskr"
	switch mode {
	case "ft8", "ssb":
	case "cw":
		sources = "pskr,rbn"
	default:
		return mcpRankOut{}, fmt.Errorf("mode must be ssb, cw or ft8")
	}
	var (
		wg    sync.WaitGroup
		conds *dxConditionsResponse
		paths *propIntelV2Response
		e1    error
		e2    error
	)
	wg.Add(2)
	go func() { defer wg.Done(); conds, e1 = fetchDXConditions(ctx, qth, 0, "auto", nil) }()
	go func() {
		defer wg.Done()
		paths, e2 = fetchPropFromHere(ctx, qth, propV2Opts{sources: sources, ssbMinDb: in.SSBMinDb, cwMinDb: in.CWMinDb})
	}()
	wg.Wait()
	if e1 != nil && e2 != nil {
		return mcpRankOut{}, fmt.Errorf("%v; %v", e1, e2)
	}
	out := mcpRankOut{Mode: mode, Basis: mcpRankBasis, Context: answerContext{QTH: qth}}
	rows := map[string]*mcpRankRow{}
	get := func(b string) *mcpRankRow {
		r := rows[b]
		if r == nil {
			r = &mcpRankRow{Band: b, OpenRegions: []string{}}
			rows[b] = r
		}
		return r
	}
	if e2 != nil {
		out.Warnings = append(out.Warnings, e2.Error())
	} else {
		out.Context.GeneratedAt, out.Context.FeedLagSeconds, out.Context.Area, out.Context.WindowMinutes = paths.Now, paths.FeedLagSeconds, paths.Area, paths.Minutes
		for i := range paths.Cells {
			c := &paths.Cells[i]
			if c.Silent {
				continue
			}
			r := get(c.Band)
			r.LiveReports += c.SpotCount
			open := c.Open
			switch mode {
			case "ssb":
				open = c.SSBOpen
			case "cw":
				open = c.CWOpen
			}
			if open {
				r.OpenRegions = append(r.OpenRegions, c.Region)
			}
			// Strongest pskr evidence and the floor it was held against,
			// so the answer shows how close the band is to the mode floor.
			for _, sc := range c.PerSource {
				if sc.Source != "pskr" || sc.BestSNRDb == nil {
					continue
				}
				if r.BestSNRDb == nil || *sc.BestSNRDb > *r.BestSNRDb {
					v := *sc.BestSNRDb
					r.BestSNRDb = &v
				}
				switch mode {
				case "ssb":
					r.FloorDb = sc.SSBFloorDb
				case "cw":
					r.FloorDb = sc.CWFloorDb
				default:
					r.FloorDb = propIntelProfilesByName["pskr"].DigitalFloorDb
				}
			}
		}
	}
	if e1 != nil {
		out.Warnings = append(out.Warnings, e1.Error())
	} else {
		if out.Context.GeneratedAt == 0 {
			out.Context.GeneratedAt, out.Context.FeedLagSeconds, out.Context.Area = conds.GeneratedAt, conds.FeedLagSeconds, conds.Area
		}
		for i := range conds.Bands {
			b := &conds.Bands[i]
			r := get(b.Band)
			r.VsNormal, r.Level, r.SpotsPerMin = r2(b.ActivityRatio), b.ActivityLevel, r2(b.SpotsPerMinute)
		}
	}
	for b, r := range rows {
		if why, ok := modeExcludedBands[mode][b]; ok {
			out.Excluded = append(out.Excluded, why)
			continue
		}
		bonus := 0.0
		if comparableLevel(r.Level) && r.VsNormal > 0 {
			bonus = math.Max(-2, math.Min(2, math.Log2(r.VsNormal)))
		}
		sort.Slice(r.OpenRegions, func(i, j int) bool { return regionRank(r.OpenRegions[i]) < regionRank(r.OpenRegions[j]) })
		r.Score = r2(float64(len(r.OpenRegions)) + bonus)
		out.Bands = append(out.Bands, *r)
	}
	sort.Slice(out.Bands, func(i, j int) bool {
		a, b := out.Bands[i], out.Bands[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.LiveReports != b.LiveReports {
			return a.LiveReports > b.LiveReports
		}
		return bandRank(a.Band) < bandRank(b.Band)
	})
	for i := range out.Bands {
		out.Bands[i].Rank = i + 1
		if note, ok := mcpModeBandNotes[mode][out.Bands[i].Band]; ok && i < 5 {
			out.Notes = append(out.Notes, note)
		}
	}
	sort.Strings(out.Excluded)
	if out.Bands == nil {
		out.Bands = []mcpRankRow{}
	}
	out.Summary = rankSummary(qth, mode, out.Bands, out.Context.FeedLagSeconds)
	if len(out.Excluded) > 0 {
		out.Summary += " Left out: " + strings.Join(out.Excluded, "; ") + "."
	}
	if len(out.Notes) > 0 {
		out.Summary += " Note: " + strings.Join(out.Notes, "; ") + "."
	}
	return out, nil
}

func rankSummary(qth, mode string, rows []mcpRankRow, lag int64) string {
	var parts []string
	for _, r := range rows {
		if len(parts) == 3 || (len(r.OpenRegions) == 0 && r.Score <= 0) {
			break
		}
		s := r.Band
		if len(r.OpenRegions) > 0 {
			s += " (open to " + strings.Join(r.OpenRegions, " ")
		} else {
			s += " (no region open"
		}
		if comparableLevel(r.Level) {
			s += ", " + fmtRatio(r.VsNormal) + " normal"
		}
		parts = append(parts, s+")")
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%s, %s: no band is open from here right now (ranked by all reports).%s", qth, strings.ToUpper(mode), feedNote(lag))
	}
	return fmt.Sprintf("%s, best bands for %s: %s. The figures vs normal compare all reports.%s", qth, strings.ToUpper(mode), strings.Join(parts, ", "), feedNote(lag))
}

func registerMCPCompareTools(s *mcp.Server) {
	mcpAddTool(s, "compare_areas", "Compare areas",
		"Compares 2 to 5 grid squares (or callsigns) side by side: per band, each area's activity vs its own normal, spots per minute and reach, and which area is furthest above its normal. It compares all reports in each area, so more operators also raise a figure.",
		mcpCompareAreas)
	mcpAddTool(s, "rank_bands", "Rank bands for a mode",
		"Ranks the bands for one mode (ssb, cw, ft8) from the operator's area: how many far-end regions are open for that mode now, weighted by the band's activity (all reports) vs its normal. No feed reports phone, so with mode=ssb a region counts as SSB-open when the strongest FT8/FT4 report on the path reaches 0 dB SNR (WSPR: 10 dB at 100 W). Use it for 'which band for phone now?'.",
		mcpRankBands)
}
