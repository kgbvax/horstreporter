package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const heardNow = int64(1_798_600_000)

// withRBNHeard swaps in an empty index and an empty receiver list for the test.
func withRBNHeard(t *testing.T) *rbnHeardIndex {
	t.Helper()
	savedIndex, savedList := rbnHeard, rbnSkimmers
	rbnHeard, rbnSkimmers = newRBNHeardIndex(), &rbnSkimmerList{}
	t.Cleanup(func() { rbnHeard, rbnSkimmers = savedIndex, savedList })
	return rbnHeard
}

// cwReport is an RBN report as handleRBNSpot builds it, without a DX locator.
func cwReport(t int64, skimmer, loc, call, band string, snr int) MQTTMessage {
	return MQTTMessage{T: t, SC: skimmer, SL: loc, RC: call, B: band, MD: "CW", RP: snr, Source: "rbn"}
}

// heardReports are the reports of the index about a row, as "call receiver".
func heardReports(x *rbnHeardIndex, row, band string) []string {
	x.mu.RLock()
	defer x.mu.RUnlock()
	var out []string
	for _, el := range x.stations[rbnHeardKey{row, band}] {
		r := el.Value.(*rbnHeardReport)
		out = append(out, r.call+" "+r.rx.call)
	}
	slices.Sort(out)
	return out
}

func TestRBNHeardTakesReportWithoutDXLocator(t *testing.T) {
	isolateHubForIngest(t, false)
	x := withRBNHeard(t)
	rbnSkimmers.set(map[string]rbnSkimmer{"DK0TE": {loc: "JO31AA"}}, heardNow)

	handleRBNSpot(rbnSpot{Skimmer: "DK0TE-#", DXCall: "N0NEW", FrequencyKHz: 14024, Mode: "CW", DB: 20, ObservedAt: heardNow})
	handleRBNSpot(rbnSpot{Skimmer: "DK0TE-#", DXCall: "N0RTTY", FrequencyKHz: 14080, Mode: "RTTY", DB: 20, ObservedAt: heardNow})

	hub.RLock()
	live := len(hub.history)
	hub.RUnlock()
	if live != 0 {
		t.Fatalf("live history has %d reports without a DX locator", live)
	}
	if got := heardReports(x, "N0NEW", "20m"); !slices.Equal(got, []string{"N0NEW DK0TE"}) {
		t.Fatalf("CW report in the index: %v", got)
	}
	if got := heardReports(x, "N0RTTY", "20m"); len(got) != 0 {
		t.Fatalf("an RTTY report is in the index: %v", got)
	}
	if rx := x.receivers["DK0TE"]; rx == nil || rx.loc != "JO31AA" {
		t.Fatalf("receiver %+v", rx)
	}
}

func TestRBNHeardTakesStoredReportBeforeTheLocatorTest(t *testing.T) {
	x := withRBNHeard(t)
	if keepStoredSpot(cwReport(heardNow, "DK0TE-#", "JO31", "N0NEW", "20m", 9)) {
		t.Fatal("a stored report without a DX locator goes to the live history")
	}
	if got := heardReports(x, "N0NEW", "20m"); len(got) != 1 {
		t.Fatalf("stored report not in the index: %v", got)
	}
	both := cwReport(heardNow, "DK0TE-#", "JO31", "K1ABC", "20m", 9)
	both.RL = "FN42"
	if !keepStoredSpot(both) || !keepStoredSpot(MQTTMessage{T: heardNow, Source: "mqtt"}) {
		t.Fatal("a usable stored report is missing in the live history")
	}
}

func TestRBNHeardKeepsOneReportPerReceiver(t *testing.T) {
	x := withRBNHeard(t)
	x.observe(cwReport(heardNow-300, "DK0TE-#", "JO31", "K1ABC", "20m", 9))
	x.observe(cwReport(heardNow, "DK0TE-#", "JO31", "K1ABC", "20m", 15))
	x.observe(cwReport(heardNow-100, "DK0TE-#", "JO31", "K1ABC", "20m", 3)) // arrives late
	if got := heardReports(x, "K1ABC", "20m"); len(got) != 1 || x.reports.Len() != 1 {
		t.Fatalf("reports %v, %d in the list", got, x.reports.Len())
	}
	if r := x.reports.Front().Value.(*rbnHeardReport); r.seen != heardNow || r.snr != 15 {
		t.Fatalf("report %+v, want the newest", r)
	}
	x.observe(cwReport(heardNow, "DK0TE-#", "JO31", "K1ABC", "40m", 9))
	if x.reports.Len() != 2 {
		t.Fatal("another band is another report")
	}
}

