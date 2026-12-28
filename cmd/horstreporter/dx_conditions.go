package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"unsafe"

	"horstreporter/internal/cty"
	"horstreporter/internal/maidenhead"
	"horstreporter/internal/region"
)

const (
	defaultDxWindowMinutes       = 20
	defaultDxCwViableMinDb       = -15
	maxDxWindowMinutes           = 180
	defaultDxBaselineMaxEvents   = 1000000
	dxSparklineBins              = 12 // # of time bins in the per-band activity series / Sparkline
	dxLongHaulThresholdKm        = 3000.0
	dxDedupWindowSeconds         = 30
	dxMinBaselineQuantileSupport = 200
)

var dxBaselineMaxEvents = defaultDxBaselineMaxEvents

// snapshotHubHistoryWindow returns a read-only view of the hub.history slice
// covering [now-minutes*60, now] together with a release func (a no-op kept
// so callers keep their defer). The view is zero-copy (Hub.windowFromLocked):
// the old per-request copy of a ~50MB window, even pooled, made API memory
// scale with concurrency and held hub.RLock long enough to starve the ingest
// append path. Callers must treat the slice as read-only; engines read it but
// never retain it.
func snapshotHubHistoryWindow(now int64, minutes int) ([]MQTTMessage, func()) {
	hub.RLock()
	idx := historyWindowStartLocked(now - int64(minutes)*60)
	hist := hub.windowFromLocked(idx)
	hub.RUnlock()
	return hist, func() {}
}

// historyWindowOrderSlackSeconds is how far out of order reception times
// arrive in hub.history. History is in arrival order, but T is the reporter's
// reception time and reporters upload in batches minutes later, so near the
// cutoff the T >= cutoff predicate is not monotone and a plain binary search
// lands inside the mixed stretch, dropping in-window reports that arrived
// before an older one.
const historyWindowOrderSlackSeconds = 300

// historyWindowStartLocked is the first history index a window starting at
// cutoff must include: the binary search runs on cutoff minus the ordering
// slack, so the view may start with a few messages older than cutoff. Every
// reader filters on T itself (liveStart <= T <= now). Caller holds hub's lock.
func historyWindowStartLocked(cutoff int64) int {
	lo := cutoff - historyWindowOrderSlackSeconds
	return sort.Search(len(hub.history), func(i int) bool {
		return hub.history[i].T >= lo
	})
}

// snapshotHubHistoryWindowSeq is snapshotHubHistoryWindow plus the sequence
// numbers the per-area index keys on.
func snapshotHubHistoryWindowSeq(now int64, minutes int) historyWindow {
	hub.RLock()
	idx := historyWindowStartLocked(now - int64(minutes)*60)
	win := historyWindow{
		msgs:     hub.windowFromLocked(idx),
		firstSeq: hub.baseSeq + uint64(idx) + 1,
		hubFirst: hub.baseSeq + 1,
	}
	hub.RUnlock()
	return win
}

// SlotsOfDay is the number of 30-minute slots in one UTC day: 48.
// Buckets are aggregated across the week into this 24h × 30min grid;
// day-of-week is intentionally collapsed because propagation patterns
// repeat daily, not weekly.
const SlotsOfDay = 48

type baselineBucket struct {
	Band         string `json:"band"`
	SlotOfDay    int    `json:"slot_of_day"`
	DistanceTier int    `json:"distance_tier"`
	SnrTier      int    `json:"snr_tier"`
	Count        int64  `json:"count"`
}

// UnmarshalJSON accepts both the v4 "slot_of_day" field and the legacy v3
// "hour_of_week" field, collapsing the latter to a 30-min slot index via
// slot = (hour_of_week % 24) * 2 (loses any within-hour or weekday detail
// the legacy scheme never actually carried). The v5 `source4` field is
// silently ignored — v6 drops the dimension entirely and the load path
// re-aggregates legacy keys via remapBucketsForLoad.
func (b *baselineBucket) UnmarshalJSON(data []byte) error {
	type alias baselineBucket
	aux := &struct {
		HourOfWeek *int    `json:"hour_of_week,omitempty"`
		SlotOfDay  *int    `json:"slot_of_day,omitempty"`
		Source4    *string `json:"source4,omitempty"` // accepted for legacy, ignored
		*alias
	}{alias: (*alias)(b)}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	switch {
	case aux.SlotOfDay != nil:
		b.SlotOfDay = *aux.SlotOfDay
	case aux.HourOfWeek != nil:
		b.SlotOfDay = (*aux.HourOfWeek % 24) * 2
	}
	return nil
}

type dxObservedEvent struct {
	T  int64  `json:"t"`
	B  string `json:"b"`
	SC string `json:"sc"`
	RC string `json:"rc"`
	SL string `json:"sl"`
	RL string `json:"rl"`
	RP int    `json:"rp"`
}

type baselineSnapshot struct {
	Version        int                        `json:"version"`
	SavedAt        int64                      `json:"saved_at"`
	FirstEventAt   int64                      `json:"first_event_at,omitempty"`
	LastEventAt    int64                      `json:"last_event_at,omitempty"`
	Buckets        map[string]*baselineBucket `json:"buckets"`
	ClusterBuckets map[string]*baselineBucket `json:"cluster_buckets,omitempty"`
	Events         []dxObservedEvent          `json:"events,omitempty"`
}

type DxBaselineEngine struct {
	mu             sync.RWMutex
	path           string
	store          *dxPostgresStore
	buckets        map[string]*baselineBucket
	clusterBuckets map[string]*baselineBucket
	firstEventAt   int64
	lastEventAt    int64
	eventsStart    int
	events         []dxObservedEvent

	// ctyResolver provides DXCC entity centroids (lat/lon) as a last-resort
	// cluster derivation for a callsign QTH.
	ctyResolver *cty.Resolver
	// almanacAreas caches Almanac QTH → area resolutions (lazily created by
	// resolveAlmanacArea, guarded by mu for the pointer only).
	almanacAreas *almanacAreaCache
}

type dxBandCondition struct {
	Band string `json:"band"`
	// AreaWidened: this band only has a full sample because the live area was
	// widened (its base block held fewer than liveAreaFullSampleLinks links).
	AreaWidened bool    `json:"area_widened,omitempty"`
	Score       float64 `json:"score"`
	Confidence  float64 `json:"confidence"`
	Status      string  `json:"status"`
	Condition   string  `json:"condition"`
	Mode        string  `json:"mode"`
	// SSBViableShare / CWViableShare: share of the band's reports at or above
	// dxSSBViableMinDb / dxCWViableMinDb, the inputs of Mode.
	SSBViableShare            float64        `json:"ssb_viable_share"`
	CWViableShare             float64        `json:"cw_viable_share"`
	Recommendation            string         `json:"recommendation"`
	CurrentLinks              int            `json:"current_links"`
	UniqueLinks               int            `json:"unique_links"`
	RepeatRatio               float64        `json:"repeat_ratio"`
	SpotsPerMinute            float64        `json:"spots_per_minute"`
	UniqueTxStations          int            `json:"unique_tx_stations"`
	UniqueRxStations          int            `json:"unique_rx_stations"`
	UniqueRemoteGrids         int            `json:"unique_remote_grids"`
	AvgDistanceKm             float64        `json:"avg_distance_km"`
	MaxDistanceKm             float64        `json:"max_distance_km"`
	MedianDistanceKm          float64        `json:"median_distance_km"`
	P90DistanceKm             float64        `json:"p90_distance_km"`
	LongHaulRatio             float64        `json:"long_haul_ratio"`
	DxRatio                   float64        `json:"dx_ratio"`
	AvgSnr                    float64        `json:"avg_snr"`
	PeakSnr                   int            `json:"peak_snr"`
	MedianSnr                 float64        `json:"median_snr"`
	P90Snr                    float64        `json:"p90_snr"`
	BaselineActivity          float64        `json:"baseline_activity"`
	ClusterBaselineUsed       bool           `json:"cluster_baseline_used"`
	BaselineActivityBySlot    []float64      `json:"baseline_activity_by_slot,omitempty"`
	BaselineSlotUsedByCluster []bool         `json:"baseline_slot_used_by_cluster,omitempty"`
	DominantDirection         string         `json:"dominant_direction"`
	AzimuthSectors            map[string]int `json:"azimuth_sectors,omitempty"`
	RegionCounts              map[string]int `json:"region_counts,omitempty"`
	Trend                     string         `json:"trend"`
	TrendDelta                float64        `json:"trend_delta"`
	Sparkline                 []float64      `json:"sparkline"`
	// ActivityByBin is the raw spots/min per time bin over the selected window
	// (length 12, i=0 oldest), backed by Postgres dx_raw_spots via recentEvents
	// when a store is configured. The Band Stats "Reports over time" chart uses
	// this for its bars so they cover the full window (incl. 120 min) instead
	// of the ≤60-min in-memory live stream. Absent on backends/depots that
	// can't supply it; the frontend falls back to live-spot counts.
	ActivityByBin []float64 `json:"activity_by_bin,omitempty"`
	// Band-vs-its-own-normal assessment (the Band Stats card label). Computed
	// like-for-like against the grid-cluster baseline: the live side counts
	// spots with an end in the operator's cluster exactly as the baseline
	// write path does (per end, all SNR, conditions modes, no dedup), over the
	// live-history span, against the time-weighted per-slot cluster baseline
	// for that same span. See activityLevel* for the classification.
	ActivityRatio    float64 `json:"activity_ratio"`
	ActivityLevel    string  `json:"activity_level"`
	RegionalSpots    int     `json:"regional_spots"`
	RegionalExpected float64 `json:"regional_expected"`
	// BaselineLocalScale converts the (regional) baseline_activity_by_slot
	// series into the units of activity_by_bin (your squares, ≥ cw_min_db, all
	// sources): the band's local/regional report ratio over the same live
	// span. The chart multiplies the baseline line by it, so bars-vs-line over
	// the recent window shows the same ratio the label reports. 0 = unknown.
	BaselineLocalScale float64 `json:"baseline_local_scale"`
	// Reach: live p90 path length vs the cluster baseline's p90 for the
	// current slot, both on the same distance-tier interpolation and the same
	// SNR floor. ReachLevel is "longer" | "typical" | "shorter", or "" when
	// either side lacks support.
	BaselineP90DistanceKm float64 `json:"baseline_p90_distance_km,omitempty"`
	ReachRatio            float64 `json:"reach_ratio,omitempty"`
	ReachLevel            string  `json:"reach_level,omitempty"`
	// baselineRate is BaselineActivity before round2: at the sub-0.1/min
	// rates the hot-bands surprise gate works with, rounding shifts the
	// Poisson expectation by up to ~50%. Not serialized.
	baselineRate float64
}

// Band-vs-normal classification. Thresholds are symmetric in log space
// (×1.5 up, ÷1.5 ≈ 0.67 down). The sample guard uses max(observed, expected): a band
// expected to carry 100 regional spots that shows 5 is significantly below
// normal even though 5 is a small count, while 3 observed vs 2 expected says
// nothing.
const (
	activityLevelAbove      = "above"
	activityLevelNormal     = "normal"
	activityLevelBelow      = "below"
	activityLevelLowSample  = "low_sample"
	activityLevelNoBaseline = "no_baseline"

	activityLevelUpRatio    = 1.5
	activityLevelDownRatio  = 0.67
	activityLevelMinSample  = 20.0
	activityLevelMinSupport = 100.0 // raw baseline counts behind the compared slots
	reachLevelRatio         = 1.3
	reachMinLiveSpots       = 20
	reachMinBaselineSupport = 100
)

type dxConditionsResponse struct {
	QTH              string `json:"qth"`
	Surroundings     bool   `json:"surroundings"`
	WindowMinutes    int    `json:"window_minutes"`
	CwMinDb          int    `json:"cw_min_db"`
	CurrentSlotOfDay int    `json:"current_slot_of_day"`
	GeneratedAt      int64  `json:"generated_at"`
	// FeedLagSeconds is how far the window was moved back from the wall clock
	// because the PSKReporter feed runs late (feed_lag.go); 0 while it is on
	// time.
	FeedLagSeconds int64 `json:"feed_lag_seconds"`
	// PSKRFeedLagSeconds is the measured feed lag (0 while on time); larger
	// than FeedLagSeconds when the window was too long to move back that far.
	PSKRFeedLagSeconds int64  `json:"pskr_feed_lag_seconds"`
	OperatorCluster    string `json:"qth_cluster,omitempty"`
	// Area is the live area the report is scoped to; present only when the
	// request asked for one (rings=auto or rings=N).
	Area             *liveArea `json:"area,omitempty"`
	BaselineBuckets  int       `json:"baseline_buckets"`
	BaselineEventCnt int       `json:"baseline_event_count"`
	BaselineHistoryM int       `json:"baseline_history_minutes"`
	// ClusterBaselineHistoryM is the span the cluster baseline actually covers
	// (BaselineHistoryM × cluster coverage) — the divisor for cluster-sourced
	// rates. Differs from BaselineHistoryM when the cluster table was rebuilt.
	ClusterBaselineHistoryM int               `json:"cluster_baseline_history_minutes"`
	OverallScore            float64           `json:"overall_score"`
	Confidence              float64           `json:"confidence"`
	Status                  string            `json:"status"`
	Condition               string            `json:"condition"`
	BestBands               []string          `json:"best_bands"`
	RecommendedBands        []string          `json:"recommended_bands"`
	WorstBands              []string          `json:"worst_bands"`
	AvoidBands              []string          `json:"avoid_bands"`
	Trend                   string            `json:"trend"`
	TrendDelta              float64           `json:"trend_delta"`
	Bands                   []dxBandCondition `json:"bands"`
	// StationBands compares the reports per station with their usual value, one
	// entry per in-scope band, also for a band without a live report. The
	// handler adds it (station_reading.go); absent while the switch is off.
	StationBands []stationBand `json:"station_bands,omitempty"`
	// liveSpanMin is the live span (minutes) every band's SpotsPerMinute was
	// divided by. Not serialized; hot_bands reads it so its Poisson
	// expectation covers the same minutes as CurrentLinks.
	liveSpanMin float64
}

