package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBandFromWSPR(t *testing.T) {
	cases := []struct {
		band int
		want string
	}{
		{1, "160m"},
		{3, "80m"},
		{5, "60m"},
		{7, "40m"},
		{10, "30m"},
		{14, "20m"},
		{18, "17m"},
		{21, "15m"},
		{24, "12m"},
		{28, "10m"},
		{50, "6m"},
		{70, "4m"},
		{144, "2m"},
		{0, ""},    // MF
		{-1, ""},   // LF
		{432, ""},  // 70cm
		{1296, ""}, // 23cm
	}
	for _, c := range cases {
		if got := bandFromWSPR(c.band); got != c.want {
			t.Errorf("bandFromWSPR(%d) = %q, want %q", c.band, got, c.want)
		}
	}
}

func TestParseWSPRTime(t *testing.T) {
	// 2026-08-08 21:26:00 UTC
	ts, err := parseWSPRTime("2026-08-08 21:26:00")
	if err != nil {
		t.Fatalf("parseWSPRTime: %v", err)
	}
	if ts != 1786224360 {
		t.Errorf("parseWSPRTime = %d, want 1786224360", ts)
	}
	if _, err := parseWSPRTime("not a time"); err == nil {
		t.Error("parseWSPRTime should error on garbage")
	}
}

func TestIsWSPRSpotUsableForLive(t *testing.T) {
	// Valid band + valid receiver locator → usable.
	if !isWSPRSpotUsableForLive(MQTTMessage{B: "20m", RL: "JO31"}) {
		t.Error("20m + JO31 should be usable")
	}
	// Missing band → not usable.
	if isWSPRSpotUsableForLive(MQTTMessage{B: "", RL: "JO31"}) {
		t.Error("empty band should not be usable")
	}
	// Missing/invalid receiver locator → not usable.
	if isWSPRSpotUsableForLive(MQTTMessage{B: "20m", RL: ""}) {
		t.Error("empty receiver locator should not be usable")
	}
	if isWSPRSpotUsableForLive(MQTTMessage{B: "20m", RL: "W1AW"}) {
		t.Error("callsign as receiver locator should not be usable")
	}
}

func TestIsNonConditionsModeWSPR(t *testing.T) {
	// WSPR must be excluded from the FT8-calibrated conditions accumulator.
	if !isNonConditionsMode("WSPR") {
		t.Error("isNonConditionsMode(WSPR) = false, want true (excluded from FT8 baseline)")
	}
	if !isNonConditionsMode("wspr") {
		t.Error("isNonConditionsMode(wspr) = false, want true (case-insensitive)")
	}
}

func TestHandleWSPRSpotTXPower(t *testing.T) {
	// U1: TXPower from wsprSpot.Power must land on the MQTTMessage so the
	// nowcast can compute SSB/CW viability from SNR+Power. We verify via the
	// live broadcast path: handleWSPRSpot appends to hub.history, where we
	// can read TXPower back.
	savedClients := hub.clients
	savedHistory := hub.history
	defer func() {
		hub.Lock()
		hub.clients = savedClients
		hub.history = savedHistory
		hub.Unlock()
	}()
	hub.Lock()
	hub.clients = map[*Client]bool{}
	hub.history = nil
	hub.Unlock()

	cfg := wsprConfig{Enabled: true, Endpoint: "http://localhost", PollSeconds: 60, Verbose: false}
	now := int64(1786224360)

	// Happy path: Power 20W = 43 dBm → TXPower 43.
	handleWSPRSpot(wsprSpot{
		Time: "2026-08-08 21:26:00", Band: 14, RxSign: "DL1ABC", RxLoc: "JO31",
		TxSign: "KF5XYZ", TxLoc: "EM12", Distance: 8000, Frequency: 14097000,
		Power: 43, SNR: 5,
	}, now, cfg)
	hub.RLock()
	if len(hub.history) != 1 {
		hub.RUnlock()
		t.Fatalf("expected 1 spot in hub.history, got %d", len(hub.history))
	}
	if got := hub.history[0].TXPower; got != 43 {
		t.Errorf("TXPower = %d, want 43 (20W in dBm)", got)
	}
	if got := hub.history[0].Source; got != "wspr" {
		t.Errorf("Source = %q, want wspr", got)
	}
	hub.RUnlock()

	// Edge case: Power 0 (missing) → TXPower 0.
	hub.Lock()
	hub.history = nil
	hub.Unlock()
	handleWSPRSpot(wsprSpot{
		Time: "2026-08-08 21:26:00", Band: 14, RxSign: "DL1ABC", RxLoc: "JO31",
		TxSign: "KF5XYZ", TxLoc: "EM12", Distance: 8000, Frequency: 14097000,
		Power: 0, SNR: 2,
	}, now, cfg)
	hub.RLock()
	if len(hub.history) != 1 {
		hub.RUnlock()
		t.Fatalf("expected 1 spot after Power=0 case, got %d", len(hub.history))
	}
	if got := hub.history[0].TXPower; got != 0 {
		t.Errorf("TXPower = %d, want 0 for missing power", got)
	}
	hub.RUnlock()
}

