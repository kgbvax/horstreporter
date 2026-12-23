package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// wsprLargeEnvelope writes a FORMAT JSON envelope with rows distinct rows.
func wsprLargeEnvelope(w io.Writer, rows int) {
	_, _ = io.WriteString(w, `{"meta":[{"name":"time","type":"DateTime"}],"data":[`)
	for i := 0; i < rows; i++ {
		if i > 0 {
			_, _ = io.WriteString(w, ",")
		}
		_, _ = fmt.Fprintf(w, `
		{
			"time": "2024-01-02 03:04:00",
			"band": 14,
			"rx_sign": "DL%dRX",
			"rx_loc": "JO62",
			"tx_sign": "K1ABC",
			"tx_loc": "FN31",
			"distance": 6000,
			"frequency": %d,
			"power": 23,
			"snr": -20
		}`, i, 14097000+i)
	}
	_, _ = fmt.Fprintf(w, `],"rows":%d,"statistics":{"elapsed":0.1,"rows_read":1}}`, rows)
}

// A busy 300 s window is over 4 MiB of FORMAT JSON. The poll must ingest all
// of it instead of cutting the body and discarding every row.
func TestFetchWSPRSpotsIngestsResponseOverFourMiB(t *testing.T) {
	before := isolateWSPRPoll(t)

	const rows = 25000
	var size int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		wsprLargeEnvelope(&b, rows)
		size = b.Len()
		_, _ = io.WriteString(w, b.String())
	}))
	defer srv.Close()

	fetchWSPRSpots(srv.Client(), srv.URL, wsprConfig{Enabled: true})

	if size <= 4<<20 {
		t.Fatalf("fixture is %d bytes, want more than 4 MiB", size)
	}
	_, failures, rowsSeen, parsed, _, _, _ := wsprDelta(wsprSnap(), before)
	if failures != 0 || rowsSeen != rows || parsed != rows {
		t.Fatalf("failures/rowsSeen/parsed = %d/%d/%d, want 0/%d/%d", failures, rowsSeen, parsed, rows, rows)
	}
}

func TestDecodeWSPRRows(t *testing.T) {
	var b strings.Builder
	wsprLargeEnvelope(&b, 3)
	full := b.String()

	var got []string
	n, err := decodeWSPRRows(strings.NewReader(full), func(s wsprSpot) { got = append(got, s.RxSign) })
	if err != nil || n != 3 || strings.Join(got, ",") != "DL0RX,DL1RX,DL2RX" {
		t.Fatalf("n=%d err=%v rows=%v", n, err, got)
	}

	// A body that ends early is an error, also when the cut is between rows.
	cut := full[:strings.LastIndex(full, `],"rows"`)]
	if n, err := decodeWSPRRows(strings.NewReader(cut), func(wsprSpot) {}); err == nil || n != 3 {
		t.Fatalf("truncated body: n=%d err=%v, want 3 rows and an error", n, err)
	}
	if _, err := decodeWSPRRows(strings.NewReader(`[1,2]`), func(wsprSpot) {}); err == nil {
		t.Fatal("non-object body must be an error")
	}
	if n, err := decodeWSPRRows(strings.NewReader(`{"rows":0}`), func(wsprSpot) {}); err != nil || n != 0 {
		t.Fatalf("envelope without data: n=%d err=%v", n, err)
	}
}

// RBN / WSPR rows go through the batched raw-spot queue (no Postgres round
// trip on the ingest goroutine) and keep their source, spotter and frequency.
func TestPersistRawSpotQueuesForBatchedFlush(t *testing.T) {
	e := newDxBaselineEngine("")
	m := MQTTMessage{T: 1700000000, SC: "w3lpl", SL: "FM19", RC: "DL1ABC", RL: "JO62", B: "20m", MD: "CW", RP: 21, F: 14024.5, Source: "rbn"}
	if e.PersistRawSpot(m, "rbn") {
		t.Fatal("PersistRawSpot reported a stored row without a store")
	}

	st := newObserveTestStore() // no pool: a synchronous insert would panic here
	e.store = st
	if !e.PersistRawSpot(m, "RBN") {
		t.Fatal("PersistRawSpot = false with a store")
	}
	e.PersistRawSpot(MQTTMessage{T: 1700000001, SC: "DL4RX", RC: "K1ABC", MD: "WSPR", F: 7040.1, Source: "wspr"}, "wspr")

	if len(st.pendingRawSpots) != 2 {
		t.Fatalf("queued rows: %d, want 2", len(st.pendingRawSpots))
	}
	if len(st.pendingGlobal) != 0 || len(st.pendingRegion) != 0 || len(st.pendingCluster) != 0 {
		t.Fatal("RBN / WSPR rows must not feed the baselines")
	}
	for _, row := range st.pendingRawSpots {
		if !row.rawOnly {
			t.Fatalf("row must be raw-only: %+v", row)
		}
	}

	rows := append([]rawSpotRow{}, st.pendingRawSpots...)
	rows = append(rows, rawSpotTestRow(5, "A", "B"))
	_, args := buildRawSpotInsertSQL(rows)
	const cols = 13
	want := [][4]any{
		{"20m", "rbn", "W3LPL", 14024.5},
		{"unknown", "wspr", "DL4RX", 7040.1},
		{"20m", "mqtt", "", (*float64)(nil)},
	}
	for i, w := range want {
		a := args[i*cols:]
		if a[1] != w[0] || a[9] != w[1] || a[10] != w[2] || a[11] != w[3] {
			t.Fatalf("row %d: band=%v source=%v spotter=%v freq=%v, want %v", i, a[1], a[9], a[10], a[11], w)
		}
	}
}

