package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// While baseline flushes fail, the region backlog gains a new set of keys
// every slot. At the cap new keys are dropped and counted; spots of queued
// keys still count, and the batch of a running flush counts as backlog.
func TestObserveCapsPendingRegionKeys(t *testing.T) {
	saved := dxPendingRegionMaxKeys
	dxPendingRegionMaxKeys = 2
	t.Cleanup(func() { dxPendingRegionMaxKeys = saved })

	now := time.Now().Unix()
	spot := func(sl string) MQTTMessage {
		return MQTTMessage{T: now - 60, SC: "K1ABC", SL: sl, RC: "DL1ABC", RL: "JO32", B: "20m", MD: "FT8"}
	}

	s := newObserveTestStore()
	_ = s.observe(spot("FN31"), "20m", 0, 0, 0)
	if len(s.pendingRegion) != 2 || s.RegionOverflowDrops() != 0 {
		t.Fatalf("below the cap: keys=%d drops=%d", len(s.pendingRegion), s.RegionOverflowDrops())
	}
	_ = s.observe(spot("PM95"), "20m", 0, 0, 0)
	if len(s.pendingRegion) != 2 {
		t.Fatalf("region backlog grew past the cap: %d keys", len(s.pendingRegion))
	}
	if s.RegionOverflowDrops() == 0 {
		t.Fatalf("dropped keys were not counted")
	}
	drops := s.RegionOverflowDrops()
	_ = s.observe(spot("FN31"), "20m", 0, 0, 0)
	if s.RegionOverflowDrops() != drops {
		t.Fatalf("a spot of queued keys must still count (drops %d -> %d)", drops, s.RegionOverflowDrops())
	}
	for k, d := range s.pendingRegion {
		if d.Count != 2 {
			t.Fatalf("key %+v count = %d, want 2", k, d.Count)
		}
	}
	if len(s.pendingGlobal) != 1 || len(s.pendingRawSpots) != 3 {
		t.Fatalf("other queues must be unaffected: global %d raw %d", len(s.pendingGlobal), len(s.pendingRawSpots))
	}

	// A failed flush merges its batch back, so it is part of the backlog.
	s = newObserveTestStore()
	_ = s.observe(spot("FN31"), "20m", 0, 0, 0)
	s.inflightRegion, s.pendingRegion = s.pendingRegion, map[dxPulseRegionBaselineDailyKey]regionDelta{}
	_ = s.observe(spot("PM95"), "20m", 0, 0, 0)
	if len(s.pendingRegion) != 0 || s.RegionOverflowDrops() == 0 {
		t.Fatalf("in-flight keys not counted: pending %d drops %d", len(s.pendingRegion), s.RegionOverflowDrops())
	}
}

// With a store nothing reads the in-memory buckets or the event ring, so
// Observe must not fill them (about 100 MB resident at the ring's size).
func TestObserveWithStoreSkipsInMemoryBaseline(t *testing.T) {
	e := newDxBaselineEngine("")
	st := newObserveTestStore()
	e.store = st
	e.Observe(MQTTMessage{T: time.Now().Unix() - 30, SC: "K1ABC", SL: "FN31", RC: "DL1ABC", RL: "JO32", B: "20m", MD: "FT8"})

	if len(st.pendingRawSpots) != 1 || len(st.pendingGlobal) != 1 || len(st.pendingCluster) == 0 {
		t.Fatalf("store did not take the spot: raw %d global %d cluster %d", len(st.pendingRawSpots), len(st.pendingGlobal), len(st.pendingCluster))
	}
	if len(e.events) != 0 || len(e.buckets) != 0 || len(e.clusterBuckets) != 0 {
		t.Fatalf("in-memory baseline filled in store mode: events %d buckets %d cluster %d", len(e.events), len(e.buckets), len(e.clusterBuckets))
	}
}

// The pool must keep connections free for the flusher while every
// /api/history slot holds one; a DSN that sets the size is left alone.
func TestDxPoolConfigLeavesRoomBesideHistory(t *testing.T) {
	cfg, err := dxPoolConfig("postgres://u@localhost:5432/db?sslmode=disable&pool_max_conns=1")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConns != 1 {
		t.Fatalf("explicit pool_max_conns overridden: %d", cfg.MaxConns)
	}
	cfg, err = dxPoolConfig(defaultDxPostgresDSN)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConns < historyMaxConcurrent+2 {
		t.Fatalf("MaxConns = %d, want at least %d", cfg.MaxConns, historyMaxConcurrent+2)
	}
}

