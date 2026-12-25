package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// placeDaySource serves different day sums per area, keyed by one square that
// only that area holds. A place with a gate blocks until the gate closes.
type placeDaySource struct {
	sums    map[string][]fromHereSlotSum
	covered map[int]int
	gate    map[string]chan struct{}
	err     map[string]error
}

func (f *placeDaySource) FromHereDaySums(_ context.Context, grids, _ []string, _, _ int64) ([]fromHereSlotSum, map[int]int, error) {
	if len(grids) != 25 {
		return nil, nil, errors.New("want a 5x5 area")
	}
	for _, centre := range []string{"JM19", "JO32"} {
		if !slices.Contains(grids, centre) {
			continue
		}
		if g := f.gate[centre]; g != nil {
			<-g
		}
		return f.sums[centre], f.covered, f.err[centre]
	}
	return nil, nil, errors.New("unknown area")
}

func homeCompareSource() *placeDaySource {
	covered := map[int]int{}
	for s := 0; s < 47; s++ { // slot 47 has no covered day
		covered[s] = 28
	}
	covered[3] = 2
	return &placeDaySource{
		covered: covered,
		sums: map[string][]fromHereSlotSum{
			"JM19": {
				{Band: "20m", Region: "NA", Slot: 42, Sum: 2800},
				{Band: "6m", Region: "EU", Slot: 20, Sum: 2800},
				{Band: "2m", Region: "EU", Slot: 20, Sum: 2800},
				{Band: "20m", Region: "XX", Slot: 20, Sum: 2800},
			},
			"JO32": {
				{Band: "20m", Region: "NA", Slot: 42, Sum: 280},
				{Band: "40m", Region: "JA", Slot: 42, Sum: 560},
			},
		},
	}
}

func homeCompareGet(query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	homeCompareHandler(rec, httptest.NewRequest(http.MethodGet, "/api/home_compare?"+query, nil))
	return rec
}

func decodeHomeCompare(t *testing.T, rec *httptest.ResponseRecorder) homeCompareResponse {
	t.Helper()
	var out homeCompareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return out
}

func TestHomeCompareReturnsBothCurves(t *testing.T) {
	withFromHereDaySource(t, homeCompareSource())
	rec := homeCompareGet("qth=jm19ab&home=JO32")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	got := decodeHomeCompare(t, rec)
	if got.Pending || got.NormalDays != 28 || got.SlotMinutes != 30 || got.Day != time.Now().UTC().Format(time.DateOnly) {
		t.Fatalf("header = %+v", got)
	}
	if got.Here.Grid4 != "JM19" || got.Home.Grid4 != "JO32" || got.Here.Approximate {
		t.Fatalf("places = %+v / %+v", got.Here, got.Home)
	}
	for _, p := range []homeComparePlace{got.Here, got.Home} {
		if p.Radius != 2 || p.Squares != 25 {
			t.Fatalf("both areas have 5x5 squares: %+v", p)
		}
	}
	if got.Here.WidthKm != 860 || got.Here.HeightKm != 560 {
		t.Fatalf("JM19 area = %d x %d km", got.Here.WidthKm, got.Here.HeightKm)
	}
	// 6m, 2m and the unknown region are left out; nothing is live now.
	if len(got.Paths) != 2 {
		t.Fatalf("paths = %+v", got.Paths)
	}
	na, ja := got.Paths[1], got.Paths[0]
	if na.Band != "20m" || na.Region != "NA" || na.Here[42] != 100 || na.Home[42] != 10 {
		t.Fatalf("20m NA = %+v", na)
	}
	if ja.Band != "40m" || ja.Region != "JA" || ja.Home[42] != 20 || len(ja.Here) != 48 {
		t.Fatalf("40m JA = %+v", ja)
	}
	for s, v := range ja.Here {
		if v != 0 {
			t.Fatalf("a path only home has reads 0 here, slot %d = %v", s, v)
		}
	}
	if len(got.CoveredDays) != 48 || got.CoveredDays[0] != 28 || got.CoveredDays[3] != 2 || got.CoveredDays[47] != 0 {
		t.Fatalf("covered days = %v", got.CoveredDays)
	}
}

