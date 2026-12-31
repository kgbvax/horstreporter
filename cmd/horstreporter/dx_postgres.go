package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"horstreporter/internal/maidenhead"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultDxPostgresDSN = "postgres://dxuser@localhost:5432/dxdata?sslmode=disable"

const (
	dxBaselineFlushInterval   = 2000 * time.Millisecond
	dxBaselineFlushMaxPending = 2048

	// A flush commits in chunks, each with its own deadline, so a backlog left
	// by an outage drains over several transactions. As one transaction with
	// one deadline it could outgrow the deadline and never commit again.
	dxBaselineFlushChunkKeys = 2000
	dxFlushChunkTimeout      = 4 * time.Second
	// The budgets bound one flush pass, so baseline and raw spots take turns
	// while a backlog drains. What is left waits for the next tick.
	dxBaselineFlushBudget = 20 * time.Second
	dxRawFlushBudget      = 10 * time.Second
	dxShutdownFlushBudget = 5 * time.Second
	// dxFlushMaxPrealloc caps the size hint of the fresh pending buffers: they
	// are allocated under the store lock, also right after a failed flush of a
	// large backlog.
	dxFlushMaxPrealloc = 4096
)

type dxPostgresStore struct {
	pool *pgxpool.Pool

	mu              sync.Mutex
	pendingGlobal   map[baselineGlobalKey]baselineDelta
	pendingRegion   map[dxPulseRegionBaselineDailyKey]regionDelta
	pendingCluster  map[clusterBaselineKey]baselineDelta
	pendingRawSpots []rawSpotRow
	gaps            gapRecord // ingest_gaps.go

	flushCh   chan struct{}
	stopCh    chan struct{}
	closeOnce *sync.Once
	wg        sync.WaitGroup

	// Flush health instrumentation. Flush failures were logged one INFO line
	// at a time for 11 days (Aug 28 – Sep 7 2026) without anyone noticing,
	// which is how a multi-week persistence outage went unseen until a crash
	// wiped the (then-unlogged) raw table. Streak counters escalate the log
	// line and feed /api/stats.
	rawFlushLastOKUnix      atomic.Int64
	rawFlushFailStreak      atomic.Int64
	baselineFlushLastOKUnix atomic.Int64
	baselineFlushFailStreak atomic.Int64

	// baselineStatsCache memoizes the display-only baseline stats (bucket/event
	// planner estimates + the baseline_first_observed_at history span). These
	// change on the scale of minutes but baselineStats ran 2–3 PG round-trips on
	// every /api/dx_conditions poll (~15s per active browser). 60s TTL.
	// baselinePairs caches the all-bands baseline indexes allBandBaselinePairs
	// serves to every dx_conditions / hot_bands request (baseline_pairs_cache.go).
	baselinePairs baselinePairsCache

	baselineStatsMu   sync.Mutex
	baselineStatsAt   int64
	baselineStatsBkt  int
	baselineStatsEv   int
	baselineStatsHist int

	// clusterCoverage memoizes the cluster table's coverage relative to the
	// global table (see clusterCoverage). Two full-table SUMs, so it refreshes
	// hourly in the background rather than per request.
	clusterCoverageMu         sync.Mutex
	clusterCoverageAt         int64
	clusterCoverageTriedAt    int64
	clusterCoverageVal        float64
	clusterCoverageRefreshing bool
	// clusterCoverageReady gates the first computation until the startup
	// cluster backfill (ensureDxBaselineCluster) has finished: a coverage
	// taken from a half-backfilled table would be cached for an hour and
	// overstate every cluster rate once the backfill completes.
	clusterCoverageReady atomic.Bool

	// Almanac (plan U3). regionLateDrops counts live region-baseline keys
	// dropped by the observe() timestamp clamp. inflightRegion is the region
	// batch a running flush has swapped out but not yet committed (guarded by
	// mu): the fold's finality rule treats it as pending. almanacFold is the
	// fold driver when -almanac-fold-enable is on; nil leaves the prune ungated.
	regionLateDrops atomic.Int64
	// regionOverflowDrops counts region-baseline keys refused because the
	// unflushed backlog was at dxPendingRegionMaxKeys.
	regionOverflowDrops atomic.Int64
	inflightRegion      map[dxPulseRegionBaselineDailyKey]regionDelta
	almanacFold         atomic.Pointer[almanacFolder]
	// pruneGateFailStreak counts consecutive region-baseline prunes whose
	// fold gate (dxRegionPruneCutoff) could not be evaluated, so the
	// dx_region_baseline_daily prune was skipped (0 = healthy).
	pruneGateFailStreak atomic.Int64
	// snrColumns: the Almanac SNR counter columns of dx_region_baseline_daily
	// exist (KTD13, ensureRegionSNRColumns). False when the startup ALTER
	// failed: the flush then writes spot_count only and the Almanac reports
	// SNR tiers unavailable.
	snrColumns atomic.Bool
}

// regionDelta is one pending dx_region_baseline_daily delta (Almanac KTD13):
// all spots (spot_count), the spots carrying a real SNR (snr_spots) and,
// cumulatively, those with
// SNR ≥ each almanacSNRTierFloors tier (snr_ge_m20 … snr_ge_0).
type regionDelta struct {
	Count int64
	SNR   int64
	GE    [almanacSNRTiers]int64
}

// add merges o into d (all counters sum).
func (d *regionDelta) add(o regionDelta) {
	d.Count += o.Count
	d.SNR += o.SNR
	for i := range d.GE {
		d.GE[i] += o.GE[i]
	}
}

// observeSpot counts one spot with its SNR. Every spot reaching the region
// baseline is a PSKReporter FT8/FT4 spot (pskrModeFeedsBaseline) and carries a
// real SNR, so snr_spots tracks spot_count for new data; rows written while the
// (since removed) DX-cluster ingest fed the baseline may still have
// snr_spots < spot_count, which the Almanac readers already handle.
func (d *regionDelta) observeSpot(snr int) {
	d.Count++
	d.SNR++
	for i, floor := range almanacSNRTierFloors {
		if snr >= floor {
			d.GE[i]++
		}
	}
}

type baselineDelta struct {
	Count int64
}

type baselineGlobalKey struct {
	Band         string
	SlotOfDay    int
	DistanceTier int
	SnrTier      int
}

type baselinePair struct {
	DistanceTier int
	SnrTier      int
	Count        int64
}

// clusterBaselineKey keys the dx_baseline_cluster table: the 6×6 grid-cluster
// anchor locator + the standard 4-dimension bucket key. Replaces both the old
// per-callsign dx_baseline_target and the 11-region dx_baseline_region tables.
type clusterBaselineKey struct {
	ClusterAnchor string
	Band          string
	SlotOfDay     int
	DistanceTier  int
	SnrTier       int
}

// bandSlotKey indexes the all-bands/all-slots baseline breakdown by (band, slot).
type bandSlotKey struct {
	Band string
	Slot int
}

// rawSpotRow is one spot enqueued for the next flushRawSpots batch. The
// derived columns (source4, upper-trimmed callsigns/locators/mode) are
// precomputed in observe BEFORE the store lock so flushRawSpots can build the
// multi-VALUES INSERT without recomputing per row.
type rawSpotRow struct {
	m                  MQTTMessage
	band               string
	source4            string
	sc, rc, sl, rl, md string
	rawOnly            bool // stored for history only, feeds no baseline (observeRawOnly)
	// sourceType is the source_type column of an RBN / WSPR row ("" = mqtt).
	// Such a row also stores its reporter (sc) as spotter_callsign and m.F as
	// frequency_khz (observeRawSource).
	sourceType string
	quarter    uint32 // arrival quarter in the gap record (ingest_gaps.go)
	rejected   bool   // Postgres refused the row
}

type dxPulseRegionBaselineDailyKey struct {
	TargetGrid4 string
	Band        string
	SlotOfDay   int
	Region      string
	DayIndex    int64
}

func newDxPostgresStore(ctx context.Context, dsn string) (*dxPostgresStore, error) {
	if strings.TrimSpace(dsn) == "" {
		dsn = defaultDxPostgresDSN
	}
	cfg, err := dxPoolConfig(dsn)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	st := &dxPostgresStore{pool: pool}
	st.pendingGlobal = make(map[baselineGlobalKey]baselineDelta, 2048)
	st.pendingRegion = make(map[dxPulseRegionBaselineDailyKey]regionDelta, 2048)
	st.pendingCluster = make(map[clusterBaselineKey]baselineDelta, 2048)
	st.pendingRawSpots = make([]rawSpotRow, 0, 512)
	st.flushCh = make(chan struct{}, 1)
	st.stopCh = make(chan struct{})
	st.closeOnce = &sync.Once{}
	if err := st.initSchema(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	st.startBatchFlusher()
	st.startGapSaver()
	return st, nil
}

// dxPoolMinConns is the pool size the store needs when the DSN does not set
// pool_max_conns: every /api/history slot (historyMaxConcurrent, each holding
// a connection for up to historyQueryTimeout) plus four for the flusher and
// the API queries. pgx's default is max(4, NumCPU), so on a box with four
// cores or fewer the history requests alone could take every connection and
// the flush chunks timed out waiting for one.
const dxPoolMinConns = historyMaxConcurrent + 4

// dxPoolConfig parses the DSN and raises the pool size to dxPoolMinConns
// unless the DSN sets pool_max_conns itself.
func dxPoolConfig(dsn string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(dsn, "pool_max_conns") && cfg.MaxConns < dxPoolMinConns {
		cfg.MaxConns = dxPoolMinConns
	}
	return cfg, nil
}

func (s *dxPostgresStore) Close() {
	if s == nil {
		return
	}
	s.stop()
	if s.pool != nil {
		s.pool.Close()
	}
}

// stop ends the background work after a last flush and records the stop.
func (s *dxPostgresStore) stop() {
	// Guard against double-close: close(s.stopCh) panics if called twice.
	s.closeOnce.Do(func() {
		close(s.stopCh)
		s.wg.Wait()
		if s.pool != nil {
			if err := s.saveGaps(true); err != nil {
				logError("Gap record: the stop is not recorded: %v", err)
			}
		}
	})
}

func (s *dxPostgresStore) startBatchFlusher() {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(dxBaselineFlushInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.flushAll(dxBaselineFlushBudget, dxRawFlushBudget)
			case <-s.flushCh:
				s.flushAll(dxBaselineFlushBudget, dxRawFlushBudget)
			case <-s.stopCh:
				s.flushAll(dxShutdownFlushBudget, dxShutdownFlushBudget)
				return
			}
		}
	}()
}

func (s *dxPostgresStore) signalFlush() {
	select {
	case s.flushCh <- struct{}{}:
	default:
	}
}

// signalFlushIfHealthy asks for an early flush of a full buffer. While flushes
// fail the buffer stays full, so every spot would trigger another attempt that
// swaps and merges the whole backlog under the lock ingest needs. The ticker
// alone retries then.
func (s *dxPostgresStore) signalFlushIfHealthy() {
	if s.baselineFlushFailStreak.Load() == 0 && s.rawFlushFailStreak.Load() == 0 {
		s.signalFlush()
	}
}

// flushAll flushes the baselines, then the raw spots. Each has its own budget:
// a slow baseline flush must not use up the raw spots' time.
func (s *dxPostgresStore) flushAll(baselineBudget, rawBudget time.Duration) {
	if err := s.flushPending(baselineBudget); err != nil {
		s.reportFlushFailure("baseline", err, &s.baselineFlushFailStreak, &s.baselineFlushLastOKUnix)
	} else {
		recordFlushSuccess(&s.baselineFlushFailStreak, &s.baselineFlushLastOKUnix)
	}
	if err := s.flushRawSpots(rawBudget); err != nil {
		s.reportFlushFailure("raw spot", err, &s.rawFlushFailStreak, &s.rawFlushLastOKUnix)
	} else {
		recordFlushSuccess(&s.rawFlushFailStreak, &s.rawFlushLastOKUnix)
	}
}

// flushChunkContext is the context of one flush chunk: the chunk timeout, cut
// short by the shutdown budget when that is smaller.
func flushChunkContext(budget time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), min(dxFlushChunkTimeout, budget))
}

// isBadDataError reports a Postgres data exception (SQLSTATE class 22, such as
// invalid UTF-8): the same rows fail on every retry.
func isBadDataError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && strings.HasPrefix(pgErr.Code, "22")
}

func recordFlushSuccess(streak, lastOK *atomic.Int64) {
	lastOK.Store(time.Now().Unix())
	streak.Store(0)
}

// reportFlushFailure keeps the per-tick INFO line and escalates to an error
// line once failures form a streak. Tick is dxBaselineFlushInterval (2s):
// 15 ≈ 30s of failures, 450 ≈ 15min, then one escalation per hour.
func (s *dxPostgresStore) reportFlushFailure(kind string, err error, streak, lastOK *atomic.Int64) {
	n := streak.Add(1)
	logInfo("DX postgres %s batch flush failed: %v", kind, err)
	if n == 15 || n == 450 || (n > 450 && n%1800 == 0) {
		ago := "never in this process"
		if last := lastOK.Load(); last > 0 {
			ago = time.Since(time.Unix(last, 0)).Round(time.Minute).String()
		}
		logError("DX postgres %s flush has failed %d times consecutively (last success: %s); %s history persistence is DOWN",
			kind, n, ago, kind)
	}
}

// FlushHealth exposes the persistence counters for /api/stats: unix time of
// the last successful flush and the current consecutive-failure streak, for
// the raw-spot and baseline flushes separately.
func (s *dxPostgresStore) FlushHealth() (rawLastOK, rawStreak, baselineLastOK, baselineStreak int64) {
	return s.rawFlushLastOKUnix.Load(), s.rawFlushFailStreak.Load(),
		s.baselineFlushLastOKUnix.Load(), s.baselineFlushFailStreak.Load()
}

// baselineBatch is a set of baseline deltas: a whole flush or one chunk of it.
type baselineBatch struct {
	global  map[baselineGlobalKey]baselineDelta
	region  map[dxPulseRegionBaselineDailyKey]regionDelta
	cluster map[clusterBaselineKey]baselineDelta
}

func newBaselineBatch(size int) baselineBatch {
	return baselineBatch{
		global:  make(map[baselineGlobalKey]baselineDelta, size),
		region:  make(map[dxPulseRegionBaselineDailyKey]regionDelta, size),
		cluster: make(map[clusterBaselineKey]baselineDelta, size),
	}
}

func (b baselineBatch) size() int { return len(b.global) + len(b.region) + len(b.cluster) }

