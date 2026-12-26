package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type fakeRecordRepairStore struct {
	days    []int64
	fail    map[int64][]error // errors of the next attempts per day
	calls   []int64
	vacuums int
	later   []int64 // days that lose their mark after the first "done"
}

var errStopRepair = errors.New("test over")

func (f *fakeRecordRepairStore) unprovenDays(context.Context, int64) ([]int64, error) {
	return slices.Clone(f.days), nil
}

func (f *fakeRecordRepairStore) repairDay(_ context.Context, d int64) error {
	f.calls = append(f.calls, d)
	if errs := f.fail[d]; len(errs) > 0 {
		f.fail[d] = errs[1:]
		return errs[0]
	}
	f.days = slices.DeleteFunc(f.days, func(x int64) bool { return x == d })
	return nil
}

func (f *fakeRecordRepairStore) vacuumSeasonCounts(context.Context) error { f.vacuums++; return nil }

func newTestRecordRepair(st *fakeRecordRepairStore, disk ...float64) (*almanacRecordRepair, *[]time.Duration) {
	var pauses []time.Duration
	rechecks := 1
	return &almanacRecordRepair{
		store: st,
		diskProbe: func() (float64, error) {
			if len(disk) == 0 {
				return 0.5, nil
			}
			d := disk[0]
			disk = disk[1:]
			if d < 0 {
				return 0, errors.New("no probe")
			}
			return d, nil
		},
		pause: func(_ context.Context, d time.Duration) error {
			pauses = append(pauses, d)
			if d == almanacRecordRepairRecheck {
				if rechecks--; rechecks < 0 {
					return errStopRepair
				}
				st.days = append(st.days, st.later...)
				st.later = nil
			}
			return nil
		},
	}, &pauses
}

func TestAlmanacRecordRepairRun(t *testing.T) {
	st := &fakeRecordRepairStore{days: []int64{10, 11, 12, 13}, later: []int64{14}, fail: map[int64][]error{
		11: {errors.New("lock timeout")}, // works at the second attempt
		12: {fmt.Errorf("x: %w", errAlmanacDayNotIntact)},
	}}
	r, pauses := newTestRecordRepair(st)
	if err := r.run(context.Background()); err != errStopRepair {
		t.Fatal(err)
	}
	if want := []int64{10, 11, 12, 13, 11, 14}; !slices.Equal(st.calls, want) {
		t.Fatalf("attempts %v, want %v", st.calls, want)
	}
	got := r.stats()
	if got.State != "done" || got.RepairedDays != 4 || got.RemainingDays != 0 || !slices.Equal(got.SkippedDays, []string{almanacDayString(12)}) || got.LastError == "" {
		t.Fatalf("stats = %+v", got)
	}
	if !r.gaveUp(12) || r.gaveUp(11) || st.vacuums != 5 || !slices.Contains(*pauses, almanacRecordRepairRetry) {
		t.Fatalf("vacuums %d, pauses %v", st.vacuums, *pauses)
	}
}

func TestAlmanacRecordRepairWaitsForDisk(t *testing.T) {
	st := &fakeRecordRepairStore{days: []int64{10, 11}}
	r, pauses := newTestRecordRepair(st, 0.80, 0.90, -1, almanacRecordRepairMaxDisk, 0.80)
	pause := r.pause
	r.pause = func(ctx context.Context, d time.Duration) error {
		if d == almanacRecordRepairDiskPoll {
			if !slices.Equal(st.calls, []int64{10}) || r.stats().State != "disk_full" {
				t.Errorf("while the disk is full: attempts %v, state %q", st.calls, r.stats().State)
			}
		}
		return pause(ctx, d)
	}
	if err := r.run(context.Background()); err != errStopRepair || !slices.Equal(st.calls, []int64{10, 11}) {
		t.Fatalf("attempts %v, %v", st.calls, err)
	}
	polls := 0
	for _, p := range *pauses {
		if p == almanacRecordRepairDiskPoll {
			polls++
		}
	}
	if polls != 3 {
		t.Fatalf("%d disk polls, want 3 (full, no probe, at the limit)", polls)
	}
}