func TestRBNHeardPruneDropsOldReports(t *testing.T) {
	x := withRBNHeard(t)
	x.observe(cwReport(heardNow-31*60, "DK0TE-#", "JO31", "K1OLD", "20m", 9))
	x.observe(cwReport(heardNow-29*60, "DK0TE-#", "JO31", "K1NEW", "20m", 9))
	x.prune(heardNow)
	if got := heardReports(x, "K1OLD", "20m"); len(got) != 0 {
		t.Errorf("31 minutes old: %v", got)
	}
	if got := heardReports(x, "K1NEW", "20m"); len(got) != 1 {
		t.Errorf("29 minutes old: %v", got)
	}
	if len(x.stations) != 1 || x.reports.Len() != 1 {
		t.Errorf("%d stations, %d reports left", len(x.stations), x.reports.Len())
	}
	if x.droppedAtLimit.Load() != 0 {
		t.Error("the cleanup counts as a drop at the limit")
	}
	x.prune(heardNow + 5*24*3600)
	if len(x.receivers) != 0 {
		t.Errorf("receiver without a report for five days stays: %v", x.receivers)
	}
}

func TestRBNHeardLimitDropsTheOldest(t *testing.T) {
	x := withRBNHeard(t)
	x.maxReports = 2
	x.linkUp(heardNow - 3600)
	x.observe(cwReport(heardNow-20, "DK0TE-#", "JO31", "K1A", "20m", 9))
	x.observe(cwReport(heardNow-10, "DK0TE-#", "JO31", "K1B", "20m", 9))
	x.observe(cwReport(heardNow-5, "DK0TE-#", "JO31", "K1A", "20m", 9)) // K1B is the oldest now
	if x.droppedAtLimit.Load() != 0 || !x.completeLocked(heardNow) {
		t.Fatal("a repeat needs no room")
	}
	x.observe(cwReport(heardNow, "DK0TE-#", "JO31", "K1C", "20m", 9))
	if len(heardReports(x, "K1A", "20m")) != 1 || len(heardReports(x, "K1B", "20m")) != 0 || len(heardReports(x, "K1C", "20m")) != 1 {
		t.Fatalf("wrong report dropped: %v", x.stations)
	}
	if got := x.droppedAtLimit.Load(); got != 1 {
		t.Fatalf("counter %d, want 1", got)
	}
	// The dropped report was 10 seconds old, so the last 30 minutes have a hole.
	if x.completeLocked(heardNow) || !x.completeLocked(heardNow+rbnHeardWindowSec) {
		t.Fatal("the index says it is complete although a report is missing")
	}
}

func TestRBNReceiverCoversBandForFourDays(t *testing.T) {
	x := withRBNHeard(t)
	x.observe(cwReport(heardNow, "DK0TE-#", "JO31", "K1ABC", "10m", 9))
	rx := x.receivers["DK0TE"]
	if !rx.covers("10m", heardNow+3*24*3600) || rx.covers("10m", heardNow+5*24*3600) || rx.covers("20m", heardNow) {
		t.Fatalf("bands %v", rx.cw)
	}
	rtty := cwReport(heardNow, "DK0TE-#", "JO31", "K1ABC", "20m", 9)
	rtty.MD = "RTTY"
	x.observe(rtty)
	if rx.covers("20m", heardNow) {
		t.Fatal("an RTTY report proves no CW band")
	}
}

func TestRBNReceiverOnline(t *testing.T) {
	x := withRBNHeard(t)
	rbnSkimmers.set(map[string]rbnSkimmer{"DK0TE": {loc: "JO31"}, "DK9IP": {loc: "JN48", online: true}}, heardNow)
	x.observe(cwReport(heardNow-4*60, "DK0TE-#", "JO31", "K1ABC", "20m", 9))
	x.observe(cwReport(heardNow-16*60, "DK9IP-#", "JN48", "K1ABC", "20m", 9))
	if !x.receivers["DK0TE"].online(heardNow) {
		t.Error("offline on the page, but a report 4 minutes ago")
	}
	if x.receivers["DK0TE"].online(heardNow + 12*60) {
		t.Error("offline on the page, and no report for 16 minutes")
	}
	if !x.receivers["DK9IP"].online(heardNow) {
		t.Error("online on the page")
	}
	if x.receivers["DK9IP"].online(heardNow + 61*60) {
		t.Error("the page is older than one hour")
	}
}

