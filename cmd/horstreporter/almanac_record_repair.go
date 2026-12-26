package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// almanac_record_repair.go brings the days that dx_region_baseline_daily still
// holds into the seasonal record with their complete counts. Until encoding
// version 3 (almanac_sparse.go) a cell's count stopped at 255, so on busy
// bands more than half of the reports were lost.
//
// The job needs no state of its own: a repaired day has a row in
// almanac_complete_days, so every start continues with the days that have
// none. It takes one day per transaction (pgAlmanacFoldStore.repairDay), waits
// while the disk is nearly full, and vacuums after each day so that the next
// day uses the space of the replaced rows. The daily table's prune waits for
// days that are not repaired yet (almanacFolder.holdForRepair).

const (
	almanacRecordRepairStartDelay = 5 * time.Minute // after the first fold tick
	almanacRecordRepairDayPause   = 30 * time.Second
	almanacRecordRepairDayTimeout = 5 * time.Minute
	almanacRecordRepairVacTimeout = 15 * time.Minute
	// almanacRecordRepairRetry: days that failed (a lock, a timeout) are tried
	// again after this pause.
	almanacRecordRepairRetry = time.Hour
	// almanacRecordRepairRecheck: the fold can store a day without a mark, or
	// take marks back when it replaces a damaged row.
	almanacRecordRepairRecheck = 6 * time.Hour
	// almanacRecordRepairMaxDisk: no day is written at or above this usage.
	almanacRecordRepairMaxDisk  = 0.88
	almanacRecordRepairDiskPoll = 10 * time.Minute
)

type almanacRecordRepairStore interface {
	unprovenDays(ctx context.Context, from int64) ([]int64, error)
	repairDay(ctx context.Context, day int64) error
	vacuumSeasonCounts(ctx context.Context) error
}

// almanacRecordStats is postgres.almanac_record in /api/stats.
type almanacRecordStats struct {
	// State is waiting (start delay or retry pause), running, disk_full
	// (paused until space is free) or done.
	State        string `json:"state"`
	RepairedDays int    `json:"repaired_days"` // by this process
	// RemainingDays still wait for their repair.
	RemainingDays int `json:"remaining_days"`
	// SkippedDays cannot be repaired: the daily table does not hold exactly
	// what was counted, or the seasonal table has damaged rows.
	SkippedDays   []string `json:"skipped_days,omitempty"`
	LastError     string   `json:"last_error,omitempty"`
	LastErrorUnix int64    `json:"last_error_unix,omitempty"`
}

type almanacRecordRepair struct {
	store     almanacRecordRepairStore
	diskProbe func() (float64, error)
	pause     func(context.Context, time.Duration) error

	mu      sync.Mutex
	st      almanacRecordStats
	skipped map[int64]bool // days that this process gave up
}

// almanacRecordRepairState is the process-wide job (nil: not started).
var almanacRecordRepairState *almanacRecordRepair

func (r *almanacRecordRepair) stats() *almanacRecordStats {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st := r.st
	return &st
}

func (r *almanacRecordRepair) update(f func(*almanacRecordStats)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f(&r.st)
}

func (r *almanacRecordRepair) gaveUp(day int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.skipped[day]
}

func (r *almanacRecordRepair) fail(err error) {
	logError("almanac record repair: %v", err)
	r.update(func(st *almanacRecordStats) { st.LastError, st.LastErrorUnix = err.Error(), time.Now().Unix() })
}

// waitForDisk returns once the disk has room. A failed probe counts as full.
func (r *almanacRecordRepair) waitForDisk(ctx context.Context) error {
	for waited := false; ; waited = true {
		used, err := r.diskProbe()
		if err == nil && used < almanacRecordRepairMaxDisk {
			r.update(func(st *almanacRecordStats) { st.State = "running" })
			return nil
		}
		if !waited {
			r.fail(fmt.Errorf("paused: disk %.0f%% used (limit %.0f%%), probe error: %v", used*100, almanacRecordRepairMaxDisk*100, err))
			r.update(func(st *almanacRecordStats) { st.State = "disk_full" })
		}
		if err := r.pause(ctx, almanacRecordRepairDiskPoll); err != nil {
			return err
		}
	}
}

