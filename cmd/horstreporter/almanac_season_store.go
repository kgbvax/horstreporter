package main

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// almanac_season_store.go owns the Almanac seasonal record (plan U3, KTD5):
// five LOGGED tables that preserve every final day of
// dx_region_baseline_daily before the retention prune removes it, plus the
// fold transaction SQL. The counts encoding lives in almanac_sparse.go. The fold driver and its pure decision logic live in
// almanac_fold.go.
//
// NEVER make these tables UNLOGGED: they are never pruned and cannot be
// rebuilt once the daily rows are gone (see the Sep 7 dx_raw_spots loss).

const (
	// almanacSeasonLayerPSKR is the PSKReporter layer (live ingest).
	almanacSeasonLayerPSKR = "pskr"

	almanacSeasonSlotsPerDay  = 48
	almanacSeasonDaysPerMonth = 31
	// almanacSeasonCountsLen is the logical month grid: 31 days × 48 slots,
	// day-major (pos = (dom−1)*48 + slot). It is stored sparse
	// (almanac_sparse.go), not as a dense bytea.
	almanacSeasonCountsLen = almanacSeasonDaysPerMonth * almanacSeasonSlotsPerDay

	almanacFoldWatermarkKey = "almanac_fold_watermark_day"
	// almanacFoldFetchBatch is the cursor batch size of the fold's
	// read-modify-write (must match almanacFoldFetchSQL).
	almanacFoldFetchBatch = 4096

	almanacLostReasonInitial     = "initial_partial"
	almanacLostReasonForcedPrune = "forced_prune"
)

// almanacSeasonSchemaStmts is the always-applied Almanac DDL, appended to
// initSchemaStmts. No index is added to dx_region_baseline_daily here: if a
// reader needs one it ships as a scripts/migrate_*.sql CONCURRENTLY script.
func almanacSeasonSchemaStmts() []string {
	return []string{
		// Seasonal record: one row per (grid4, band, far-end region, month,
		// layer). counts is the sparse encoding of the 31×48 day-major month
		// grid (almanac_sparse.go: version byte + per non-zero cell a uvarint
		// gap, the count and — KTD13 — an SNR histogram; ≈3–6 B per
		// cell). Rows stay mostly under the ~2 KB TOAST threshold, so
		// Postgres rarely compresses them: the encoding itself
		// is the compression. fillfactor leaves room for the daily fold
		// rewrites to stay HOT.
		// LOGGED on purpose — never UNLOGGED.
		`CREATE TABLE IF NOT EXISTS almanac_season_counts (
			grid4 TEXT NOT NULL,
			band TEXT NOT NULL,
			region TEXT NOT NULL,
			year_month INTEGER NOT NULL,
			layer TEXT NOT NULL,
			counts BYTEA NOT NULL,
			PRIMARY KEY (grid4, band, region, year_month, layer)
		) WITH (fillfactor = 70);`,
		// Area activity: bit (day_of_month-1) set when grid4 had any spot on
		// band that day (to any region, its own included). LOGGED — never
		// UNLOGGED.
		`CREATE TABLE IF NOT EXISTS almanac_area_activity (
			grid4 TEXT NOT NULL,
			band TEXT NOT NULL,
			year_month INTEGER NOT NULL,
			layer TEXT NOT NULL,
			day_mask INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (grid4, band, year_month, layer)
		);`,
		// Ingest totals per (day, 30-min slot, layer), in the region-key unit
		// (sum of spot_count). Maintained by the baseline flush; seeded by the
		// fold for days that predate it. LOGGED — never UNLOGGED.
		`CREATE TABLE IF NOT EXISTS almanac_ingest_slots (
			day_index BIGINT NOT NULL,
			slot_of_day INTEGER NOT NULL,
			layer TEXT NOT NULL,
			spot_total BIGINT NOT NULL,
			PRIMARY KEY (day_index, slot_of_day, layer)
		);`,
		// Days whose daily rows were (or may have been) pruned before they
		// were folded. They read as "unknown", never "closed". LOGGED.
		`CREATE TABLE IF NOT EXISTS almanac_lost_days (
			day_index BIGINT PRIMARY KEY,
			reason TEXT NOT NULL,
			recorded_at BIGINT NOT NULL
		);`,
		// Days whose stored counts are proven equal to the daily table and not
		// cut off (foldDayInTx). No row = cut off at 255 or not proven; the
		// WSPR import writes none. spot_total is the proven sum. LOGGED.
		`CREATE TABLE IF NOT EXISTS almanac_complete_days (
			day_index BIGINT NOT NULL,
			layer TEXT NOT NULL,
			spot_total BIGINT NOT NULL,
			recorded_at BIGINT NOT NULL,
			PRIMARY KEY (day_index, layer)
		);`,
	}
}

