package main

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"strings"
	"sync"
	"time"

	"horstreporter/internal/region"

	"github.com/jackc/pgx/v5"
)

// wsprClimatologyBucket is one accumulated count keyed by (band, slot, region).
// The in-memory fallback tracks per-day-index counts so StdDev can be
// computed; the Postgres path uses wspr_region_baseline_daily (same key).
type wsprClimatologyBucket struct {
	Band       string          `json:"band"`
	SlotOfDay  int             `json:"slot_of_day"`
	Region     string          `json:"region"`
	Count      int64           `json:"count"` // total across all days (for backward compat in JSONL)
	SampleDays int             `json:"sample_days"`
	DayCounts  map[int64]int64 `json:"day_counts,omitempty"` // day_index → count (for stddev)
}

// wsprRegionCalendarStatRow mirrors regionCalendarStatRow but for the WSPR
// climatology. Mean and StdDev are per-(band, region, slot) across the
// lookback window; Today is the current UTC day's count; SampleDays is the
// number of distinct day_indexes with activity.
type wsprRegionCalendarStatRow struct {
	Band       string
	Region     string
	SlotOfDay  int
	Mean       float64
	StdDev     float64
	Today      int64
	SampleDays int
}

// wsprClimatologySnapshot is the JSONL save/load shape for the in-memory
// fallback (no Postgres). Buckets are aggregated (no per-day-index breakdown),
// so SampleDays is approximate (derived from firstEventAt/lastEventAt span).
type wsprClimatologySnapshot struct {
	Version      int                               `json:"version"`
	SavedAt      int64                             `json:"saved_at"`
	FirstEventAt int64                             `json:"first_event_at"`
	LastEventAt  int64                             `json:"last_event_at"`
	Buckets      map[string]*wsprClimatologyBucket `json:"buckets"`
}

// WsprClimatologyEngine accumulates a WSPR climatology keyed by
// (band × 11 DXPulse region × slot-of-day). It mirrors the DxBaselineEngine
// pattern: in-memory buckets + optional Postgres store + JSONL fallback.
type WsprClimatologyEngine struct {
	mu           sync.RWMutex
	path         string
	store        *dxPostgresStore // shared with DxBaselineEngine; nil in dev
	buckets      map[string]*wsprClimatologyBucket
	firstEventAt int64
	lastEventAt  int64

	// pendingWsprRegion is the Postgres flush queue, mirroring pendingRegion.
	pendingWsprRegion map[wsprRegionBaselineKey]int64
	pendingWsprCount  int

	// prunedDay is the UTC day of the last pruneOldDaysLocked pass.
	prunedDay int64

	// statsCache mirrors the prop_intel region-baseline cache pattern.
	statsCache      []wsprRegionCalendarStatRow
	statsCacheAt    int64
	statsCacheTTL   int64
	statsCacheErrAt int64 // unix seconds of the last PG failure; 0 when none/valid
	// statsRefreshing marks a background refresh in flight (guarded by mu);
	// statsLoadMu serialises cold loads, which run outside mu.
	statsRefreshing bool
	statsLoadMu     sync.Mutex
	// queryStats replaces the store query (test seam; nil = the store's).
	queryStats func(ctx context.Context, st *dxPostgresStore, daysBack int, now int64) ([]wsprRegionCalendarStatRow, error)
}

// wsprRegionBaselineKey is the Postgres flush key for wspr_region_baseline_daily.
type wsprRegionBaselineKey struct {
	Band      string
	SlotOfDay int
	Region    string
	DayIndex  int64
}

const (
	wsprClimatologyVersion         = 1
	wsprClimatologyStatsCacheTTL   = 120 // seconds
	wsprClimatologyDefaultDaysBack = 30
	// wsprClimatologyMaxPending caps the pending flush queue to prevent
	// unbounded memory growth during a Postgres outage. When the cap is
	// exceeded, the oldest day indexes are dropped (data loss preferred
	// over OOM).
	wsprClimatologyMaxPending = 100000
)