// The archive query reads the newest rows up to a limit instead of the whole
// window.
func TestSpotsRangeForTargetsSQLIsLimitedNewestFirst(t *testing.T) {
	q := strings.Join(strings.Fields(spotsRangeForTargetsSQL([]string{"sender_locator = $3"}, 4)), " ")
	if !strings.HasSuffix(q, "ORDER BY spot_time DESC LIMIT $4") {
		t.Fatalf("query = %s", q)
	}
	if historyArchiveRowLimit < historyMaxSpotCount {
		t.Fatalf("row limit %d below the payload ceiling %d", historyArchiveRowLimit, historyMaxSpotCount)
	}
}

// hub.history holds liveHistoryRetentionMinutes at most. A longer window must
// compare the halves of the covered span and scale the surge rate by it.
func TestPropIntelWindowFollowsHubCoverage(t *testing.T) {
	savedSince := liveHistoryCompleteSince.Load()
	savedRetention := liveHistoryRetentionMinutes
	liveHistoryCompleteSince.Store(0)
	liveHistoryRetentionMinutes = 60
	t.Cleanup(func() {
		liveHistoryCompleteSince.Store(savedSince)
		liveHistoryRetentionMinutes = savedRetention
	})
	now := time.Now().Unix()

	cutoff, midpoint, scale, ok := propIntelWindow(now, 15, 0)
	if cutoff != now-900 || midpoint != now-450 || scale != 2 || !ok {
		t.Fatalf("15 min: cutoff %d midpoint %d scale %v ok %v", now-cutoff, now-midpoint, scale, ok)
	}
	cutoff, midpoint, scale, ok = propIntelWindow(now, 180, 0)
	if cutoff != now-3600 || midpoint != now-1800 || scale != 0.5 || !ok {
		t.Fatalf("180 min: cutoff %d midpoint %d scale %v ok %v", now-cutoff, now-midpoint, scale, ok)
	}

	// A steady path over the hour the hub holds, asked for as 120 minutes:
	// the first requested hour is not in the history, which is not "rising".
	var history []MQTTMessage
	for _, ago := range []int64{3300, 2700, 2100, 1500, 900, 300} {
		history = append(history, makeWSPRSpot(now-ago, "20m", "JO62qm", "FN31ab", 5, 43))
	}
	v1 := propIntel.Evaluate("JO62", false, 120, defaultDxCwViableMinDb, history, now, propIntelAtypicalZThreshold)
	if c := findCell(t, v1, "20m", "NA"); c.Rising || c.SpotCount != 6 {
		t.Fatalf("v1 steady path: rising=%v spots=%d", c.Rising, c.SpotCount)
	}
	v2 := propIntelV2.EvaluateV2("JO62", false, 120, v2Spots("wspr"), nil, nil, history, now, propIntelAtypicalZThreshold)
	if c := findV2Cell(t, v2, "20m", "NA"); c.Rising || c.SpotCount != 6 {
		t.Fatalf("v2 steady path: rising=%v spots=%d", c.Rising, c.SpotCount)
	}

	// One minute after a restart without backfill the covered span is too
	// short to call anything rising.
	liveHistoryCompleteSince.Store(now - 60)
	if _, _, _, ok := propIntelWindow(now, 15, 0); ok {
		t.Fatalf("a 60 s covered span must not carry a trend")
	}
	fresh := []MQTTMessage{makeWSPRSpot(now-10, "20m", "JO62qm", "FN31ab", 5, 43)}
	v2 = propIntelV2.EvaluateV2("JO62", false, 15, v2Spots("wspr"), nil, nil, fresh, now, propIntelAtypicalZThreshold)
	if c := findV2Cell(t, v2, "20m", "NA"); c.Rising {
		t.Fatalf("rising from a 60 s covered span")
	}
}

