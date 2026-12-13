package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// mcpChaseHistory: JO32 reaches NA on 20m at 0 dB (the pskr SSB floor, so
// the 20m NA path is SSB- and CW-open); W1AW calls CQ on 20m CW and two RBN
// skimmers hear it, one near JO32 (JO31) and one in the US.
func mcpChaseHistory(now int64) []MQTTMessage {
	var h []MQTTMessage
	for i := 0; i < 6; i++ {
		h = append(h, MQTTMessage{T: now - int64(30+i*20), SC: "DL9ET", SL: "JO32WE", RC: "K1ABC", RL: "FN42AA", B: "20m", MD: "FT8", RP: 0})
	}
	// RBN stores the skimmer (reporter) first: SC is the receiver.
	h = append(h,
		MQTTMessage{T: now - 120, SC: "DK0TE", SL: "JO31AA", RC: "W1AW", RL: "FN31PR", B: "20m", MD: "CW", RP: 15, Source: "rbn"},
		MQTTMessage{T: now - 60, SC: "W3LPL", SL: "FM19AA", RC: "W1AW", RL: "FN31PR", B: "20m", MD: "CW", RP: 25, Source: "rbn"},
		MQTTMessage{T: now - 90, SC: "DK0TE", SL: "JO31AA", RC: "W1AW", RL: "FN31PR", B: "20m", MD: "CW", RP: 9, Source: "rbn"},
	)
	return h
}

func chaseStationByCall(t *testing.T, out mcpChaseOut, call, band string) mcpChaseStation {
	t.Helper()
	for _, s := range out.Stations {
		if s.Call == call && s.Band == band {
			return s
		}
	}
	t.Fatalf("no station %s %q in %+v", call, band, out.Stations)
	return mcpChaseStation{}
}

