package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// arrivalOrderHistory is a history whose reception times are not in arrival
// order: a plain binary search on T >= now-900 probes the late-arriving old
// report in the middle and skips the in-window one before it.
func arrivalOrderHistory(now int64) []MQTTMessage {
	return []MQTTMessage{
		{T: now - 800, SC: "DK1ABC", RC: "W1INWIN", SL: "JO62AB", RL: "FN31AB", RP: -10, B: "20m", MD: "FT8"},
		{T: now - 1000, SC: "DK1ABC", RC: "W1TOOOLD", SL: "JO62AB", RL: "FN31AB", RP: -10, B: "20m", MD: "FT8"},
		{T: now - 10, SC: "DK1ABC", RC: "W1FRESH", SL: "JO62AB", RL: "FN31AB", RP: -10, B: "20m", MD: "FT8"},
	}
}

func TestStreamHistoryDumpToleratesArrivalOrder(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, nil)
	withHubSnapshot(t, func() {
		setStreamTunables(t, time.Hour, time.Hour)
		hub.Lock()
		hub.history = arrivalOrderHistory(now)
		hub.Unlock()

		rec, stop := startStream(t, "/api/stream?qth=JO62&minutes=15&calls=true", nil)
		body := waitForBody(t, rec, "history_end")
		stop()
		if !strings.Contains(body, "W1INWIN") || !strings.Contains(body, "W1FRESH") {
			t.Fatalf("in-window spots missing from the dump:\n%s", body)
		}
		if strings.Contains(body, "W1TOOOLD") {
			t.Fatalf("spot older than the window was sent:\n%s", body)
		}
	})
}

func TestHistoryMessagesFromHubToleratesArrivalOrder(t *testing.T) {
	now := time.Now().Unix()
	withHubSnapshot(t, func() {
		hub.Lock()
		hub.history = arrivalOrderHistory(now)
		hub.Unlock()

		msgs := historyMessagesFromHub(now-900, now, nil)
		if len(msgs) != 2 || msgs[0].RC != "W1INWIN" || msgs[1].RC != "W1FRESH" {
			t.Fatalf("want the two in-range messages, got %+v", msgs)
		}
	})
}

func TestPruneLiveHistoryToleratesArrivalOrder(t *testing.T) {
	now := time.Now().Unix()
	withHubSnapshot(t, func() {
		hub.Lock()
		hub.history = arrivalOrderHistory(now)
		hub.Unlock()

		pruneLiveHistory(now, 15)

		hub.RLock()
		defer hub.RUnlock()
		if len(hub.history) == 0 || hub.history[0].RC != "W1INWIN" {
			t.Fatalf("prune dropped a spot inside the retention: %+v", hub.history)
		}
	})
}

// TestStreamHistoryDumpIsChunked: the dump is written while the window is
// walked; every match arrives, in order, across chunk boundaries.
func TestStreamHistoryDumpIsChunked(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, nil)
	withHubSnapshot(t, func() {
		setStreamTunables(t, time.Hour, time.Hour)
		origChunk := streamHistoryChunk
		streamHistoryChunk = 2
		t.Cleanup(func() { streamHistoryChunk = origChunk })

		hub.Lock()
		for i := 0; i < 5; i++ {
			m := streamMsg(now, "20m", "JO62AB", "FN31AB")
			m.RC = fmt.Sprintf("W1RX%d", i)
			hub.history = append(hub.history, m)
		}
		hub.history = append(hub.history, streamMsg(now, "20m", "PM95AB", "QF22AB")) // no match
		hub.Unlock()

		rec, stop := startStream(t, "/api/stream?qth=JO62&minutes=15&v=2", nil)
		body := waitForBody(t, rec, "history_end")
		stop()
		if got := strings.Count(body, "event: spots"); got != 3 {
			t.Fatalf("want 3 spots frames (2+2+1), got %d:\n%s", got, body)
		}
		if !strings.Contains(body, `"count":5}`) {
			t.Fatalf("history_end must count all 5 matches:\n%s", body)
		}

		rec, stop = startStream(t, "/api/stream?qth=JO62&minutes=15&calls=true", nil)
		body = waitForBody(t, rec, "history_end")
		stop()
		last := -1
		for i := 0; i < 5; i++ {
			at := strings.Index(body, fmt.Sprintf("W1RX%d", i))
			if at <= last {
				t.Fatalf("v1 dump lost or reordered spot %d:\n%s", i, body)
			}
			last = at
		}
	})
}

