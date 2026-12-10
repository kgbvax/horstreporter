package main

import (
	"encoding/json"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// newControlServer builds a server whose PSTrotator client sends to a loopback
// UDP socket the test owns. It returns the server and a function that reads the
// next datagram the client sent. The antenna poller is not started.
func newControlServer(t *testing.T, controlPermitted bool, modes []string) (*server, func() string) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("bind UDP sink: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	cfg := serviceConfig{
		ControlPermitted: controlPermitted,
		AllowedModes:     modes,
		Timeout:          400 * time.Millisecond,
		PSTHost:          "127.0.0.1",
		PSTPort:          conn.LocalAddr().(*net.UDPAddr).Port,
		Station:          stationConfig{Name: "Home", Lat: 52.5, Lng: 13.4, Locator: " jo62qm "},
	}
	s := &server{cfg: cfg, client: newPSTUDPClient(cfg)}
	read := func() string {
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		buf := make([]byte, 2048)
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			t.Fatalf("no UDP datagram arrived: %v", err)
		}
		return string(buf[:n])
	}
	return s, read
}

func postJSON(h http.HandlerFunc, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON: %v (%s)", err, rec.Body.String())
	}
	return out
}

func TestHandleRotate_Gates(t *testing.T) {
	cases := []struct {
		name       string
		permitted  bool
		method     string
		body       string
		wantStatus int
	}{
		{"wrong method", true, http.MethodGet, "", http.StatusMethodNotAllowed},
		{"control disabled by agent", false, http.MethodPost, `{"permit_control":true,"azimuth_deg":90}`, http.StatusForbidden},
		{"invalid JSON", true, http.MethodPost, `{`, http.StatusBadRequest},
		{"user did not permit control", true, http.MethodPost, `{"permit_control":false,"azimuth_deg":90}`, http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _ := newControlServer(t, c.permitted, nil)
			rec := httptest.NewRecorder()
			s.handleRotate(rec, httptest.NewRequest(c.method, "/v1/antenna/rotate", strings.NewReader(c.body)))
			if rec.Code != c.wantStatus {
				t.Fatalf("status %d, want %d (%s)", rec.Code, c.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestHandleRotate_SendsCommandAndStartsFastPolling(t *testing.T) {
	s, read := newControlServer(t, true, nil)
	rec := postJSON(s.handleRotate, "/v1/antenna/rotate", `{"permit_control":true,"azimuth_deg":-90}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if got, want := read(), "<PST><TRACK>0</TRACK><AZIMUTH>270.0</AZIMUTH></PST>\r"; got != want {
		t.Errorf("PSTrotator got %q, want %q", got, want)
	}
	resp := decodeBody(t, rec)
	if resp["ok"] != true || resp["azimuth_deg"] != 270.0 || resp["fast_polling_enabled"] != true {
		t.Errorf("unexpected response %v", resp)
	}
	if got := s.currentPollInterval(); got != fastPollInterval {
		t.Errorf("poll interval %v, want fast %v", got, fastPollInterval)
	}
}

func TestHandleMode(t *testing.T) {
	t.Run("gates", func(t *testing.T) {
		s, _ := newControlServer(t, true, nil)
		rec := httptest.NewRecorder()
		s.handleMode(rec, httptest.NewRequest(http.MethodGet, "/v1/antenna/mode", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET status %d, want 405", rec.Code)
		}
		if rec = postJSON(s.handleMode, "/v1/antenna/mode", `{`); rec.Code != http.StatusBadRequest {
			t.Errorf("bad JSON status %d, want 400", rec.Code)
		}
		if rec = postJSON(s.handleMode, "/v1/antenna/mode", `{"permit_control":false,"mode":"forward"}`); rec.Code != http.StatusForbidden {
			t.Errorf("no permit status %d, want 403", rec.Code)
		}
		off, _ := newControlServer(t, false, nil)
		if rec = postJSON(off.handleMode, "/v1/antenna/mode", `{"permit_control":true,"mode":"forward"}`); rec.Code != http.StatusForbidden {
			t.Errorf("control off status %d, want 403", rec.Code)
		}
	})
	t.Run("mode not allowed", func(t *testing.T) {
		s, _ := newControlServer(t, true, []string{"forward"})
		rec := postJSON(s.handleMode, "/v1/antenna/mode", `{"permit_control":true,"mode":"bidirectional"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400 (%s)", rec.Code, rec.Body.String())
		}
	})
	t.Run("sends command and remembers mode", func(t *testing.T) {
		s, read := newControlServer(t, true, []string{"forward", "bidirectional"})
		rec := postJSON(s.handleMode, "/v1/antenna/mode", `{"permit_control":true,"mode":"bi"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
		}
		if got, want := read(), "<PST><TRACK>1</TRACK></PST>\r"; got != want {
			t.Errorf("PSTrotator got %q, want %q", got, want)
		}
		if resp := decodeBody(t, rec); resp["mode"] != "bidirectional" {
			t.Errorf("response mode %v, want bidirectional", resp["mode"])
		}
		if got := s.client.getKnownMode(); got != "bidirectional" {
			t.Errorf("known mode %q, want bidirectional", got)
		}
	})
}

func TestHandleStation(t *testing.T) {
	s, _ := newControlServer(t, true, nil)
	rec := httptest.NewRecorder()
	s.handleStation(rec, httptest.NewRequest(http.MethodGet, "/v1/station", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	st, _ := decodeBody(t, rec)["station"].(map[string]any)
	if st["name"] != "Home" || st["locator"] != "JO62QM" || st["lat"] != 52.5 || st["lng"] != 13.4 {
		t.Errorf("unexpected station %v", st)
	}
	rec = httptest.NewRecorder()
	s.handleStation(rec, httptest.NewRequest(http.MethodPost, "/v1/station", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodGet {
		t.Errorf("POST status %d allow %q, want 405 GET", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestWithCORS(t *testing.T) {
	var called bool
	h := withCORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodOptions, "/v1/status", nil)
	req.Header.Set("Origin", "https://horst.example.org")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || called {
		t.Errorf("preflight status %d, handler called %v; want 204 and not called", rec.Code, called)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://horst.example.org" {
		t.Errorf("allow-origin %q, want the request origin", got)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
	if !called {
		t.Error("GET did not reach the wrapped handler")
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("allow-origin %q, want * when no Origin header", got)
	}
}

func TestPollState_FastPollingEndsNearTarget(t *testing.T) {
	s := &server{}
	if got := s.currentPollInterval(); got != normalPollInterval {
		t.Fatalf("idle interval %v, want %v", got, normalPollInterval)
	}
	s.beginFastPollingForTarget(370) // wraps to 10
	if got := s.currentPollInterval(); got != fastPollInterval {
		t.Fatalf("interval %v, want fast", got)
	}
	// 10 degrees target: tolerance is 1 degree. 5 degrees away keeps fast polling on.
	s.updatePollState(rotatorState{AzimuthDeg: 15}, nil)
	if got := s.currentPollInterval(); got != fastPollInterval {
		t.Errorf("interval %v, want fast while far from target", got)
	}
	// A failed poll keeps the previous state and the error.
	s.updatePollState(rotatorState{}, errTest)
	if s.pollState.lastErr == nil || s.pollState.state.AzimuthDeg != 15 {
		t.Errorf("poll error not recorded or state overwritten: %+v", s.pollState)
	}
	s.updatePollState(rotatorState{AzimuthDeg: 10.5}, nil)
	if got := s.currentPollInterval(); got != normalPollInterval {
		t.Errorf("interval %v, want normal once within 10%% of target", got)
	}
}

var errTest = &testError{}

type testError struct{}

func (*testError) Error() string { return "boom" }

func TestAzimuthHelpers(t *testing.T) {
	norm := map[float64]float64{0: 0, 360: 0, 370: 10, -90: 270, 725: 5}
	for in, want := range norm {
		if got := normalizeAzimuth(in); math.Abs(got-want) > 1e-9 {
			t.Errorf("normalizeAzimuth(%v)=%v want %v", in, got, want)
		}
	}
	if normalizeAzimuth(math.NaN()) != 0 || normalizeAzimuth(math.Inf(1)) != 0 {
		t.Error("non-finite azimuth must normalize to 0")
	}
	if got := angularDistanceDeg(350, 10); got != 20 {
		t.Errorf("angularDistanceDeg(350,10)=%v want 20", got)
	}
	if got := angularDistanceDeg(90, 270); got != 180 {
		t.Errorf("angularDistanceDeg(90,270)=%v want 180", got)
	}
	if !withinTenPercentOfTarget(100, 100) || !withinTenPercentOfTarget(95, 100) || withinTenPercentOfTarget(80, 100) {
		t.Error("withinTenPercentOfTarget tolerance wrong")
	}
	if got := buildRotateCommand(-1); got != "<PST><TRACK>0</TRACK><AZIMUTH>359.0</AZIMUTH></PST>" {
		t.Errorf("buildRotateCommand(-1)=%q", got)
	}
}

func TestModeHelpers(t *testing.T) {
	norm := map[string]string{
		"": "forward", "forward": "forward", "FORWARD": "forward", "weird": "forward",
		"back": "backward", "reverse": "backward", "Backward": "backward",
		"bi": "bidirectional", "bi-directional": "bidirectional", " bidirectional ": "bidirectional",
	}
	for in, want := range norm {
		if got := normalizeMode(in); got != want {
			t.Errorf("normalizeMode(%q)=%q want %q", in, got, want)
		}
	}
	if got := splitModes("forward, back,reverse,bi"); !reflect.DeepEqual(got, []string{"forward", "backward", "bidirectional"}) {
		t.Errorf("splitModes dedupe = %v", got)
	}
	if !hasMode([]string{"forward", "bidirectional"}, "BI") || hasMode([]string{"forward"}, "reverse") {
		t.Error("hasMode wrong")
	}
	if got := buildModeCommand("bi"); got != "<PST><TRACK>1</TRACK></PST>" {
		t.Errorf("buildModeCommand(bi)=%q", got)
	}
	if got := buildModeCommand("reverse"); got != "<PST><TRACK>0</TRACK></PST>" {
		t.Errorf("buildModeCommand(reverse)=%q", got)
	}
	replies := map[string]string{
		"MODE:1": "bidirectional", "mode:0": "forward", "Bi-Directional": "bidirectional",
		"backward": "backward", "reverse": "backward", "forward": "forward", "garbage": "",
	}
	for in, want := range replies {
		if got := parseMode(in); got != want {
			t.Errorf("parseMode(%q)=%q want %q", in, got, want)
		}
	}
}

func TestKnownModeAndQueryBackoff(t *testing.T) {
	c := newPSTUDPClient(serviceConfig{})
	if got := c.getKnownMode(); got != "forward" {
		t.Errorf("default known mode %q, want forward", got)
	}
	c.setKnownMode("reverse")
	if got := c.getKnownMode(); got != "backward" {
		t.Errorf("known mode %q, want backward", got)
	}
	c.lastKnownMode = ""
	if got := c.getKnownMode(); got != "forward" {
		t.Errorf("empty known mode %q, want forward", got)
	}

	if !c.shouldQueryModeNow() {
		t.Error("first MODE? query must be allowed")
	}
	if c.shouldQueryModeNow() {
		t.Error("second MODE? query inside the interval must wait")
	}
	c.backoffModeQuery(errTest)
	if c.modeQueryBackoff != modeQueryBaseInterval {
		t.Errorf("first backoff %v, want %v", c.modeQueryBackoff, modeQueryBaseInterval)
	}
	for i := 0; i < 12; i++ {
		c.backoffModeQuery(errTest)
	}
	if c.modeQueryBackoff != modeQueryMaxInterval {
		t.Errorf("backoff %v, want cap %v", c.modeQueryBackoff, modeQueryMaxInterval)
	}
	c.resetModeQueryBackoff()
	if c.modeQueryBackoff != 0 {
		t.Errorf("backoff %v after reset, want 0", c.modeQueryBackoff)
	}
}

func TestLocatorToLatLngAndFirstNonEmpty(t *testing.T) {
	cases := []struct {
		loc      string
		lat, lng float64
	}{
		{"JO", 55, 10},
		{"jo62", 52.5, 13},
		// JO62QM: field J=9, O=14; square 6, 2; subsquare Q=16, M=12.
		{"JO62QM", float64(14*10-90) + 2 + 12*(2.5/60.0) + 2.5/120.0, float64(9*20-180) + 6*2 + 16*(5.0/60.0) + 5.0/120.0},
	}
	for _, c := range cases {
		lat, lng := locatorToLatLng(c.loc)
		if math.Abs(lat-c.lat) > 1e-9 || math.Abs(lng-c.lng) > 1e-9 {
			t.Errorf("locatorToLatLng(%q)=(%v,%v) want (%v,%v)", c.loc, lat, lng, c.lat, c.lng)
		}
	}
	if lat, lng := locatorToLatLng("J"); lat != 0 || lng != 0 {
		t.Errorf("short locator gave (%v,%v), want (0,0)", lat, lng)
	}
	if got := firstNonEmpty("", "", "x", "y"); got != "x" {
		t.Errorf("firstNonEmpty=%q want x", got)
	}
	if got := firstNonEmpty("", ""); got != "" {
		t.Errorf("firstNonEmpty of empties=%q want empty", got)
	}
}