// eachChunk calls fn with successive chunks of at most limit keys and stops at
// the first error. fn may delete the chunk's keys from b.
func (b baselineBatch) eachChunk(limit int, fn func(baselineBatch) error) error {
	chunk := newBaselineBatch(0)
	emit := func(threshold int) error {
		if chunk.size() < threshold {
			return nil
		}
		full := chunk
		chunk = newBaselineBatch(0)
		return fn(full)
	}
	for k, d := range b.global {
		chunk.global[k] = d
		if err := emit(limit); err != nil {
			return err
		}
	}
	for k, d := range b.region {
		chunk.region[k] = d
		if err := emit(limit); err != nil {
			return err
		}
	}
	for k, d := range b.cluster {
		chunk.cluster[k] = d
		if err := emit(limit); err != nil {
			return err
		}
	}
	return emit(1)
}

// errFlushBudgetSpent stops a flush pass between two chunks. It is not a
// failure: the chunks before it are committed.
var errFlushBudgetSpent = errors.New("flush budget spent")

// flushPending writes the pending baseline deltas in chunks of one transaction
// each. Deltas that were not committed go back to the pending maps.
func (s *dxPostgresStore) flushPending(budget time.Duration) error {
	return s.flushPendingVia(budget, dxBaselineFlushChunkKeys, func(chunk baselineBatch) error {
		ctx, cancel := flushChunkContext(budget)
		defer cancel()
		return s.writeBaselineChunk(ctx, chunk)
	})
}

// flushPendingVia is flushPending with the chunk writer injected (tests).
func (s *dxPostgresStore) flushPendingVia(budget time.Duration, chunkKeys int, write func(baselineBatch) error) error {
	s.mu.Lock()
	batch := baselineBatch{global: s.pendingGlobal, region: s.pendingRegion, cluster: s.pendingCluster}
	total := batch.size()
	if total == 0 {
		s.mu.Unlock()
		return nil
	}
	s.pendingGlobal = make(map[baselineGlobalKey]baselineDelta, min(len(batch.global)/2, dxFlushMaxPrealloc)+16)
	s.pendingRegion = make(map[dxPulseRegionBaselineDailyKey]regionDelta, min(len(batch.region)/2, dxFlushMaxPrealloc)+16)
	s.pendingCluster = make(map[clusterBaselineKey]baselineDelta, min(len(batch.cluster)/2, dxFlushMaxPrealloc)+16)
	s.inflightRegion = batch.region
	s.mu.Unlock()
	// Cleared after the last commit or after mergePendingBack re-queued the
	// rest, so uncommitted deltas are always visible to pendingRegionMinDay.
	defer s.setInflightRegion(nil)

	started := time.Now()
	err := batch.eachChunk(chunkKeys, func(chunk baselineBatch) error {
		if time.Since(started) >= budget {
			return errFlushBudgetSpent
		}
		return writeIsolatingBadData(chunk, write, func(done baselineBatch) { s.dropCommitted(batch, done) })
	})
	left := batch.size()
	if left > 0 {
		s.mergePendingBack(batch.global, batch.region, batch.cluster)
	}
	if err != nil && !errors.Is(err, errFlushBudgetSpent) {
		return err
	}
	logDebug("DX postgres baseline batch flushed: %d of %d keys in %s", total-left, total, time.Since(started).Round(time.Millisecond))
	return nil
}

// dropCommitted removes a committed chunk from the running flush. The lock
// guards batch.region, which pendingRegionMinDay reads as inflightRegion.
func (s *dxPostgresStore) dropCommitted(batch, chunk baselineBatch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range chunk.global {
		delete(batch.global, k)
	}
	for k := range chunk.region {
		delete(batch.region, k)
	}
	for k := range chunk.cluster {
		delete(batch.cluster, k)
	}
}

// writeIsolatingBadData writes chunk and calls committed for what is stored.
// When Postgres rejects the data, it halves the chunk until the bad key is
// alone and drops that key, so one malformed value cannot block all later
// flushes.
func writeIsolatingBadData(chunk baselineBatch, write func(baselineBatch) error, committed func(baselineBatch)) error {
	err := write(chunk)
	if err == nil {
		committed(chunk)
		return nil
	}
	if !isBadDataError(err) {
		return err
	}
	n := chunk.size()
	if n <= 1 {
		logError("DX postgres baseline flush: dropped a key that Postgres rejects (%+q): %v", fmt.Sprint(chunk), err)
		committed(chunk)
		return nil
	}
	return chunk.eachChunk((n+1)/2, func(half baselineBatch) error {
		return writeIsolatingBadData(half, write, committed)
	})
}

// writeBaselineChunk commits one chunk: the baseline upserts and the per-slot
// ingest totals in one transaction, so a failed chunk writes no totals either.
func (s *dxPostgresStore) writeBaselineChunk(ctx context.Context, chunk baselineBatch) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	batch := &pgx.Batch{}
	queued := baselineFlushStmts(chunk.global, chunk.region, chunk.cluster, s.snrColumns.Load(), func(sql string, args ...any) { batch.Queue(sql, args...) })
	br := tx.SendBatch(ctx, batch)
	for i := 0; i < queued; i++ {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return err
		}
	}
	if err := br.Close(); err != nil {
		return err
	}
	return commitFlush(tx)
}

// commitFlush commits a flush chunk on its own deadline. A chunk deadline that
// expires during COMMIT reports a failure for data Postgres may have stored,
// and the retry would then add it a second time.
func commitFlush(tx pgx.Tx) error {
	ctx, cancel := context.WithTimeout(context.Background(), dxFlushChunkTimeout)
	defer cancel()
	return tx.Commit(ctx)
}

// mergePendingBack re-queues uncommitted deltas. It takes ownership of the maps.
func (s *dxPostgresStore) mergePendingBack(global map[baselineGlobalKey]baselineDelta, region map[dxPulseRegionBaselineDailyKey]regionDelta, cluster map[clusterBaselineKey]baselineDelta) {
	s.mu.Lock()
	defer s.mu.Unlock()

	addBaseline := func(a, b baselineDelta) baselineDelta { a.Count += b.Count; return a }
	s.pendingGlobal = mergeDeltas(s.pendingGlobal, global, addBaseline)
	s.pendingCluster = mergeDeltas(s.pendingCluster, cluster, addBaseline)
	s.pendingRegion = mergeDeltas(s.pendingRegion, region, func(a, b regionDelta) regionDelta { a.add(b); return a })
}

// mergeDeltas adds the smaller map into the larger one and returns that. After
// a failed flush the backlog is the large one, and ingest waits for the lock,
// so the cost must follow the few new keys and not the backlog.
func mergeDeltas[K comparable, V any](a, b map[K]V, add func(a, b V) V) map[K]V {
	if len(a) < len(b) {
		a, b = b, a
	}
	for k, v := range b {
		a[k] = add(a[k], v)
	}
	return a
}

const (
	baselineGlobalUpsertSQL = `
			INSERT INTO dx_baseline_global (band, slot_of_day, distance_tier, snr_tier, count)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (band, slot_of_day, distance_tier, snr_tier)
			DO UPDATE SET
				count = dx_baseline_global.count + EXCLUDED.count
		`
	regionBaselineDailyUpsertSQL = `
			INSERT INTO dx_region_baseline_daily (target_grid4, band, slot_of_day, region, day_index, spot_count)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (target_grid4, band, slot_of_day, region, day_index)
			DO UPDATE SET spot_count = dx_region_baseline_daily.spot_count + EXCLUDED.spot_count
		`
	// regionBaselineDailySNRUpsertSQL additionally adds the Almanac SNR
	// counters (KTD13); used once ensureRegionSNRColumns confirmed them.
	regionBaselineDailySNRUpsertSQL = `
			INSERT INTO dx_region_baseline_daily (target_grid4, band, slot_of_day, region, day_index, spot_count,
				snr_spots, snr_ge_m20, snr_ge_m15, snr_ge_m10, snr_ge_m5, snr_ge_0)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
			ON CONFLICT (target_grid4, band, slot_of_day, region, day_index)
			DO UPDATE SET spot_count = dx_region_baseline_daily.spot_count + EXCLUDED.spot_count,
				snr_spots = dx_region_baseline_daily.snr_spots + EXCLUDED.snr_spots,
				snr_ge_m20 = dx_region_baseline_daily.snr_ge_m20 + EXCLUDED.snr_ge_m20,
				snr_ge_m15 = dx_region_baseline_daily.snr_ge_m15 + EXCLUDED.snr_ge_m15,
				snr_ge_m10 = dx_region_baseline_daily.snr_ge_m10 + EXCLUDED.snr_ge_m10,
				snr_ge_m5 = dx_region_baseline_daily.snr_ge_m5 + EXCLUDED.snr_ge_m5,
				snr_ge_0 = dx_region_baseline_daily.snr_ge_0 + EXCLUDED.snr_ge_0
		`
	baselineClusterUpsertSQL = `
			INSERT INTO dx_baseline_cluster (cluster_anchor, band, slot_of_day, distance_tier, snr_tier, count)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (cluster_anchor, band, slot_of_day, distance_tier, snr_tier)
			DO UPDATE SET
				count = dx_baseline_cluster.count + EXCLUDED.count
		`
)

// baselineFlushStmts queues the statements of one baseline flush
// transaction via queue (production: batch.Queue): the three baseline upserts
// plus the Almanac per-(day, slot) ingest totals derived from the region
// deltas. withSNR adds the Almanac SNR counters to the region upsert (false
// when the columns are missing). Returns the number queued. Pure apart from
// queue, so the transaction's contents can be asserted without a database.
func baselineFlushStmts(global map[baselineGlobalKey]baselineDelta, region map[dxPulseRegionBaselineDailyKey]regionDelta, cluster map[clusterBaselineKey]baselineDelta, withSNR bool, queue func(sql string, args ...any)) int {
	n := 0
	q := func(sql string, args ...any) {
		queue(sql, args...)
		n++
	}
	for k, d := range global {
		q(baselineGlobalUpsertSQL, k.Band, k.SlotOfDay, k.DistanceTier, k.SnrTier, d.Count)
	}
	for k, v := range region {
		if withSNR {
			q(regionBaselineDailySNRUpsertSQL, k.TargetGrid4, k.Band, k.SlotOfDay, k.Region, k.DayIndex, v.Count,
				v.SNR, v.GE[0], v.GE[1], v.GE[2], v.GE[3], v.GE[4])
		} else {
			q(regionBaselineDailyUpsertSQL, k.TargetGrid4, k.Band, k.SlotOfDay, k.Region, k.DayIndex, v.Count)
		}
	}
	for _, k := range sortedClusterKeys(cluster) {
		d := cluster[k]
		q(baselineClusterUpsertSQL, k.ClusterAnchor, k.Band, k.SlotOfDay, k.DistanceTier, k.SnrTier, d.Count)
	}
	for k, v := range almanacIngestSlotTotalsFromRegion(region) {
		q(almanacIngestSlotFlushSQL, k.Day, k.Slot, almanacSeasonLayerPSKR, v)
	}
	return n
}

// almanacIngestSlotKey keys the Almanac per-(day, slot) ingest totals.
type almanacIngestSlotKey struct {
	Day  int64
	Slot int
}

// almanacIngestSlotTotalsFromRegion sums region-key deltas per (day, slot):
// the same unit as dx_region_baseline_daily.spot_count (all spots, any SNR).
func almanacIngestSlotTotalsFromRegion(region map[dxPulseRegionBaselineDailyKey]regionDelta) map[almanacIngestSlotKey]int64 {
	if len(region) == 0 {
		return nil
	}
	out := make(map[almanacIngestSlotKey]int64, 4)
	for k, v := range region {
		out[almanacIngestSlotKey{Day: k.DayIndex, Slot: k.SlotOfDay}] += v.Count
	}
	return out
}

func (s *dxPostgresStore) setInflightRegion(region map[dxPulseRegionBaselineDailyKey]regionDelta) {
	s.mu.Lock()
	s.inflightRegion = region
	s.mu.Unlock()
}

// pendingRegionMinDay is the oldest day with a region delta not yet
// committed (queued or in a running flush). Part of almanacFlushState.
func (s *dxPostgresStore) pendingRegionMinDay() (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var min int64
	ok := false
	for _, m := range [2]map[dxPulseRegionBaselineDailyKey]regionDelta{s.pendingRegion, s.inflightRegion} {
		for k := range m {
			if !ok || k.DayIndex < min {
				min, ok = k.DayIndex, true
			}
		}
	}
	return min, ok
}

// baselineFlushLastOK is the unix time of the last successful baseline flush.
// Part of almanacFlushState.
func (s *dxPostgresStore) baselineFlushLastOK() int64 {
	return s.baselineFlushLastOKUnix.Load()
}

// RegionLateDrops is the number of live region-baseline keys dropped by the
// observe() timestamp clamp since start.
func (s *dxPostgresStore) RegionLateDrops() int64 {
	if s == nil {
		return 0
	}
	return s.regionLateDrops.Load()
}

// RegionOverflowDrops is the number of region-baseline keys dropped since
// start because the unflushed backlog was full (dxPendingRegionMaxKeys).
func (s *dxPostgresStore) RegionOverflowDrops() int64 {
	if s == nil {
		return 0
	}
	return s.regionOverflowDrops.Load()
}

// setAlmanacFolder installs the fold driver, gating the daily-table prune.
func (s *dxPostgresStore) setAlmanacFolder(f *almanacFolder) {
	s.almanacFold.Store(f)
}

// AlmanacFolder returns the fold driver (nil when the fold is disabled).
func (s *dxPostgresStore) AlmanacFolder() *almanacFolder {
	if s == nil {
		return nil
	}
	return s.almanacFold.Load()
}

// dxRegionPruneCutoff is the effective dx_region_baseline_daily prune cutoff:
// the requested one when the fold is disabled, otherwise gated by the fold
// watermark (almanacFolder.pruneCutoff).
func (s *dxPostgresStore) dxRegionPruneCutoff(ctx context.Context, cutoffDayIndex int64) (int64, error) {
	f := s.almanacFold.Load()
	if f == nil {
		return cutoffDayIndex, nil
	}
	return f.pruneCutoff(ctx, cutoffDayIndex)
}

