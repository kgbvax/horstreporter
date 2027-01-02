package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"horstreporter/internal/maidenhead"
)

func getHeardSquares(t *testing.T, query string) (*httptest.ResponseRecorder, heardSquaresResponse) {
	t.Helper()
	heardSquaresAnswers.reset()
	t.Cleanup(heardSquaresAnswers.reset)
	rec := httptest.NewRecorder()
	heardSquaresHandler(rec, httptest.NewRequest(http.MethodGet, "/api/heard_squares?"+query, nil))
	var resp heardSquaresResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v; body %s", err, rec.Body.String())
		}
	}
	return rec, resp
}

func TestHeardSquaresCountsBothDirections(t *testing.T) {
	now := time.Now().Unix()
	withAreaHeardHistory(t, []MQTTMessage{
		// FN42 heard the area twice, from two places, and the area heard FN42 once.
		{T: now - 200, SC: "DL1AAA", SL: "JO31AA", RC: "K1ABC", RL: "fn42aa", B: "20m", MD: "FT8", RP: -10},
		{T: now - 100, SC: "DL1AAA", SL: "JO31AA", RC: "K1DEF", RL: "FN42LL", B: "20m", MD: "FT8", RP: 4},
		{T: now - 60, SC: "K1ABC", SL: "FN42AA", RC: "DL2BBB", RL: "JO31BB", B: "20m", MD: "FT4", RP: -20},
		{T: now - 50, SC: "K1ABC", SL: "FN42AA", RC: "DL2BBB", RL: "JO31BB", B: "15m", MD: "FT8", RP: 9},
		// Not in the window, not in the area, not PSKReporter.
		{T: now - 3000, SC: "K1ABC", SL: "FN42", RC: "DL2BBB", RL: "JO31BB", B: "20m", MD: "FT8"},
		{T: now - 60, SC: "K1ABC", SL: "FN42", RC: "W2XYZ", RL: "FN31", B: "20m", MD: "FT8"},
		{T: now - 60, SC: "DL2BBB", SL: "JO31BB", RC: "K1ABC", RL: "FN42", B: "20m", MD: "CW", RP: 30, Source: "rbn"},
	})
	rec, resp := getHeardSquares(t, "qth=JO31")
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("status %d, headers %v", rec.Code, rec.Header())
	}
	if resp.Reports != 4 || len(resp.Squares) != 1 || resp.WindowMinutes != 15 {
		t.Fatalf("resp = %+v", resp)
	}
	sq := resp.Squares[0]
	if sq.Square != "FN42" || sq.Score != 9 || len(sq.Bands) != 2 {
		t.Fatalf("square = %+v", sq)
	}
	// Two reports from FN42AA and one from FN42LL.
	want := heardSquareBand{Band: "20m", Reports: 3, HeardUs: 2, BestSNR: 4, Weight: 2.41}
	if sq.Bands[0] != want {
		t.Errorf("20m = %+v, want %+v", sq.Bands[0], want)
	}
	if b := sq.Bands[1]; b.Band != "15m" || b.HeardUs != 0 || b.Weight != 1 {
		t.Errorf("15m = %+v", b)
	}
}

func TestHeardSquaresFilters(t *testing.T) {
	now := time.Now().Unix()
	withAreaHeardHistory(t, []MQTTMessage{
		{T: now - 60, SC: "K1ABC", SL: "FN42AA", RC: "DL2BBB", RL: "JO31BB", B: "20m", MD: "FT8", RP: -16},
		{T: now - 60, SC: "K2ABC", SL: "FN31AA", RC: "DL2BBB", RL: "JO31BB", B: "20m", MD: "FT8", RP: -15},
		{T: now - 60, SC: "K3ABC", SL: "FN20AA", RC: "DL2BBB", RL: "JO31BB", B: "40m", MD: "FT8", RP: 0},
	})
	for q, want := range map[string]int{
		"":                                    3,
		"&min_snr_mode=cw":                    2,
		"&min_snr_mode=ssb":                   1,
		"&enabled_bands=20m":                  2,
		"&enabled_bands=20m&min_snr_mode=ssb": 0,
	} {
		_, resp := getHeardSquares(t, "qth=JO31"+q)
		if len(resp.Squares) != want || resp.Squares == nil {
			t.Errorf("%q: squares = %+v, want %d", q, resp.Squares, want)
		}
	}
}