func TestClimatologyEnginesPruneDaysOutsideTheWindow(t *testing.T) {
	now := time.Now().Unix()
	today := utcDayIndex(now)
	slot := utcSlotOfDay(now)
	oldDays := func() map[int64]int64 {
		return map[int64]int64{today - 400: 3, today - 32: 2, today - 30: 5, today - 1: 7}
	}

	t.Run("prop baseline", func(t *testing.T) {
		e := newPropBaselineEngine("", "")
		live := propBaselineBucketKey("20m", "wspr", slot, "EU")
		e.buckets[live] = &propBaselineBucket{Band: "20m", Source: "wspr", SlotOfDay: slot, Region: "EU", DayCounts: oldDays()}
		e.buckets["dead"] = &propBaselineBucket{Band: "40m", Source: "wspr", SlotOfDay: 1, Region: "EU", DayCounts: map[int64]int64{today - 90: 1}}

		e.Observe(propSpot(now, "wspr", "20m", "RX", "JO62qm", "TX", "FN31ab"))

		b := e.buckets[live]
		if b == nil || len(b.DayCounts) != 3 || b.DayCounts[today] != 1 || b.DayCounts[today-30] != 5 || b.DayCounts[today-1] != 7 {
			t.Fatalf("live bucket after prune: %+v", b)
		}
		if _, ok := e.buckets["dead"]; ok {
			t.Fatal("bucket with only expired days was kept")
		}

		// Out-of-scope bands add no buckets.
		e.Observe(propSpot(now, "wspr", "70cm", "RX", "JO62qm", "TX", "FN31ab"))
		if len(e.buckets) != 1 {
			t.Fatalf("buckets = %d, want 1 (70cm is out of scope)", len(e.buckets))
		}
	})

	t.Run("wspr climatology", func(t *testing.T) {
		e := newWsprClimatologyEngine("")
		live := wsprClimatologyKey("20m", slot, "EU")
		e.buckets[live] = &wsprClimatologyBucket{Band: "20m", SlotOfDay: slot, Region: "EU", DayCounts: oldDays()}
		e.buckets["dead"] = &wsprClimatologyBucket{Band: "40m", SlotOfDay: 1, Region: "EU", DayCounts: map[int64]int64{today - 90: 1}}

		e.Observe(propSpot(now, "wspr", "20m", "RX", "JO62qm", "TX", "FN31ab"))

		b := e.buckets[live]
		if b == nil || len(b.DayCounts) != 3 || b.DayCounts[today] != 1 || b.DayCounts[today-30] != 5 {
			t.Fatalf("live bucket after prune: %+v", b)
		}
		if _, ok := e.buckets["dead"]; ok {
			t.Fatal("bucket with only expired days was kept")
		}
	})
}

func TestPropBaselineBackfillDoesNotSkipFailedChunk(t *testing.T) {
	sources := []propIntelSourceProfile{{PublicName: "pskr"}, {PublicName: "rbn"}}
	type call struct {
		src string
		day int64
	}

	t.Run("one failure is retried and the day completes", func(t *testing.T) {
		var calls []call
		var cursors []int64
		failed := false
		err := walkPropBaselineBackfillDays(10, 11, sources, 0,
			func(prof propIntelSourceProfile, dayStart, dayEnd int64) error {
				calls = append(calls, call{prof.PublicName, dayStart / 86400})
				if prof.PublicName == "pskr" && dayStart == 10*86400 && !failed {
					failed = true
					return errors.New("statement timeout")
				}
				return nil
			},
			func(day int64) error { cursors = append(cursors, day); return nil })
		if err != nil {
			t.Fatalf("err = %v", err)
		}
		want := []call{{"pskr", 10}, {"pskr", 10}, {"rbn", 10}, {"pskr", 11}, {"rbn", 11}}
		if fmt.Sprint(calls) != fmt.Sprint(want) || fmt.Sprint(cursors) != "[10 11]" {
			t.Fatalf("calls %v cursors %v", calls, cursors)
		}
	})

	t.Run("a chunk that keeps failing stops the walk before its day", func(t *testing.T) {
		var cursors []int64
		rbnCalls := 0
		err := walkPropBaselineBackfillDays(10, 12, sources, 0,
			func(prof propIntelSourceProfile, dayStart, dayEnd int64) error {
				if prof.PublicName == "rbn" {
					rbnCalls++
					return nil
				}
				if dayStart == 11*86400 {
					return errors.New("statement timeout")
				}
				return nil
			},
			func(day int64) error { cursors = append(cursors, day); return nil })
		// The old loop reset its failure counter on the rbn chunk, moved the
		// cursor past day 11 and finished as done.
		if err == nil {
			t.Fatal("walk reported success although the pskr chunk of day 11 never succeeded")
		}
		if fmt.Sprint(cursors) != "[10]" || rbnCalls != 1 {
			t.Fatalf("cursors %v rbnCalls %d, want [10] and 1", cursors, rbnCalls)
		}
	})
}
