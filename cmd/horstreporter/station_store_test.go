package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"horstreporter/internal/maidenhead"
)

// captureLogs redirects the log to a buffer for one test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

// setLiveHistory sets the completeness of hub.history for one test.
func setLiveHistory(t *testing.T, since, gapStart, gapEnd int64) {
	t.Helper()
	s, gs, ge := liveHistoryCompleteSince.Load(), liveHistoryGapStart.Load(), liveHistoryGapEnd.Load()
	t.Cleanup(func() {
		liveHistoryCompleteSince.Store(s)
		liveHistoryGapStart.Store(gs)
		liveHistoryGapEnd.Store(ge)
	})
	liveHistoryCompleteSince.Store(since)
	liveHistoryGapStart.Store(gapStart)
	liveHistoryGapEnd.Store(gapEnd)
}

// stationMinuteFeed has one report in each minute of [from, to).
func stationMinuteFeed(from, to int64) (msgs []MQTTMessage) {
	for t := from; t < to; t += 60 {
		msgs = append(msgs, stationReport(t, "XX1AAA", "JO32", "N0CALL", "FN31"))
	}
	return msgs
}

func TestStationHalfHourClosesAfterFifteenMinutes(t *testing.T) {
	setLiveHistory(t, stationTestStart-3600, 0, 0)
	h, c := stationTestHub(), newStationCounter()
	var closer stationHalfHourCloser
	var got []stationHalfHour
	late := stationReport(stationTestStart+29*60, "XX2AAA", "JO32", "N0CALL", "FN31")
	for now := stationTestStart; now <= stationTestStart+45*60; now += 30 {
		h.history = append(h.history, MQTTMessage{T: now, B: "20m", MD: "FT8", SC: "XX1AAA", SL: "JO32", RC: "N0CALL", RL: "FN31"})
		if now == stationTestStart+40*60 {
			h.history = append(h.history, late) // for 08:29, arrives at 08:40
		}
		c.pass(h, now)
		got = append(got, closer.due(c, now, 60)...)
		if now == stationTestStart+44*60 && len(got) != 0 {
			t.Fatalf("at 08:44: %d half hours, want none", len(got))
		}
	}
	if len(got) != 1 {
		t.Fatalf("at 08:45: %d half hours, want 1", len(got))
	}
	g := got[0]
	if g.Start != stationTestStart || g.CoveredMinutes != 30 || g.World != 61 {
		t.Fatalf("half hour = %+v, want 08:00 with 30 minutes and 61 reports", g)
	}
	if g.WorldAtEnd == nil || *g.WorldAtEnd != 60 {
		t.Fatalf("world at the end = %v, want 60 (without the late report)", g.WorldAtEnd)
	}
	want := stationBlockSums{Block: stationBlockIndex("JO32"), Band: station20m, stationSums: stationSums{Stations: 2, Once: 1, Reports: 61}}
	if len(g.Rows) != 2 || (g.Rows[0] != want && g.Rows[1] != want) {
		t.Fatalf("rows = %+v, want one to be %+v", g.Rows, want)
	}
	if again := closer.due(c, stationTestStart+45*60+30, 60); len(again) != 0 {
		t.Fatalf("closed again: %+v", again)
	}
}

