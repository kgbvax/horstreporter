package main

import (
	"testing"
	"time"
)

// A TX spot of a nonstandard call (DL9ET/A: FT8 carries no grid for it) has no
// sender locator. It must reach dx_raw_spots for /api/history, but feed no
// baseline, so the baselines stay exactly as before.
func TestObserveKeepsSpotWithoutSenderLocatorForHistoryOnly(t *testing.T) {
	now := time.Now().Unix()
	e := newDxBaselineEngine("")
	st := newObserveTestStore()
	e.store = st

	e.Observe(MQTTMessage{T: now - 30, SC: "DL9ET/A", SL: "", RC: "PD1ADA", RL: "JO21SV", B: "40m", MD: "FT8", RP: -7})

	if len(st.pendingRawSpots) != 1 {
		t.Fatalf("raw spots queued: %d, want 1", len(st.pendingRawSpots))
	}
	row := st.pendingRawSpots[0]
	if !row.rawOnly || row.sc != "DL9ET/A" || row.sl != "" || row.rl != "JO21SV" || row.band != "40m" {
		t.Fatalf("row %+v", row)
	}
	if len(st.pendingGlobal) != 0 || len(st.pendingRegion) != 0 || len(st.pendingCluster) != 0 {
		t.Fatalf("baselines touched: global %d region %d cluster %d", len(st.pendingGlobal), len(st.pendingRegion), len(st.pendingCluster))
	}
	if len(e.buckets) != 0 || len(e.clusterBuckets) != 0 || len(e.events) != 0 {
		t.Fatalf("in-memory baseline touched: buckets %d cluster %d events %d", len(e.buckets), len(e.clusterBuckets), len(e.events))
	}
}

func TestRawOnlyGate(t *testing.T) {
	cases := []struct {
		name string
		m    MQTTMessage
		want bool
	}{
		{"no sender locator", MQTTMessage{B: "40m", SL: "", RL: "JO21SV"}, true},
		{"blank sender locator", MQTTMessage{B: "40m", SL: "  ", RL: "JO21SV"}, true},
		{"both locators: the normal path", MQTTMessage{B: "40m", SL: "JO32WE", RL: "JO21SV"}, false},
		{"no receiver locator", MQTTMessage{B: "40m", SL: "JO32WE", RL: ""}, false},
		{"no locators", MQTTMessage{B: "40m"}, false},
		{"unknown band", MQTTMessage{B: "", SL: "", RL: "JO21SV"}, false},
	}
	for _, c := range cases {
		if _, got := dxRawOnlyGate(c.m); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if _, base := dxBaselineObserveGate(c.m); base && c.want {
			t.Errorf("%s: passes both gates", c.name)
		}
	}
}

// Spots with both locators still take the full path (raw row plus baselines).
func TestObserveFullSpotUnchanged(t *testing.T) {
	e := newDxBaselineEngine("")
	st := newObserveTestStore()
	e.store = st
	e.Observe(MQTTMessage{T: time.Now().Unix() - 30, SC: "K1ABC", SL: "FN31", RC: "DL1ABC", RL: "JO32", B: "20m", MD: "FT8"})
	if len(st.pendingRawSpots) != 1 || st.pendingRawSpots[0].rawOnly || len(st.pendingGlobal) != 1 {
		t.Fatalf("raw %d global %d", len(st.pendingRawSpots), len(st.pendingGlobal))
	}
}
