package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// The permanent record of the station counts. The daily tables
// (station_store.go) are pruned after about 35 days. This job writes each
// finished UTC month once into three tables that are never pruned:
//
//	station_record_counts  one packed value per 6x6 block, band and month
//	                       (station_record_format.go)
//	station_record_slots   how complete each half hour is
//	station_record_months  one row per stored month
//
// A month is one transaction. It reads its own rows again and compares them
// with the daily rows, so a row in station_record_months proves the month. The
// prune of the daily tables waits for that row (stationRecordCutoff).

const (
	// stationRecordDelayDays: a month is final this many days after its last
	// day. The queue of the half hours holds one day.
	stationRecordDelayDays  = 3
	stationRecordFirstDelay = 5 * time.Minute
	stationRecordInterval   = time.Hour
	stationRecordTimeout    = 10 * time.Minute
	stationRecordLogEvery   = 24 * time.Hour
)

// stationRecordTables are the tables that ensureStationRecord creates.
// scripts/record-export.sh copies them.
var stationRecordTables = []string{"station_record_counts", "station_record_slots", "station_record_months"}

var errStationRecordProof = errors.New("the stored month differs from the daily counts")

// stationRecordYM is the UTC month of a day index as YYYYMM.
func stationRecordYM(day int64) int {
	ym, _ := almanacYearMonthDOM(day)
	return ym
}

// stationRecordFinal reports whether month ym can be stored on the day today.
// newest is the newest day in the daily tables: a wrong clock alone must not
// end a month, because a stored month never changes.
func stationRecordFinal(ym int, today, newest int64) bool {
	_, last := almanacWSPRMonthDays(ym)
	return today >= last+stationRecordDelayDays && newest > last
}