func TestHeardSquaresNeedsALocator(t *testing.T) {
	for _, q := range []string{"", "qth=DL1AAA", "qth=JO"} {
		if rec, _ := getHeardSquares(t, q); rec.Code != http.StatusBadRequest {
			t.Errorf("%q: status = %d, want 400", q, rec.Code)
		}
	}
}

// The squares are those of the stream: the same messages through the stream's
// own match and filter, folded as the page folds them.
func TestHeardSquaresEqualTheStream(t *testing.T) {
	now := time.Now().Unix()
	locs := []string{"JO31AA", "JO32kl", "JO21", "FN42AA", "FN42ll", "PM95", "QF56OD12", "JO62", "", "KH54"}
	bands := []string{"20m", "40m", "15m"}
	var msgs []MQTTMessage
	for i := 0; i < 4000; i++ {
		msgs = append(msgs, MQTTMessage{T: now - int64(i%1100), SC: "A1A", RC: "B1B",
			SL: locs[(i*7)%len(locs)], RL: locs[(i*3+i/10)%len(locs)], B: bands[(i/7)%3], MD: "FT8", RP: (i*13)%50 - 28})
	}
	withAreaHeardHistory(t, msgs)
	for _, raw := range []string{"qth=JO31&rings=1", "qth=JO31&surroundings=true&min_snr_mode=cw", "qth=JO31&rings=2&enabled_bands=20m,15m"} {
		_, resp := getHeardSquares(t, raw)
		r := httptest.NewRequest(http.MethodGet, "/api/stream?"+raw, nil)
		sreq, err := parseStreamRequest(r)
		if err != nil {
			t.Fatal(err)
		}
		client := &Client{qthSet: maidenhead.QTHSquares(sreq.qth, sreq.surroundings)}
		if a := liveAreaForRequest(r, sreq.qth, sreq.surroundings, now); a != nil {
			client.areaActive, client.areaX, client.areaY, client.areaRings = true, a.x, a.y, a.Radius
		}
		type acc struct {
			snrs  []int
			bands map[string]int
		}
		want, total := map[string]*acc{}, 0
		for _, m := range msgs {
			if m.T < resp.Now-15*60 || m.T > resp.Now {
				continue
			}
			s, ok := matchAndCreateSpot(client, m, now)
			if !ok || !sreq.filter.spotAllowed(s) {
				continue
			}
			sq := s.Locator[:4]
			if want[sq] == nil {
				want[sq] = &acc{bands: map[string]int{}}
			}
			want[sq].snrs = append(want[sq].snrs, s.SNR)
			want[sq].bands[s.Band]++
			total++
		}
		if total == 0 || resp.Reports != total || len(resp.Squares) != len(want) {
			t.Fatalf("%s: %d reports in %d squares, want %d in %d", raw, resp.Reports, len(resp.Squares), total, len(want))
		}
		for _, got := range resp.Squares {
			w := want[got.Square]
			if w == nil || math.Abs(got.Score-topQuartileMeanSNR(w.snrs)) > 0.051 || len(got.Bands) != len(w.bands) {
				t.Fatalf("%s: %+v, want %+v", raw, got, w)
			}
			for _, b := range got.Bands {
				if b.Reports != w.bands[b.Band] {
					t.Errorf("%s %s %s: %d reports, want %d", raw, got.Square, b.Band, b.Reports, w.bands[b.Band])
				}
			}
		}
	}
}

func TestHeardSquaresCacheKeepsParametersApart(t *testing.T) {
	now := time.Now().Unix()
	withAreaHeardHistory(t, []MQTTMessage{
		{T: now - 60, SC: "K1ABC", SL: "FN42AA", RC: "DL2BBB", RL: "JO31BB", B: "20m", MD: "FT8", RP: -5},
	})
	heardSquaresAnswers.reset()
	t.Cleanup(heardSquaresAnswers.reset)
	get := func(v url.Values) string {
		rec := httptest.NewRecorder()
		heardSquaresHandler(rec, httptest.NewRequest(http.MethodGet, "/api/heard_squares?"+v.Encode(), nil))
		return rec.Body.String()
	}
	all := get(url.Values{"qth": {"JO31"}})
	if ssb := get(url.Values{"qth": {"JO31"}, "min_snr_mode": {"ssb"}}); ssb == all {
		t.Error("the SSB answer equals the answer for all reports")
	}
	hub.Lock()
	hub.history = nil
	hub.Unlock()
	if again := get(url.Values{"qth": {"jo31"}}); again != all {
		t.Errorf("the second read did not use the cache: %s", again)
	}
}