// almanacSeasonMaintenanceStmts are best-effort (logged and skipped on error)
// storage settings, run with initSchema's optional maintenance statements.
func almanacSeasonMaintenanceStmts() [][2]string {
	return [][2]string{
		{
			"almanac_season_counts fillfactor",
			`ALTER TABLE almanac_season_counts SET (fillfactor = 70);`,
		},
		{
			// Drops the toast_tuple_target = 128 of the earlier dense format
			// from tables created before the sparse encoding (sparse rows
			// are stored inline; the setting is meaningless). No-op otherwise.
			"almanac_season_counts reset toast target",
			`ALTER TABLE almanac_season_counts RESET (toast_tuple_target);`,
		},
		{
			// Every fold rewrites the day's rows (a new tuple version per
			// affected key): vacuum the heap aggressively.
			"tune autovacuum almanac_season_counts",
			`ALTER TABLE almanac_season_counts SET (
				autovacuum_vacuum_scale_factor = 0.02,
				autovacuum_vacuum_threshold = 5000,
				autovacuum_analyze_scale_factor = 0.02
			);`,
		},
	}
}

// almanacIngestSlotFlushSQL adds one flush batch's per-slot totals. Runs in
// the baseline flush transaction, so a failed flush writes no totals and the
// merged-back region deltas re-derive them on the next flush.
const almanacIngestSlotFlushSQL = `
	INSERT INTO almanac_ingest_slots (day_index, slot_of_day, layer, spot_total)
	VALUES ($1,$2,$3,$4)
	ON CONFLICT (day_index, slot_of_day, layer)
	DO UPDATE SET spot_total = almanac_ingest_slots.spot_total + EXCLUDED.spot_total
`