// --- U3: WSPR HTTP poller (mock wspr.live via httptest) --------------------

// isolateWSPRPoll saves/restores the WSPR accounting counters and isolates the
// hub for a poller test.
func isolateWSPRPoll(t *testing.T) (before [7]int64) {
	t.Helper()
	hub.Lock()
	savedClients := hub.clients
	savedHistory := hub.history
	hub.clients = make(map[*Client]bool)
	hub.history = nil
	hub.Unlock()
	savedBaseline := dxBaseline
	dxBaseline = nil
	wsprSeen.reset()
	wsprCursor.reset()
	t.Cleanup(func() {
		hub.Lock()
		hub.clients = savedClients
		hub.history = savedHistory
		hub.Unlock()
		dxBaseline = savedBaseline
		wsprSeen.reset()
		wsprCursor.reset()
	})
	a, b, c, d, e, f, g := wsprAccounting.snapshot()
	return [7]int64{a, b, c, d, e, f, g}
}

func wsprDelta(after [7]int64, before [7]int64) (attempts, failures, rowsSeen, parsed, persisted, forwarded, droppedNoLoc int64) {
	for i := range after {
		after[i] -= before[i]
	}
	return after[0], after[1], after[2], after[3], after[4], after[5], after[6]
}

func wsprSnap() [7]int64 {
	a, b, c, d, e, f, g := wsprAccounting.snapshot()
	return [7]int64{a, b, c, d, e, f, g}
}

// wsprFixtureEnvelope is a synthetic response in the wspr.live API schema
// (callsigns anonymized, rows trimmed). Refresh if the upstream query/schema
// drifts.
const wsprFixtureEnvelope = `{
  "data": [
    {
      "time": "2026-08-08 21:26:00",
      "band": 14,
      "rx_sign": "dl1abc",
      "rx_loc": "JO31",
      "tx_sign": "KF5XYZ",
      "tx_loc": "EM12",
      "distance": 8000,
      "frequency": 14097000,
      "power": 43,
      "snr": 5
    },
    {
      "time": "2026-08-08 21:28:00",
      "band": 14,
      "rx_sign": "DL2ABC",
      "rx_loc": "JO32",
      "tx_sign": "",
      "tx_loc": "",
      "distance": 100,
      "frequency": 14097000,
      "power": 0,
      "snr": 2
    },
    {
      "time": "2026-08-08 21:30:00",
      "band": 999,
      "rx_sign": "DL3ABC",
      "rx_loc": "JO33",
      "tx_sign": "K5XYZ",
      "tx_loc": "EM10",
      "distance": 5000,
      "frequency": 50293000,
      "power": 30,
      "snr": 1
    },
    {
      "time": "2026-08-08 21:32:00",
      "band": 7,
      "rx_sign": "DL4ABC",
      "rx_loc": "JO40",
      "tx_sign": "K6XYZ",
      "tx_loc": "EM13",
      "distance": 7000,
      "frequency": 7040123,
      "power": 33,
      "snr": 0
    }
  ]
}`