// initSchemaStmts returns the always-applied schema DDL: fresh installs and
// existing deployments get the same shape. Extracted from initSchema so the
// DDL arms can be asserted without a live Postgres.
func initSchemaStmts() []string {
	stmts := []string{
		`CREATE EXTENSION IF NOT EXISTS postgis;`,
		// v6 schema note: existing deploys with the old source4 shape must run
		// scripts/migrate_drop_source4.sql first — created-tables cover fresh
		// installs only. (The target and 11-region tables were removed in v8.)
		`CREATE TABLE IF NOT EXISTS dx_baseline_global (
			band TEXT NOT NULL,
			slot_of_day INTEGER NOT NULL,
			distance_tier INTEGER NOT NULL,
			snr_tier INTEGER NOT NULL,
			count BIGINT NOT NULL,
			PRIMARY KEY (band, slot_of_day, distance_tier, snr_tier)
		);`,
		// Grid-cluster baseline: the middle tier (cluster → global). Keyed by
		// the 6×6 cluster anchor locator + the standard 4-dimension bucket key.
		// Replaces both dx_baseline_target (per-callsign) and dx_baseline_region
		// (11 DXPulse regions) — one table, one granularity.
		`CREATE TABLE IF NOT EXISTS dx_baseline_cluster (
			cluster_anchor TEXT NOT NULL,
			band TEXT NOT NULL,
			slot_of_day INTEGER NOT NULL,
			distance_tier INTEGER NOT NULL,
			snr_tier INTEGER NOT NULL,
			count BIGINT NOT NULL,
			PRIMARY KEY (cluster_anchor, band, slot_of_day, distance_tier, snr_tier)
		);`,
		// Only when a column exists: the ALTER waits for every reader of the
		// table, and a copy of the permanent tables reads it for minutes.
		`DO $$ BEGIN
			IF EXISTS (SELECT 1 FROM information_schema.columns
			           WHERE table_schema = current_schema() AND table_name = 'dx_baseline_global'
			             AND column_name IN ('sum_distance', 'sum_snr')) THEN
				ALTER TABLE dx_baseline_global DROP COLUMN IF EXISTS sum_distance, DROP COLUMN IF EXISTS sum_snr;
			END IF;
		END $$;`,
		`CREATE TABLE IF NOT EXISTS dx_raw_spots (
			id BIGSERIAL PRIMARY KEY,
			spot_time BIGINT NOT NULL,
			band TEXT NOT NULL,
			sender_callsign TEXT NOT NULL,
			receiver_callsign TEXT NOT NULL,
			sender_locator TEXT NOT NULL,
			receiver_locator TEXT NOT NULL,
			mode TEXT NOT NULL,
			signal_report_db INTEGER NOT NULL,
			source_grid4 TEXT NOT NULL,
			source_type TEXT NOT NULL DEFAULT 'mqtt',
			spotter_callsign TEXT NOT NULL DEFAULT '',
			frequency_khz DOUBLE PRECISION,
			comment TEXT NOT NULL DEFAULT ''
		);`,
		`DO $$
		BEGIN
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 't'
			) THEN
				ALTER TABLE dx_raw_spots RENAME COLUMN t TO spot_time;
			END IF;
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 'b'
			) THEN
				ALTER TABLE dx_raw_spots RENAME COLUMN b TO band;
			END IF;
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 'sc'
			) THEN
				ALTER TABLE dx_raw_spots RENAME COLUMN sc TO sender_callsign;
			END IF;
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 'rc'
			) THEN
				ALTER TABLE dx_raw_spots RENAME COLUMN rc TO receiver_callsign;
			END IF;
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 'sl'
			) THEN
				ALTER TABLE dx_raw_spots RENAME COLUMN sl TO sender_locator;
			END IF;
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 'rl'
			) THEN
				ALTER TABLE dx_raw_spots RENAME COLUMN rl TO receiver_locator;
			END IF;
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 'md'
			) THEN
				ALTER TABLE dx_raw_spots RENAME COLUMN md TO mode;
			END IF;
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 'rp'
			) THEN
				ALTER TABLE dx_raw_spots RENAME COLUMN rp TO signal_report_db;
			END IF;
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 'source4'
			) THEN
				ALTER TABLE dx_raw_spots RENAME COLUMN source4 TO source_grid4;
			END IF;
			IF EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_name = 'dx_raw_spots' AND column_name = 'geom'
			) THEN
				ALTER TABLE dx_raw_spots DROP COLUMN geom;
			END IF;
		END
		$$;`,
		`ALTER TABLE dx_raw_spots ADD COLUMN IF NOT EXISTS source_type TEXT NOT NULL DEFAULT 'mqtt';`,
		`ALTER TABLE dx_raw_spots ADD COLUMN IF NOT EXISTS spotter_callsign TEXT NOT NULL DEFAULT '';`,
		`ALTER TABLE dx_raw_spots ADD COLUMN IF NOT EXISTS frequency_khz DOUBLE PRECISION;`,
		`ALTER TABLE dx_raw_spots ADD COLUMN IF NOT EXISTS comment TEXT NOT NULL DEFAULT '';`,
		// spot_geom was write-only (zero readers; its GIST index was dropped
		// earlier as ~5GB unused) — dropped from the schema. Catalog-only
		// (instant); existing heap bytes are reclaimed on rewrite/VACUUM FULL.
		`ALTER TABLE dx_raw_spots DROP COLUMN IF EXISTS spot_geom;`,
		`CREATE INDEX IF NOT EXISTS idx_dx_raw_spots_spot_time ON dx_raw_spots (spot_time);`,
		`CREATE INDEX IF NOT EXISTS idx_dx_raw_spots_source_type_spot_time ON dx_raw_spots (source_type, spot_time);`,
		// Locator-prefix indexes for activityByBinForTargets /
		// recent24hBandSlotCountsForTokens: their ~>=~/~<~ prefix-range arms
		// are members of the text_pattern_ops opfamily (collation-
		// independent), so the planner BitmapOr's them into index scans
		// instead of full-window filter scans (which blew the 6s ctx timeout
		// at ≥90-min windows on the prod box). On a large existing table run
		// scripts/migrate_add_locator_prefix_indexes.sql (CONCURRENTLY, no
		// ingest lock) BEFORE deploying a binary that includes this — the IF
		// NOT EXISTS here then no-ops; otherwise startup builds them serially,
		// blocking raw-spot inserts for the build's duration.
		`CREATE INDEX IF NOT EXISTS idx_dx_raw_spots_sender_loc_time ON dx_raw_spots (sender_locator text_pattern_ops, spot_time);`,
		`CREATE INDEX IF NOT EXISTS idx_dx_raw_spots_receiver_loc_time ON dx_raw_spots (receiver_locator text_pattern_ops, spot_time);`,
		// No GIST index on spot_geom: nothing in this codebase queries it
		// (verified by grep), it costs ~5GB on prod, and the prod disk ran
		// full. The column itself is dropped above (also write-only); the
		// optional maintenance list below drops any leftover index from
		// earlier deploys.
		`CREATE TABLE IF NOT EXISTS dx_region_baseline_daily (
			target_grid4 TEXT NOT NULL,
			band TEXT NOT NULL,
			slot_of_day INTEGER NOT NULL,
			region TEXT NOT NULL,
			day_index BIGINT NOT NULL,
			spot_count BIGINT NOT NULL,
			PRIMARY KEY (target_grid4, band, slot_of_day, region, day_index)
		);`,
		// day_index is the last PK column, so neither the reader
		// (regionCalendarStats: WHERE day_index BETWEEN ...) nor the prune
		// (pruneDayIndexedBaselineOlderThan: WHERE day_index < cutoff) can use
		// the PK — both would seq-scan the whole table. This index makes them
		// sargable. On a large existing table build it CONCURRENTLY via
		// scripts/migrate_add_region_day_index.sql BEFORE deploying a binary
		// that includes this; the IF NOT EXISTS here then no-ops.
		`CREATE INDEX IF NOT EXISTS idx_dx_region_baseline_daily_day_index ON dx_region_baseline_daily (day_index);`,
		`CREATE TABLE IF NOT EXISTS dx_meta (
			k TEXT PRIMARY KEY,
			v TEXT NOT NULL
		);`,
		// QRZ.com answers for callsigns no feed showed with a grid (RBN DX
		// stations and skimmers, qrz_worker.go). locator NULL = QRZ has no
		// record or no grid. A few thousand rows; pruned at load.
		`CREATE TABLE IF NOT EXISTS callsign_locators (
			callsign TEXT PRIMARY KEY,
			locator TEXT,
			source TEXT NOT NULL DEFAULT 'qrz',
			fetched_at BIGINT NOT NULL
		);`,
	}
	stmts = append(stmts, almanacSeasonSchemaStmts()...)
	stmts = append(stmts, geomagSchemaStmt)
	stmts = append(stmts, gapSchemaStmts...)
	stmts = append(stmts, reportArchiveSchemaStmt)
	return stmts
}

func (s *dxPostgresStore) initSchema(ctx context.Context) error {
	stmts := initSchemaStmts()

	for _, q := range stmts {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			return err
		}
	}

	// Almanac SNR counters (KTD13): best-effort, never fatal.
	ensureRegionSNRColumns(ctx, &pgRegionSNRSchema{pool: s.pool}, &s.snrColumns, utcDayIndex(time.Now().Unix()))

	type optionalMaintenanceStmt struct {
		name string
		sql  string
	}

	optional := []optionalMaintenanceStmt{
		{
			// Dead since the Propagation Lab removal (2026-08-04): empty on
			// prod, zero readers in this codebase, only legacy schema upkeep.
			name: "drop empty legacy table proplab_dest_buckets",
			sql:  `DROP TABLE IF EXISTS proplab_dest_buckets;`,
		},
		{
			// Dormant since the Propagation Lab removal: documented dormant in
			// docs/api.md, zero writers/readers in this codebase.
			name: "drop dormant legacy table proplab_drap_snapshots",
			sql:  `DROP TABLE IF EXISTS proplab_drap_snapshots;`,
		},
		{
			name: "drop dormant legacy table proplab_events",
			sql:  `DROP TABLE IF EXISTS proplab_events;`,
		},
		{
			// 1.4GB on prod with 2 lifetime scans; nothing queries (band,
			// spot_time) — the spot_time and (source_type, spot_time) indexes
			// cover the real access paths.
			name: "drop unused idx_dx_raw_spots_band_spot_time",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_dx_raw_spots_band_spot_time;`,
		},
		{
			// ~2.6GB on prod, 0 lifetime scans: redundant with the primary
			// key, which leads with bucket_start and already serves the
			// retention prune and pathscope's baseline lookups.
			name: "drop redundant idx_proplab_cell_band_bucket",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_proplab_cell_band_bucket;`,
		},
		{
			name: "drop redundant idx_proplab_cell_region_band_bucket",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_proplab_cell_region_band_bucket;`,
		},
		{
			name: "drop redundant idx_proplab_cell_bucket_time",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_proplab_cell_bucket_time;`,
		},
		{
			name: "drop legacy idx_dx_raw_spots_t",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_dx_raw_spots_t;`,
		},
		{
			name: "drop legacy idx_dx_raw_spots_band_t",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_dx_raw_spots_band_t;`,
		},
		{
			name: "drop legacy idx_dx_raw_spots_geom",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_dx_raw_spots_geom;`,
		},
		{
			// ~5GB on prod, zero query users in this codebase (the spot_geom
			// column is dropped above too). Created by earlier deploys.
			name: "drop unused idx_dx_raw_spots_spot_geom",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_dx_raw_spots_spot_geom;`,
		},
		{
			name: "drop redundant idx_dx_baseline_global_band_slot",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_dx_baseline_global_band_slot;`,
		},
		{
			name: "drop redundant idx_dx_region_baseline_lookup",
			sql:  `DROP INDEX CONCURRENTLY IF EXISTS idx_dx_region_baseline_lookup;`,
		},
		{
			name: "tune autovacuum dx_baseline_global",
			sql: `ALTER TABLE dx_baseline_global SET (
				autovacuum_vacuum_scale_factor = 0.02,
				autovacuum_vacuum_threshold = 20000,
				autovacuum_analyze_scale_factor = 0.01,
				autovacuum_analyze_threshold = 20000
			);`,
		},
		{
			name: "tune autovacuum dx_region_baseline_daily",
			sql: `ALTER TABLE dx_region_baseline_daily SET (
				autovacuum_vacuum_scale_factor = 0.01,
				autovacuum_vacuum_threshold = 50000,
				autovacuum_analyze_scale_factor = 0.005,
				autovacuum_analyze_threshold = 50000
			);`,
		},
		{
			name: "tune autovacuum dx_raw_spots",
			sql: `ALTER TABLE dx_raw_spots SET (
				autovacuum_vacuum_scale_factor = 0.05,
				autovacuum_analyze_scale_factor = 0.02
			);`,
		},
	}

	for _, st := range optional {
		if _, err := s.pool.Exec(ctx, st.sql); err != nil {
			logInfo("DX postgres optional schema maintenance skipped (%s): %v", st.name, err)
		}
	}
	// These wait for a VACUUM of the table. The record repair runs one, and
	// Postgres finishes it even when the process that started it is gone: do
	// not hold up the start for it.
	for _, m := range almanacSeasonMaintenanceStmts() {
		err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '3s'`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, m[1])
			return err
		})
		if err != nil {
			logInfo("DX postgres optional schema maintenance skipped (%s): %v", m[0], err)
		}
	}
	return nil
}

