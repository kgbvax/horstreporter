package main

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"horstreporter/internal/maidenhead"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpTestSession connects an in-memory MCP client to a fresh server.
func mcpTestSession(t *testing.T, defaultQTH string) *mcp.ClientSession {
	t.Helper()
	prev := mcpDefaultQTH
	mcpDefaultQTH = defaultQTH
	t.Cleanup(func() { mcpDefaultQTH = prev })
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := newMCPServer().Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { cs.Close(); ss.Close() })
	return cs
}

func mcpCall(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (*mcp.CallToolResult, map[string]any) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", name, err)
	}
	var out map[string]any
	if !res.IsError && res.StructuredContent != nil {
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s: structured content: %v", name, err)
		}
	}
	return res, out
}

func mcpErrText(res *mcp.CallToolResult) string {
	var sb strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			sb.WriteString(tc.Text)
		}
	}
	return sb.String()
}

func mcpTestHistory(now int64) []MQTTMessage {
	return []MQTTMessage{
		{T: now - 300, SC: "DL9ET", SL: "JO32WE", RC: "K1ABC", RL: "FN42AA", B: "20m", MD: "FT8", RP: -12},
		{T: now - 200, SC: "DL9ET", SL: "JO32WE", RC: "K1ABC", RL: "FN42AA", B: "20m", MD: "FT8", RP: -5},
		{T: now - 100, SC: "DL9ET", SL: "JO32WE", RC: "VK2XYZ", RL: "QF56AA", B: "20m", MD: "FT8", RP: -20},
		{T: now - 150, SC: "G4ABC", SL: "IO91AA", RC: "DL1AAA", RL: "JO32AB", B: "40m", MD: "FT8", RP: 3},
		// RBN stores the skimmer (reporter) first: SC is the receiver.
		{T: now - 60, SC: "W3LPL", SL: "FM19AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "CW", RP: 18, Source: "rbn"},
		// Outside the window.
		{T: now - 3600, SC: "DL9ET", SL: "JO32WE", RC: "JA1AAA", RL: "PM95AA", B: "15m", MD: "FT8", RP: 0},
	}
}

func TestMCPListsToolsResourcesPrompts(t *testing.T) {
	cs := mcpTestSession(t, "")
	ctx := context.Background()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"band_conditions", "path_conditions", "whats_unusual", "today_vs_typical", "band_timeline",
		"seasonal_pattern", "compare_areas", "rank_bands", "who_heard", "area_heard", "square_details", "feed_status", "geomagnetic_index", "chase_check"}
	got := map[string]*mcp.Tool{}
	for _, tl := range tools.Tools {
		got[tl.Name] = tl
	}
	for _, n := range want {
		tl := got[n]
		if tl == nil {
			t.Errorf("tool %s missing", n)
			continue
		}
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Errorf("tool %s is not marked read-only", n)
		}
		if tl.OutputSchema == nil {
			t.Errorf("tool %s has no output schema", n)
		}
	}
	if tl := got["chase_check"]; tl != nil {
		if strings.Contains(tl.Description, "provisional") {
			t.Error("chase_check still calls its figures provisional")
		}
		for _, s := range []string{"next 30 minutes", "at least 5 reports", "1 to 4 reports", "no promise", "estimates without a test", "not_confirmed"} {
			if !strings.Contains(tl.Description, s) {
				t.Errorf("the description of chase_check lacks %q", s)
			}
		}
	}
	if len(tools.Tools) != len(want) {
		t.Errorf("got %d tools, want %d", len(tools.Tools), len(want))
	}
	res, err := cs.ListResources(ctx, nil)
	if err != nil || len(res.Resources) != 3 {
		t.Fatalf("resources: %v, %d", err, len(res.Resources))
	}
	rr, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "horstreporter://reference/regions"})
	if err != nil || !strings.Contains(rr.Contents[0].Text, "\"KH6\"") {
		t.Fatalf("regions resource: %v %+v", err, rr)
	}
	p, err := cs.GetPrompt(ctx, &mcp.GetPromptParams{Name: "should_i_get_on_the_air", Arguments: map[string]string{"qth": "JO32", "mode": "cw"}})
	if err != nil {
		t.Fatal(err)
	}
	text := p.Messages[0].Content.(*mcp.TextContent).Text
	if !strings.Contains(text, "I operate cw from JO32") || !strings.Contains(text, "rank_bands for JO32 with mode cw") {
		t.Errorf("prompt text: %s", text)
	}
}