// TestStreamReapsClientThatStopsReading: a peer that keeps the connection
// open but never reads must not hold its handler (and max-clients slot).
func TestStreamReapsClientThatStopsReading(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, nil)
	withHubSnapshot(t, func() {
		setStreamTunables(t, time.Hour, time.Hour)
		origTimeout := streamWriteTimeout
		streamWriteTimeout = 200 * time.Millisecond
		t.Cleanup(func() { streamWriteTimeout = origTimeout })

		// Enough matching history to overrun the loopback socket buffers.
		history := make([]MQTTMessage, 300000)
		for i := range history {
			history[i] = streamMsg(now, "20m", "JO62AB", "FN31AB")
		}
		hub.Lock()
		hub.history = history
		hub.Unlock()

		srv := httptest.NewServer(http.HandlerFunc(streamHandler))
		defer srv.Close()
		defer srv.CloseClientConnections()

		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := fmt.Fprintf(conn, "GET /api/stream?qth=JO62&minutes=15&calls=true HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
			t.Fatal(err)
		}

		registered := false
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			hub.RLock()
			n := len(hub.clients)
			hub.RUnlock()
			if n > 0 {
				registered = true
			} else if registered {
				return // the stalled handler gave its slot back
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("stalled stream client was not reaped (registered=%v)", registered)
	})
}

func TestHistoryCacheKeySeparatesSurroundings(t *testing.T) {
	var f streamClientFilter
	plain := historyCacheKey("JO32", false, 100, 200, f, 0)
	wide := historyCacheKey("JO32", true, 100, 200, f, 0)
	if plain == wide {
		t.Fatalf("surroundings must be part of the cache key, both are %q", plain)
	}
	if plain != historyCacheKey("JO32", false, 100, 200, f, 0) {
		t.Fatal("cache key is not stable")
	}
}

func TestNewHTTPServerBoundsReadSide(t *testing.T) {
	srv := newHTTPServer(":0", http.NotFoundHandler())
	if srv.ReadHeaderTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Fatalf("read-header and idle timeouts must be set, got %v / %v", srv.ReadHeaderTimeout, srv.IdleTimeout)
	}
	// Whole-request timeouts would cut the SSE stream.
	if srv.ReadTimeout != 0 || srv.WriteTimeout != 0 {
		t.Fatalf("ReadTimeout/WriteTimeout must stay off, got %v / %v", srv.ReadTimeout, srv.WriteTimeout)
	}
}

// TestBroadcastObservesOutsideHubLock: while the baseline engine's mutex is
// busy (Save, in-memory stats), ingest must not sit on the hub write lock.
func TestBroadcastObservesOutsideHubLock(t *testing.T) {
	savedHub, savedPropBaseline := hub, propBaseline
	defer func() { hub, propBaseline = savedHub, savedPropBaseline }()
	hub = &Hub{clients: map[*Client]bool{}, history: make([]MQTTMessage, 0)}
	engine := newPropBaselineEngine("", "")
	propBaseline = engine

	engine.mu.RLock() // what Save holds while it clones the buckets
	done := make(chan struct{})
	go func() {
		defer close(done)
		hub.broadcastMsg(propSpot(time.Now().Unix(), "mqtt", "20m", "TX", "JO62qm", "RX", "FN31ab"))
	}()

	appended := false
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline) && !appended; {
		if hub.TryRLock() {
			appended = len(hub.history) == 1
			hub.RUnlock()
		}
		time.Sleep(time.Millisecond)
	}
	engine.mu.RUnlock()
	<-done
	if !appended {
		t.Fatal("hub lock was held while Observe waited for the baseline mutex")
	}
	if len(engine.buckets) != 1 {
		t.Fatalf("message was not observed: %d buckets", len(engine.buckets))
	}
}