func (s *dxPostgresStore) ensureDxPulseRegionBaseline(ctx context.Context) error {
	var baselineExists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dx_region_baseline_daily LIMIT 1)`).Scan(&baselineExists); err != nil {
		return err
	}
	if baselineExists {
		return nil
	}

	var rawExists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dx_raw_spots LIMIT 1)`).Scan(&rawExists); err != nil {
		return err
	}
	if !rawExists {
		return nil
	}

	logInfo("DXPulse region baseline backfill starting from existing raw spots")

	rows, err := s.pool.Query(ctx, `
		SELECT spot_time, band, sender_locator, receiver_locator
		FROM dx_raw_spots
		ORDER BY spot_time ASC
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	agg := make(map[dxPulseRegionBaselineDailyKey]int64, 8192)
	flush := func() error {
		if len(agg) == 0 {
			return nil
		}
		batch := &pgx.Batch{}
		keys := make([]dxPulseRegionBaselineDailyKey, 0, len(agg))
		for k, v := range agg {
			keys = append(keys, k)
			batch.Queue(`
				INSERT INTO dx_region_baseline_daily (target_grid4, band, slot_of_day, region, day_index, spot_count)
				VALUES ($1,$2,$3,$4,$5,$6)
				ON CONFLICT (target_grid4, band, slot_of_day, region, day_index)
				DO UPDATE SET spot_count = dx_region_baseline_daily.spot_count + EXCLUDED.spot_count
			`, k.TargetGrid4, k.Band, k.SlotOfDay, k.Region, k.DayIndex, v)
		}
		br := s.pool.SendBatch(ctx, batch)
		defer func() { _ = br.Close() }()
		for range keys {
			if _, err := br.Exec(); err != nil {
				return err
			}
		}
		clear(agg)
		return nil
	}

	processed := int64(0)
	for rows.Next() {
		var ts int64
		var band string
		var senderLoc string
		var receiverLoc string
		if err := rows.Scan(&ts, &band, &senderLoc, &receiverLoc); err != nil {
			return err
		}
		for _, key := range dxPulseRegionBaselineKeysForSpot(ts, band, senderLoc, receiverLoc) {
			agg[key]++
		}
		processed++
		if len(agg) >= 5000 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}

	logInfo("DXPulse region baseline backfill finished (%d raw spots processed)", processed)
	return nil
}

// sortedClusterKeys orders the keys of one upsert batch. The backfill and the
// live flush write dx_baseline_cluster at the same time; locking the rows in
// one order keeps them from deadlocking.
func sortedClusterKeys[V any](m map[clusterBaselineKey]V) []clusterBaselineKey {
	return slices.SortedFunc(maps.Keys(m), func(a, b clusterBaselineKey) int {
		return cmp.Or(
			cmp.Compare(a.ClusterAnchor, b.ClusterAnchor),
			cmp.Compare(a.Band, b.Band),
			cmp.Compare(a.SlotOfDay, b.SlotOfDay),
			cmp.Compare(a.DistanceTier, b.DistanceTier),
			cmp.Compare(a.SnrTier, b.SnrTier),
		)
	})
}

// ensureDxBaselineCluster backfills the dx_baseline_cluster table from
// dx_raw_spots on the first startup after the table is created. Mirrors
// ensureDxPulseRegionBaseline: if the table already has rows, it's a no-op;
// otherwise it scans dx_raw_spots in ascending spot_time order, recomputes
// the (cluster_anchor, band, slot_of_day, distance_tier, snr_tier) bucket key
// for each spot (deriving the cluster anchor, slot, dist tier, snr tier from
// the locators and signal_report_db), and batches upserts.
func (s *dxPostgresStore) ensureDxBaselineCluster(ctx context.Context) error {
	var baselineExists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dx_baseline_cluster LIMIT 1)`).Scan(&baselineExists); err != nil {
		return err
	}
	if baselineExists {
		return nil
	}

	var rawExists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dx_raw_spots LIMIT 1)`).Scan(&rawExists); err != nil {
		return err
	}
	if !rawExists {
		return nil
	}

	logInfo("DX grid-cluster baseline backfill starting from existing raw spots")

	// Only the source Observe feeds the baseline (PSKReporter FT8/FT4); RBN
	// and WSPR rows share dx_raw_spots but never reach the live cluster
	// baseline, so replaying them here would inflate it.
	rows, err := s.pool.Query(ctx, `
		SELECT spot_time, band, sender_locator, receiver_locator, signal_report_db
		FROM dx_raw_spots
		WHERE source_type = 'mqtt'
		  AND sender_locator <> '' AND receiver_locator <> '' -- the live gate (dxBaselineObserveGate)
		ORDER BY spot_time ASC
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	agg := make(map[clusterBaselineKey]int64, 8192)
	flush := func() error {
		if len(agg) == 0 {
			return nil
		}
		batch := &pgx.Batch{}
		keys := sortedClusterKeys(agg)
		for _, k := range keys {
			v := agg[k]
			batch.Queue(`
				INSERT INTO dx_baseline_cluster (cluster_anchor, band, slot_of_day, distance_tier, snr_tier, count)
				VALUES ($1,$2,$3,$4,$5,$6)
				ON CONFLICT (cluster_anchor, band, slot_of_day, distance_tier, snr_tier)
				DO UPDATE SET count = dx_baseline_cluster.count + EXCLUDED.count
			`, k.ClusterAnchor, k.Band, k.SlotOfDay, k.DistanceTier, k.SnrTier, v)
		}
		br := s.pool.SendBatch(ctx, batch)
		defer func() { _ = br.Close() }()
		for range keys {
			if _, err := br.Exec(); err != nil {
				return err
			}
		}
		clear(agg)
		return nil
	}

	processed := int64(0)
	skipped := int64(0)
	firstSpotAt := int64(0)
	for rows.Next() {
		var ts int64
		var band, senderLoc, receiverLoc string
		var snr int
		if err := rows.Scan(&ts, &band, &senderLoc, &receiverLoc, &snr); err != nil {
			return err
		}
		if firstSpotAt == 0 {
			firstSpotAt = ts // rows arrive in spot_time order
		}
		// Recompute the bucket dimensions the in-memory Observe derives:
		// normalizeBand, utcSlotOfDay, distanceTierForLocators, snrTierFromDb,
		// and the cluster anchor. Both ends' clusters get a bucket (a spot
		// between cluster A and cluster B increments both), matching Observe.
		nb := normalizeBand(band)
		if nb == "" || !bandInScope(nb) {
			skipped++
			continue
		}
		slot := utcSlotOfDay(ts)
		distTier := distanceTierForLocators(senderLoc, receiverLoc)
		snrt := snrTierFromDb(snr)
		for _, loc := range [2]string{senderLoc, receiverLoc} {
			anchor, ok := maidenhead.ClusterAnchor(loc)
			if !ok {
				continue
			}
			agg[clusterBaselineKey{
				ClusterAnchor: anchor,
				Band:          nb,
				SlotOfDay:     slot,
				DistanceTier:  distTier,
				SnrTier:       snrt,
			}]++
		}
		processed++
		if len(agg) >= 5000 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}

	// The rebuilt table covers only the raw-spot retention, not the global
	// baseline's span; record where it starts so cluster rates are
	// normalised by their own span (see computeClusterCoverage).
	if firstSpotAt > 0 {
		if _, err := s.pool.Exec(ctx,
			`INSERT INTO dx_meta (k, v) VALUES ('cluster_baseline_first_observed_at', $1)
			 ON CONFLICT (k) DO UPDATE SET v = EXCLUDED.v`,
			fmt.Sprintf("%d", firstSpotAt)); err != nil {
			return err
		}
	}

	logInfo("DX grid-cluster baseline backfill finished (%d raw spots processed, %d skipped)", processed, skipped)
	return nil
}

func dxPulseRegionBaselineKeysForSpot(ts int64, band string, senderLoc string, receiverLoc string) []dxPulseRegionBaselineDailyKey {
	band = normalizeBand(band)
	if band == "" {
		return nil
	}
	sender4 := normalizeSource4(senderLoc)
	receiver4 := normalizeSource4(receiverLoc)
	if sender4 == unknownSource4 && receiver4 == unknownSource4 {
		return nil
	}
	senderRegion := string(dxPulseRegionForLocator(senderLoc))
	receiverRegion := string(dxPulseRegionForLocator(receiverLoc))
	slot := utcSlotOfDay(ts)
	dayIndex := utcDayIndex(ts)

	keys := make([]dxPulseRegionBaselineDailyKey, 0, 2)
	seen := make(map[dxPulseRegionBaselineDailyKey]struct{}, 2)
	appendKey := func(target4 string, region string) {
		if target4 == unknownSource4 || region == "" || region == string(dxPulseRegionUnknown) {
			return
		}
		key := dxPulseRegionBaselineDailyKey{
			TargetGrid4: target4,
			Band:        band,
			SlotOfDay:   slot,
			Region:      region,
			DayIndex:    dayIndex,
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}

	appendKey(sender4, receiverRegion)
	appendKey(receiver4, senderRegion)
	return keys
}

// newRawSpotRow precomputes the derived dx_raw_spots columns of a spot.
func newRawSpotRow(m MQTTMessage, band string) rawSpotRow {
	m.RP = pgInt32(m.RP)
	return rawSpotRow{
		m:       m,
		band:    pgText(band),
		source4: normalizeSource4(m.SL),
		sc:      pgText(strings.ToUpper(strings.TrimSpace(m.SC))),
		rc:      pgText(strings.ToUpper(strings.TrimSpace(m.RC))),
		sl:      pgText(strings.ToUpper(strings.TrimSpace(m.SL))),
		rl:      pgText(strings.ToUpper(strings.TrimSpace(m.RL))),
		md:      pgText(strings.ToUpper(strings.TrimSpace(m.MD))),
	}
}

// pgText drops what a Postgres text column rejects: NUL and invalid UTF-8.
func pgText(s string) string {
	if utf8.ValidString(s) && strings.IndexByte(s, 0) < 0 {
		return s
	}
	return strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
}

// pgInt32 clamps v to the range of a Postgres INTEGER column. pgx refuses to
// encode a larger value, which would fail the whole batch.
func pgInt32(v int) int {
	return max(math.MinInt32, min(math.MaxInt32, v))
}

// observeRawOnly queues a spot for dx_raw_spots without touching any baseline
// counter (see dxRawOnlyGate).
func (s *dxPostgresStore) observeRawOnly(m MQTTMessage, band string) {
	row := newRawSpotRow(m, band)
	row.rawOnly = true
	now := time.Now().Unix()
	s.mu.Lock()
	row.quarter = s.gaps.arrive(gapPSKR, m.T, now)
	s.pendingRawSpots = append(s.pendingRawSpots, row)
	s.trimPendingRawSpotsLocked(rawSpotTrimSlack)
	shouldFlush := s.flushDueLocked()
	s.mu.Unlock()
	if shouldFlush {
		s.signalFlushIfHealthy()
	}
}

// observeRawSource queues a spot of another source (rbn, wspr) for
// dx_raw_spots. It shares the batched flush, the retry and the buffer cap of
// the MQTT rows, and never blocks the caller on Postgres.
func (s *dxPostgresStore) observeRawSource(m MQTTMessage, band, sourceType string) {
	if band == "" {
		band = "unknown"
	}
	row := newRawSpotRow(m, band)
	row.rawOnly = true
	row.sourceType = strings.ToLower(strings.TrimSpace(sourceType))
	if row.sourceType == "mqtt" {
		row.sourceType = ""
	}
	now := time.Now().Unix()
	s.mu.Lock()
	row.quarter = s.gaps.arrive(gapSourceOf(row.sourceType), m.T, now)
	s.pendingRawSpots = append(s.pendingRawSpots, row)
	s.trimPendingRawSpotsLocked(rawSpotTrimSlack)
	shouldFlush := s.flushDueLocked()
	s.mu.Unlock()
	if shouldFlush {
		s.signalFlushIfHealthy()
	}
}

func (s *dxPostgresStore) observe(m MQTTMessage, band string, slotOfDay, distTier, snrTier int) error {
	// Precompute the derived dx_raw_spots columns BEFORE taking the store lock
	// (these only depend on m) so flushRawSpots can emit a multi-VALUES INSERT
	// without recomputing per row and so the ingest lock critical section isn't
	// extended by the normalization/geo work.
	row := newRawSpotRow(m, band)

	// Live-only late-spot clamp (Almanac KTD6): region keys from spots outside
	// [now − 24 h, now + 10 min] are dropped and counted, so no spot can land
	// on a day the fold already treated as final. The shared key emitter
	// stays unclamped for the raw-spot rebuild. Keys and the clamp only
	// depend on m, so they are computed before taking the lock.
	regionKeys := dxPulseRegionBaselineKeysForSpot(m.T, band, m.SL, m.RL)
	now := time.Now().Unix()
	regionAccepted := len(regionKeys) > 0 && almanacRegionTimestampAccepted(m.T, now)

	s.mu.Lock()
	row.quarter = s.gaps.arrive(gapPSKR, m.T, now)
	gk := baselineGlobalKey{
		Band:         band,
		SlotOfDay:    slotOfDay,
		DistanceTier: distTier,
		SnrTier:      snrTier,
	}
	gd := s.pendingGlobal[gk]
	gd.Count += 1
	s.pendingGlobal[gk] = gd

	if regionAccepted {
		for _, key := range regionKeys {
			// Almanac SNR counters (KTD13).
			d, queued := s.pendingRegion[key]
			if !queued && len(s.pendingRegion)+len(s.inflightRegion) >= dxPendingRegionMaxKeys {
				s.noteRegionOverflowDrop()
				continue
			}
			d.observeSpot(m.RP)
			s.pendingRegion[key] = d
		}
	} else if len(regionKeys) > 0 {
		s.regionLateDrops.Add(1)
	}

	// Grid-cluster baseline (dx_baseline_cluster): increment for both ends'
	// cluster anchors so either operator's Evaluate benefits. This is the
	// Postgres mirror of the in-memory clusterBuckets write in Observe.
	for _, loc := range [2]string{m.SL, m.RL} {
		anchor, ok := maidenhead.ClusterAnchor(loc)
		if !ok {
			continue
		}
		rk := clusterBaselineKey{
			ClusterAnchor: anchor,
			Band:          band,
			SlotOfDay:     slotOfDay,
			DistanceTier:  distTier,
			SnrTier:       snrTier,
		}
		rd := s.pendingCluster[rk]
		rd.Count += 1
		s.pendingCluster[rk] = rd
	}

	s.pendingRawSpots = append(s.pendingRawSpots, row)
	s.trimPendingRawSpotsLocked(rawSpotTrimSlack)
	shouldFlush := s.flushDueLocked()
	s.mu.Unlock()

	if shouldFlush {
		s.signalFlushIfHealthy()
	}
	return nil
}

// flushDueLocked reports that enough is waiting for an early flush: distinct
// baseline keys (a repeated key adds no write) or raw rows. s.mu is held.
func (s *dxPostgresStore) flushDueLocked() bool {
	return len(s.pendingGlobal)+len(s.pendingRegion)+len(s.pendingCluster) >= dxBaselineFlushMaxPending ||
		len(s.pendingRawSpots) >= dxBaselineFlushMaxPending
}

// dxPendingRegionMaxKeys caps the region-baseline keys waiting for a flush
// (queued plus in a running flush). The key carries the day and the slot, so
// while flushes fail it gains a new set of keys every 30 minutes for as long
// as the outage lasts; the global and cluster keys repeat by slot of day and
// level off. At the cap, spots of queued keys still count and new keys are
// dropped and counted (regionOverflowDrops): roughly 100 MB of backlog at
// most, where an outage of days would otherwise end in an OOM kill. A var so
// tests can lower it.
var dxPendingRegionMaxKeys = 500000

// noteRegionOverflowDrop counts one refused region key and logs the first of
// them and then every 100000th.
func (s *dxPostgresStore) noteRegionOverflowDrop() {
	if n := s.regionOverflowDrops.Add(1); n == 1 || n%100000 == 0 {
		logError("DX postgres region baseline backlog is full (%d keys); %d new keys dropped so far (baseline flush is failing)", dxPendingRegionMaxKeys, n)
	}
}

// rawSpotInsertChunkSize bounds the number of rows per multi-VALUES INSERT so
// the per-statement parameter count (rows×15) stays well under pgx's 65535-param
// limit and each statement stays manageable. 1000 rows ⇒ 15000 params.
const rawSpotInsertChunkSize = 1000

// rawSpotMaxPendingRows caps the raw-spot retry buffer. When Postgres stays
// slow (evening FT8 peak), every flush fails and mergeRawSpotsBack requeues
// the batch while ~370 new spots/s keep appending: the buffer grows without
// bound and OOM-killed the memory-constrained prod box (Sep 4, 22:08). At
// ~370 spots/s the cap holds ~9 minutes of traffic — oldest rows are dropped
// first so the buffer converges instead of exploding; the live SSE stream
// and baselines are unaffected (this only bounds raw-history persistence).
const rawSpotMaxPendingRows = 200000

// rawSpotTrimSlack is how far appends may exceed the cap before a trim. A trim
// makes the next append copy the whole buffer (tens of MB), so at the cap it
// must not run for every spot.
const rawSpotTrimSlack = 10000

// flushRawSpots inserts the queued raw spots in chunks. Rows that were not
// stored go back to the queue.
func (s *dxPostgresStore) flushRawSpots(budget time.Duration) error {
	minSpotTime, err := s.flushRawSpotsVia(budget, rawSpotInsertChunkSize, func(chunk []rawSpotRow) error {
		ctx, cancel := flushChunkContext(budget)
		defer cancel()
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		q, args := buildRawSpotInsertSQL(chunk)
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			return err
		}
		return commitFlush(tx)
	})
	if minSpotTime > 0 {
		ctx, cancel := flushChunkContext(budget)
		defer cancel()
		s.touchBaselineFirstObserved(ctx, minSpotTime)
	}
	return err
}