func TestMCPQTHRequiredWithoutDefault(t *testing.T) {
	cs := mcpTestSession(t, "")
	res, _ := mcpCall(t, cs, "band_conditions", map[string]any{})
	if !res.IsError || !strings.Contains(mcpErrText(res), "qth is required") {
		t.Fatalf("want qth error, got %+v", res)
	}
}

// Every tool must answer (or fail cleanly) without Postgres, and every
// answer must validate against its own output schema.
func TestMCPToolsAnswerWithoutPostgres(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, mcpTestHistory(now))
	cs := mcpTestSession(t, "JO32")

	ok := []struct {
		name string
		args map[string]any
	}{
		{"band_conditions", map[string]any{}},
		{"path_conditions", map[string]any{"band": "20m"}},
		{"whats_unusual", map[string]any{}},
		{"band_timeline", map[string]any{"band": "20m"}},
		{"rank_bands", map[string]any{"mode": "cw"}},
		{"compare_areas", map[string]any{"qths": []string{"JO32", "FN42"}}},
		{"who_heard", map[string]any{"callsign": "dl9et"}},
		{"area_heard", map[string]any{}},
		{"square_details", map[string]any{"locator": "FN42"}},
		{"feed_status", map[string]any{}},
		{"geomagnetic_index", map[string]any{"days": 7}},
		{"chase_check", map[string]any{"calls": []map[string]any{{"call": "DL9ET", "band": "20m"}, {"call": "K1ABC", "band": "20m", "locator": "FN42"}}}},
	}
	for _, c := range ok {
		res, out := mcpCall(t, cs, c.name, c.args)
		if res.IsError {
			t.Errorf("%s: error: %s", c.name, mcpErrText(res))
			continue
		}
		if s, _ := out["summary"].(string); s == "" {
			t.Errorf("%s: empty summary: %v", c.name, out)
		}
	}
	// The Almanac needs Postgres: a clean tool error, not a crash.
	for _, name := range []string{"today_vs_typical", "seasonal_pattern"} {
		res, _ := mcpCall(t, cs, name, map[string]any{"band": "20m", "region": "NA"})
		if !res.IsError {
			t.Errorf("%s: want an error without Postgres", name)
		}
	}
	res, _ := mcpCall(t, cs, "band_timeline", map[string]any{"band": "11m"})
	if !res.IsError || !strings.Contains(mcpErrText(res), "unknown band") {
		t.Errorf("band_timeline bad band: %+v", res)
	}
	res, _ = mcpCall(t, cs, "compare_areas", map[string]any{"qths": []string{"JO32"}})
	if !res.IsError {
		t.Errorf("compare_areas with one qth must fail")
	}
}

func TestMCPWhoHeardSwapsReporterFirstSources(t *testing.T) {
	now := time.Now().Unix()
	rows, loc, _, total := whoHeardScan(mcpTestHistory(now), "DL9ET", "", now-15*60, now)
	if total != 4 {
		t.Fatalf("total %d, want 4 (3 PSKReporter + 1 RBN, one outside the window)", total)
	}
	if loc != "JO32WE" {
		t.Errorf("sender locator %q", loc)
	}
	k := rows["K1ABC|20m"]
	if k == nil || k.Reports != 2 || k.BestSNR != -5 || k.Locator != "FN42AA" || k.Source != "mqtt" {
		t.Errorf("K1ABC row: %+v", k)
	}
	w := rows["W3LPL|20m"]
	if w == nil || w.Source != "rbn" || w.Locator != "FM19AA" || w.BestSNR != 18 {
		t.Errorf("RBN skimmer must be the receiver: %+v", w)
	}
	if rows["DL1AAA|40m"] != nil {
		t.Errorf("G4ABC's report must not count for DL9ET")
	}
	rows, _, _, total = whoHeardScan(mcpTestHistory(now), "dl9et", "40m", now-15*60, now)
	if total != 0 || len(rows) != 0 {
		t.Errorf("band filter: %d %v", total, rows)
	}
}