// The feed-lag shift moves the start of the covered span: PSKReporter spots
// are scanned `lag` later, so the hub's hour covers `lag` less of the window.
func TestPropIntelWindowFollowsFeedLag(t *testing.T) {
	savedSince := liveHistoryCompleteSince.Load()
	savedRetention := liveHistoryRetentionMinutes
	liveHistoryCompleteSince.Store(0)
	liveHistoryRetentionMinutes = 60
	t.Cleanup(func() {
		liveHistoryCompleteSince.Store(savedSince)
		liveHistoryRetentionMinutes = savedRetention
	})
	wall := time.Now().Unix()
	const lag = int64(1200)

	cutoff, midpoint, scale, ok := propIntelWindow(wall, 120, lag)
	if cutoff != wall-2400 || midpoint != wall-1200 || scale != 0.75 || !ok {
		t.Fatalf("lagging 120 min: cutoff %d midpoint %d scale %v ok %v", wall-cutoff, wall-midpoint, scale, ok)
	}

	// The engine passes its lag on: three spots before and one after the
	// midpoint of the covered 40 minutes is a falling path. With the hour's
	// midpoint (30 min ago) all four would sit in the second half: rising.
	var history []MQTTMessage
	for _, ago := range []int64{1500, 1450, 1400, 600} {
		history = append(history, makeWSPRSpot(wall-ago, "20m", "JO32qm", "FN31ab", 5, 43))
	}
	fh := propIntelV2FromHere{pskrLag: lag}
	resp := propIntelV2.EvaluateV2FromHereDetail("JO32", false, 120, v2Spots("wspr"), nil, nil, history, wall-lag, propIntelAtypicalZThreshold, nil, fh)
	if c := findV2Cell(t, resp, "20m", "NA"); c.Rising || c.SpotCount != 4 {
		t.Fatalf("lagging feed: rising=%v spots=%d", c.Rising, c.SpotCount)
	}
	fh.pskrLag = 0
	resp = propIntelV2.EvaluateV2FromHereDetail("JO32", false, 120, v2Spots("wspr"), nil, nil, history, wall, propIntelAtypicalZThreshold, nil, fh)
	if c := findV2Cell(t, resp, "20m", "NA"); !c.Rising {
		t.Fatalf("without lag the same spots are all in the second half: %+v", c)
	}
}

// The from-here normal is computed for the minutes hub.history covers, not
// for the window asked for.
func TestPropIntelFromHereNormalSpanFollowsHubCoverage(t *testing.T) {
	savedSince := liveHistoryCompleteSince.Load()
	savedRetention := liveHistoryRetentionMinutes
	liveHistoryCompleteSince.Store(0)
	liveHistoryRetentionMinutes = 60
	t.Cleanup(func() {
		liveHistoryCompleteSince.Store(savedSince)
		liveHistoryRetentionMinutes = savedRetention
	})
	wall := time.Now().Unix()
	if got := propIntelNormalMinutes(wall, wall, 15); got != 15 {
		t.Fatalf("15 min window: normal over %d min", got)
	}
	if got := propIntelNormalMinutes(wall, wall, 180); got != 60 {
		t.Fatalf("180 min window, 60 min retention: normal over %d min, want 60", got)
	}
	// A late feed: the window ends 10 min ago, the hub's hour began 60 min ago.
	if got := propIntelNormalMinutes(wall-600, wall, 180); got != 50 {
		t.Fatalf("late feed: normal over %d min, want 50", got)
	}
	liveHistoryCompleteSince.Store(wall - 30)
	if got := propIntelNormalMinutes(wall, wall, 15); got != 1 {
		t.Fatalf("just restarted: normal over %d min, want the 1 min floor", got)
	}
}

// An archive result at the row limit lost its oldest rows: the bundle says
// so even when few of the rows match the client's filters.
func TestHistoryArchiveAtRowLimitIsTruncated(t *testing.T) {
	withHistoryState(t, func() {
		now := time.Now().Unix()
		savedLoad := loadHistoryMessages
		t.Cleanup(func() { loadHistoryMessages = savedLoad })
		rows := historyArchiveRowLimit
		loadHistoryMessages = func(t0, t1 int64, tokens []string) ([]MQTTMessage, error) {
			msgs := make([]MQTTMessage, rows)
			for i := range msgs { // other squares: none matches JO32
				msgs[i] = MQTTMessage{T: now - 100, SC: "W1AW", RC: "DL1XYZ", SL: "FN31", RL: "JO43", RP: -5, B: "20m", MD: "FT8", Source: "mqtt"}
			}
			msgs[0].RL, msgs[0].RC = "JO32", "DL1ABC"
			return msgs, nil
		}
		get := func(t1 int64) historyResponse {
			req := httptest.NewRequest("GET", "/api/history?qth=JO32&t0="+itoa64(now-300)+"&t1="+itoa64(t1), nil)
			rec := httptest.NewRecorder()
			historyHandler(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			return decodeHistoryResponse(t, rec.Body.Bytes())
		}
		if resp := get(now - 10); !resp.Truncated || resp.Count != 1 {
			t.Fatalf("at the row limit: truncated=%v count=%d", resp.Truncated, resp.Count)
		}
		rows = historyArchiveRowLimit - 1
		if resp := get(now - 11); resp.Truncated || resp.Count != 1 { // other t1: not the cached bundle
			t.Fatalf("under the row limit: truncated=%v count=%d", resp.Truncated, resp.Count)
		}
	})
}