func TestRBNHeardCompleteAfterStart(t *testing.T) {
	t.Run("without stored reports", func(t *testing.T) {
		x := withRBNHeard(t)
		if x.completeLocked(heardNow) {
			t.Fatal("complete without a link")
		}
		x.linkUp(heardNow)
		if x.completeLocked(heardNow+30*60-1) || !x.completeLocked(heardNow+30*60) {
			t.Fatal("want complete 30 minutes after the start")
		}
	})
	t.Run("stored reports and a gap of two minutes", func(t *testing.T) {
		x := withRBNHeard(t)
		for ago := int64(60 * 60); ago >= 120; ago -= 60 {
			keepStoredSpot(cwReport(heardNow-ago, "DK0TE-#", "JO31", "K1ABC", "20m", 9))
		}
		x.linkUp(heardNow)
		if x.completeLocked(heardNow+30*60-1) || !x.completeLocked(heardNow+30*60) {
			t.Fatal("want complete 30 minutes after the gap")
		}
	})
	t.Run("link lost", func(t *testing.T) {
		x := withRBNHeard(t)
		x.linkUp(heardNow - 7200)
		x.linkUp(heardNow) // each report says that the link is up
		if !x.completeLocked(heardNow) {
			t.Fatal("want complete")
		}
		x.linkDown()
		if x.completeLocked(heardNow) {
			t.Fatal("complete without a link")
		}
		x.linkUp(heardNow + 60)
		if x.completeLocked(heardNow+120) || !x.completeLocked(heardNow+60+30*60) {
			t.Fatal("want complete 30 minutes after the link came back")
		}
	})
}

func TestLearnRBNBands(t *testing.T) {
	x := withRBNHeard(t)
	var starts []int64
	fails := map[int64]int{heardNow - 2*3600: 1, heardNow - 5*3600: 99}
	load := func(start, end int64) ([]rbnBandSeen, error) {
		if end-start != 3600 {
			t.Fatalf("query of %d s", end-start)
		}
		starts = append(starts, start)
		if fails[start] > 0 {
			fails[start]--
			return nil, errors.New("statement timeout")
		}
		return []rbnBandSeen{{"DK0TE-#", fmt.Sprintf("%dm", 20+20*(start/3600%2)), start + 60}}, nil
	}
	pauses := map[time.Duration]int{}
	x.learnBands(heardNow, load, func(d time.Duration) { pauses[d]++ })

	if starts[0] != heardNow-3600 || starts[1] != heardNow-7200 || starts[2] != heardNow-3*3600 {
		t.Fatalf("want the newest hour first, and a failed hour later again, got %v", starts[:3])
	}
	count := map[int64]int{}
	for _, s := range starts {
		count[s]++
	}
	if len(count) != 96 || count[heardNow-2*3600] != 2 || count[heardNow-5*3600] != rbnLearnTries {
		t.Fatalf("%d hours, failed hour read %d times, broken hour %d times", len(count), count[heardNow-2*3600], count[heardNow-5*3600])
	}
	if pauses[rbnLearnPause]+pauses[rbnLearnRetryPause] != len(starts) || pauses[rbnLearnRetryPause] == 0 {
		t.Fatalf("pauses %v for %d queries", pauses, len(starts))
	}
	if x.learnedHours.Load() != 95 {
		t.Fatalf("learned hours %d, want 95", x.learnedHours.Load())
	}
	rx := x.receivers["DK0TE"]
	if rx == nil || !rx.covers("20m", heardNow) || !rx.covers("40m", heardNow) || max(rx.cw["20m"], rx.cw["40m"]) != heardNow-3600+60 {
		t.Fatalf("receiver %+v", rx)
	}
}