func newWsprClimatologyEngine(path string) *WsprClimatologyEngine {
	return &WsprClimatologyEngine{
		path:              strings.TrimSpace(path),
		buckets:           make(map[string]*wsprClimatologyBucket),
		pendingWsprRegion: make(map[wsprRegionBaselineKey]int64, 2048),
		statsCacheTTL:     wsprClimatologyStatsCacheTTL,
	}
}

// SetStore wires the shared Postgres store (same pool as DxBaselineEngine).
func (e *WsprClimatologyEngine) SetStore(st *dxPostgresStore) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.store = st
	e.mu.Unlock()
}

// wsprClimatologyKey formats the in-memory bucket key: "band|slot|region".
func wsprClimatologyKey(band string, slot int, region string) string {
	return band + "|" + itoa(slot) + "|" + region
}

// Observe records one WSPR spot into the climatology. The remote end's
// DXPulse region is the region axis (one key per spot, not two — the WSPR
// climatology is a global-mesh reference, not from-here).
func (e *WsprClimatologyEngine) Observe(m MQTTMessage) {
	if e == nil {
		return
	}
	band := normalizeBand(m.B)
	if band == "" {
		return
	}
	sl := strings.ToUpper(strings.TrimSpace(m.SL))
	rl := strings.ToUpper(strings.TrimSpace(m.RL))
	if sl == "" || rl == "" {
		return
	}
	ts := m.T
	if ts <= 0 {
		ts = time.Now().Unix()
	}
	slot := utcSlotOfDay(ts)

	// Resolve the remote end's region. For the global-mesh climatology, we
	// key by the receiver locator's region (SL) — the station that heard the
	// beacon. This mirrors how prop_intel keys cells (by the remote end's
	// region) and gives "which region is the path landing in".
	reg := region.FromLocator(sl)
	if reg == region.Unknown {
		// Fall back to transmitter region if receiver region is unknown.
		reg = region.FromLocator(rl)
		if reg == region.Unknown {
			return
		}
	}

	key := wsprClimatologyKey(band, slot, string(reg))

	e.mu.Lock()
	if ts > 0 {
		if e.firstEventAt == 0 || ts < e.firstEventAt {
			e.firstEventAt = ts
		}
		if ts > e.lastEventAt {
			e.lastEventAt = ts
		}
	}

	b := e.buckets[key]
	if b == nil {
		b = &wsprClimatologyBucket{Band: band, SlotOfDay: slot, Region: string(reg), DayCounts: make(map[int64]int64)}
		e.buckets[key] = b
	}
	b.Count++
	dayIndex := utcDayIndex(ts)
	b.DayCounts[dayIndex]++
	// Once per UTC day (and at the first spot after a Load): drop the days no
	// reader looks at any more. The reference day is the newest observed day,
	// never past the wall clock (a reporter with a wrong clock must not wipe
	// the window).
	if dayIndex > e.prunedDay {
		e.pruneOldDaysLocked(min(utcDayIndex(time.Now().Unix()), utcDayIndex(e.lastEventAt)))
	}

	// Postgres flush queue.
	st := e.store
	if st != nil {
		pk := wsprRegionBaselineKey{Band: band, SlotOfDay: slot, Region: string(reg), DayIndex: dayIndex}
		e.pendingWsprRegion[pk]++
		e.pendingWsprCount++
	}
	e.mu.Unlock()
}

// pruneOldDaysLocked deletes the DayCounts entries older than the stats
// window (wsprClimatologyDefaultDaysBack days plus one of slack) and the
// buckets left without any day. No-op when today was already pruned. Caller
// must hold e.mu for writing.
func (e *WsprClimatologyEngine) pruneOldDaysLocked(today int64) {
	if today <= e.prunedDay {
		return
	}
	e.prunedDay = today
	minDay := today - wsprClimatologyDefaultDaysBack
	for k, b := range e.buckets {
		if b == nil {
			continue
		}
		if pruneDayCounts(b.DayCounts, minDay) == 0 {
			delete(e.buckets, k)
		}
	}
}