// TestPropBaselineObserveDoesNotAllocate: the feed's locators are mixed case;
// a repeat observation must not upper-case them into new strings.
func TestPropBaselineObserveDoesNotAllocate(t *testing.T) {
	e := newPropBaselineEngine("", "")
	m := propSpot(time.Now().Unix(), "mqtt", "20m", "TX", "JO62qm", "RX", "FN31ab")
	e.Observe(m) // creates the bucket and warms the region cache
	if allocs := testing.AllocsPerRun(200, func() { e.Observe(m) }); allocs != 0 {
		t.Fatalf("Observe allocated %.1f times per message", allocs)
	}
	if b := e.buckets[propBaselineBucketKey("20m", "pskr", utcSlotOfDay(m.T), "NA")]; b == nil || b.Count < 200 {
		t.Fatalf("mixed-case locators must resolve to the same region bucket: %v", keysOf(e.buckets))
	}
}

// TestStreamIdleSurvivesWriteTimeoutOnHTTP2: on HTTP/2 an expired write
// deadline resets the stream even when no write is pending, so a quiet
// stream must not carry one. Two writes close together, then silence longer
// than the write timeout, then the heartbeat: the client must still get it.
func TestStreamIdleSurvivesWriteTimeoutOnHTTP2(t *testing.T) {
	withHubHistory(t, nil)
	withHubSnapshot(t, func() {
		setStreamTunables(t, 20*time.Millisecond, 900*time.Millisecond)
		origTimeout := streamWriteTimeout
		streamWriteTimeout = 400 * time.Millisecond
		t.Cleanup(func() { streamWriteTimeout = origTimeout })

		srv := httptest.NewUnstartedServer(http.HandlerFunc(streamHandler))
		srv.EnableHTTP2 = true
		srv.StartTLS()
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/stream?qth=JO62", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.ProtoMajor != 2 {
			t.Fatalf("want HTTP/2, got %s", resp.Proto)
		}
		rd := bufio.NewReader(resp.Body)
		readUntil := func(want string) {
			t.Helper()
			for {
				line, err := rd.ReadString('\n')
				if strings.Contains(line, want) {
					return
				}
				if err != nil {
					t.Fatalf("stream ended before %q: %v", want, err)
				}
			}
		}
		readUntil("event: history_end")
		hub.broadcastMsg(streamMsg(time.Now().Unix(), "20m", "JO62AB", "FN31AB"))
		readUntil(`"band":"20m"`)
		readUntil(": hb") // after more than streamWriteTimeout of silence
		hub.broadcastMsg(streamMsg(time.Now().Unix(), "40m", "JO62AB", "FN20AB"))
		readUntil(`"band":"40m"`)
	})
}

type failingFlushWriter struct {
	*httptest.ResponseRecorder
	err error
}

func (w *failingFlushWriter) FlushError() error { return w.err }

// TestStreamWriterFlushReportsWriteError: a flush that fails on the
// connection ends the stream at once, not one write later.
func TestStreamWriterFlushReportsWriteError(t *testing.T) {
	want := errors.New("write timed out")
	inner := &failingFlushWriter{ResponseRecorder: httptest.NewRecorder()}
	sw := newStreamWriter(&countingResponseWriter{ResponseWriter: inner}, nil)
	sw.writeString(": hb\n\n")
	if err := sw.flush(); err != nil {
		t.Fatalf("healthy flush: %v", err)
	}
	inner.err = want
	sw.writeString(": hb\n\n")
	if err := sw.flush(); !errors.Is(err, want) {
		t.Fatalf("flush error = %v, want %v", err, want)
	}
}