func (s *dxPostgresStore) ensureStationRecord(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS station_record_counts (
			year_month INTEGER NOT NULL,
			cluster_anchor TEXT NOT NULL,
			band TEXT NOT NULL,
			counts BYTEA NOT NULL,
			PRIMARY KEY (cluster_anchor, band, year_month)
		);
		CREATE TABLE IF NOT EXISTS station_record_slots (
			day_index BIGINT NOT NULL,
			slot_of_day INTEGER NOT NULL,
			covered_minutes INTEGER NOT NULL,
			world_reports BIGINT NOT NULL,
			world_reports_at_end BIGINT,
			PRIMARY KEY (day_index, slot_of_day)
		);
		CREATE TABLE IF NOT EXISTS station_record_months (
			year_month INTEGER PRIMARY KEY,
			half_hours INTEGER NOT NULL,
			entries BIGINT NOT NULL,
			stations BIGINT NOT NULL,
			stations_once BIGINT NOT NULL,
			sent_reports BIGINT NOT NULL,
			reporting_stations BIGINT NOT NULL,
			stored_at TIMESTAMPTZ NOT NULL DEFAULT now()
		);
	`)
	return err
}

// stationRecordOpenDays returns the days of the daily tables whose month is
// not stored, in ascending order, the newest day of these tables, and the last
// stored month (0 = none).
func (s *dxPostgresStore) stationRecordOpenDays(ctx context.Context) (days []int64, newest int64, lastStored int, err error) {
	rows, _ := s.pool.Query(ctx, `SELECT year_month FROM station_record_months ORDER BY year_month`)
	stored, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return nil, 0, 0, err
	}
	rows, _ = s.pool.Query(ctx, `SELECT DISTINCT day_index FROM dx_station_halfhour_coverage ORDER BY day_index`)
	all, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, 0, 0, err
	}
	if len(stored) > 0 {
		lastStored = stored[len(stored)-1]
	}
	if len(all) > 0 {
		newest = all[len(all)-1]
	}
	days = slices.DeleteFunc(all, func(day int64) bool { return slices.Contains(stored, stationRecordYM(day)) })
	return days, newest, lastStored, nil
}

// stationRecordCutoff limits the prune cutoff of the daily station tables: a
// day of a month that is not stored must stay.
func (s *dxPostgresStore) stationRecordCutoff(ctx context.Context, cutoffDayIndex int64) (int64, error) {
	days, _, _, err := s.stationRecordOpenDays(ctx)
	if err != nil {
		return 0, err
	}
	if len(days) > 0 {
		return min(cutoffDayIndex, days[0]), nil
	}
	return cutoffDayIndex, nil
}

// stationRecordTotal is the sum over the half hours of one day.
type stationRecordTotal struct {
	Entries, Stations, Once, Reports, Reporters int64
}

func (t *stationRecordTotal) add(o stationRecordTotal) {
	t.Entries += o.Entries
	t.Stations += o.Stations
	t.Once += o.Once
	t.Reports += o.Reports
	t.Reporters += o.Reporters
}

// storeStationMonth writes and proves month ym in one transaction. All reads
// see the same state of the daily tables. After an error nothing is stored.
func (s *dxPostgresStore) storeStationMonth(ctx context.Context, ym int) (stationRecordTotal, error) {
	var sum stationRecordTotal
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return sum, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	first, last := almanacWSPRMonthDays(ym)
	var days [31]stationRecordTotal // from the rows read again
	for block := range stationBlockCount {
		if err := storeStationMonthBlock(ctx, tx, ym, first, last, stationBlockAnchor(block), &days); err != nil {
			return sum, fmt.Errorf("block %s: %w", stationBlockAnchor(block), err)
		}
	}

	// A separate read of the whole month finds rows that the blocks missed.
	rows, _ := tx.Query(ctx, `
		SELECT day_index, count(*), sum(stations), sum(stations_once), sum(sent_reports), sum(reporting_stations)
		FROM dx_station_halfhour WHERE day_index BETWEEN $1 AND $2 GROUP BY day_index`, first, last)
	var daily [31]stationRecordTotal
	var day int64
	var t stationRecordTotal
	if _, err := pgx.ForEachRow(rows, []any{&day, &t.Entries, &t.Stations, &t.Once, &t.Reports, &t.Reporters}, func() error {
		daily[day-first] = t
		return nil
	}); err != nil {
		return sum, err
	}
	for i := range daily {
		if daily[i] != days[i] {
			return sum, fmt.Errorf("%w: %s has %+v, stored %+v", errStationRecordProof, almanacDayString(first+int64(i)), daily[i], days[i])
		}
		sum.add(daily[i])
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO station_record_slots (day_index, slot_of_day, covered_minutes, world_reports, world_reports_at_end)
		SELECT day_index, slot_of_day, covered_minutes, world_reports, world_reports_at_end
		FROM dx_station_halfhour_coverage WHERE day_index BETWEEN $1 AND $2`, first, last); err != nil {
		return sum, err
	}
	var halfHours, equal int64
	if err := tx.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE (c.covered_minutes, c.world_reports, c.world_reports_at_end)
			IS NOT DISTINCT FROM (r.covered_minutes, r.world_reports, r.world_reports_at_end))
		FROM (SELECT * FROM dx_station_halfhour_coverage WHERE day_index BETWEEN $1 AND $2) c
		FULL JOIN (SELECT * FROM station_record_slots WHERE day_index BETWEEN $1 AND $2) r
		USING (day_index, slot_of_day)`, first, last).Scan(&halfHours, &equal); err != nil {
		return sum, err
	}
	if halfHours != equal {
		return sum, fmt.Errorf("%w: %d of %d half hours are equal", errStationRecordProof, equal, halfHours)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO station_record_months (year_month, half_hours, entries, stations, stations_once, sent_reports, reporting_stations)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, ym, halfHours, sum.Entries, sum.Stations, sum.Once, sum.Reports, sum.Reporters); err != nil {
		return sum, err
	}
	return sum, tx.Commit(ctx)
}

// storeStationMonthBlock packs the daily rows of one block, reads the packed
// rows again, and compares each half hour. It adds what it read to days.
func storeStationMonthBlock(ctx context.Context, tx pgx.Tx, ym int, first, last int64, anchor string, days *[31]stationRecordTotal) error {
	rows, _ := tx.Query(ctx, `
		SELECT band, day_index, slot_of_day, stations, stations_once, sent_reports, reporting_stations
		FROM dx_station_halfhour WHERE cluster_anchor = $1 AND day_index BETWEEN $2 AND $3
		ORDER BY band, day_index, slot_of_day`, anchor, first, last)
	daily := map[string][]stationRecordEntry{}
	var (
		band string
		day  int64
		slot int
		e    stationRecordEntry
	)
	if _, err := pgx.ForEachRow(rows, []any{&band, &day, &slot, &e.Stations, &e.Once, &e.Reports, &e.Reporters}, func() error {
		e.Pos = almanacSegmentOffset(int(day-first)+1) + slot
		daily[band] = append(daily[band], e)
		return nil
	}); err != nil {
		return err
	}
	if len(daily) == 0 {
		return nil
	}

	var bands []string
	var packed [][]byte
	for band, entries := range daily {
		bands = append(bands, band)
		packed = append(packed, encodeStationRecord(entries))
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO station_record_counts (year_month, cluster_anchor, band, counts)
		SELECT $1::int, $2::text, r.* FROM unnest($3::text[], $4::bytea[]) AS r`, ym, anchor, bands, packed); err != nil {
		return err
	}

	rows, _ = tx.Query(ctx, `SELECT band, counts FROM station_record_counts WHERE cluster_anchor = $1 AND year_month = $2`, anchor, ym)
	var counts []byte
	if _, err := pgx.ForEachRow(rows, []any{&band, &counts}, func() error {
		stored, err := decodeStationRecord(counts)
		if err != nil {
			return fmt.Errorf("band %s: %w", band, err)
		}
		if !slices.Equal(stored, daily[band]) {
			return fmt.Errorf("%w: band %s", errStationRecordProof, band)
		}
		delete(daily, band)
		for _, e := range stored {
			days[e.Pos/almanacSeasonSlotsPerDay].add(stationRecordTotal{1, int64(e.Stations), int64(e.Once), int64(e.Reports), int64(e.Reporters)})
		}
		return nil
	}); err != nil {
		return err
	}
	if len(daily) != 0 {
		return fmt.Errorf("%w: %d bands are missing", errStationRecordProof, len(daily))
	}
	return nil
}

