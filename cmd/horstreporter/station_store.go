package main

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Storage of the station counts per half hour (station_counts.go). Each half
// hour is written once, 15 minutes after its end or later while the feed runs
// late, in one transaction: its coverage row and one row per block and band with
// a station. The usual values of the band word are medians over these days, so a
// half hour is stored with what is known about its completeness and the reader
// decides if it is good enough.

const (
	stationHalfHourSeconds = stationWindowMinutes * 60
	// stationCloseDelay leaves time for late reports.
	stationCloseDelay = 15 * 60
	// stationCloseMargin is how far the feed (feed_lag.go) has to be past the
	// end. The first write wins, so a half hour that is closed while its reports
	// are still on the way would stay too low for good.
	stationCloseMargin = 10 * 60
	// stationCloseMax closes it even when the feed is later than that or its
	// lag is not known. The counter holds stationKeepMinutes, which has to
	// cover the half hour plus this.
	stationCloseMax = 40 * 60
	// stationLagUnknown makes the closer wait until stationCloseMax.
	stationLagUnknown = 24 * 3600
	// stationEndNoteMax: a world total noted later than this after the end of a
	// half hour (the process has just started) does not show how many reports
	// come late. Such a half hour has no total at its end.
	stationEndNoteMax = 90

	// stationQueueMax is one day without a database.
	stationQueueMax     = 48
	stationWriteTimeout = 15 * time.Second
	stationRetryDelay   = 30 * time.Second
)

// stationHalfHour is one closed half hour.
type stationHalfHour struct {
	Start          int64 // unix second
	CoveredMinutes int
	World          int  // reports of all blocks at the close
	WorldAtEnd     *int // the same total just after the end, nil = not noted
	Rows           []stationBlockSums
}

// stationHalfHourCloser decides when a half hour is due. The zero value is
// ready to use.
type stationHalfHourCloser struct {
	through    int64 // end of the last half hour that was looked at
	noteEnd    int64 // end of the half hour that noteWorld belongs to
	noteWorld  int
	noteUsable bool
}

// stationHalfHourComplete reports whether a half hour that ended at end can be
// closed when the feed runs lag seconds behind.
func stationHalfHourComplete(end, now, lag int64) bool {
	age := now - end
	return age >= stationCloseMax || (age >= stationCloseDelay && age-lag >= stationCloseMargin)
}

// stationFeedLag is the feed lag for the closer. Just after a start nothing is
// measured yet, and the feed can still be late.
func stationFeedLag(now int64) int64 {
	lag, measured := pskrFeedLag.estimate(now)
	if !measured && lag == 0 {
		return stationLagUnknown
	}
	return lag
}

// due returns the half hours that are complete (stationHalfHourComplete) and
// were not returned yet, oldest first. lag is how many seconds the feed is
// behind. Call it after each pass. After a
// start it also returns the ones that the read history still holds; the
// database keeps the first write of each.
func (cl *stationHalfHourCloser) due(c *stationCounter, now, lag int64) (out []stationHalfHour) {
	end := now - now%stationHalfHourSeconds
	if end != cl.noteEnd {
		cl.noteEnd = end
		var minutes [stationWindowMinutes]int
		minutes, cl.noteUsable = c.minuteReports(end - stationHalfHourSeconds)
		cl.noteUsable = cl.noteUsable && now-end <= stationEndNoteMax
		cl.noteWorld = sumInts(minutes[:])
	}

	oldest := now - stationKeepMinutes*60
	oldest += (stationHalfHourSeconds - oldest%stationHalfHourSeconds) % stationHalfHourSeconds
	for start := max(cl.through, oldest); stationHalfHourComplete(start+stationHalfHourSeconds, now, lag); start += stationHalfHourSeconds {
		cl.through = start + stationHalfHourSeconds
		minutes, ok := c.minuteReports(start)
		if !ok {
			continue
		}
		hh := stationHalfHour{Start: start, CoveredMinutes: stationCoveredMinutes(start, minutes[:]), World: sumInts(minutes[:])}
		if hh.CoveredMinutes == 0 {
			continue // nothing is known: a missing row says so
		}
		if cl.noteUsable && cl.noteEnd == cl.through {
			atEnd := cl.noteWorld
			hh.WorldAtEnd = &atEnd
		}
		if hh.Rows, ok = c.allSums(start); ok {
			out = append(out, hh)
		}
	}
	return out
}