// flushRawSpotsVia is flushRawSpots with the chunk writer injected (tests). It
// returns the oldest baseline-relevant spot time it stored (0: none).
func (s *dxPostgresStore) flushRawSpotsVia(budget time.Duration, chunkRows int, write func([]rawSpotRow) error) (int64, error) {
	s.mu.Lock()
	if len(s.pendingRawSpots) == 0 {
		s.mu.Unlock()
		return 0, nil
	}
	rows := s.pendingRawSpots
	s.pendingRawSpots = make([]rawSpotRow, 0, min(len(rows)/2, dxFlushMaxPrealloc)+16)
	s.mu.Unlock()

	var minSpotTime int64
	// Only plausible live timestamps move baseline_first_observed_at: one
	// spot from a reporter with a wrong clock (say 2016) would otherwise
	// stretch baseline_history_minutes to years and deflate every baseline
	// rate for good (the value only ever goes down, via LEAST).
	started := time.Now()
	flushNow := started.Unix()
	for start := 0; start < len(rows); {
		chunk := rows[start:min(start+chunkRows, len(rows))]
		stored, err := insertIsolatingBadData(chunk, write)
		s.mu.Lock()
		s.gaps.settle(chunk[:stored], false)
		s.mu.Unlock()
		for _, row := range chunk[:stored] {
			if !row.rawOnly && row.m.T > 0 && almanacRegionTimestampAccepted(row.m.T, flushNow) &&
				(minSpotTime == 0 || row.m.T < minSpotTime) {
				minSpotTime = row.m.T
			}
		}
		start += stored
		if err != nil {
			// Earlier rows are committed. Re-queue the others so a transient
			// Postgres error does not drop spots from the raw history.
			s.mergeRawSpotsBack(rows[start:])
			return minSpotTime, err
		}
		if start < len(rows) && time.Since(started) >= budget {
			s.mergeRawSpotsBack(rows[start:])
			break
		}
	}
	return minSpotTime, nil
}

// insertIsolatingBadData writes rows and returns how many, from the front, are
// done with. When Postgres rejects the data, it halves the rows until the bad
// one is alone and drops that row.
func insertIsolatingBadData(rows []rawSpotRow, write func([]rawSpotRow) error) (int, error) {
	err := write(rows)
	if err == nil {
		return len(rows), nil
	}
	if !isBadDataError(err) {
		return 0, err
	}
	if len(rows) <= 1 {
		logError("DX postgres raw spot flush: dropped a row that Postgres rejects (%+q): %v", fmt.Sprint(rows), err)
		for i := range rows {
			rows[i].rejected = true
		}
		return len(rows), nil
	}
	half := len(rows) / 2
	done, err := insertIsolatingBadData(rows[:half], write)
	if err != nil {
		return done, err
	}
	more, err := insertIsolatingBadData(rows[half:], write)
	return done + more, err
}

// mergeRawSpotsBack re-enqueues raw spot rows that failed to flush back into
// pendingRawSpots so they survive a transient Postgres error and are retried
// on the next flush tick. Rows are prepended to preserve arrival order.
func (s *dxPostgresStore) mergeRawSpotsBack(rows []rawSpotRow) {
	if len(rows) == 0 {
		return
	}
	s.mu.Lock()
	s.pendingRawSpots = mergeRawSpotRows(rows, s.pendingRawSpots)
	s.trimPendingRawSpotsLocked(0)
	s.mu.Unlock()
}

// mergeRawSpotRows prepends the failed rows ahead of any rows added since the
// swap so they are retried first (oldest-first), keeping the stored order
// roughly stable. It may reuse the spare capacity of requeued, which the
// caller gives up. Pure so the merge ordering can be tested without a pool.
func mergeRawSpotRows(requeued, pending []rawSpotRow) []rawSpotRow {
	return append(requeued, pending...)
}

// trimPendingRawSpotsLocked drops the oldest buffered rows when the retry
// buffer exceeds rawSpotMaxPendingRows by more than slack. Caller must hold s.mu.
func (s *dxPostgresStore) trimPendingRawSpotsLocked(slack int) {
	if len(s.pendingRawSpots) <= rawSpotMaxPendingRows+slack {
		return
	}
	trimmed, excess := trimRawSpotRows(s.pendingRawSpots, rawSpotMaxPendingRows)
	if excess > 0 {
		s.gaps.settle(s.pendingRawSpots[:excess], true)
		s.pendingRawSpots = trimmed
		logInfo("Raw spot retry buffer overflowed; dropped %d oldest rows (Postgres persisting slower than ingest)", excess)
	}
}

// trimRawSpotRows returns the buffer trimmed to its newest cap rows plus the
// number of oldest rows dropped (0 when the buffer is within capacity). The
// returned slice is re-sliced with its own cap so appends never clobber the
// caller's backing array. Pure so the overflow behaviour can be tested
// without a pool.
func trimRawSpotRows(rows []rawSpotRow, limit int) ([]rawSpotRow, int) {
	excess := len(rows) - limit
	if excess <= 0 {
		return rows, 0
	}
	return rows[excess:len(rows):len(rows)], excess
}

// buildRawSpotInsertSQL builds one multi-VALUES INSERT for a chunk of precomputed
// rawSpotRows. Each row contributes 13 parameters (spot_geom was dropped from
// the schema — write-only, zero readers). Extracted so it can be unit-tested
// without a database.
func buildRawSpotInsertSQL(chunk []rawSpotRow) (string, []any) {
	const cols = 13
	var b strings.Builder
	b.WriteString(`INSERT INTO dx_raw_spots (
		spot_time, band, sender_callsign, receiver_callsign,
		sender_locator, receiver_locator, mode, signal_report_db,
		source_grid4,
		source_type, spotter_callsign, frequency_khz, comment)
	VALUES `)
	args := make([]any, 0, len(chunk)*cols)
	for ri, row := range chunk {
		if ri > 0 {
			b.WriteByte(',')
		}
		base := ri*cols + 1 // 1-indexed placeholder base
		sourceType, spotter, freq := "mqtt", "", any((*float64)(nil))
		if row.sourceType != "" {
			sourceType, spotter, freq = row.sourceType, row.sc, row.m.F
		}
		// spot_time..source_grid4 (9 direct), source_type..comment (4)
		fmt.Fprintf(&b, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)",
			base, base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8,
			base+9, base+10, base+11, base+12)
		args = append(args,
			row.m.T,
			row.band,
			row.sc,
			row.rc,
			row.sl,
			row.rl,
			row.md,
			row.m.RP,
			row.source4,
			sourceType,
			spotter,
			freq,
			"",
		)
	}
	return b.String(), args
}

// rawSpotSingleInsertSQL is the single-row raw-spot INSERT: 13 positional
// parameters matching rawSpotInsertArgs. Extracted so the column/parameter
// arms can be asserted without a database.
const rawSpotSingleInsertSQL = `
		INSERT INTO dx_raw_spots (
			spot_time, band, sender_callsign, receiver_callsign,
			sender_locator, receiver_locator, mode, signal_report_db,
			source_grid4,
			source_type, spotter_callsign, frequency_khz, comment
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
	`

// rawSpotInsertArgs normalizes the caller-supplied columns of one raw-spot row
// into the 13 positional args of rawSpotSingleInsertSQL. Pure so the
// normalization arms can be tested without a database.
func rawSpotInsertArgs(m MQTTMessage, band, sourceType, spotter string, frequencyKHz *float64, comment string) []any {
	if band == "" {
		band = normalizeBand(m.B)
	}
	if band == "" {
		band = "unknown"
	}

	source4 := normalizeSource4(m.SL)
	text := func(s string) string { return pgText(strings.ToUpper(strings.TrimSpace(s))) }

	if strings.TrimSpace(sourceType) == "" {
		sourceType = "mqtt"
	}

	return []any{
		m.T,
		pgText(band),
		text(m.SC),
		text(m.RC),
		text(m.SL),
		text(m.RL),
		text(m.MD),
		pgInt32(m.RP),
		source4,
		strings.ToLower(strings.TrimSpace(sourceType)),
		text(spotter),
		frequencyKHz,
		pgText(strings.TrimSpace(comment)),
	}
}

func (s *dxPostgresStore) insertRawSpot(ctx context.Context, m MQTTMessage, band, sourceType, spotter string, frequencyKHz *float64, comment string) error {
	_, err := s.pool.Exec(ctx, rawSpotSingleInsertSQL,
		rawSpotInsertArgs(m, band, sourceType, spotter, frequencyKHz, comment)...)
	return err
}

// allBandBaselinePairs fetches the full baseline bucket breakdown for every band
// and slot in two queries: target-filtered (summed across the given tokens) and
// global. Returns indexes keyed by (band, slot) → per-(distance_tier, snr_tier)
// pairs, from which every per-band baseline value Evaluate needs (activity,
// support, quantiles, all-slots rates) is derived in memory. Replaces ~100
// per-band round-trips (4 methods × ~13 bands × 1-2 RT each) with 2.
//
// targetIdx is nil when targets is empty. Both indexes are nil only on query
// error; callers fall back to zero/unused, matching the old per-call err paths.
// allBandBaselinePairs returns the two baseline indexes (cluster, global)
// needed by Evaluate's per-band loop: two GROUP BY queries, cached for
// baselinePairsTTL and shared across requests (callers must not modify the
// maps). clusterIdx is nil when operatorCluster is "" or its query failed (the
// engine then falls back to the global index). Both indexes are nil only when
// the global query failed; callers fall back to zero/unused.
func (s *dxPostgresStore) allBandBaselinePairs(operatorCluster string) (map[bandSlotKey][]baselinePair, map[bandSlotKey][]baselinePair, error) {
	now := time.Now()
	var clusterIdx baselinePairsIndex
	if operatorCluster != "" {
		idx, err := s.baselinePairs.get("c:"+operatorCluster, now, func() (baselinePairsIndex, error) {
			return s.queryClusterBaselinePairs(operatorCluster)
		})
		if err != nil {
			logDebug("dx cluster baseline %s failed, using the global baseline: %v", operatorCluster, err)
		}
		clusterIdx = idx
	}
	globalIdx, err := s.baselinePairs.get("", now, s.queryGlobalBaselinePairs)
	if err != nil {
		return nil, nil, err
	}
	return clusterIdx, globalIdx, nil
}

// queryClusterBaselinePairs reads one operator cluster's baseline index. The
// result is cached and shared (baseline_pairs_cache.go): callers must not
// modify it.
func (s *dxPostgresStore) queryClusterBaselinePairs(operatorCluster string) (baselinePairsIndex, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
			SELECT band, slot_of_day, distance_tier, snr_tier, SUM(count)::bigint
			FROM dx_baseline_cluster
			WHERE cluster_anchor = $1
			GROUP BY band, slot_of_day, distance_tier, snr_tier
		`, operatorCluster)
	if err != nil {
		return nil, err
	}
	return scanBandSlotPairs(rows)
}

// queryGlobalBaselinePairs reads the global baseline index (cached, shared).
func (s *dxPostgresStore) queryGlobalBaselinePairs() (baselinePairsIndex, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT band, slot_of_day, distance_tier, snr_tier, SUM(count)::bigint
		FROM dx_baseline_global
		GROUP BY band, slot_of_day, distance_tier, snr_tier
	`)
	if err != nil {
		return nil, err
	}
	return scanBandSlotPairs(rows)
}

// bandSlotRowSource is the row shape scanBandSlotPairs drains — pgx.Rows
// narrowed to the four methods the scan uses, so a hand-rolled fake can feed
// the grouping logic in tests without a live Postgres.
type bandSlotRowSource interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close()
}

// scanBandSlotPairs drains rows into a map[bandSlotKey][]baselinePair.
func scanBandSlotPairs(rows bandSlotRowSource) (map[bandSlotKey][]baselinePair, error) {
	defer rows.Close()
	idx := make(map[bandSlotKey][]baselinePair, 1024)
	for rows.Next() {
		var (
			band string
			slot int
			p    baselinePair
		)
		if err := rows.Scan(&band, &slot, &p.DistanceTier, &p.SnrTier, &p.Count); err != nil {
			return nil, err
		}
		k := bandSlotKey{Band: band, Slot: slot}
		idx[k] = append(idx[k], p)
	}
	return idx, rows.Err()
}

// maxPlausibleBaselineCount bounds an honest per-(distance_tier, snr_tier)
// baseline count. Counts are per-spot increments (≤2 per spot, one per end) on
// a 30-min slot, so even a wildly generous 1e6 spots/min feed stays 4+ orders
// below this over a year. The historic mergePendingBack double-merge bug
// inflated dx_baseline_cluster counts to ~2^62 before int64 wrap (some wrapped
// negative); read sites treat anything outside this bound as corrupt data and
// skip it rather than folding it into scores/quantiles. Paired with the
// prod-side canary: rows with count < 0 OR count > maxPlausibleBaselineCount
// should be investigated, not trusted.
const maxPlausibleBaselineCount = int64(1) << 30 // ~1.07e9

