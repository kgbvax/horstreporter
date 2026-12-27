package main

import (
	"context"
	"runtime/debug"
	"time"
)

// ingest_gaps.go keeps the gap record: for each quarter of an hour and each
// source, how many reports arrived, how many were stored and how many were
// lost, and for each run of the program when it started and stopped. With it, a
// later reader of old data can tell a closed band from a broken feed or a
// restart. Nothing prunes the tables (at most 288 rows a day for each run).
//
// All counters belong to the quarter in which a report ARRIVED. A quarter
// without a row had no running program, which is not the same as a row with
// zero arrivals.

const (
	gapQuarterSec     = 900
	gapSaveInterval   = time.Minute
	gapSaveTimeout    = 10 * time.Second
	gapDelayBucketSec = 15
	gapDelayBuckets   = 240 // up to one hour, older arrivals share the last bucket
	// gapLateSec is the age from which an arrival counts as late_day: a late
	// report, or a reporter with a wrong clock.
	gapLateSec = 86400
)

var gapSchemaStmts = []string{
	`CREATE TABLE IF NOT EXISTS ingest_quarters (
		quarter_at BIGINT NOT NULL,
		source TEXT NOT NULL,
		run_at BIGINT NOT NULL,
		arrived BIGINT NOT NULL,
		skipped BIGINT NOT NULL,
		stored BIGINT NOT NULL,
		lost BIGINT NOT NULL,
		late_day BIGINT NOT NULL,
		delay_p50_s INTEGER,
		PRIMARY KEY (quarter_at, source, run_at)
	);`,
	`CREATE TABLE IF NOT EXISTS program_runs (
		started_at BIGINT PRIMARY KEY,
		version TEXT NOT NULL,
		last_seen_at BIGINT NOT NULL,
		stopped_at BIGINT
	);`,
}

// programStartedAt identifies this run in the gap record.
var programStartedAt = time.Now().Unix()

// programVersion is the git commit of the build, "+changed" when the build had
// uncommitted changes.
var programVersion = func() string {
	version, changed := "unknown", ""
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch {
			case s.Key == "vcs.revision":
				version = s.Value
			case s.Key == "vcs.modified" && s.Value == "true":
				changed = "+changed"
			}
		}
	}
	return version + changed
}()

type gapSource uint8

const (
	gapPSKR gapSource = iota
	gapRBN
	gapWSPR
	gapSourceCount
)

// gapSourceNames are the values of dx_raw_spots.source_type.
var gapSourceNames = [gapSourceCount]string{"mqtt", "rbn", "wspr"}

func gapSourceOf(sourceType string) gapSource {
	switch sourceType {
	case "rbn":
		return gapRBN
	case "wspr":
		return gapWSPR
	}
	return gapPSKR
}

type gapKey struct {
	quarter uint32 // Unix time / gapQuarterSec
	source  gapSource
}

type gapCounts struct {
	arrived int64 // reports that reached the storage code
	skipped int64 // no band or no receiver square: never stored
	stored  int64
	lost    int64 // dropped from the retry buffer or rejected by Postgres
	lateDay int64 // more than a day old on arrival (they also count above)
	delay   [gapDelayBuckets]uint32
	dirty   bool
}

// settled: no report of the quarter still waits for its flush.
func (c *gapCounts) settled() bool { return c.arrived == c.skipped+c.stored+c.lost }

func (c *gapCounts) medianDelay() *int32 {
	var n, cum uint64
	for _, v := range c.delay {
		n += uint64(v)
	}
	if n == 0 {
		return nil
	}
	for b, v := range c.delay {
		if cum += uint64(v); cum*2 >= n {
			d := int32(b * gapDelayBucketSec)
			return &d
		}
	}
	return nil
}

// gapRecord holds the quarters that are not finished. dxPostgresStore.mu
// guards it, which the ingest path holds anyway to queue the report.
type gapRecord struct {
	quarters map[gapKey]*gapCounts
	expected [gapSourceCount]bool
	filledTo uint32 // expected sources have a row up to this quarter
}

func (g *gapRecord) at(quarter uint32, src gapSource) *gapCounts {
	k := gapKey{quarter, src}
	c := g.quarters[k]
	if c == nil {
		if g.quarters == nil {
			g.quarters = make(map[gapKey]*gapCounts)
		}
		c = &gapCounts{}
		g.quarters[k] = c
	}
	c.dirty = true
	return c
}

// arrive counts a report with timestamp t and returns its arrival quarter.
func (g *gapRecord) arrive(src gapSource, t, now int64) uint32 {
	quarter := uint32(now / gapQuarterSec)
	c := g.at(quarter, src)
	c.arrived++
	if t > 0 {
		age := max(now-t, 0)
		c.delay[min(age/gapDelayBucketSec, gapDelayBuckets-1)]++
		if age > gapLateSec {
			c.lateDay++
		}
	}
	return quarter
}

// settle counts rows that left the queue: stored, or lost.
func (g *gapRecord) settle(rows []rawSpotRow, lost bool) {
	for i := range rows {
		row := &rows[i]
		if row.quarter == 0 {
			continue // not counted on arrival (tests)
		}
		c := g.at(row.quarter, gapSourceOf(row.sourceType))
		if lost || row.rejected {
			c.lost++
		} else {
			c.stored++
		}
	}
}

// fill gives every expected source a row for each quarter up to now, so that a
// silent feed is a zero and not a gap.
func (g *gapRecord) fill(now int64) {
	quarter := uint32(now / gapQuarterSec)
	if g.filledTo == 0 {
		g.filledTo = quarter - 1
	}
	for q := g.filledTo + 1; q <= quarter; q++ {
		for src := range gapSourceCount {
			if g.expected[src] {
				g.at(q, src)
			}
		}
	}
	g.filledTo = quarter
}