// Load reads the JSONL fallback snapshot from disk. No-op if path is empty or
// file does not exist.
func (e *WsprClimatologyEngine) Load() error {
	if e == nil || e.path == "" {
		return nil
	}
	raw, err := os.ReadFile(e.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var snap wsprClimatologySnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.buckets = make(map[string]*wsprClimatologyBucket, len(snap.Buckets))
	for k, v := range snap.Buckets {
		if v == nil {
			continue
		}
		cp := *v
		if cp.DayCounts == nil { // omitempty: Observe writes into the map
			cp.DayCounts = make(map[int64]int64)
		}
		e.buckets[k] = &cp
	}
	e.firstEventAt = snap.FirstEventAt
	e.lastEventAt = snap.LastEventAt
	return nil
}

// Save writes the in-memory buckets to the JSONL fallback file atomically.
func (e *WsprClimatologyEngine) Save() error {
	if e == nil || e.path == "" {
		return nil
	}
	e.mu.RLock()
	snap := wsprClimatologySnapshot{
		Version:      wsprClimatologyVersion,
		SavedAt:      time.Now().Unix(),
		FirstEventAt: e.firstEventAt,
		LastEventAt:  e.lastEventAt,
		Buckets:      make(map[string]*wsprClimatologyBucket, len(e.buckets)),
	}
	for k, v := range e.buckets {
		if v == nil {
			continue
		}
		cp := *v
		// Deep-copy DayCounts: Observe keeps writing the live map after the
		// lock is released, and marshalling a shared map is a fatal
		// concurrent map iteration and map write.
		cp.DayCounts = maps.Clone(v.DayCounts)
		snap.Buckets[k] = &cp
	}
	e.mu.RUnlock()
	return writeJSONAtomic(e.path, snap)
}

// Stats returns bucket count and history span for /api/stats surfacing.
func (e *WsprClimatologyEngine) Stats(now int64) (bucketCount int, historyMinutes int) {
	if e == nil {
		return 0, 0
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	bucketCount = len(e.buckets)
	if e.firstEventAt > 0 && e.lastEventAt > 0 {
		historyMinutes = int((e.lastEventAt - e.firstEventAt) / 60)
	}
	return bucketCount, historyMinutes
}

// FlushPendingWsprRegion batches the pending WSPR region counts into the
// Postgres wspr_region_baseline_daily table. Mirrors flushPending's region arm.
func (s *dxPostgresStore) FlushPendingWsprRegion(ctx context.Context, pending map[wsprRegionBaselineKey]int64) error {
	if s == nil || len(pending) == 0 {
		return nil
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	batch := &pgx.Batch{}
	queued := 0
	for k, v := range pending {
		batch.Queue(`
			INSERT INTO wspr_region_baseline_daily (band, slot_of_day, region, day_index, spot_count)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (band, slot_of_day, region, day_index)
			DO UPDATE SET spot_count = wspr_region_baseline_daily.spot_count + EXCLUDED.spot_count
		`, k.Band, k.SlotOfDay, k.Region, k.DayIndex, v)
		queued++
	}
	if queued > 0 {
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
	}
	return tx.Commit(ctx)
}

// FlushPending drains the WSPR region pending queue to Postgres. Called by
// the store's flush loop. Returns the number of keys flushed.
func (e *WsprClimatologyEngine) FlushPending(ctx context.Context) (int, error) {
	if e == nil {
		return 0, nil
	}
	e.mu.Lock()
	st := e.store
	pending := e.pendingWsprRegion
	count := e.pendingWsprCount
	e.pendingWsprRegion = make(map[wsprRegionBaselineKey]int64, 2048)
	e.pendingWsprCount = 0
	e.mu.Unlock()

	if st == nil || len(pending) == 0 {
		return 0, nil
	}
	err := st.FlushPendingWsprRegion(ctx, pending)
	if err != nil {
		// Re-enqueue on failure (mirrors mergePendingBack), but cap growth
		// to prevent OOM during a prolonged Postgres outage.
		e.mu.Lock()
		for k, v := range pending {
			e.pendingWsprRegion[k] += v
		}
		e.pendingWsprCount += count
		// If the pending queue exceeds the cap, drop oldest day indexes.
		if e.pendingWsprCount > wsprClimatologyMaxPending {
			e.pendingWsprRegion, e.pendingWsprCount = capPendingWsprRegion(e.pendingWsprRegion, wsprClimatologyMaxPending)
		}
		e.mu.Unlock()
		return 0, err
	}
	return len(pending), nil
}

// ensureWsprRegionBaseline creates the wspr_region_baseline_daily table if it
// does not exist. Called once on startup when Postgres is configured.
func (s *dxPostgresStore) ensureWsprRegionBaseline(ctx context.Context) error {
	if s == nil {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS wspr_region_baseline_daily (
			band TEXT NOT NULL,
			slot_of_day INTEGER NOT NULL,
			region TEXT NOT NULL,
			day_index BIGINT NOT NULL,
			spot_count BIGINT NOT NULL,
			PRIMARY KEY (band, slot_of_day, region, day_index)
		);
		CREATE INDEX IF NOT EXISTS idx_wspr_region_baseline_daily_day_index
			ON wspr_region_baseline_daily (day_index);
	`)
	return err
}

// WsprRegionCalendarStats returns per (band, region, slot) statistics across
// the last daysBack day_indexes from the WSPR climatology. Mirrors
// regionCalendarStats but queries wspr_region_baseline_daily.
func (s *dxPostgresStore) WsprRegionCalendarStats(ctx context.Context, daysBack int, now int64) ([]wsprRegionCalendarStatRow, error) {
	if s == nil {
		return nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if daysBack <= 0 {
		daysBack = wsprClimatologyDefaultDaysBack
	}
	if now <= 0 {
		now = time.Now().Unix()
	}
	today := utcDayIndex(now)
	dayStart := today - int64(daysBack-1)

	// (band, slot_of_day, region, day_index) is the primary key, so a per-day
	// SUM would be a no-op: aggregate the table directly (~150 ms instead of
	// ~580 ms, identical results).
	rows, err := s.pool.Query(ctx, `
		-- Completed days only, zero-filled from the first ingested day (see
		-- PropRegionCalendarStats).
		SELECT band, region, slot_of_day,
		       COALESCE(SUM(spot_count) FILTER (WHERE day_index < $3), 0)::double precision AS hist_sum,
		       COALESCE(SUM(spot_count::double precision * spot_count) FILTER (WHERE day_index < $3), 0)::double precision AS hist_sq,
		       (MIN(MIN(day_index)) OVER ())::bigint AS first_day,
		       COALESCE(SUM(spot_count) FILTER (WHERE day_index = $3), 0)::bigint AS today
		FROM wspr_region_baseline_daily
		WHERE day_index BETWEEN $1 AND $2
		  AND region <> ''
		  AND region <> '??'
		GROUP BY band, region, slot_of_day
	`, dayStart, today, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]wsprRegionCalendarStatRow, 0, 4096)
	for rows.Next() {
		var r wsprRegionCalendarStatRow
		var histSum, histSq float64
		var firstDay int64
		if err := rows.Scan(&r.Band, &r.Region, &r.SlotOfDay, &histSum, &histSq, &firstDay, &r.Today); err != nil {
			return nil, err
		}
		r.SampleDays = completedReferenceDays(firstDay, dayStart, today)
		r.Mean, r.StdDev = zeroFilledDayStats(histSum, histSq, r.SampleDays)
		out = append(out, r)
	}
	return out, rows.Err()
}

// RegionCalendarStats returns the WSPR climatology stats for the current slot,
// cached for statsCacheTTL seconds. When Postgres is nil, computes from the
// in-memory buckets. Includes single-flight + negative cache mirroring the
// FT8 loadFT8Baselines pattern.
func (e *WsprClimatologyEngine) RegionCalendarStats(ctx context.Context, daysBack int, now int64) []wsprRegionCalendarStatRow {
	if e == nil {
		return nil
	}
	if daysBack <= 0 {
		daysBack = wsprClimatologyDefaultDaysBack
	}
	if now <= 0 {
		now = time.Now().Unix()
	}

	// Fast path (RLock): serve from success cache or negative cache.
	e.mu.RLock()
	cacheAge := now - e.statsCacheAt
	cached := e.statsCache
	ttl := e.statsCacheTTL
	errAt := e.statsCacheErrAt
	st := e.store
	e.mu.RUnlock()
	if ttl > 0 && cacheAge >= 0 && cacheAge < ttl && cached != nil {
		return cached
	}
	if errAge := now - errAt; cached == nil && errAt != 0 && errAge >= 0 && errAge < propIntelRegionBaselineNegCacheTTL {
		return nil
	}

	// Stale copy and a Postgres store: serve the copy, refresh in the
	// background (the query used to run inside the request that found the
	// cache expired).
	if st != nil && cached != nil {
		e.refreshStatsAsync(st, daysBack, now)
		return cached
	}

	if st != nil {
		// Cold load, outside e.mu: Observe takes that lock under the hub write
		// lock, so holding it across a Postgres round trip stalled ingest and
		// every history reader for the query's duration.
		e.statsLoadMu.Lock()
		defer e.statsLoadMu.Unlock()
		e.mu.RLock()
		if e.statsCache != nil && now-e.statsCacheAt < ttl {
			rows := e.statsCache
			e.mu.RUnlock()
			return rows
		}
		if e.statsCache == nil && e.statsCacheErrAt != 0 && now-e.statsCacheErrAt < propIntelRegionBaselineNegCacheTTL {
			e.mu.RUnlock()
			return nil
		}
		e.mu.RUnlock()

		rows, err := e.fetchStats(ctx, st, daysBack, now)
		e.mu.Lock()
		defer e.mu.Unlock()
		if err != nil {
			logDebug("WSPR climatology stats query failed: %v", err)
			e.statsCacheErrAt = now
			// Serve stale cache if available, otherwise fall back to in-memory.
			if e.statsCache != nil {
				return e.statsCache
			}
			// statsCacheErrAt stays set: it is the back-off.
			e.statsCache = e.regionCalendarStatsFromMemoryLocked(now, daysBack)
			e.statsCacheAt = now
			return e.statsCache
		}
		e.statsCache = rows
		e.statsCacheAt = now
		e.statsCacheErrAt = 0
		return rows
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if ttl > 0 && (now-e.statsCacheAt) < ttl && e.statsCache != nil {
		return e.statsCache
	}
	rows := e.regionCalendarStatsFromMemoryLocked(now, daysBack)
	e.statsCache = rows
	e.statsCacheAt = now
	e.statsCacheErrAt = 0
	return rows
}

// refreshStatsAsync reloads the climatology from Postgres in the background
// (one refresh at a time, none within the failure back-off) and swaps it in.
func (e *WsprClimatologyEngine) refreshStatsAsync(st *dxPostgresStore, daysBack int, now int64) {
	e.mu.Lock()
	if e.statsRefreshing || (e.statsCacheErrAt != 0 && now-e.statsCacheErrAt >= 0 && now-e.statsCacheErrAt < propIntelRegionBaselineNegCacheTTL) {
		e.mu.Unlock()
		return
	}
	e.statsRefreshing = true
	e.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), propIntelRegionBaselineRefreshTimeout)
		rows, err := e.fetchStats(ctx, st, daysBack, now)
		cancel()
		e.mu.Lock()
		defer e.mu.Unlock()
		e.statsRefreshing = false
		if err != nil {
			logDebug("WSPR climatology stats refresh failed (keeping the previous copy): %v", err)
			e.statsCacheErrAt = now
			return
		}
		e.statsCache = rows
		e.statsCacheAt = now
		e.statsCacheErrAt = 0
	}()
}

func (e *WsprClimatologyEngine) fetchStats(ctx context.Context, st *dxPostgresStore, daysBack int, now int64) ([]wsprRegionCalendarStatRow, error) {
	if e.queryStats != nil {
		return e.queryStats(ctx, st, daysBack, now)
	}
	return st.WsprRegionCalendarStats(ctx, daysBack, now)
}

// WarmStats loads the climatology once in the background at startup, so the
// first request after a restart does not pay the cold query.
func (e *WsprClimatologyEngine) WarmStats() {
	if e == nil {
		return
	}
	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()
	if st == nil {
		return
	}
	go e.RegionCalendarStats(context.Background(), wsprClimatologyDefaultDaysBack, time.Now().Unix())
}

// regionCalendarStatsFromMemory computes climatology stats from the in-memory
// buckets over the default window.
func (e *WsprClimatologyEngine) regionCalendarStatsFromMemory(now int64) []wsprRegionCalendarStatRow {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.regionCalendarStatsFromMemoryLocked(now, wsprClimatologyDefaultDaysBack)
}

// regionCalendarStatsFromMemoryLocked is the lock-free variant, with the same
// semantics as WsprRegionCalendarStats: the last daysBack days, completed days
// only, zero-filled from the first observed day. Caller must hold e.mu.
func (e *WsprClimatologyEngine) regionCalendarStatsFromMemoryLocked(now int64, daysBack int) []wsprRegionCalendarStatRow {
	if len(e.buckets) == 0 {
		return nil
	}
	if daysBack <= 0 {
		daysBack = wsprClimatologyDefaultDaysBack
	}
	today := utcDayIndex(now)
	dayStart := today - int64(daysBack-1)
	firstDay := int64(0)
	haveFirst := false
	for _, b := range e.buckets {
		if b == nil {
			continue
		}
		for d := range b.DayCounts {
			if d >= dayStart && d <= today && (!haveFirst || d < firstDay) {
				firstDay, haveFirst = d, true
			}
		}
	}
	n := 0
	if haveFirst {
		n = completedReferenceDays(firstDay, dayStart, today)
	}
	out := make([]wsprRegionCalendarStatRow, 0, len(e.buckets))
	for _, b := range e.buckets {
		if b == nil || len(b.DayCounts) == 0 {
			continue
		}
		var sum, sumSq float64
		var todayCount int64
		inWindow := false
		for dayIdx, c := range b.DayCounts {
			if dayIdx < dayStart || dayIdx > today {
				continue
			}
			inWindow = true
			if dayIdx == today {
				todayCount = c
				continue
			}
			sum += float64(c)
			sumSq += float64(c) * float64(c)
		}
		if !inWindow {
			continue
		}
		meanVal, stddev := zeroFilledDayStats(sum, sumSq, n)
		out = append(out, wsprRegionCalendarStatRow{
			Band:       b.Band,
			Region:     b.Region,
			SlotOfDay:  b.SlotOfDay,
			Mean:       meanVal,
			StdDev:     stddev,
			Today:      todayCount,
			SampleDays: n,
		})
	}
	return out
}

// capPendingWsprRegion drops the oldest day-index entries from the pending
// map until it fits within maxKeys. This prevents unbounded growth during a
// Postgres outage (data loss preferred over OOM).
func capPendingWsprRegion(pending map[wsprRegionBaselineKey]int64, maxKeys int) (map[wsprRegionBaselineKey]int64, int) {
	if len(pending) <= maxKeys {
		return pending, len(pending)
	}
	// Find the median day index; drop entries below it.
	var minDay, maxDay int64
	for k := range pending {
		if minDay == 0 || k.DayIndex < minDay {
			minDay = k.DayIndex
		}
		if k.DayIndex > maxDay {
			maxDay = k.DayIndex
		}
	}
	cutoff := minDay + (maxDay-minDay)/2
	out := make(map[wsprRegionBaselineKey]int64, maxKeys)
	for k, v := range pending {
		if k.DayIndex < cutoff {
			continue
		}
		out[k] = v
	}
	return out, len(out)
}

// FlushPendingAsync is the goroutine loop that periodically flushes the
// WSPR region pending queue to Postgres. Mirrors the DX baseline flush loop.
func (e *WsprClimatologyEngine) FlushPendingAsync(interval time.Duration, stop <-chan struct{}) {
	if e == nil || interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			n, err := e.FlushPending(ctx)
			cancel()
			if err != nil {
				logDebug("WSPR climatology flush failed: %v", err)
			} else if n > 0 {
				logDebug("WSPR climatology flushed %d region keys", n)
			}
		}
	}
}

// SaveLoop periodically saves the in-memory buckets to the JSONL fallback.
func (e *WsprClimatologyEngine) SaveLoop(interval time.Duration, stop <-chan struct{}) {
	if e == nil || e.path == "" || interval <= 0 {
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if err := e.Save(); err != nil {
				logDebug("WSPR climatology JSONL save failed: %v", err)
			}
		}
	}
}