func sumInts(v []int) (sum int) {
	for _, n := range v {
		sum += n
	}
	return sum
}

// stationCoveredMinutes counts the minutes from start in which hub.history was
// complete: the feed delivered reports, and the minute lies neither in the
// restart gap nor before the history begins.
func stationCoveredMinutes(start int64, minutes []int) (covered int) {
	since := liveHistoryCompleteSince.Load()
	for i, reports := range minutes {
		from := start + int64(i)*60
		if reports == 0 || from < since {
			continue
		}
		// liveSegments returns the minute unchanged when no gap touches it.
		if seg := liveSegments(from, from+60); len(seg) == 1 && seg[0] == [2]int64{from, from + 60} {
			covered++
		}
	}
	return covered
}

// stationHalfHourQueue holds the closed half hours until the database has
// them. It has its own goroutine (run), so that a slow database never delays
// the counter.
type stationHalfHourQueue struct {
	ensure func(context.Context) error // creates the tables
	write  func(context.Context, stationHalfHour) error
	wake   chan struct{}

	ensured   bool  // used by drain only
	loggedFor int64 // used by drain only: newest queued half hour at the last logged failure

	mu            sync.Mutex
	items         []stationHalfHour
	dropped       int64
	lastStoredEnd int64 // unix second, 0 = none since the start
}

func newStationHalfHourQueue(ensure func(context.Context) error, write func(context.Context, stationHalfHour) error) *stationHalfHourQueue {
	return &stationHalfHourQueue{ensure: ensure, write: write, wake: make(chan struct{}, 1)}
}

// stationHalfHours is the queue of the running process, nil without Postgres.
// It is set before the HTTP server starts.
var stationHalfHours *stationHalfHourQueue