// plausibleBaselinePair reports whether one baseline pair's count is sane
// enough to feed scoring. Corrupt pairs (overflowed or wrapped counts) are
// excluded so a single bad row can't own activity/support/quantiles.
func plausibleBaselinePair(p baselinePair) bool {
	return p.Count > 0 && p.Count <= maxPlausibleBaselineCount
}

// sumPairs returns the total count across pairs — the numerator for both
// activity (spots/min after normalisation) and support. Implausible pairs
// (see maxPlausibleBaselineCount) are skipped so corrupt rows can't swamp or
// wrap the sum.
func sumPairs(pairs []baselinePair) int64 {
	var sum int64
	for _, p := range pairs {
		if !plausibleBaselinePair(p) {
			continue
		}
		sum += p.Count
	}
	return sum
}

// pairsForBandSlot returns the pairs for (band, slot) using a two-tier
// fallback: cluster → global, matching the in-memory helpers. Returns
// (pairs, clusterUsed). A nil/empty cluster index yields global + false.
func pairsForBandSlot(clusterIdx, globalIdx map[bandSlotKey][]baselinePair, band string, slot int) ([]baselinePair, bool) {
	if clusterIdx != nil {
		// Require a plausible total, not just rows: all-corrupt cluster rows
		// sum to 0 and must fall back to global like the in-memory path
		// (clusterTotal > 0) rather than read as a real cluster rate of 0.
		if pairs, ok := clusterIdx[bandSlotKey{Band: band, Slot: slot}]; ok && sumPairs(pairs) > 0 {
			return pairs, true
		}
	}
	return globalIdx[bandSlotKey{Band: band, Slot: slot}], false
}

// quantilesFromPairs computes the weighted q25/q75 band-score quantiles from
// per-(distance_tier, snr_tier) pairs. Lifted verbatim from the old
// baselineQuantilesForBand so the collapsed path produces identical values.
// Returns ok=false when there are no pairs or total support is below
// dxMinBaselineQuantileSupport. Implausible pairs (see maxPlausibleBaselineCount)
// are excluded — one corrupt row would otherwise collapse the whole weighted
// distribution onto its own score and own q25/q75.
func quantilesFromPairs(pairs []baselinePair) (q25, q75 float64, ok bool) {
	if len(pairs) == 0 {
		return 0, 0, false
	}
	maxCount := int64(0)
	for _, p := range pairs {
		if plausibleBaselinePair(p) && p.Count > maxCount {
			maxCount = p.Count
		}
	}

	type item struct {
		score  float64
		weight int64
	}
	items := make([]item, 0, len(pairs))
	var totalWeight int64
	for _, p := range pairs {
		if !plausibleBaselinePair(p) {
			continue
		}
		distanceNorm := clamp01(float64(p.DistanceTier) / 4.0)
		snrNorm := clamp01(float64(p.SnrTier) / 3.0)
		activityNorm := 0.5
		if maxCount > 0 {
			activityNorm = clamp01(float64(p.Count) / float64(maxCount))
		}
		score := (0.45*distanceNorm + 0.35*activityNorm + 0.20*snrNorm) * 100.0
		items = append(items, item{score: score, weight: p.Count})
		totalWeight += p.Count
	}
	if len(items) == 0 || totalWeight < dxMinBaselineQuantileSupport {
		return 0, 0, false
	}

	// Tiny list; insertion sort is fine and avoids extra imports.
	for i := 1; i < len(items); i++ {
		j := i
		for j > 0 && items[j-1].score > items[j].score {
			items[j-1], items[j] = items[j], items[j-1]
			j--
		}
	}

	q25Target := float64(totalWeight) * 0.25
	q75Target := float64(totalWeight) * 0.75
	q25 = items[0].score
	q75 = items[len(items)-1].score
	cum := int64(0)
	for _, it := range items {
		cum += it.weight
		if float64(cum) >= q25Target {
			q25 = it.score
			break
		}
	}
	cum = 0
	for _, it := range items {
		cum += it.weight
		if float64(cum) >= q75Target {
			q75 = it.score
			break
		}
	}
	return q25, q75, true
}

// locatorTargetRE matches a strict Maidenhead locator token (4–10 chars:
// field, square, optional subsquare/extended pairs). Only tokens matching
// this may match the locator columns of dx_raw_spots: the charset excludes
// SQL LIKE metacharacters (%/_/backslash — a raw-qth qth of "%" must not
// become a wildcard), and byte-range bounds derived from it reproduce
// exactly the live stream's maidenhead.IsLocator+HasPrefix semantics (a token matches
// locators that extend it). Everything else (callsigns, malformed input)
// is matched only against the callsign columns with plain equality.
var locatorTargetRE = regexp.MustCompile(`^[A-R]{2}[0-9]{2}(?:[A-X]{2}(?:[0-9]{2}(?:[A-X]{2})?)?)?$`)

// splitTargetTokens partitions normalized (uppercased, deduplicated) target
// tokens into strict locator tokens and callsign candidates.
func splitTargetTokens(norm []string) (locators, calls []string) {
	for _, t := range norm {
		if locatorTargetRE.MatchString(t) {
			locators = append(locators, t)
		} else {
			calls = append(calls, t)
		}
	}
	return locators, calls
}

// locatorPrefixRange returns byte-range bounds [lo, hi) under the
// text_pattern_ops comparison order such that `s ~>=~ lo AND s ~<~ hi` holds
// iff s starts with prefix — the sargable equivalent of s LIKE 'prefix%'.
// hi is the prefix with its final byte incremented; the ASCII charset
// guaranteed by locatorTargetRE makes wrap-around impossible (ok=false only
// for the defensive 0xFF edge, in which case the caller emits an unbounded
// ~>=~ lo arm).
//
// Ranges are used instead of LIKE because PostgreSQL only rewrites LIKE into
// index range quals when the pattern is a plan-time constant — `col LIKE
// ANY($param)` from pgx is never index-sargable, while param-bounded
// ~>=~/~<~ comparisons are members of the text_pattern_ops opfamily and use
// the (locator, spot_time) indexes with any bound source.
func locatorPrefixRange(prefix string) (lo, hi string, ok bool) {
	if prefix == "" {
		return "", "", false
	}
	last := prefix[len(prefix)-1]
	if last == 0xFF {
		return prefix, "", false
	}
	return prefix, prefix[:len(prefix)-1] + string(last+1), true
}

// appendTargetArms builds the OR-ed target-match predicate shared by
// activityByBinForTargets and recent24hBandSlotCountsForTokens, appending
// placeholders' args and returning the next free placeholder index. Caller
// seeds args with its own leading parameters and passes that count as idx.
//
// Locator tokens become indexable ~>=~/~<~ prefix-range arms over both
// locator columns (BitmapOr-able); callsign tokens become = ANY arms — kept
// ONLY when non-locator tokens exist, because one non-indexable OR arm would
// otherwise force the planner back to a full-window filter scan for every
// request, even pure-locator ones.
func appendTargetArms(arms []string, args []any, idx int, locators, calls []string) ([]string, []any, int) {
	return appendTargetArmsOpt(arms, args, idx, locators, calls, false)
}

// appendTargetArmsOpt is appendTargetArms with an option to keep the planner
// off the (locator, spot_time) indexes. Those indexes cannot bound spot_time
// across a locator range, so a short window still scans the locator's whole
// retention (PM95, 15 minutes: 18k index blocks, 2.5 s cold on prod).
// Appending an empty string makes the locator predicates non-indexable, which leaves
// the spot_time index: a cost that follows the window (15 minutes: ~120 ms for
// any locator) instead of the locator's traffic over the whole retention.
func appendTargetArmsOpt(arms []string, args []any, idx int, locators, calls []string, timeFirst bool) ([]string, []any, int) {
	sender, receiver := "sender_locator", "receiver_locator"
	if timeFirst {
		sender, receiver = "(sender_locator || '')", "(receiver_locator || '')"
	}
	for _, t := range locators {
		lo, hi, _ := locatorPrefixRange(t)
		loIdx := idx
		args = append(args, lo)
		idx++
		if hi == "" {
			arms = append(arms, fmt.Sprintf("(%[2]s ~>=~ $%[1]d OR %[3]s ~>=~ $%[1]d)", loIdx, sender, receiver))
			continue
		}
		hiIdx := idx
		args = append(args, hi)
		idx++
		arms = append(arms, fmt.Sprintf("((%[3]s ~>=~ $%[1]d AND %[3]s ~<~ $%[2]d) OR (%[4]s ~>=~ $%[1]d AND %[4]s ~<~ $%[2]d))", loIdx, hiIdx, sender, receiver))
	}
	if len(calls) > 0 {
		args = append(args, calls)
		arms = append(arms, fmt.Sprintf("(sender_callsign = ANY($%[1]d) OR receiver_callsign = ANY($%[1]d))", idx))
		idx++
	}
	return arms, args, idx
}

// activityByBinForTargets returns raw spots/min per (band, time-bin) over the
// selected `minutes` window, target-filtered the same way the live stream
// matches (callsign or locator prefix, mirroring strings.HasPrefix in
// extractMatchedBandEvent). Callers pass maidenhead.QTHSquares(), so locator targets are
// 4-char squares; a longer target would still match locators extending it.
// This is the Postgres-backed source for the Band Stats "Reports over time"
// chart bars.
//
// Unlike recentEvents (which materializes every raw row in the window and
// chokes on a high-volume feed, leaving the in-memory fallback holding only
// ~10 min), this aggregates server-side via GROUP BY band, bin and returns
// ~12 × #bands rows, so it stays fast and bounded even when dx_raw_spots holds
// tens of millions of rows. Predicate mirrors recent24hBandSlotCountsForTokens.
// minutes<=0, no targets, or zero matched rows → nil map (caller falls back to
// in-memory binning; an empty non-nil map would defeat that fallback and
// render all-zero charts next to non-zero live report counts).
// activityTimeFirstMaxMinutes is the window length up to which the activity
// query is steered onto the spot_time index (cost ~ 8 ms per window minute on
// prod, ~580 ms at 60). Longer windows keep the locator indexes, whose cost
// does not grow with the window.
const activityTimeFirstMaxMinutes = 60

func (s *dxPostgresStore) activityByBinForTargets(targets []string, cwMinDb, minutes int, now int64) (map[string][]float64, error) {
	if s == nil || minutes <= 0 || now <= 0 {
		return nil, nil
	}
	norm := make([]string, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		u := strings.ToUpper(strings.TrimSpace(t))
		if u == "" {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		norm = append(norm, u)
	}
	if len(norm) == 0 {
		return nil, nil
	}
	// Locator targets match with prefix semantics via sargable ~>=~/~<~ byte
	// ranges (see appendTargetArms): a 4-char target behaves exactly like the
	// old substring(1 for 4) equality, while longer targets (6-char qth like
	// JO62QM) match locators extending them — the old substring equality
	// could never match those, starving the chart for any operator with a
	// 6-char qth.
	locators, calls := splitTargetTokens(norm)

	const bins = 12
	windowSec := int64(minutes) * 60
	binSec := windowSec / bins
	if binSec <= 0 {
		return nil, nil
	}
	binMinutes := float64(binSec) / 60.0
	windowStart := now - windowSec

	args := []any{windowStart, binSec, now, cwMinDb}
	arms := make([]string, 0, len(locators)+1)
	arms, args, _ = appendTargetArmsOpt(arms, args, len(args)+1, locators, calls, minutes <= activityTimeFirstMaxMinutes)

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT band,
		       ((spot_time - $1) / $2)::int AS bin,
		       COUNT(*)::bigint
		FROM dx_raw_spots
		WHERE spot_time BETWEEN $1 AND $3
		  AND signal_report_db >= $4
		  AND (%s)
		GROUP BY band, bin
	`, strings.Join(arms, "\n\t\t    OR ")), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string][]float64, 32)
	for rows.Next() {
		var band string
		var bin int32
		var count int64
		if err := rows.Scan(&band, &bin, &count); err != nil {
			return nil, err
		}
		if bin < 0 {
			bin = 0
		}
		if bin >= bins {
			bin = bins - 1
		}
		series := out[band]
		if series == nil {
			series = make([]float64, bins)
			out[band] = series
		}
		series[bin] += float64(count) / binMinutes
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		// Zero matched rows reads as "no data" (nil), not an empty success:
		// Evaluate treats a non-nil map as authoritative and never snapshots
		// the in-memory event ring, so an empty map here would starve the
		// per-band fallback into all-zero chart bins.
		return nil, nil
	}
	return out, nil
}

func (s *dxPostgresStore) baselineStats(now int64) (int, int, int, error) {
	const ttl int64 = 60
	s.baselineStatsMu.Lock()
	if s.baselineStatsAt != 0 && now-s.baselineStatsAt < ttl {
		b, ev, hm := s.baselineStatsBkt, s.baselineStatsEv, s.baselineStatsHist
		s.baselineStatsMu.Unlock()
		return b, ev, hm, nil
	}
	s.baselineStatsMu.Unlock()

	b, ev, hm, err := s.baselineStatsUncached(now)
	if err != nil {
		return 0, 0, 0, err
	}
	s.baselineStatsMu.Lock()
	s.baselineStatsAt = now
	s.baselineStatsBkt = b
	s.baselineStatsEv = ev
	s.baselineStatsHist = hm
	s.baselineStatsMu.Unlock()
	return b, ev, hm, nil
}

// clusterCoverageTTL is how long a computed cluster coverage stays fresh. The
// ratio drifts on the scale of days (it only moves while the tables' spans
// differ), so hourly is plenty. clusterCoverageRetry spaces out retries after
// a failed computation so a struggling Postgres doesn't get the two scans
// back to back on every request.
const (
	clusterCoverageTTL   int64 = 3600
	clusterCoverageRetry int64 = 300
)

// clusterCoverage returns how much of the global baseline's history the
// cluster table actually holds, as a fraction in (0, 1]; ok=false until the
// first background computation lands. Stale values are served while a single
// background refresh runs, so no request waits on the computation.
func (s *dxPostgresStore) clusterCoverage(now int64) (float64, bool) {
	if !s.clusterCoverageReady.Load() {
		return 0, false
	}
	s.clusterCoverageMu.Lock()
	defer s.clusterCoverageMu.Unlock()
	fresh := s.clusterCoverageAt != 0 && now-s.clusterCoverageAt < clusterCoverageTTL
	retryDue := s.clusterCoverageTriedAt == 0 || now-s.clusterCoverageTriedAt >= clusterCoverageRetry
	if !fresh && retryDue && !s.clusterCoverageRefreshing {
		s.clusterCoverageRefreshing = true
		s.clusterCoverageTriedAt = now
		go s.refreshClusterCoverage(now)
	}
	if s.clusterCoverageAt == 0 {
		return 0, false
	}
	return s.clusterCoverageVal, true
}

// markClusterCoverageReady is called once the startup cluster backfill has
// finished (or was skipped); it drops any cached value and computes afresh.
func (s *dxPostgresStore) markClusterCoverageReady(now int64) {
	s.clusterCoverageMu.Lock()
	s.clusterCoverageAt = 0
	s.clusterCoverageTriedAt = 0
	s.clusterCoverageMu.Unlock()
	s.clusterCoverageReady.Store(true)
	s.clusterCoverage(now)
}

func (s *dxPostgresStore) refreshClusterCoverage(now int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := s.computeClusterCoverage(ctx, now)

	s.clusterCoverageMu.Lock()
	defer s.clusterCoverageMu.Unlock()
	s.clusterCoverageRefreshing = false
	if err != nil {
		logDebug("grid-cluster baseline coverage refresh failed (keeping previous value): %v", err)
		return
	}
	s.clusterCoverageAt = now
	s.clusterCoverageVal = c
}

// computeClusterCoverage prefers the recorded spans: the cluster table's own
// start (cluster_baseline_first_observed_at, written by the backfill that
// rebuilds it) over the global start. Without that key (tables that were
// rebuilt before it existed) it falls back to the volume estimate.
func (s *dxPostgresStore) computeClusterCoverage(ctx context.Context, now int64) (float64, error) {
	var globalFirst, clusterFirst *int64
	if err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT v::bigint FROM dx_meta WHERE k = 'baseline_first_observed_at'),
			(SELECT v::bigint FROM dx_meta WHERE k = 'cluster_baseline_first_observed_at')
	`).Scan(&globalFirst, &clusterFirst); err != nil {
		return 0, err
	}
	if globalFirst != nil && clusterFirst != nil {
		return clusterCoverageFromSpans(*globalFirst, *clusterFirst, now), nil
	}
	var clusterSum, globalSum float64
	if err := s.pool.QueryRow(ctx, `
		SELECT
			COALESCE((SELECT SUM(count)::float8 FROM dx_baseline_cluster WHERE count > 0 AND count <= $1), 0),
			COALESCE((SELECT SUM(count)::float8 FROM dx_baseline_global WHERE count > 0 AND count <= $1), 0)
	`, maxPlausibleBaselineCount).Scan(&clusterSum, &globalSum); err != nil {
		return 0, err
	}
	return clusterCoverageFromTotals(clusterSum, globalSum), nil
}