func TestFetchWSPRSpotsParsesRows(t *testing.T) {
	before := isolateWSPRPoll(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept"); got != "application/json" {
			t.Errorf("Accept = %q, want application/json", got)
		}
		if got := r.Header.Get("User-Agent"); got != wsprUserAgent {
			t.Errorf("User-Agent = %q, want %q", got, wsprUserAgent)
		}
		if q := r.URL.Query().Get("query"); !strings.Contains(q, "wspr.rx") || !strings.Contains(q, "FORMAT JSON") {
			t.Errorf("query = %q, want a wspr.rx ClickHouse FORMAT JSON query", q)
		}
		_, _ = w.Write([]byte(wsprFixtureEnvelope))
	}))
	defer srv.Close()

	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	attempts, failures, rowsSeen, parsed, _, forwarded, _ := wsprDelta(wsprSnap(), before)
	if attempts != 1 {
		t.Errorf("pollAttempts delta = %d, want 1", attempts)
	}
	if failures != 0 {
		t.Errorf("pollFailures delta = %d, want 0", failures)
	}
	if rowsSeen != 4 {
		t.Errorf("rowsSeen delta = %d, want 4 (all rows iterated)", rowsSeen)
	}
	if parsed != 2 {
		t.Errorf("parsedSpots delta = %d, want 2 (row 2 missing tx_sign, row 3 unknown band)", parsed)
	}
	if forwarded != 2 {
		t.Errorf("forwardedSpots delta = %d, want 2 (rows 1 and 4 have valid rx locators)", forwarded)
	}

	hub.RLock()
	defer hub.RUnlock()
	if len(hub.history) != 2 {
		t.Fatalf("expected 2 live-forwarded WSPR spots, got %d", len(hub.history))
	}
	m := hub.history[0]
	if m.Source != "wspr" || m.MD != "WSPR" || m.B != "20m" {
		t.Errorf("Source/MD/B = %q/%q/%q, want wspr/WSPR/20m", m.Source, m.MD, m.B)
	}
	if m.SC != "DL1ABC" || m.RC != "KF5XYZ" {
		t.Errorf("SC/RC = %q/%q, want DL1ABC/KF5XYZ (receiver→transmitter, uppercased)", m.SC, m.RC)
	}
	if m.SL != "JO31" || m.RL != "EM12" {
		t.Errorf("SL/RL = %q/%q, want JO31/EM12", m.SL, m.RL)
	}
	// Hz → kHz conversion.
	if m.F != 14097.0 {
		t.Errorf("F = %v, want 14097 (Hz→kHz)", m.F)
	}
	if m.RP != 5 {
		t.Errorf("RP = %d, want 5 (snr)", m.RP)
	}
	if m.TXPower != 43 {
		t.Errorf("TXPower = %d, want 43", m.TXPower)
	}
	// Parsed ClickHouse DateTime string, not "now".
	if m.T != 1786224360 {
		t.Errorf("T = %d, want 1786224360 (parsed from the fixture time)", m.T)
	}
}