type bandAccumulator struct {
	total         int
	uniqueLinks   keySet
	uniqueTx      keySet
	uniqueRx      keySet
	uniqueRemote  *squareSet
	totalDistance float64
	distancesKm   []float64
	longHaulCount int
	sumSnr        int
	snrs          []int
	peakSnr       int
	ssbCount      int
	cwCount       int
	directionBins map[string]int
	regionBins    map[string]int
}

type matchedBandEvent struct {
	band         string
	remote4      string
	qualityKey   string
	dedupKey     string
	snr          int
	distanceKm   float64
	direction    string
	tx           string
	rx           string
	timestampSec int64
}

func newDxBaselineEngine(path string) *DxBaselineEngine {
	initialCap := dxBaselineMaxEvents
	if initialCap < 0 {
		initialCap = 0
	}
	if initialCap > 4096 {
		initialCap = 4096
	}
	return &DxBaselineEngine{
		path:           strings.TrimSpace(path),
		buckets:        make(map[string]*baselineBucket),
		clusterBuckets: make(map[string]*baselineBucket),
		events:         make([]dxObservedEvent, 0, initialCap),
	}
}

// SetCtyResolver wires the DXCC-entity (cty.dat) resolver used by the regional
// baseline to derive the operator's region for callsign targets. Locator
// targets derive their region directly; callsign targets fall back to the
// DXCC entity centroid.
func (e *DxBaselineEngine) SetCtyResolver(ctyRes *cty.Resolver) {
	if e == nil || ctyRes == nil {
		return
	}
	e.mu.Lock()
	e.ctyResolver = ctyRes
	e.mu.Unlock()
}

func (e *DxBaselineEngine) EnablePostgres(dsn string) error {
	st, err := newDxPostgresStore(context.Background(), dsn)
	if err != nil {
		return err
	}
	if err := st.ensureDxPulseRegionBaseline(context.Background()); err != nil {
		st.Close()
		return err
	}
	// Backfill the grid-cluster baseline (dx_baseline_cluster) from dx_raw_spots
	// so the two-tier fallback (cluster → global) has data immediately after the
	// table is created, rather than accumulating over the first day.
	// No-op once the table has rows; async so it doesn't delay the HTTP listener.
	go func() {
		if err := st.ensureDxBaselineCluster(context.Background()); err != nil {
			logInfo("DX regional baseline backfill failed: %v", err)
		}
		// Cluster coverage is only meaningful on the finished table.
		st.markClusterCoverageReady(time.Now().Unix())
	}()
	// Best-effort: record when baseline accumulation began so the per-minute
	// normaliser has a real span. Non-fatal if it can't be determined yet.
	if err := st.seedBaselineFirstObservedIfMissing(context.Background()); err != nil {
		logInfo("baseline first-observed seed skipped: %v", err)
	}
	e.mu.Lock()
	e.store = st
	e.mu.Unlock()
	return nil
}

// Store returns the Postgres store if configured, or nil. Used by the WSPR
// climatology engine to share the same store pool (for wspr_region_baseline_daily).
func (e *DxBaselineEngine) Store() *dxPostgresStore {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.store
}

// LoadSpotsBetweenFiltered returns the raw spots in [start,end] under the
// source filter as every raw-spot loader (rawSpotsExcludeRemovedSources). The startup backfill walks the
// window in chunks through this so peak memory stays at one chunk instead of
// the whole window.
func (e *DxBaselineEngine) LoadSpotsBetweenFiltered(start, end int64) ([]MQTTMessage, error) {
	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()
	if st == nil {
		return nil, nil
	}
	return st.loadSpotsBetweenWithSourceFilter(start, end)
}

// LoadSpotsRangeForTargets returns the raw spots in [start,end] matching the
// QTH tokens (locator prefix / exact callsign), with the token filter pushed
// down into Postgres (see loadSpotsRangeForTargets). Backs /api/history.
func (e *DxBaselineEngine) LoadSpotsRangeForTargets(start, end int64, tokens []string) ([]MQTTMessage, error) {
	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()
	if st == nil {
		return nil, nil
	}
	return st.loadSpotsRangeForTargets(start, end, tokens)
}

