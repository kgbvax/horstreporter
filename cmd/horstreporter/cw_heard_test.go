package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// Distances from JO32: JO31 111 km, JO62 406 km, JN49 362 km, JN58 527 km,
// JN88 834 km. FN42 and FM19 are in North America.

func getCWHeard(query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	cwHeardHandler(rec, httptest.NewRequest(http.MethodGet, "/api/cw_heard?"+query, nil))
	return rec
}

func cwHeardAnswer(t *testing.T, query string) cwHeardResponse {
	t.Helper()
	rec := getCWHeard(query)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out cwHeardResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// cwHeardScene is an index with complete data and an empty receiver list.
func cwHeardScene(t *testing.T) (*rbnHeardIndex, int64) {
	t.Helper()
	x, now := withRBNHeard(t), time.Now().Unix()
	x.linkUp(now - 3600)
	return x, now
}

// listen makes a receiver online on the status page that reported another CW
// station on the band two days ago. It hears nothing now.
func listen(x *rbnHeardIndex, now int64, band string, receivers ...[2]string) {
	list := map[string]rbnSkimmer{}
	for call, s := range rbnSkimmers.list {
		list[call] = s
	}
	for _, r := range receivers {
		list[r[0]] = rbnSkimmer{loc: r[1], online: true}
		x.learn([]rbnBandSeen{{r[0] + "-#", band, now - 2*24*3600}})
	}
	rbnSkimmers.set(list, now)
}

// Receivers near the operator are active, and only receivers in North America
// report the station.
func TestCWHeardOnlyFarAway(t *testing.T) {
	x, now := cwHeardScene(t)
	for _, r := range [][2]string{{"DK0TE-#", "JO31"}, {"DL1AAA-#", "JO62"}, {"DL2BBB-#", "JN49"}} {
		x.observe(cwReport(now-60, r[0], r[1], "K9NEAR", "20m", 12))
	}
	x.observe(cwReport(now-120, "K1TTT-#", "FN42", "K1ABC", "20m", 25))
	x.observe(cwReport(now-300, "W3LPL-#", "FM19", "K1ABC", "20m", 30))

	out := cwHeardAnswer(t, "qth=JO32&calls=K1ABC:20m,K9NEAR:20m")
	s := out.Stations[0]
	if s.Audibility != "far_only" || s.Reason != "" || s.Near != nil || !slices.Equal(s.HeardCalls, []string{"K1ABC"}) {
		t.Fatalf("station %+v", s)
	}
	if s.AgeSec == nil || *s.AgeSec < 120 || *s.AgeSec > 125 {
		t.Errorf("age %v, want the newest report", s.AgeSec)
	}
	if want := []cwHeardBand{{"20m", 500, 3}}; !slices.Equal(out.Bands, want) {
		t.Errorf("bands %+v, want %+v", out.Bands, want)
	}
	if out.Version != 1 || out.QTH != "JO32" || out.WindowMinutes != 30 || !out.DataComplete || out.GeneratedAt < now {
		t.Errorf("envelope %+v", out)
	}
	if out.Stations[1].Audibility != "near" {
		t.Errorf("station of the near receivers: %+v", out.Stations[1])
	}
}

// No receiver within 1000 km is active on the band.
func TestCWHeardNoActiveReceiver(t *testing.T) {
	x, now := cwHeardScene(t)
	listen(x, now, "40m", [2]string{"DK0TE", "JO31"}, [2]string{"DL1AAA", "JO62"}, [2]string{"DL2BBB", "JN49"})
	x.observe(cwReport(now-60, "K1TTT-#", "FN42", "K1ABC", "20m", 25))
	out := cwHeardAnswer(t, "qth=JO32&calls=K1ABC:20m")
	if s := out.Stations[0]; s.Audibility != "unknown" || s.Reason != "too_few_receivers" || s.AgeSec == nil {
		t.Fatalf("station %+v", s)
	}
	if want := []cwHeardBand{{"20m", 1000, 0}}; !slices.Equal(out.Bands, want) {
		t.Errorf("bands %+v, want %+v", out.Bands, want)
	}
}

// 10 m is closed at the operator: three near receivers cover the band and are
// online, but they hear nothing.
func TestCWHeardClosedBand(t *testing.T) {
	x, now := cwHeardScene(t)
	listen(x, now, "10m", [2]string{"DK0TE", "JO31"}, [2]string{"DL1AAA", "JO62"}, [2]string{"DL2BBB", "JN49"})
	x.observe(cwReport(now-60, "K1TTT-#", "FN42", "K1ABC", "10m", 25))
	out := cwHeardAnswer(t, "qth=JO32&calls=K1ABC:10m")
	if s := out.Stations[0]; s.Audibility != "far_only" {
		t.Fatalf("station %+v, bands %+v", s, out.Bands)
	}
}

// Fewer than three active stations are within 500 km, so the area grows. A
// receiver at 527 km is then near.
func TestCWHeardAreaGrows(t *testing.T) {
	x, now := cwHeardScene(t)
	listen(x, now, "20m", [2]string{"DK0TE", "JO31"}, [2]string{"DL1AAA", "JO62"}, [2]string{"DL3CCC", "JN58"}, [2]string{"HA1AA", "JN88"})
	x.observe(cwReport(now-60, "DL3CCC-#", "JN58", "K1ABC", "20m", 7))
	out := cwHeardAnswer(t, "qth=JO32&calls=K1ABC:20m")
	if want := []cwHeardBand{{"20m", 750, 3}}; !slices.Equal(out.Bands, want) {
		t.Fatalf("bands %+v, want %+v", out.Bands, want)
	}
	if s := out.Stations[0]; s.Audibility != "near" || s.Near == nil || s.Near.NearestKm < 520 || s.Near.NearestKm > 535 {
		t.Fatalf("station %+v near %+v", s, s.Near)
	}
}

func TestCWHeardNearWithFewReceivers(t *testing.T) {
	x, now := cwHeardScene(t)
	x.observe(cwReport(now-60, "HA1AA-#", "JN88", "K1ABC", "20m", 7))
	out := cwHeardAnswer(t, "qth=JO32&calls=K1ABC:20m")
	if s := out.Stations[0]; s.Audibility != "near" || s.Near.Receivers != 1 {
		t.Fatalf("station %+v", s)
	}
	if want := []cwHeardBand{{"20m", 1000, 1}}; !slices.Equal(out.Bands, want) {
		t.Fatalf("bands %+v, want %+v", out.Bands, want)
	}
}

// Several receiver numbers of one call are one station, also in the figures of
// the near reports.
func TestCWHeardCountsStationsNotReceivers(t *testing.T) {
	x, now := cwHeardScene(t)
	for i, snr := range []int{4, 8, 20} {
		x.observe(cwReport(now-60, fmt.Sprintf("ON6URE-%d-#", i+1), "JO31", "K1ABC", "20m", snr))
	}
	x.observe(cwReport(now-30, "DL1AAA-#", "JO62", "K1ABC", "20m", 10))
	x.observe(cwReport(now-10, "K1TTT-#", "FN42", "K1ABC", "20m", 40))
	out := cwHeardAnswer(t, "qth=JO32&calls=K1ABC:20m")
	if want := []cwHeardBand{{"20m", 1000, 2}}; !slices.Equal(out.Bands, want) {
		t.Fatalf("bands %+v, want %+v", out.Bands, want)
	}
	s := out.Stations[0]
	if s.Near == nil || *s.Near != (cwHeardNear{Receivers: 2, MedianSNRDb: 15, BestSNRDb: 20, NearestKm: 111}) {
		t.Fatalf("near %+v", s.Near)
	}
	if s.AgeSec == nil || *s.AgeSec < 30 || *s.AgeSec > 35 {
		t.Errorf("age %v, want the newest near report", s.AgeSec)
	}
}

// A gap in the reports blocks only the answer that nobody near hears the
// station.
func TestCWHeardIncompleteData(t *testing.T) {
	x, now := cwHeardScene(t)
	x.linkDown()
	x.linkUp(now - 600)
	listen(x, now, "20m", [2]string{"DK0TE", "JO31"}, [2]string{"DL1AAA", "JO62"}, [2]string{"DL2BBB", "JN49"})
	x.observe(cwReport(now-60, "K1TTT-#", "FN42", "K1FAR", "20m", 25))
	x.observe(cwReport(now-60, "DK0TE-#", "JO31", "K1NEAR", "20m", 25))
	out := cwHeardAnswer(t, "qth=JO32&calls=K1FAR:20m,K1NEAR:20m")
	if out.DataComplete {
		t.Error("data_complete with a gap ten minutes ago")
	}
	if s := out.Stations[0]; s.Audibility != "unknown" || s.Reason != "data_incomplete" {
		t.Errorf("far report: %+v", s)
	}
	if s := out.Stations[1]; s.Audibility != "near" || s.Reason != "" {
		t.Errorf("near report: %+v", s)
	}
}

func TestCWHeardOldReceiverList(t *testing.T) {
	near := [][2]string{{"DK0TE", "JO31"}, {"DL1AAA", "JO62"}, {"DL2BBB", "JN49"}}
	x, now := cwHeardScene(t)
	listen(x, now, "20m", near...)
	rbnSkimmers.fetchedAt.Store(now - 61*60)
	x.observe(cwReport(now-60, "K1TTT-#", "FN42", "K1ABC", "20m", 25))
	out := cwHeardAnswer(t, "qth=JO32&calls=K1ABC:20m")
	if s := out.Stations[0]; s.Audibility != "unknown" || out.Bands[0].ActiveReceivers != 0 {
		t.Fatalf("the online state of an old list counts: %+v %+v", s, out.Bands)
	}
	// Each of them reports something on another band.
	for _, r := range near {
		x.observe(cwReport(now-14*60, r[0]+"-#", r[1], "K9OTHER", "40m", 5))
	}
	out = cwHeardAnswer(t, "qth=JO32&calls=K1ABC:20m")
	if s := out.Stations[0]; s.Audibility != "far_only" || out.Bands[0].ActiveReceivers != 3 {
		t.Fatalf("receivers with a report in the last 15 minutes: %+v %+v", s, out.Bands)
	}
}

func TestCWHeardWithoutReport(t *testing.T) {
	x, now := cwHeardScene(t)
	listen(x, now, "20m", [2]string{"DK0TE", "JO31"}, [2]string{"DL1AAA", "JO62"}, [2]string{"DL2BBB", "JN49"})
	x.observe(cwReport(now-31*60, "K1TTT-#", "FN42", "K1OLD", "20m", 25))
	rec := getCWHeard("qth=JO32&calls=K1ABC:20m,K1OLD:20m")
	for _, call := range []string{"K1ABC", "K1OLD"} {
		want := `{"call":"` + call + `","band":"20m","audibility":"unknown","reason":"no_report","heard_calls":[],"age_s":null,"near":null}`
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("want %s in %s", want, rec.Body.String())
		}
	}
}

