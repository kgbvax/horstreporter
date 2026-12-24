package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func flushTestStore(keys int) *dxPostgresStore {
	s := &dxPostgresStore{
		pendingGlobal:  map[baselineGlobalKey]baselineDelta{},
		pendingRegion:  map[dxPulseRegionBaselineDailyKey]regionDelta{},
		pendingCluster: map[clusterBaselineKey]baselineDelta{},
		flushCh:        make(chan struct{}, 1),
	}
	for i := 0; i < keys; i++ {
		s.pendingGlobal[baselineGlobalKey{Band: "20m", SlotOfDay: i}] = baselineDelta{Count: 1}
		s.pendingRegion[dxPulseRegionBaselineDailyKey{TargetGrid4: "JO62", SlotOfDay: i}] = regionDelta{Count: 1}
		s.pendingCluster[clusterBaselineKey{ClusterAnchor: "JO62", SlotOfDay: i}] = baselineDelta{Count: 1}
	}
	return s
}

func (s *dxPostgresStore) pendingBatchForTest() baselineBatch {
	return baselineBatch{global: s.pendingGlobal, region: s.pendingRegion, cluster: s.pendingCluster}
}

var errBadData = fmt.Errorf("exec: %w", &pgconn.PgError{Code: "22021"})

func TestFlushPendingRequeuesOnlyUncommittedChunks(t *testing.T) {
	s := flushTestStore(100) // 300 keys
	written, calls := 0, 0
	err := s.flushPendingVia(time.Minute, 50, func(c baselineBatch) error {
		if calls++; calls == 4 {
			// A spot arriving during the flush must survive the merge.
			s.pendingGlobal[baselineGlobalKey{Band: "10m"}] = baselineDelta{Count: 1}
			return errors.New("timeout")
		}
		if c.size() > 50 {
			t.Fatalf("chunk of %d keys, want at most 50", c.size())
		}
		written += c.size()
		return nil
	})
	if err == nil {
		t.Fatal("want the chunk error")
	}
	if left := s.pendingBatchForTest().size(); written != 150 || left != 151 {
		t.Fatalf("written=%d left=%d, want 150 and 151", written, left)
	}
	if err := s.flushPendingVia(time.Minute, 50, func(c baselineBatch) error { written += c.size(); return nil }); err != nil {
		t.Fatal(err)
	}
	if left := s.pendingBatchForTest().size(); written != 301 || left != 0 {
		t.Fatalf("after retry written=%d left=%d, want 301 and 0", written, left)
	}
}

func TestFlushPendingStopsAtBudgetWithoutFailing(t *testing.T) {
	s := flushTestStore(100)
	err := s.flushPendingVia(20*time.Millisecond, 50, func(baselineBatch) error {
		time.Sleep(30 * time.Millisecond)
		return nil
	})
	if err != nil {
		t.Fatalf("a spent budget is not a failure: %v", err)
	}
	if left := s.pendingBatchForTest().size(); left != 250 {
		t.Fatalf("left = %d, want 250 (one chunk committed)", left)
	}
}

func TestFlushPendingDropsOnlyTheBadKey(t *testing.T) {
	s := flushTestStore(100)
	bad := baselineGlobalKey{Band: "bad"}
	s.pendingGlobal[bad] = baselineDelta{Count: 1}
	written := 0
	err := s.flushPendingVia(time.Minute, 1000, func(c baselineBatch) error {
		if _, ok := c.global[bad]; ok {
			return errBadData
		}
		written += c.size()
		return nil
	})
	if left := s.pendingBatchForTest().size(); err != nil || written != 300 || left != 0 {
		t.Fatalf("err=%v written=%d left=%d, want nil, 300, 0", err, written, left)
	}
}

func TestFlushRawSpots(t *testing.T) {
	mk := func(n int) *dxPostgresStore {
		s := &dxPostgresStore{}
		for i := 0; i < n; i++ {
			s.pendingRawSpots = append(s.pendingRawSpots, rawSpotTestRow(int64(i), "A", "B"))
		}
		return s
	}
	t.Run("drops only the bad row", func(t *testing.T) {
		s, written := mk(100), 0
		_, err := s.flushRawSpotsVia(time.Minute, 40, func(rows []rawSpotRow) error {
			for _, r := range rows {
				if r.m.T == 57 {
					return errBadData
				}
			}
			written += len(rows)
			return nil
		})
		if err != nil || written != 99 || len(s.pendingRawSpots) != 0 {
			t.Fatalf("err=%v written=%d left=%d, want nil, 99, 0", err, written, len(s.pendingRawSpots))
		}
	})
	t.Run("an outage requeues the rest in order", func(t *testing.T) {
		s, calls := mk(100), 0
		_, err := s.flushRawSpotsVia(time.Minute, 40, func([]rawSpotRow) error {
			if calls++; calls == 2 {
				return errors.New("down")
			}
			return nil
		})
		if err == nil || len(s.pendingRawSpots) != 60 || s.pendingRawSpots[0].m.T != 40 {
			t.Fatalf("err=%v left=%d", err, len(s.pendingRawSpots))
		}
	})
}