func TestHomeComparePendingUntilBothPlacesAreReady(t *testing.T) {
	src := homeCompareSource()
	gate := make(chan struct{})
	src.gate = map[string]chan struct{}{"JO32": gate}
	withFromHereDaySource(t, src)

	rec := homeCompareGet("qth=JM19&home=JO32")
	got := decodeHomeCompare(t, rec)
	if rec.Code != http.StatusOK || !got.Pending || got.Paths != nil || got.CoveredDays != nil {
		t.Fatalf("one place is not ready: %d %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("a pending answer must not be cached, got %q", cc)
	}
	close(gate)
	rec = homeCompareGet("qth=JM19&home=JO32")
	if got = decodeHomeCompare(t, rec); got.Pending || len(got.Paths) != 2 {
		t.Fatalf("after the fetch: %s", rec.Body.String())
	}
}

func TestHomeCompareErrors(t *testing.T) {
	withFromHereDaySource(t, homeCompareSource())
	for _, tc := range []struct {
		query, place, reason string
		status               int
	}{
		{"home=JO32", "qth", "invalid", 400},
		{"qth=JM19", "home", "invalid", 400},
		{"qth=JM19&home=XX99", "home", "invalid", 400},
		{"qth=??&home=JO32", "qth", "invalid", 400},
		{"qth=JM19&home=QQ0QQ", "home", "not_found", 404},
		{"qth=QQ0QQ&home=JO32", "qth", "not_found", 404},
		{"qth=JO32aa&home=JO32xx", "", "same_place", 400},
	} {
		rec := homeCompareGet(tc.query)
		var e homeCompareError
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
			t.Fatalf("%s: body %q", tc.query, rec.Body.String())
		}
		if rec.Code != tc.status || e.Place != tc.place || e.Reason != tc.reason {
			t.Errorf("%s = %d %+v, want %d %s/%s", tc.query, rec.Code, e, tc.status, tc.place, tc.reason)
		}
	}
}

func TestHomeCompareSquaresWrapAtTheDateLine(t *testing.T) {
	got := homeCompareSquares("RH91") // Fiji
	seen := map[string]bool{}
	for _, g := range got {
		seen[g] = true
	}
	if len(seen) != 25 || !seen["RH71"] || !seen["AH01"] || !seen["AH11"] || !seen["AG19"] {
		t.Fatalf("RH91 block = %v", got)
	}
}

// A callsign located only by its country is flagged, so that the view can say so.
func TestHomeCompareApproximateCallsign(t *testing.T) {
	saved := dxBaseline
	t.Cleanup(func() { dxBaseline = saved })
	dxBaseline = &DxBaselineEngine{ctyResolver: testCtyResolver(t)}
	src := homeCompareSource()
	gate := make(chan struct{})
	defer close(gate)
	src.gate = map[string]chan struct{}{"JM19": gate} // the places are enough here
	withFromHereDaySource(t, src)
	got := decodeHomeCompare(t, homeCompareGet("qth=JM19&home=dl1abc"))
	if got.Home.QTH != "DL1ABC" || !got.Home.Approximate || len(got.Home.Grid4) != 4 || got.Here.Approximate {
		t.Fatalf("places = %+v / %+v", got.Here, got.Home)
	}
}

func TestHomeCompareWithoutData(t *testing.T) {
	src := homeCompareSource()
	src.err = map[string]error{"JO32": errors.New("db down")}
	withFromHereDaySource(t, src)
	rec := homeCompareGet("qth=JM19&home=JO32")
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "60" {
		t.Fatalf("failed query: %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}

	fromHereDaySource = func() fromHereDaySumsSource { return nil }
	if rec = homeCompareGet("qth=JM19&home=JO32"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no store: %d", rec.Code)
	}
}
