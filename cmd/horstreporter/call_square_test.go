package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func withCallSquareCache(t *testing.T) *callLocatorCache {
	t.Helper()
	saved := callLocators
	callLocators = newCallLocatorCache()
	t.Cleanup(func() { callLocators = saved })
	return callLocators
}

func requestCallSquare(call string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	callSquareHandler(rec, httptest.NewRequest("GET", "/api/call_square?call="+url.QueryEscape(call), nil))
	return rec
}

func getCallSquare(t *testing.T, call string) callSquareResponse {
	t.Helper()
	rec := requestCallSquare(call)
	var got callSquareResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("%q: status %d, body %s", call, rec.Code, rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control %q", cc)
	}
	return got
}

func TestCallSquareFromFeed(t *testing.T) {
	c := withCallSquareCache(t)
	c.observeFeed("XX1AAA", "JO32WE", time.Now().Unix())
	for _, call := range []string{"XX1AAA", "xx1aaa", " xx1aaa "} {
		if got := getCallSquare(t, call); got != (callSquareResponse{Call: "XX1AAA", Square: "JO32"}) {
			t.Fatalf("%q: %+v", call, got)
		}
	}
	if body := requestCallSquare("XX1AAA").Body.String(); strings.Contains(strings.ToUpper(body), "JO32WE") {
		t.Fatalf("the full locator is in the answer: %s", body)
	}
}

func TestCallSquareUnknown(t *testing.T) {
	c := withCallSquareCache(t)
	now := time.Now().Unix()
	c.observeFeed("XX1AAA", "JO32", now)
	c.storeQRZ("XX2QRZ", "JO33AA", now)
	c.storeQRZ("XX2NONE", "", now)
	c.observeFeed("XX3OLD", "JO34", now-callLocatorFeedTTL-60)
	for name, call := range map[string]string{
		"QRZ grid":             "XX2QRZ",
		"QRZ without a grid":   "XX2NONE",
		"known country prefix": "DL0ZZZ",
		"portable call":        "XX1AAA/P",
		"feed entry too old":   "XX3OLD",
	} {
		if got := getCallSquare(t, call); got.Square != "" {
			t.Errorf("%s: square %q, want none", name, got.Square)
		}
	}
}

func TestCallSquareRejectsBadCalls(t *testing.T) {
	withCallSquareCache(t)
	for _, call := range []string{"", "PALMA", "123", "X1", "XX1AAA;", "XX1ÄÄA", strings.Repeat("A1", 100)} {
		if rec := requestCallSquare(call); rec.Code != 400 {
			t.Errorf("%q: status %d, want 400", call, rec.Code)
		}
	}
}

// Without RBN, the walker alone makes the stations of a report known.
func TestCallSquareAfterWalkerPass(t *testing.T) {
	c := withCallSquareCache(t)
	now := time.Now().Unix()
	h := &Hub{clients: map[*Client]bool{}}
	h.Lock()
	h.history = []MQTTMessage{{Source: "mqtt", T: now, SC: "XX1AAA", SL: "JO32WE", RC: "XX2BBB", RL: "JN58"}}
	h.Unlock()
	var w callLocatorWalker
	w.pass(h, c)
	if s := getCallSquare(t, "XX1AAA").Square; s != "JO32" {
		t.Errorf("sender: %q", s)
	}
	if s := getCallSquare(t, "XX2BBB").Square; s != "JN58" {
		t.Errorf("reporter: %q", s)
	}
}
