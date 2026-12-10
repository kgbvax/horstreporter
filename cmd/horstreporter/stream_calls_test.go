package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Machine-client support: PSKReporter `f` / `t_tx` parsing and the opt-in
// calls=true v1 stream frame.

// realPSKRPayload is a full PSKReporter v2 payload as seen on the live feed.
const realPSKRPayload = `{"sq":75191951747,"f":7075404,"md":"FT8","rp":-14,"t":1795479045,"t_tx":1795479030,"sc":"DL9ET","sl":"JO32WE","rc":"UW5ZM","rl":"KN57WE","sa":230,"ra":288,"b":"40m"}`

func TestIngestPSKRMessageParsesFreqAndTxPeriod(t *testing.T) {
	isolateMQTTIngest(t)

	topic := pskrTopic("40m", "FT8", "DL9ET", "UW5ZM", "JO32WE", "KN57WE")
	ingestPSKRMessage(topic, []byte(realPSKRPayload))

	hub.RLock()
	defer hub.RUnlock()
	if len(hub.history) != 1 {
		t.Fatalf("expected 1 ingested spot, got %d", len(hub.history))
	}
	m := hub.history[0]
	if m.FreqHz != 7075404 {
		t.Errorf("FreqHz = %d, want 7075404", m.FreqHz)
	}
	if m.TTx != 1795479030 {
		t.Errorf("TTx = %d, want 1795479030", m.TTx)
	}
	if m.F != 0 {
		t.Errorf("F (kHz, RBN/WSPR only) = %v, want 0 for a PSKReporter payload", m.F)
	}
	if m.T != 1795479045 || m.RP != -14 || m.MD != "FT8" || m.B != "40m" {
		t.Errorf("T/RP/MD/B = %d/%d/%q/%q", m.T, m.RP, m.MD, m.B)
	}
	if m.SC != "DL9ET" || m.SL != "JO32WE" || m.RC != "UW5ZM" || m.RL != "KN57WE" {
		t.Errorf("SC/SL/RC/RL = %q/%q/%q/%q", m.SC, m.SL, m.RC, m.RL)
	}
}

func TestIngestPSKRMessageMinimalPayloadHasNoFreq(t *testing.T) {
	isolateMQTTIngest(t)

	ingestPSKRMessage(pskrTopic("20m", "FT8", "DK1ABC", "W1XYZ", "JO62rq", "FN31pr"), []byte(`{"t":1700000000,"rp":-10}`))

	hub.RLock()
	defer hub.RUnlock()
	if len(hub.history) != 1 {
		t.Fatalf("expected 1 ingested spot, got %d", len(hub.history))
	}
	if m := hub.history[0]; m.FreqHz != 0 || m.TTx != 0 {
		t.Errorf("FreqHz/TTx = %d/%d, want 0/0 for the minimal payload", m.FreqHz, m.TTx)
	}
}

func TestMatchAndCreateSpotCarriesMachineFields(t *testing.T) {
	client := &Client{qthSet: []string{"JO32"}}

	pskr := MQTTMessage{T: 1795479045, RP: -14, SC: "DL9ET", SL: "JO32WE", RC: "UW5ZM", RL: "KN57WE",
		B: "40m", MD: "FT8", FreqHz: 7075404, TTx: 1795479030}
	s, ok := matchAndCreateSpot(client, pskr, 1795479050)
	if !ok {
		t.Fatal("PSKReporter spot from JO32 did not match qth JO32")
	}
	if s.Mode != "FT8" || s.SenderLocator != "JO32WE" || s.FreqHz != 7075404 || s.TTx != 1795479030 {
		t.Errorf("Mode/SenderLocator/FreqHz/TTx = %q/%q/%d/%d", s.Mode, s.SenderLocator, s.FreqHz, s.TTx)
	}

	// RBN: SC/SL is the skimmer (receiver), RC/RL the heard station; the
	// frequency comes from F in kHz.
	rbn := MQTTMessage{T: 1795479045, RP: 12, SC: "DK0TE", SL: "JO40AA", RC: "W1AW", RL: "JO32AB",
		B: "40m", MD: "CW", F: 7012.3, Source: "rbn"}
	s, ok = matchAndCreateSpot(client, rbn, 1795479050)
	if !ok {
		t.Fatal("RBN spot heard from JO32 did not match qth JO32")
	}
	if s.SenderLocator != "JO32AB" || s.FreqHz != 7012300 || s.TTx != 0 {
		t.Errorf("RBN SenderLocator/FreqHz/TTx = %q/%d/%d", s.SenderLocator, s.FreqHz, s.TTx)
	}
}