// While the feed runs late, the reports of the half hour are still on the way
// 15 minutes after its end. The first write wins, so the half hour has to wait.
func TestStationHalfHourWaitsForLateFeed(t *testing.T) {
	const end = stationTestStart + 30*60
	for name, tc := range map[string]struct {
		lag      func(now int64) // feeds the tracker
		closesAt int64           // minutes after the end
		reports  int
	}{
		"on time":      {func(now int64) { feedArrivals(&pskrFeedLag, now, 500, 60, 60) }, 15, 30},
		"20 min late":  {func(now int64) { feedArrivals(&pskrFeedLag, now, 500, 1200, 1200) }, 30, 60},
		"50 min late":  {func(now int64) { feedArrivals(&pskrFeedLag, now, 500, 3000, 3000) }, 40, 60},
		"not measured": {func(int64) {}, 40, 60},
	} {
		t.Run(name, func(t *testing.T) {
			setLiveHistory(t, stationTestStart-3600, 0, 0)
			withCleanFeedLag(t)
			h, c := stationTestHub(stationMinuteFeed(stationTestStart, end)...), newStationCounter()
			var closer stationHalfHourCloser
			for now := int64(end); now <= end+45*60; now += 60 {
				if now == end+20*60 { // the other half of the reports arrives
					h.history = append(h.history, stationMinuteFeed(stationTestStart, end)...)
				}
				pskrFeedLag.reset()
				tc.lag(now)
				c.pass(h, now)
				got := closer.due(c, now, stationFeedLag(now))
				if len(got) == 0 {
					continue
				}
				if at := (now - end) / 60; at != tc.closesAt || got[0].World != tc.reports || got[0].CoveredMinutes != 30 {
					t.Fatalf("closed %d minutes after the end with %d reports and %d minutes, want %d, %d and 30",
						at, got[0].World, got[0].CoveredMinutes, tc.closesAt, tc.reports)
				}
				return
			}
			t.Fatal("never closed")
		})
	}
}

func TestStationHalfHourCoverage(t *testing.T) {
	start := stationTestStart
	for name, tc := range map[string]struct {
		since, gapStart, gapEnd int64
		feed                    []MQTTMessage
		want                    int
	}{
		"complete":              {start - 60, 0, 0, stationMinuteFeed(start, start+1800), 30},
		"gap on full minutes":   {start - 60, start + 600, start + 720, stationMinuteFeed(start, start+1800), 28},
		"gap touches 3 minutes": {start - 60, start + 610, start + 730, stationMinuteFeed(start, start+1800), 27},
		"history begins later":  {start + 90, 0, 0, stationMinuteFeed(start, start+1800), 28},
		"feed was silent":       {start - 60, 0, 0, append(stationMinuteFeed(start, start+300), stationMinuteFeed(start+600, start+1800)...), 25},
	} {
		t.Run(name, func(t *testing.T) {
			setLiveHistory(t, tc.since, tc.gapStart, tc.gapEnd)
			c := newStationCounter()
			c.pass(stationTestHub(tc.feed...), start+2700)
			var closer stationHalfHourCloser
			got := closer.due(c, start+2700, 60)
			if len(got) != 1 || got[0].CoveredMinutes != tc.want {
				t.Fatalf("half hours = %+v, want one with %d covered minutes", got, tc.want)
			}
			if got[0].WorldAtEnd != nil {
				t.Fatal("the first pass came 15 minutes after the end: that total is not one of the end")
			}
		})
	}

	t.Run("nothing known", func(t *testing.T) {
		setLiveHistory(t, start+3600, 0, 0)
		c := newStationCounter()
		c.pass(stationTestHub(stationMinuteFeed(start, start+1800)...), start+2700)
		var closer stationHalfHourCloser
		if got := closer.due(c, start+2700, 60); len(got) != 0 {
			t.Fatalf("half hours = %+v, want none: a missing row means unknown", got)
		}
	})
}

func TestStationHalfHourWithReportersOnly(t *testing.T) {
	setLiveHistory(t, stationTestStart-3600, 0, 0)
	c := newStationCounter()
	c.pass(stationTestHub(
		stationReport(stationTestStart, "XX1AAA", "FN31", "N0CALL", "JO32"),
		stationReport(stationTestStart, "XX1AAA", "FN31", "N1CALL", "JO32"),
	), stationTestStart+2700)
	var closer stationHalfHourCloser
	got := closer.due(c, stationTestStart+2700, 60)
	want := stationBlockSums{Block: stationBlockIndex("JO32"), Band: station20m, stationSums: stationSums{Reporters: 2}}
	if len(got) != 1 || len(got[0].Rows) != 2 || (got[0].Rows[0] != want && got[0].Rows[1] != want) {
		t.Fatalf("half hours = %+v, want a row %+v", got, want)
	}
}

func stationTestQueue(write func(stationHalfHour) error) *stationHalfHourQueue {
	return newStationHalfHourQueue(
		func(context.Context) error { return nil },
		func(_ context.Context, h stationHalfHour) error { return write(h) })
}