// Fold transaction SQL (one final day per transaction). The Go model of these
// statements is fakeAlmanacFoldStore in almanac_fold_test.go.
const (
	almanacFoldLockWatermarkSQL = `SELECT v FROM dx_meta WHERE k = $1 FOR UPDATE`

	// Streams one day via idx_dx_region_baseline_daily_day_index. The SNR
	// counters read as 0 for days before the SNR collection start (KTD13);
	// almanacFoldStreamSNRSQL reads them from then on.
	almanacFoldStreamSQL = `
		SELECT target_grid4, band, region, slot_of_day, spot_count,
			0::bigint, 0::bigint, 0::bigint, 0::bigint, 0::bigint, 0::bigint
		FROM dx_region_baseline_daily
		WHERE day_index = $1`
	almanacFoldStreamSNRSQL = `
		SELECT target_grid4, band, region, slot_of_day, spot_count,
			snr_spots::bigint, snr_ge_m20::bigint, snr_ge_m15::bigint, snr_ge_m10::bigint, snr_ge_m5::bigint, snr_ge_0::bigint
		FROM dx_region_baseline_daily
		WHERE day_index = $1`

	// The day's affected (grid4, band, region) keys. Drives the read of the
	// existing rows and the activity upsert.
	almanacFoldTempTableSQL = `
		CREATE TEMP TABLE IF NOT EXISTS almanac_fold_seg (
			grid4 TEXT NOT NULL,
			band TEXT NOT NULL,
			region TEXT NOT NULL
		) ON COMMIT DROP`

	// The re-encoded rows (merged existing + fresh) for the final upsert.
	almanacFoldNewTableSQL = `
		CREATE TEMP TABLE IF NOT EXISTS almanac_fold_new (
			grid4 TEXT NOT NULL,
			band TEXT NOT NULL,
			region TEXT NOT NULL,
			counts BYTEA NOT NULL
		) ON COMMIT DROP`

	// $1 year_month, $2 layer. Cursor over the existing seasonal rows of the
	// day's keys, fetched in almanacFoldFetchBatch batches so memory stays
	// bounded (a day is ~100k–125k keys). Run in the simple protocol (pgx
	// interpolates the parameters client-side): DECLARE/FETCH are utility
	// statements.
	almanacFoldDeclareSQL = `
		DECLARE almanac_fold_cur NO SCROLL CURSOR FOR
		SELECT c.grid4, c.band, c.region, c.counts
		FROM almanac_season_counts c
		JOIN almanac_fold_seg s ON s.grid4 = c.grid4 AND s.band = c.band AND s.region = c.region
		WHERE c.year_month = $1::integer AND c.layer = $2::text`
	almanacFoldFetchSQL = `FETCH 4096 FROM almanac_fold_cur`
	almanacFoldCloseSQL = `CLOSE almanac_fold_cur`

	// $1 year_month, $2 layer. The Go side already replaced the day's
	// segment (SET semantics, almanacSparseReplaceDay), so the upsert simply
	// stores the new encoding; re-folding a day is byte-identical and an
	// unchanged row is not rewritten.
	almanacFoldUpsertSQL = `
		INSERT INTO almanac_season_counts AS c (grid4, band, region, year_month, layer, counts)
		SELECT n.grid4, n.band, n.region, $1::integer, $2::text, n.counts
		FROM almanac_fold_new n
		ON CONFLICT (grid4, band, region, year_month, layer)
		DO UPDATE SET counts = EXCLUDED.counts
		WHERE c.counts IS DISTINCT FROM EXCLUDED.counts`

	// $1 year_month, $2 layer, $3 the day's mask bit. OR is idempotent.
	// almanac_area_activity is written here and by the WSPR backfill but not
	// read yet (both read paths derive activity from the counts). It is kept
	// as part of the permanent record.
	almanacFoldActivitySQL = `
		INSERT INTO almanac_area_activity AS a (grid4, band, year_month, layer, day_mask)
		SELECT DISTINCT s.grid4, s.band, $1::integer, $2::text, $3::integer
		FROM almanac_fold_seg s
		ON CONFLICT (grid4, band, year_month, layer)
		DO UPDATE SET day_mask = a.day_mask | EXCLUDED.day_mask`

	// $1 day_index, $2 layer, $3 slots, $4 totals. Seeds days with no flush
	// totals (pre-deploy backlog, raw-spot rebuilds); GREATEST keeps it
	// idempotent and never lowers a total.
	almanacFoldIngestSeedSQL = `
		INSERT INTO almanac_ingest_slots AS i (day_index, slot_of_day, layer, spot_total)
		SELECT $1::bigint, u.slot, $2::text, u.total
		FROM unnest($3::integer[], $4::bigint[]) AS u(slot, total)
		ON CONFLICT (day_index, slot_of_day, layer)
		DO UPDATE SET spot_total = GREATEST(i.spot_total, EXCLUDED.spot_total)`

	// Monotonic: the watermark never moves backwards.
	almanacSetWatermarkSQL = `
		INSERT INTO dx_meta (k, v) VALUES ($1, $2)
		ON CONFLICT (k) DO UPDATE SET v = GREATEST(dx_meta.v::bigint, EXCLUDED.v::bigint)::text`

	almanacRecordLostSQL = `
		INSERT INTO almanac_lost_days (day_index, reason, recorded_at)
		SELECT d, $2::text, $3::bigint FROM unnest($1::bigint[]) AS d
		ON CONFLICT (day_index) DO NOTHING`

	// $1 day_index, $2 layer: what the live flush counted, slot by slot.
	almanacIngestDaySQL = `
		SELECT slot_of_day, spot_total FROM almanac_ingest_slots
		WHERE day_index = $1 AND layer = $2`

	// $1 year_month, $2 layer. The rows the fold just wrote.
	almanacReadBackSQL = `
		SELECT c.counts
		FROM almanac_season_counts c
		JOIN almanac_fold_seg s ON s.grid4 = c.grid4 AND s.band = c.band AND s.region = c.region
		WHERE c.year_month = $1 AND c.layer = $2`

	// $1 first day_index, $2 last day_index, $3 layer.
	almanacClearCompleteSQL = `
		DELETE FROM almanac_complete_days
		WHERE day_index BETWEEN $1 AND $2 AND layer = $3`

	almanacMarkCompleteSQL = `
		INSERT INTO almanac_complete_days (day_index, layer, spot_total, recorded_at)
		VALUES ($1, $2, $3, $4)`

	// $1 the first day to look at, $2 the last (the fold watermark), $3 layer.
	// One index probe per day instead of a DISTINCT over the whole table.
	almanacUnprovenDaysSQL = `
		SELECT d FROM generate_series(
			GREATEST($1::bigint, (SELECT min(day_index) FROM dx_region_baseline_daily)), $2::bigint) AS d
		WHERE EXISTS (SELECT 1 FROM dx_region_baseline_daily b WHERE b.day_index = d)
		  AND NOT EXISTS (SELECT 1 FROM almanac_complete_days c WHERE c.day_index = d AND c.layer = $3)
		ORDER BY d`

	// $1 day_index: the daily table's sums in the shape of almanacIngestDaySQL.
	almanacDailySlotSumsSQL = `
		SELECT slot_of_day, sum(spot_count)::bigint FROM dx_region_baseline_daily
		WHERE day_index = $1 GROUP BY 1`
)