// stationRecorder stores the finished months in the background.
type stationRecorder struct {
	store *dxPostgresStore
	queue *stationHalfHourQueue // half hours that are not in the database yet, can be nil

	loggedAt time.Time // used by run only: last logged failure of the present streak

	mu            sync.Mutex
	lastStored    int
	waiting       *int // nil until the first successful read
	lastErrorUnix int64
}

// stationRecord is the recorder of the running process, nil without Postgres.
// It is set before the HTTP server starts.
var stationRecord *stationRecorder

func (r *stationRecorder) run() {
	t := time.NewTimer(stationRecordFirstDelay)
	defer t.Stop()
	for {
		<-t.C
		r.runOnce(time.Now())
		t.Reset(stationRecordInterval)
	}
}

// runOnce stores all finished months, oldest first. It stops at the first
// failure and logs it, but not at each retry.
func (r *stationRecorder) runOnce(now time.Time) {
	err := r.storeFinished(now)
	switch {
	case err == nil:
		r.loggedAt = time.Time{}
		return
	case r.loggedAt.IsZero() || now.Sub(r.loggedAt) >= stationRecordLogEvery:
		r.loggedAt = now
		logError("station record: a month is not stored, its daily counts stay (will retry each hour): %v", err)
	}
	r.mu.Lock()
	r.lastErrorUnix = now.Unix()
	r.mu.Unlock()
}

func (r *stationRecorder) storeFinished(now time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), stationRecordTimeout)
	defer cancel()
	if err := r.store.ensureStationRecord(ctx); err != nil {
		return err
	}
	open, newest, lastStored, err := r.store.stationRecordOpenDays(ctx)
	if err != nil {
		return err
	}
	var months []int
	for _, day := range open {
		if ym := stationRecordYM(day); !slices.Contains(months, ym) && stationRecordFinal(ym, utcDayIndex(now.Unix()), newest) {
			months = append(months, ym)
		}
	}
	r.set(lastStored, len(months))
	for i, ym := range months {
		// After a long outage a half hour of the month can still wait here.
		if start, ok := r.queue.oldest(); ok && stationRecordYM(utcDayIndex(start)) <= ym {
			return fmt.Errorf("month %d: half hour %s is not in the database yet", ym, stationHalfHourName(start))
		}
		began := time.Now()
		sum, err := r.store.storeStationMonth(ctx, ym)
		if err != nil {
			return fmt.Errorf("month %d: %w", ym, err)
		}
		logInfo("station record: month %d stored (%d half hours with stations, %s)", ym, sum.Entries, time.Since(began).Round(time.Millisecond))
		r.set(max(lastStored, ym), len(months)-i-1)
	}
	return nil
}

func (r *stationRecorder) set(lastStored, waiting int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastStored, r.waiting = lastStored, &waiting
}

// stationRecordStatsBlock is postgres.station_record in /api/stats.
type stationRecordStatsBlock struct {
	LastStoredMonth string `json:"last_stored_month"` // YYYY-MM, "" = none or not known yet
	MonthsWaiting   *int   `json:"months_waiting"`    // null = not known yet
	LastErrorUnix   int64  `json:"last_error_unix"`   // 0 = none since the start
}

func (r *stationRecorder) stats() *stationRecordStatsBlock {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b := &stationRecordStatsBlock{MonthsWaiting: r.waiting, LastErrorUnix: r.lastErrorUnix}
	if r.lastStored > 0 {
		b.LastStoredMonth = fmt.Sprintf("%04d-%02d", r.lastStored/100, r.lastStored%100)
	}
	return b
}
