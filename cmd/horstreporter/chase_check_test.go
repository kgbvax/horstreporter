package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func getChaseCheck(t *testing.T, q url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/chase_check?"+q.Encode(), nil)
	rec := httptest.NewRecorder()
	chaseCheckHandler(rec, req)
	return rec
}

// chaseHistory: the home area is JO32 (3x3 block around it). The DX area is
// FN31 (New England). One FT8 path JO32 -> FN42 with 6 reports at 0 dB, two
// FN20 -> JO32 path at -20 dB, and one FN20 -> FN03 path that does not reach
// the home area. Noise that must not count: an RBN report, a report on 40m,
// and a report that is older than the window.
func chaseHistory(now int64) []MQTTMessage {
	var h []MQTTMessage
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

	// No report on 15m: no evidence, and the empty result says so.
	w40 := chaseStationOf(t, out, "W1AW", "15m")
	if w40.Evidence == nil || w40.Evidence.Paths != 0 || w40.ConfidencePct == nil || *w40.ConfidencePct != (chaseConfidence{}) || w40.SNRDb != nil || w40.Evidence.NearestKm != nil {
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

func TestChaseConfidenceOf(t *testing.T) {
	one := 100 * (1 - math.Exp(-0.5))
	two := 100 * (1 - math.Exp(-1))
	for name, c := range map[string]struct {
		paths []chaseSample
		want  chaseConfidence
	}{
		"no paths":         {nil, chaseConfidence{}},
		"zero weight":      {[]chaseSample{{0, 10}}, chaseConfidence{}},
		"one strong path":  {[]chaseSample{{1, 5}}, chaseConfidence{FT8: int(math.Round(one)), CW: int(math.Round(one)), SSB: int(math.Round(one))}},
		"one weak path":    {[]chaseSample{{1, -10}}, chaseConfidence{FT8: int(math.Round(one)), CW: int(math.Round(one))}},
		"below cw floor":   {[]chaseSample{{1, -20}}, chaseConfidence{FT8: int(math.Round(one))}},
		"two paths, split": {[]chaseSample{{1, 5}, {1, -10}}, chaseConfidence{FT8: int(math.Round(two)), CW: int(math.Round(two)), SSB: int(math.Round(two / 2))}},
	} {
		if got := chaseConfidenceOf(c.paths, -18, 0); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
	// More evidence gives more confidence; six near paths are above 90 %.
	var six []chaseSample
	for i := 0; i < 6; i++ {
		six = append(six, chaseSample{1, 0})
	}
	if got := chaseConfidenceOf(six, -18, 0); got.SSB < 90 {
		t.Errorf("six paths: %+v", got)
	}
}

// One scan serves every entry: a band filter, the source filter, a window
// filter and both directions, with the allocation-free hot path.
func TestChaseScanOnePass(t *testing.T) {
	now := time.Now().Unix()
	h := chaseHistory(now)
	home := explicitLiveArea("JO32", 1)
	fn31 := chasePlace{lat: 42.5, lon: -71, locator: "FN31"}
	a20, a40, aFar := newChaseAcc(fn31, 2000), newChaseAcc(fn31, 2000), newChaseAcc(chasePlace{lat: 0, lon: -150, locator: "AJ00"}, 2000)
	chaseScan(h, []*chaseAcc{a20, a40, aFar, nil}, []string{"20m", "40m", "20m", "20m"}, home, now-1800, now)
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
	chaseScan(h, []*chaseAcc{a}, []string{"20m"}, explicitLiveArea("JO32", 1), now-1800, now)
	conf, snr, ev := chaseResult(a, now, 1800, -18, 0)
	if len(a.paths) != 1 || ev.DXToUs != 6 {
		t.Fatalf("paths %d dx_to_us %d, want 1 and 6", len(a.paths), ev.DXToUs)
	}
	if ev.Paths != 1 || ev.Reports != 6 || snr.Best != -10 || conf.FT8 > 40 {
		t.Errorf("result: %+v %+v %+v", conf, snr, ev)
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
