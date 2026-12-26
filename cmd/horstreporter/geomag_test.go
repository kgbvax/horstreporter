package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGeomagStormAt(t *testing.T) {
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).Unix()
	h := func(hours float64) int64 { return day + int64(hours*3600) }
	kp := func(start, v float64) geomagSample { return geomagSample{Start: h(start), Value: v} }
	cases := []struct {
		name   string
		g      *geomagSeries
		now    int64
		avail  bool
		active bool
		index  string
	}{
		{"no poll yet", nil, h(12), false, false, ""},
		{"poll too old", &geomagSeries{Kp: []geomagSample{kp(3, 5.333)}, FetchedAt: h(5)}, h(12), false, false, ""},
		{"Kp 5- counts", &geomagSeries{Kp: []geomagSample{kp(3, 4.667)}, FetchedAt: h(12)}, h(12), true, true, "Kp"},
		{"Kp 4+ does not", &geomagSeries{Kp: []geomagSample{kp(3, 4.333)}, FetchedAt: h(12)}, h(12), true, false, ""},
		{"still a storm just before 24 h", &geomagSeries{Kp: []geomagSample{kp(3, 5.333)}, FetchedAt: h(29.9)}, h(29.9), true, true, "Kp"},
		{"over after 24 h", &geomagSeries{Kp: []geomagSample{kp(3, 5.333)}, FetchedAt: h(30)}, h(30), true, false, ""},
		{"Hp30 after the last Kp", &geomagSeries{Kp: []geomagSample{kp(12, 3)}, Hp30: []geomagSample{kp(15.5, 5)}, FetchedAt: h(16)}, h(16), true, true, "Hp30"},
		{"Hp30 inside a published Kp", &geomagSeries{Kp: []geomagSample{kp(12, 4)}, Hp30: []geomagSample{kp(13, 5)}, FetchedAt: h(16)}, h(16), true, false, ""},
	}
	cases = append(cases, []struct {
		name   string
		g      *geomagSeries
		now    int64
		avail  bool
		active bool
		index  string
	}{
		{"Hp30 inside a running Kp", &geomagSeries{Kp: []geomagSample{kp(21, 4.333)}, Hp30: []geomagSample{kp(21.5, 5.333)}, FetchedAt: h(22.1)}, h(22.1), true, true, "Hp30"},
		{"a running Kp at storm level", &geomagSeries{Kp: []geomagSample{kp(21, 5)}, FetchedAt: h(22.1)}, h(22.1), true, true, "Kp"},
	}...)
	if running := (&geomagSeries{Kp: []geomagSample{kp(21, 5)}, FetchedAt: h(22)}).stormAt(h(22)); running.To != h(22) {
		t.Errorf("a running interval must not end in the future: %+v", running)
	}
	for _, c := range cases {
		got := c.g.stormAt(c.now)
		if got.Available != c.avail || got.Active != c.active || got.Index != c.index {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	strongest := (&geomagSeries{Kp: []geomagSample{kp(3, 5.333), kp(6, 5)}, FetchedAt: h(12)}).stormAt(h(12))
	if strongest.Value != 5.3 || strongest.From != h(3) || strongest.To != h(6) || strongest.Until != h(33) {
		t.Errorf("the strongest interval describes the storm: %+v", strongest)
	}
}

func TestGeomagRecoveryAt(t *testing.T) {
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC).Unix()
	h := func(hours float64) int64 { return day + int64(hours*3600) }
	kp := func(start, v float64) geomagSample { return geomagSample{Start: h(start), Value: v} }
	at := func(now int64, kp ...geomagSample) *geomagRecovery {
		return (&geomagSeries{Kp: kp, FetchedAt: now}).recoveryAt(now)
	}
	const d = 24.0

	// 24 December 2026: the last interval at storm level is 18 to 21 UTC.
	december := []geomagSample{kp(12, 5.333), kp(15, 4), kp(18, 4.667), kp(21, 3)}
	if got := at(h(2*d-3)-1, december...); got != nil {
		t.Errorf("a storm is not a recovery: %+v", got)
	}
	want := geomagRecovery{Value: 5.3, Ended: h(2*d - 3), Until: h(4*d - 3), Source: geomagSource}
	for _, now := range []int64{want.Ended, want.Until - 1} {
		if got := at(now, december...); got == nil || *got != want {
			t.Errorf("ordinary storm at %d: %+v, want %+v", now, got, want)
		}
	}
	if got := at(want.Until, december...); got != nil {
		t.Errorf("after two days: %+v", got)
	}

	// Strength 7+ is ordinary, 8- is strong.
	if got := at(h(30), kp(3, 7.333)); got == nil || got.SignUntil != 0 || got.Until != h(30+2*d) {
		t.Errorf("Kp 7+: %+v", got)
	}
	if got := at(h(30), kp(3, 7.667)); got == nil || got.SignUntil != h(30+5*d) || got.Until != got.SignUntil {
		t.Errorf("Kp 8-: %+v", got)
	}
	if got := at(h(30), kp(3, 4.333)); got != nil {
		t.Errorf("Kp 4+ is no storm: %+v", got)
	}

	// Intervals with 23 hours between them are one storm: the strength of the
	// first one counts from the end of the last one.
	if got := at(h(56), kp(3, 8), kp(29, 5)); got == nil || got.Value != 8 || got.Ended != h(56) || got.Until != h(56+5*d) {
		t.Errorf("one storm: %+v", got)
	}
	// With 40 hours between them they are two storms, and each one keeps its end.
	if got := at(h(73), kp(3, 8.333), kp(46, 5)); got == nil || got.Value != 8.3 || got.Ended != h(30) || got.Until != h(30+5*d) || got.SignUntil != got.Until {
		t.Errorf("a strong storm, then an ordinary one: %+v", got)
	}
	// An ordinary storm near the end of the five days: the message goes on longer than the sign.
	late := []geomagSample{kp(3, 8.333), kp(30+4*d-27, 5)}
	if got := at(h(30+4*d), late...); got == nil || got.Value != 8.3 || got.SignUntil != h(30+5*d) || got.Until != h(30+6*d) {
		t.Errorf("message longer than the sign: %+v", got)
	}
	if got := at(h(30+5*d), late...); got == nil || got.Value != 5 || got.SignUntil != 0 || got.Until != h(30+6*d) {
		t.Errorf("only the ordinary storm is left: %+v", got)
	}

	// Without a complete Kp interval at storm level there is no recovery.
	half := &geomagSeries{Kp: []geomagSample{kp(3, 4)}, Hp30: []geomagSample{kp(6, 8)}, FetchedAt: h(31)}
	if got := half.recoveryAt(h(31)); got != nil {
		t.Errorf("a storm that only Hp30 showed: %+v", got)
	}
	if got := at(h(29), kp(3, 4), kp(27, 8)); got != nil {
		t.Errorf("a running interval: %+v", got)
	}
	if got := (&geomagSeries{Kp: december, FetchedAt: want.Ended}).recoveryAt(want.Ended + geomagMaxAgeSec + 1); got != nil {
		t.Errorf("an old series: %+v", got)
	}
	if got := (*geomagSeries)(nil).recoveryAt(h(30)); got != nil {
		t.Errorf("no series: %+v", got)
	}

	// The storm of 10 to 13 May 2024 with the published values.
	may := time.Date(2024, 5, 10, 0, 0, 0, 0, time.UTC).Unix()
	var series []geomagSample
	for i, v := range []float64{
		2.667, 2.667, 2.333, 2.0, 3.667, 7.667, 8.667, 8.667,
		9.0, 8.333, 8.333, 9.0, 8.667, 8.333, 7.667, 7.667,
		6.333, 7.0, 3.667, 4.333, 2.0, 3.0, 4.0, 6.333,
		5.333, 6.0, 3.333, 2.667, 3.333, 2.667, 2.333, 2.333,
	} {
		series = append(series, geomagSample{Start: may + int64(i)*geomagKpSec, Value: v})
	}
	ended := time.Date(2024, 5, 14, 6, 0, 0, 0, time.UTC)
	if got := at(ended.Unix(), series...); got == nil || got.Value != 9 || got.Ended != ended.Unix() || got.SignUntil != ended.AddDate(0, 0, 5).Unix() {
		t.Errorf("May 2024: %+v", got)
	}
}