func TestMCPChaseCheck(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, mcpChaseHistory(now))
	mcpDefaultQTH = "JO32"
	t.Cleanup(func() { mcpDefaultQTH = "" })

	out, err := mcpChaseCheck(context.Background(), mcpChaseIn{Calls: []mcpChaseCallIn{
		{Call: "w1aw"}, {Call: "VE3XYZ"}, {Call: "VE3XYZ", Band: "40m"}, {Call: "Q1ZZZ"}, {Call: "W1AW"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Stations) != 4 {
		t.Fatalf("duplicates must collapse: %d stations", len(out.Stations))
	}
	if out.Context.WindowMinutes != mcpChaseDefaultMinutes || !strings.Contains(out.Note, "tune for it") || out.ModeRule == "" {
		t.Errorf("envelope: %+v note %q", out.Context, out.Note)
	}

	// A heard CW station: activity, near receivers, region from its locator,
	// and the 20m NA path verdict.
	w := chaseStationByCall(t, out, "W1AW", "")
	if w.Status != chaseStatusHeard || w.Heard == nil {
		t.Fatalf("W1AW: %+v", w)
	}
	h := w.Heard
	if h.Reports != 3 || h.Receivers != 2 || h.NearReceivers != 1 || h.BestNearSNR == nil || *h.BestNearSNR != 15 || h.BestNearMode != "CW" {
		t.Errorf("W1AW heard: %+v", h)
	}
	if len(h.Bands) != 1 || h.Bands[0].Band != "20m" || strings.Join(h.Bands[0].Modes, ",") != "CW" || h.Bands[0].BestSNR != 25 || h.LastAgeSec < 55 || h.LastAgeSec > 70 {
		t.Errorf("W1AW bands: %+v age %d", h.Bands, h.LastAgeSec)
	}
	if w.Entity != "United States" || w.Region != "NA" || w.RegionFrom != "locator" || w.Locator != "FN31PR" {
		t.Errorf("W1AW place: %+v", w)
	}
	if len(w.Paths) != 1 || w.Paths[0].Band != "20m" || !w.Paths[0].SSB || !w.Paths[0].CW || len(w.Paths[0].Evidence) != 1 {
		t.Fatalf("W1AW paths: %+v", w.Paths)
	}
	if e := w.Paths[0].Evidence[0]; e.SSBFloorDb == nil || *e.SSBFloorDb != 0 || e.BestSNRDb == nil || *e.BestSNRDb != 0 {
		t.Errorf("W1AW evidence must be path_conditions': %+v", e)
	}
	for _, want := range []string{"Heard on 20m CW", "by 2 receivers", "1 near you, best 15 dB CW", "Path from here to NA: 20m SSB and CW open"} {
		if !strings.Contains(w.Verdict, want) {
			t.Errorf("W1AW verdict %q lacks %q", w.Verdict, want)
		}
	}

	// Not heard, but the path to its region is SSB-open: tune for it.
	v := chaseStationByCall(t, out, "VE3XYZ", "")
	if v.Status != chaseStatusTuneForIt || v.Heard != nil || v.Region != "NA" || v.RegionFrom != "dxcc" || v.Entity != "Canada" {
		t.Errorf("VE3XYZ: %+v", v)
	}
	if len(v.Paths) != 1 || v.Paths[0].Band != "20m" || !v.Paths[0].SSB {
		t.Errorf("VE3XYZ paths: %+v", v.Paths)
	}
	for _, want := range []string{"Not in the feeds for 30 min", "SSB-open on 20m", "tune for it"} {
		if !strings.Contains(v.Verdict, want) {
			t.Errorf("VE3XYZ verdict %q lacks %q", v.Verdict, want)
		}
	}
	// The same station on a band with no path from here.
	v40 := chaseStationByCall(t, out, "VE3XYZ", "40m")
	if v40.Status != chaseStatusNoPath || len(v40.Paths) != 0 || !strings.Contains(v40.Verdict, "No path from here to NA on 40m") {
		t.Errorf("VE3XYZ 40m: %+v", v40)
	}

	// Unknown prefix: no entity, no locator, no verdict on the path.
	q := chaseStationByCall(t, out, "Q1ZZZ", "")
	if q.Status != chaseStatusUnknown || q.Entity != "" || q.Region != "" || len(q.Paths) != 0 || !strings.Contains(q.Verdict, "Unknown prefix") {
		t.Errorf("Q1ZZZ: %+v", q)
	}

	for _, want := range []string{"4 stations from JO32", "heard: W1AW 20m", "(tune for it): VE3XYZ", "unknown prefix: Q1ZZZ"} {
		if !strings.Contains(out.Summary, want) {
			t.Errorf("summary %q lacks %q", out.Summary, want)
		}
	}

	// An own SSB floor above the best report closes 20m NA for SSB, as in path_conditions.
	out, err = mcpChaseCheck(context.Background(), mcpChaseIn{Calls: []mcpChaseCallIn{{Call: "VE3XYZ"}}, SSBMinDb: ptrInt(5)})
	if err != nil {
		t.Fatal(err)
	}
	if s := out.Stations[0]; s.Status != chaseStatusTuneForIt || strings.Contains(s.Verdict, "SSB-open") || !strings.Contains(s.Verdict, "CW-open on 20m") {
		t.Errorf("ssb_min_db override: %+v", s)
	}
}

func TestMCPChaseCheckInputLimits(t *testing.T) {
	withHubHistory(t, nil)
	cs := mcpTestSession(t, "JO32")
	calls := make([]map[string]any, mcpChaseMaxCalls+1)
	for i := range calls {
		calls[i] = map[string]any{"call": fmt.Sprintf("DL%dAA", i)}
	}
	res, _ := mcpCall(t, cs, "chase_check", map[string]any{"calls": calls})
	if !res.IsError || !strings.Contains(mcpErrText(res), "at most 50 calls") {
		t.Errorf("cap: %+v", res)
	}
	res, out := mcpCall(t, cs, "chase_check", map[string]any{"calls": calls[:mcpChaseMaxCalls]})
	if res.IsError || len(out["stations"].([]any)) != mcpChaseMaxCalls {
		t.Errorf("50 calls must pass: %s", mcpErrText(res))
	}
	for _, bad := range []map[string]any{
		{"calls": []map[string]any{}},
		{"calls": []map[string]any{{"call": " "}}},
		{"calls": []map[string]any{{"call": "W1AW", "band": "11m"}}},
	} {
		if res, _ := mcpCall(t, cs, "chase_check", bad); !res.IsError {
			t.Errorf("want an error for %v", bad)
		}
	}
}

// One scan serves every call: per-call band filters, reporter-first sources
// and other senders kept apart.
func TestChaseScanOnePass(t *testing.T) {
	now := time.Now().Unix()
	h := append(mcpTestHistory(now), mcpChaseHistory(now)...)
	near := explicitLiveArea("JO32", 1)
	reqs := []chaseReq{{call: "DL9ET"}, {call: "DL9ET", band: "40m"}, {call: "W1AW"}, {call: "G4ABC"}, {call: "K1ABC"}}
	accs := chaseScan(h, reqs, near, now-30*60, now)
	if accs[0].reports != 10 || accs[1].reports != 0 {
		t.Errorf("DL9ET: %d reports, 40m %d (want 10, 0)", accs[0].reports, accs[1].reports)
	}
	if accs[2].reports != 3 || accs[2].loc != "FN31PR" {
		t.Errorf("W1AW: %+v", accs[2])
	}
	g := accs[3].heardFrom(now)
	if g == nil || g.NearReceivers != 1 || *g.BestNearSNR != 3 || g.Bands[0].Band != "40m" {
		t.Errorf("G4ABC heard by DL1AAA in JO32: %+v", g)
	}
	if accs[4].reports != 0 {
		t.Errorf("K1ABC only receives: %d", accs[4].reports)
	}
}

// chase_check reads a zero-copy view while ingest appends (run with -race).
func TestMCPChaseCheckConcurrentWithIngest(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, mcpChaseHistory(now))
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			hub.Lock()
			hub.history = append(hub.history, MQTTMessage{T: now, SC: "DK0TE", SL: "JO31AA", RC: "W1AW", RL: "FN31PR", B: "20m", MD: "CW", Source: "rbn"})
			hub.Unlock()
		}
	}()
	for i := 0; i < 10; i++ {
		if _, err := mcpChaseCheck(context.Background(), mcpChaseIn{QTH: "JO32", Calls: []mcpChaseCallIn{{Call: "W1AW"}, {Call: "VE3XYZ"}}}); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}