// expectGapSource names an ingest that runs in this process.
func (s *dxPostgresStore) expectGapSource(src gapSource) {
	s.mu.Lock()
	s.gaps.expected[src] = true
	s.gaps.filledTo = 0
	s.gaps.fill(time.Now().Unix())
	s.mu.Unlock()
}

// skipReport counts a PSKReporter report that is never stored.
func (s *dxPostgresStore) skipReport(t int64) {
	now := time.Now().Unix()
	s.mu.Lock()
	quarter := s.gaps.arrive(gapPSKR, t, now)
	s.gaps.at(quarter, gapPSKR).skipped++
	s.mu.Unlock()
}

type gapQuarterRow struct {
	key gapKey
	c   gapCounts
}

// takeGapRows returns the changed quarters and marks them as saved.
func (s *dxPostgresStore) takeGapRows(now int64) []gapQuarterRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gaps.fill(now)
	var rows []gapQuarterRow
	for k, c := range s.gaps.quarters {
		if c.dirty {
			rows = append(rows, gapQuarterRow{k, *c})
			c.dirty = false
		}
	}
	return rows
}

// finishGapRows ends a save: after a failure the rows are due again, after a
// success the quarters that can no longer change are forgotten.
func (s *dxPostgresStore) finishGapRows(rows []gapQuarterRow, ok bool, now int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rows {
		c := s.gaps.quarters[r.key]
		if c == nil {
			continue
		}
		if !ok {
			c.dirty = true
		} else if !c.dirty && c.settled() && int64(r.key.quarter) < now/gapQuarterSec {
			delete(s.gaps.quarters, r.key)
		}
	}
}

// saveGaps writes the changed quarters and the sign of life of this run. The
// rows hold totals and not increments, so a repeated save changes nothing. The
// totals only grow: a clock that goes back opens a finished quarter again at 0.
func (s *dxPostgresStore) saveGaps(stopped bool) error {
	now := time.Now().Unix()
	rows := s.takeGapRows(now)
	ctx, cancel := context.WithTimeout(context.Background(), gapSaveTimeout)
	defer cancel()
	err := s.writeGaps(ctx, rows, now, stopped)
	s.finishGapRows(rows, err == nil, now)
	return err
}

func (s *dxPostgresStore) writeGaps(ctx context.Context, rows []gapQuarterRow, now int64, stopped bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	n := len(rows)
	quarters, sources := make([]int64, n), make([]string, n)
	arrived, skipped, stored, lost, late := make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n), make([]int64, n)
	delays := make([]*int32, n)
	for i := range rows {
		c := &rows[i].c
		quarters[i], sources[i] = int64(rows[i].key.quarter)*gapQuarterSec, gapSourceNames[rows[i].key.source]
		arrived[i], skipped[i], stored[i], lost[i], late[i] = c.arrived, c.skipped, c.stored, c.lost, c.lateDay
		delays[i] = c.medianDelay()
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ingest_quarters AS q (quarter_at, source, run_at, arrived, skipped, stored, lost, late_day, delay_p50_s)
		SELECT x.q, src, $9, a, sk, st, l, late, d
		FROM unnest($1::bigint[], $2::text[], $3::bigint[], $4::bigint[], $5::bigint[], $6::bigint[], $7::bigint[], $8::integer[])
			AS x(q, src, a, sk, st, l, late, d)
		ON CONFLICT (quarter_at, source, run_at) DO UPDATE
		SET arrived = GREATEST(q.arrived, EXCLUDED.arrived), skipped = GREATEST(q.skipped, EXCLUDED.skipped),
			stored = GREATEST(q.stored, EXCLUDED.stored), lost = GREATEST(q.lost, EXCLUDED.lost),
			late_day = GREATEST(q.late_day, EXCLUDED.late_day), delay_p50_s = COALESCE(EXCLUDED.delay_p50_s, q.delay_p50_s)`,
		quarters, sources, arrived, skipped, stored, lost, late, delays, programStartedAt); err != nil {
		return err
	}
	var stoppedAt *int64
	if stopped {
		stoppedAt = &now
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO program_runs (started_at, version, last_seen_at, stopped_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (started_at) DO UPDATE SET last_seen_at = EXCLUDED.last_seen_at, stopped_at = EXCLUDED.stopped_at`,
		programStartedAt, programVersion, now, stoppedAt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *dxPostgresStore) startGapSaver() {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(gapSaveInterval)
		defer ticker.Stop()
		failing := false
		for {
			err := s.saveGaps(false)
			if err != nil && !failing {
				logError("Gap record: save failed, the counts stay in memory: %v", err)
			}
			failing = err != nil
			select {
			case <-ticker.C:
			case <-s.stopCh:
				return
			}
		}
	}()
}

// ExpectSource names an ingest ("rbn", "wspr", "mqtt") that runs in this
// process, so that its silent quarters are recorded as zeros.
func (e *DxBaselineEngine) ExpectSource(sourceType string) {
	if st := e.postgresStore(); st != nil {
		st.expectGapSource(gapSourceOf(sourceType))
	}
}

// StopStore writes what is still queued and records the stop of the program.
// After limit it leaves the queue alone and only saves the record.
func (e *DxBaselineEngine) StopStore(limit time.Duration) {
	st := e.postgresStore()
	if st == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		st.stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
		if err := st.saveGaps(true); err != nil {
			logError("Gap record: the stop is not recorded: %v", err)
		}
	}
}

func (e *DxBaselineEngine) postgresStore() *dxPostgresStore {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.store
}
