package main

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"horstreporter/internal/region"

	"github.com/jackc/pgx/v5"
)

// prop_baseline.go is the unified per-source band × region climatology engine
// backing /api/prop_intel/v2. It generalizes WsprClimatologyEngine to every
// ingest source: buckets are keyed "band|source|slot|region", and the region
// axis is the receiver/reporter side per the source profile's ReceiverSide
// (pskr reports land on RC/RL; wspr/rbn on SC/SL).
//
// IMPORTANT: WsprClimatologyEngine (wspr_climatology.go) remains live and
// untouched — /api/prop_intel v1 (horstapp widgets) reads it. The two engines
// write different tables (wspr_region_baseline_daily vs
// prop_region_baseline_daily); do NOT merge the Observe paths or WSPR counts
// would double.

// propBaselineBucket is one accumulated count keyed by (band, source, slot, region).
type propBaselineBucket struct {
	Band       string          `json:"band"`
	Source     string          `json:"source"` // public profile name
	SlotOfDay  int             `json:"slot_of_day"`
	Region     string          `json:"region"`
	Count      int64           `json:"count"`
	SampleDays int             `json:"sample_days"`
	DayCounts  map[int64]int64 `json:"day_counts,omitempty"`
}

// propRegionCalendarStatRow is one (band, source, region, slot) stats row.
type propRegionCalendarStatRow struct {
	Band       string
	Source     string
	Region     string
	SlotOfDay  int
	Mean       float64
	StdDev     float64
	Today      int64
	SampleDays int
}

// propBaselineSnapshot is the JSONL save/load shape for the in-memory
// fallback (no Postgres). Version 2 adds the Source field on buckets.
type propBaselineSnapshot struct {
	Version      int                            `json:"version"`
	SavedAt      int64                          `json:"saved_at"`
	FirstEventAt int64                          `json:"first_event_at"`
	LastEventAt  int64                          `json:"last_event_at"`
	Buckets      map[string]*propBaselineBucket `json:"buckets"`
}

// propBaselineKey is the Postgres flush key for prop_region_baseline_daily.
type propBaselineKey struct {
	Band      string
	Source    string
	SlotOfDay int
	Region    string
	DayIndex  int64
}

// propBaselineEngine accumulates a climatology keyed by
// (band × source × 11-region × slot-of-day). Mirrors WsprClimatologyEngine:
// in-memory buckets + optional Postgres store + JSONL fallback.
type propBaselineEngine struct {
	mu           sync.RWMutex
	path         string
	legacyPath   string // v1 wspr_climatology.json import source
	store        *dxPostgresStore
	buckets      map[string]*propBaselineBucket
	firstEventAt int64
	lastEventAt  int64

	pending      map[propBaselineKey]int64
	pendingCount int

	// prunedDay is the UTC day of the last pruneOldDaysLocked pass.
	prunedDay int64

	statsCache      []propRegionCalendarStatRow
	statsCacheAt    int64
	statsCacheTTL   int64
	statsCacheErrAt int64
	// statsRefreshing marks a background refresh in flight (guarded by mu);
	// statsLoadMu serialises cold loads, which run outside mu.
	statsRefreshing bool
	statsLoadMu     sync.Mutex
	// queryStats replaces the store query (test seam; nil = the store's).
	queryStats func(ctx context.Context, st *dxPostgresStore, daysBack int, now int64) ([]propRegionCalendarStatRow, error)
}

const (
	propBaselineVersion         = 2
	propBaselineStatsCacheTTL   = 120 // seconds
	propBaselineDefaultDaysBack = 30
	// propBaselineMaxPending caps the pending flush queue during a Postgres
	// outage (oldest day indexes dropped; data loss preferred over OOM).
	propBaselineMaxPending = 100000
)

func newPropBaselineEngine(path, legacyPath string) *propBaselineEngine {
	return &propBaselineEngine{
		path:          strings.TrimSpace(path),
		legacyPath:    strings.TrimSpace(legacyPath),
		buckets:       make(map[string]*propBaselineBucket),
		pending:       make(map[propBaselineKey]int64, 4096),
		statsCacheTTL: propBaselineStatsCacheTTL,
	}
}