// errAlmanacDayNotIntact: the daily table no longer holds everything that the
// live flush counted for the day (a partly pruned day), or holds something
// else (a table rebuilt from raw spots). Repairing from it would replace good
// values with worse ones.
var errAlmanacDayNotIntact = errors.New("the daily table does not match the counted totals of the day")

// errAlmanacDamagedRows: the repair stored the day except for rows that cannot
// be decoded. It leaves those as they are, so the day gets no mark.
var errAlmanacDamagedRows = errors.New("damaged seasonal rows were left as they are")

// almanacSeededDayPrefix + day_index in dx_meta: the day had no totals of the
// live flush, so the fold filled almanac_ingest_slots from the daily table.
// Comparing the two proves nothing for such a day.
const almanacSeededDayPrefix = "almanac_seeded_day_"

// pgAlmanacFoldStore is the Postgres almanacFoldStore.
type pgAlmanacFoldStore struct {
	pool *pgxpool.Pool
}

func readAlmanacWatermark(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, lock bool) (int64, bool, error) {
	sql := `SELECT v FROM dx_meta WHERE k = $1`
	if lock {
		sql = almanacFoldLockWatermarkSQL
	}
	var v string
	err := q.QueryRow(ctx, sql, almanacFoldWatermarkKey).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	w, perr := strconv.ParseInt(v, 10, 64)
	if perr != nil {
		return 0, false, fmt.Errorf("almanac watermark %q: %w", v, perr)
	}
	return w, true, nil
}

