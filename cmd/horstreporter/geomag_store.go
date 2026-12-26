package main

import (
	"context"
	"net/http"
	"time"
)

// Kp history in Postgres. The table is never pruned (about 2900 rows a year).
// GFZ corrects a value for some weeks until it is definitive, so each sync
// starts again at the oldest value that is not: that also fills the gap after a
// downtime, and on an empty table it is the backfill.

const geomagSchemaStmt = `CREATE TABLE IF NOT EXISTS geomag_kp (
	start_at BIGINT PRIMARY KEY,
	kp REAL NOT NULL,
	definitive BOOLEAN NOT NULL
);`

const (
	geomagSyncInterval = 3 * time.Hour
	geomagSyncChunkSec = 365 * 86400 // one request, far below geomagMaxBody
)

// geomagBackfillStart is where the history begins on an empty table.
var geomagBackfillStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Unix()

// geomagDay is one UTC day of Kp.
type geomagDay struct {
	Day         string  `json:"day"` // YYYY-MM-DD
	KpMax       float64 `json:"kp_max"`
	KpMean      float64 `json:"kp_mean"`
	Preliminary bool    `json:"preliminary"` // GFZ can still correct a value of this day
}

type geomagHistoryStore interface {
	// geomagSyncStart is the oldest start that can still change, 0 on an empty table.
	geomagSyncStart(ctx context.Context) (int64, error)
	upsertGeomagKp(ctx context.Context, samples []geomagSample) error
	geomagDays(ctx context.Context, from int64) ([]geomagDay, error)
}

// geomagHistory is the store, nil without Postgres. A package variable so that
// tests can replace it.
var geomagHistory = func() geomagHistoryStore {
	if dxBaseline == nil {
		return nil
	}
	dxBaseline.mu.RLock()
	defer dxBaseline.mu.RUnlock()
	if st := dxBaseline.store; st != nil {
		return st
	}
	return nil
}

func (s *dxPostgresStore) geomagSyncStart(ctx context.Context) (int64, error) {
	var start int64
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(MIN(start_at) FILTER (WHERE NOT definitive), MAX(start_at), 0) FROM geomag_kp`).Scan(&start)
	return start, err
}

func (s *dxPostgresStore) upsertGeomagKp(ctx context.Context, samples []geomagSample) error {
	starts := make([]int64, len(samples))
	values := make([]float32, len(samples))
	definitive := make([]bool, len(samples))
	for i, v := range samples {
		starts[i], values[i], definitive[i] = v.Start, float32(v.Value), v.Definitive
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO geomag_kp AS g (start_at, kp, definitive)
		SELECT * FROM unnest($1::bigint[], $2::real[], $3::boolean[])
		ON CONFLICT (start_at) DO UPDATE
		SET kp = EXCLUDED.kp, definitive = EXCLUDED.definitive
		WHERE (g.kp, g.definitive) IS DISTINCT FROM (EXCLUDED.kp, EXCLUDED.definitive)`,
		starts, values, definitive)
	return err
}

func (s *dxPostgresStore) geomagDays(ctx context.Context, from int64) ([]geomagDay, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT start_at / 86400, MAX(kp)::float8, AVG(kp)::float8, NOT BOOL_AND(definitive)
		FROM geomag_kp WHERE start_at >= $1
		GROUP BY 1 ORDER BY 1`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []geomagDay{}
	for rows.Next() {
		var day int64
		var d geomagDay
		if err := rows.Scan(&day, &d.KpMax, &d.KpMean, &d.Preliminary); err != nil {
			return nil, err
		}
		d.Day = time.Unix(day*86400, 0).UTC().Format(time.DateOnly)
		d.KpMax, d.KpMean = r1(d.KpMax), r1(d.KpMean)
		out = append(out, d)
	}
	return out, rows.Err()
}

// syncGeomag copies Kp from GFZ into the store, oldest part first, and stops at
// the first failure: the next sync then continues without a gap.
func syncGeomag(ctx context.Context, client *http.Client, store geomagHistoryStore, now int64) (int, error) {
	start, err := store.geomagSyncStart(ctx)
	if err != nil {
		return 0, err
	}
	if start == 0 {
		start = geomagBackfillStart
	}
	n := 0
	for from := start; from <= now; from += geomagSyncChunkSec {
		samples, err := fetchGeomagIndex(client, "Kp", from, min(from+geomagSyncChunkSec-1, now))
		if err != nil {
			return n, err
		}
		if len(samples) == 0 {
			continue
		}
		if err := store.upsertGeomagKp(ctx, samples); err != nil {
			return n, err
		}
		n += len(samples)
	}
	return n, nil
}

func runGeomagSync(store geomagHistoryStore) {
	client := &http.Client{Timeout: 20 * time.Second}
	for first := true; ; first = false {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		n, err := syncGeomag(ctx, client, store, time.Now().Unix())
		cancel()
		if err != nil {
			logInfo("Kp history sync failed: %v", err)
		} else if first {
			logInfo("Kp history: %d values synced", n)
		}
		time.Sleep(geomagSyncInterval)
	}
}