// clusterCoverageFromSpans is the cluster table's span over the global one,
// clamped to (0, 1].
func clusterCoverageFromSpans(globalFirst, clusterFirst, now int64) float64 {
	globalSpan := now - globalFirst
	clusterSpan := now - clusterFirst
	if globalSpan <= 0 || clusterSpan <= 0 || clusterSpan >= globalSpan {
		return 1
	}
	return float64(clusterSpan) / float64(globalSpan)
}

// clusterCoverageFromTotals estimates the cluster table's history span as a
// fraction of the global table's. Every observed spot adds 1 to the global
// table and 1 per end with a valid locator (so ≈2) to the cluster table, so
// over the same span Σcluster ≈ 2·Σglobal. A smaller ratio means the cluster
// table holds less history than baseline_first_observed_at implies — e.g. the
// Sep 3 2026 TRUNCATE + backfill from ~3 days of raw spots — and normalising
// its counts by the global span would understate every cluster rate. The
// estimate is volume-weighted (a busier recent span reads slightly long);
// that bias is far smaller than the multi-× error it corrects. Clamped to
// (0, 1]: the cluster table can't legitimately be older than the global one.
func clusterCoverageFromTotals(clusterSum, globalSum float64) float64 {
	if globalSum <= 0 || clusterSum <= 0 {
		return 1
	}
	c := clusterSum / (2 * globalSum)
	if c > 1 {
		return 1
	}
	return c
}

func (s *dxPostgresStore) baselineStatsUncached(now int64) (int, int, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// History span comes from the tracked baseline-accumulation start in dx_meta
	// (a fast PK lookup), NOT from COUNT/MIN over the large tables. This is the
	// denominator that turns cumulative bucket counts into a spots/min rate, so
	// it must not depend on a slow COUNT(*) — which previously timed out at 2s,
	// errored, was silently swallowed, and left the span at 0 → baseline inflated.
	historyM := 0
	var firstObserved *int64
	if err := s.pool.QueryRow(ctx,
		`SELECT v::bigint FROM dx_meta WHERE k = 'baseline_first_observed_at'`,
	).Scan(&firstObserved); err != nil && err != pgx.ErrNoRows {
		return 0, 0, 0, err
	}
	if firstObserved != nil && *firstObserved > 0 && now > *firstObserved {
		historyM = int((now - *firstObserved) / 60)
	}

	// Bucket / event counts are display-only (baseline_buckets, event_count). Use
	// planner estimates (pg_class.reltuples) so an exact COUNT(*) over millions of
	// rows can't fail this call or stall the conditions endpoint.
	var bucketCount, eventCount int64
	_ = s.pool.QueryRow(ctx, `
		SELECT
			COALESCE((SELECT SUM(reltuples)::bigint FROM pg_class
				WHERE relname IN ('dx_baseline_global', 'dx_baseline_cluster')), 0),
			COALESCE((SELECT reltuples::bigint FROM pg_class
				WHERE relname = 'dx_raw_spots'), 0)
	`).Scan(&bucketCount, &eventCount)
	if bucketCount < 0 {
		bucketCount = 0
	}
	if eventCount < 0 {
		eventCount = 0
	}

	return int(bucketCount), int(eventCount), historyM, nil
}

// seedBaselineFirstObservedIfMissing records when baseline accumulation began,
// derived from the earliest persisted raw spot (the same observe() stream that
// fills the baseline buckets). The bucket tables carry no timestamp, so this is
// how we know the span to normalise their cumulative counts. Seeded once at
// startup; thereafter flushRawSpots keeps it at the minimum observed spot time.
// If there are no raw spots yet (fresh deployment), it stays unset and the rate
// degrades to "no baseline" until accumulation begins.
func (s *dxPostgresStore) seedBaselineFirstObservedIfMissing(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var exists bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM dx_meta WHERE k = 'baseline_first_observed_at')`,
	).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	var minT *int64
	if err := s.pool.QueryRow(ctx, `SELECT MIN(spot_time) FROM dx_raw_spots`).Scan(&minT); err != nil {
		return err
	}
	if minT == nil {
		return nil // no raw spots yet; flushRawSpots will set it as spots arrive
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO dx_meta (k, v) VALUES ('baseline_first_observed_at', $1)
		 ON CONFLICT (k) DO NOTHING`,
		fmt.Sprintf("%d", *minT))
	return err
}

// touchBaselineFirstObserved keeps baseline_first_observed_at at the minimum
// spot time ever flushed. Cheap single-row upsert run once per (batched) flush.
func (s *dxPostgresStore) touchBaselineFirstObserved(ctx context.Context, spotTime int64) {
	if spotTime <= 0 {
		return
	}
	_, _ = s.pool.Exec(ctx,
		`INSERT INTO dx_meta (k, v) VALUES ('baseline_first_observed_at', $1)
		 ON CONFLICT (k) DO UPDATE SET v = LEAST(dx_meta.v::bigint, EXCLUDED.v::bigint)::text`,
		fmt.Sprintf("%d", spotTime))
}

// rawSpotsExcludeRemovedSources is the dx_raw_spots predicate every spot
// loader applies: rows from the removed DX-cluster ingest
// (source_type='dxcluster') may linger in the table until retention prunes
// them, and must not be restored into hub.history or served by /api/history.
const rawSpotsExcludeRemovedSources = `LOWER(COALESCE(source_type, 'mqtt')) <> 'dxcluster'`

