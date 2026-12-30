package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"horstreporter/internal/maidenhead"
)

func getChaseCheck(t *testing.T, q url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/chase_check?"+q.Encode(), nil)
	rec := httptest.NewRecorder()
	chaseCheckHandler(rec, req)
	return rec
}

// chaseFeedRunning is one report in each minute between two ages in seconds,
// oldest first: a feed that runs. The stations are on 6m in Antarctica, so
// they are no evidence for any test.
func chaseFeedRunning(now, oldest, newest int64) []MQTTMessage {
	var h []MQTTMessage
	for age := oldest; age >= newest; age -= 60 {
		h = append(h, MQTTMessage{T: now - age, SC: "N0CALL", SL: "AA00AA", RC: "N1CALL", RL: "AA10AA", B: "6m", MD: "FT8", RP: -10})
	}
	return h
}

// chaseHistory: the home area is JO32 (3x3 block around it). The DX area is
// FN31 (New England). One FT8 path JO32 -> FN42 with 6 reports at 0 dB, two
// FN20 -> JO32 path at -20 dB, and one FN20 -> FN03 path that does not reach
// the home area. Noise that must not count: an RBN report, a report on 40m,
// and a report that is older than the window.
func chaseHistory(now int64) []MQTTMessage {
	h := chaseFeedRunning(now, 30*60, 0)
	for i := 0; i < 6; i++ {
		h = append(h, MQTTMessage{T: now - int64(30+i*20), SC: "DL9ET", SL: "JO32WE", RC: "K1ABC", RL: "FN42AA", B: "20m", MD: "FT8", RP: 0})
	}
	h = append(h,
		MQTTMessage{T: now - 100, SC: "W2XX", SL: "FN20AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: -10},
		MQTTMessage{T: now - 90, SC: "W2XX", SL: "FN20AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: -12},
		MQTTMessage{T: now - 85, SC: "W3YY", SL: "FN30AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: -25},
		MQTTMessage{T: now - 80, SC: "W2XX", SL: "FN20AA", RC: "VE3ABC", RL: "FN03AA", B: "20m", MD: "FT8", RP: 5},
		MQTTMessage{T: now - 70, SC: "DK0TE", SL: "JO31AA", RC: "W1AW", RL: "FN31PR", B: "20m", MD: "CW", RP: 15, Source: "rbn"},
		MQTTMessage{T: now - 60, SC: "DL9ET", SL: "JO32WE", RC: "K1ABC", RL: "FN42AA", B: "40m", MD: "FT8", RP: 3},
		MQTTMessage{T: now - 3600, SC: "DL1OLD", SL: "JO32WE", RC: "K1ABC", RL: "FN42AA", B: "20m", MD: "FT8", RP: 3},
	)
	return h
}

func chaseStationOf(t *testing.T, out chaseCheckResponse, call, band string) chaseStation {
	t.Helper()
	for _, s := range out.Stations {
		if s.Call == call && s.Band == band {
			return s
		}
	}
	t.Fatalf("no station %s %s in %+v", call, band, out.Stations)
	return chaseStation{}
}

func TestChaseCheckHandler(t *testing.T) {
	confirmJO32(t)
	now := time.Now().Unix()
	withHubHistory(t, chaseHistory(now))

	rec := getChaseCheck(t, url.Values{"qth": {"jo32"}, "calls": {"w1aw:20m:fn31, W1AW:15m:FN31,,W1AW:20m:FN31, ZZ1ZZ:20m:AA00, Q1ZZZ:20m"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("CORS header %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type %q", ct)
	}
	var out chaseCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Stations) != 4 || out.WindowMinutes != chaseDefaultMinutes || out.QTH != "JO32" || out.HomeArea == nil || out.HomeArea.Centre != "JO32" {
		t.Fatalf("envelope: %+v", out)
	}
	if out.FloorsDb.CW != -18 || out.FloorsDb.SSB != 0 {
		t.Errorf("floors %+v", out.FloorsDb)
	}

	w := chaseStationOf(t, out, "W1AW", "20m")
	if w.DX == nil || w.DX.From != "request" || w.DX.Locator != "FN31" || w.DX.Entity != "United States" || w.DX.DistanceKm < 5500 || w.DX.DistanceKm > 6500 {
		t.Fatalf("W1AW dx: %+v", w.DX)
	}
	ev := w.Evidence
	if ev == nil || ev.Paths != 3 || ev.Reports != 9 || ev.UsToDX != 6 || ev.DXToUs != 3 || ev.StationsNearDX != 4 {
		t.Fatalf("W1AW evidence: %+v", ev)
	}
	if ev.NearestKm == nil || ev.MedianKm == nil || ev.NewestAgeSec == nil || *ev.NearestKm < 100 || *ev.NearestKm > 600 || *ev.NewestAgeSec < 25 || *ev.NewestAgeSec > 120 {
		t.Errorf("W1AW evidence ranges: %+v", ev)
	}
	// Three paths weigh just under 3, so the area grows to the limit (a third of
	// about 6000 km) and the evidence is thin.
	if !ev.Thin || ev.RadiusKm < 1500 || ev.RadiusKm > 2000 {
		t.Errorf("W1AW radius %d thin %v", ev.RadiusKm, ev.Thin)
	}
	// Best SNR per path: 0 dB (DL9ET -> K1ABC), -10 dB (W2XX -> DL9ET), -25 dB (W3YY -> DL9ET, another far square).
	if w.SNRDb == nil || w.SNRDb.Best != 0 || w.SNRDb.Median != -10 {
		t.Errorf("W1AW snr: %+v", w.SNRDb)
	}
	c := w.ConfidencePct
	if c == nil || c.FT8 <= 0 || c.FT8 > 100 || !(c.SSB < c.CW && c.CW < c.FT8) {
		t.Errorf("W1AW confidence must fall from ft8 to cw to ssb: %+v", c)
	}

	// No report on 15m: no evidence. The figure is a small chance, not 0, and
	// CW and SSB stay 0.
	w40 := chaseStationOf(t, out, "W1AW", "15m")
	if w40.Evidence == nil || w40.Evidence.Paths != 0 || w40.ConfidencePct == nil || *w40.ConfidencePct != (chaseConfidence{FT8: 1}) || w40.SNRDb != nil || w40.Evidence.NearestKm != nil {
		t.Errorf("W1AW 15m: %+v ev %+v", w40, w40.Evidence)
	}
	// A DX in the middle of nowhere: no station near it at all.
	z := chaseStationOf(t, out, "ZZ1ZZ", "20m")
	if z.Evidence == nil || z.Evidence.Paths != 0 || z.Evidence.StationsNearDX != 0 {
		t.Errorf("ZZ1ZZ: %+v", z.Evidence)
	}
	// Unknown prefix without a locator: not placed.
	q := chaseStationOf(t, out, "Q1ZZZ", "20m")
	if q.DX != nil || q.ConfidencePct != nil || q.SNRDb != nil || q.Evidence != nil {
		t.Errorf("Q1ZZZ must be unplaced: %+v", q)
	}
	// The unplaced answer carries explicit nulls, not missing fields.
	if !strings.Contains(rec.Body.String(), `"call":"Q1ZZZ","band":"20m","dx":null,"confidence_pct":null,"snr_db":null,"evidence":null`) {
		t.Errorf("nulls: %s", rec.Body.String())
	}
}

func TestChaseCheckPlacesDXWithoutLocatorByEntity(t *testing.T) {
	withHubHistory(t, chaseHistory(time.Now().Unix()))
	rec := getChaseCheck(t, url.Values{"qth": {"JO32"}, "calls": {"VE3XYZ:20m"}})
	var out chaseCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Stations) != 1 {
		t.Fatalf("%v %s", err, rec.Body.String())
	}
	if s := out.Stations[0]; s.DX == nil || s.DX.From != "dxcc" || s.DX.Entity != "Canada" {
		t.Errorf("VE3XYZ: %+v", s.DX)
	}
}

func TestChaseCheckOwnFloors(t *testing.T) {
	confirmJO32(t)
	withHubHistory(t, chaseHistory(time.Now().Unix()))
	get := func(extra url.Values) chaseStation {
		q := url.Values{"qth": {"JO32"}, "calls": {"W1AW:20m:FN31"}}
		for k, v := range extra {
			q[k] = v
		}
		var out chaseCheckResponse
		if err := json.Unmarshal(getChaseCheck(t, q).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Stations[0]
	}
	base := get(nil)
	strict := get(url.Values{"ssb_min_db": {"5"}, "cw_min_db": {"-5"}})
	if strict.ConfidencePct.SSB != 0 || strict.ConfidencePct.CW >= base.ConfidencePct.CW || strict.ConfidencePct.FT8 != base.ConfidencePct.FT8 {
		t.Errorf("own floors: base %+v strict %+v", base.ConfidencePct, strict.ConfidencePct)
	}
}

func TestChaseCheckHandlerRejectsBadInput(t *testing.T) {
	withHubHistory(t, nil)
	tooMany := make([]string, chaseMaxCalls+1)
	for i := range tooMany {
		tooMany[i] = "K" + strings.Repeat("A", 1+i%3) + string(rune('A'+i%26)) + ":20m"
	}
	for name, c := range map[string]struct {
		q    url.Values
		want string
	}{
		"no qth":        {url.Values{"calls": {"W1AW:20m"}}, "qth is required"},
		"bad qth":       {url.Values{"qth": {"Q1ZZZ"}, "calls": {"W1AW:20m"}}, "neither a Maidenhead locator"},
		"no calls":      {url.Values{"qth": {"JO32"}}, "calls is required"},
		"only commas":   {url.Values{"qth": {"JO32"}, "calls": {" , ,"}}, "calls is required"},
		"too many":      {url.Values{"qth": {"JO32"}, "calls": {strings.Join(tooMany, ",")}}, "split the list"},
		"no band":       {url.Values{"qth": {"JO32"}, "calls": {"W1AW"}}, "needs a band"},
		"empty band":    {url.Values{"qth": {"JO32"}, "calls": {"W1AW:"}}, "needs a band"},
		"bad band":      {url.Values{"qth": {"JO32"}, "calls": {"W1AW:11m"}}, "unknown band"},
		"bad locator":   {url.Values{"qth": {"JO32"}, "calls": {"W1AW:20m:XYZ"}}, "not a Maidenhead locator"},
		"too many part": {url.Values{"qth": {"JO32"}, "calls": {"W1AW:20m:FN31:x"}}, "use CALL:band"},
		"no call":       {url.Values{"qth": {"JO32"}, "calls": {":20m"}}, "needs a call"},
		"bad ssb floor": {url.Values{"qth": {"JO32"}, "calls": {"W1AW:20m"}, "ssb_min_db": {"loud"}}, "ssb_min_db"},
	} {
		rec := getChaseCheck(t, c.q)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: status %d body %q, want 400 with %q", name, rec.Code, rec.Body.String(), c.want)
		}
	}
}

func TestParseChaseCallsRepeatedParam(t *testing.T) {
	reqs, err := parseChaseCalls([]string{"w1aw:20M,ve3xyz:15m:fn03", "W1AW:20m", " ve3xyz : 15m : fn03 "})
	if err != nil {
		t.Fatal(err)
	}
	want := []chaseReq{{call: "W1AW", band: "20m"}, {call: "VE3XYZ", band: "15m", locator: "FN03"}}
	if len(reqs) != len(want) || reqs[0] != want[0] || reqs[1] != want[1] {
		t.Errorf("got %+v, want %+v", reqs, want)
	}
}

func TestChaseDistWeight(t *testing.T) {
	for km, want := range map[float64]float64{0: 1, 300: 1, 800: 0.5, 1300: 0.25, 2600: 0} {
		if got := chaseDistWeight(km); math.Abs(got-want) > 1e-9 {
			t.Errorf("weight(%v km) = %v, want %v", km, got, want)
		}
	}
	if w := chaseDistWeight(2500); w <= 0 || w > 0.05 {
		t.Errorf("weight at the edge: %v", w)
	}
}

func TestChaseAgeWeight(t *testing.T) {
	for _, c := range []struct {
		age, win int64
		want     float64
	}{{0, 1800, 1}, {900, 1800, 0.75}, {1800, 1800, 0.5}, {5000, 1800, 0.5}, {-5, 1800, 1}, {10, 0, 1}} {
		if got := chaseAgeWeight(c.age, c.win); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("age %d of %d = %v, want %v", c.age, c.win, got, c.want)
		}
	}
}

// testScope is a scan with one window of 30 minutes for evidence and figure.
func testScope(home string, now int64) chaseScope {
	w := chaseWindow{from: now - 1800, end: now}
	return chaseScope{home: explicitLiveArea(home, 1), now: now, shown: w, fig: w}
}

// One scan serves every entry: a band filter, the source filter, a window
// filter and both directions, with the allocation-free hot path.
func TestChaseScanOnePass(t *testing.T) {
	now := time.Now().Unix()
	h := chaseHistory(now)
	fn31 := chasePlace{lat: 42.5, lon: -71, locator: "FN31"}
	a20, a40, aFar := newChaseAcc(fn31, 2000), newChaseAcc(fn31, 2000), newChaseAcc(chasePlace{lat: 0, lon: -150, locator: "AJ00"}, 2000)
	chaseScan(h, []*chaseAcc{a20, a40, aFar, nil}, []string{"20m", "40m", "20m", "20m"}, testScope("JO32", now))
	_, _, ev20 := chaseResult(a20, now, 1800, -18, 0)
	if len(a20.paths) != 3 || ev20.UsToDX != 6 || ev20.DXToUs != 3 || len(a20.near) != 4 {
		t.Errorf("20m: paths %d us_to_dx %d dx_to_us %d near %d", len(a20.paths), ev20.UsToDX, ev20.DXToUs, len(a20.near))
	}
	_, _, ev40 := chaseResult(a40, now, 1800, -18, 0)
	if len(a40.paths) != 1 || ev40.UsToDX != 1 {
		t.Errorf("40m: paths %d us_to_dx %d", len(a40.paths), ev40.UsToDX)
	}
	if len(aFar.paths) != 0 || len(aFar.near) != 0 {
		t.Errorf("far: %+v", aFar)
	}
}

// Many stations in the same two squares are one sample: one path, all reports
// counted, the best SNR kept.
func TestChaseScanCollapsesSquarePairs(t *testing.T) {
	now := time.Now().Unix()
	var h []MQTTMessage
	for i, snd := range []string{"W2AA", "W2BB", "W2CC"} {
		for _, rcv := range []string{"DL1AA", "DL2BB"} {
			h = append(h, MQTTMessage{T: now - int64(10+i), SC: snd, SL: "FN20AA", RC: rcv, RL: "JO32WE", B: "20m", MD: "FT8", RP: -20 + i*5})
		}
	}
	a := newChaseAcc(chasePlace{lat: 42.5, lon: -71, locator: "FN31"}, 2000)
	chaseScan(h, []*chaseAcc{a}, []string{"20m"}, testScope("JO32", now))
	strength, snr, ev := chaseResult(a, now, 1800, -18, 0)
	if len(a.paths) != 1 || ev.DXToUs != 6 {
		t.Fatalf("paths %d dx_to_us %d, want 1 and 6", len(a.paths), ev.DXToUs)
	}
	if ev.Paths != 1 || ev.Reports != 6 || snr.Best != -10 || strength.pathSum > 1 {
		t.Errorf("result: %+v %+v %+v", strength, snr, ev)
	}
}

func TestChaseLimitKm(t *testing.T) {
	for dist, want := range map[float64]float64{3000: 1000, 6000: 2000, 7500: 2500, 12000: 2500, 0: 0} {
		if got := chaseLimitKm(dist); math.Abs(got-want) > 1e-9 {
			t.Errorf("limit(%v km) = %v, want %v", dist, got, want)
		}
	}
}

func TestChaseRingRadius(t *testing.T) {
	x, y := 70, 132 // FN31 area
	if r := chaseRingRadiusKm(x, y, 0); r != 0 {
		t.Errorf("ring 0 radius %v", r)
	}
	prev := 0.0
	for r := 1; r <= 10; r++ {
		km := chaseRingRadiusKm(x, y, r)
		if km <= prev {
			t.Errorf("ring %d radius %v not above %v", r, km, prev)
		}
		prev = km
	}
	if got := chaseRingRadiusKm(x, y, 1); got < 150 || got > 300 {
		t.Errorf("ring 1 radius %v km", got)
	}
}

// pathsAt adds a path of the given ring: a far square r squares east of the
// DX square, with one fresh report.
func chaseAccWithPaths(t *testing.T, limitKm float64, rings ...int) (*chaseAcc, int64) {
	t.Helper()
	now := time.Now().Unix()
	a := newChaseAcc(chasePlace{lat: 42.5, lon: -71, locator: "FN31"}, limitKm)
	for i, r := range rings {
		far := (a.dxX+r)*180 + a.dxY
		a.paths[chaseCellKey{home: 1000 + i, far: far}] = &chasePathAcc{km: 0, ring: min(r, a.maxRing), bestSNR: 0, newestT: now, reports: 1, usToDX: 1}
	}
	return a, now
}

func TestChaseResultGrowsUntilEnough(t *testing.T) {
	// Three fresh paths in ring 0 and ring 2: ring 0 alone has E = 1, ring 2
	// has E = 3, so the area stops at ring 2 and the path in ring 3 is left out.
	a, now := chaseAccWithPaths(t, 2000, 0, 2, 2, 3)
	a.noteNear("A", 0)
	a.noteNear("B", 2)
	a.noteNear("C", 3)
	_, _, ev := chaseResult(a, now, 1800, -18, 0)
	if ev.Thin || ev.Paths != 3 || ev.StationsNearDX != 2 {
		t.Fatalf("evidence: %+v", ev)
	}
	if want := int(math.Round(a.radii[2])); ev.RadiusKm != want || ev.RadiusKm <= 0 {
		t.Errorf("radius %d, want %d", ev.RadiusKm, want)
	}
}

func TestChaseResultStopsAtFirstRingWithEnough(t *testing.T) {
	a, now := chaseAccWithPaths(t, 2000, 0, 0, 0, 1, 1)
	_, _, ev := chaseResult(a, now, 1800, -18, 0)
	if ev.Thin || ev.Paths != 3 || ev.RadiusKm != 0 {
		t.Errorf("evidence: %+v", ev)
	}
}

func TestChaseResultThinWhenLimitStops(t *testing.T) {
	a, now := chaseAccWithPaths(t, 700, 0, 1)
	if a.maxRing < 1 || a.maxRing > 6 {
		t.Fatalf("max ring %d", a.maxRing)
	}
	_, _, ev := chaseResult(a, now, 1800, -18, 0)
	if !ev.Thin || ev.Paths != 2 || ev.RadiusKm != int(math.Round(a.radii[a.maxRing])) || float64(ev.RadiusKm) > 700 {
		t.Errorf("evidence: %+v (max ring %d)", ev, a.maxRing)
	}
	// No paths at all: thin, at the limit radius.
	b := newChaseAcc(chasePlace{lat: 42.5, lon: -71, locator: "FN31"}, 0)
	_, _, ev = chaseResult(b, now, 1800, -18, 0)
	if !ev.Thin || ev.RadiusKm != 0 || ev.Paths != 0 {
		t.Errorf("empty: %+v", ev)
	}
}

// chaseSpotAt is a DX station at the centre of a square, seen from JO32.
func chaseSpotAt(call, band, square string) chaseSpot {
	lat, lon := maidenhead.ToLatLng(square)
	hLat, hLon := maidenhead.ToLatLng("JO32")
	return chaseSpot{call: call, band: band, place: chasePlace{lat: lat, lon: lon, locator: square, from: "request"},
		distKm: haversineKm(hLat, hLon, lat, lon)}
}

// chaseTestInput adds a running feed to hist.
func chaseTestInput(now int64, hist []MQTTMessage) chaseInput {
	return chaseInput{chaseScope: testScope("JO32", now), hist: append(chaseFeedRunning(now, 30*60, 0), hist...), cwFloor: -18, ssbFloor: 0}
}

const chaseTestNow = int64(1_797_000_000)

// ft8Report is one FT8 report on 20m, age seconds before chaseTestNow.
func ft8Report(age int64, sender, senderLoc, receiver, receiverLoc string, snr int) MQTTMessage {
	return MQTTMessage{T: chaseTestNow - age, SC: sender, SL: senderLoc, RC: receiver, RL: receiverLoc, B: "20m", MD: "FT8", RP: snr}
}

// Two stations in one square; only the first one was heard near home. The
// paths stay equal, the sign and the figure do not.
func TestChaseHeardNearIsASignAndNoEvidence(t *testing.T) {
	hist := []MQTTMessage{
		ft8Report(500, "W2XX", "FN20AA", "DL9ET", "JO32WE", -10),
		// The locator of the report lies far from the assumed place, and the call
		// carries a suffix.
		ft8Report(400, "XX1AAA", "DM04AA", "DL9ET", "JO32WE", 9),
		ft8Report(240, "XX1AAA/P", "FN31AA", "DL1AA", "JO31AA", 9),
	}
	got, late := chaseEvaluate(chaseTestInput(chaseTestNow, hist), []chaseSpot{chaseSpotAt("XX1AAA", "20m", "FN31"), chaseSpotAt("XX1BBB", "20m", "FN31")})
	if late {
		t.Fatal("the reports are fresh")
	}
	a, b := got[0], got[1]
	if a.heard == nil || *a.heard != (chaseHeard{Reports: 2, NewestAgeSec: 240}) || b.heard != nil {
		t.Fatalf("heard: %+v and %+v", a.heard, b.heard)
	}
	// For the second station the first one is a neighbour like any other: its
	// report from FN31 is one more path.
	if a.ev.Paths != 1 || a.ev.Reports != 1 || a.ev.StationsNearDX != 1 || b.ev.Paths != 2 {
		t.Errorf("evidence: %+v and %+v", a.ev, b.ev)
	}

	// The same without a path from the DX square: equal evidence.
	hist = append(hist[:1:1], ft8Report(240, "XX1AAA", "DM04AA", "DL1AA", "JO31AA", 9))
	got, _ = chaseEvaluate(chaseTestInput(chaseTestNow, hist), []chaseSpot{chaseSpotAt("XX1AAA", "20m", "FN31"), chaseSpotAt("XX1BBB", "20m", "FN31")})
	a, b = got[0], got[1]
	if !reflect.DeepEqual(a.ev, b.ev) || a.in.pathSum != b.in.pathSum {
		t.Errorf("evidence differs: %+v and %+v", a.ev, b.ev)
	}
	if a.heard == nil || b.heard != nil || a.conf.FT8 <= b.conf.FT8 {
		t.Errorf("only the first station has the sign and the better figure: %+v %+v", a.conf, b.conf)
	}
}

func TestChaseOwnReportsLeaveTheEvidenceAlone(t *testing.T) {
	base := []MQTTMessage{ft8Report(500, "W2XX", "FN20AA", "DL9ET", "JO32WE", -10)}
	spot := []chaseSpot{chaseSpotAt("W1AW", "20m", "FN31")}
	want, _ := chaseEvaluate(chaseTestInput(chaseTestNow, base), spot)
	for name, m := range map[string]MQTTMessage{
		"the DX reports a home station":  ft8Report(60, "DL9ET", "JO32WE", "W1AW", "FN31PR", 5),
		"the DX reports a third station": ft8Report(60, "K1ABC", "FN42AA", "W1AW", "FN31PR", 5),
		"with a suffix":                  ft8Report(60, "DL9ET", "JO32WE", "W1AW/P", "FN31PR", 5),
		"a third station reports the DX": ft8Report(60, "W1AW", "FN31PR", "K1ABC", "FN42AA", 5),
	} {
		got, _ := chaseEvaluate(chaseTestInput(chaseTestNow, append(base[:1:1], m)), spot)
		if !reflect.DeepEqual(got[0], want[0]) {
			t.Errorf("%s: %+v %+v, want %+v %+v", name, got[0], got[0].ev, want[0], want[0].ev)
		}
	}
	// Heard on another band: no sign for this one.
	m := ft8Report(60, "W1AW", "FN31PR", "DL9ET", "JO32WE", 5)
	m.B = "40m"
	if got, _ := chaseEvaluate(chaseTestInput(chaseTestNow, append(base[:1:1], m)), spot); got[0].heard != nil {
		t.Errorf("heard on 40m counts for 20m: %+v", got[0].heard)
	}
}

// The figure reads its own 30 minutes, whatever window the request asks for.
func TestChaseFigureWindowIsItsOwn(t *testing.T) {
	hist := []MQTTMessage{
		ft8Report(3000, "W3YY", "FN30AA", "DL9ET", "JO32WE", 4),
		ft8Report(2400, "W1AW", "FN31PR", "DL9ET", "JO32WE", 5),
		ft8Report(600, "W2XX", "FN20AA", "DL9ET", "JO32WE", -10),
	}
	spot := []chaseSpot{chaseSpotAt("W1AW", "20m", "FN31")}
	in30 := chaseTestInput(chaseTestNow, hist)
	in60 := in30
	in60.shown.from = chaseTestNow - 3600
	r30, _ := chaseEvaluate(in30, spot)
	r60, _ := chaseEvaluate(in60, spot)
	if r30[0].in != r60[0].in || *r30[0].conf != *r60[0].conf {
		t.Errorf("figure inputs differ: %+v %+v and %+v %+v", r30[0].in, r30[0].conf, r60[0].in, r60[0].conf)
	}
	if r30[0].ev.Paths != 1 || r60[0].ev.Paths != 2 || r60[0].snr.Best != 4 {
		t.Errorf("evidence: %+v and %+v", r30[0].ev, r60[0].ev)
	}
	if r60[0].heard != nil {
		t.Errorf("a report of 40 minutes ago is no sign: %+v", r60[0].heard)
	}
}

// With a feed 8 minutes late the 30-minute window moves back and the 60-minute
// window does not. Both requests still give the same figure.
func TestChaseCheckMinutesDoNotChangeTheFigure(t *testing.T) {
	withRetention(t, 60)
	withCleanFeedLag(t)
	now := time.Now().Unix()
	feedArrivals(&pskrFeedLag, now-1, 1000, 8*60, 9*60)
	withHubHistory(t, append(chaseFeedRunning(now, 40*60, 8*60), []MQTTMessage{
		{T: now - 3000, SC: "W3YY", SL: "FN30AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: 4},
		{T: now - 1000, SC: "W2XX", SL: "FN20AA", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: -10},
		{T: now - 500, SC: "W1AW", SL: "FN31PR", RC: "DL9ET", RL: "JO32WE", B: "20m", MD: "FT8", RP: -10},
	}...))
	get := func(minutes string) chaseCheckResponse {
		var out chaseCheckResponse
		if err := json.Unmarshal(getChaseCheck(t, url.Values{"qth": {"JO32"}, "calls": {"W1AW:20m:FN31"}, "minutes": {minutes}}).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	r30, r60 := get("30"), get("60")
	a, b := r30.Stations[0], r60.Stations[0]
	if r30.FeedLagSeconds < 8*60 || r60.FeedLagSeconds != 0 {
		t.Fatalf("lags %d and %d", r30.FeedLagSeconds, r60.FeedLagSeconds)
	}
	if a.ConfidencePct == nil || !reflect.DeepEqual(a.ConfidencePct, b.ConfidencePct) || a.HeardNear == nil || !reflect.DeepEqual(a.HeardNear, b.HeardNear) {
		t.Errorf("figures %+v %+v, heard %+v %+v", a.ConfidencePct, b.ConfidencePct, a.HeardNear, b.HeardNear)
	}
	if a.Evidence.Paths != 1 || b.Evidence.Paths != 2 {
		t.Errorf("evidence: %+v and %+v", a.Evidence, b.Evidence)
	}
}

// The sum for the figure runs over every ring, the shown evidence stops at the
// ring that is enough.
func TestChaseStrengthSumsAllRings(t *testing.T) {
	a, now := chaseAccWithPaths(t, 2000, 0, 0, 0, 1, 1)
	st, _, ev := chaseResult(a, now, 1800, -18, 0)
	if ev.Paths != 3 || math.Abs(st.pathSum-5) > 1e-9 {
		t.Errorf("paths %d, sum %v, want 3 and 5", ev.Paths, st.pathSum)
	}
}

// 50 stations on 5 bands over 750,000 reports: the cost of one full request.
func BenchmarkChaseCheck50(b *testing.B) {
	rng := rand.New(rand.NewSource(1))
	now := time.Now().Unix()
	bands := []string{"80m", "40m", "20m", "15m", "10m"}
	fields := []string{"JO", "JN", "IO", "FN", "EM", "PM", "KO", "QF", "GG"}
	loc := func() string { return fmt.Sprintf("%s%02dAB", fields[rng.Intn(len(fields))], rng.Intn(100)) }
	h := make([]MQTTMessage, 750000)
	for i := range h {
		h[i] = MQTTMessage{T: now - int64(1800*(len(h)-i)/len(h)), SC: fmt.Sprintf("K%dAB", rng.Intn(9000)), SL: loc(),
			RC: fmt.Sprintf("D%dXY", rng.Intn(4000)), RL: loc(), B: bands[rng.Intn(5)], MD: "FT8", RP: -10, Source: "mqtt"}
	}
	hub.Lock()
	orig := hub.history
	hub.history = h
	hub.Unlock()
	b.Cleanup(func() { hub.Lock(); hub.history = orig; hub.Unlock() })
	p := chaseCheckParams{qth: "JO32"}
	for j := 0; j < 50; j++ {
		p.calls = append(p.calls, chaseReq{call: fmt.Sprintf("K%dAB", j), band: bands[j%5],
			locator: maidenhead.FromLatLng(-40+float64(j)*2, -100+float64(j)*5, 4)})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := computeChaseCheck(context.Background(), p); err != nil {
			b.Fatal(err)
		}
	}
}

// The distance cache answers the same for every square, across the date line
// and at the pole, on the first call and on the second.
func TestChaseReachDistances(t *testing.T) {
	for _, sq := range []string{"RH91", "AR09", "FN31"} {
		a := newChaseAcc(chaseSpotAt("XX1AAA", "20m", sq).place, 2500)
		seen := 0
		for x := 0; x < 180; x++ {
			for y := 0; y < 180; y++ {
				want := haversineKm(a.dxLat, a.dxLon, float64(y)-90+0.5, float64(x)*2-180+1)
				dx := absInt(x - a.dxX)
				wantRing := max(min(dx, 180-dx), absInt(y-a.dxY))
				for i := 0; i < 2; i++ {
					km, ring, ok := a.reach(x, y)
					if ok != (wantRing <= a.maxRing) || ok && (ring != wantRing || math.Abs(km-want) > 1e-6) {
						t.Fatalf("%s to %d/%d: %v km, ring %d, %v, want %v km in ring %d", sq, x, y, km, ring, ok, want, wantRing)
					}
					if ok {
						seen++
					}
				}
			}
		}
		if seen == 0 {
			t.Errorf("%s reaches nothing", sq)
		}
	}
}