func TestCWHeardJoinsTheFormsOfACall(t *testing.T) {
	x, now := cwHeardScene(t)
	listen(x, now, "20m", [2]string{"DK0TE", "JO31"}, [2]string{"DL1AAA", "JO62"}, [2]string{"DL2BBB", "JN49"})
	x.observe(cwReport(now-60, "DK0TE-#", "JO31", "DL1ABC/P", "20m", 25))
	x.observe(cwReport(now-60, "K1TTT-#", "FN42", "DL1ABC", "20m", 5))
	x.observe(cwReport(now-60, "K1TTT-#", "FN42", "W1AW", "20m", 5))
	x.observe(cwReport(now-60, "DK0TE-#", "JO31", "DL/W1AW/P", "20m", 25))
	x.observe(cwReport(now-60, "DK0TE-#", "JO31", "DL/K5ZD", "20m", 25))
	x.observe(cwReport(now-60, "DK0TE-#", "JO31", "DL/K5ZD", "40m", 25))

	out := cwHeardAnswer(t, "qth=JO32&calls=DL1ABC:20m,DL1ABC/M:20m,W1AW:20m,K5ZD:20m,K5ZD:15m")
	for i, want := range []struct {
		call, audibility string
		heard            []string
	}{
		{"DL1ABC", "near", []string{"DL1ABC", "DL1ABC/P"}},
		{"DL1ABC/M", "near", []string{"DL1ABC", "DL1ABC/P"}},
		{"W1AW", "far_only", []string{"W1AW"}}, // the plain call has a report, so the form with a prefix does not count
		{"K5ZD", "near", []string{"DL/K5ZD"}},
		{"K5ZD", "unknown", []string{}},
	} {
		s := out.Stations[i]
		if s.Call != want.call || s.Audibility != want.audibility || !slices.Equal(s.HeardCalls, want.heard) {
			t.Errorf("entry %d: %+v, want %+v", i, s, want)
		}
	}
}

