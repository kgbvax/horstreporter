package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type fakeGeomagStore struct {
	start int64
	rows  []geomagSample
	days  []geomagDay
	from  int64
	err   error
}

func (f *fakeGeomagStore) geomagSyncStart(context.Context) (int64, error) { return f.start, f.err }
func (f *fakeGeomagStore) upsertGeomagKp(_ context.Context, s []geomagSample) error {
	f.rows = append(f.rows, s...)
	return nil
}
func (f *fakeGeomagStore) geomagDays(_ context.Context, from int64) ([]geomagDay, error) {
	f.from = from
	return f.days, f.err
}

// fakeGFZ answers one definitive value at the start of each asked range and
// fails from request failAt on (0 = never).
func fakeGFZ(t *testing.T, failAt int) (*http.Client, *[][2]string) {
	t.Helper()
	asked := &[][2]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		*asked = append(*asked, [2]string{q.Get("start"), q.Get("end")})
		if failAt > 0 && len(*asked) >= failAt {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"Kp":[2.667],"datetime":[%q],"status":["def"]}`, q.Get("start"))
	}))
	saved := geomagURL
	geomagURL = srv.URL
	t.Cleanup(func() { geomagURL = saved; srv.Close() })
	return srv.Client(), asked
}

func TestSyncGeomag(t *testing.T) {
	at := func(y, m, d int) int64 { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Unix() }
	ctx := context.Background()

	client, asked := fakeGFZ(t, 0)
	st := &fakeGeomagStore{}
	if n, err := syncGeomag(ctx, client, st, at(2026, 12, 26)); err != nil || n != 1 {
		t.Fatalf("backfill: %d, %v", n, err)
	}
	if len(*asked) != 1 || (*asked)[0] != [2]string{"2026-01-01T00:00:00Z", "2026-12-26T00:00:00Z"} {
		t.Errorf("an empty table loads all since January 2026: %v", *asked)
	}
	if !st.rows[0].Definitive || st.rows[0].Start != at(2026, 1, 1) {
		t.Errorf("row %+v", st.rows[0])
	}

	client, asked = fakeGFZ(t, 0)
	if _, err := syncGeomag(ctx, client, &fakeGeomagStore{start: at(2026, 11, 1)}, at(2026, 12, 26)); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 1 || (*asked)[0][0] != "2026-11-01T00:00:00Z" {
		t.Errorf("a sync starts at the oldest value that can change: %v", *asked)
	}

	client, asked = fakeGFZ(t, 2)
	st = &fakeGeomagStore{}
	n, err := syncGeomag(ctx, client, st, at(2028, 6, 1))
	if err == nil || n != 1 || len(st.rows) != 1 || len(*asked) != 2 {
		t.Errorf("the sync stops at the first failed part: n=%d err=%v asked=%v", n, err, *asked)
	}
	if len(*asked) == 2 && (*asked)[1][0] != "2027-01-01T00:00:00Z" {
		t.Errorf("parts follow each other without a gap: %v", *asked)
	}
	if _, err := syncGeomag(ctx, client, &fakeGeomagStore{err: errors.New("db")}, at(2026, 2, 1)); err == nil {
		t.Error("a store error must be reported")
	}
}

func TestGeomagAnswer(t *testing.T) {
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).Unix()
	h := func(hours float64) int64 { return day + int64(hours*3600) }
	for v, want := range map[float64]string{0: "quiet", 2.333: "quiet", 2.667: "unsettled", 3.667: "active", 4.333: "active", 4.667: "storm", 9: "storm"} {
		if got := geomagLevel(v); got != want {
			t.Errorf("level of %v = %s, want %s", v, got, want)
		}
	}
	if a := (*geomagSeries)(nil).answerAt(h(1)); a.Available || a.Kp != nil || a.FetchedAt != 0 {
		t.Errorf("no poll yet: %+v", a)
	}
	g := &geomagSeries{FetchedAt: h(31), Hp30: []geomagSample{{Start: h(30.5), Value: 4}}}
	for i := 0.0; i <= 11; i++ { // the last one starts at 33:00, after now
		g.Kp = append(g.Kp, geomagSample{Start: h(i * 3), Value: i / 3, Definitive: i < 5})
	}
	a := g.answerAt(h(31))
	if !a.Available || a.Kp == nil || a.Kp.From != h(30) || a.Kp.To != h(33) || a.Kp.Value != 3.3 || a.Kp.Level != "unsettled" || !a.Kp.Preliminary {
		t.Fatalf("current value: %+v", a.Kp)
	}
	if len(a.Recent) != 8 || a.Recent[0].From != h(9) || a.Recent[0].Preliminary || !a.Recent[7].Preliminary {
		t.Errorf("recent: %+v", a.Recent)
	}
	if a.Hp30 == nil || a.Hp30.Value != 4 || a.Hp30.Level != "active" {
		t.Errorf("hp30: %+v", a.Hp30)
	}
	if old := g.answerAt(h(38)); old.Available || old.Kp != nil || old.Recent != nil {
		t.Errorf("a poll older than 6 hours: %+v", old)
	}
	late := &geomagSeries{FetchedAt: h(31), Kp: []geomagSample{{Start: h(3), Value: 2}}}
	if a := late.answerAt(h(31)); a.Available || a.Kp != nil {
		t.Errorf("a fresh poll with only old values: %+v", a)
	}
}

func TestGeomagHandlerDays(t *testing.T) {
	savedHistory, savedLatest := geomagHistory, geomagLatest.Load()
	t.Cleanup(func() { geomagHistory = savedHistory; geomagLatest.Store(savedLatest) })
	geomagLatest.Store(nil)
	get := func(target string) (int, geomagResponse) {
		rec := httptest.NewRecorder()
		geomagHandler(rec, httptest.NewRequest(http.MethodGet, target, nil))
		var out geomagResponse
		if rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, out
	}
	for _, bad := range []string{"0", "401", "-1", "x"} {
		if code, _ := get("/api/geomag?days=" + bad); code != 400 {
			t.Errorf("days=%s: HTTP %d", bad, code)
		}
	}
	geomagHistory = func() geomagHistoryStore { return nil }
	if _, out := get("/api/geomag?days=2"); !out.DaysUnavailable || out.Days != nil {
		t.Errorf("without a store: %+v", out)
	}
	st := &fakeGeomagStore{days: []geomagDay{{Day: "2026-12-24", KpMax: 6}}}
	geomagHistory = func() geomagHistoryStore { return st }
	if _, out := get("/api/geomag"); out.DaysUnavailable || out.Days != nil || st.from != 0 {
		t.Errorf("without days the store is not read: %+v", out)
	}
	_, out := get("/api/geomag?days=2")
	if len(out.Days) != 1 || out.DaysUnavailable || st.from%86400 != 0 {
		t.Errorf("days: %+v from %d", out, st.from)
	}
	if age := time.Now().Unix() - st.from; age < 86400 || age > 2*86400 {
		t.Errorf("two days are today and yesterday, read from %d s ago", age)
	}
	st.err = errors.New("db")
	if code, out := get("/api/geomag?days=2"); code != 200 || !out.DaysUnavailable {
		t.Errorf("a failed read: %d %+v", code, out)
	}
}

// TestGeomagAgainstPostgres runs the real SQL on a scratch database:
// HORST_TEST_POSTGRES_DSN=postgres://... go test -run GeomagAgainstPostgres
func TestGeomagAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("HORST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set HORST_TEST_POSTGRES_DSN to a scratch database")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "DROP TABLE IF EXISTS geomag_kp; "+geomagSchemaStmt); err != nil {
		t.Fatal(err)
	}
	s := &dxPostgresStore{pool: pool}
	start := func(want int64) {
		t.Helper()
		if got, err := s.geomagSyncStart(ctx); err != nil || got != want {
			t.Errorf("sync start %d, %v, want %d", got, err, want)
		}
	}
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).Unix()
	start(0)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.upsertGeomagKp(ctx, []geomagSample{{day - 10800, 1, true}, {day, 2, false}, {day + 10800, 6, false}}))
	start(day)
	must(s.upsertGeomagKp(ctx, []geomagSample{{day, 3, true}, {day + 10800, 5.667, true}}))
	start(day + 10800) // all definitive: go on from the newest
	days, err := s.geomagDays(ctx, day)
	must(err)
	if len(days) != 1 || days[0] != (geomagDay{Day: "2026-12-24", KpMax: 5.7, KpMean: 4.3}) {
		t.Errorf("days %+v", days)
	}
	if days, err = s.geomagDays(ctx, day-86400); err != nil || len(days) != 2 {
		t.Errorf("two days: %+v, %v", days, err)
	}
}