// TestToStreamSpotDefaultFrameUnchanged pins the default v1 frame bytes: the
// machine-client fields on Spot must never leak into it.
func TestToStreamSpotDefaultFrameUnchanged(t *testing.T) {
	s := Spot{Lat: 50.5, Lng: 7.25, SNR: -14, AgeSeconds: 5, Locator: "KN57WE", ReporterLocator: "KN57WE",
		SourceType: "mqtt", Band: "40m", Sender: "DL9ET", Receiver: "UW5ZM", T: 1795479045, Seq: 9,
		Mode: "FT8", SenderLocator: "JO32WE", FreqHz: 7075404, TTx: 1795479030}
	b, err := json.Marshal(toStreamSpot(s))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"lat":50.5,"lng":7.25,"snr":-14,"ageSeconds":5,"locator":"KN57WE","reporterLocator":"KN57WE","sourceType":"mqtt","band":"40m"}`
	if string(b) != want {
		t.Fatalf("default v1 frame changed:\n got %s\nwant %s", b, want)
	}
}

func TestToStreamSpotCallsFrame(t *testing.T) {
	s := Spot{Lat: 50.5, Lng: 7.25, SNR: -14, AgeSeconds: 5, Locator: "KN57WE", ReporterLocator: "KN57WE",
		SourceType: "mqtt", Band: "40m", Sender: "DL9ET", Receiver: "UW5ZM", T: 1795479045,
		Mode: "FT8", SenderLocator: "JO32WE", FreqHz: 7075404, TTx: 1795479030}
	b, _ := json.Marshal(toStreamSpotCalls(s))
	const want = `{"lat":50.5,"lng":7.25,"snr":-14,"ageSeconds":5,"locator":"KN57WE","reporterLocator":"KN57WE","sourceType":"mqtt","band":"40m","sender":"DL9ET","receiver":"UW5ZM","mode":"FT8","senderLocator":"JO32WE","t":1795479045,"f":7075404,"t_tx":1795479030}`
	if string(b) != want {
		t.Fatalf("calls frame:\n got %s\nwant %s", b, want)
	}

	// f and t_tx are omitted when unknown.
	s.FreqHz, s.TTx = 0, 0
	b, _ = json.Marshal(toStreamSpotCalls(s))
	if strings.Contains(string(b), `"f"`) || strings.Contains(string(b), `"t_tx"`) {
		t.Fatalf("zero f / t_tx must be omitted: %s", b)
	}

	// RBN/WSPR store the reporter in SC; sender/receiver are swapped back so
	// sender is always the transmitting station.
	r := Spot{SourceType: "rbn", Sender: "DK0TE", Receiver: "W1AW", Mode: "CW", SenderLocator: "JO32AB"}
	var got streamSpotCalls
	b, _ = json.Marshal(toStreamSpotCalls(r))
	_ = json.Unmarshal(b, &got)
	if got.Sender != "W1AW" || got.Receiver != "DK0TE" {
		t.Fatalf("RBN sender/receiver = %q/%q, want W1AW/DK0TE", got.Sender, got.Receiver)
	}
}

func TestParseStreamRequestCallsIsV1Only(t *testing.T) {
	cases := []struct {
		query string
		want  bool
	}{
		{"qth=JO32", false},
		{"qth=JO32&calls=true", true},
		{"qth=JO32&calls=1", true},
		{"qth=JO32&calls=false", false},
		{"qth=JO32&calls=true&v=2", false},
	}
	for _, c := range cases {
		req, err := parseStreamRequest(httptest.NewRequest(http.MethodGet, "/api/stream?"+c.query, nil))
		if err != nil {
			t.Fatalf("%s: %v", c.query, err)
		}
		if req.calls != c.want {
			t.Errorf("%s: calls = %v, want %v", c.query, req.calls, c.want)
		}
	}
}

// streamHistoryFrames returns the v1 `data:` spot frames before history_end.
func streamHistoryFrames(t *testing.T, body string) []string {
	t.Helper()
	head, _, ok := strings.Cut(body, "event: history_end")
	if !ok {
		t.Fatalf("no history_end in body:\n%s", body)
	}
	var frames []string
	for _, line := range strings.Split(head, "\n") {
		if strings.HasPrefix(line, "data: ") {
			frames = append(frames, strings.TrimPrefix(line, "data: "))
		}
	}
	return frames
}

func TestStreamV1CallsOptIn(t *testing.T) {
	withHubSnapshot(t, func() {
		setStreamTunables(t, 20*time.Millisecond, time.Hour)
		now := time.Now().Unix()
		hub.Lock()
		hub.history = append(hub.history, MQTTMessage{T: now - 5, RP: -14, SC: "DL9ET", SL: "JO32WE", RC: "UW5ZM", RL: "KN57WE",
			B: "40m", MD: "FT8", FreqHz: 7075404, TTx: uint32(now - 20)})
		hub.Unlock()

		const base = "/api/stream?qth=JO32&surroundings=true&enabled_bands=40m&minutes=15&include_dxcluster=false&include_rbn=false&include_wspr=false"

		rec, stop := startStream(t, base, nil)
		body := waitForBody(t, rec, "event: history_end")
		stop()
		frames := streamHistoryFrames(t, body)
		if len(frames) != 1 {
			t.Fatalf("default: want 1 spot frame, got %d:\n%s", len(frames), body)
		}
		for _, key := range []string{`"sender"`, `"receiver"`, `"mode"`, `"senderLocator"`, `"t"`, `"f"`, `"t_tx"`} {
			if strings.Contains(frames[0], key) {
				t.Errorf("default frame must not carry %s: %s", key, frames[0])
			}
		}
		var def streamSpot
		if err := json.Unmarshal([]byte(frames[0]), &def); err != nil {
			t.Fatal(err)
		}
		if b, _ := json.Marshal(def); string(b) != frames[0] {
			t.Errorf("default frame has fields beyond streamSpot:\n got %s\nwant %s", frames[0], b)
		}

		rec, stop = startStream(t, base+"&calls=true", nil)
		body = waitForBody(t, rec, "event: history_end")
		stop()
		frames = streamHistoryFrames(t, body)
		if len(frames) != 1 {
			t.Fatalf("calls=true: want 1 spot frame, got %d:\n%s", len(frames), body)
		}
		var got streamSpotCalls
		if err := json.Unmarshal([]byte(frames[0]), &got); err != nil {
			t.Fatal(err)
		}
		if got.Sender != "DL9ET" || got.Receiver != "UW5ZM" || got.Mode != "FT8" || got.SenderLocator != "JO32WE" ||
			got.T != now-5 || got.FreqHz != 7075404 || got.TTx != now-20 || got.ReporterLocator != "KN57WE" {
			t.Errorf("calls frame = %+v", got)
		}

		// v2 ignores calls=true: the tuple frame is unchanged.
		rec, stop = startStream(t, base+"&calls=true&v=2", nil)
		body = waitForBody(t, rec, "event: history_end")
		stop()
		if strings.Contains(body, "7075404") || strings.Contains(body, `"sender"`) {
			t.Errorf("v2 with calls=true must not change the wire:\n%s", body)
		}
	})
}