func TestFetchWSPRSpotsUnparseableTimeFallsBackToNow(t *testing.T) {
	isolateWSPRPoll(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"time":"garbage","band":14,"rx_sign":"DL1ABC","rx_loc":"JO31","tx_sign":"K1XYZ","tx_loc":"EM12","frequency":14097000,"power":43,"snr":5}]}`))
	}))
	defer srv.Close()

	nowBefore := time.Now().Unix()
	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	hub.RLock()
	defer hub.RUnlock()
	if len(hub.history) != 1 {
		t.Fatalf("expected 1 forwarded spot, got %d", len(hub.history))
	}
	nowAfter := time.Now().Unix()
	if got := hub.history[0].T; got < nowBefore || got > nowAfter {
		t.Fatalf("T = %d, want defaulted to now [%d..%d] for an unparseable time", got, nowBefore, nowAfter)
	}
}

func TestFetchWSPRSpotsDegradesOnNon200(t *testing.T) {
	before := isolateWSPRPoll(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	attempts, failures, rowsSeen, parsed, _, forwarded, _ := wsprDelta(wsprSnap(), before)
	if attempts != 1 || failures != 1 {
		t.Fatalf("attempts/failures delta = %d/%d, want 1/1", attempts, failures)
	}
	if rowsSeen != 0 || parsed != 0 || forwarded != 0 {
		t.Fatalf("expected no rows parsed or forwarded on HTTP 500, got %d/%d/%d", rowsSeen, parsed, forwarded)
	}
	hub.RLock()
	defer hub.RUnlock()
	if len(hub.history) != 0 {
		t.Fatalf("expected no spots on HTTP 500, got %d", len(hub.history))
	}
}

func TestFetchWSPRSpotsDegradesOnMalformedJSON(t *testing.T) {
	before := isolateWSPRPoll(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>gateway error page</html>"))
	}))
	defer srv.Close()

	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	attempts, failures, rowsSeen, parsed, _, _, _ := wsprDelta(wsprSnap(), before)
	if attempts != 1 || failures != 1 {
		t.Fatalf("attempts/failures delta = %d/%d, want 1/1", attempts, failures)
	}
	if rowsSeen != 0 || parsed != 0 {
		t.Fatalf("expected no rows parsed from malformed JSON, got %d/%d", rowsSeen, parsed)
	}
}

func TestFetchWSPRSpotsEmptyResultIsNotAFailure(t *testing.T) {
	before := isolateWSPRPoll(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()

	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	attempts, failures, rowsSeen, _, _, _, _ := wsprDelta(wsprSnap(), before)
	if attempts != 1 || failures != 0 {
		t.Fatalf("attempts/failures delta = %d/%d, want 1/0 (empty result is a valid poll)", attempts, failures)
	}
	if rowsSeen != 0 {
		t.Fatalf("rowsSeen delta = %d, want 0", rowsSeen)
	}
}

func TestFetchWSPRSpotsRecoversAfterFailure(t *testing.T) {
	// Degradation must not wedge the poller: a failing poll followed by a
	// good one still ingests (log + skip, never crash).
	before := isolateWSPRPoll(t)

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			http.Error(w, "temporary", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(wsprFixtureEnvelope))
	}))
	defer srv.Close()

	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})
	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	attempts, failures, _, _, _, _, _ := wsprDelta(wsprSnap(), before)
	if attempts != 2 || failures != 1 {
		t.Fatalf("attempts/failures delta = %d/%d, want 2/1", attempts, failures)
	}
	hub.RLock()
	defer hub.RUnlock()
	if len(hub.history) != 2 {
		t.Fatalf("expected the second poll to ingest 2 spots, got %d", len(hub.history))
	}
}
func TestFetchWSPRSpotsDedupsOverlappingPolls(t *testing.T) {
	before := isolateWSPRPoll(t)
	dupBefore := wsprAccounting.duplicateRows.Load()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(wsprFixtureEnvelope))
	}))
	defer srv.Close()

	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})
	hub.RLock()
	first := len(hub.history)
	hub.RUnlock()
	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	hub.RLock()
	second := len(hub.history)
	hub.RUnlock()
	if first == 0 || second != first {
		t.Fatalf("history after poll 1 = %d, after poll 2 = %d; want equal and > 0", first, second)
	}
	_, _, rowsSeen, parsed, _, forwarded, _ := wsprDelta(wsprSnap(), before)
	if rowsSeen != 8 {
		t.Errorf("rowsSeen delta = %d, want 8", rowsSeen)
	}
	if forwarded != int64(first) || parsed < forwarded {
		t.Errorf("parsed=%d forwarded=%d, want each spot forwarded once (%d)", parsed, forwarded, first)
	}
	if dup := wsprAccounting.duplicateRows.Load() - dupBefore; dup < int64(first) {
		t.Errorf("duplicateRows delta = %d, want >= %d", dup, first)
	}
}

func TestWSPRSeenSetPruneAndSeed(t *testing.T) {
	set := &wsprSeenSet{m: make(map[wsprKey]int64)}
	m := MQTTMessage{T: 1000, B: "20m", SC: "DL1ABC", RC: "K1XYZ", F: 14097.0, Source: "wspr"}
	if !set.markNew(m, 1000) {
		t.Fatal("first markNew should report new")
	}
	if set.markNew(m, 1001) {
		t.Fatal("second markNew should report duplicate")
	}
	// The repeat at 1001 renewed the key.
	set.prune(1000 + wsprSeenTTL + 1)
	if set.markNew(m, 1002) {
		t.Fatal("a key renewed by a repeat must outlive the TTL of its first sighting")
	}
	set.prune(1002 + wsprSeenTTL + 1)
	if !set.markNew(m, 2000) {
		t.Fatal("after prune the key should be new again")
	}

	seeded := &wsprSeenSet{m: make(map[wsprKey]int64)}
	seeded.seedFromHistory([]MQTTMessage{m}, m.T+10)
	if seeded.markNew(m, m.T+20) {
		t.Fatal("seeded key should be a duplicate")
	}
}

// --- id cursor: polls after the first ask only for rows not read yet --------

// wsprFakeRow is one row of the fake wspr.rx table used by the cursor tests.
type wsprFakeRow struct {
	id   uint64
	time string
	rx   string
}

var wsprIDBoundRe = regexp.MustCompile(`AND id > (\d+)`)
var wsprTimeBoundRe = regexp.MustCompile(`time > now\(\) - (\d+)`)

// wsprTimeAgo is the wspr.rx time string of a slot that began ago seconds ago.
func wsprTimeAgo(ago int64) string {
	return time.Unix(time.Now().Unix()-ago, 0).UTC().Format("2006-01-02 15:04:05")
}

// wsprFakeTable serves rows like wspr.live does: the rows inside the time
// bound of the query and, with an id bound, above it. It records each query
// it receives.
type wsprFakeTable struct {
	rows    []wsprFakeRow
	queries []string
	status  int  // non-zero: answer the next request with this status
	cut     bool // answer the next request with a body that ends early
}

func (f *wsprFakeTable) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("query")
	f.queries = append(f.queries, q)
	if f.status != 0 {
		http.Error(w, "temporary", f.status)
		f.status = 0
		return
	}
	var after uint64
	if m := wsprIDBoundRe.FindStringSubmatch(q); m != nil {
		after, _ = strconv.ParseUint(m[1], 10, 64)
	}
	var oldest int64
	if m := wsprTimeBoundRe.FindStringSubmatch(q); m != nil {
		lookback, _ := strconv.ParseInt(m[1], 10, 64)
		oldest = time.Now().Unix() - lookback
	}
	var b strings.Builder
	b.WriteString(`{"meta":[],"data":[`)
	n := 0
	for _, row := range f.rows {
		if row.id <= after {
			continue
		}
		if ts, err := parseWSPRTime(row.time); err != nil || ts <= oldest {
			continue
		}
		if n > 0 {
			b.WriteString(",")
		}
		n++
		fmt.Fprintf(&b, `{"id":%d,"time":%q,"band":14,"rx_sign":%q,"rx_loc":"JO62","tx_sign":"K1ABC","tx_loc":"FN31","distance":6000,"frequency":14097000,"power":23,"snr":-20}`,
			row.id, row.time, row.rx)
	}
	fmt.Fprintf(&b, `],"rows":%d}`, n)
	body := b.String()
	if f.cut {
		f.cut = false
		body = body[:len(body)-20]
	}
	_, _ = io.WriteString(w, body)
}

// wsprIDBound returns the id bound of a poll query, 0 when it has none. It
// also checks the time window: 300 s without an id bound, the wider cursor
// window with one.
func wsprIDBound(t *testing.T, q string) uint64 {
	t.Helper()
	var v uint64
	lookback := wsprLookbackSeconds
	if m := wsprIDBoundRe.FindStringSubmatch(q); m != nil {
		v, _ = strconv.ParseUint(m[1], 10, 64)
		lookback = wsprCursorLookbackSeconds
	}
	if !strings.Contains(q, "time > now() - "+strconv.Itoa(lookback)+" ") {
		t.Fatalf("poll query has the wrong time window, want %d s: %s", lookback, q)
	}
	return v
}

const wsprTestBaseID = 13927700000

func TestFetchWSPRSpotsSecondPollAsksOnlyForNewerRows(t *testing.T) {
	before := isolateWSPRPoll(t)

	table := &wsprFakeTable{}
	// More rows than the margin, so the second poll has rows to leave out.
	const firstRows = 3 * wsprCursorMargin
	for i := 0; i < firstRows; i++ {
		table.rows = append(table.rows, wsprFakeRow{wsprTestBaseID + uint64(i) + 1, wsprTimeAgo(120), fmt.Sprintf("DL%dRX", i)})
	}
	srv := httptest.NewServer(table)
	defer srv.Close()

	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})
	table.rows = append(table.rows, wsprFakeRow{wsprTestBaseID + firstRows + 1, wsprTimeAgo(60), "DL0NEW"})
	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	if len(table.queries) != 2 {
		t.Fatalf("got %d requests, want 2", len(table.queries))
	}
	if got := wsprIDBound(t, table.queries[0]); got != 0 {
		t.Fatalf("first poll has id bound %d, want the full window", got)
	}
	want := uint64(wsprTestBaseID + firstRows - wsprCursorMargin)
	if got := wsprIDBound(t, table.queries[1]); got != want {
		t.Fatalf("second poll id bound = %d, want %d (highest id seen minus the margin)", got, want)
	}
	_, failures, rowsSeen, parsed, _, _, _ := wsprDelta(wsprSnap(), before)
	if failures != 0 {
		t.Fatalf("failures = %d, want 0", failures)
	}
	// Poll 2 downloads the margin rows and the new row, not the window again.
	if want := int64(firstRows + wsprCursorMargin + 1); rowsSeen != want {
		t.Errorf("rowsSeen = %d, want %d", rowsSeen, want)
	}
	if parsed != firstRows+1 {
		t.Errorf("parsed = %d, want %d (each spot once)", parsed, firstRows+1)
	}
}

func TestFetchWSPRSpotsFailedPollResetsToFullWindow(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail func(*wsprFakeTable)
	}{
		{"http error", func(f *wsprFakeTable) { f.status = http.StatusServiceUnavailable }},
		{"body ends early", func(f *wsprFakeTable) { f.cut = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := isolateWSPRPoll(t)
			table := &wsprFakeTable{}
			for i := uint64(1); i <= 2*wsprCursorMargin; i++ {
				table.rows = append(table.rows, wsprFakeRow{wsprTestBaseID + i, wsprTimeAgo(120), fmt.Sprintf("DL%dRX", i)})
			}
			srv := httptest.NewServer(table)
			defer srv.Close()
			cfg := wsprConfig{Enabled: true}

			fetchWSPRSpots(srv.Client(), srv.URL, cfg) // full window, sets the cursor
			tc.fail(table)
			// Rows that arrive while the poll fails must not be skipped.
			table.rows = append(table.rows, wsprFakeRow{wsprTestBaseID + 2*wsprCursorMargin + 1, wsprTimeAgo(60), "DL0LOST"})
			fetchWSPRSpots(srv.Client(), srv.URL, cfg) // cursor poll, fails
			fetchWSPRSpots(srv.Client(), srv.URL, cfg) // must be a full window again
			fetchWSPRSpots(srv.Client(), srv.URL, cfg) // cursor is back

			if len(table.queries) != 4 {
				t.Fatalf("got %d requests, want 4", len(table.queries))
			}
			bounds := make([]uint64, 4)
			for i, q := range table.queries {
				bounds[i] = wsprIDBound(t, q)
			}
			if bounds[0] != 0 || bounds[1] == 0 || bounds[2] != 0 || bounds[3] == 0 {
				t.Fatalf("id bounds = %v, want [0, >0, 0, >0]", bounds)
			}
			_, failures, _, parsed, _, _, _ := wsprDelta(wsprSnap(), before)
			if failures != 1 {
				t.Errorf("failures = %d, want 1", failures)
			}
			if want := int64(2*wsprCursorMargin + 1); parsed != want {
				t.Errorf("parsed = %d, want %d (each spot once, none lost)", parsed, want)
			}
		})
	}
}

// A spot uploaded late has an old slot time but a new, high id. The cursor
// poll must return it although newer slots were read before, also when its
// slot is older than the 300 s of the full-window poll. A spot older than the
// hub's ordering slack is stored but kept out of hub.history.
func TestFetchWSPRSpotsCursorIngestsLateRows(t *testing.T) {
	before := isolateWSPRPoll(t)
	lateBefore := wsprAccounting.lateSpots.Load()

	table := &wsprFakeTable{}
	for i := uint64(1); i <= 2*wsprCursorMargin; i++ {
		table.rows = append(table.rows, wsprFakeRow{wsprTestBaseID + i, wsprTimeAgo(120), fmt.Sprintf("DL%dRX", i)})
	}
	srv := httptest.NewServer(table)
	defer srv.Close()

	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})
	next := uint64(wsprTestBaseID + 2*wsprCursorMargin + 1)
	lateTime := wsprTimeAgo(240)                                // two slots older than rows already read
	veryLateTime := wsprTimeAgo(wsprLookbackSeconds + 420)      // outside the full window
	tooLateTime := wsprTimeAgo(wsprCursorLookbackSeconds + 120) // outside the cursor window
	table.rows = append(table.rows,
		wsprFakeRow{next, lateTime, "DL0LATE"},
		wsprFakeRow{next + 1, veryLateTime, "DL0VERYLATE"},
		wsprFakeRow{next + 2, tooLateTime, "DL0TOOLATE"},
		wsprFakeRow{next + 3, wsprTimeAgo(0), "DL0NEW"},
	)
	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})
	// The margin rows come again; a spot is still ingested once.
	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	if got := wsprIDBound(t, table.queries[1]); got == 0 {
		t.Fatal("second poll has no id bound")
	}
	_, failures, _, parsed, _, forwarded, _ := wsprDelta(wsprSnap(), before)
	late := wsprAccounting.lateSpots.Load() - lateBefore
	if want := int64(2*wsprCursorMargin + 3); failures != 0 || parsed != want || forwarded != want-1 || late != 1 {
		t.Fatalf("failures/parsed/forwarded/late = %d/%d/%d/%d, want 0/%d/%d/1", failures, parsed, forwarded, late, want, want-1)
	}
	lateT, _ := parseWSPRTime(lateTime)
	hub.RLock()
	defer hub.RUnlock()
	inHistory := map[string]bool{}
	for _, m := range hub.history {
		inHistory[m.SC] = true
		if m.SC == "DL0LATE" && m.T != lateT {
			t.Errorf("late row has T %d, want its slot time %d", m.T, lateT)
		}
	}
	if !inHistory["DL0LATE"] || !inHistory["DL0NEW"] {
		t.Errorf("history has DL0LATE=%v DL0NEW=%v, want both", inHistory["DL0LATE"], inHistory["DL0NEW"])
	}
	if inHistory["DL0VERYLATE"] {
		t.Error("a row older than the hub's ordering slack must not go into hub.history")
	}
	if inHistory["DL0TOOLATE"] {
		t.Error("a row outside the cursor window was ingested")
	}
}

// The spots a late WSPR row feeds must not depend on the hub: it still reaches
// the per-source climatology that the broadcast funnel feeds.
func TestIngestWSPRMessageLateFeedsPropBaseline(t *testing.T) {
	isolateWSPRPoll(t)
	saved := propBaseline
	propBaseline = newPropBaselineEngine("", "")
	t.Cleanup(func() { propBaseline = saved })

	m := MQTTMessage{
		T: time.Now().Unix() - 900, SC: "DL1ABC", SL: "JO31", RC: "K1XYZ", RL: "EM12",
		B: "20m", MD: "WSPR", RP: -20, Source: "wspr",
	}
	ingestWSPRMessage(m, false)

	hub.RLock()
	n := len(hub.history)
	hub.RUnlock()
	if n != 0 {
		t.Fatalf("hub.history has %d messages, want 0", n)
	}
	propBaseline.mu.Lock()
	buckets := len(propBaseline.buckets)
	propBaseline.mu.Unlock()
	if buckets != 1 {
		t.Fatalf("propBaseline has %d buckets, want 1", buckets)
	}
}

func TestWSPRPollCursor(t *testing.T) {
	c := &wsprPollCursor{}
	if got := c.begin(); got != 0 {
		t.Fatalf("unset cursor begins at %d, want 0", got)
	}
	// A response without ids (or with ids under the margin) sets no bound.
	c.complete(0)
	if got := c.begin(); got != 0 {
		t.Fatalf("cursor without ids begins at %d, want 0", got)
	}
	c.complete(wsprTestBaseID)
	want := uint64(wsprTestBaseID - wsprCursorMargin)
	if got := c.begin(); got != want {
		t.Fatalf("cursor begins at %d, want %d", got, want)
	}
	// A lower id never moves the cursor back.
	c.complete(wsprTestBaseID - 5000)
	if got := c.begin(); got != want {
		t.Fatalf("cursor moved back to %d, want %d", got, want)
	}
	// A higher id clears the count of polls without one.
	c.complete(wsprTestBaseID + 1)
	want++
	if got := c.begin(); got != want {
		t.Fatalf("cursor begins at %d, want %d", got, want)
	}
	// Cursor polls without a new id (no rows, or only the margin rows again):
	// the cursor holds, then drops to the full window.
	for i := 1; i < wsprCursorMaxEmptyPolls; i++ {
		c.complete(wsprTestBaseID)
		if got := c.begin(); got != want {
			t.Fatalf("after %d polls without a new id cursor begins at %d, want %d", i, got, want)
		}
	}
	c.complete(0)
	if got := c.begin(); got != 0 {
		t.Fatalf("after %d empty polls cursor begins at %d, want 0", wsprCursorMaxEmptyPolls, got)
	}
	c.complete(wsprTestBaseID)
	c.reset()
	if got := c.begin(); got != 0 {
		t.Fatalf("reset cursor begins at %d, want 0", got)
	}
}

func TestDecodeWSPRRowsReadsID(t *testing.T) {
	for _, body := range []string{
		`{"data":[{"id":13927775580,"band":14}]}`,
		`{"data":[{"id":"13927775580","band":14}]}`,
	} {
		var got wsprID
		if _, err := decodeWSPRRows(strings.NewReader(body), func(s wsprSpot) { got = s.ID }); err != nil || got != 13927775580 {
			t.Errorf("%s: id = %d, err = %v", body, got, err)
		}
	}
}