func TestMCPWhoHeardOutput(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, mcpTestHistory(now))
	out, err := mcpWhoHeard(context.Background(), mcpWhoHeardIn{Callsign: "DL9ET", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if out.Receivers != 3 || !out.Truncated || len(out.HeardBy) != 2 {
		t.Fatalf("receivers %d truncated %v rows %d", out.Receivers, out.Truncated, len(out.HeardBy))
	}
	if out.HeardBy[0].Receiver != "VK2XYZ" || out.HeardBy[0].Region != "OC" && out.HeardBy[0].Region != "VK" {
		t.Errorf("farthest first: %+v", out.HeardBy[0])
	}
	if len(out.Bands) != 1 || out.Bands[0].Band != "20m" || out.Bands[0].Receivers != 3 {
		t.Errorf("bands: %+v", out.Bands)
	}
	if !strings.Contains(out.Summary, "DL9ET heard by 3 stations") {
		t.Errorf("summary: %s", out.Summary)
	}
}

// An empty who_heard answer must not read as "off the air": phone stations never
// appear in the feeds, so it points to path_conditions.
func TestMCPWhoHeardEmptyPointsToPathConditions(t *testing.T) {
	s := whoHeardSummary(mcpWhoHeardOut{Callsign: "SX5P", WindowMinutes: 60})
	for _, want := range []string{"Nobody reported SX5P", "SSB", "path_conditions"} {
		if !strings.Contains(s, want) {
			t.Errorf("summary %q lacks %q", s, want)
		}
	}
}

// who_heard reads a zero-copy view while ingest appends (run with -race).
func TestMCPWhoHeardConcurrentWithIngest(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, mcpTestHistory(now))
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			hub.Lock()
			hub.history = append(hub.history, MQTTMessage{T: now, SC: "DL9ET", SL: "JO32WE", RC: "N0CALL", RL: "EN34AA", B: "20m", MD: "FT8"})
			hub.Unlock()
		}
	}()
	for i := 0; i < 20; i++ {
		if _, err := mcpWhoHeard(context.Background(), mcpWhoHeardIn{Callsign: "DL9ET"}); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}

func TestSeasonWindows(t *testing.T) {
	var n, m [almanacSlotsPerDay]uint8
	for s := range m {
		m[s] = 20
	}
	for s := 26; s < 30; s++ { // 13:00-15:00
		n[s] = 15
	}
	n[46], n[47] = 12, 11 // 23:00-24:00
	m[10], n[10] = 3, 3   // too few days to count
	wins, peak, share := seasonWindows(&n, &m, 8)
	if strings.Join(wins, ",") != "13:00-15:00,23:00-00:00" {
		t.Errorf("windows %v", wins)
	}
	if peak != 26 || share != 0.75 {
		t.Errorf("peak %d share %v", peak, share)
	}
}

func TestTrendDirection(t *testing.T) {
	cases := map[string][]int{
		"rising":          {1, 1, 1, 1, 1, 1, 3, 3, 3, 3, 3, 3},
		"falling":         {4, 4, 4, 4, 4, 4, 1, 1, 1, 1, 1, 1},
		"flat":            {2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2},
		"too_few_reports": {0, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0},
	}
	for want, tr := range cases {
		if got := trendDirection(tr); got != want {
			t.Errorf("%v: got %s want %s", tr, got, want)
		}
	}
}