// readAlmanacSNRSince reads the SNR collection start (almanacSNRSinceKey);
// ok is false while it is not recorded (SNR columns missing).
func readAlmanacSNRSince(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (int64, bool, error) {
	var v string
	err := q.QueryRow(ctx, `SELECT v FROM dx_meta WHERE k = $1`, almanacSNRSinceKey).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	d, perr := strconv.ParseInt(v, 10, 64)
	if perr != nil {
		return 0, false, fmt.Errorf("almanac SNR start %q: %w", v, perr)
	}
	return d, true, nil
}

func (p *pgAlmanacFoldStore) ensureWatermark(ctx context.Context, today int64) (int64, error) {
	if w, ok, err := readAlmanacWatermark(ctx, p.pool, false); err != nil || ok {
		return w, err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Serialize concurrent first-time initialisers (fold ticker vs prune gate).
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, almanacFoldWatermarkKey); err != nil {
		return 0, err
	}
	if w, ok, err := readAlmanacWatermark(ctx, tx, false); err != nil || ok {
		return w, err
	}
	var minDay *int64
	if err := tx.QueryRow(ctx, `SELECT min(day_index) FROM dx_region_baseline_daily`).Scan(&minDay); err != nil {
		return 0, err
	}
	var min int64
	if minDay != nil {
		min = *minDay
	}
	w, lost, hasLost := almanacInitialWatermark(min, minDay != nil, today)
	if hasLost {
		if _, err := tx.Exec(ctx, almanacRecordLostSQL, []int64{lost}, almanacLostReasonInitial, time.Now().Unix()); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, almanacSetWatermarkSQL, almanacFoldWatermarkKey, strconv.FormatInt(w, 10)); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return w, nil
}

// foldDay folds one final day in a single transaction and returns the
// watermark after it. If the watermark is already ≥ day (a forced prune or a
// previous fold got there first) nothing is written.
func (p *pgAlmanacFoldStore) foldDay(ctx context.Context, day int64) (int64, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	w, ok, err := readAlmanacWatermark(ctx, tx, true)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errors.New("almanac watermark missing")
	}
	if w >= day {
		return w, nil
	}

	since, hasSince, err := readAlmanacSNRSince(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := foldDayInTx(ctx, tx, day, almanacFoldUsesSNR(day, since, hasSince), false); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, almanacSetWatermarkSQL, almanacFoldWatermarkKey, strconv.FormatInt(day, 10)); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return day, nil
}