// run repairs every unproven day, then looks again from time to time. It
// returns only when ctx ends.
func (r *almanacRecordRepair) run(ctx context.Context) error {
	for {
		failed, err := r.pass(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.fail(err)
		} else if failed == 0 {
			r.update(func(st *almanacRecordStats) { st.State = "done" })
			if err := r.pause(ctx, almanacRecordRepairRecheck); err != nil {
				return err
			}
			continue
		}
		r.update(func(st *almanacRecordStats) { st.State = "waiting" })
		if err := r.pause(ctx, almanacRecordRepairRetry); err != nil {
			return err
		}
	}
}

// pass tries every unproven day once, oldest first (the prune reaches it
// first), and returns how many failed.
func (r *almanacRecordRepair) pass(ctx context.Context) (failed int, err error) {
	all, err := r.store.unprovenDays(ctx, 0)
	if err != nil {
		return 0, fmt.Errorf("list of days: %w", err)
	}
	days := all[:0]
	for _, d := range all {
		if !r.gaveUp(d) {
			days = append(days, d)
		}
	}
	r.update(func(st *almanacRecordStats) { st.RemainingDays = len(days) })
	for _, d := range days {
		if err := r.waitForDisk(ctx); err != nil {
			return failed, err
		}
		started := time.Now()
		dctx, cancel := context.WithTimeout(ctx, almanacRecordRepairDayTimeout)
		err := r.store.repairDay(dctx, d)
		cancel()
		switch {
		case errors.Is(err, errAlmanacDayNotIntact), errors.Is(err, errAlmanacDamagedRows):
			r.fail(fmt.Errorf("day %s cannot be completed: %w", almanacDayString(d), err))
			r.update(func(st *almanacRecordStats) {
				if r.skipped == nil {
					r.skipped = map[int64]bool{}
				}
				r.skipped[d] = true
				st.RemainingDays--
				st.SkippedDays = append(st.SkippedDays[:len(st.SkippedDays):len(st.SkippedDays)], almanacDayString(d))
			})
			continue
		case err != nil:
			if ctx.Err() != nil {
				return failed, ctx.Err()
			}
			failed++
			r.fail(fmt.Errorf("day %s: %w", almanacDayString(d), err))
		default:
			logInfo("almanac record repair: day %s stored completely in %s", almanacDayString(d), time.Since(started).Round(time.Millisecond))
			r.update(func(st *almanacRecordStats) { st.RepairedDays++; st.RemainingDays-- })
		}
		// Also after a failure: a rolled back day leaves dead rows as well.
		vctx, cancel := context.WithTimeout(ctx, almanacRecordRepairVacTimeout)
		if err := r.store.vacuumSeasonCounts(vctx); err != nil {
			r.fail(fmt.Errorf("vacuum: %w", err)) // autovacuum gets there later
		}
		cancel()
		if err := r.pause(ctx, almanacRecordRepairDayPause); err != nil {
			return failed, err
		}
	}
	return failed, nil
}

// startAlmanacRecordRepair runs the repair in the background until the store
// closes. From then on the prune waits for it.
func startAlmanacRecordRepair(st *dxPostgresStore, f *almanacFolder, diskPath string) {
	r := &almanacRecordRepair{
		store:     &pgAlmanacFoldStore{pool: st.pool},
		diskProbe: func() (float64, error) { return almanacDiskUsedFraction(diskPath) },
		pause:     almanacSleep,
		st:        almanacRecordStats{State: "waiting"},
	}
	almanacRecordRepairState = r
	f.repair = r
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-st.stopCh
		cancel()
	}()
	go func() {
		if almanacSleep(ctx, almanacRecordRepairStartDelay) == nil {
			_ = r.run(ctx) // ends with ctx; failures are logged by fail
		}
	}()
}