func TestBandRowsAndSummary(t *testing.T) {
	resp := &dxConditionsResponse{Bands: []dxBandCondition{
		{Band: "40m", ActivityRatio: 0.41, ActivityLevel: activityLevelBelow},
		{Band: "20m", ActivityRatio: 2.345, ActivityLevel: activityLevelAbove, P90DistanceKm: 6123.6},
		{Band: "15m", ActivityRatio: 1.0, ActivityLevel: activityLevelNormal},
		{Band: "10m", ActivityLevel: activityLevelLowSample},
	}}
	rows := bandRowsFrom(resp)
	if rows[0].Band != "40m" || rows[1].Band != "20m" || rows[1].VsNormal != 2.35 || rows[1].P90Km != 6124 {
		t.Fatalf("rows: %+v", rows)
	}
	s := bandConditionsSummary("JO32", 20, rows, 900)
	for _, want := range []string{"above 20m 2.4x", "normal 15m", "below 40m 0.4x", "15 min late"} {
		if !strings.Contains(s, want) {
			t.Errorf("summary %q lacks %q", s, want)
		}
	}
}

func TestFilterPathRowsAndRatio(t *testing.T) {
	exp, live := 10.0, 25
	z := &propIntelV2Atypical{ZScore: 3.21}
	resp := &propIntelV2Response{Cells: []propIntelV2Cell{
		{Band: "20m", Region: "NA", SpotCount: 30, ExpectedSpots: &live, Expected: &exp, Open: true, Atypical: z},
		{Band: "20m", Region: "EU", SpotCount: 4},
		{Band: "40m", Region: "NA", SpotCount: 2},
	}}
	rows := filterPathRows(resp, "20M", "")
	if len(rows) != 2 || rows[0].Region != "EU" || rows[1].Region != "NA" {
		t.Fatalf("rows: %+v", rows)
	}
	na := rows[1]
	if na.Live != 25 || *na.VsNormal != 2.5 || *na.Z != 3.2 {
		t.Errorf("NA row: %+v", na)
	}
	if rows[0].VsNormal != nil {
		t.Errorf("no expected -> no ratio")
	}
	if s := pathSummary("JO32", rows, 0); !strings.Contains(s, "20m NA 2.5x") {
		t.Errorf("summary: %s", s)
	}
}

// rank_bands must not offer SSB on 30m, and must flag 60m SSB as restricted.
func TestMCPRankBandsSSBExcludesNonPhoneBands(t *testing.T) {
	now := time.Now().Unix()
	var h []MQTTMessage
	for i := 0; i < 30; i++ {
		for _, b := range []string{"30m", "60m", "20m"} {
			h = append(h, MQTTMessage{T: now - int64(i*10), SC: "DL9ET", SL: "JO32WE", RC: "K1ABC", RL: "FN42AA", B: b, MD: "FT8", RP: 10})
		}
	}
	withHubHistory(t, h)
	mcpDefaultQTH = "JO32"
	t.Cleanup(func() { mcpDefaultQTH = "" })
	for _, mode := range []string{"ssb", "ft8"} {
		out, err := mcpRankBands(context.Background(), mcpRankIn{Mode: mode})
		if err != nil {
			t.Fatal(err)
		}
		has30 := false
		for _, r := range out.Bands {
			if r.Band == "30m" {
				has30 = true
			}
		}
		if mode == "ssb" {
			if has30 || len(out.Excluded) != 1 || !strings.Contains(out.Summary, "Left out: 30m") {
				t.Errorf("ssb: 30m listed=%v excluded=%v summary=%q", has30, out.Excluded, out.Summary)
			}
			if len(out.Notes) != 1 || !strings.HasPrefix(out.Notes[0], "60m") {
				t.Errorf("ssb: want the 60m note, got %v", out.Notes)
			}
		} else if !has30 || len(out.Excluded) != 0 || len(out.Notes) != 0 {
			t.Errorf("ft8: 30m listed=%v excluded=%v notes=%v", has30, out.Excluded, out.Notes)
		}
	}
}