func TestCWHeardTakesSixCharacterLocator(t *testing.T) {
	x, now := cwHeardScene(t)
	x.observe(cwReport(now-60, "DK0TE-#", "JO32AA", "K1ABC", "70cm", 25))
	out := cwHeardAnswer(t, "qth=jo32xx&calls=k1abc:70CM,,K1ABC:70cm")
	if out.QTH != "JO32XX" || len(out.Stations) != 1 || out.Stations[0].Call != "K1ABC" || out.Stations[0].Band != "70cm" {
		t.Fatalf("answer %+v", out)
	}
	// From one corner of JO32 to the other. From the centre of the square it is
	// half of that.
	if n := out.Stations[0].Near; n == nil || n.NearestKm != 168 {
		t.Fatalf("near %+v", n)
	}
}

func TestCWHeardTakes200Stations(t *testing.T) {
	cwHeardScene(t)
	calls := make([]string, 201)
	for i := range calls {
		calls[i] = fmt.Sprintf("K%dABC:20m", i)
	}
	out := cwHeardAnswer(t, url.Values{"qth": {"JO32"}, "calls": {strings.Join(calls[:100], ","), strings.Join(calls[100:200], ",")}}.Encode())
	if len(out.Stations) != 200 || out.Stations[199].Call != "K199ABC" {
		t.Fatalf("%d stations", len(out.Stations))
	}
	rec := getCWHeard(url.Values{"qth": {"JO32"}, "calls": {strings.Join(calls, ",")}}.Encode())
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "at most 200") {
		t.Fatalf("201 stations: status %d %s", rec.Code, rec.Body.String())
	}
}