// active=1 only adds a part: the rest of the answer stays as it was, and the
// cache keeps both answers apart.
func TestHeardSquaresActiveIsAnExtra(t *testing.T) {
	now := time.Now().Unix()
	withAreaHeardHistory(t, []MQTTMessage{
		{T: now - 60, SC: "K1ABC", SL: "FN42AA", RC: "DL2BBB", RL: "JO31BB", B: "20m", MD: "FT8", RP: -10},
	})
	heardSquaresAnswers.reset()
	t.Cleanup(heardSquaresAnswers.reset)
	get := func(query string) (out map[string]json.RawMessage) {
		rec := httptest.NewRecorder()
		heardSquaresHandler(rec, httptest.NewRequest(http.MethodGet, "/api/heard_squares?"+query, nil))
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	plain, active := get("qth=JO31"), get("qth=JO31&active=1")
	if _, ok := plain["activity"]; ok {
		t.Error("activity without active=1")
	}
	// The history of a test does not cover 30 minutes: nothing is known.
	if got := string(active["activity"]); got != `{"known":false,"near":{},"blocks":{}}` {
		t.Errorf("activity = %s", got)
	}
	if string(plain["squares"]) != string(active["squares"]) || len(active) != len(plain)+1 {
		t.Errorf("plain %v, active %v", plain, active)
	}
}

func TestCountHeardActivity(t *testing.T) {
	now := int64(1_798_000_000)
	msg := func(age int64, sc, sl, rc, rl, band, source string) MQTTMessage {
		return MQTTMessage{T: now - age, SC: sc, SL: sl, RC: rc, RL: rl, B: band, MD: "FT8", Source: source}
	}
	a := countRegionActivity(historyWindow{msgs: []MQTTMessage{
		msg(60, "DL1AAA", "JO31AA", "K1ABC", "FN42AA", "20m", ""),
		// The same stations again, one from another square of the same block.
		msg(50, "dl1aaa", "JO32", "K1ABC", "FN43", "20m", ""),
		msg(40, "DL1AAA", "JO31AA", "K1ABC", "FN42AA", "15m", ""),
		msg(30, "W2XYZ", "FN42", "K1ABC", "FN42AA", "20m", ""),
		// Not PSKReporter, too old, no square.
		msg(20, "DL2BBB", "JO31", "W3RBN", "FN42", "20m", "rbn"),
		msg(2000, "DL3CCC", "JO31", "W3OLD", "FN42", "20m", ""),
		msg(20, "DL4DDD", "", "W3XX", "", "20m", ""),
	}}, now, now)
	area := cellReasonArea("JO31", true, nil)
	block := func(loc string) string { return stationBlockAnchor(stationBlockIndex(loc)) }

	got := countHeardActivity(a, area, streamClientFilter{})
	if !got.Known || got.Near["20m"] != 1 || got.Near["15m"] != 1 || len(got.Near) != 2 {
		t.Errorf("near = %+v", got)
	}
	if far := got.Blocks[block("FN42")]; far["20m"] != 2 || far["15m"] != 1 {
		t.Errorf("FN42 block = %v of %v", far, got.Blocks)
	}
	only := countHeardActivity(a, area, streamClientFilter{enabledBands: map[string]struct{}{"15m": {}}})
	if len(only.Near) != 1 || only.Blocks[block("FN42")]["20m"] != 0 || only.Blocks[block("FN42")]["15m"] != 1 {
		t.Errorf("15m only = %+v", only)
	}
	if none := countHeardActivity(nil, area, streamClientFilter{}); none.Known {
		t.Error("known without a walk")
	}
}