func TestPollGeomag(t *testing.T) {
	savedURL, saved := geomagURL, geomagLatest.Load()
	t.Cleanup(func() { geomagURL = savedURL; geomagLatest.Store(saved) })
	geomagLatest.Store(nil)
	status := map[string]int{"Kp": 200, "Hp30": 200}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index := r.URL.Query().Get("index")
		from, _ := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
		to, _ := time.Parse(time.RFC3339, r.URL.Query().Get("end"))
		if want := map[string]time.Duration{"Kp": 16 * 24 * time.Hour, "Hp30": 30 * time.Hour}[index]; to.Sub(from) != want {
			t.Errorf("%s: asked for %v, want %v", index, to.Sub(from), want)
		}
		if s := status[index]; s != 200 {
			http.Error(w, "down", s)
			return
		}
		fmt.Fprintf(w, `{"%s":[5.333,null,-1],"datetime":["2026-12-24T03:00:00Z","2026-12-24T06:00:00Z","2026-12-24T09:00:00Z"],"meta":{}%s}`, index, map[string]string{"Kp": `,"status":["def","pre","pre"]`}[index])
	}))
	defer srv.Close()
	geomagURL = srv.URL

	if err := pollGeomag(srv.Client(), 1000); err != nil {
		t.Fatal(err)
	}
	g := geomagLatest.Load()
	if len(g.Kp) != 1 || g.Kp[0].Value != 5.333 || len(g.Hp30) != 1 || g.FetchedAt != 1000 {
		t.Fatalf("series %+v", g)
	}
	if !g.Kp[0].Definitive || g.Hp30[0].Definitive {
		t.Errorf("only Kp has a status: %+v", g)
	}
	status["Hp30"] = 503
	if err := pollGeomag(srv.Client(), 2000); err == nil {
		t.Error("a failed Hp30 read must be reported")
	}
	if g := geomagLatest.Load(); g.FetchedAt != 2000 || len(g.Kp) != 1 || len(g.Hp30) != 1 {
		t.Errorf("a failed Hp30 read keeps the new Kp and the old Hp30: %+v", g)
	}
	status["Kp"] = 503
	if err := pollGeomag(srv.Client(), 3000); err == nil {
		t.Error("a failed Kp read must be reported")
	}
	if g := geomagLatest.Load(); g.FetchedAt != 2000 {
		t.Errorf("a failed poll keeps the old series: %+v", g)
	}
}
