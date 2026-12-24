package main

import (
	"net/http/httptest"
	"testing"
	"time"
)

// While the PSKReporter feed is late, the live-area decision counts its window
// up to the feed head, not up to the wall clock.
func TestLiveAreaDecisionFollowsFeedLag(t *testing.T) {
	now := int64(laNow)
	// 30 links per band, 25 minutes old: outside a wall-clock 20-minute
	// window, inside one that ends 10 minutes back.
	h := laConcat(laMsgs("20m", 1, 30), laMsgs("40m", 1, 30), laMsgs("15m", 1, 30))
	for i := range h {
		h[i].T = now - 25*60
	}
	withHubHistory(t, h)
	pskrFeedLag.reset()
	t.Cleanup(pskrFeedLag.reset)
	feedArrivals(&pskrFeedLag, now-1, 1000, 10*60, 11*60)

	a := liveAreaFor("FN76OJ", false, now)
	if a == nil || a.Radius != 1 || !a.Widened {
		t.Fatalf("decision: %+v", a)
	}
}

// Two widget users alternating must not evict each other, and parameter order
// must not matter.
func TestPropIntelSummaryCacheKeepsSeveralQueries(t *testing.T) {
	resetPropIntelSummaryCache()
	t.Cleanup(resetPropIntelSummaryCache)
	now := time.Now().Unix()
	setHubHistory(t, []MQTTMessage{makeWSPRSpot(now-60, "20m", "JO62", "JO31", 5, 43)})

	get := func(query string) string {
		rr := httptest.NewRecorder()
		propIntelSummaryHandler(rr, httptest.NewRequest("GET", "/api/prop_intel/summary?"+query, nil))
		if rr.Code != 200 {
			t.Fatalf("%s: status %d", query, rr.Code)
		}
		return rr.Body.String()
	}
	first := get("qth=JO31&minutes=15")
	get("qth=JO62&minutes=15")

	hub.Lock()
	hub.history = []MQTTMessage{makeWSPRSpot(now-60, "40m", "JO62", "JO31", 5, 43)}
	hub.Unlock()

	if again := get("minutes=15&qth=jo31"); again != first {
		t.Errorf("not served from cache:\nfirst: %s\nagain: %s", first, again)
	}
}