// SetStore wires the shared Postgres store (same pool as DxBaselineEngine).
func (e *propBaselineEngine) SetStore(st *dxPostgresStore) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.store = st
	e.mu.Unlock()
}

// propBaselineBucketKey formats the in-memory key: "band|source|slot|region".
func propBaselineBucketKey(band, source string, slot int, reg string) string {
	return band + "|" + source + "|" + itoa(slot) + "|" + reg
}

// appendPropBaselineKey appends the same "band|source|slot|region" key to buf
// without allocating. The result is for map lookups only — clone before
// retaining (the Observe insert below does).
func appendPropBaselineKey(buf []byte, band, source string, slot int, reg string) []byte {
	buf = append(buf, band...)
	buf = append(buf, '|')
	buf = append(buf, source...)
	buf = append(buf, '|')
	buf = strconv.AppendInt(buf, int64(slot), 10)
	buf = append(buf, '|')
	return append(buf, reg...)
}

// Observe records one spot of any known source into the climatology. Called
// from the hub broadcast funnel so every ingest contributes. The region axis
// is the receiver/reporter end's region (per the source profile), with the
// other end as fallback — global-mesh reference, not from-here.
func (e *propBaselineEngine) Observe(m MQTTMessage) {
	if e == nil {
		return
	}
	src := m.Source
	if src == "" {
		src = "mqtt" // MQTT ingest leaves Source empty (only wspr/rbn tag theirs)
	}
	prof, ok := propIntelProfilesByTag[src]
	if !ok {
		return
	}
	band := normalizeBand(m.B)
	if band == "" || !bandInScope(band) {
		return
	}
	// Raw (mixed-case) locators: this runs once per ingested message, so no
	// upper-cased copies here — regionFromRawLocatorCached folds on a miss.
	recvLoc, otherLoc := strings.TrimSpace(m.SL), strings.TrimSpace(m.RL)
	if prof.ReceiverSide == "rc" {
		recvLoc, otherLoc = otherLoc, recvLoc
	}
	if recvLoc == "" || otherLoc == "" {
		return
	}
	ts := m.T
	if ts <= 0 {
		ts = time.Now().Unix()
	}
	slot := utcSlotOfDay(ts)

	reg := regionFromRawLocatorCached(recvLoc)
	if reg == region.Unknown {
		reg = regionFromRawLocatorCached(otherLoc)
		if reg == region.Unknown {
			return
		}
	}

	// Lookup key built in a stack buffer; cloned on insert below.
	var kb [96]byte
	buf := appendPropBaselineKey(kb[:0], band, prof.PublicName, slot, string(reg))
	key := stackString(buf)

	e.mu.Lock()
	if e.firstEventAt == 0 || ts < e.firstEventAt {
		e.firstEventAt = ts
	}
	if ts > e.lastEventAt {
		e.lastEventAt = ts
	}

	b := e.buckets[key]
	if b == nil {
		b = &propBaselineBucket{
			Band: band, Source: prof.PublicName, SlotOfDay: slot,
			Region: string(reg), DayCounts: make(map[int64]int64),
		}
		e.buckets[strings.Clone(key)] = b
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

	if e.store != nil {
		e.pending[propBaselineKey{
			Band: band, Source: prof.PublicName,
			SlotOfDay: slot, Region: string(reg), DayIndex: dayIndex,
		}]++
		e.pendingCount++
	}
	e.mu.Unlock()
}

// pruneOldDaysLocked deletes the DayCounts entries older than the stats
// window (propBaselineDefaultDaysBack days plus one of slack) and the buckets
// left without any day. Without it the maps gain an entry per bucket per day
// for the life of the process and of the snapshot file. No-op when today was
// already pruned. Caller must hold e.mu for writing.
func (e *propBaselineEngine) pruneOldDaysLocked(today int64) {
	if today <= e.prunedDay {
		return
	}
	e.prunedDay = today
	minDay := today - propBaselineDefaultDaysBack
	for k, b := range e.buckets {
		if b == nil {
			continue
		}
		if pruneDayCounts(b.DayCounts, minDay) == 0 {
			delete(e.buckets, k)
		}
	}
}

// pruneDayCounts deletes the day indexes below minDay and returns how many
// entries are left.
func pruneDayCounts(days map[int64]int64, minDay int64) int {
	for d := range days {
		if d < minDay {
			delete(days, d)
		}
	}
	return len(days)
}

// Load reads the JSONL fallback snapshot. Version-2 files load directly;
// a legacy version-1 WSPR snapshot (wspr_climatology.json) is imported from
// legacyPath by tagging every bucket with Source "wspr". No-op if paths are
// empty or files don't exist.
func (e *propBaselineEngine) Load() error {
	if e == nil {
		return nil
	}
	loaded := false
	if e.path != "" {
		raw, err := os.ReadFile(e.path)
		if err == nil {
			var snap propBaselineSnapshot
			if err := json.Unmarshal(raw, &snap); err != nil {
				return err
			}
			e.mu.Lock()
			e.buckets = make(map[string]*propBaselineBucket, len(snap.Buckets))
			for k, v := range snap.Buckets {
				if v == nil {
					continue
				}
				cp := *v
				if cp.Source == "" {
					cp.Source = "wspr" // pre-versioning safety net
				}
				e.buckets[k] = &cp
			}
			e.firstEventAt = snap.FirstEventAt
			e.lastEventAt = snap.LastEventAt
			e.mu.Unlock()
			loaded = true
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	if !loaded && e.legacyPath != "" {
		raw, err := os.ReadFile(e.legacyPath)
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
		e.buckets = make(map[string]*propBaselineBucket, len(snap.Buckets))
		for k, v := range snap.Buckets {
			if v == nil {
				continue
			}
			e.buckets[propBaselineBucketKey(v.Band, "wspr", v.SlotOfDay, v.Region)] = &propBaselineBucket{
				Band: v.Band, Source: "wspr", SlotOfDay: v.SlotOfDay,
				Region: v.Region, Count: v.Count, SampleDays: v.SampleDays,
				DayCounts: v.DayCounts,
			}
			_ = k
		}
		e.firstEventAt = snap.FirstEventAt
		e.lastEventAt = snap.LastEventAt
		e.mu.Unlock()
	}
	return nil
}

// Save writes the in-memory buckets to the JSONL fallback file atomically.
func (e *propBaselineEngine) Save() error {
	if e == nil || e.path == "" {
		return nil
	}
	e.mu.RLock()
	snap := propBaselineSnapshot{
		Version:      propBaselineVersion,
		SavedAt:      time.Now().Unix(),
		FirstEventAt: e.firstEventAt,
		LastEventAt:  e.lastEventAt,
		Buckets:      make(map[string]*propBaselineBucket, len(e.buckets)),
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
func (e *propBaselineEngine) Stats(now int64) (bucketCount int, historyMinutes int) {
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

// FlushPendingPropBaseline batches the pending counts into the Postgres
// prop_region_baseline_daily table.
func (s *dxPostgresStore) FlushPendingPropBaseline(ctx context.Context, pending map[propBaselineKey]int64) error {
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
			INSERT INTO prop_region_baseline_daily (band, source, slot_of_day, region, day_index, spot_count)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (band, source, slot_of_day, region, day_index)
			DO UPDATE SET spot_count = prop_region_baseline_daily.spot_count + EXCLUDED.spot_count
		`, k.Band, k.Source, k.SlotOfDay, k.Region, k.DayIndex, v)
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

// FlushPending drains the pending queue to Postgres. Returns flushed keys.
func (e *propBaselineEngine) FlushPending(ctx context.Context) (int, error) {
	if e == nil {
		return 0, nil
	}
	e.mu.Lock()
	st := e.store
	pending := e.pending
	count := e.pendingCount
	e.pending = make(map[propBaselineKey]int64, 4096)
	e.pendingCount = 0
	e.mu.Unlock()

	if st == nil || len(pending) == 0 {
		return 0, nil
	}
	err := st.FlushPendingPropBaseline(ctx, pending)
	if err != nil {
		// Re-enqueue on failure, capped to prevent OOM during a long outage.
		e.mu.Lock()
		for k, v := range pending {
			e.pending[k] += v
		}
		e.pendingCount += count
		if e.pendingCount > propBaselineMaxPending {
			e.pending, e.pendingCount = capPendingPropBaseline(e.pending, propBaselineMaxPending)
		}
		e.mu.Unlock()
		return 0, err
	}
	return len(pending), nil
}

// ensurePropRegionBaseline creates the prop_region_baseline_daily table and
// seeds it from the WSPR climatology table (idempotent): everything the first
// time, later only the newest days, because both tables are kept for good.
// The day_index-leading index mirrors idx_wspr_region_baseline_daily_day_index —
// both the stats reader (WHERE day_index BETWEEN …) and the prune
// (WHERE day_index < cutoff) need it; the PK's suffix position is unusable.
func (s *dxPostgresStore) ensurePropRegionBaseline(ctx context.Context) error {
	if s == nil {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS prop_region_baseline_daily (
			band TEXT NOT NULL,
			source TEXT NOT NULL,
			slot_of_day INTEGER NOT NULL,
			region TEXT NOT NULL,
			day_index BIGINT NOT NULL,
			spot_count BIGINT NOT NULL,
			PRIMARY KEY (band, source, slot_of_day, region, day_index)
		);
		CREATE INDEX IF NOT EXISTS idx_prop_region_baseline_daily_day_index
			ON prop_region_baseline_daily (day_index);
		INSERT INTO prop_region_baseline_daily (band, source, slot_of_day, region, day_index, spot_count)
		SELECT band, 'wspr', slot_of_day, region, day_index, spot_count
		FROM wspr_region_baseline_daily
		WHERE day_index >= COALESCE((SELECT max(day_index) - 2 FROM prop_region_baseline_daily WHERE source = 'wspr'), 0)
		ON CONFLICT DO NOTHING;
	`)
	return err
}

// PropRegionCalendarStats returns per (band, source, region, slot) statistics
// across the last daysBack day_indexes. sources filters by public profile
// name; nil/empty means all sources.
func (s *dxPostgresStore) PropRegionCalendarStats(ctx context.Context, sources []string, daysBack int, now int64) ([]propRegionCalendarStatRow, error) {
	if s == nil {
		return nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if daysBack <= 0 {
		daysBack = propBaselineDefaultDaysBack
	}
	if now <= 0 {
		now = time.Now().Unix()
	}
	today := utcDayIndex(now)
	dayStart := today - int64(daysBack-1)

	// One row per (band, source, slot_of_day, region, day_index) is the primary
	// key, so a per-day SUM would be a no-op: aggregate the table directly. The
	// CTE that used to do it spilled ~16 MB to temp files at the default
	// work_mem and took ~700 ms warm (2.3 s cold); this takes ~210 ms with
	// identical results.
	rows, err := s.pool.Query(ctx, `
		-- Mean/stddev are over completed days only (today's slot may be
		-- partial) and zero-filled: a day without a row is a day with 0 spots,
		-- not a missing sample. first_day bounds the zero-fill to the days the
		-- source has been ingesting (window over the grouped rows: cheap).
		SELECT band, source, region, slot_of_day,
		       COALESCE(SUM(spot_count) FILTER (WHERE day_index < $3), 0)::double precision AS hist_sum,
		       COALESCE(SUM(spot_count::double precision * spot_count) FILTER (WHERE day_index < $3), 0)::double precision AS hist_sq,
		       (MIN(MIN(day_index)) OVER (PARTITION BY source))::bigint AS first_day,
		       COALESCE(SUM(spot_count) FILTER (WHERE day_index = $3), 0)::bigint AS today
		FROM prop_region_baseline_daily
		WHERE day_index BETWEEN $1 AND $2
		  AND region <> ''
		  AND region <> '??'
		  AND ($4::text[] IS NULL OR source = ANY($4))
		GROUP BY band, source, region, slot_of_day
	`, dayStart, today, today, sources)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]propRegionCalendarStatRow, 0, 8192)
	for rows.Next() {
		var r propRegionCalendarStatRow
		var histSum, histSq float64
		var firstDay int64
		if err := rows.Scan(&r.Band, &r.Source, &r.Region, &r.SlotOfDay, &histSum, &histSq, &firstDay, &r.Today); err != nil {
			return nil, err
		}
		r.SampleDays = completedReferenceDays(firstDay, dayStart, today)
		r.Mean, r.StdDev = zeroFilledDayStats(histSum, histSq, r.SampleDays)
		out = append(out, r)
	}
	return out, rows.Err()
}

// RegionCalendarStats returns the unified climatology stats, cached for
// statsCacheTTL seconds. Falls back to in-memory buckets when Postgres is
// absent or errors. Single-flight + negative cache, mirroring the WSPR engine.
func (e *propBaselineEngine) RegionCalendarStats(ctx context.Context, daysBack int, now int64) []propRegionCalendarStatRow {
	if e == nil {
		return nil
	}
	if daysBack <= 0 {
		daysBack = propBaselineDefaultDaysBack
	}
	if now <= 0 {
		now = time.Now().Unix()
	}

	e.mu.RLock()
	cacheAge := now - e.statsCacheAt
	cached := e.statsCache
	ttl := e.statsCacheTTL
	errAt := e.statsCacheErrAt
	e.mu.RUnlock()
	if ttl > 0 && cacheAge >= 0 && cacheAge < ttl && cached != nil {
		return cached
	}
	if errAge := now - errAt; cached == nil && errAt != 0 && errAge >= 0 && errAge < propIntelRegionBaselineNegCacheTTL {
		return nil
	}

	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()

	// Stale copy and a Postgres store: serve the copy and refresh in the
	// background. The refresh query takes hundreds of milliseconds, and it used
	// to run inside the request that found the cache expired.
	if st != nil && cached != nil {
		e.refreshStatsAsync(st, daysBack, now)
		return cached
	}

	if st != nil {
		// Cold load. The query runs outside e.mu: Observe takes that lock under
		// the hub write lock, so holding it across a Postgres round trip
		// stalled ingest and every history reader for the query's duration.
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
			logDebug("prop baseline stats query failed: %v", err)
			e.statsCacheErrAt = now
			if e.statsCache != nil {
				return e.statsCache
			}
			// statsCacheErrAt stays set: it is the back-off.
			e.statsCache = e.statsFromMemoryLocked(now, daysBack)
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
	rows := e.statsFromMemoryLocked(now, daysBack)
	e.statsCache = rows
	e.statsCacheAt = now
	e.statsCacheErrAt = 0
	return rows
}

// refreshStatsAsync reloads the climatology from Postgres in the background
// (one refresh at a time, none within the failure back-off) and swaps it in.
func (e *propBaselineEngine) refreshStatsAsync(st *dxPostgresStore, daysBack int, now int64) {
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
			logDebug("prop baseline stats refresh failed (keeping the previous copy): %v", err)
			e.statsCacheErrAt = now
			return
		}
		e.statsCache = rows
		e.statsCacheAt = now
		e.statsCacheErrAt = 0
	}()
}

func (e *propBaselineEngine) fetchStats(ctx context.Context, st *dxPostgresStore, daysBack int, now int64) ([]propRegionCalendarStatRow, error) {
	if e.queryStats != nil {
		return e.queryStats(ctx, st, daysBack, now)
	}
	return st.PropRegionCalendarStats(ctx, nil, daysBack, now)
}

// WarmStats loads the climatology once in the background at startup, so the
// first request after a restart does not pay the cold query.
func (e *propBaselineEngine) WarmStats() {
	if e == nil {
		return
	}
	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()
	if st == nil {
		return
	}
	go e.RegionCalendarStats(context.Background(), propIntelRegionBaselineDaysBack, time.Now().Unix())
}

// completedReferenceDays is how many completed UTC days a climatology row
// covers: from the later of the window start and the source's first ingested
// day, up to yesterday. Today is excluded (its slot may still be filling).
func completedReferenceDays(firstDay, dayStart, today int64) int {
	from := dayStart
	if firstDay > from {
		from = firstDay
	}
	n := today - from
	if n < 0 {
		return 0
	}
	return int(n)
}

// zeroFilledDayStats is the mean and sample stddev of n daily counts whose
// sum and sum of squares are given, days without a row counting as 0.
func zeroFilledDayStats(sum, sumSq float64, n int) (mean, stddev float64) {
	if n <= 0 {
		return 0, 0
	}
	fn := float64(n)
	mean = sum / fn
	if n >= 2 {
		v := (sumSq - fn*mean*mean) / (fn - 1)
		if v > 0 {
			stddev = math.Sqrt(v)
		}
	}
	return mean, stddev
}

// statsFromMemoryLocked computes climatology stats from in-memory buckets,
// with the same semantics as PropRegionCalendarStats: the last daysBack days,
// completed days only, zero-filled from each source's first observed day.
// Caller must hold e.mu.
func (e *propBaselineEngine) statsFromMemoryLocked(now int64, daysBack int) []propRegionCalendarStatRow {
	if len(e.buckets) == 0 {
		return nil
	}
	if daysBack <= 0 {
		daysBack = propBaselineDefaultDaysBack
	}
	today := utcDayIndex(now)
	dayStart := today - int64(daysBack-1)
	firstDay := map[string]int64{}
	for _, b := range e.buckets {
		if b == nil {
			continue
		}
		for d := range b.DayCounts {
			if d < dayStart || d > today {
				continue
			}
			if f, ok := firstDay[b.Source]; !ok || d < f {
				firstDay[b.Source] = d
			}
		}
	}
	out := make([]propRegionCalendarStatRow, 0, len(e.buckets))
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
		n := completedReferenceDays(firstDay[b.Source], dayStart, today)
		meanVal, stddev := zeroFilledDayStats(sum, sumSq, n)
		out = append(out, propRegionCalendarStatRow{
			Band: b.Band, Source: b.Source, Region: b.Region, SlotOfDay: b.SlotOfDay,
			Mean: meanVal, StdDev: stddev, Today: todayCount, SampleDays: n,
		})
	}
	return out
}

// capPendingPropBaseline drops the oldest day-index entries until the pending
// map fits within maxKeys (data loss preferred over OOM).
func capPendingPropBaseline(pending map[propBaselineKey]int64, maxKeys int) (map[propBaselineKey]int64, int) {
	if len(pending) <= maxKeys {
		return pending, len(pending)
	}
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
	out := make(map[propBaselineKey]int64, maxKeys)
	for k, v := range pending {
		if k.DayIndex < cutoff {
			continue
		}
		out[k] = v
	}
	return out, len(out)
}

// FlushPendingAsync periodically flushes the pending queue to Postgres.
func (e *propBaselineEngine) FlushPendingAsync(interval time.Duration, stop <-chan struct{}) {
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
				logDebug("prop baseline flush failed: %v", err)
			} else if n > 0 {
				logDebug("prop baseline flushed %d region keys", n)
			}
		}
	}
}

// SaveLoop periodically saves the in-memory buckets to the JSONL fallback.
func (e *propBaselineEngine) SaveLoop(interval time.Duration, stop <-chan struct{}) {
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
				logDebug("prop baseline JSONL save failed: %v", err)
			}
		}
	}
}
