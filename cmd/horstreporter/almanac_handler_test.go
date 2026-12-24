package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type aggClock struct{ t time.Time }

func (c *aggClock) now() time.Time          { return c.t }
func (c *aggClock) advance(d time.Duration) { c.t = c.t.Add(d) }

// newTestAlmanacService wires a service to a fake store, a locator-only
// resolver (callsign "NOCALL1" is unresolvable) and a settable watermark.
// JO32 is the configured WSPR backfill area (as on prod).
func newTestAlmanacService(f *fakeAggStore) (*almanacService, *aggClock, *int64) {
	clk := &aggClock{t: aggTestNow}
	wm := f.wm
	s := newAlmanacService(f,
		func(qth string) (almanacArea, error) {
			if strings.EqualFold(qth, "NOCALL1") {
				return almanacArea{}, errAlmanacUnresolved
			}
			return resolveAlmanacAreaWith(qth, nil)
		},
		func() int64 { return wm })
	s.now = clk.now
	s.queryTimeout = 20 * time.Millisecond
	s.wsprCoverage = almanacWSPRCoverage([]string{"JO32"})
	return s, clk, &wm
}

func almanacGet(s *almanacService, qth string) *httptest.ResponseRecorder {
	u := "/api/almanac"
	if qth != "" {
		u += "?qth=" + qth
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
	return rec
}

func populatedAggWorld() *fakeAggStore {
	f := newAggWorld()
	win := almanacWindowFor(aggTestNow.Unix())
	f.activeAllBands("JO32", win.Start, win.Today, allSlots())
	for d := win.Start; d < win.Start+24; d++ {
		for s := 26; s < 36; s++ {
			f.add("JO32", "20m", "NA", d, s, 3)
		}
	}
	return f
}

func TestAlmanacHandlerStatusCodes(t *testing.T) {
	s, _, _ := newTestAlmanacService(populatedAggWorld())
	if rec := almanacGet(s, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing qth: %d", rec.Code)
	}
	if rec := almanacGet(s, "XX99"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid locator: %d", rec.Code)
	}
	if rec := almanacGet(s, "NOCALL1"); rec.Code != http.StatusNotFound {
		t.Fatalf("unresolvable callsign: %d", rec.Code)
	}
	if rec := almanacGet(s, "JO32"); rec.Code != http.StatusOK {
		t.Fatalf("JO32: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAlmanacHandlerResponseShape(t *testing.T) {
	s, _, _ := newTestAlmanacService(populatedAggWorld())
	rec := almanacGet(s, "jo32ab")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		QTH  string `json:"qth"`
		Area struct {
			Grid4       string   `json:"grid4"`
			Source      string   `json:"source"`
			Approximate bool     `json:"approximate"`
			Radius      int      `json:"radius"`
			Squares     []string `json:"squares"`
		} `json:"area"`
		Window struct {
			StartDay string `json:"start_day"`
			EndDay   string `json:"end_day"`
			Days     int    `json:"days"`
		} `json:"window"`
		MMin    int `json:"m_min"`
		K       int `json:"k"`
		NowSlot int `json:"now_slot"`
		Lanes   []struct {
			Band      string `json:"band"`
			Region    string `json:"region"`
			N         []int  `json:"n"`
			M         []int  `json:"m"`
			OpenToday bool   `json:"open_today"`
		} `json:"lanes"`
		Agenda []struct {
			Band        string `json:"band"`
			Region      string `json:"region"`
			Start       string `json:"start"`
			End         string `json:"end"`
			Status      string `json:"status"`
			StartsInMin int    `json:"starts_in_min"`
			PeakN       int    `json:"peak_n"`
			PeakM       int    `json:"peak_m"`
			OpenToday   bool   `json:"open_today"`
		} `json:"agenda"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v\n%s", err, rec.Body.String())
	}
	if body.Area.Grid4 != "JO32" || body.Area.Source != "locator" || body.Area.Approximate || body.Area.Radius != 0 {
		t.Fatalf("area = %+v", body.Area)
	}
	if body.Window.Days != 30 || body.Window.StartDay != "2026-09-15" || body.Window.EndDay != "2026-10-14" {
		t.Fatalf("window = %+v", body.Window)
	}
	if body.MMin != almanacMinActiveDays30 || body.K != almanacOpenMinSpotsPSKR || body.NowSlot != 25 {
		t.Fatalf("m_min=%d k=%d now_slot=%d", body.MMin, body.K, body.NowSlot)
	}
	var found bool
	for _, l := range body.Lanes {
		if len(l.N) != 48 || len(l.M) != 48 {
			t.Fatalf("lane %s/%s arrays %d/%d", l.Band, l.Region, len(l.N), len(l.M))
		}
		if l.Band == "20m" && l.Region == "NA" {
			found = true
			if l.N[26] != 24 || l.M[26] != 30 {
				t.Fatalf("20m/NA slot 26 = %d/%d", l.N[26], l.M[26])
			}
		}
	}
	if !found {
		t.Fatalf("20m/NA lane missing")
	}
	if len(body.Agenda) == 0 || body.Agenda[0].Band != "20m" || body.Agenda[0].Region != "NA" ||
		body.Agenda[0].Status != "upcoming" || body.Agenda[0].Start != "13:00" || body.Agenda[0].PeakN != 24 {
		t.Fatalf("agenda = %+v", body.Agenda)
	}
}

func TestAlmanacCacheHitAndWatermarkInvalidation(t *testing.T) {
	f := populatedAggWorld()
	s, clk, wm := newTestAlmanacService(f)
	almanacGet(s, "JO32")
	clk.advance(60 * time.Second)
	almanacGet(s, "JO32")
	if f.txCalls != 1 {
		t.Fatalf("store tx calls = %d, want 1 (typical + today cached)", f.txCalls)
	}
	*wm = *wm + 1
	almanacGet(s, "JO32")
	if f.txCalls != 2 {
		t.Fatalf("store tx calls = %d, want 2 after watermark change", f.txCalls)
	}
}

func TestAlmanacCacheTypicalTTL(t *testing.T) {
	f := populatedAggWorld()
	s, clk, _ := newTestAlmanacService(f)
	almanacGet(s, "JO32")
	// Past the 120 s overlay TTL: only the today overlay is re-read.
	clk.advance(almanacTodayCacheTTL + time.Second)
	tailBefore := f.tailCalls
	almanacGet(s, "JO32")
	if f.txCalls != 2 || f.tailCalls != tailBefore+1 {
		t.Fatalf("overlay refresh: tx=%d tail=%d", f.txCalls, f.tailCalls-tailBefore)
	}
	if e := s.peek("JO32"); e == nil || e.typicalAt != aggTestNow {
		t.Fatalf("typical part should not be recomputed by the overlay refresh")
	}
	// Same day, past 6 h (12:30 → 18:32): full recompute.
	clk.advance(almanacTypicalCacheTTL)
	almanacGet(s, "JO32")
	if e := s.peek("JO32"); e == nil || !e.typicalAt.Equal(clk.t) {
		t.Fatalf("typical not recomputed after 6 h")
	}
}

func TestAlmanacCacheSixCharSharesKey(t *testing.T) {
	f := populatedAggWorld()
	s, _, _ := newTestAlmanacService(f)
	almanacGet(s, "JO32AB")
	almanacGet(s, "jo32")
	almanacGet(s, "JO32XX")
	if f.txCalls != 1 {
		t.Fatalf("tx calls = %d, want 1 (one grid4 key)", f.txCalls)
	}
}

func TestAlmanacTimeoutNegativeCache(t *testing.T) {
	f := populatedAggWorld()
	f.block = true
	s, clk, _ := newTestAlmanacService(f)
	if rec := almanacGet(s, "JO32"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("timeout: %d", rec.Code)
	}
	f.block = false
	clk.advance(10 * time.Second)
	if rec := almanacGet(s, "JO32"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("within negative cache: %d", rec.Code)
	}
	if f.txCalls != 1 {
		t.Fatalf("tx calls = %d, want 1 (negative-cached)", f.txCalls)
	}
	clk.advance(almanacNegCacheTTL)
	if rec := almanacGet(s, "JO32"); rec.Code != http.StatusOK {
		t.Fatalf("after negative TTL: %d", rec.Code)
	}
	if f.txCalls != 2 {
		t.Fatalf("tx calls = %d, want 2", f.txCalls)
	}
}

func TestAlmanacNoStore503(t *testing.T) {
	s := newAlmanacService(nil, func(q string) (almanacArea, error) { return resolveAlmanacAreaWith(q, nil) }, nil)
	if rec := almanacGet(s, "JO32"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("no store: %d", rec.Code)
	}
	var nilSvc *almanacService
	rec := httptest.NewRecorder()
	nilSvc.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/almanac?qth=JO32", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil service: %d", rec.Code)
	}
}

func TestAlmanacCacheLRU(t *testing.T) {
	f := populatedAggWorld()
	s, _, _ := newTestAlmanacService(f)
	for i := 0; i < almanacCacheMaxEntries+1; i++ {
		g := fmt.Sprintf("%c%c%d%d", 'A'+(i/100)%18, 'A'+(i/10)%10, (i/10)%10, i%10)
		if rec := almanacGet(s, g); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", g, rec.Code)
		}
	}
	if n := s.cacheLen(); n != almanacCacheMaxEntries {
		t.Fatalf("cache len = %d, want %d", n, almanacCacheMaxEntries)
	}
	if s.peek("AA00") != nil {
		t.Fatalf("oldest entry not evicted")
	}
}

// The warm accessor (for the widget summary, U6) never queries the store.
func TestAlmanacWarmOnly(t *testing.T) {
	f := populatedAggWorld()
	s, clk, _ := newTestAlmanacService(f)
	area := almanacArea{Grid4: "JO32", Source: qthSourceLocator}
	if _, ok := s.warm(area); ok {
		t.Fatalf("cold cache reported warm")
	}
	if f.txCalls != 0 {
		t.Fatalf("warm() queried the store")
	}
	almanacGet(s, "JO32")
	resp, ok := s.warm(area)
	if !ok || resp.Area.Grid4 != "JO32" || len(resp.Agenda) == 0 {
		t.Fatalf("warm = %v %+v", ok, resp)
	}
	// One fold interval of grace for the pre-warm to refresh it.
	clk.advance(almanacTypicalCacheTTL + time.Minute)
	if _, ok := s.warm(area); !ok {
		t.Fatalf("typical not served until the next pre-warm")
	}
	clk.advance(almanacFoldInterval)
	if _, ok := s.warm(area); ok {
		t.Fatalf("expired typical reported warm")
	}
	if f.txCalls != 1 {
		t.Fatalf("warm() queried the store")
	}
}

// ---------------------------------------------------------------------------
// Slow path: per-key reads, bounded, cancellable; stamps after the wait
// ---------------------------------------------------------------------------

// gatedAggStore holds every read at a gate (until release or the read's own
// timeout) and can then fail it.
type gatedAggStore struct {
	inner   *fakeAggStore
	entered chan struct{}
	gate    chan struct{}
	mu      sync.Mutex
	err     error
}

func newGatedAggStore(f *fakeAggStore) *gatedAggStore {
	return &gatedAggStore{inner: f, entered: make(chan struct{}, 64), gate: make(chan struct{})}
}

func (g *gatedAggStore) withReadTx(ctx context.Context, fn func(almanacReadTx) error) error {
	g.entered <- struct{}{}
	select {
	case <-g.gate:
	case <-ctx.Done():
		return ctx.Err()
	}
	g.mu.Lock() // the fake below is not safe for concurrent reads
	defer g.mu.Unlock()
	if g.err != nil {
		return g.err
	}
	return g.inner.withReadTx(ctx, fn)
}

func (g *gatedAggStore) fail(err error) {
	g.mu.Lock()
	g.err = err
	g.mu.Unlock()
}

// waitEntered waits until n reads have reached the store.
func (g *gatedAggStore) waitEntered(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-g.entered:
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d of %d reads reached the store", i, n)
		}
	}
}

// waitFlights waits until n keys have a request in the slow path.
func waitFlights(t *testing.T, s *almanacService, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		s.flightMu.Lock()
		got := len(s.flights)
		s.flightMu.Unlock()
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d keys in the slow path, want %d", got, n)
		}
	}
}

// lockClock makes the service clock safe to advance while requests run and
// returns the advance func.
func lockClock(s *almanacService, clk *aggClock) func(time.Duration) {
	var mu sync.Mutex
	s.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clk.now()
	}
	return func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		clk.advance(d)
	}
}

// fillSlowPath starts one blocked read per slot of the slow path (distinct
// cold keys) and returns once all of them sit in the store.
func fillSlowPath(t *testing.T, s *almanacService, g *gatedAggStore, wg *sync.WaitGroup) {
	t.Helper()
	for i := 0; i < almanacSlowReads; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.get(context.Background(), fmt.Sprintf("JN%02d", 40+i), -1)
		}()
	}
	g.waitEntered(t, almanacSlowReads)
}

func TestAlmanacSlowPathReadsDistinctKeysConcurrently(t *testing.T) {
	g := newGatedAggStore(populatedAggWorld())
	s, _, _ := newTestAlmanacService(g.inner)
	s.store, s.queryTimeout = g, 5*time.Second
	var wg sync.WaitGroup
	// Every slot is in the store at once: no global lock between keys.
	fillSlowPath(t, s, g, &wg)

	// Two more requests for a key already in flight share its read.
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.get(context.Background(), "JN40", -1)
		}()
	}
	close(g.gate)
	wg.Wait()
	if got := g.inner.txCalls; got != almanacSlowReads {
		t.Fatalf("tx calls = %d, want %d (one read per key)", got, almanacSlowReads)
	}
}

func TestAlmanacSlowPathWaitIsCancellable(t *testing.T) {
	g := newGatedAggStore(populatedAggWorld())
	s, _, _ := newTestAlmanacService(g.inner)
	s.store, s.queryTimeout = g, 5*time.Second
	var wg sync.WaitGroup
	fillSlowPath(t, s, g, &wg)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := s.get(ctx, "JO32", -1)
		done <- err
	}()
	waitFlights(t, s, almanacSlowReads+1) // queued behind the full slow path
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, errAlmanacUnavailable) {
			t.Fatalf("cancelled wait: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a cancelled request stayed in the slow-path queue")
	}
	if e := s.peek("JO32"); e != nil && !e.errAt.IsZero() {
		t.Fatal("a client hang-up must not set the negative cache")
	}
	waitFlights(t, s, almanacSlowReads)
	close(g.gate)
	wg.Wait()
	if got := g.inner.txCalls; got != almanacSlowReads {
		t.Fatalf("tx calls = %d, want %d (the cancelled request never read)", got, almanacSlowReads)
	}
}

func TestAlmanacOverlayRefreshNeverQueues(t *testing.T) {
	g := newGatedAggStore(populatedAggWorld())
	s, clk, _ := newTestAlmanacService(g.inner)
	if _, err := s.get(context.Background(), "JO32", -1); err != nil { // warm, ungated
		t.Fatal(err)
	}
	s.store, s.queryTimeout = g, 5*time.Second
	clk.advance(almanacTodayCacheTTL + time.Second) // overlay stale, typical valid
	var wg sync.WaitGroup
	fillSlowPath(t, s, g, &wg)

	done := make(chan almanacSnapshot, 1)
	go func() {
		snap, _ := s.get(context.Background(), "JO32", -1)
		done <- snap
	}()
	select {
	case snap := <-done:
		if snap.typical == nil || snap.today == nil || !snap.todayAt.Equal(aggTestNow) {
			t.Fatalf("want the cached snapshot with the old overlay, got %+v", snap)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an overlay-only refresh waited for the slow path")
	}
	close(g.gate)
	wg.Wait()
	// With a free slot the overlay is refreshed as before.
	snap, err := s.get(context.Background(), "JO32", -1)
	if err != nil || !snap.todayAt.Equal(clk.now()) {
		t.Fatalf("overlay refresh: %v, todayAt %v", err, snap.todayAt)
	}
}

// TestAlmanacNegativeCacheStartsAfterQueueWait: a request that waited for
// the slow path and then failed stamps the negative cache with the time
// after the wait, so the next poll gets the fast 503.
func TestAlmanacNegativeCacheStartsAfterQueueWait(t *testing.T) {
	g := newGatedAggStore(populatedAggWorld())
	s, clk, _ := newTestAlmanacService(g.inner)
	if _, err := s.get(context.Background(), "JO32", -1); err != nil { // radius for the season read
		t.Fatal(err)
	}
	s.store, s.queryTimeout = g, 5*time.Second
	advance := lockClock(s, clk)
	var wg sync.WaitGroup
	fillSlowPath(t, s, g, &wg)

	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = s.get(context.Background(), "JO65", -1)
	}()
	go func() {
		defer wg.Done()
		_, _ = s.getSeason(context.Background(), "JO32", "20m", "NA", -1)
	}()
	waitFlights(t, s, almanacSlowReads+2) // both queued
	advance(almanacNegCacheTTL)           // the whole negative-cache TTL passes in the queue
	g.fail(errors.New("postgres down"))
	close(g.gate)
	wg.Wait()

	if e := s.peek("JO65"); e == nil || !e.errAt.Equal(clk.now()) {
		t.Fatalf("errAt = %+v, want the time after the wait %v", e, clk.now())
	}
	seasonKey := almanacCacheKey("JO32", -1) + "|20m|NA"
	s.season.mu.Lock()
	var seasonErrAt time.Time
	if e := s.season.lru.get(seasonKey, false); e != nil {
		seasonErrAt = e.errAt
	}
	s.season.mu.Unlock()
	if !seasonErrAt.Equal(clk.now()) {
		t.Fatalf("season errAt = %v, want the time after the wait %v", seasonErrAt, clk.now())
	}
	calls := g.inner.txCalls
	advance(almanacNegCacheTTL - time.Second)
	if _, err := s.get(context.Background(), "JO65", -1); !errors.Is(err, errAlmanacUnavailable) {
		t.Fatalf("within the negative cache: %v", err)
	}
	if _, err := s.getSeason(context.Background(), "JO32", "20m", "NA", -1); !errors.Is(err, errAlmanacUnavailable) {
		t.Fatalf("season within the negative cache: %v", err)
	}
	if g.inner.txCalls != calls {
		t.Fatalf("negative-cached requests reached Postgres")
	}
}

// TestAlmanacPurgeWaitsForInFlightReads: a purge returns only after every
// read in flight has ended, so none of them refills the new cache.
func TestAlmanacPurgeWaitsForInFlightReads(t *testing.T) {
	g := newGatedAggStore(populatedAggWorld())
	s, _, _ := newTestAlmanacService(g.inner)
	s.store, s.queryTimeout = g, 5*time.Second
	var wg sync.WaitGroup
	fillSlowPath(t, s, g, &wg)
	purged := make(chan struct{})
	go func() {
		s.purgeCaches()
		close(purged)
	}()
	select {
	case <-purged:
		t.Fatal("purge returned while reads were in flight")
	case <-time.After(20 * time.Millisecond):
	}
	close(g.gate)
	wg.Wait()
	select {
	case <-purged:
	case <-time.After(5 * time.Second):
		t.Fatal("purge never returned")
	}
	if n := s.cacheLen(); n != 0 {
		t.Fatalf("cache holds %d entries after the purge", n)
	}
	if _, err := s.get(context.Background(), "JO32", -1); err != nil {
		t.Fatalf("read after the purge: %v", err)
	}
}