// foldDayInTx is the body of the fold transaction shared by foldDay and
// refoldDay: stream the day's daily rows (with the SNR counters when
// withSNR), rewrite the day's segment of every affected seasonal row (SET
// semantics), OR the activity bit and raise the ingest-slot seed (GREATEST).
// Every step is idempotent, so re-running it for a folded day is safe. The
// caller holds the watermark row lock.
//
// The day is marked in almanac_complete_days when the daily table matches the
// live flush's totals and the stored rows, read back, add up to the daily
// table. Without that proof the nightly fold (strict = false) still stores the
// day, so one bad day never holds up the days after it. The repair (strict =
// true) returns an error instead: what is stored already is better. Only for
// errAlmanacDamagedRows the caller can still commit.
func foldDayInTx(ctx context.Context, tx pgx.Tx, day int64, withSNR, strict bool) error {
	stream := almanacFoldStreamSQL
	if withSNR {
		stream = almanacFoldStreamSNRSQL
	}
	fold := newAlmanacDayFold(day)
	rows, err := tx.Query(ctx, stream, day)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r almanacDailyRow
		if err := rows.Scan(&r.Grid4, &r.Band, &r.Region, &r.Slot, &r.Count,
			&r.SNR, &r.GE[0], &r.GE[1], &r.GE[2], &r.GE[3], &r.GE[4]); err != nil {
			rows.Close()
			return err
		}
		fold.add(r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Compared before the seed below raises the totals to the daily sums.
	counted, err := readSlotTotals(ctx, tx, almanacIngestDaySQL, day, almanacSeasonLayerPSKR)
	if err != nil {
		return err
	}
	seededKey := almanacSeededDayPrefix + strconv.FormatInt(day, 10)
	var seeded bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM dx_meta WHERE k = $1)`, seededKey).Scan(&seeded); err != nil {
		return err
	}
	intact := !seeded && fold.matches(counted) && (!withSNR || fold.Sums.Bins != [almanacSNRBins]int64{})
	if strict && !intact {
		return errAlmanacDayNotIntact
	}
	if _, err := tx.Exec(ctx, almanacClearCompleteSQL, day, day, almanacSeasonLayerPSKR); err != nil {
		return err
	}

	corrupt := 0
	if len(fold.Segments) > 0 {
		if corrupt, err = foldSeasonRows(ctx, tx, fold, strict); err != nil {
			return err
		}
		if corrupt > 0 && !strict {
			logError("almanac fold: replaced %d corrupt almanac_season_counts row(s) of month %d; their other days are lost", corrupt, fold.YearMonth)
			first, last := almanacWSPRMonthDays(fold.YearMonth)
			if _, err := tx.Exec(ctx, almanacClearCompleteSQL, first, last, almanacSeasonLayerPSKR); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, almanacFoldActivitySQL, fold.YearMonth, almanacSeasonLayerPSKR,
			int32(fold.dayMaskBit())); err != nil {
			return err
		}
	}
	// Totals of the live flush stay as they are: raising them to the daily sums
	// would hide a mismatch from the next comparison.
	if slots, totals := fold.nonZeroSlotTotals(); len(slots) > 0 && (seeded || len(counted) == 0) {
		if _, err := tx.Exec(ctx, almanacWSPRSetMetaSQL, seededKey, "1"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, almanacFoldIngestSeedSQL, day, almanacSeasonLayerPSKR, slots, totals); err != nil {
			return err
		}
	}
	if !intact {
		logInfo("almanac fold: day %s stored without the completeness mark: %v", almanacDayString(day), errAlmanacDayNotIntact)
		return nil
	}
	if strict && corrupt > 0 {
		return fmt.Errorf("%d row(s) of month %d: %w", corrupt, fold.YearMonth, errAlmanacDamagedRows)
	}
	stored, err := readBackDay(ctx, tx, fold)
	if err != nil {
		return err
	}
	if stored != fold.Sums {
		err := fmt.Errorf("stored counts %+v differ from the daily table %+v", stored, fold.Sums)
		if strict {
			return err
		}
		logError("almanac fold: day %s stored without the completeness mark: %v", almanacDayString(day), err)
		return nil
	}
	_, err = tx.Exec(ctx, almanacMarkCompleteSQL, day, almanacSeasonLayerPSKR, stored.Count, time.Now().Unix())
	return err
}

// readSlotTotals reads (slot, total) rows.
func readSlotTotals(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, sql string, args ...any) (map[int]int64, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out := make(map[int]int64, almanacSeasonSlotsPerDay)
	var slot int
	var total int64
	_, err = pgx.ForEachRow(rows, []any{&slot, &total}, func() error {
		out[slot] = total
		return nil
	})
	return out, err
}

// readBackDay adds up the day's cells as stored.
func readBackDay(ctx context.Context, tx pgx.Tx, fold *almanacDayFold) (almanacDaySums, error) {
	var sums almanacDaySums
	from := almanacSegmentOffset(fold.DayOfMonth)
	rows, err := tx.Query(ctx, almanacReadBackSQL, int32(fold.YearMonth), almanacSeasonLayerPSKR)
	if err != nil {
		return sums, err
	}
	var counts []byte
	_, err = pgx.ForEachRow(rows, []any{&counts}, func() error {
		return almanacSparseEachFull(counts, func(c *almanacCell) {
			if c.Pos >= from && c.Pos < from+almanacSeasonSlotsPerDay {
				sums.add(c)
			}
		})
	})
	return sums, err
}

// repairDay stores a day again that was folded before the counts were
// complete. All or nothing: without the proof of foldDayInTx the stored values
// stay as they are. A day above the watermark is refused, its spots can still
// arrive.
func (p *pgAlmanacFoldStore) repairDay(ctx context.Context, day int64) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	w, ok, err := readAlmanacWatermark(ctx, tx, true)
	if err != nil {
		return err
	}
	if !ok || day > w {
		return fmt.Errorf("day %s is not folded yet", almanacDayString(day))
	}
	since, hasSince, err := readAlmanacSNRSince(ctx, tx)
	if err != nil {
		return err
	}
	err = foldDayInTx(ctx, tx, day, almanacFoldUsesSNR(day, since, hasSince), true)
	if err != nil && !errors.Is(err, errAlmanacDamagedRows) {
		return err
	}
	if cerr := tx.Commit(ctx); cerr != nil {
		return cerr
	}
	return err
}

// unprovenDays lists the folded days ≥ from that the daily table still holds
// and that have no completeness mark, oldest first.
func (p *pgAlmanacFoldStore) unprovenDays(ctx context.Context, from int64) ([]int64, error) {
	w, ok, err := readAlmanacWatermark(ctx, p.pool, false)
	if err != nil || !ok {
		return nil, err
	}
	rows, err := p.pool.Query(ctx, almanacUnprovenDaysSQL, from, w, almanacSeasonLayerPSKR)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// oldestRepairable is the oldest day in [from, below) that the repair can
// still bring into the record. skip names the days that it gave up.
func (p *pgAlmanacFoldStore) oldestRepairable(ctx context.Context, from, below int64, skip func(int64) bool) (int64, bool, error) {
	days, err := p.unprovenDays(ctx, from)
	if err != nil {
		return 0, false, err
	}
	for _, d := range days {
		if d >= below {
			break
		}
		if skip(d) {
			continue
		}
		counted, err := readSlotTotals(ctx, p.pool, almanacIngestDaySQL, d, almanacSeasonLayerPSKR)
		if err != nil {
			return 0, false, err
		}
		daily, err := readSlotTotals(ctx, p.pool, almanacDailySlotSumsSQL, d)
		if err != nil {
			return 0, false, err
		}
		if maps.Equal(counted, daily) {
			return d, true, nil
		}
	}
	return 0, false, nil
}

// vacuumSeasonCounts makes the space of replaced rows usable again.
func (p *pgAlmanacFoldStore) vacuumSeasonCounts(ctx context.Context) error {
	_, err := p.pool.Exec(ctx, `VACUUM (TRUNCATE false) almanac_season_counts`)
	return err
}

// refoldDay re-runs the fold transaction for an already folded day without
// the watermark check and without moving the watermark (the SNR backfill,
// almanac_snr_backfill.go, re-folds days whose daily rows gained SNR
// counters). It takes the same watermark row lock as foldDay and
// forceAdvance, so it serializes with the fold ticker.
func (p *pgAlmanacFoldStore) refoldDay(ctx context.Context, day int64, withSNR bool) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, ok, err := readAlmanacWatermark(ctx, tx, true); err != nil {
		return err
	} else if !ok {
		return errors.New("almanac watermark missing")
	}
	if err := foldDayInTx(ctx, tx, day, withSNR, false); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// almanacFoldPlanStmts run inside the fold transaction before the cursor is
// declared (see foldSeasonRows).
var almanacFoldPlanStmts = []string{
	`ANALYZE almanac_fold_seg`,
	`SET LOCAL cursor_tuple_fraction = 1.0`,
	`SET LOCAL enable_nestloop = off`,
}

// foldSeasonRows writes the day's segments into almanac_season_counts inside
// the fold transaction. The sparse encoding can't be patched in SQL, so:
//
//  1. COPY the day's keys into almanac_fold_seg;
//  2. stream the existing rows of those keys through a cursor in batches,
//     replace the day's 48-slot segment in Go (almanacSparseReplaceDay) and
//     COPY each re-encoded batch into almanac_fold_new;
//  3. COPY fresh encodings for the keys that had no row yet;
//  4. upsert almanac_fold_new with SET counts = EXCLUDED.counts.
//
// Merged keys are removed from fold.Segments as they are written, so the
// map shrinks while the cursor drains (activity is derived from
// almanac_fold_seg, the ingest seed from fold.SlotTotals). Returns how many
// undecodable rows were replaced, or left alone with keepDamaged.
func foldSeasonRows(ctx context.Context, tx pgx.Tx, fold *almanacDayFold, keepDamaged bool) (corrupt int, err error) {
	if _, err := tx.Exec(ctx, almanacFoldTempTableSQL); err != nil {
		return corrupt, err
	}
	if _, err := tx.Exec(ctx, almanacFoldNewTableSQL); err != nil {
		return corrupt, err
	}
	// Stream the keys straight from the map (no [][]any copy).
	next, stop := iter.Pull2(maps.All(fold.Segments))
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"almanac_fold_seg"},
		[]string{"grid4", "band", "region"}, pgx.CopyFromFunc(func() ([]any, error) {
			k, _, ok := next()
			if !ok {
				return nil, nil
			}
			return []any{k.Grid4, k.Band, k.Region}, nil
		}))
	stop()
	if err != nil {
		return corrupt, err
	}

	// Pin the cursor plan. Right after a fold adds a new month's rows the
	// season table's statistics are stale and the temp table has none, and a
	// cursor is planned for fast-start (cursor_tuple_fraction 0.1): prod picked
	// a nested loop that ran one FETCH for >56 s (2026-09-28) while the hash
	// join takes ~0.3 s. SET LOCAL scopes both settings to this transaction.
	for _, stmt := range almanacFoldPlanStmts {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			return corrupt, err
		}
	}
	if _, err := tx.Exec(ctx, almanacFoldDeclareSQL, pgx.QueryExecModeSimpleProtocol,
		int32(fold.YearMonth), almanacSeasonLayerPSKR); err != nil {
		return corrupt, err
	}
	newCols := []string{"grid4", "band", "region", "counts"}
	batch := make([][]any, 0, almanacFoldFetchBatch)
	for {
		batch = batch[:0]
		fetched := 0
		rows, err := tx.Query(ctx, almanacFoldFetchSQL, pgx.QueryExecModeSimpleProtocol)
		if err != nil {
			return corrupt, err
		}
		for rows.Next() {
			var (
				k   almanacSegKey
				old []byte
			)
			fetched++
			if err := rows.Scan(&k.Grid4, &k.Band, &k.Region, &old); err != nil {
				rows.Close()
				return corrupt, err
			}
			cells, ok := fold.Segments[k]
			if !ok {
				continue // cannot happen: the cursor joins the day's keys
			}
			enc, bad, err := almanacFoldRow(old, fold.DayOfMonth, cells)
			if err != nil {
				rows.Close()
				return corrupt, fmt.Errorf("season row %s/%s/%s/%d: %w", k.Grid4, k.Band, k.Region, fold.YearMonth, err)
			}
			if bad {
				corrupt++
			}
			delete(fold.Segments, k)
			if bad && keepDamaged {
				continue
			}
			batch = append(batch, []any{k.Grid4, k.Band, k.Region, enc})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return corrupt, err
		}
		if fetched == 0 {
			break
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"almanac_fold_new"}, newCols, pgx.CopyFromRows(batch)); err != nil {
			return corrupt, err
		}
	}
	if _, err := tx.Exec(ctx, almanacFoldCloseSQL, pgx.QueryExecModeSimpleProtocol); err != nil {
		return corrupt, err
	}

	// Keys without an existing row: fresh encodings, streamed.
	next, stop = iter.Pull2(maps.All(fold.Segments))
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"almanac_fold_new"}, newCols,
		pgx.CopyFromFunc(func() ([]any, error) {
			k, cells, ok := next()
			if !ok {
				return nil, nil
			}
			enc, _ := almanacSparseReplaceDay(nil, fold.DayOfMonth, cells)
			return []any{k.Grid4, k.Band, k.Region, enc}, nil
		}))
	stop()
	if err != nil {
		return corrupt, err
	}
	_, err = tx.Exec(ctx, almanacFoldUpsertSQL, int32(fold.YearMonth), almanacSeasonLayerPSKR)
	return corrupt, err
}

// forceAdvance moves the watermark to newWatermark, recording every skipped
// day in almanac_lost_days, in one transaction holding the watermark row lock
// (so a concurrent fold either commits first or sees the new watermark).
func (p *pgAlmanacFoldStore) forceAdvance(ctx context.Context, newWatermark int64, reason string) (int64, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	w, ok, err := readAlmanacWatermark(ctx, tx, true)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errors.New("almanac watermark missing")
	}
	days := almanacLostDayRange(w, newWatermark)
	if len(days) == 0 {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, almanacRecordLostSQL, days, reason, time.Now().Unix()); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, almanacSetWatermarkSQL, almanacFoldWatermarkKey, strconv.FormatInt(newWatermark, 10)); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return int64(len(days)), nil
}

func (p *pgAlmanacFoldStore) lostDayCount(ctx context.Context) (int64, error) {
	var n int64
	err := p.pool.QueryRow(ctx, `SELECT count(*) FROM almanac_lost_days`).Scan(&n)
	return n, err
}