// HasSpotStore reports whether the engine has a Postgres store backing it —
// /api/history uses this to decide between the archive path and the
// hub.history fallback.
func (e *DxBaselineEngine) HasSpotStore() bool {
	if e == nil {
		return false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.store != nil
}

// CountSpotsBetweenFiltered returns the number of spots in the window under
// the same source filter as LoadSpotsBetweenFiltered, so the caller can
// allocate the destination slice exactly once.
func (e *DxBaselineEngine) CountSpotsBetweenFiltered(start, end int64) (int64, error) {
	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()
	if st == nil {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var n int64
	err := st.pool.QueryRow(ctx, `
		SELECT count(*) FROM dx_raw_spots
		WHERE spot_time BETWEEN $1 AND $2
		  AND `+rawSpotsExcludeRemovedSources+`
	`, start, end).Scan(&n)
	return n, err
}

// PruneRawSpotsOlderThan removes raw spots older than the given Unix
// timestamp from the persistent store. No-op if Postgres isn't configured.
func (e *DxBaselineEngine) PruneRawSpotsOlderThan(cutoff int64) (int64, error) {
	if e == nil {
		return 0, nil
	}
	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()
	if st == nil {
		return 0, nil
	}
	return st.pruneRawSpotsOlderThan(cutoff)
}

// PruneRegionBaselinesOlderThan removes the rows older than cutoffDayIndex from
// dx_region_baseline_daily and from the two station count tables. No-op if Postgres isn't configured. The reader
// (regionCalendarStats) only ever queries a ~30-day window, so older rows are
// dead weight that grows the table unbounded without this prune.
func (e *DxBaselineEngine) PruneRegionBaselinesOlderThan(cutoffDayIndex int64) (int64, error) {
	if e == nil {
		return 0, nil
	}
	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()
	if st == nil {
		return 0, nil
	}
	return st.pruneRegionBaselinesOlderThan(cutoffDayIndex)
}

func (e *DxBaselineEngine) Stats(now int64) (bucketCount, eventCount, historyMinutes int) {
	if e == nil {
		return 0, 0, 0
	}

	e.mu.RLock()
	st := e.store
	if st == nil {
		bucketCount = len(e.buckets) + len(e.clusterBuckets)
		events := e.snapshotEventsLocked()
		eventCount = len(events)
		historyMinutes = baselineHistoryMinutes(e.firstEventAt, e.lastEventAt, events, now)
		e.mu.RUnlock()
		return bucketCount, eventCount, historyMinutes
	}
	e.mu.RUnlock()

	bucketCount, eventCount, historyMinutes, err := st.baselineStats(now)
	if err != nil {
		return 0, 0, 0
	}
	return bucketCount, eventCount, historyMinutes
}

// dxBaselineObserveGate is Observe's spot gate: a known band and both
// locators present. Returns the normalized band. Shared with the Almanac SNR
// backfill so replayed raw rows pass exactly the live gates.
func dxBaselineObserveGate(m MQTTMessage) (string, bool) {
	band := normalizeBand(m.B)
	if band == "" {
		return "", false
	}
	if strings.TrimSpace(m.SL) == "" || strings.TrimSpace(m.RL) == "" {
		return "", false
	}
	return band, true
}

// dxRawOnlyGate admits the spots that fail dxBaselineObserveGate only because
// the sender locator is missing: a known band and a receiver locator. FT8
// messages with a nonstandard call (DL9ET/A, a compound call, a hashed call)
// carry no grid, so PSKReporter knows no sender locator for them. They go to
// dx_raw_spots (history, activity) but feed no baseline.
func dxRawOnlyGate(m MQTTMessage) (string, bool) {
	band := normalizeBand(m.B)
	if band == "" || strings.TrimSpace(m.SL) != "" || strings.TrimSpace(m.RL) == "" {
		return "", false
	}
	return band, true
}

func (e *DxBaselineEngine) Observe(m MQTTMessage) {
	band, ok := dxBaselineObserveGate(m)
	if !ok {
		if band, raw := dxRawOnlyGate(m); raw {
			e.mu.RLock()
			st := e.store
			e.mu.RUnlock()
			if st != nil {
				st.observeRawOnly(m, band)
			}
		} else if st := e.postgresStore(); st != nil {
			st.skipReport(m.T)
		}
		return
	}
	sl := strings.ToUpper(strings.TrimSpace(m.SL))
	rl := strings.ToUpper(strings.TrimSpace(m.RL))
	sc := strings.ToUpper(strings.TrimSpace(m.SC))
	rc := strings.ToUpper(strings.TrimSpace(m.RC))
	ts := m.T
	if ts <= 0 {
		ts = time.Now().Unix()
	}
	hour := utcSlotOfDay(ts)
	distTier := distanceTierForLocators(sl, rl)
	snrTier := snrTierFromDb(m.RP)

	// With a store, nothing reads the in-memory buckets, the event span or the
	// event ring (Stats and Evaluate use Postgres and hub.history), so the spot
	// goes straight to the store without the exclusive lock.
	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()
	if st != nil {
		_ = st.observe(m, band, hour, distTier, snrTier)
		return
	}

	e.mu.Lock()
	if ts > 0 {
		if e.firstEventAt == 0 || ts < e.firstEventAt {
			e.firstEventAt = ts
		}
		if ts > e.lastEventAt {
			e.lastEventAt = ts
		}
	}

	// Keys are built in a stack buffer for the map lookups; observeBucket
	// clones on insert, so the map never retains the stack-backed strings.
	var kb [96]byte
	buf := appendBaselineKey(kb[:0], band, hour, distTier, snrTier)
	e.observeBucket(e.buckets, stackString(buf), band, hour, distTier, snrTier)

	// Grid-cluster baseline: write a bucket keyed by the observer's grid
	// cluster anchor for both ends of the path. This is the middle tier
	// (cluster → global) that gives operators with thin qth history a baseline
	// scoped to their part of the world (6×6 grid squares, not the whole globe)
	// instead of the global average. Both ends' clusters are written (a spot
	// between cluster JN68 and cluster EM46 increments both) so either
	// operator's Evaluate benefits.
	if anchor, ok := maidenhead.ClusterAnchor(sl); ok {
		buf = append(append(kb[:0], anchor...), '|')
		buf = appendBaselineKey(buf, band, hour, distTier, snrTier)
		e.observeBucket(e.clusterBuckets, stackString(buf), band, hour, distTier, snrTier)
	}
	if anchor, ok := maidenhead.ClusterAnchor(rl); ok {
		buf = append(append(kb[:0], anchor...), '|')
		buf = appendBaselineKey(buf, band, hour, distTier, snrTier)
		e.observeBucket(e.clusterBuckets, stackString(buf), band, hour, distTier, snrTier)
	}

	maxEvents := dxBaselineMaxEvents
	if maxEvents < 0 {
		maxEvents = 0
	}
	if maxEvents < len(e.events) {
		if maxEvents == 0 {
			e.events = nil
			e.eventsStart = 0
		} else {
			ordered := e.snapshotEventsLocked()
			if len(ordered) > maxEvents {
				ordered = ordered[len(ordered)-maxEvents:]
			}
			rebuilt := make([]dxObservedEvent, len(ordered), maxEvents)
			copy(rebuilt, ordered)
			e.events = rebuilt
			e.eventsStart = 0
		}
	}

	if maxEvents > 0 {
		ev := dxObservedEvent{T: ts, B: band, SC: sc, RC: rc, SL: sl, RL: rl, RP: m.RP}
		if len(e.events) < maxEvents {
			e.events = append(e.events, ev)
		} else {
			e.events[e.eventsStart] = ev
			e.eventsStart++
			if e.eventsStart >= maxEvents {
				e.eventsStart = 0
			}
		}
	}
	e.mu.Unlock()
}

// PersistRawSpot queues an RBN / WSPR spot for dx_raw_spots (reporter m.SC as
// spotter, m.F as frequency) and reports whether a store took it. The row is
// written by the batched raw-spot flush, so the ingest loops never wait on
// Postgres.
func (e *DxBaselineEngine) PersistRawSpot(m MQTTMessage, sourceType string) bool {
	e.mu.RLock()
	st := e.store
	e.mu.RUnlock()
	if st == nil {
		return false
	}
	st.observeRawSource(m, normalizeBand(m.B), sourceType)
	return true
}

// observeBucket looks up a bucket by key and increments it. key may be a
// stack-backed lookup string (stackString); on insert it is cloned to a heap
// string so the map never retains the caller's buffer.
func (e *DxBaselineEngine) observeBucket(store map[string]*baselineBucket, key, band string, hour, distTier, snrTier int) {
	b := store[key]
	if b == nil {
		b = &baselineBucket{Band: band, SlotOfDay: hour, DistanceTier: distTier, SnrTier: snrTier}
		store[strings.Clone(key)] = b
	}
	b.Count++
}

func (e *DxBaselineEngine) Load() error {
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
	var snap baselineSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	// v8 snapshot: per-call and 11-region baseline tiers were removed; only
	// the global and grid-cluster buckets persist. Snapshots before v8 carry
	// target_buckets/regional_buckets which are discarded (the cluster tier
	// is rebuilt from dx_raw_spots on startup, so no data is lost).
	legacy := snap.Version < 8
	e.buckets = remapBucketsForLoad(snap.Buckets, legacy)
	if snap.ClusterBuckets != nil {
		e.clusterBuckets = remapBucketsForLoad(snap.ClusterBuckets, legacy)
	}

	e.firstEventAt = snap.FirstEventAt
	e.lastEventAt = snap.LastEventAt

	maxEvents := dxBaselineMaxEvents
	if maxEvents < 0 {
		maxEvents = 0
	}
	if maxEvents == 0 {
		e.events = nil
		e.eventsStart = 0
		if e.firstEventAt == 0 || e.lastEventAt == 0 {
			e.refreshEventSpanLocked()
		}
		return nil
	}
	if len(snap.Events) > maxEvents {
		snap.Events = snap.Events[len(snap.Events)-maxEvents:]
	}
	e.events = append(make([]dxObservedEvent, 0, maxEvents), snap.Events...)
	e.eventsStart = 0
	if e.firstEventAt == 0 || e.lastEventAt == 0 {
		e.refreshEventSpanLocked()
	}
	return nil
}

func (e *DxBaselineEngine) Save() error {
	if e == nil || e.path == "" {
		return nil
	}
	e.mu.RLock()
	snap := baselineSnapshot{
		Version:        8,
		SavedAt:        time.Now().Unix(),
		FirstEventAt:   e.firstEventAt,
		LastEventAt:    e.lastEventAt,
		Buckets:        cloneBuckets(e.buckets),
		ClusterBuckets: cloneBuckets(e.clusterBuckets),
		Events:         e.snapshotEventsLocked(),
	}
	e.mu.RUnlock()

	return writeJSONAtomic(e.path, snap)
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if dir == "" {
		dir = "."
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return nil
}

func cloneBuckets(src map[string]*baselineBucket) map[string]*baselineBucket {
	out := make(map[string]*baselineBucket, len(src))
	for k, v := range src {
		if v == nil {
			continue
		}
		cp := *v
		out[k] = &cp
	}
	return out
}

// remapBucketsForLoad rebuilds the in-memory bucket map from a freshly
// unmarshalled snapshot using the current key shape. When legacy is true
// (snapshot version < 6) the existing keys may embed a source4 segment
// and the bucket's Source4 field may be set — both are discarded; entries
// that collide on the new (band, slot, distTier, snrTier) tuple sum.
func remapBucketsForLoad(src map[string]*baselineBucket, legacy bool) map[string]*baselineBucket {
	out := make(map[string]*baselineBucket, len(src))
	for _, v := range src {
		if v == nil {
			continue
		}
		newKey := baselineKey(v.Band, v.SlotOfDay, v.DistanceTier, v.SnrTier)
		if existing, ok := out[newKey]; ok {
			existing.Count += v.Count
			continue
		}
		cp := *v
		out[newKey] = &cp
	}
	_ = legacy // both branches collapse to the same shape now
	return out
}

// deriveOperatorCluster determines the grid-cluster anchor locator for the
// operator's QTH, used to key the cluster baseline (the middle tier of the
// cluster → global fallback). Resolution order:
//  1. Locator QTH → maidenhead.ClusterAnchor directly.
//  2. Callsign QTH → DXCC entity centroid (cty.dat) →
//     centroidLatLng → maidenhead.ClusterAnchor.
//  3. All fail → "" (cluster tier skipped; falls back to global).
func (e *DxBaselineEngine) deriveOperatorCluster(qth string) string {
	if qth == "" {
		return ""
	}
	e.mu.RLock()
	ctyRes := e.ctyResolver
	e.mu.RUnlock()
	loc, _, ok := resolveQTHLocator(qth, ctyRes)
	if !ok {
		return ""
	}
	if anchor, ok := maidenhead.ClusterAnchor(loc); ok {
		return anchor
	}
	return ""
}

// qthLocationSource records how a QTH was turned into a locator: given
// directly or approximated by the DXCC entity centroid.
type qthLocationSource string

const (
	qthSourceLocator qthLocationSource = "locator"
	qthSourceDXCC    qthLocationSource = "dxcc"
)

// resolveQTHLocator is the shared QTH → locator resolution used by the
// cluster baseline (deriveOperatorCluster) and the Almanac area resolver.
// Resolution order:
//  1. qth is a locator (maidenhead.IsLocator) → returned unchanged, source=locator.
//  2. cty.dat entity with a non-zero centroid → its 4-char square, source=dxcc.
//  3. otherwise ok=false.
//
// No normalization is applied here; callers own that. ctyRes may be nil.
func resolveQTHLocator(qth string, ctyRes *cty.Resolver) (loc string, source qthLocationSource, ok bool) {
	if qth == "" {
		return "", "", false
	}
	if maidenhead.IsLocator(qth) {
		return qth, qthSourceLocator, true
	}
	if ctyRes != nil {
		if ent, _, ok := ctyRes.Resolve(qth); ok && ent.Lat != 0 && ent.Lon != 0 {
			if l := maidenhead.FromLatLng(ent.Lat, ent.Lon, 4); maidenhead.IsLocator(l) {
				return l, qthSourceDXCC, true
			}
		}
	}
	return "", "", false
}

func (e *DxBaselineEngine) Evaluate(qth string, surroundings bool, minutes int, cwMinDb int, history []MQTTMessage, now int64) dxConditionsResponse {
	return e.EvaluateArea(qth, surroundings, minutes, cwMinDb, history, now, nil)
}

// EvaluateArea is Evaluate scoped to a live area (nil: the own square, or the
// 3×3 block with surroundings). An area of radius ≤ 1 is exactly that legacy
// block, so it takes the unchanged path and only labels the response. Radius
// ≥ 2 matches by grid-square distance (O(1) per spot instead of 25–49 prefix
// tests) and bins the activity series from the live history instead of a
// Postgres query with an arm per square.
func (e *DxBaselineEngine) EvaluateArea(qth string, surroundings bool, minutes int, cwMinDb int, history []MQTTMessage, now int64, area *liveArea) dxConditionsResponse {
	return e.EvaluateAreaWindow(qth, surroundings, minutes, cwMinDb, historyWindow{msgs: history}, now, area)
}

// EvaluateAreaWindow is EvaluateArea over a history window that carries
// sequence numbers, which lets it scan only the messages that can matter to
// this area (area_index.go) instead of the whole window.
func (e *DxBaselineEngine) EvaluateAreaWindow(qth string, surroundings bool, minutes int, cwMinDb int, win historyWindow, now int64, area *liveArea) dxConditionsResponse {
	return e.evaluateAreaWindow(qth, surroundings, minutes, cwMinDb, win, now, area, false)
}

// evaluateAreaWindow is EvaluateAreaWindow with an opt-in lite mode for
// hot_bands, which classifies bands from the scores, rates, distances and
// series and discards the per-band diagnostics (unique links / stations /
// grids, azimuth sectors, dominant direction, region counts). Lite skips
// building those, which is most of the per-message cost of a dense area; every
// field hot_bands reads is computed exactly as in the full mode.
func (e *DxBaselineEngine) evaluateAreaWindow(qth string, surroundings bool, minutes int, cwMinDb int, win historyWindow, now int64, area *liveArea, lite bool) dxConditionsResponse {
	history := win.msgs
	qth = normalizeQTHToken(qth)
	if minutes <= 0 {
		minutes = defaultDxWindowMinutes
	}
	if minutes > maxDxWindowMinutes {
		minutes = maxDxWindowMinutes
	}
	if cwMinDb < -40 || cwMinDb > 20 {
		cwMinDb = defaultDxCwViableMinDb
	}

	resp := dxConditionsResponse{
		QTH:              qth,
		Surroundings:     surroundings,
		WindowMinutes:    minutes,
		CwMinDb:          cwMinDb,
		CurrentSlotOfDay: utcSlotOfDay(now),
		GeneratedAt:      now,
		Status:           "grey",
		Condition:        "Poor",
		BestBands:        []string{},
		RecommendedBands: []string{},
		WorstBands:       []string{},
		AvoidBands:       []string{},
		Bands:            []dxBandCondition{},
		Trend:            "stable",
	}

	if qth == "" {
		return resp
	}

	// Derive the operator's grid-cluster anchor for the cluster baseline tier.
	operatorCluster := e.deriveOperatorCluster(qth)
	resp.OperatorCluster = operatorCluster

	resp.Area = area
	// matchArea is set only for blocks larger than the 3×3 legacy one.
	var matchArea *liveArea
	if area != nil && area.Radius > 1 {
		matchArea = area
	}
	if area != nil && matchArea == nil {
		surroundings = area.Radius == 1
	}
	qthSet := maidenhead.QTHSquares(qth, surroundings)

	// The live side comes from hub.history, which holds at most
	// liveHistoryRetentionMinutes (and nothing from before a restart it
	// couldn't backfill), so live windows start no earlier than that and live
	// rates divide by the span actually covered — dividing a ≤60-min count by
	// a 120-min window halved every rate.
	liveStart := now - int64(liveRateWindowMinutes(minutes))*60
	if since := liveHistoryCompleteSince.Load(); since > liveStart && since < now {
		liveStart = since
	}

	// pos, when non-nil, lists the only positions of history worth visiting
	// for the area match and the activity series. regionalIdx, when set, holds
	// the regional counts the index kept for [liveStart, now], so the walk
	// below does not have to count the cluster block's ends itself.
	var pos []uint32
	usePos := false
	var regionalIdx [clusterBandSlots]int
	regionalFromIndex := false
	if areaIndexEnabled && win.firstSeq != 0 {
		if key, ok := areaIndexKeyFor(qth, surroundings, matchArea, operatorCluster); ok {
			r := areaIdx.lookup(key, win, liveStart, now)
			pos, usePos = r.pos, r.ok
			regionalIdx, regionalFromIndex = r.regional, r.ok && r.regionalOK
		}
	}

	e.mu.RLock()
	st := e.store
	// In-memory (dev/no-store) path: clone the baseline bucket maps and snapshot
	// the event ring for the per-band baseline calls + activity fallback below.
	// The store path skips these: Observe keeps neither the buckets nor the
	// ring there, and the activity fallback bins hub.history instead.
	var globalBuckets, clusterBuckets map[string]*baselineBucket
	var events []dxObservedEvent
	var firstEventAt, lastEventAt int64
	if st == nil {
		globalBuckets = cloneBuckets(e.buckets)
		clusterBuckets = cloneBuckets(e.clusterBuckets)
		events = e.snapshotEventsLocked()
		// Capture the event span under the RLock — reading these unlocked
		// (as the old code did) races with Observe's writes, skewing the
		// history-minutes denominator and the baseline normaliser.
		firstEventAt = e.firstEventAt
		lastEventAt = e.lastEventAt
	}
	e.mu.RUnlock()

	var aggGlobalBuckets map[string]*baselineBucket
	var aggClusterBuckets map[string]*baselineBucket
	if st == nil {
		// v8: keys already exclude source4, so the maps are usable directly.
		aggGlobalBuckets = globalBuckets
		aggClusterBuckets = clusterBuckets
		resp.BaselineBuckets = len(globalBuckets) + len(clusterBuckets)
		resp.BaselineEventCnt = len(events)
		resp.BaselineHistoryM = baselineHistoryMinutes(firstEventAt, lastEventAt, events, now)
	} else {
		if b, ev, hm, err := st.baselineStats(now); err == nil {
			resp.BaselineBuckets = b
			resp.BaselineEventCnt = ev
			resp.BaselineHistoryM = hm
		} else {
			// Don't swallow: a failure here leaves BaselineHistoryM at 0, which
			// previously caused the baseline normaliser to over-inflate.
			logDebug("dx baselineStats failed (baseline_history_minutes defaults to 0): %v", err)
		}
	}

	// Cluster-sourced rates are normalised by the span the cluster table
	// actually covers, not the global span (see clusterCoverageFromTotals).
	coverage := 1.0
	if st == nil {
		coverage = clusterCoverageFromTotals(sumBucketCounts(clusterBuckets), sumBucketCounts(globalBuckets))
	} else if c, ok := st.clusterCoverage(now); ok {
		coverage = c
	}
	resp.ClusterBaselineHistoryM = int(math.Round(float64(resp.BaselineHistoryM) * coverage))
	historyFor := func(usedCluster bool) int {
		if usedCluster {
			return resp.ClusterBaselineHistoryM
		}
		return resp.BaselineHistoryM
	}

	// activityByBinMap is the Postgres-backed, server-side-aggregated spots/min
	// time series per band for the chart bars AND the trend/sparkline. Built
	// once for all bands via one bounded GROUP BY query so a high-volume
	// dx_raw_spots table can't truncate it (the old recentEvents row-
	// materialisation path did). nil when there's no store, the query fails,
	// or zero rows matched; the per-band loop then falls back to the event
	// ring (no store) or to hub.history (see the loop).
	var activityByBinMap map[string][]float64
	// hubSeries is the store-mode fallback series, built from hub.history at
	// most once per request (hubSeriesBuilt).
	var hubSeries map[string][]float64
	hubSeriesBuilt := false
	// trendFromBin is the first activity bin the trend may read. A widened
	// area bins from hub.history only (no Postgres fallback), so bins before
	// the hub's coverage (retention, or the restart backfill) read zero and
	// would make every band look "rising".
	trendFromBin := 0
	if matchArea != nil {
		activityByBinMap = buildActivityByBinFromHistoryAt(history, pos, usePos, matchArea, cwMinDb, minutes, now)
		trendFromBin = hubCoveredFromBin(now, minutes)
	} else if st != nil {
		if m, ok := hubActivityByBin(qth, surroundings, history, pos, usePos, cwMinDb, minutes, now); ok {
			activityByBinMap = m
			hubSeries, hubSeriesBuilt = m, true
		} else if m, err := st.activityByBinForTargets(qthSet, cwMinDb, minutes, now); err == nil {
			activityByBinMap = m
		} else {
			logDebug("dx activityByBinForTargets failed (falling back to hub.history binning): %v", err)
		}
	}

	// baselinePairs{Cluster,Global} are the all-bands/all-slots/all-tiers
	// baseline breakdown fetched ONCE (2 PG round-trips) so the per-band loop
	// below can derive activity/support/quantiles/all-slots in memory instead of
	// issuing ~100 per-band round-trips. nil on no-store or query error; the
	// per-band derivation then yields zero/unused, matching the old per-band
	// err == nil guards.
	var baselinePairsCluster, baselinePairsGlobal map[bandSlotKey][]baselinePair
	if st != nil {
		if tc, tg, err := st.allBandBaselinePairs(operatorCluster); err == nil {
			baselinePairsCluster, baselinePairsGlobal = tc, tg
		} else {
			logDebug("dx allBandBaselinePairs failed (per-band baseline falls back to zero): %v", err)
		}
	}
	// The per-band loop below snapshots the event ring lazily (only when the
	// Postgres aggregate lacks a band) instead of eagerly here: an eager copy
	// would fire on every request whose targets matched zero raw rows —
	// including the common "genuinely quiet grid" case that returns before the
	// loop and would never consume the ~ring-size copy.

	liveSegs := liveSegments(liveStart, now)
	liveSpanSec := int64(0)
	for _, seg := range liveSegs {
		liveSpanSec += seg[1] - seg[0]
	}
	liveSpanMin := math.Max(1, float64(liveSpanSec)/60.0)
	resp.liveSpanMin = liveSpanMin
	bandAcc := make(map[string]*bandAccumulator)
	// Sets of 128-bit key hashes: the evaluation only ever counts them, and
	// hashing the bytes built in keyBuf avoids a string (and a map key copy)
	// per matched message. dedupSeen is sized for the walk to avoid regrowing.
	dedupHint := len(history)
	if usePos {
		dedupHint = len(pos)
	}
	dedupSeen := make(keySet, min(dedupHint/3, 1<<19))
	// The walk keeps its per-band state in arrays indexed by the in-scope band
	// (a string-keyed map lookup per matched message was a visible cost) and
	// moves it into the maps the rest of the function reads once it is done.
	var accs [clusterBandSlots]*bandAccumulator
	var localCnt [clusterBandSlots]int
	var keyBuf [160]byte
	var linkBuf []byte
	// A locator qth is matched at its 4-char square (own square, or the 3x3
	// block with surroundings), which is a live area of radius 0 or 1: matching
	// that skips the token loop and the upper-casing of four strings per message.
	loopArea := matchArea
	if loopArea == nil && maidenhead.IsLocator(qth) {
		loopArea = ownSquareArea(qth, surroundings)
	}

	// Inputs for the band-vs-normal ratio (dxBandCondition.ActivityRatio):
	// regionalCount mirrors the cluster baseline's write rule; localCount
	// mirrors the activity_by_bin chart bars (qth-matched, ≥ cwMinDb, every
	// source) so the chart's baseline line can be scaled into bar units.
	regionalCount := make(map[string]int)
	localCount := make(map[string]int)
	clusterX, clusterY, clusterOK := maidenhead.SquareXY(operatorCluster)

	if regionalFromIndex {
		for i, n := range regionalIdx {
			if n > 0 {
				regionalCount[inScopeBandNames[i]] = n
			}
		}
	}
	// With the regional counts from the index the walk only needs the area's
	// messages; without them (index skipped, or its counts unusable) it visits
	// the whole window and counts the cluster block's ends itself.
	walkPos := usePos && regionalFromIndex
	visits := len(history)
	if walkPos {
		visits = len(pos)
	}
	for vi := 0; vi < visits; vi++ {
		hi := vi
		if walkPos {
			hi = int(pos[vi])
		}
		m := &history[hi]
		if m.T < liveStart || m.T > now {
			continue
		}
		// FT8/FT4 from PSKReporter only: an RBN digital feed (-rbn-endpoint
		// :7001) carries FT8 too and would double-count PSKReporter.
		conditionsMode := !isNonConditionsMode(m.MD) && sourceFeedsClusterBaseline(m.Source)
		if !regionalFromIndex && clusterOK && conditionsMode {
			if n := clusterEndCount(*m, clusterX, clusterY); n > 0 {
				if band := normalizeBand(m.B); band != "" {
					regionalCount[band] += n
				}
			}
		}
		// Gate to the analysed HF/low-VHF band set (160m–2m). Microwave and
		// other out-of-scope bands that occasionally arrive on the feeds are
		// passed through for display but excluded from conditions, matching
		// the gate already applied in hot_bands.go and dx_cellfeed.go.
		bi := feedBandIndex(m.B)
		if bi < 0 {
			continue
		}
		band := inScopeBandNames[bi]
		ev, matched := matchBandEvent(m, qthSet, loopArea, band, lite, keyBuf[:0])
		if !matched {
			continue
		}
		if ev.snr >= cwMinDb {
			localCnt[bi]++
		}
		// Keep the FT8-calibrated conditions accumulator (spots_per_min, classifyMode,
		// avgSnr, distances) pure from RBN CW/RTTY, whose dB is on a different SNR scale
		// than PSKReporter FT8 SNR (docs/horstprop.md). FT8/FT4 (PSKReporter) and "" (legacy)
		// stay in; real non-FT8 modes (CW, RTTY, PSK*, SSB, … only produced by RBN) are skipped.
		// RBN spots still reach the live stream (broadcastMsg) and the activity chart.
		if !conditionsMode {
			continue
		}
		if ev.snr < cwMinDb {
			continue
		}
		// string(key) in a lookup does not allocate; only a new key is copied.
		if !dedupSeen.add(ev.key) {
			continue
		}

		acc := accs[bi]
		if acc == nil {
			acc = &bandAccumulator{peakSnr: -999}
			if !lite {
				acc.uniqueLinks = make(keySet)
				acc.uniqueTx = make(keySet)
				acc.uniqueRx = make(keySet)
				acc.uniqueRemote = new(squareSet)
				acc.directionBins = make(map[string]int)
				acc.regionBins = make(map[string]int)
			}
			accs[bi] = acc
		}

		acc.total++
		acc.totalDistance += ev.distanceKm
		acc.distancesKm = append(acc.distancesKm, ev.distanceKm)
		if ev.distanceKm >= dxLongHaulThresholdKm {
			acc.longHaulCount++
		}
		acc.sumSnr += ev.snr
		acc.snrs = append(acc.snrs, ev.snr)
		if ev.snr > acc.peakSnr {
			acc.peakSnr = ev.snr
		}
		if ev.snr >= dxSSBViableMinDb {
			acc.ssbCount++
		}
		if ev.snr >= dxCWViableMinDb {
			acc.cwCount++
		}
		if lite {
			continue
		}
		linkBuf = append(append(append(append(append(append(linkBuf[:0], band...), '|'), ev.tx...), '|'), ev.rx...), '|')
		linkBuf = append(linkBuf, ev.remote...)
		acc.uniqueLinks.note(linkBuf)
		acc.uniqueTx.note(ev.tx)
		acc.uniqueRx.note(ev.rx)
		var remote4 []byte
		if maidenhead.IsLocator(string(ev.remote)) { // upper-cased already; no copy for the test
			remote4 = ev.remote[:4]
			acc.uniqueRemote.add(remote4)
		}
		if ev.direction != "" {
			acc.directionBins[ev.direction]++
		}
		if r := region.FromLocator(string(remote4)); r != "" && r != region.Unknown {
			acc.regionBins[string(r)]++
		}
	}
	for i, acc := range accs {
		if acc != nil {
			bandAcc[inScopeBandNames[i]] = acc
		}
	}
	for i, n := range localCnt {
		if n > 0 {
			localCount[inScopeBandNames[i]] = n
		}
	}

	if len(bandAcc) == 0 {
		return resp
	}

	bands := make([]dxBandCondition, 0, len(bandAcc))
	totalScoreWeighted := 0.0
	totalConfWeighted := 0.0
	totalWeight := 0.0
	trendAccumulator := 0.0

	for band, acc := range bandAcc {
		if acc.total == 0 {
			continue
		}

		baselineActivity := 0.0
		clusterBaselineUsed := false
		baselineSupport := int64(0)
		q25, q75, quantileOK := 0.0, 0.0, false
		var baselineActivityBySlot []float64
		var baselineSlotUsedByCluster []bool
		// Per-slot cluster pairs (nil when a slot has no cluster baseline),
		// for the reach comparison.
		var clusterPairsForSlot func(slot int) []baselinePair
		if st == nil {
			baselineActivity, _ = baselineActivityForBand(aggGlobalBuckets, aggClusterBuckets, operatorCluster, band, resp.CurrentSlotOfDay, resp.BaselineHistoryM, resp.ClusterBaselineHistoryM)
			baselineSupport = baselineSupportForBand(aggGlobalBuckets, aggClusterBuckets, operatorCluster, band, resp.CurrentSlotOfDay)
			q25, q75, clusterBaselineUsed, quantileOK = baselineScoreQuantilesForBand(aggGlobalBuckets, aggClusterBuckets, operatorCluster, band, resp.CurrentSlotOfDay)
			baselineActivityBySlot, baselineSlotUsedByCluster = baselineActivityForBandAllSlots(aggGlobalBuckets, aggClusterBuckets, operatorCluster, band, resp.BaselineHistoryM, resp.ClusterBaselineHistoryM)
			clusterPairsForSlot = func(slot int) []baselinePair {
				return clusterPairsFromBuckets(aggClusterBuckets, operatorCluster, band, slot)
			}
		} else {
			// Derive all four baseline values from the single all-bands/all-slots
			// index fetched above (2 PG round-trips total) instead of ~100
			// per-band round-trips. On fetch failure all indexes are nil and
			// every value stays zero/unused, matching the old per-band err guards.
			pairs, usedCluster := pairsForBandSlot(baselinePairsCluster, baselinePairsGlobal, band, resp.CurrentSlotOfDay)
			baselineActivity = normalizeBaselineToSpotsPerMinute(float64(sumPairs(pairs)), historyFor(usedCluster))
			clusterBaselineUsed = usedCluster
			baselineSupport = sumPairs(pairs)
			q25, q75, quantileOK = quantilesFromPairs(pairs)
			clusterPairsForSlot = func(slot int) []baselinePair {
				if ps, uc := pairsForBandSlot(baselinePairsCluster, nil, band, slot); uc {
					return ps
				}
				return nil
			}
			// Length-48 per-slot series, built only when the fetch succeeded
			// (nil global index ⇒ fetch failed ⇒ leave nil, as the old call did
			// on its own error).
			if baselinePairsGlobal != nil {
				rates := make([]float64, SlotsOfDay)
				usedSlot := make([]bool, SlotsOfDay)
				for slot := 0; slot < SlotsOfDay; slot++ {
					ps, uc := pairsForBandSlot(baselinePairsCluster, baselinePairsGlobal, band, slot)
					rates[slot] = normalizeBaselineToSpotsPerMinute(float64(sumPairs(ps)), historyFor(uc))
					usedSlot[slot] = uc
				}
				baselineActivityBySlot = rates
				baselineSlotUsedByCluster = usedSlot
			}
		}

		// Band vs its own normal, like-for-like over the live span.
		regionalSpots := regionalCount[band]
		regionalExpected, expectedOK := 0.0, len(liveSegs) > 0
		for _, seg := range liveSegs {
			n, ok := expectedClusterCount(baselineActivityBySlot, baselineSlotUsedByCluster, seg[0], seg[1])
			regionalExpected += n
			expectedOK = expectedOK && ok
		}
		activityLevel := activityLevelNoBaseline
		activityRatio := 0.0
		if expectedOK && regionalExpected > 0 &&
			baselineCountForRate(regionalExpected/liveSpanMin, resp.ClusterBaselineHistoryM) >= activityLevelMinSupport {
			activityRatio = float64(regionalSpots) / regionalExpected
			activityLevel = classifyActivityLevel(float64(regionalSpots), regionalExpected)
		}
		baselineLocalScale := 0.0
		if regionalSpots > 0 {
			baselineLocalScale = float64(localCount[band]) / float64(regionalSpots)
		}

		// Reach: same tier interpolation, SNR floor and span on both sides.
		baselineP90, reachSupport, reachOK := reachBaselineP90(clusterPairsForSlot, baselineActivityBySlot, liveStart, now, cwMinDb)
		reachRatio := 0.0
		reachLevel := ""
		if reachOK && acc.total >= reachMinLiveSpots && reachSupport >= reachMinBaselineSupport && baselineP90 > 0 {
			reachRatio = tieredP90(acc.distancesKm) / baselineP90
			reachLevel = classifyReachLevel(reachRatio)
		}

		// Prefer the Postgres aggregate. When the map has no series for this
		// band (query failed/returned nothing, or the band's only spots are
		// newer than the last raw-spot flush), a store-backed engine bins the
		// hub.history window it was given: bins before the hub's coverage read
		// zero and the trend skips them, and a callsign qth (no square to
		// match) reads zero. Without a store the series comes from `events`.
		activityByBin := activityByBinMap[band]
		bandTrendFromBin := trendFromBin
		if activityByBin == nil && matchArea != nil {
			// The area series came from this same history, so a band without
			// one had nothing in the window: never copy the event ring for it.
			activityByBin = make([]float64, activityBins)
		}
		if activityByBin == nil && st != nil {
			if !hubSeriesBuilt {
				hubSeriesBuilt = true
				if maidenhead.IsLocator(qth) {
					hubSeries = buildActivityByBinFromHistoryAt(history, pos, usePos, ownSquareArea(qth, surroundings), cwMinDb, minutes, now)
				}
			}
			if activityByBin = hubSeries[band]; activityByBin == nil {
				activityByBin = make([]float64, activityBins)
			}
			bandTrendFromBin = max(bandTrendFromBin, hubCoveredFromBin(now, minutes))
		}
		if activityByBin == nil {
			activityByBin = buildBandActivityByBin(events, qthSet, band, cwMinDb, minutes, now)
		}
		// Sparkline = the activity series normalised to 0..100 (max-scaling),
		// so hot_bands' sustainedRecentBins floor (30.0) and computeTrend stay
		// meaningful. Backed by the full-window activity series now, not the old
		// recentEvents path that only ever populated the newest bins.
		historicalBandSeries := normalizeSeriesTo100(activityByBin)
		trend, trendDelta := computeTrend(historicalBandSeries[min(bandTrendFromBin, len(historicalBandSeries)):])

		uniqueCount := len(acc.uniqueLinks)
		repeatRatio := 0.0
		if acc.total > 0 {
			repeatRatio = clamp01(float64(acc.total-uniqueCount) / float64(acc.total))
		}
		spotsPerMin := float64(acc.total) / liveSpanMin
		avgDistance := 0.0
		if acc.total > 0 {
			avgDistance = acc.totalDistance / float64(acc.total)
		}
		maxDistance := maxFloat(acc.distancesKm)
		medianDistance, p90Distance := medianAndP90Float(acc.distancesKm)
		longHaulRatio := clamp01(float64(acc.longHaulCount) / float64(acc.total))
		dxRatio := longHaulRatio

		avgSnr := float64(acc.sumSnr) / math.Max(1, float64(acc.total))
		medianSnr, p90Snr := medianAndP90Int(acc.snrs)

		// Activity term from the like-for-like regional ratio (1× normal =
		// 0.5, saturating at 2×). Without a trustworthy ratio (no cluster
		// baseline, or too few spots either side) it stays neutral rather
		// than falling back to your 1 or 9 squares against the 36-square
		// cluster's rate, which would put those bands on a different scale.
		activityNorm := 0.5
		if activityLevelHasRatio(activityLevel) {
			activityNorm = clamp01(activityRatio / 2.0)
		}
		distanceNorm := clamp01((p90Distance/7000.0)*0.7 + dxRatio*0.3)
		snrNorm := clamp01((p90Snr + 20.0) / 30.0)
		rawScore := (0.45*distanceNorm + 0.35*activityNorm + 0.20*snrNorm) * 100.0

		spotSupport := clamp01(float64(acc.total) / 25.0)
		baselineSupportNorm := clamp01(float64(baselineSupport) / 2000.0)
		confidenceFactor := spotSupport * (0.35 + 0.65*baselineSupportNorm)
		if !quantileOK {
			confidenceFactor *= 0.75
		}
		bandScore := clamp(rawScore*confidenceFactor, 0, 100)
		bandConfidence := clamp(confidenceFactor*100.0, 0, 99)
		// The baseline quantiles describe unshrunk scores, so compare against a
		// score shrunk toward the baseline middle instead of toward 0: a thin
		// sample then reads "about typical" (yellow) rather than "worse than
		// typical" (red), and needs real support to reach either extreme.
		status := classifyBandStatus(bandStatusScore(rawScore, bandScore, confidenceFactor, q25, q75, quantileOK), q25, q75, quantileOK, acc.total)
		condition := legacyConditionFromStatus(status, bandScore)
		mode := classifyMode(acc.ssbCount, acc.cwCount, acc.total)
		direction := dominantDirection(acc.directionBins)
		recommendation := classifyRecommendation(status, mode, dxRatio, spotsPerMin, bandConfidence)

		bands = append(bands, dxBandCondition{
			Band:                      band,
			AreaWidened:               area.widenedBand(band),
			Score:                     round1(bandScore),
			Confidence:                round1(bandConfidence),
			Status:                    status,
			Condition:                 condition,
			Mode:                      mode,
			SSBViableShare:            bandShareOf(acc.ssbCount, acc.total),
			CWViableShare:             bandShareOf(acc.cwCount, acc.total),
			Recommendation:            recommendation,
			CurrentLinks:              acc.total,
			UniqueLinks:               uniqueCount,
			RepeatRatio:               round2(repeatRatio),
			SpotsPerMinute:            round2(spotsPerMin),
			UniqueTxStations:          len(acc.uniqueTx),
			UniqueRxStations:          len(acc.uniqueRx),
			UniqueRemoteGrids:         acc.uniqueRemote.count(),
			AvgDistanceKm:             round1(avgDistance),
			MaxDistanceKm:             round1(maxDistance),
			MedianDistanceKm:          round1(medianDistance),
			P90DistanceKm:             round1(p90Distance),
			LongHaulRatio:             round2(longHaulRatio),
			DxRatio:                   round2(dxRatio),
			AvgSnr:                    round1(avgSnr),
			PeakSnr:                   acc.peakSnr,
			MedianSnr:                 round1(medianSnr),
			P90Snr:                    round1(p90Snr),
			BaselineActivity:          round2(baselineActivity),
			baselineRate:              baselineActivity,
			ClusterBaselineUsed:       clusterBaselineUsed,
			BaselineActivityBySlot:    roundFloats2(baselineActivityBySlot),
			BaselineSlotUsedByCluster: baselineSlotUsedByCluster,
			DominantDirection:         direction,
			AzimuthSectors:            acc.directionBins,
			RegionCounts:              acc.regionBins,
			Trend:                     trend,
			TrendDelta:                trendDelta,
			Sparkline:                 historicalBandSeries,
			ActivityByBin:             roundFloats2(activityByBin),
			ActivityRatio:             round2(activityRatio),
			ActivityLevel:             activityLevel,
			RegionalSpots:             regionalSpots,
			RegionalExpected:          round1(regionalExpected),
			BaselineLocalScale:        round4(baselineLocalScale),
			BaselineP90DistanceKm:     round1(baselineP90),
			ReachRatio:                round2(reachRatio),
			ReachLevel:                reachLevel,
		})

		weight := float64(acc.total)
		totalScoreWeighted += bandScore * weight
		totalConfWeighted += bandConfidence * weight
		totalWeight += weight
		trendAccumulator += trendDelta * weight
	}

	sort.Slice(bands, func(i, j int) bool {
		if bands[i].Score == bands[j].Score {
			return bands[i].Confidence > bands[j].Confidence
		}
		return bands[i].Score > bands[j].Score
	})

	resp.Bands = bands
	if totalWeight > 0 {
		resp.OverallScore = round1(totalScoreWeighted / totalWeight)
		resp.Confidence = round1(totalConfWeighted / totalWeight)
		resp.TrendDelta = round2(trendAccumulator / totalWeight)
	}
	resp.Status = classifyOverallStatus(resp.OverallScore, resp.Confidence, len(resp.Bands))
	resp.Condition = legacyConditionFromStatus(resp.Status, resp.OverallScore)
	if resp.TrendDelta > 0.2 {
		resp.Trend = "rising"
	} else if resp.TrendDelta < -0.2 {
		resp.Trend = "falling"
	} else {
		resp.Trend = "stable"
	}

	for i := 0; i < len(bands) && i < 3; i++ {
		resp.BestBands = append(resp.BestBands, bands[i].Band)
		if bands[i].Status == "green" || bands[i].Status == "yellow" {
			resp.RecommendedBands = append(resp.RecommendedBands, bands[i].Band)
		}
	}

	sortedWorst := append([]dxBandCondition(nil), bands...)
	sort.Slice(sortedWorst, func(i, j int) bool {
		if sortedWorst[i].Score == sortedWorst[j].Score {
			return sortedWorst[i].Confidence > sortedWorst[j].Confidence
		}
		return sortedWorst[i].Score < sortedWorst[j].Score
	})
	for _, b := range sortedWorst {
		if len(resp.WorstBands) >= 3 {
			break
		}
		resp.WorstBands = append(resp.WorstBands, b.Band)
		if b.Confidence >= 30 && (b.Status == "red" || b.Status == "grey") {
			resp.AvoidBands = append(resp.AvoidBands, b.Band)
		}
	}

	return resp
}

// roundFloats2 returns a copy of v with each element rounded to 2 decimals;
// nil stays nil so omitempty fields drop cleanly.
func roundFloats2(v []float64) []float64 {
	if v == nil {
		return nil
	}
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = round2(x)
	}
	return out
}

// bandStatusScore is the score classifyBandStatus compares with the baseline
// q25/q75: the raw score shrunk by the confidence factor toward the middle of
// the baseline range rather than toward 0, since the quantiles themselves are
// unshrunk. Without quantiles the status is grey anyway; keep bandScore.
func bandStatusScore(rawScore, bandScore, confidenceFactor, q25, q75 float64, quantileOK bool) float64 {
	if !quantileOK {
		return bandScore
	}
	mid := (q25 + q75) / 2
	return mid + (rawScore-mid)*clamp01(confidenceFactor)
}

func classifyBandStatus(score, q25, q75 float64, quantileOK bool, spots int) string {
	if spots < 2 || !quantileOK {
		return "grey"
	}
	if score > q75 {
		return "green"
	}
	if score < q25 {
		return "red"
	}
	return "yellow"
}

func classifyOverallStatus(score, confidence float64, bands int) string {
	if bands == 0 || confidence < 15 {
		return "grey"
	}
	if score >= 65 {
		return "green"
	}
	if score >= 35 {
		return "yellow"
	}
	return "red"
}

func legacyConditionFromStatus(status string, score float64) string {
	switch status {
	case "green":
		if score >= 78 {
			return "Excellent"
		}
		return "Good"
	case "yellow":
		return "Fair"
	case "red":
		return "Poor"
	default:
		return "Poor"
	}
}

// isNonConditionsMode reports whether a spot's mode is a real over-the-air mode that the
// FT8-calibrated conditions accumulator must exclude. RBN CW/RTTY dB is on a different SNR
// scale than PSKReporter FT8 SNR, so feeding it to classifyMode / the
// per-band snr and distance stats would corrupt them (strong CW would mislabel a band
// "ssb"; +20 dB would create phantom high snr_tier rows). WSPR is likewise excluded: its SNR
// is on the same 2500 Hz scale as FT8 but WSPR stations transmit at wildly varying power
// (0.1–100 W+), so raw SNR conflates station capability with propagation. FT8/FT4
// (PSKReporter) and "" (legacy / unset) stay in; any other real mode (CW, RTTY, PSK*,
// SSB, AM, FM, DIGI, WSPR, …) is excluded. Only RBN and WSPR produce those real non-FT8
// modes today.
func isNonConditionsMode(md string) bool {
	switch md { // the feed's own spelling, without the normalising copy
	case "", "FT8", "FT4":
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(md)) {
	case "", "FT8", "FT4":
		return false
	}
	return true
}

// Per-band mode rule (classifyMode): a report counts toward SSB at or above
// dxSSBViableMinDb and toward CW at or above dxCWViableMinDb (FT8/FT4 SNR,
// 2.5 kHz reference); a band reads "ssb" / "cw" when at least dxModeShare
// of its reports count. Exposed as ssb_viable_share / cw_viable_share.
const (
	dxSSBViableMinDb = 0
	dxCWViableMinDb  = -12
	dxModeShare      = 0.55
)

func classifyMode(ssbCount, cwCount, total int) string {
	if total <= 0 {
		return "none"
	}
	ssbRatio := float64(ssbCount) / float64(total)
	cwRatio := float64(cwCount) / float64(total)
	if ssbRatio >= dxModeShare {
		return "ssb"
	}
	if cwRatio >= dxModeShare {
		return "cw"
	}
	if total >= 3 {
		return "digital"
	}
	return "none"
}

// bandShareOf is n/total rounded to 2 decimals, 0 for an empty band.
func bandShareOf(n, total int) float64 {
	if total <= 0 {
		return 0
	}
	return round2(float64(n) / float64(total))
}

func classifyRecommendation(status, mode string, dxRatio, spotsPerMin, confidence float64) string {
	if confidence < 20 || status == "grey" {
		return "Insufficient data"
	}
	if status == "green" && dxRatio >= 0.4 {
		if mode == "ssb" {
			return "Try DX on SSB"
		}
		if mode == "cw" {
			return "Try DX on CW"
		}
		return "Try DX"
	}
	if status == "green" || status == "yellow" {
		if spotsPerMin > 0.8 {
			return "Band usable now"
		}
		return "Monitor for openings"
	}
	return "Avoid for now"
}

func (e *DxBaselineEngine) refreshEventSpanLocked() {
	if e == nil {
		return
	}
	e.firstEventAt = 0
	e.lastEventAt = 0
	for _, ev := range e.events {
		if ev.T <= 0 {
			continue
		}
		if e.firstEventAt == 0 || ev.T < e.firstEventAt {
			e.firstEventAt = ev.T
		}
		if ev.T > e.lastEventAt {
			e.lastEventAt = ev.T
		}
	}
}

func (e *DxBaselineEngine) snapshotEventsLocked() []dxObservedEvent {
	if len(e.events) == 0 {
		return nil
	}
	if e.eventsStart <= 0 || e.eventsStart >= len(e.events) {
		out := make([]dxObservedEvent, len(e.events))
		copy(out, e.events)
		return out
	}
	out := make([]dxObservedEvent, 0, len(e.events))
	out = append(out, e.events[e.eventsStart:]...)
	out = append(out, e.events[:e.eventsStart]...)
	return out
}

func baselineHistoryMinutes(firstEventAt, lastEventAt int64, events []dxObservedEvent, now int64) int {
	if firstEventAt > 0 && lastEventAt >= firstEventAt {
		return int((lastEventAt - firstEventAt) / 60)
	}
	return baselineHistoryMinutesFromEvents(events, now)
}

func baselineHistoryMinutesFromEvents(events []dxObservedEvent, now int64) int {
	if len(events) == 0 {
		return 0
	}
	earliest := now
	latest := int64(0)
	for _, e := range events {
		if e.T <= 0 {
			continue
		}
		if e.T < earliest {
			earliest = e.T
		}
		if e.T > latest {
			latest = e.T
		}
	}
	if latest == 0 {
		return 0
	}
	if latest < earliest {
		return 0
	}
	return int((latest - earliest) / 60)
}

// compassOrder is the deterministic tiebreak order for dominantDirection. Go
// map iteration is randomised, so without an explicit tiebreak two directions
// with equal counts would win non-deterministically across calls, making the
// bearing indicator jitter. N first matches the natural compass reading.
var compassOrder = map[string]int{
	"N": 0, "NE": 1, "E": 2, "SE": 3, "S": 4, "SW": 5, "W": 6, "NW": 7,
}

func dominantDirection(bins map[string]int) string {
	best := ""
	bestN := 0
	for dir, n := range bins {
		if n > bestN || (n == bestN && n > 0 && compassOrder[dir] < compassOrder[best]) {
			best = dir
			bestN = n
		}
	}
	if best == "" {
		return "-"
	}
	return best
}

// baselineScoreQuantilesForBand returns the 25th/75th percentile score
// proxy for a band at the given slot, using a two-tier fallback:
// grid-cluster → global. Returns (q25, q75, clusterUsed, ok).
func baselineScoreQuantilesForBand(global, clusterBuckets map[string]*baselineBucket, operatorCluster string, band string, hour int) (float64, float64, bool, bool) {
	type pair struct {
		score  float64
		weight int64
	}
	pairs := make([]pair, 0, 24)
	maxCount := int64(0)

	appendBucket := func(b *baselineBucket) {
		if b == nil || b.Count <= 0 {
			return
		}
		if b.Count > maxCount {
			maxCount = b.Count
		}
	}

	collectBucket := func(b *baselineBucket) {
		if b == nil || b.Count <= 0 {
			return
		}
		distanceNorm := clamp01(float64(b.DistanceTier) / 4.0)
		snrNorm := clamp01(float64(b.SnrTier) / 3.0)
		activityNorm := 0.5
		if maxCount > 0 {
			activityNorm = clamp01(float64(b.Count) / float64(maxCount))
		}
		proxy := (0.45*distanceNorm + 0.35*activityNorm + 0.20*snrNorm) * 100.0
		pairs = append(pairs, pair{score: proxy, weight: b.Count})
	}

	// Tier 1: grid-cluster.
	clusterUsed := false
	if operatorCluster != "" {
		for d := 0; d <= 4; d++ {
			for s := 0; s <= 3; s++ {
				appendBucket(clusterBuckets[baselineClusterKey(operatorCluster, band, hour, d, s)])
			}
		}
		clusterUsed = maxCount > 0
	}

	// Tier 2: global (only if cluster had no support).
	if maxCount == 0 {
		for d := 0; d <= 4; d++ {
			for s := 0; s <= 3; s++ {
				appendBucket(global[baselineKey(band, hour, d, s)])
			}
		}
	}

	// Collect pairs from whichever tier was selected.
	if clusterUsed && operatorCluster != "" {
		for d := 0; d <= 4; d++ {
			for s := 0; s <= 3; s++ {
				collectBucket(clusterBuckets[baselineClusterKey(operatorCluster, band, hour, d, s)])
			}
		}
	} else {
		for d := 0; d <= 4; d++ {
			for s := 0; s <= 3; s++ {
				collectBucket(global[baselineKey(band, hour, d, s)])
			}
		}
	}

	if len(pairs) == 0 {
		return 0, 0, clusterUsed, false
	}

	sort.Slice(pairs, func(i, j int) bool { return pairs[i].score < pairs[j].score })
	totalWeight := int64(0)
	for _, p := range pairs {
		totalWeight += p.weight
	}
	if totalWeight < dxMinBaselineQuantileSupport {
		return 0, 0, clusterUsed, false
	}
	q25Target := float64(totalWeight) * 0.25
	q75Target := float64(totalWeight) * 0.75

	cum := int64(0)
	q25 := pairs[0].score
	q75 := pairs[len(pairs)-1].score
	for _, p := range pairs {
		cum += p.weight
		if float64(cum) >= q25Target {
			q25 = p.score
			break
		}
	}
	cum = 0
	for _, p := range pairs {
		cum += p.weight
		if float64(cum) >= q75Target {
			q75 = p.score
			break
		}
	}
	return q25, q75, clusterUsed, true
}

func extractMatchedBandEvent(m MQTTMessage, qthSet []string) (matchedBandEvent, bool) {
	return extractMatchedBandEventArea(m, qthSet, nil)
}

// extractMatchedBandEventArea is extractMatchedBandEvent with an optional
// wide area: when set, an end matches if its square lies in the area block
// (qthSet is ignored; the block contains it).
func extractMatchedBandEventArea(m MQTTMessage, qthSet []string, area *liveArea) (matchedBandEvent, bool) {
	band := normalizeBand(m.B)
	if band == "" {
		return matchedBandEvent{}, false
	}
	slTrim := strings.TrimSpace(m.SL)
	rlTrim := strings.TrimSpace(m.RL)
	if slTrim == "" || rlTrim == "" {
		return matchedBandEvent{}, false
	}

	// This runs once per hub.history message on every request, and most
	// messages are outside the requested area: reject them on the raw
	// locators (contains is case-insensitive and allocation-free) before
	// upper-casing four strings and building keys for a spot we then drop.
	isSender := false
	isReceiver := false
	if area != nil {
		isSender = area.contains(slTrim)
		isReceiver = area.contains(rlTrim)
		if !isSender && !isReceiver {
			return matchedBandEvent{}, false
		}
	}

	sc := strings.ToUpper(strings.TrimSpace(m.SC))
	rc := strings.ToUpper(strings.TrimSpace(m.RC))
	sl := strings.ToUpper(slTrim)
	rl := strings.ToUpper(rlTrim)

	if area == nil {
		for _, t := range qthSet {
			if matchCall(sc, t) || (maidenhead.IsLocator(t) && strings.HasPrefix(sl, t)) {
				isSender = true
			}
			if matchCall(rc, t) || (maidenhead.IsLocator(t) && strings.HasPrefix(rl, t)) {
				isReceiver = true
			}
		}
	}
	if !isSender && !isReceiver {
		return matchedBandEvent{}, false
	}

	localLocator := sl
	remoteLocator := rl
	if !isSender && isReceiver {
		localLocator = rl
		remoteLocator = sl
	}

	// Same result as distanceKmForLocators + bearingDirection, with each
	// locator decoded once instead of three times.
	distanceKm := 0.0
	direction := ""
	lat1, lon1 := maidenhead.ToLatLng(localLocator)
	lat2, lon2 := maidenhead.ToLatLng(remoteLocator)
	if !(lat1 == 0 && lon1 == 0) && !(lat2 == 0 && lon2 == 0) {
		distanceKm = haversineKm(lat1, lon1, lat2, lon2)
		direction = bearingDirection(lat1, lon1, lat2, lon2)
	}

	// "%d|%s|%s|%s|%s|%s" without fmt: one allocation, no interface boxing.
	var keyBuf [96]byte
	kb := strconv.AppendInt(keyBuf[:0], m.T/dxDedupWindowSeconds, 10)
	for _, part := range [...]string{band, sc, rc, sl, rl} {
		kb = append(kb, '|')
		kb = append(kb, part...)
	}
	dedupKey := string(kb)
	qualityKey := band + "|" + sc + "|" + rc + "|" + remoteLocator
	remote4 := ""
	if maidenhead.IsLocator(remoteLocator) {
		remote4 = remoteLocator[:4]
	}

	return matchedBandEvent{
		band:         band,
		remote4:      remote4,
		qualityKey:   qualityKey,
		dedupKey:     dedupKey,
		snr:          m.RP,
		distanceKm:   distanceKm,
		direction:    direction,
		tx:           sc,
		rx:           rc,
		timestampSec: m.T,
	}, true
}

// normalizeSeriesTo100 returns a copy of `series` max-scaled to the 0..100
// range (each value = value/max*100, rounded to 2 dp). A series whose max is
// <=0 is returned as all-zeros. This produces the 0..100 Sparkline shape that
// hot_bands.sustainedRecentBins (floor 30.0) and computeTrend expect, derived
// from the per-band activity series instead of the old per-event scan.
func normalizeSeriesTo100(series []float64) []float64 {
	out := make([]float64, len(series))
	maxV := 0.0
	for _, v := range series {
		if v > maxV {
			maxV = v
		}
	}
	if maxV <= 0 {
		return out
	}
	for i, v := range series {
		out[i] = round2((v / maxV) * 100.0)
	}
	return out
}

// buildBandActivityByBin bins raw observed events for one band into 12 equal
// bins spanning the selected `minutes` window and returns spots/min per bin
// (i=0 oldest). It counts raw events (no quality weighting, no 0-100
// normalization) and returns a real spots/min rate so the chart bars are
// directly comparable to the baseline line. Evaluate prefers the Postgres
// aggregate (activityByBinForTargets) and only falls back to this in-memory
// binning from `events` when there is no store or that query failed.
// activityBins is the number of bars in a band's activity series.
const activityBins = 12

// hubCoversWindow reports whether hub.history holds every spot Postgres holds
// for the last `minutes` minutes: the window fits the retention and starts
// after the moment the history became complete (process start, or the start
// of the startup backfill that loaded it from dx_raw_spots).
//
// The restart gap (liveHistoryGapStart/End, the downtime between the newest
// backfilled spot and the moment ingest resumed) is deliberately not checked:
// live rates must skip it because the baseline they are compared with
// expects spots there, but for a count of what was recorded the hub and
// dx_raw_spots are missing exactly the same spots, so the series is the same.
// Checking it sent every window that overlapped the gap to Postgres for up to
// an hour after each restart (250-650 ms instead of tens of ms).
func hubCoversWindow(now int64, minutes int) bool {
	if minutes <= 0 || (liveHistoryRetentionMinutes > 0 && minutes > liveHistoryRetentionMinutes) {
		return false
	}
	if since := liveHistoryCompleteSince.Load(); since > now-int64(minutes)*60 {
		return false
	}
	return true
}

// hubCoveredFromBin is the index of the first of the window's activityBins
// that hub.history covers completely: 0 when the hub covers the whole window,
// activityBins when it covers none of it.
func hubCoveredFromBin(now int64, minutes int) int {
	if minutes <= 0 {
		return 0
	}
	windowSec := int64(minutes) * 60
	binSec := windowSec / activityBins
	if binSec <= 0 {
		return 0
	}
	windowStart := now - windowSec
	coverStart := liveHistoryCompleteSince.Load()
	if liveHistoryRetentionMinutes > 0 {
		if r := now - int64(liveHistoryRetentionMinutes)*60; r > coverStart {
			coverStart = r
		}
	}
	if coverStart <= windowStart {
		return 0
	}
	i := int((coverStart - windowStart + binSec - 1) / binSec)
	if i > activityBins {
		i = activityBins
	}
	return i
}

// hubActivityByBin is the Postgres activity-by-bin series for a locator qth
// (its own square, or the 3x3 block with surroundings) computed from
// hub.history instead, when the hub covers the window. The query it replaces
// scanned the locator's whole retention in dx_raw_spots on every request
// (mean 155-590 ms on prod, 2-7 s for a QTH whose index pages were cold) to
// produce twelve bins per band out of the last few minutes of spots the
// process already holds. ok is false when the series has to come from
// Postgres: callsign targets (the table matches those by exact equality,
// history matching is by pattern), or a window the hub does not fully cover.
// Like the Postgres version it returns nil when nothing matched; the caller
// then reads zero bins for every band.
func hubActivityByBin(qth string, surroundings bool, history []MQTTMessage, pos []uint32, usePos bool, cwMinDb, minutes int, now int64) (map[string][]float64, bool) {
	if !maidenhead.IsLocator(qth) || !hubCoversWindow(now, minutes) {
		return nil, false
	}
	area := ownSquareArea(qth, surroundings)
	if area == nil {
		return nil, false
	}
	out := buildActivityByBinFromHistoryAt(history, pos, usePos, area, cwMinDb, minutes, now)
	if len(out) == 0 {
		return nil, true
	}
	return out, true
}

// buildActivityByBinFromHistory is the activity series (spots/min per bin) for
// every band at once, matched against a wide live area straight from the live
// history. It mirrors the per-band definition the Postgres aggregate and
// buildBandActivityByBin use (any source, ≥ cwMinDb) for the part of the
// window the history covers; bins before that read zero.
func buildActivityByBinFromHistory(history []MQTTMessage, area *liveArea, cwMinDb, minutes int, now int64) map[string][]float64 {
	return buildActivityByBinFromHistoryAt(history, nil, false, area, cwMinDb, minutes, now)
}

// buildActivityByBinFromHistoryAt is buildActivityByBinFromHistory visiting
// only the positions in pos when usePos is set (the area index's matches).
func buildActivityByBinFromHistoryAt(history []MQTTMessage, pos []uint32, usePos bool, area *liveArea, cwMinDb, minutes int, now int64) map[string][]float64 {
	out := make(map[string][]float64)
	if area == nil || minutes <= 0 {
		return out
	}
	windowSec := int64(minutes) * 60
	binSec := windowSec / activityBins
	if binSec <= 0 {
		return out
	}
	windowStart := now - windowSec
	visits := len(history)
	if usePos {
		visits = len(pos)
	}
	for vi := 0; vi < visits; vi++ {
		hi := vi
		if usePos {
			hi = int(pos[vi])
		}
		m := &history[hi]
		if m.T < windowStart || m.T > now || m.RP < cwMinDb {
			continue
		}
		bi := feedBandIndex(m.B)
		if bi < 0 {
			continue
		}
		if !area.contains(m.SL) && !area.contains(m.RL) {
			continue
		}
		band := inScopeBandNames[bi]
		s := out[band]
		if s == nil {
			s = make([]float64, activityBins)
			out[band] = s
		}
		idx := int((m.T - windowStart) / binSec)
		if idx >= activityBins {
			idx = activityBins - 1
		}
		s[idx]++
	}
	binMinutes := float64(binSec) / 60.0
	for _, s := range out {
		for i := range s {
			s[i] /= binMinutes
		}
	}
	return out
}

func buildBandActivityByBin(events []dxObservedEvent, targets []string, band string, cwMinDb int, minutes int, now int64) []float64 {
	const bins = activityBins
	series := make([]float64, bins)
	if minutes <= 0 {
		return series
	}
	if len(events) == 0 {
		return series
	}
	windowSec := int64(minutes) * 60
	binSec := windowSec / bins
	if binSec <= 0 {
		return series
	}
	binMinutes := float64(binSec) / 60.0
	windowStart := now - windowSec
	for _, e := range events {
		if e.B != band {
			continue
		}
		if e.T < windowStart || e.T > now {
			continue
		}
		if !eventMatchesTargets(e, targets) {
			continue
		}
		if e.RP < cwMinDb {
			continue
		}
		idx := int((e.T - windowStart) / binSec)
		if idx < 0 {
			idx = 0
		}
		if idx >= bins {
			idx = bins - 1
		}
		series[idx]++
	}
	for i := range series {
		series[i] = series[i] / binMinutes
	}
	return series
}

func eventMatchesTargets(e dxObservedEvent, targets []string) bool {
	for _, t := range targets {
		if matchCall(e.SC, t) || matchCall(e.RC, t) {
			return true
		}
		if maidenhead.IsLocator(t) && (strings.HasPrefix(e.SL, t) || strings.HasPrefix(e.RL, t)) {
			return true
		}
	}
	return false
}

func computeTrend(series []float64) (string, float64) {
	// The newest bin is still filling: reporters upload in batches a minute
	// or more after reception, and bins are keyed by reception time. Leave it
	// out (and the oldest too, to keep the halves equal) so a flat band does
	// not read as falling.
	if len(series) >= 8 {
		series = series[:len(series)-1]
		if len(series)%2 == 1 {
			series = series[1:]
		}
	}
	if len(series) < 6 {
		return "stable", 0
	}
	mid := len(series) / 2
	prev := average(series[:mid])
	curr := average(series[mid:])
	delta := curr - prev
	if delta > 6 {
		return "rising", round2(delta / 10.0)
	}
	if delta < -6 {
		return "falling", round2(delta / 10.0)
	}
	return "stable", round2(delta / 10.0)
}

// baselineActivityForBand returns the expected spots/minute for a given band
// and 30-minute slot, normalised by how many days of history are in the
// baseline so the value stays comparable to the live spotsPerMin rate.
// baselineActivityForBand returns the expected spots/minute for a band at
// the given slot, using a two-tier fallback: grid-cluster → global. The
// returned bool marks whether the cluster baseline was used (false = global).
// clusterHistoryMinutes is the span the cluster table covers (see
// dxConditionsResponse.ClusterBaselineHistoryM); cluster totals normalise by
// it, global totals by historyMinutes.
func baselineActivityForBand(global, clusterBuckets map[string]*baselineBucket, operatorCluster string, band string, hour int, historyMinutes, clusterHistoryMinutes int) (float64, bool) {
	if operatorCluster != "" {
		total := 0.0
		for d := 0; d <= 4; d++ {
			for s := 0; s <= 3; s++ {
				if b := clusterBuckets[baselineClusterKey(operatorCluster, band, hour, d, s)]; b != nil {
					total += float64(b.Count)
				}
			}
		}
		if total > 0 {
			return normalizeBaselineToSpotsPerMinute(total, clusterHistoryMinutes), true
		}
	}

	total := 0.0
	for d := 0; d <= 4; d++ {
		for s := 0; s <= 3; s++ {
			if b := global[baselineKey(band, hour, d, s)]; b != nil {
				total += float64(b.Count)
			}
		}
	}
	if total == 0 {
		return 0, false
	}
	return normalizeBaselineToSpotsPerMinute(total, historyMinutes), false
}

// baselineActivityForBandAllSlots returns the expected spots/minute for a
// band at every 30-minute UTC slot (length-48 array). The accompanying
// boolean slice marks per-slot whether the grid-cluster baseline was used;
// when false for a slot, the value is from the global fallback or no data.
//
// Per-slot fallback is independent: a slot with a non-zero cluster count
// uses the cluster baseline; a slot with no cluster rows falls back to global
// for that slot only.
func baselineActivityForBandAllSlots(global, clusterBuckets map[string]*baselineBucket, operatorCluster string, band string, historyMinutes, clusterHistoryMinutes int) ([]float64, []bool) {
	rates := make([]float64, SlotsOfDay)
	usedCluster := make([]bool, SlotsOfDay)
	for slot := 0; slot < SlotsOfDay; slot++ {
		if operatorCluster != "" {
			clusterTotal := 0.0
			for d := 0; d <= 4; d++ {
				for s := 0; s <= 3; s++ {
					if b := clusterBuckets[baselineClusterKey(operatorCluster, band, slot, d, s)]; b != nil {
						clusterTotal += float64(b.Count)
					}
				}
			}
			if clusterTotal > 0 {
				rates[slot] = normalizeBaselineToSpotsPerMinute(clusterTotal, clusterHistoryMinutes)
				usedCluster[slot] = true
				continue
			}
		}
		globalTotal := 0.0
		for d := 0; d <= 4; d++ {
			for s := 0; s <= 3; s++ {
				if b := global[baselineKey(band, slot, d, s)]; b != nil {
					globalTotal += float64(b.Count)
				}
			}
		}
		if globalTotal > 0 {
			rates[slot] = normalizeBaselineToSpotsPerMinute(globalTotal, historyMinutes)
		}
	}
	return rates, usedCluster
}

// liveHistoryCompleteSince is the earliest time hub.history is known to hold
// every ingested spot: process start, or the start of the startup backfill
// window when that succeeded (main.go). Without it, the first hour after a
// restart that couldn't backfill would compare a partial live count against
// a full-span expectation and read every band low. 0 = no constraint.
var liveHistoryCompleteSince atomic.Int64

// liveHistoryGapStart/End bound the hole a restart leaves in hub.history when
// the startup backfill did land: from the newest backfilled spot to the moment
// ingest resumed (downtime, the old process's unflushed tail, startup work).
// Live counts over a window containing it are compared against an
// expectation that skips the same interval. 0/0 = no gap.
var liveHistoryGapStart, liveHistoryGapEnd atomic.Int64

// liveSegments splits [start, end) around the recorded history gap: one or
// two intervals over which hub.history is complete.
func liveSegments(start, end int64) [][2]int64 {
	gs, ge := liveHistoryGapStart.Load(), liveHistoryGapEnd.Load()
	if ge <= gs || ge <= start || gs >= end {
		return [][2]int64{{start, end}}
	}
	segs := make([][2]int64, 0, 2)
	if gs > start {
		segs = append(segs, [2]int64{start, gs})
	}
	if ge < end {
		segs = append(segs, [2]int64{ge, end})
	}
	return segs
}

// feedsClusterBaseline reports whether m is one of the spots Observe writes
// into the cluster baseline (PSKReporter FT8/FT4). RBN and
// WSPR share hub.history but never reach Observe — excluded by source, not
// just by mode, since an RBN digital feed can carry FT8.
func feedsClusterBaseline(m MQTTMessage) bool {
	return sourceFeedsClusterBaseline(m.Source)
}

func sourceFeedsClusterBaseline(source string) bool {
	return source != "rbn" && source != "wspr"
}

// liveRateWindowMinutes is the span a live rate can cover: the requested
// window, capped at the in-memory history retention that Evaluate's history
// argument is drawn from.
func liveRateWindowMinutes(minutes int) int {
	if minutes < 1 {
		minutes = 1
	}
	if liveHistoryRetentionMinutes > 0 && minutes > liveHistoryRetentionMinutes {
		return liveHistoryRetentionMinutes
	}
	return minutes
}

// clusterEndCount returns how many ends of m (0–2) lie in the cluster
// anchored at grid coordinates (ax, ay). Mirrors Observe's cluster write:
// both locators must be present, and each end in the cluster counts once, so
// a path with both ends inside counts twice — exactly as the baseline does.
func clusterEndCount(m MQTTMessage, ax, ay int) int {
	sl := strings.TrimSpace(m.SL)
	rl := strings.TrimSpace(m.RL)
	if sl == "" || rl == "" {
		return 0
	}
	n := 0
	if maidenhead.InCluster(sl, ax, ay) { // case-insensitive, no upper-cased copy
		n++
	}
	if maidenhead.InCluster(rl, ax, ay) {
		n++
	}
	return n
}

func sumBucketCounts(buckets map[string]*baselineBucket) float64 {
	total := 0.0
	for _, b := range buckets {
		if b != nil && b.Count > 0 {
			total += float64(b.Count)
		}
	}
	return total
}

// clusterPairsFromBuckets is the in-memory counterpart of the cluster pairs the
// store path reads: one pair per non-empty (distance, snr) tier bucket.
func clusterPairsFromBuckets(clusterBuckets map[string]*baselineBucket, operatorCluster, band string, slot int) []baselinePair {
	if operatorCluster == "" {
		return nil
	}
	var pairs []baselinePair
	for d := 0; d <= 4; d++ {
		for s := 0; s <= 3; s++ {
			if b := clusterBuckets[baselineClusterKey(operatorCluster, band, slot, d, s)]; b != nil && b.Count > 0 {
				pairs = append(pairs, baselinePair{DistanceTier: d, SnrTier: s, Count: b.Count})
			}
		}
	}
	return pairs
}

// expectedClusterCount integrates the per-slot baseline rate (spots/min) over
// [start, end), splitting at 30-min UTC slot boundaries, so a window that
// straddles slots is compared against each slot's own normal rather than the
// current slot's. ok=false unless every overlapped slot has a cluster
// baseline: a global fallback is a different population and can't be compared
// with the regional live count.
func expectedClusterCount(ratesBySlot []float64, usedCluster []bool, start, end int64) (float64, bool) {
	if len(ratesBySlot) != SlotsOfDay || len(usedCluster) != SlotsOfDay || end <= start {
		return 0, false
	}
	total := 0.0
	for t := start; t < end; {
		segEnd := slotSegmentEnd(t, end)
		slot := utcSlotOfDay(t)
		if !usedCluster[slot] {
			return 0, false
		}
		total += ratesBySlot[slot] * float64(segEnd-t) / 60.0
		t = segEnd
	}
	return total, true
}

// baselineCountForRate inverts normalizeBaselineToSpotsPerMinute: the raw
// per-slot bucket count behind a baseline rate.
func baselineCountForRate(rate float64, historyMinutes int) float64 {
	historyDays := float64(historyMinutes) / float64(24*60)
	if historyDays < 1 {
		historyDays = 1
	}
	return rate * historyDays * 30.0
}

func classifyActivityLevel(observed, expected float64) string {
	if expected <= 0 {
		return activityLevelNoBaseline
	}
	if math.Max(observed, expected) < activityLevelMinSample {
		return activityLevelLowSample
	}
	// Classify on the ratio as published (2 decimals), so the level and the
	// number shown next to it never disagree at a threshold.
	ratio := round2(observed / expected)
	switch {
	case ratio >= activityLevelUpRatio:
		return activityLevelAbove
	case ratio <= activityLevelDownRatio:
		return activityLevelBelow
	}
	return activityLevelNormal
}

// activityLevelHasRatio reports whether a level rests on enough evidence for
// its ratio to drive anything (score, hot bands); low_sample and no_baseline
// don't.
func activityLevelHasRatio(level string) bool {
	return level == activityLevelAbove || level == activityLevelNormal || level == activityLevelBelow
}

func classifyReachLevel(ratio float64) string {
	switch {
	case ratio >= reachLevelRatio:
		return "longer"
	case ratio <= 1/reachLevelRatio:
		return "shorter"
	}
	return "typical"
}

// snrTierMaxDb is the highest SNR (dB) a report in the given snrTierFromDb
// tier can carry.
func snrTierMaxDb(tier int) int {
	switch tier {
	case 0:
		return -16
	case 1:
		return -9
	case 2:
		return -2
	}
	return math.MaxInt32
}

// reachBaselineP90 is the cluster baseline's p90 path length (tier-
// interpolated) over the live span [start, end): each overlapped slot's
// distance distribution weighted by the spots it is expected to contribute
// (rate × overlap), so a live hour straddling three slots — e.g. across the
// grey line — isn't judged against the current slot alone. Only tiers that
// can hold reports at or above cwMinDb count: the live side drops weaker
// reports, and weak reports skew long-haul, so an unfiltered baseline would
// read every band as "shorter". Exact for the default -15 dB floor (tier 0 is
// ≤ -16 dB); coarser floors keep the whole straddling tier. ok=false when any
// overlapped slot lacks cluster pairs; support is the raw count behind it.
func reachBaselineP90(pairsForSlot func(slot int) []baselinePair, ratesBySlot []float64, start, end int64, cwMinDb int) (p90 float64, support int64, ok bool) {
	if len(ratesBySlot) != SlotsOfDay || end <= start {
		return 0, 0, false
	}
	var mix [5]float64
	for t := start; t < end; {
		segEnd := slotSegmentEnd(t, end)
		slot := utcSlotOfDay(t)
		var tiers [5]int64
		var slotTotal, slotAll int64
		for _, p := range pairsForSlot(slot) {
			if p.DistanceTier < 0 || p.DistanceTier > 4 || !plausibleBaselinePair(p) {
				continue
			}
			slotAll += p.Count
			if snrTierMaxDb(p.SnrTier) < cwMinDb {
				continue
			}
			tiers[p.DistanceTier] += p.Count
			slotTotal += p.Count
		}
		if slotTotal == 0 {
			return 0, 0, false
		}
		// The slot's expected spots above the floor: its all-SNR rate × the
		// share of its reports that clear the floor.
		weight := ratesBySlot[slot] * float64(segEnd-t) / 60.0 * float64(slotTotal) / float64(slotAll)
		for d := range tiers {
			mix[d] += weight * float64(tiers[d]) / float64(slotTotal)
		}
		support += slotTotal
		t = segEnd
	}
	return p90FromTierWeights(mix), support, true
}

// slotSegmentEnd returns the end of the 30-min UTC slot containing t, capped
// at end.
func slotSegmentEnd(t, end int64) int64 {
	const slotSec = 1800
	segEnd := t - ((t%slotSec)+slotSec)%slotSec + slotSec
	if segEnd > end {
		return end
	}
	return segEnd
}

// tieredP90 is the live p90 path length on the same tier interpolation the
// baseline uses, so the two sides of the reach ratio are comparable.
func tieredP90(distancesKm []float64) float64 {
	var tiers [5]int64
	for _, d := range distancesKm {
		tiers[distanceTierFromKm(d)]++
	}
	return p90FromTierCounts(tiers)
}

// normalizeBaselineToSpotsPerMinute converts a raw cumulative bucket count
// into an expected spots/minute rate. Each slot_of_day is a 30-minute window
// that repeats once per UTC day, so the denominator is historyDays × 30 min.
//
// historyMinutes <= 0 means the baseline accumulation span is unknown. In that
// case return 0 so callers treat the baseline as unavailable, rather than
// dividing by a 1-day floor — which, when the true span was actually months,
// inflated the baseline by ~that many days and both emptied the activity chart
// (baseline dwarfs the live bars) and tanked the per-band scores.
func normalizeBaselineToSpotsPerMinute(totalCount float64, historyMinutes int) float64 {
	if historyMinutes <= 0 {
		return 0
	}
	historyDays := float64(historyMinutes) / float64(24*60)
	if historyDays < 1 {
		historyDays = 1
	}
	return totalCount / (historyDays * 30.0)
}

// distanceTierBounds returns the lower/upper km bound for a distance tier.
// Tier 4 is unbounded above; we cap it at 12000 km so p90 interpolation
// produces a usable number (~ slightly past the antipodal half-circle).
func distanceTierBounds(tier int) (lo, hi float64) {
	switch tier {
	case 0:
		return 0, 500
	case 1:
		return 500, 1500
	case 2:
		return 1500, 3000
	case 3:
		return 3000, 7000
	default:
		return 7000, 12000
	}
}

// p90FromTierCounts is the 90th-percentile path length of a distance-tier
// histogram: tier counts become a piecewise-uniform distribution over each
// tier's [lo, hi] bound and the p90 is interpolated within the tier where the
// cumulative weight crosses 0.9 of the total.
func p90FromTierCounts(tierCounts [5]int64) float64 {
	var weights [5]float64
	for d, c := range tierCounts {
		weights[d] = float64(c)
	}
	return p90FromTierWeights(weights)
}

// p90FromTierWeights is p90FromTierCounts over non-integer tier weights (a
// mixture of per-slot distributions).
func p90FromTierWeights(tierWeights [5]float64) float64 {
	total := 0.0
	for _, w := range tierWeights {
		if w > 0 {
			total += w
		}
	}
	if total <= 0 {
		return 0
	}
	q90 := 0.9 * total
	cum := 0.0
	for d := 0; d < 5; d++ {
		c := tierWeights[d]
		if c <= 0 {
			continue
		}
		if cum+c >= q90 {
			lo, hi := distanceTierBounds(d)
			frac := (q90 - cum) / c
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			return lo + frac*(hi-lo)
		}
		cum += c
	}
	// Numerically: cumulative reached 1.0 without crossing 0.9 — last
	// non-empty tier owns p90. Return its upper bound.
	for d := 4; d >= 0; d-- {
		if tierWeights[d] > 0 {
			_, hi := distanceTierBounds(d)
			return hi
		}
	}
	return 0
}

// baselineSupportForBand returns the total baseline bucket support for a band
// at the given slot, using a two-tier fallback: grid-cluster → global.
func baselineSupportForBand(global, clusterBuckets map[string]*baselineBucket, operatorCluster string, band string, hour int) int64 {
	if operatorCluster != "" {
		var support int64
		for d := 0; d <= 4; d++ {
			for s := 0; s <= 3; s++ {
				if b := clusterBuckets[baselineClusterKey(operatorCluster, band, hour, d, s)]; b != nil {
					support += b.Count
				}
			}
		}
		if support > 0 {
			return support
		}
	}
	var support int64
	for d := 0; d <= 4; d++ {
		for s := 0; s <= 3; s++ {
			if b := global[baselineKey(band, hour, d, s)]; b != nil {
				support += b.Count
			}
		}
	}
	return support
}

func utcSlotOfDay(ts int64) int {
	t := time.Unix(ts, 0).UTC()
	return t.Hour()*2 + t.Minute()/30
}

// utcDayIndex floors a unix timestamp to a day number (negative-safe).
func utcDayIndex(ts int64) int64 {
	const secPerDay = int64(24 * 60 * 60)
	if ts >= 0 {
		return ts / secPerDay
	}
	return (ts - (secPerDay - 1)) / secPerDay
}

// unknownSource4 is the sentinel for a missing/short source locator. Used by
// dx_raw_spots persistence and dx_region_baseline_daily keying — the
// baseline buckets no longer carry source4 since v6.
const unknownSource4 = "----"

// normalizeSource4 returns the 4-character square of a locator, upper-cased,
// or unknownSource4 when it is not a Maidenhead locator. The check also keeps
// l[:4] from cutting a multibyte character: Postgres rejects the broken UTF-8
// and with it the whole flush batch.
// Used by raw-spot ingest and the region baseline; NOT used by the
// baseline_global/target aggregates anymore.
func normalizeSource4(locator string) string {
	l := strings.ToUpper(strings.TrimSpace(locator))
	if !maidenhead.IsLocator(l) {
		return unknownSource4
	}
	return l[:4]
}

func normalizeBand(raw string) string {
	b := strings.ToLower(strings.TrimSpace(raw))
	if b == "" {
		return ""
	}
	if strings.HasSuffix(b, "m") {
		return b
	}
	return b + "m"
}

// bandsInScope is the set of amateur bands HorstReporter analyses (160m–2m).
// The PSKReporter feed occasionally carry microwave spots (13cm, 23cm,
// 70cm, …) whose band strings also end in "m", so normalizeBand passes them
// through. Trend/hot-band analysis must gate on this set explicitly, otherwise
// it surfaces out-of-scope bands like "13cm rising".
var bandsInScope = map[string]struct{}{
	"160m": {}, "80m": {}, "60m": {}, "40m": {}, "30m": {}, "20m": {},
	"17m": {}, "15m": {}, "12m": {}, "10m": {}, "6m": {}, "4m": {}, "2m": {},
}

// bandInScope reports whether a normalized band is one HorstReporter analyses.
func bandInScope(band string) bool {
	return inScopeBandIndex(band) >= 0
}

// inScopeBandNames lists the in-scope bands in propIntelBandOrder's order;
// inScopeBandIndex is its inverse (-1 for anything else). A switch instead of
// a map lookup: this is called for every message of every window scan.
var inScopeBandNames = [...]string{"160m", "80m", "60m", "40m", "30m", "20m", "17m", "15m", "12m", "10m", "6m", "4m", "2m"}

func inScopeBandIndex(band string) int {
	switch band {
	case "160m":
		return 0
	case "80m":
		return 1
	case "60m":
		return 2
	case "40m":
		return 3
	case "30m":
		return 4
	case "20m":
		return 5
	case "17m":
		return 6
	case "15m":
		return 7
	case "12m":
		return 8
	case "10m":
		return 9
	case "6m":
		return 10
	case "4m":
		return 11
	case "2m":
		return 12
	}
	return -1
}

// feedBandIndex is inScopeBandIndex(normalizeBand(raw)) (-1 when the band is
// empty or out of scope) without normalizing in the common case: the feeds
// already send "20m".
func feedBandIndex(raw string) int {
	if i := inScopeBandIndex(raw); i >= 0 {
		return i
	}
	return inScopeBandIndex(normalizeBand(raw))
}

func baselineKey(band string, slotOfDay, distanceTier, snrTier int) string {
	return band + "|" + itoa(slotOfDay) + "|" + itoa(distanceTier) + "|" + itoa(snrTier)
}

// appendBaselineKey appends the same "band|slot|dist|snr" key to buf without
// allocating. The result is for map lookups only — clone before retaining
// (see observeBucket).
func appendBaselineKey(buf []byte, band string, slotOfDay, distanceTier, snrTier int) []byte {
	buf = append(buf, band...)
	buf = append(buf, '|')
	buf = strconv.AppendInt(buf, int64(slotOfDay), 10)
	buf = append(buf, '|')
	buf = strconv.AppendInt(buf, int64(distanceTier), 10)
	buf = append(buf, '|')
	return strconv.AppendInt(buf, int64(snrTier), 10)
}

// stackString reinterprets buf as a string without allocating. The result is
// valid only until buf is reused; callers must clone before retaining it
// (e.g. as a map key). buf must be non-empty.
func stackString(buf []byte) string {
	return unsafe.String(&buf[0], len(buf))
}

// baselineClusterKey keys a grid-cluster baseline bucket: the 6×6 cluster
// anchor locator (e.g. "JN68") prepended to the standard 4-dimension base
// key. This is the middle tier of the cluster → global fallback: when the
// operator's own station history is too thin to score against, the cluster
// tier gives a baseline scoped to their part of the world.
func baselineClusterKey(anchor string, band string, slotOfDay, distanceTier, snrTier int) string {
	return anchor + "|" + baselineKey(band, slotOfDay, distanceTier, snrTier)
}

func baselineClusterKeyFromBase(anchor, baseKey string) string {
	return anchor + "|" + baseKey
}

// normalizeQTHToken uppercases and trims a QTH token without collapsing
// locators to a block. It is the identity normalization for the QTH param
// (callsigns and locators pass through as-is); the cluster derivation
// (maidenhead.ClusterAnchor) is a separate step.
func normalizeQTHToken(t string) string {
	return strings.ToUpper(strings.TrimSpace(t))
}

func snrTierFromDb(db int) int {
	switch {
	case db <= -16:
		return 0
	case db <= -9:
		return 1
	case db <= -2:
		return 2
	default:
		return 3
	}
}

func distanceTierForLocators(a, b string) int {
	km := distanceKmForLocators(a, b)
	return distanceTierFromKm(km)
}

func distanceTierFromKm(km float64) int {
	switch {
	case km < 500:
		return 0
	case km < 1500:
		return 1
	case km < 3000:
		return 2
	case km < 7000:
		return 3
	default:
		return 4
	}
}

func distanceKmForLocators(a, b string) float64 {
	la1, lo1 := maidenhead.ToLatLng(strings.ToUpper(strings.TrimSpace(a)))
	la2, lo2 := maidenhead.ToLatLng(strings.ToUpper(strings.TrimSpace(b)))
	if (la1 == 0 && lo1 == 0) || (la2 == 0 && lo2 == 0) {
		return 0
	}
	return haversineKm(la1, lo1, la2, lo2)
}

func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	toRad := math.Pi / 180.0
	dLat := (lat2 - lat1) * toRad
	dLon := (lon2 - lon1) * toRad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*toRad)*math.Cos(lat2*toRad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return r * c
}

func bearingDirection(lat1, lon1, lat2, lon2 float64) string {
	deg := bearingDegrees(lat1, lon1, lat2, lon2)
	if deg < 0 {
		deg += 360
	}
	sectors := []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}
	idx := int(math.Round(deg/45.0)) % 8
	return sectors[idx]
}