// The SSB/CW verdicts carry the numbers they were derived from.
func TestMCPModeVerdictsAreTransparent(t *testing.T) {
	now := time.Now().Unix()
	var h []MQTTMessage
	for i := 0; i < 6; i++ {
		// JO32 heard in NA at 0 dB: exactly the pskr SSB floor (0 dB).
		h = append(h, MQTTMessage{T: now - int64(30+i*20), SC: "DL9ET", SL: "JO32WE", RC: "K1ABC", RL: "FN42AA", B: "20m", MD: "FT8", RP: 0})
	}
	withHubHistory(t, h)
	cs := mcpTestSession(t, "JO32")

	path := func(args map[string]any) map[string]any {
		t.Helper()
		res, out := mcpCall(t, cs, "path_conditions", args)
		if res.IsError {
			t.Fatalf("path_conditions: %s", mcpErrText(res))
		}
		if _, ok := out["mode_rule"]; ok {
			t.Errorf("mode_rule is back in the answer; the rules belong in the glossary")
		}
		for _, p := range out["paths"].([]any) {
			row := p.(map[string]any)
			if row["band"] == "20m" && row["region"] == "NA" {
				return row
			}
		}
		t.Fatalf("no 20m NA path in %v", out["paths"])
		return nil
	}
	ev := func(row map[string]any) map[string]any {
		t.Helper()
		e := row["evidence"].([]any)
		if len(e) != 1 {
			t.Fatalf("evidence %v", e)
		}
		return e[0].(map[string]any)
	}

	row := path(map[string]any{"band": "20m"})
	e := ev(row)
	if row["ssb"] != true || e["best_snr_db"] != 0.0 || e["ssb_floor_db"] != 0.0 || e["cw_floor_db"] != -18.0 || e["basis"] != "snr_floor" || e["unknown_power"] != true {
		t.Errorf("default floors: row %v evidence %v", row, e)
	}
	// An own SSB floor above the best report closes the path for SSB and is echoed.
	row = path(map[string]any{"band": "20m", "ssb_min_db": 5})
	e = ev(row)
	if row["ssb"] != false || row["cw"] != true || e["ssb_floor_db"] != 5.0 {
		t.Errorf("override: row %v evidence %v", row, e)
	}

	rr, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "horstreporter://reference/glossary"})
	if err != nil {
		t.Fatal(err)
	}
	g := rr.Contents[0].Text
	for _, want := range []string{"SSB-viable at >= 0 dB", "CW-viable at >= -12 dB", ">= 55%", "rbn: best report SNR >= SSB n/a / CW 8 dB", "scaled to 100 W", "- chase_check: ", "at least 5 reports", "figure.basis"} {
		if !strings.Contains(g, want) {
			t.Errorf("glossary lacks %q", want)
		}
	}
}

func TestBandModeFieldsInRows(t *testing.T) {
	resp := &dxConditionsResponse{Bands: []dxBandCondition{
		{Band: "20m", ActivityLevel: activityLevelNormal, Mode: "ssb", SSBViableShare: 0.61, CWViableShare: 0.9, Recommendation: "Try DX on SSB"},
		{Band: "40m", ActivityLevel: activityLevelNormal, Mode: "cw", SSBViableShare: 0.2, CWViableShare: 0.7},
	}}
	rows := bandRowsFrom(resp)
	if rows[1].Mode != "ssb" || rows[1].SSBShare != 0.61 || rows[1].Advice != "Try DX on SSB" {
		t.Errorf("20m row %+v", rows[1])
	}
	s := bandConditionsSummary("JO32", 20, rows, 0)
	for _, want := range []string{"Strong enough for SSB: 20m (61% of reports >= 0 dB)", "Strong enough for CW: 40m (70% >= -12 dB)"} {
		if !strings.Contains(s, want) {
			t.Errorf("summary %q lacks %q", s, want)
		}
	}
	if bandShareOf(3, 4) != 0.75 || bandShareOf(1, 0) != 0 {
		t.Error("bandShareOf")
	}
	if classifyMode(55, 0, 100) != "ssb" || classifyMode(54, 55, 100) != "cw" || classifyMode(0, 0, 3) != "digital" {
		t.Error("classifyMode thresholds changed")
	}
}