func TestCWHeardRejectsBadInput(t *testing.T) {
	cwHeardScene(t)
	for name, c := range map[string]struct{ query, want string }{
		"no qth":           {"calls=K1ABC:20m", "qth is required"},
		"call as qth":      {"qth=DL9ET&calls=K1ABC:20m", "not a Maidenhead locator"},
		"two characters":   {"qth=JO&calls=K1ABC:20m", "not a Maidenhead locator"},
		"five characters":  {"qth=JO32A&calls=K1ABC:20m", "not a Maidenhead locator"},
		"eight characters": {"qth=JO32AA11&calls=K1ABC:20m", "not a Maidenhead locator"},
		"no calls":         {"qth=JO32", "calls is required"},
		"only commas":      {"qth=JO32&calls=,%20,", "calls is required"},
		"no band":          {"qth=JO32&calls=K1ABC", "CALL:band"},
		"bad band":         {"qth=JO32&calls=K1ABC:11m", "unknown band"},
		"no call":          {"qth=JO32&calls=:20m", "CALL:band"},
		"locator of a DX":  {"qth=JO32&calls=K1ABC:20m:FN42", "CALL:band"},
	} {
		rec := getCWHeard(c.query)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: status %d body %q, want 400 with %q", name, rec.Code, rec.Body.String(), c.want)
		}
	}
}

func TestCWHeardHeaders(t *testing.T) {
	cwHeardScene(t)
	h := getCWHeard("qth=JO32&calls=K1ABC:20m").Header()
	if h.Get("Access-Control-Allow-Origin") != "*" || h.Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", h)
	}
}

func TestCWNearArea(t *testing.T) {
	for name, c := range map[string]struct {
		km             []float64
		radius, active int
	}{
		"none":                  {nil, 1000, 0},
		"three within 500":      {[]float64{10, 499, 500, 600}, 500, 3},
		"two and three":         {[]float64{10, 20, 501, 750, 740}, 750, 5},
		"third at 1000":         {[]float64{10, 20, 1000}, 1000, 3},
		"two within, many away": {[]float64{10, 20, 1001, 5000}, 1000, 2},
	} {
		if r, n := cwNearArea(c.km); r != c.radius || n != c.active {
			t.Errorf("%s: %d km with %d, want %d km with %d", name, r, n, c.radius, c.active)
		}
	}
}

func TestCWAudibility(t *testing.T) {
	near, far, both := []float64{100}, []float64{6000}, []float64{6000, 500}
	for name, c := range map[string]struct {
		reports            []float64
		active             int
		complete           bool
		audibility, reason string
	}{
		"near":                          {near, 3, true, "near", ""},
		"at the edge of the area":       {both, 3, true, "near", ""},
		"near, few receivers":           {near, 0, true, "near", ""},
		"near, data with a gap":         {near, 3, false, "near", ""},
		"far":                           {far, 3, true, "far_only", ""},
		"far, few receivers":            {far, 2, true, "unknown", "too_few_receivers"},
		"far, data with a gap":          {far, 3, false, "unknown", "data_incomplete"},
		"no report":                     {nil, 3, true, "unknown", "no_report"},
		"no report, few receivers":      {nil, 0, true, "unknown", "no_report"},
		"no report, data with a gap":    {nil, 3, false, "unknown", "data_incomplete"},
		"far, few receivers with a gap": {far, 0, false, "unknown", "data_incomplete"},
	} {
		if a, r := cwAudibility(c.reports, 500, c.active, c.complete); a != c.audibility || r != c.reason {
			t.Errorf("%s: %s %q, want %s %q", name, a, r, c.audibility, c.reason)
		}
	}
}