func TestRBNLearnedBandsDoNotReplaceNewerReports(t *testing.T) {
	x := withRBNHeard(t)
	x.observe(cwReport(heardNow, "DK0TE-#", "JO31", "K1ABC", "20m", 9))
	x.learn([]rbnBandSeen{{"DK0TE-#", "20m", heardNow - 7200}, {"DK0TE-#", "unknown", heardNow}})
	rx := x.receivers["DK0TE"]
	if rx.cw["20m"] != heardNow || rx.seen != heardNow || len(rx.cw) != 1 {
		t.Fatalf("receiver %+v", rx)
	}
}

func TestCWRowCall(t *testing.T) {
	for call, want := range map[string]string{
		"DL1ABC": "DL1ABC", "DL1ABC/P": "DL1ABC", "DL1ABC/M": "DL1ABC", "DL1ABC/MM": "DL1ABC",
		"DL1ABC/QRP": "DL1ABC", "DL1ABC/A": "DL1ABC", "DL1ABC/P/QRP": "DL1ABC",
		"DL/W1AW": "DL/W1AW", "DL/W1AW/P": "DL/W1AW", "W1AW/4": "W1AW/4",
	} {
		if got := cwRowCall(call); got != want {
			t.Errorf("cwRowCall(%q) = %q, want %q", call, got, want)
		}
	}
}

func TestStatsShowRBNHeard(t *testing.T) {
	x := withRBNHeard(t)
	now := time.Now().Unix()
	x.linkUp(now - 3600)
	x.observe(cwReport(now, "DK0TE-#", "JO31", "K1ABC", "20m", 9))
	rec := httptest.NewRecorder()
	statsHandler(rec, httptest.NewRequest(http.MethodGet, "/api/stats", nil))
	var got struct {
		RBNHeard rbnHeardStatsBlock `json:"rbn_heard"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := rbnHeardStatsBlock{Reports: 1, ReportLimit: rbnHeardMaxReports, Receivers: 1, Complete: true}
	if got.RBNHeard != want {
		t.Fatalf("rbn_heard %+v, want %+v", got.RBNHeard, want)
	}
}

// Readers ask while reports arrive (run with -race).
func TestRBNHeardConcurrentWithIngest(t *testing.T) {
	x := withRBNHeard(t)
	x.maxReports = 200
	now := time.Now().Unix()
	x.linkUp(now - 3600)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 2000; i++ {
			x.observe(cwReport(now, fmt.Sprintf("DK%dAA-#", i%10), "JO31", fmt.Sprintf("K%dAB", i%300), "20m", i%30))
			if i%100 == 0 {
				x.prune(now)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			rbnSkimmers.set(map[string]rbnSkimmer{"DK1AA": {loc: "JO31", online: true}}, now)
			x.learn([]rbnBandSeen{{"DK1AA-#", "40m", now}})
		}
	}()
	for i := 0; i < 50; i++ {
		rec := getCWHeard("qth=JO32&calls=K1AB:20m,W1AW:40m")
		if rec.Code != http.StatusOK {
			t.Fatal(rec.Body.String())
		}
		x.stats(now)
	}
	wg.Wait()
}

// TestRBNReceiverBandsAgainstPostgres runs the real query on a temporary table:
// HORST_TEST_POSTGRES_DSN=postgres://... go test -run RBNReceiverBandsAgainstPostgres
func TestRBNReceiverBandsAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("HORST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set HORST_TEST_POSTGRES_DSN to a scratch database")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1 // a temporary table belongs to one connection
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `
		CREATE TEMP TABLE dx_raw_spots (spot_time BIGINT, sender_callsign TEXT, band TEXT, mode TEXT, source_type TEXT);
		INSERT INTO dx_raw_spots VALUES
			(1000, 'DK0TE-#', '20m', 'CW', 'rbn'), (1500, 'DK0TE-#', '20m', 'CW', 'rbn'),
			(4600, 'DK0TE-#', '20m', 'CW', 'rbn'), (999, 'DK0TE-#', '40m', 'CW', 'rbn'),
			(1200, 'DK0TE-#', '15m', 'RTTY', 'rbn'), (1200, 'DL1ABC', '10m', 'CW', 'mqtt')`); err != nil {
		t.Fatal(err)
	}
	got, err := (&dxPostgresStore{pool: pool}).loadRBNReceiverBands(1000, 4600)
	if err != nil || !slices.Equal(got, []rbnBandSeen{{"DK0TE-#", "20m", 1500}}) {
		t.Fatalf("got %v, %v", got, err)
	}
}