// today_vs_typical gives the same state and judgment as /api/almanac.
func TestMCPTodayFacts(t *testing.T) {
	now := aggTestNow.Unix()
	// 20m to NA came on each of the last days and opens in 30 minutes; 17m to
	// NA is usually open now and has no report.
	setup := func(t *testing.T) *almanacService {
		src := steadyFactsSource(now, map[propIntelCellKey]int64{cellKey("20m", "NA"): 17, cellKey("17m", "NA"): 17}, 40, true)
		withFacts(t, src)
		withHubHistory(t, liveReports(now, 30, "20m"))
		f := populatedAggWorld()
		win := almanacWindowFor(now)
		for d := win.Start; d < win.Today; d++ {
			for s := 20; s < 36; s++ {
				f.add("JO32", "17m", "NA", d, s, 3)
				if s >= 26 && d >= win.Start+24 {
					f.add("JO32", "20m", "NA", d, s, 3)
				}
			}
		}
		svc, _, _ := newTestAlmanacService(f)
		svc.queryTimeout = 5 * time.Second
		withAlmanacSvc(t, svc)
		return svc
	}
	rows := func(out mcpTodayOut) map[string]mcpTodayRow {
		m := map[string]mcpTodayRow{}
		for _, r := range out.Openings {
			m[r.Band+" "+r.Region] = r
		}
		return m
	}

	t.Run("facts", func(t *testing.T) {
		svc := setup(t)
		saved := fromHereWait
		t.Cleanup(func() { fromHereWait = saved })
		fromHereWait = 0 // the handler alone would answer pending
		out, err := mcpTodayVsTypical(context.Background(), mcpTodayIn{QTH: "JO32"})
		if err != nil {
			t.Fatal(err)
		}
		r := rows(out)
		if g := r["17m NA"]; g.State != almanacStateNotOpen || g.OpenNow || g.Judgment != "" {
			t.Errorf("17m NA: %+v", g)
		}
		if g := r["20m NA"]; g.State != almanacStateOpen || !g.OpenNow || g.Judgment != almanacLikely || g.BandVsNormal == nil || *g.BandVsNormal != 1.65 || *g.DaysOnTime != 5 {
			t.Errorf("20m NA: %+v", g)
		}
		for _, want := range []string{"17m NA (usual 30 of 30 days, not open today)", "20m NA at 13:00 UTC (already open, likely today)"} {
			if !strings.Contains(out.Summary, want) {
				t.Errorf("summary %q lacks %q", out.Summary, want)
			}
		}
		for _, w := range out.Warnings {
			if strings.Contains(w, "judgment") {
				t.Errorf("warning %q", w)
			}
		}
		var web almanacResponse
		if err := json.Unmarshal(almanacGet(svc, "JO32").Body.Bytes(), &web); err != nil {
			t.Fatal(err)
		}
		for _, e := range web.Agenda {
			if g := r[e.Band+" "+e.Region]; e.Today == nil || g.State != e.Today.State || g.Judgment != e.Today.Judgment || g.Reason != e.Today.Reason {
				t.Errorf("web %+v, assistant %+v", e.Today, g)
			}
		}
	})
	t.Run("minimum signal", func(t *testing.T) {
		setup(t)
		floor := 0
		out, err := mcpTodayVsTypical(context.Background(), mcpTodayIn{QTH: "JO32", MinSNR: &floor})
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Warnings) > 0 && strings.Contains(strings.Join(out.Warnings, " "), "no state") {
			t.Errorf("warnings %v", out.Warnings)
		}
		// The reports of the test have −5 dB: the state counts none of them,
		// and the judgment counts them all.
		judged := false
		for _, r := range out.Openings {
			if r.State == almanacStateOpen {
				t.Errorf("open at the floor: %+v", r)
			}
			judged = judged || r.Judgment != ""
		}
		if w := strings.Join(out.Warnings, " "); !strings.Contains(w, "count all reports") {
			t.Errorf("warnings %q", w)
		}
		if judged != strings.Contains(out.Summary, "(any signal)") {
			t.Errorf("summary %q", out.Summary)
		}
		if got := todayWords(mcpTodayRow{Judgment: almanacLikely}, true); !slices.Equal(got, []string{"likely today (any signal)"}) {
			t.Errorf("words %v", got)
		}
	})
	t.Run("late feed", func(t *testing.T) {
		setup(t)
		feedArrivals(&pskrFeedLag, now-2, 500, 700, 700)
		out, err := mcpTodayVsTypical(context.Background(), mcpTodayIn{QTH: "JO32"})
		if err != nil {
			t.Fatal(err)
		}
		if w := strings.Join(out.Warnings, " "); !strings.Contains(w, "feed is 12 minutes late") {
			t.Errorf("warnings %q", w)
		}
		raw, _ := json.Marshal(out.Openings)
		for _, field := range []string{`"state"`, "band_vs_normal", "days_", "judgment"} {
			if len(out.Openings) == 0 || strings.Contains(string(raw), field) {
				t.Errorf("%s in %s", field, raw)
			}
		}
	})
}