func TestNoEarlyFlushWhileFailing(t *testing.T) {
	s := flushTestStore(dxBaselineFlushMaxPending)
	m := MQTTMessage{T: time.Now().Unix(), SL: "JO62", RL: "FN31", B: "20m"}
	s.rawFlushFailStreak.Store(1)
	_ = s.observe(m, "20m", 1, 1, 1)
	if len(s.flushCh) != 0 {
		t.Fatal("a full buffer must not trigger a flush while flushes fail")
	}
	s.rawFlushFailStreak.Store(0)
	_ = s.observe(m, "20m", 1, 1, 1)
	if len(s.flushCh) != 1 {
		t.Fatal("a full buffer must trigger a flush when healthy")
	}
}

func TestEarlyFlushCountsKeysNotIncrements(t *testing.T) {
	s := flushTestStore(0)
	m := MQTTMessage{T: time.Now().Unix(), SL: "JO62", RL: "FN31", B: "20m"}
	for i := 0; i < dxBaselineFlushMaxPending/2; i++ {
		_ = s.observe(m, "20m", 1, 1, 1)
	}
	if len(s.flushCh) != 0 {
		t.Fatal("repeats of one spot's keys must not trigger an early flush")
	}
}

func TestClusterBaselineFailureKeepsGlobal(t *testing.T) {
	s := &dxPostgresStore{}
	now := time.Now()
	_, _ = s.baselinePairs.get("", now, func() (baselinePairsIndex, error) { return pairsIdx(3), nil })
	// A recent failure is served from the cache, so no query runs.
	_, _ = s.baselinePairs.get("c:JO30", now, func() (baselinePairsIndex, error) { return nil, errors.New("timeout") })
	cluster, global, err := s.allBandBaselinePairs("JO30")
	if err != nil || cluster != nil || len(global) != 1 {
		t.Fatalf("cluster=%v global=%v err=%v", cluster, global, err)
	}
}

func TestMalformedSpotValuesAreMadeStorable(t *testing.T) {
	for in, want := range map[string]string{
		"jo62qm": "JO62", "JO3É": unknownSource4, "JO\uFFFD1": unknownSource4, "ZZ99": unknownSource4, "JO": unknownSource4,
	} {
		if got := normalizeSource4(in); got != want {
			t.Errorf("normalizeSource4(%q) = %q, want %q", in, got, want)
		}
	}
	row := newRawSpotRow(MQTTMessage{SC: "DL\x001\xffABC", SL: "JO3É", RP: math.MaxInt64}, "20m")
	if row.sc != "DL1\uFFFDABC" || row.source4 != unknownSource4 || row.m.RP != math.MaxInt32 {
		t.Errorf("row = %+q", fmt.Sprint(row))
	}
}

// TestFlushAgainstPostgres runs the real writes. It needs an empty scratch
// database: HORST_TEST_POSTGRES_DSN=postgres://... go test -run FlushAgainstPostgres
func TestFlushAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("HORST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set HORST_TEST_POSTGRES_DSN to a scratch database")
	}
	ctx := context.Background()
	s, err := newDxPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	s.Close() // stops the background flusher
	if s.pool, err = pgxpool.New(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	defer s.pool.Close()

	const n = 5000
	now := time.Now().Unix()
	for i := 0; i < n; i++ {
		_ = s.observe(MQTTMessage{T: now, SC: "DL1ABC", RC: "K1ABC", SL: fmt.Sprintf("JO%02d", i%100), RL: "FN31", MD: "FT8", RP: -5}, "20m", i%48, i%5, i%5)
	}
	_ = s.observe(MQTTMessage{T: now, SC: "DL\x00É\xff", SL: "JO3É", RL: "FN31", RP: math.MaxInt64}, "20m", 1, 1, 1)
	// Bypasses the clean-up, so only the isolation can handle these.
	s.pendingGlobal[baselineGlobalKey{Band: "\xff"}] = baselineDelta{Count: 1}
	s.pendingRawSpots = append(s.pendingRawSpots, rawSpotRow{m: MQTTMessage{T: now}, band: "20m", sc: "\xff"})

	if err := s.flushPending(dxBaselineFlushBudget); err != nil {
		t.Fatalf("baseline flush: %v", err)
	}
	if err := s.flushRawSpots(dxRawFlushBudget); err != nil {
		t.Fatalf("raw flush: %v", err)
	}
	for sql, want := range map[string]int64{
		`SELECT COALESCE(sum(count),0)::bigint FROM dx_baseline_global`: n + 1,
		`SELECT count(*) FROM dx_raw_spots`:                             n + 1,
	} {
		var got int64
		if err := s.pool.QueryRow(ctx, sql).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %d (%v), want %d", sql, got, err, want)
		}
	}
}
