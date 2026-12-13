package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMCPChaseCheck(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, chaseHistory(now))
	mcpDefaultQTH = "JO32"
	t.Cleanup(func() { mcpDefaultQTH = "" })

	out, err := mcpChaseCheck(context.Background(), mcpChaseIn{Calls: []mcpChaseCallIn{
		{Call: "w1aw", Band: "20m", Locator: "FN31"}, {Call: "ZZ1ZZ", Band: "20m", Locator: "AA00"}, {Call: "Q1ZZZ", Band: "20m"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Stations) != 3 || out.QTH != "JO32" {
		t.Fatalf("answer: %+v", out)
	}
	for _, want := range []string{"3 stations from JO32", "W1AW 20m: FT8 ", "3 paths", "ZZ1ZZ 20m: no path evidence within", "(0 stations near it were active)", "thin evidence", "Q1ZZZ 20m: unknown station"} {
		if !strings.Contains(out.Summary, want) {
			t.Errorf("summary %q lacks %q", out.Summary, want)
		}
	}
	if w := out.Stations[0]; w.ConfidencePct == nil || w.ConfidencePct.FT8 == 0 {
		t.Errorf("W1AW: %+v", w)
	}

	// An own SSB floor above the best report closes SSB, as in path_conditions.
	out, err = mcpChaseCheck(context.Background(), mcpChaseIn{Calls: []mcpChaseCallIn{{Call: "W1AW", Band: "20m", Locator: "FN31"}}, SSBMinDb: ptrInt(5)})
	if err != nil {
		t.Fatal(err)
	}
	if s := out.Stations[0]; s.ConfidencePct.SSB != 0 || s.ConfidencePct.CW == 0 {
		t.Errorf("ssb_min_db override: %+v", s.ConfidencePct)
	}
}

func TestMCPChaseCheckInputLimits(t *testing.T) {
	withHubHistory(t, nil)
	cs := mcpTestSession(t, "JO32")
	calls := make([]map[string]any, chaseMaxCalls+1)
	for i := range calls {
		calls[i] = map[string]any{"call": fmt.Sprintf("DL%dAA", i), "band": "20m"}
	}
	res, _ := mcpCall(t, cs, "chase_check", map[string]any{"calls": calls})
	if !res.IsError || !strings.Contains(mcpErrText(res), "at most 50 calls") {
		t.Errorf("cap: %+v", res)
	}
	res, out := mcpCall(t, cs, "chase_check", map[string]any{"calls": calls[:chaseMaxCalls]})
	if res.IsError || len(out["stations"].([]any)) != chaseMaxCalls || out["summary"] == "" {
		t.Errorf("50 calls must pass: %s", mcpErrText(res))
	}
	for _, bad := range []map[string]any{
		{"calls": []map[string]any{}},
		{"calls": []map[string]any{{"call": " ", "band": "20m"}}},
		{"calls": []map[string]any{{"call": "W1AW"}}},
		{"calls": []map[string]any{{"call": "W1AW", "band": "11m"}}},
		{"calls": []map[string]any{{"call": "W1AW", "band": "20m", "locator": "nope"}}},
	} {
		if res, _ := mcpCall(t, cs, "chase_check", bad); !res.IsError {
			t.Errorf("want an error for %v", bad)
		}
	}
}

// chase_check reads a zero-copy view while ingest appends (run with -race).
func TestMCPChaseCheckConcurrentWithIngest(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, chaseHistory(now))
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 500; i++ {
			hub.Lock()
			hub.history = append(hub.history, MQTTMessage{T: now, SC: "DL9ET", SL: "JO32WE", RC: "K1ABC", RL: "FN42AA", B: "20m", MD: "FT8"})
			hub.Unlock()
		}
	}()
	for i := 0; i < 10; i++ {
		if _, err := mcpChaseCheck(context.Background(), mcpChaseIn{QTH: "JO32", Calls: []mcpChaseCallIn{{Call: "W1AW", Band: "20m"}, {Call: "VE3XYZ", Band: "40m"}}}); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}