func TestStationQueueKeepsHalfHoursThroughOutage(t *testing.T) {
	logs := captureLogs(t)
	down := true
	var stored []int64
	q := stationTestQueue(func(h stationHalfHour) error {
		if down {
			return errors.New("down")
		}
		stored = append(stored, h.Start)
		return nil
	})
	for i := int64(0); i < 17; i++ {
		q.put(stationHalfHour{Start: stationTestStart + i*1800})
		q.drain()
		q.drain() // a retry in the same half hour
	}
	if s := q.stats(); s.Queued != 17 || s.Dropped != 0 || s.LastStoredEndUnix != 0 {
		t.Fatalf("during the outage: %+v", s)
	}
	if n := strings.Count(logs.String(), "failed"); n != 17 {
		t.Fatalf("%d failures logged, want one per half hour (17)", n)
	}
	down = false
	q.drain()
	if len(stored) != 17 {
		t.Fatalf("%d stored, want 17", len(stored))
	}
	for i, start := range stored {
		if start != stationTestStart+int64(i)*1800 {
			t.Fatalf("stored %d is %d: out of order", i, start)
		}
	}
	if s := q.stats(); s.Queued != 0 || s.Dropped != 0 || s.LastStoredEndUnix != stationTestStart+17*1800 {
		t.Fatalf("after the outage: %+v", s)
	}
}

func TestStationQueueDropsOldest(t *testing.T) {
	captureLogs(t)
	q := stationTestQueue(func(stationHalfHour) error { return errors.New("down") })
	for i := int64(0); i < 49; i++ {
		q.put(stationHalfHour{Start: stationTestStart + i*1800})
		q.drain()
	}
	if s := q.stats(); s.Queued != 48 || s.Dropped != 1 || q.items[0].Start != stationTestStart+1800 {
		t.Fatalf("stats = %+v, oldest %d; want 48 queued, 1 dropped, the oldest gone", s, q.items[0].Start)
	}
}

func TestStationQueueStoredWhileDropped(t *testing.T) {
	captureLogs(t)
	var q *stationHalfHourQueue
	filled := false
	q = stationTestQueue(func(stationHalfHour) error {
		if !filled { // the queue overflows during the first write
			filled = true
			for i := int64(1); i <= 48; i++ {
				q.put(stationHalfHour{Start: stationTestStart + i*1800})
			}
		}
		return nil
	})
	q.put(stationHalfHour{Start: stationTestStart})
	q.drain()
	if s := q.stats(); s.Queued != 0 || s.Dropped != 0 || s.LastStoredEndUnix != stationTestStart+49*1800 {
		t.Fatalf("stats = %+v, want all 49 stored and none lost", s)
	}
}

func TestStationQueueCreatesTablesBeforeWrite(t *testing.T) {
	captureLogs(t)
	ensures, writes := 0, 0
	q := newStationHalfHourQueue(
		func(context.Context) error {
			if ensures++; ensures == 1 {
				return errors.New("no database yet")
			}
			return nil
		},
		func(context.Context, stationHalfHour) error { writes++; return nil })
	q.put(stationHalfHour{Start: stationTestStart})
	q.drain()
	if writes != 0 || q.stats().Queued != 1 {
		t.Fatalf("writes = %d, %+v: nothing may be written without tables", writes, q.stats())
	}
	q.put(stationHalfHour{Start: stationTestStart + 1800})
	q.drain()
	if ensures != 2 || writes != 2 {
		t.Fatalf("ensures = %d, writes = %d, want 2 and 2", ensures, writes)
	}
}

func TestStationQueueStatsWithoutPostgres(t *testing.T) {
	var q *stationHalfHourQueue
	if q.stats() != nil {
		t.Fatal("no queue, no stats")
	}
}