// Each band names what its figure compares, and the figure is the one of that
// meaning. rank_bands and compare_areas keep all reports for every band.
func TestMCPBandMeaning(t *testing.T) {
	now := time.Now().Unix()
	withStationWord(t, now, false)
	// 20m gets live reports too, and FN31 a baseline, but no station history.
	history := seededHotBandsHistory(now)
	for _, m := range history[:len(history):len(history)] {
		m.B = "20m"
		history = append(history, m)
	}
	withHubHistory(t, history)
	resetAreaIndex(t)
	fn31, _ := maidenhead.ClusterAnchor("FN31")
	dxBaseline.mu.Lock()
	for _, anchor := range []string{"JN68", fn31} {
		for _, band := range []string{"15m", "20m"} {
			for slot := 0; slot < SlotsOfDay; slot++ {
				dxBaseline.clusterBuckets[baselineClusterKey(anchor, band, slot, 3, 0)] = &baselineBucket{Band: band, SlotOfDay: slot, DistanceTier: 3, Count: 2000}
			}
		}
	}
	dxBaseline.mu.Unlock()
	cs := mcpTestSession(t, "")
	qth := map[string]any{"qth": "JO62"}
	places := map[string]any{"qths": []string{"JO62", "FN31"}}
	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		res, out := mcpCall(t, cs, tool, args)
		if res.IsError {
			t.Fatalf("%s: %s", tool, mcpErrText(res))
		}
		return out
	}
	rowsOf := func(out map[string]any) map[string]map[string]any {
		rows := map[string]map[string]any{}
		for _, r := range out["bands"].([]any) {
			row := r.(map[string]any)
			rows[row["band"].(string)] = row
		}
		return rows
	}
	offRows := rowsOf(call("band_conditions", qth))
	for band, row := range offRows {
		if _, ok := row["meaning"]; ok {
			t.Errorf("switch off: %s has a meaning", band)
		}
	}
	for area, meaning := range map[string]string{"JN68": stationMeaningPerStation, fn31: stationMeaningAllReports} {
		if e := stationEntryFor(stationBandsFor(true, area, now), "20m"); e.Meaning != meaning {
			t.Fatalf("20m in %s: %+v, want %s", area, e, meaning)
		}
	}
	offRank, offCompare := call("rank_bands", qth), call("compare_areas", places)

	stationWordOn = true
	out := call("band_conditions", qth)
	rows := rowsOf(out)
	if r := rows["20m"]; r["meaning"] != "per_station" || r["level"] != "below" || r["vs_normal"] != 0.5 || r["stations_note"] != "more" {
		t.Errorf("20m: %v", r)
	}
	if r := rows["15m"]; r["meaning"] != "all_reports" || r["meaning_reason"] != "few_stations" ||
		r["vs_normal"] != offRows["15m"]["vs_normal"] || r["level"] != offRows["15m"]["level"] {
		t.Errorf("15m: %v, switch off %v", r, offRows["15m"])
	}
	if r := rows["80m"]; offRows["80m"] != nil || r["level"] != "weak" || r["vs_normal"] != 0.0 {
		t.Errorf("80m needs a row of its own: %v, switch off %v", r, offRows["80m"])
	}
	for _, want := range []string{"below 20m 0.5x", "weak 80m", "Reports per station (last 30 min): 80m, 20m.", "15m (few_stations)"} {
		if sum := out["summary"].(string); !strings.Contains(sum, want) {
			t.Errorf("summary %q lacks %q", sum, want)
		}
	}

	quiet := map[string]map[string]any{}
	for _, i := range call("whats_unusual", qth)["items"].([]any) {
		it := i.(map[string]any)
		if it["kind"] == "band_busy" && it["meaning"] == "per_station" {
			t.Errorf("no band has more reports per station: %v", it)
		}
		if it["kind"] == "band_quiet" {
			quiet[it["band"].(string)] = it
		}
	}
	if it := quiet["20m"]; it["meaning"] != "per_station" || it["vs_normal"] != 0.5 || !strings.Contains(it["reason"].(string), "reports per station") {
		t.Errorf("20m item: %v", it)
	}
	if it := quiet["80m"]; it["meaning"] != "per_station" || !strings.Contains(it["reason"].(string), "weak") {
		t.Errorf("80m item: %v", it)
	}

	generatedAt := regexp.MustCompile(`"generated_at":\d+,?`)
	for tool, off := range map[string]map[string]any{"rank_bands": offRank, "compare_areas": offCompare} {
		args := qth
		if tool == "compare_areas" {
			args = places
		}
		on := call(tool, args)
		// The clock can pass to the next second between the two answers.
		noTime := func(answer map[string]any) string {
			return generatedAt.ReplaceAllString(mustJSON(t, answer), "")
		}
		if a, b := noTime(off), noTime(on); a != b {
			t.Errorf("%s changed with the switch:\n%s\n%s", tool, a, b)
		}
		if !strings.Contains(on["summary"].(string), "all reports") {
			t.Errorf("%s summary does not name all reports: %s", tool, on["summary"])
		}
	}
}

// AE9: a missing path is usually open, so no answer calls it closed.
func TestNoShowItemsNeverSayClosed(t *testing.T) {
	n := &noShowResponse{State: noShowUncertain, Paths: noShowPaths{Missing: []noShowBand{{Band: "20m", Regions: []noShowPath{
		{Region: "NA", Usual: 40, Closed: true}, {Region: "JA", Live: 2, Usual: 30}}}}}}
	items := noShowItems(n)
	if len(items) != 1 {
		t.Fatalf("items: %+v", items)
	}
	got := items[0].Reason
	for _, want := range []string{"North America (no reports, usual 40, the beacons fail too)", "Japan (2 reports, usual 30, far below usual)"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "closed") {
		t.Errorf("calls a usual path closed: %q", got)
	}
}

// A sign with no path missing at the moment still needs a reason in the list.
func TestNoShowItemsNameTheGapOfAHeldSign(t *testing.T) {
	items := noShowItems(&noShowResponse{State: noShowClear, Sign: true, GapUntil: unixAt(noShowTestDay, 18, 0)})
	if len(items) != 1 || items[0].Kind != "path_missing" || !strings.Contains(items[0].Reason, "until 18:00 UTC") {
		t.Errorf("items: %+v", items)
	}
}
