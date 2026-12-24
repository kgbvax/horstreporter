package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestBackfillQueryEndDoesNotShareBoundaries(t *testing.T) {
	if got := backfillQueryEnd(900, 3600); got != 899 {
		t.Errorf("inner chunk end = %d, want 899", got)
	}
	if got := backfillQueryEnd(3600, 3600); got != 3600 {
		t.Errorf("last chunk end = %d, want 3600", got)
	}
}

// A resumable client that overflows must get nothing newer than the gap.
func TestBroadcastStopsAfterOverflow(t *testing.T) {
	savedPropBaseline := propBaseline
	defer func() { propBaseline = savedPropBaseline }()
	propBaseline = newPropBaselineEngine("", "")

	h := &Hub{clients: map[*Client]bool{}}
	v2 := &Client{qthSet: []string{"JO31"}, send: make(chan Spot, 1), resumable: true}
	v1 := &Client{qthSet: []string{"JO31"}, send: make(chan Spot, 1)}
	h.addClientLocked(v2)
	h.addClientLocked(v1)
	msg := MQTTMessage{T: time.Now().Unix(), SC: "A", SL: "JO31aa", RC: "B", RL: "FN31aa", B: "20m", MD: "FT8"}
	h.broadcastMsg(msg)
	h.broadcastMsg(msg) // dropped
	<-v2.send
	<-v1.send
	h.broadcastMsg(msg)
	if !v2.overflowed.Load() || len(v2.send) != 0 {
		t.Fatalf("v2: overflowed=%v queued=%d, want true/0", v2.overflowed.Load(), len(v2.send))
	}
	if v1.overflowed.Load() || len(v1.send) != 1 {
		t.Fatalf("v1: overflowed=%v queued=%d, want false/1", v1.overflowed.Load(), len(v1.send))
	}
	h.removeClientLocked(v1)
	h.broadcastMsg(msg)
	if len(h.clientList) != 1 {
		t.Fatalf("client list not rebuilt after removal: %d", len(h.clientList))
	}
}

func TestHistoryCacheExpiryLeavesNoEvictionKey(t *testing.T) {
	c := &historyCache{entries: map[string]*historyCacheEntry{}}
	c.put("k", nil)
	c.entries["k"].cachedAt = time.Now().Add(-2 * historyCacheTTL)
	if _, ok := c.get("k"); ok {
		t.Fatal("expired entry served")
	}
	c.put("k", nil)
	if len(c.eviction) != 1 {
		t.Fatalf("eviction list = %v, want one k", c.eviction)
	}
}

func TestRetryUntilConnected(t *testing.T) {
	var delays []time.Duration
	calls := 0
	retryUntilConnected(func() error {
		calls++
		if calls < 7 {
			return errors.New("down")
		}
		return nil
	}, func(d time.Duration) { delays = append(delays, d) })
	if calls != 7 || delays[0] != 5*time.Second || delays[5] != time.Minute {
		t.Fatalf("calls=%d delays=%v", calls, delays)
	}
}

func TestCallAPISkipsHandlerWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := callAPI[struct{}](ctx, statsHandler, "/api/stats", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestEstimateHistoryBytes(t *testing.T) {
	if got := estimateHistoryBytes(nil); got != 0 {
		t.Fatalf("empty = %d", got)
	}
	h := make([]MQTTMessage, 3*historySizeSamples)
	for i := range h {
		h[i].B = "20m"
	}
	if got, want := estimateHistoryBytes(h), int64(len(h))*115; got != want {
		t.Fatalf("estimate = %d, want %d", got, want)
	}
}

func TestSquareDetailsMatchesWidenedArea(t *testing.T) {
	now := time.Now().Unix()
	history := []MQTTMessage{{T: now - 5, SC: "A", SL: "JO52aa", RC: "B", RL: "FN31aa", B: "20m", MD: "FT8"}}
	area := explicitLiveArea("JO32", 2)
	without := buildSquareDetailsResponse("JO32", false, nil, "FN31", 15, "none", 0, -15, "all", nil, history, now)
	with := buildSquareDetailsResponse("JO32", false, area, "FN31", 15, "none", 0, -15, "all", nil, history, now)
	if without.Count != 0 || with.Count != 1 {
		t.Fatalf("count without/with area = %d/%d, want 0/1", without.Count, with.Count)
	}
}