// stationTestStore is a store with the two empty tables in the scratch database
// HORST_TEST_POSTGRES_DSN. Without it the test is skipped.
func stationTestStore(t *testing.T) *dxPostgresStore {
	t.Helper()
	dsn := os.Getenv("HORST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set HORST_TEST_POSTGRES_DSN to a scratch database")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	drop := func() {
		if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS dx_station_halfhour, dx_station_halfhour_coverage`); err != nil {
			t.Error(err)
		}
	}
	drop()
	t.Cleanup(func() { drop(); pool.Close() })
	s := &dxPostgresStore{pool: pool}
	for i := 0; i < 2; i++ { // each start runs it
		if err := s.ensureStationHalfHours(ctx); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// TestStationStoreAgainstPostgres runs the real statements. It needs a scratch
// database: HORST_TEST_POSTGRES_DSN=postgres://... go test -run StationStoreAgainstPostgres
func TestStationStoreAgainstPostgres(t *testing.T) {
	s := stationTestStore(t)
	pool, ctx := s.pool, context.Background()
	query := func(sql string) (out string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT COALESCE(string_agg(r::text, ' ' ORDER BY r::text), '') FROM (`+sql+`) r`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	atEnd := 990
	full := stationHalfHour{Start: stationTestStart, CoveredMinutes: 30, World: 1000, WorldAtEnd: &atEnd, Rows: []stationBlockSums{
		{Block: stationBlockIndex("JO32"), Band: station20m, stationSums: stationSums{Stations: 3, Once: 1, Reports: 8, Reporters: 2}},
		{Block: stationBlockIndex("FN31"), Band: station20m, stationSums: stationSums{Reporters: 4}},
	}}
	partial := stationHalfHour{Start: stationTestStart, CoveredMinutes: 12, World: 400, Rows: []stationBlockSums{
		{Block: stationBlockIndex("JO32"), Band: station20m, stationSums: stationSums{Stations: 1, Once: 1, Reports: 1}},
		{Block: stationBlockIndex("PM95"), Band: station20m, stationSums: stationSums{Stations: 1, Once: 1, Reports: 1}},
	}}
	for _, h := range []stationHalfHour{full, partial} {
		if err := s.writeStationHalfHour(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	day := utcDayIndex(stationTestStart)
	fn, _ := maidenhead.ClusterAnchor("FN31")
	if got, want := query(`SELECT * FROM dx_station_halfhour_coverage`), fmt.Sprintf("(%d,16,30,1000,990)", day); got != want {
		t.Errorf("coverage = %s, want %s", got, want)
	}
	rows := `SELECT cluster_anchor, band, day_index, slot_of_day, stations, stations_once, sent_reports, reporting_stations FROM dx_station_halfhour`
	if got, want := query(rows), fmt.Sprintf("(%s,20m,%d,16,0,0,0,4) (JN08,20m,%d,16,3,1,8,2)", fn, day, day); got != want {
		t.Errorf("rows = %s, want %s", got, want)
	}

	// A half hour without any station, and without a total at its end.
	next := stationHalfHour{Start: stationTestStart + 86400, CoveredMinutes: 5, World: 7}
	if err := s.writeStationHalfHour(ctx, next); err != nil {
		t.Fatal(err)
	}
	// A failed write leaves nothing behind, so the retry is not taken for a
	// half hour that is already stored.
	bad := full
	bad.Start = stationTestStart + 2*86400
	bad.Rows = append(bad.Rows[:2:2], bad.Rows[0]) // the same key twice
	if err := s.writeStationHalfHour(ctx, bad); err == nil {
		t.Fatal("a duplicate row must fail")
	}
	if got, want := query(`SELECT * FROM dx_station_halfhour_coverage`), fmt.Sprintf("(%d,16,30,1000,990) (%d,16,5,7,)", day, day+1); got != want {
		t.Errorf("coverage = %s, want %s", got, want)
	}

	for _, table := range []string{"dx_station_halfhour_coverage", "dx_station_halfhour"} {
		if _, err := s.pruneDayIndexedBaselineOlderThan(table, day+1); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := query(`SELECT * FROM dx_station_halfhour_coverage`)+"|"+query(rows), fmt.Sprintf("(%d,16,5,7,)|", day+1); got != want {
		t.Errorf("after the prune: %s, want %s", got, want)
	}
}