func bearingDegrees(lat1, lon1, lat2, lon2 float64) float64 {
	toRad := math.Pi / 180.0
	phi1 := lat1 * toRad
	phi2 := lat2 * toRad
	lambda1 := lon1 * toRad
	lambda2 := lon2 * toRad
	y := math.Sin(lambda2-lambda1) * math.Cos(phi2)
	x := math.Cos(phi1)*math.Sin(phi2) - math.Sin(phi1)*math.Cos(phi2)*math.Cos(lambda2-lambda1)
	brng := math.Atan2(y, x) * (180.0 / math.Pi)
	for brng < 0 {
		brng += 360
	}
	for brng >= 360 {
		brng -= 360
	}
	return brng
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

func average(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func percentileFloat(in []float64, p float64) float64 {
	return percentileSortedFloat(sortedFloats(in), p)
}

func sortedFloats(in []float64) []float64 {
	cp := append([]float64(nil), in...)
	sort.Float64s(cp)
	return cp
}

// percentileSortedFloat is percentileFloat over an already sorted slice.
func percentileSortedFloat(cp []float64, p float64) float64 {
	if len(cp) == 0 {
		return 0
	}
	if p <= 0 {
		return cp[0]
	}
	if p >= 1 {
		return cp[len(cp)-1]
	}
	idx := int(math.Ceil(float64(len(cp))*p)) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func percentileInt(in []int, p float64) float64 {
	return percentileSortedInt(sortedInts(in), p)
}

func sortedInts(in []int) []int {
	cp := append([]int(nil), in...)
	sort.Ints(cp)
	return cp
}

// percentileSortedInt is percentileInt over an already sorted slice.
func percentileSortedInt(cp []int, p float64) float64 {
	if len(cp) == 0 {
		return 0
	}
	if p <= 0 {
		return float64(cp[0])
	}
	if p >= 1 {
		return float64(cp[len(cp)-1])
	}
	idx := int(math.Ceil(float64(len(cp))*p)) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return float64(cp[idx])
}

func maxFloat(in []float64) float64 {
	if len(in) == 0 {
		return 0
	}
	m := in[0]
	for _, v := range in[1:] {
		if v > m {
			m = v
		}
	}
	return m
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func itoa(v int) string {
	return strconvItoa(v)
}

func strconvItoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := false
	if v < 0 {
		neg = true
		v = -v
	}
	buf := [20]byte{}
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + (v % 10))
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