// TestAlmanacRecordAgainstPostgres checks the proof, the mark and the repair
// on a scratch database:
// HORST_TEST_POSTGRES_DSN=postgres://... go test -run AlmanacRecordAgainstPostgres
func TestAlmanacRecordAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("HORST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set HORST_TEST_POSTGRES_DSN to a scratch database")
	}
	ctx := context.Background()
	s, err := newDxPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	clean := func() {
		exec(`TRUNCATE dx_region_baseline_daily, almanac_season_counts, almanac_area_activity, almanac_ingest_slots, almanac_lost_days, almanac_complete_days`)
		exec(`DELETE FROM dx_meta WHERE k = ANY($1) OR k LIKE $2`, []string{almanacFoldWatermarkKey, almanacSNRSinceKey}, almanacSeededDayPrefix+"%")
	}
	clean()
	defer clean()

	first := utcDayIndex(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC).Unix())
	exec(`INSERT INTO dx_meta (k, v) VALUES ($1, $2), ($3, $4)`, almanacFoldWatermarkKey, fmt.Sprint(first+3), almanacSNRSinceKey, fmt.Sprint(first))
	key := almanacSegKey{"JO32", "20m", "NA"}
	store := &pgAlmanacFoldStore{pool: pool}
	addDaily := func(day int64, slot, n int) {
		exec(`INSERT INTO dx_region_baseline_daily (target_grid4, band, region, day_index, slot_of_day, spot_count, snr_spots, snr_ge_m20, snr_ge_m15, snr_ge_m10, snr_ge_m5, snr_ge_0)
			VALUES ($1,$2,$3,$4,$5,$6::int,$6::int,$6::int,$6::int/2,$6::int/2,0,0)`, key.Grid4, key.Band, key.Region, day, slot, n)
	}
	counted := func(day int64, slot, n int) { exec(almanacIngestSlotFlushSQL, day, slot, almanacSeasonLayerPSKR, n) }
	readRow := func() (cells []almanacCell) {
		t.Helper()
		var b []byte
		if err := pool.QueryRow(ctx, `SELECT counts FROM almanac_season_counts WHERE grid4=$1 AND band=$2 AND region=$3 AND year_month=202611`, key.Grid4, key.Band, key.Region).Scan(&b); err != nil {
			t.Fatal(err)
		}
		if err := almanacSparseEachFull(b, func(c *almanacCell) { cells = append(cells, *c) }); err != nil {
			t.Fatal(err)
		}
		return cells
	}
	marks := func() (days []int64) {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT day_index - $1 FROM almanac_complete_days WHERE spot_total > 0 ORDER BY 1`, first)
		if err != nil {
			t.Fatal(err)
		}
		var d int64
		for rows.Next() {
			if err := rows.Scan(&d); err != nil {
				t.Fatal(err)
			}
			days = append(days, d)
		}
		return days
	}

	// The record before the repair: day 0 is only here, days 1 and 2 are cut off.
	var dense [almanacSeasonCountsLen]byte
	pos := func(day int64, slot int) int {
		_, dom := almanacYearMonthDOM(day)
		return almanacSegmentOffset(dom) + slot
	}
	dense[pos(first, 7)], dense[pos(first+1, 7)], dense[pos(first+2, 7)] = 255, 255, 255
	exec(`INSERT INTO almanac_season_counts VALUES ($1,$2,$3,202611,'pskr',$4)`, key.Grid4, key.Band, key.Region, almanacSparseEncodeV2(&dense, nil))
	addDaily(first+1, 7, 100_000)
	counted(first+1, 7, 100_000)
	addDaily(first+2, 7, 40) // partly pruned: 900 were counted
	counted(first+2, 7, 900)
	addDaily(first+3, 9, 3000) // folded with a mark below
	counted(first+3, 9, 3000)
	addDaily(first+4, 9, 1) // above the watermark
	counted(first+4, 9, 1)

	if days, err := store.unprovenDays(ctx, 0); err != nil || !slices.Equal(days, []int64{first + 1, first + 2, first + 3}) {
		t.Fatalf("unproven = %v, %v", days, err)
	}
	if d, ok, err := store.oldestRepairable(ctx, first+2, first+4, func(int64) bool { return false }); err != nil || !ok || d != first+3 {
		t.Fatalf("oldest repairable = %d, %v, %v (the partly pruned day must not count)", d-first, ok, err)
	}
	if err := store.repairDay(ctx, first+2); !errors.Is(err, errAlmanacDayNotIntact) {
		t.Fatalf("partly pruned day: %v", err)
	}
	if err := store.repairDay(ctx, first+4); err == nil {
		t.Fatal("a day above the watermark was repaired")
	}
	bins := func(n uint32) [almanacSNRBins]uint32 { return [almanacSNRBins]uint32{1: n / 2, 3: n / 2} }
	want := []almanacCell{
		{Pos: pos(first, 7), Count: 255},
		{Pos: pos(first+1, 7), Count: 100_000, Bins: bins(100_000)},
		{Pos: pos(first+2, 7), Count: 255},
		{Pos: pos(first+3, 9), Count: 3000, Bins: bins(3000)},
	}
	for round := 1; round <= 2; round++ { // the second round changes nothing
		for _, d := range []int64{first + 1, first + 3} {
			if err := store.repairDay(ctx, d); err != nil {
				t.Fatal(err)
			}
		}
		if got := readRow(); !slices.Equal(got, want) {
			t.Fatalf("round %d: %+v", round, got)
		}
		if got := marks(); !slices.Equal(got, []int64{1, 3}) {
			t.Fatalf("round %d: marks %v", round, got)
		}
	}
	if err := store.vacuumSeasonCounts(ctx); err != nil {
		t.Fatal(err)
	}

	// The nightly fold marks a good day and stores a bad one without a mark.
	if w, err := store.foldDay(ctx, first+4); err != nil || w != first+4 {
		t.Fatalf("fold: %d, %v", w-first, err)
	}
	addDaily(first+5, 9, 5)
	counted(first+5, 9, 6)
	if w, err := store.foldDay(ctx, first+5); err != nil || w != first+5 {
		t.Fatalf("fold of a day without proof: %d, %v", w-first, err)
	}
	if got := marks(); !slices.Equal(got, []int64{1, 3, 4}) {
		t.Fatalf("marks after the fold: %v", got)
	}

	// The repair must not accept these days later: more in the daily table than
	// was counted, and no counted totals at all.
	addDaily(first+6, 9, 50)
	counted(first+6, 9, 5)
	addDaily(first+7, 9, 50)
	for d := first + 6; d <= first+7; d++ {
		if w, err := store.foldDay(ctx, d); err != nil || w != d {
			t.Fatalf("fold: %d, %v", w-first, err)
		}
		if err := store.repairDay(ctx, d); !errors.Is(err, errAlmanacDayNotIntact) {
			t.Fatalf("day %d was repaired without proof: %v", d-first, err)
		}
	}
	var alive int64
	if err := pool.QueryRow(ctx, `SELECT spot_total FROM almanac_ingest_slots WHERE day_index = $1`, first+7).Scan(&alive); err != nil || alive != 50 {
		t.Fatalf("day without totals: seeded %d, %v", alive, err)
	}

	// A damaged row: the repair leaves it alone but stores the other rows of
	// the day. The fold replaces it and
	// takes back the marks of the month.
	exec(`UPDATE almanac_season_counts SET counts = '\x02ff'`)
	exec(`INSERT INTO dx_region_baseline_daily (target_grid4, band, region, day_index, slot_of_day, spot_count, snr_spots) VALUES ('JO33','20m','NA',$1,8,700,700)`, first+1)
	counted(first+1, 8, 700)
	if err := store.repairDay(ctx, first+1); !errors.Is(err, errAlmanacDamagedRows) {
		t.Fatalf("repair over a damaged row: %v", err)
	}
	var damaged, other []byte
	if err := pool.QueryRow(ctx, `SELECT (SELECT counts FROM almanac_season_counts WHERE grid4='JO32'), (SELECT counts FROM almanac_season_counts WHERE grid4='JO33')`).Scan(&damaged, &other); err != nil {
		t.Fatal(err)
	}
	if wantOther := almanacSparseEncodeCells([]almanacCell{{Pos: pos(first+1, 8), Count: 700, Bins: [almanacSNRBins]uint32{700}}}); !slices.Equal(damaged, []byte{0x02, 0xff}) || !slices.Equal(other, wantOther) {
		t.Fatalf("after the repair: damaged row %x, other row %x", damaged, other)
	}
	if got := marks(); !slices.Equal(got, []int64{3, 4}) {
		t.Fatalf("marks after the repair over a damaged row: %v", got)
	}
	addDaily(first+8, 9, 5)
	counted(first+8, 9, 5)
	if _, err := store.foldDay(ctx, first+8); err != nil {
		t.Fatal(err)
	}
	if got := marks(); !slices.Equal(got, []int64{8}) {
		t.Fatalf("marks after the damaged row was replaced: %v", got)
	}
}
