package main

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func gapTestStore() *dxPostgresStore {
	return &dxPostgresStore{pendingGlobal: map[baselineGlobalKey]baselineDelta{}, pendingRegion: map[dxPulseRegionBaselineDailyKey]regionDelta{},
		pendingCluster: map[clusterBaselineKey]baselineDelta{}, flushCh: make(chan struct{}, 1)}
}

// gapTotals sums the counters of a source over all quarters.
func gapTotals(s *dxPostgresStore, src gapSource) (c gapCounts) {
	for k, v := range s.gaps.quarters {
		if k.source == src {
			c.arrived, c.skipped, c.stored, c.lost, c.lateDay = c.arrived+v.arrived, c.skipped+v.skipped, c.stored+v.stored, c.lost+v.lost, c.lateDay+v.lateDay
		}
	}
	return c
}

func TestGapCountsFollowEveryReport(t *testing.T) {
	s := gapTestStore()
	now := time.Now().Unix()
	msg := MQTTMessage{T: now, SC: "DL1ABC", RC: "K1ABC", SL: "JO31", RL: "FN31", MD: "FT8"}
	for range 10 {
		_ = s.observe(msg, "20m", 1, 1, 1)
	}
	msg.T = now - 2*86400
	s.observeRawOnly(msg, "20m")
	s.observeRawSource(msg, "20m", "wspr")
	s.skipReport(now)

	// The database refuses the row at 2 days of age as bad data, and stops
	// working after the first good chunk.
	calls := 0
	_, err := s.flushRawSpotsVia(time.Minute, 5, func(rows []rawSpotRow) error {
		if calls++; calls > 1 {
			for _, r := range rows {
				if r.m.T < now-86400 {
					return &pgconn.PgError{Code: "22021"}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if c := gapTotals(s, gapPSKR); c.arrived != 12 || c.stored != 10 || c.lost != 1 || c.skipped != 1 || c.lateDay != 1 {
		t.Errorf("PSKReporter: arrived %d stored %d lost %d skipped %d late %d", c.arrived, c.stored, c.lost, c.skipped, c.lateDay)
	}
	if c := gapTotals(s, gapWSPR); c.arrived != 1 || c.lost != 1 || c.stored != 0 {
		t.Errorf("WSPR: arrived %d stored %d lost %d", c.arrived, c.stored, c.lost)
	}

	// Rows that wait for a retry are in no column, rows that fall out of the
	// retry buffer are lost.
	msg.T = now
	for range 3 {
		_ = s.observe(msg, "20m", 1, 1, 1)
	}
	if _, err := s.flushRawSpotsVia(time.Minute, 5, func([]rawSpotRow) error { return errors.New("no database") }); err == nil {
		t.Fatal("the flush did not fail")
	}
	if c := gapTotals(s, gapPSKR); c.arrived != 15 || c.stored != 10 || c.lost != 1 {
		t.Errorf("after a failed flush: %d %d %d", c.arrived, c.stored, c.lost)
	}
	s.mu.Lock()
	for range rawSpotMaxPendingRows {
		s.pendingRawSpots = append(s.pendingRawSpots, rawSpotRow{})
	}
	s.trimPendingRawSpotsLocked(0)
	s.mu.Unlock()
	if c := gapTotals(s, gapPSKR); c.lost != 4 {
		t.Errorf("after the overflow: lost %d, want 4", c.lost)
	}
}

func TestGapRowsAreSavedUntilTheyAreSettled(t *testing.T) {
	s := gapTestStore()
	s.expectGapSource(gapPSKR)
	now := time.Now().Unix()
	later := now + 3*gapQuarterSec
	rows := s.takeGapRows(later)
	if len(rows) != 4 { // the quarters in between have a zero row each
		t.Fatalf("%d rows, want 4", len(rows))
	}
	s.finishGapRows(rows, false, later)
	if rows = s.takeGapRows(later); len(rows) != 4 {
		t.Fatalf("%d rows after a failed save, want 4", len(rows))
	}
	s.finishGapRows(rows, true, later)
	if len(s.gaps.quarters) != 1 || len(s.takeGapRows(later)) != 0 {
		t.Errorf("%d quarters stay in memory, want the current one", len(s.gaps.quarters))
	}
	// A quarter with a waiting report stays until the report is settled.
	s.gaps.arrive(gapPSKR, now, now)
	s.finishGapRows(s.takeGapRows(later), true, later)
	if s.gaps.quarters[gapKey{uint32(now / gapQuarterSec), gapPSKR}] == nil {
		t.Error("a quarter with a waiting report was forgotten")
	}
}

func TestGapMedianDelay(t *testing.T) {
	var g gapRecord
	now := int64(1_800_000_000)
	for _, age := range []int64{-5, 40, 70, 90, 7200} {
		g.arrive(gapPSKR, now-age, now)
	}
	c := g.at(uint32(now/gapQuarterSec), gapPSKR)
	if d := c.medianDelay(); d == nil || *d != 60 {
		t.Errorf("median = %v, want 60", d)
	}
	if d := (&gapCounts{}).medianDelay(); d != nil {
		t.Errorf("median of nothing = %d", *d)
	}
}