func (s *dxPostgresStore) loadSpotsBetweenWithSourceFilter(start, end int64) ([]MQTTMessage, error) {
	if end <= 0 {
		end = time.Now().Unix()
	}
	if start > end {
		start = end
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rows, err := s.pool.Query(ctx, `
		SELECT
			spot_time, sender_callsign, sender_locator,
			receiver_callsign, receiver_locator,
			band, mode, signal_report_db,
			COALESCE(frequency_khz, 0),
			COALESCE(source_type, 'mqtt')
		FROM dx_raw_spots
		WHERE spot_time BETWEEN $1 AND $2
		  AND `+rawSpotsExcludeRemovedSources+`
		ORDER BY spot_time ASC
	`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MQTTMessage, 0, 8192)
	for rows.Next() {
		var m MQTTMessage
		// F (frequency_khz) restores the frequency; without it, spots restored
		// after a restart carry freq 0.
		// Source (from source_type) restores the ingest tag so sourceTypeForMessage
		// tags backfilled RBN rows "rbn" (not "mqtt") and the frontend toggle works
		// across a restart.
		if err := rows.Scan(&m.T, &m.SC, &m.SL, &m.RC, &m.RL, &m.B, &m.MD, &m.RP, &m.F, &m.Source); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// loadRBNReceiverBands returns the last CW report of each RBN receiver on each
// band in [start,end). The skimmer is the sender of an RBN row. The caller asks
// for one hour at a time, which reads only its part of the (source_type,
// spot_time) index.
func (s *dxPostgresStore) loadRBNReceiverBands(start, end int64) ([]rbnBandSeen, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rbnLearnQueryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `
		SELECT sender_callsign, band, max(spot_time)
		FROM dx_raw_spots
		WHERE source_type = 'rbn'
		  AND spot_time >= $1 AND spot_time < $2
		  AND mode = 'CW'
		GROUP BY sender_callsign, band
	`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rbnBandSeen
	for rows.Next() {
		var r rbnBandSeen
		if err := rows.Scan(&r.skimmer, &r.band, &r.seen); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// historyQueryTimeout caps one /api/history range query. Generous enough for
// a 24h locator-pushdown scan on the prod box's slowest window, short enough
// that an abusive request can't pin a pool connection for minutes.
const historyQueryTimeout = 45 * time.Second

// loadSpotsRangeForTargets returns the raw spots in [start,end] that match the
// given QTH tokens (locator prefix or exact callsign — the same matching the
// live stream applies via matchAndCreateSpot), with the pushdown pushed into
// Postgres through the sargable ~>=~/~<~ locator prefix-range arms (and the
// = ANY callsign arm) so a 24h window uses the (locator, spot_time) indexes
// instead of materializing the whole window in Go. Row mapping and source
// semantics mirror loadSpotsBetweenWithSourceFilter (historic dxcluster rows
// excluded via rawSpotsExcludeRemovedSources).
//
// The token filter is intentionally a *superset* of matchAndCreateSpot's
// decision (e.g. a spot matching only via area-rings would be missed here):
// /api/history re-runs full matchAndCreateSpot in Go on the returned rows, so
// area-of-interest matching still works correctly against the slightly larger
// pre-filtered set.
//
// At most historyArchiveRowLimit rows are read, the newest ones, and returned
// oldest first; a result of that length is cut short (historyHandler flags it).
func (s *dxPostgresStore) loadSpotsRangeForTargets(start, end int64, tokens []string) ([]MQTTMessage, error) {
	if s == nil || len(tokens) == 0 {
		return nil, nil
	}
	norm := make([]string, 0, len(tokens))
	seen := make(map[string]struct{}, len(tokens))
	for _, t := range tokens {
		u := strings.ToUpper(strings.TrimSpace(t))
		if u == "" {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		norm = append(norm, u)
	}
	if len(norm) == 0 {
		return nil, nil
	}
	locators, calls := splitTargetTokens(norm)

	args := []any{start, end}
	arms := make([]string, 0, len(locators)+1)
	arms, args, _ = appendTargetArms(arms, args, len(args)+1, locators, calls)

	ctx, cancel := context.WithTimeout(context.Background(), historyQueryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, spotsRangeForTargetsSQL(arms, len(args)+1), append(args, historyArchiveRowLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MQTTMessage, 0, 1024)
	for rows.Next() {
		var m MQTTMessage
		if err := rows.Scan(&m.T, &m.SC, &m.SL, &m.RC, &m.RL, &m.B, &m.MD, &m.RP, &m.F, &m.Source); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Newest first from the query (so the LIMIT keeps the newest rows);
	// chronological for the bundle.
	slices.Reverse(out)
	return out, nil
}

// spotsRangeForTargetsSQL is the loadSpotsRangeForTargets query: $1/$2 the
// time range, arms the target filter, $limitArg the row limit.
func spotsRangeForTargetsSQL(arms []string, limitArg int) string {
	return fmt.Sprintf(`
		SELECT
			spot_time, sender_callsign, sender_locator,
			receiver_callsign, receiver_locator,
			band, mode, signal_report_db,
			COALESCE(frequency_khz, 0),
			COALESCE(source_type, 'mqtt')
		FROM dx_raw_spots
		WHERE spot_time BETWEEN $1 AND $2
		  AND (%s)
		  AND (%s)
		ORDER BY spot_time DESC
		LIMIT $%d
	`, strings.Join(arms, "\n\t\t  OR "), rawSpotsExcludeRemovedSources, limitArg)
}

// pruneRawSpotsOlderThan deletes dx_raw_spots rows whose spot_time is older
// than `cutoff` (a Unix-seconds value). Returns the total number of rows
// deleted across all batches.
//
// Deletion runs in index-backed batches (idx_dx_raw_spots_spot_time feeds the
// LIMIT subquery, the outer DELETE hits the id PK): a fresh short context per
// batch means a slow/timeout batch returns the rows already deleted (committed)
// plus an error, and the next hourly run resumes from the then-current cutoff —
// no more wholesale 60s abort losing all progress. Smaller per-statement work
// also lets autovacuum reclaim pages and refresh pg_class.reltuples (used by
// baselineStats) between batches. pruneMaxBatches is a runaway-loop backstop.
const (
	pruneRawSpotsBatchSize    = 50_000
	pruneRawSpotsBatchTimeout = 15 * time.Second
	pruneRawSpotsMaxBatches   = 1000
)

func (s *dxPostgresStore) pruneRawSpotsOlderThan(cutoff int64) (int64, error) {
	if s == nil {
		return 0, nil
	}
	var total int64
	for b := 0; b < pruneRawSpotsMaxBatches; b++ {
		ctx, cancel := context.WithTimeout(context.Background(), pruneRawSpotsBatchTimeout)
		tag, err := s.pool.Exec(ctx, `
			DELETE FROM dx_raw_spots
			WHERE id IN (SELECT id FROM dx_raw_spots
			             WHERE spot_time < $1
			             ORDER BY spot_time
			             LIMIT $2)`, cutoff, pruneRawSpotsBatchSize)
		cancel()
		if err != nil {
			return total, err
		}
		n := tag.RowsAffected()
		total += n
		if n < pruneRawSpotsBatchSize {
			break // caught up to cutoff
		}
	}
	return total, nil
}

// pruneDayIndexedBaselineOlderThan deletes rows whose day_index is older than
// cutoffDayIndex from a day-indexed baseline table (dx_region_baseline_daily).
// It is keyed (target_grid4,band,slot,region,day_index) with day_index last, so a plain `WHERE day_index < cutoff`
// cannot use the PK; the dedicated day_index index (built by initSchema /
// scripts/migrate_add_region_day_index.sql) makes the ctid-LIMIT subquery
// sargable. Batched with a fresh short context per batch (same rationale as
// pruneRawSpotsOlderThan) so a slow/timeout batch still commits what it deleted.
//
// table is a hardcoded identifier, not user input, so the fmt.Sprintf is safe.
const (
	pruneDayIndexBatchSize    = 50_000
	pruneDayIndexBatchTimeout = 15 * time.Second
	pruneDayIndexMaxBatches   = 200
)

func (s *dxPostgresStore) pruneDayIndexedBaselineOlderThan(table string, cutoffDayIndex int64) (int64, error) {
	if s == nil {
		return 0, nil
	}
	var total int64
	for b := 0; b < pruneDayIndexMaxBatches; b++ {
		ctx, cancel := context.WithTimeout(context.Background(), pruneDayIndexBatchTimeout)
		tag, err := s.pool.Exec(ctx, fmt.Sprintf(`
			DELETE FROM %s
			WHERE ctid IN (SELECT ctid FROM %s
			               WHERE day_index < $1
			               LIMIT $2)`, table, table), cutoffDayIndex, pruneDayIndexBatchSize)
		cancel()
		if err != nil {
			return total, err
		}
		n := tag.RowsAffected()
		total += n
		if n < pruneDayIndexBatchSize {
			break // caught up to cutoff
		}
	}
	return total, nil
}

// pruneRegionBaselinesOlderThan prunes dx_region_baseline_daily and the
// two station count tables (station_store.go). The small
// siblings wspr_region_baseline_daily and prop_region_baseline_daily are kept
// for good (~0.8 GB a year); their readers bound the days they read.
//
// The cutoff is gated by the Almanac fold (dxRegionPruneCutoff): unfolded and
// unrepaired days are kept past it for a grace period. If the gate cannot be
// evaluated that table is not pruned this round. The station count tables wait
// in the same way for the permanent record of their month
// (stationRecordCutoff).
func (s *dxPostgresStore) pruneRegionBaselinesOlderThan(cutoffDayIndex int64) (int64, error) {
	gate := func() (int64, error) {
		gateCtx, cancel := context.WithTimeout(context.Background(), almanacFoldDayTimeout)
		defer cancel()
		return s.dxRegionPruneCutoff(gateCtx, cutoffDayIndex)
	}
	stationGate := func() (int64, error) {
		gateCtx, cancel := context.WithTimeout(context.Background(), pruneDayIndexBatchTimeout)
		defer cancel()
		return s.stationRecordCutoff(gateCtx, cutoffDayIndex)
	}
	return pruneRegionBaselinesGated(gate, stationGate, s.pruneDayIndexedBaselineOlderThan, &s.pruneGateFailStreak)
}

// PruneGateFailStreak is the number of consecutive region-baseline prunes
// that skipped dx_region_baseline_daily because the fold gate failed.
func (s *dxPostgresStore) PruneGateFailStreak() int64 {
	if s == nil {
		return 0
	}
	return s.pruneGateFailStreak.Load()
}

// pruneGateEscalate reports whether a gate-failure streak of n should be
// logged at ERROR level: once at 3, then every 24 further failures.
func pruneGateEscalate(n int64) bool {
	return n == 3 || (n > 3 && (n-3)%24 == 0)
}

// pruneRegionBaselinesGated is pruneRegionBaselinesOlderThan with its
// dependencies injected. A gate error skips the dx table (never prune it
// ungated: that would drop unfolded days without recording them as lost),
// bumps streak and escalates to ERROR on a persistent failure; a gate
// success resets streak. An error of stationGate skips the station count
// tables.
func pruneRegionBaselinesGated(
	gate, stationGate func() (int64, error),
	prune func(table string, cutoffDayIndex int64) (int64, error),
	streak *atomic.Int64,
) (int64, error) {
	var total int64
	dxCutoff, gateErr := gate()
	if gateErr != nil {
		n := streak.Add(1)
		logInfo("dx_region_baseline_daily prune skipped: almanac fold gate unavailable (streak=%d): %v", n, gateErr)
		if pruneGateEscalate(n) {
			logError("dx_region_baseline_daily prune has been skipped %d times consecutively (almanac fold gate failing: %v); the table is growing past retention", n, gateErr)
		}
	} else {
		streak.Store(0)
		n, err := prune("dx_region_baseline_daily", dxCutoff)
		if err != nil {
			return n, fmt.Errorf("dx_region_baseline_daily: %w", err)
		}
		total = n
	}
	stationCutoff, err := stationGate()
	if err != nil {
		logError("station count prune skipped: the state of the permanent record is unknown: %v", err)
		return total, nil
	}
	// Coverage first: a coverage row without block rows would read as a half
	// hour without stations.
	for _, table := range []string{"dx_station_halfhour_coverage", "dx_station_halfhour"} {
		n, err := prune(table, stationCutoff)
		total += n
		if err != nil {
			return total, fmt.Errorf("%s: %w", table, err)
		}
	}
	return total, nil
}

// regionCalendarStatRow is one (band, region, slot) cell with daily-distribution
// statistics over a lookback window. Percentiles are computed in SQL over the
// distinct day_indexes that observed activity in the cell; days with zero
// activity are not synthesised (so percentiles describe "active days").
type regionCalendarStatRow struct {
	Band       string
	Region     string
	SlotOfDay  int
	P25        float64
	P50        float64
	P75        float64
	Mean       float64
	StdDev     float64
	Today      int64
	SampleDays int
}

// regionCalendarStats returns per (band, region, slot) statistics across the
// last `daysBack` day_indexes (ending at the day_index containing `now`).
// Aggregates across all target_grid4s (i.e. global view across observers).
// `today` is the spot count for the current UTC day at that cell.
func (s *dxPostgresStore) regionCalendarStats(ctx context.Context, daysBack int, now int64) ([]regionCalendarStatRow, error) {
	if s == nil {
		return nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if daysBack <= 0 {
		daysBack = 30
	}
	if now <= 0 {
		now = time.Now().Unix()
	}
	today := utcDayIndex(now)
	dayStart := today - int64(daysBack-1)

	rows, err := s.pool.Query(ctx, `
		WITH daily AS (
			SELECT band, region, slot_of_day, day_index,
			       SUM(spot_count)::bigint AS c
			FROM dx_region_baseline_daily
			WHERE day_index BETWEEN $1 AND $2
			  AND region <> ''
			  AND region <> '??'
			GROUP BY band, region, slot_of_day, day_index
		)
		SELECT band, region, slot_of_day,
		       percentile_cont(0.25) WITHIN GROUP (ORDER BY c) AS p25,
		       percentile_cont(0.50) WITHIN GROUP (ORDER BY c) AS p50,
		       percentile_cont(0.75) WITHIN GROUP (ORDER BY c) AS p75,
		       AVG(c)::double precision AS mean,
		       COALESCE(stddev_samp(c), 0)::double precision AS stddev,
		       COUNT(DISTINCT day_index)::int AS sample_days,
		       COALESCE(SUM(c) FILTER (WHERE day_index = $3), 0)::bigint AS today
		FROM daily
		GROUP BY band, region, slot_of_day
	`, dayStart, today, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]regionCalendarStatRow, 0, 4096)
	for rows.Next() {
		var r regionCalendarStatRow
		if err := rows.Scan(
			&r.Band, &r.Region, &r.SlotOfDay,
			&r.P25, &r.P50, &r.P75,
			&r.Mean, &r.StdDev, &r.SampleDays, &r.Today,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Almanac SNR counter columns (KTD13)
// ---------------------------------------------------------------------------

// almanacSNRSinceKey is the dx_meta key holding the SNR collection start: the
// first UTC day index whose region-baseline rows carry complete SNR counters
// (the day after the columns were first confirmed, so the partial deploy day
// is excluded). Written once; absent while the columns are missing.
const almanacSNRSinceKey = "almanac_snr_since_day"

// almanacSNRColumnsAddedKey records the unix time the SNR columns were added
// (live SNR counting starts there); written once, by the ALTER's process.
// The SNR backfill uses it as the deploy day's cutoff.
const almanacSNRColumnsAddedKey = "almanac_snr_columns_added_unix"

// regionSNRColumnNames are the Almanac SNR counters of
// dx_region_baseline_daily, in almanacSNRTierFloors order after snr_spots.
var regionSNRColumnNames = []string{"snr_spots", "snr_ge_m20", "snr_ge_m15", "snr_ge_m10", "snr_ge_m5", "snr_ge_0"}

const (
	regionSNRColumnsPresentSQL = `
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema = ANY (current_schemas(false))
		  AND table_name = 'dx_region_baseline_daily'
		  AND column_name = ANY($1::text[])`

	// One statement for all six columns: a constant DEFAULT makes ADD COLUMN
	// metadata-only (no rewrite) on PG ≥ 11, but it still needs the ACCESS
	// EXCLUSIVE lock on the hot ingest table — hence the presence check
	// first and lock_timeout around it.
	regionSNRColumnsAlterSQL = `
		ALTER TABLE dx_region_baseline_daily
			ADD COLUMN IF NOT EXISTS snr_spots INTEGER NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS snr_ge_m20 INTEGER NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS snr_ge_m15 INTEGER NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS snr_ge_m10 INTEGER NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS snr_ge_m5 INTEGER NOT NULL DEFAULT 0,
			ADD COLUMN IF NOT EXISTS snr_ge_0 INTEGER NOT NULL DEFAULT 0`

	regionSNRLockTimeoutSQL = `SET LOCAL lock_timeout = '5s'`

	almanacSNRSinceSeedSQL = `INSERT INTO dx_meta (k, v) VALUES ($1, $2) ON CONFLICT (k) DO NOTHING`
)

// regionSNRSchema is the database side of ensureRegionSNRColumns.
type regionSNRSchema interface {
	columnsPresent(ctx context.Context) (int, error)
	alterWithLockTimeout(ctx context.Context) error
	seedSince(ctx context.Context, day int64) error
	recordColumnsAdded(ctx context.Context, unix int64) error
}

// ensureRegionSNRColumns makes sure the SNR counter columns exist and records
// the SNR collection start. The ALTER only runs when a column is missing
// (ADD COLUMN IF NOT EXISTS takes the table lock even when it no-ops) and
// gives up after lock_timeout 5 s. Failure is logged, never fatal: ready
// stays false and the Almanac degrades to all-spots only. Returns ready.
func ensureRegionSNRColumns(ctx context.Context, db regionSNRSchema, ready *atomic.Bool, today int64) bool {
	n, err := db.columnsPresent(ctx)
	if err != nil {
		logError("almanac: SNR column check failed, SNR tiers disabled for this run: %v", err)
		return false
	}
	if n < len(regionSNRColumnNames) {
		if err := db.alterWithLockTimeout(ctx); err != nil {
			logError("almanac: adding the SNR columns to dx_region_baseline_daily failed (retried at the next start), SNR tiers disabled for this run: %v", err)
			return false
		}
		logInfo("almanac: added the SNR counter columns to dx_region_baseline_daily")
		// The live SNR counters start here: the SNR backfill
		// (almanac_snr_backfill.go) adds the deploy day's earlier spots
		// from dx_raw_spots up to this instant.
		if err := db.recordColumnsAdded(ctx, time.Now().Unix()); err != nil {
			logError("almanac: recording the SNR column-add time failed (the SNR backfill then needs -almanac-snr-backfill-cutoff-unix): %v", err)
		}
	}
	ready.Store(true)
	if err := db.seedSince(ctx, today+1); err != nil {
		logError("almanac: recording the SNR collection start failed (retried at the next start): %v", err)
	}
	return true
}

type pgRegionSNRSchema struct {
	pool *pgxpool.Pool
}

func (p *pgRegionSNRSchema) columnsPresent(ctx context.Context) (int, error) {
	var n int
	err := p.pool.QueryRow(ctx, regionSNRColumnsPresentSQL, regionSNRColumnNames).Scan(&n)
	return n, err
}

func (p *pgRegionSNRSchema) alterWithLockTimeout(ctx context.Context) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, regionSNRLockTimeoutSQL); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, regionSNRColumnsAlterSQL); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *pgRegionSNRSchema) seedSince(ctx context.Context, day int64) error {
	_, err := p.pool.Exec(ctx, almanacSNRSinceSeedSQL, almanacSNRSinceKey, fmt.Sprintf("%d", day))
	return err
}

func (p *pgRegionSNRSchema) recordColumnsAdded(ctx context.Context, unix int64) error {
	_, err := p.pool.Exec(ctx, almanacSNRSinceSeedSQL, almanacSNRColumnsAddedKey, fmt.Sprintf("%d", unix))
	return err
}

// loadCallsignLocators returns the persisted QRZ answers still within their
// TTL (positive rows fetched after positiveSince, negative ones after
// negativeSince) and deletes the rest.
func (s *dxPostgresStore) loadCallsignLocators(ctx context.Context, positiveSince, negativeSince int64) ([]callLocatorRow, error) {
	if s == nil || s.pool == nil {
		return nil, nil
	}
	if _, err := s.pool.Exec(ctx, `
		DELETE FROM callsign_locators
		WHERE (locator IS NOT NULL AND fetched_at < $1)
		   OR (locator IS NULL AND fetched_at < $2)`, positiveSince, negativeSince); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT callsign, COALESCE(locator, ''), fetched_at FROM callsign_locators`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []callLocatorRow
	for rows.Next() {
		var r callLocatorRow
		if err := rows.Scan(&r.Call, &r.Locator, &r.FetchedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// upsertCallsignLocator stores one QRZ answer (loc "" = negative).
func (s *dxPostgresStore) upsertCallsignLocator(ctx context.Context, call, loc string, fetchedAt int64) error {
	if s == nil || s.pool == nil {
		return nil
	}
	var locArg any
	if loc != "" {
		locArg = loc
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO callsign_locators (callsign, locator, source, fetched_at)
		VALUES ($1, $2::text, 'qrz', $3)
		ON CONFLICT (callsign) DO UPDATE
		SET locator = EXCLUDED.locator, source = EXCLUDED.source, fetched_at = EXCLUDED.fetched_at`,
		call, locArg, fetchedAt)
	return err
}
