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

func TestPollGeomag(t *testing.T) {
	savedURL, saved := geomagURL, geomagLatest.Load()
	t.Cleanup(func() { geomagURL = savedURL; geomagLatest.Store(saved) })
	geomagLatest.Store(nil)
	status := map[string]int{"Kp": 200, "Hp30": 200}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index := r.URL.Query().Get("index")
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
