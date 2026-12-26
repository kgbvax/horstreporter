package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Postgres side of the report archive (report_archive.go).

// archiveQueryTimeout bounds one query over a quarter of an hour, which takes
// two to four seconds on the live server.
const archiveQueryTimeout = time.Minute

func (s *dxPostgresStore) archiveDays(ctx context.Context) ([]archiveDay, error) {
	ctx, cancel := context.WithTimeout(ctx, archiveQueryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT day_index, revision, reports, bands, bytes, COALESCE(written_at, 0), COALESCE(released_at, 0), COALESCE(lost_at, 0), note
		FROM report_archive_days ORDER BY day_index`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (archiveDay, error) {
		var d archiveDay
		err := r.Scan(&d.Day, &d.Revision, &d.Reports, &d.Bands, &d.Bytes, &d.WrittenAt, &d.ReleasedAt, &d.LostAt, &d.Note)
		return d, err
	})
}

func (s *dxPostgresStore) archiveFirstDay(ctx context.Context, from int64) (int64, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, archiveQueryTimeout)
	defer cancel()
	var t int64
	err := s.pool.QueryRow(ctx, `
		SELECT spot_time FROM dx_raw_spots WHERE source_type = 'mqtt' AND spot_time >= $1
		ORDER BY spot_time LIMIT 1`, from*86400).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return utcDayIndex(t), err == nil, err
}

func (s *dxPostgresStore) trackArchiveDays(ctx context.Context, from, to int64) error {
	ctx, cancel := context.WithTimeout(ctx, archiveQueryTimeout)
	defer cancel()
	_, err := s.pool.Exec(ctx, `
		INSERT INTO report_archive_days (day_index) SELECT generate_series($1::bigint, $2::bigint)
		ON CONFLICT DO NOTHING`, from, to)
	return err
}

func (s *dxPostgresStore) archiveCount(ctx context.Context, from, to int64) (map[string]int64, error) {
	ctx, cancel := context.WithTimeout(ctx, archiveQueryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT band, count(*) FROM dx_raw_spots
		WHERE source_type = 'mqtt' AND spot_time >= $1 AND spot_time < $2 GROUP BY band`, from, to)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64)
	var band string
	var n int64
	_, err = pgx.ForEachRow(rows, []any{&band, &n}, func() error {
		out[band] = n
		return nil
	})
	return out, err
}

// archiveReports appends the reports of [from, to) to out. Equal texts share
// one string: a block has half a million rows and some ten thousand stations.
func (s *dxPostgresStore) archiveReports(ctx context.Context, from, to int64, out []archivedReport) ([]archivedReport, error) {
	ctx, cancel := context.WithTimeout(ctx, archiveQueryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT spot_time, band, mode, signal_report_db, sender_callsign, sender_locator, receiver_callsign, receiver_locator
		FROM dx_raw_spots
		WHERE source_type = 'mqtt' AND spot_time >= $1 AND spot_time < $2`, from, to)
	if err != nil {
		return out, err
	}
	texts := make(map[string]string)
	text := func(b pgtype.DriverBytes) string {
		t, ok := texts[string(b)]
		if !ok {
			t = string(b)
			texts[t] = t
		}
		return t
	}
	var t int64
	var db int32
	var band, mode, sender, senderLoc, receiver, receiverLoc pgtype.DriverBytes
	_, err = pgx.ForEachRow(rows, []any{&t, &band, &mode, &db, &sender, &senderLoc, &receiver, &receiverLoc}, func() error {
		out = append(out, archivedReport{Time: t, Band: text(band), Mode: text(mode), SignalDB: db,
			Sender: text(sender), SenderLocator: text(senderLoc), Receiver: text(receiver), ReceiverLocator: text(receiverLoc)})
		return nil
	})
	return out, err
}

func (s *dxPostgresStore) markArchiveDay(ctx context.Context, sql string, args ...any) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, archiveQueryTimeout)
	defer cancel()
	tag, err := s.pool.Exec(ctx, sql, args...)
	return err == nil && tag.RowsAffected() == 1, err
}

func (s *dxPostgresStore) markArchiveWritten(ctx context.Context, d archiveDay) (bool, error) {
	bands, err := json.Marshal(d.Bands)
	if err != nil {
		return false, err
	}
	return s.markArchiveDay(ctx, `
		UPDATE report_archive_days SET revision = $2, reports = $3, bands = $4, bytes = $5, written_at = $6, note = $7
		WHERE day_index = $1 AND lost_at IS NULL`, d.Day, d.Revision, d.Reports, bands, d.Bytes, d.WrittenAt, d.Note)
}

func (s *dxPostgresStore) markArchiveReleased(ctx context.Context, day, at int64) (bool, error) {
	return s.markArchiveDay(ctx, `
		UPDATE report_archive_days SET released_at = $2 WHERE day_index = $1 AND lost_at IS NULL`, day, at)
}

func (s *dxPostgresStore) markArchiveLost(ctx context.Context, day, at int64, note string) (bool, error) {
	return s.markArchiveDay(ctx, `
		UPDATE report_archive_days SET lost_at = $2, note = $3
		WHERE day_index = $1 AND lost_at IS NULL`, day, at, note)
}

func (s *dxPostgresStore) archiveArrivals(ctx context.Context, day int64) (out [48]int64, err error) {
	ctx, cancel := context.WithTimeout(ctx, archiveQueryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT slot_of_day, spot_total FROM almanac_ingest_slots
		WHERE layer = 'pskr' AND day_index = $1 AND slot_of_day BETWEEN 0 AND 47`, day)
	if err != nil {
		return out, err
	}
	var slot int
	var n int64
	_, err = pgx.ForEachRow(rows, []any{&slot, &n}, func() error {
		out[slot] = n
		return nil
	})
	return out, err
}

func (s *dxPostgresStore) archiveGapRecord(ctx context.Context, from, to int64) (archiveGaps, error) {
	ctx, cancel := context.WithTimeout(ctx, archiveQueryTimeout)
	defer cancel()
	g := archiveGaps{}
	rows, err := s.pool.Query(ctx, `
		SELECT quarter_at, source, run_at, arrived, skipped, stored, lost, arrived - skipped - stored - lost, late_day, delay_p50_s
		FROM ingest_quarters WHERE quarter_at >= $1 AND quarter_at < $2
		ORDER BY quarter_at, source, run_at`, from, to)
	if err != nil {
		return g, err
	}
	if g.Quarters, err = pgx.CollectRows(rows, pgx.RowToStructByPos[archiveGapQuarter]); err != nil {
		return g, err
	}
	// The runs of the day, and the last one before it: its end can be the
	// start of a gap that reaches into the day.
	rows, err = s.pool.Query(ctx, `
		SELECT started_at, last_seen_at, stopped_at, version FROM program_runs
		WHERE started_at < $2 AND started_at >= COALESCE((SELECT max(started_at) FROM program_runs WHERE started_at < $1), 0)
		ORDER BY started_at`, from, to)
	if err != nil {
		return g, err
	}
	if g.Runs, err = pgx.CollectRows(rows, pgx.RowToStructByPos[archiveRun]); err != nil {
		return g, err
	}
	g.NotRunning = spansWithoutRun(g.Runs, from, to)
	return g, nil
}