func (q *stationHalfHourQueue) put(h stationHalfHour) {
	q.mu.Lock()
	q.items = append(q.items, h)
	var lost int64
	if len(q.items) > stationQueueMax {
		lost = q.items[0].Start
		q.items = append(q.items[:0:0], q.items[1:]...)
		q.dropped++
	}
	q.mu.Unlock()
	if lost != 0 {
		logError("station counts: half hour %s is lost, the queue is full", stationHalfHourName(lost))
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// drain writes the queued half hours, oldest first, until the queue is empty or
// a write fails. A failed half hour stays queued.
func (q *stationHalfHourQueue) drain() {
	for {
		q.mu.Lock()
		if len(q.items) == 0 {
			q.mu.Unlock()
			return
		}
		h, newest, queued := q.items[0], q.items[len(q.items)-1].Start, len(q.items)
		q.mu.Unlock()

		if err := q.store(h); err != nil {
			// Once per half hour, not at each retry.
			if q.loggedFor != newest {
				q.loggedFor = newest
				logError("station counts: storing half hour %s failed (%d queued, will retry): %v", stationHalfHourName(h.Start), queued, err)
			}
			return
		}
		if q.loggedFor != 0 {
			q.loggedFor = 0
			logInfo("station counts: storing works again (%d half hours queued)", queued)
		}

		q.mu.Lock()
		if len(q.items) > 0 && q.items[0].Start == h.Start {
			q.items[0] = stationHalfHour{} // the rows must not outlive the write
			q.items = q.items[1:]
		} else {
			q.dropped-- // put dropped it while it was being written
		}
		q.lastStoredEnd = h.Start + stationHalfHourSeconds
		q.mu.Unlock()
	}
}

func (q *stationHalfHourQueue) store(h stationHalfHour) error {
	ctx, cancel := context.WithTimeout(context.Background(), stationWriteTimeout)
	defer cancel()
	if !q.ensured {
		if err := q.ensure(ctx); err != nil {
			return err
		}
		q.ensured = true
	}
	return q.write(ctx, h)
}

// oldest returns the start of the oldest half hour that is not in the database
// yet.
func (q *stationHalfHourQueue) oldest() (start int64, ok bool) {
	if q == nil {
		return 0, false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return 0, false
	}
	return q.items[0].Start, true
}

func (q *stationHalfHourQueue) run() {
	for {
		q.drain()
		select {
		case <-q.wake:
		case <-time.After(stationRetryDelay):
		}
	}
}

func stationHalfHourName(start int64) string {
	return time.Unix(start, 0).UTC().Format("2006-01-02 15:04 UTC")
}

// stationHalfHourStatsBlock is postgres.station_halfhours in /api/stats. It
// shows that the collection has stopped before the days are missing.
type stationHalfHourStatsBlock struct {
	LastStoredEndUnix int64 `json:"last_stored_end_unix"`
	Queued            int   `json:"queued"`
	Dropped           int64 `json:"dropped"`
}

func (q *stationHalfHourQueue) stats() *stationHalfHourStatsBlock {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return &stationHalfHourStatsBlock{LastStoredEndUnix: q.lastStoredEnd, Queued: len(q.items), Dropped: q.dropped}
}

// ensureStationHalfHours creates the two tables. The primary key of
// dx_station_halfhour serves the read of one block and one or two slots over
// many days; the day_index index serves the prune.
func (s *dxPostgresStore) ensureStationHalfHours(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS dx_station_halfhour (
			day_index BIGINT NOT NULL,
			slot_of_day INTEGER NOT NULL,
			stations INTEGER NOT NULL,
			stations_once INTEGER NOT NULL,
			sent_reports INTEGER NOT NULL,
			reporting_stations INTEGER NOT NULL,
			cluster_anchor TEXT NOT NULL,
			band TEXT NOT NULL,
			PRIMARY KEY (cluster_anchor, slot_of_day, day_index, band)
		) WITH (autovacuum_vacuum_scale_factor = 0.02, autovacuum_analyze_scale_factor = 0.02);
		CREATE INDEX IF NOT EXISTS idx_dx_station_halfhour_day_index
			ON dx_station_halfhour (day_index);
		CREATE TABLE IF NOT EXISTS dx_station_halfhour_coverage (
			day_index BIGINT NOT NULL,
			slot_of_day INTEGER NOT NULL,
			covered_minutes INTEGER NOT NULL,
			world_reports BIGINT NOT NULL,
			world_reports_at_end BIGINT,
			PRIMARY KEY (day_index, slot_of_day)
		);
	`)
	return err
}

// writeStationHalfHour stores one half hour. The first write wins: a process
// that restarted counts the last half hours again, maybe with a gap, and must
// not replace a complete one.
func (s *dxPostgresStore) writeStationHalfHour(ctx context.Context, h stationHalfHour) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	day, slot := utcDayIndex(h.Start), utcSlotOfDay(h.Start)
	tag, err := tx.Exec(ctx, `
		INSERT INTO dx_station_halfhour_coverage (day_index, slot_of_day, covered_minutes, world_reports, world_reports_at_end)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (day_index, slot_of_day) DO NOTHING
	`, day, slot, h.CoveredMinutes, h.World, h.WorldAtEnd)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil // already stored, with its block rows
	}

	n := len(h.Rows)
	anchors, bands := make([]string, n), make([]string, n)
	stations, once, sent, reporting := make([]int32, n), make([]int32, n), make([]int32, n), make([]int32, n)
	for i, r := range h.Rows {
		anchors[i], bands[i] = stationBlockAnchor(r.Block), inScopeBandNames[r.Band]
		stations[i], once[i], sent[i], reporting[i] = int32(r.Stations), int32(r.Once), int32(r.Reports), int32(r.Reporters)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO dx_station_halfhour (day_index, slot_of_day, cluster_anchor, band, stations, stations_once, sent_reports, reporting_stations)
		SELECT $1::bigint, $2::int, r.* FROM unnest($3::text[], $4::text[], $5::int[], $6::int[], $7::int[], $8::int[]) AS r
	`, day, slot, anchors, bands, stations, once, sent, reporting); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
