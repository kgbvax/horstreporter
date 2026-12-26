package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Almanac SNR share (plan KTD13): ingest counters, schema, fold histograms,
// the min_snr floor in the 30-day view and the drill-down, and the WSPR
// backfill bins.

// ---------------------------------------------------------------------------
// Ingest
// ---------------------------------------------------------------------------

func TestRegionDeltaTierBoundaries(t *testing.T) {
	var d regionDelta
	for _, snr := range []int{-21, -20, -16, -15, -11, -10, -6, -5, -1, 0, 5} {
		d.observeSpot(snr)
	}
	want := regionDelta{Count: 11, SNR: 11, GE: [almanacSNRTiers]int64{10, 8, 6, 4, 2}}
	if d != want {
		t.Fatalf("delta = %+v, want %+v (tiers inclusive at -20/-15/-10/-5/0)", d, want)
	}
}

func TestObserveSNRCounters(t *testing.T) {
	now := time.Now().Unix()
	spot := func(rp int, md string) MQTTMessage {
		return MQTTMessage{T: now - 60, RP: rp, SC: "K1ABC", SL: "FN31", RC: "DL1ABC", RL: "JO32", B: "20m", MD: md}
	}
	s := newObserveTestStore()
	for _, rp := range []int{-15, -16, 0, -1} {
		_ = s.observe(spot(rp, "FT8"), "20m", 0, 0, 0)
	}
	if len(s.pendingRegion) != 2 {
		t.Fatalf("region keys = %d, want 2", len(s.pendingRegion))
	}
	want := regionDelta{Count: 4, SNR: 4, GE: [almanacSNRTiers]int64{4, 3, 2, 2, 1}}
	for k, d := range s.pendingRegion {
		if d != want {
			t.Fatalf("key %+v: delta %+v, want %+v", k, d, want)
		}
	}
}

func TestBaselineFlushStmtsSNRColumns(t *testing.T) {
	k := dxPulseRegionBaselineDailyKey{TargetGrid4: "JO32", Band: "20m", SlotOfDay: 36, Region: "NA", DayIndex: 100}
	region := map[dxPulseRegionBaselineDailyKey]regionDelta{
		k: {Count: 7, SNR: 5, GE: [almanacSNRTiers]int64{5, 4, 3, 2, 1}},
	}
	for _, withSNR := range []bool{true, false} {
		var sqls []string
		var regionArgs, totalArgs []any
		baselineFlushStmts(nil, region, nil, withSNR, func(sql string, args ...any) {
			sqls = append(sqls, sql)
			switch {
			case strings.Contains(sql, "INSERT INTO dx_region_baseline_daily"):
				regionArgs = args
			case strings.Contains(sql, "INSERT INTO almanac_ingest_slots"):
				totalArgs = args
			}
		})
		if len(sqls) != 2 {
			t.Fatalf("withSNR=%v: %d statements", withSNR, len(sqls))
		}
		if totalArgs[3] != int64(7) {
			t.Fatalf("ingest totals must stay all-spot counts: %v", totalArgs)
		}
		if !withSNR {
			if len(regionArgs) != 6 || regionArgs[5] != int64(7) || strings.Contains(sqls[0], "snr_") {
				t.Fatalf("degraded flush must write spot_count only: %v %q", regionArgs, sqls[0])
			}
			continue
		}
		want := []any{"JO32", "20m", 36, "NA", int64(100), int64(7), int64(5), int64(5), int64(4), int64(3), int64(2), int64(1)}
		if len(regionArgs) != len(want) {
			t.Fatalf("args = %v", regionArgs)
		}
		for i := range want {
			if regionArgs[i] != want[i] {
				t.Fatalf("arg %d = %v, want %v", i, regionArgs[i], want[i])
			}
		}
		for _, c := range regionSNRColumnNames {
			if !strings.Contains(sqls[0], c+" = dx_region_baseline_daily."+c+" + EXCLUDED."+c) {
				t.Fatalf("upsert must add %s: %q", c, sqls[0])
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Schema
// ---------------------------------------------------------------------------

type fakeSNRSchema struct {
	present            int
	checkErr, alterErr error
	alters             int
	seeded             []int64
	addedAt            []int64
}

func (f *fakeSNRSchema) recordColumnsAdded(_ context.Context, unix int64) error {
	f.addedAt = append(f.addedAt, unix)
	return nil
}

func (f *fakeSNRSchema) columnsPresent(context.Context) (int, error) { return f.present, f.checkErr }
func (f *fakeSNRSchema) alterWithLockTimeout(context.Context) error {
	f.alters++
	if f.alterErr == nil {
		f.present = len(regionSNRColumnNames)
	}
	return f.alterErr
}
func (f *fakeSNRSchema) seedSince(_ context.Context, day int64) error {
	f.seeded = append(f.seeded, day)
	return nil
}

func TestEnsureRegionSNRColumns(t *testing.T) {
	ctx := context.Background()
	t.Run("present: no ALTER", func(t *testing.T) {
		db := &fakeSNRSchema{present: 6}
		var ready atomic.Bool
		if !ensureRegionSNRColumns(ctx, db, &ready, 100) || !ready.Load() || db.alters != 0 {
			t.Fatalf("present columns must skip the ALTER (it takes the table lock): alters=%d", db.alters)
		}
		if len(db.addedAt) != 0 {
			t.Fatalf("no ALTER, no column-add time: %v", db.addedAt)
		}
		if len(db.seeded) != 1 || db.seeded[0] != 101 {
			t.Fatalf("SNR start must be seeded as tomorrow: %v", db.seeded)
		}
	})
	t.Run("missing: ALTER", func(t *testing.T) {
		db := &fakeSNRSchema{present: 3}
		var ready atomic.Bool
		if !ensureRegionSNRColumns(ctx, db, &ready, 100) || !ready.Load() || db.alters != 1 {
			t.Fatalf("missing columns must be added once")
		}
		if len(db.addedAt) != 1 || db.addedAt[0] <= 0 {
			t.Fatalf("the column-add time must be recorded (SNR backfill cutoff): %v", db.addedAt)
		}
	})
	t.Run("ALTER fails: degrade", func(t *testing.T) {
		db := &fakeSNRSchema{alterErr: errors.New("canceling statement due to lock timeout")}
		var ready atomic.Bool
		if ensureRegionSNRColumns(ctx, db, &ready, 100) || ready.Load() || len(db.seeded) != 0 {
			t.Fatalf("a failed ALTER must leave SNR off and record no start")
		}
	})
	t.Run("check fails: degrade", func(t *testing.T) {
		db := &fakeSNRSchema{checkErr: errors.New("down")}
		var ready atomic.Bool
		if ensureRegionSNRColumns(ctx, db, &ready, 100) || ready.Load() || db.alters != 0 {
			t.Fatalf("a failed check must not ALTER")
		}
	})
}

func TestRegionSNRSchemaSQL(t *testing.T) {
	if strings.Count(regionSNRColumnsAlterSQL, "ALTER TABLE") != 1 {
		t.Fatalf("all SNR columns must be added in ONE statement")
	}
	for _, c := range regionSNRColumnNames {
		if !strings.Contains(regionSNRColumnsAlterSQL, "ADD COLUMN IF NOT EXISTS "+c+" INTEGER NOT NULL DEFAULT 0") {
			t.Fatalf("missing %s: %q", c, regionSNRColumnsAlterSQL)
		}
	}
	if !strings.Contains(regionSNRLockTimeoutSQL, "SET LOCAL lock_timeout = '5s'") {
		t.Fatalf("lock timeout: %q", regionSNRLockTimeoutSQL)
	}
	if !strings.Contains(regionSNRColumnsPresentSQL, "$1::text[]") || !strings.Contains(almanacSNRSinceSeedSQL, "DO NOTHING") {
		t.Fatalf("presence check must cast its array; the start is written once")
	}
	if len(regionSNRColumnNames) != 1+almanacSNRTiers {
		t.Fatalf("one snr_ge column per tier")
	}
}

// ---------------------------------------------------------------------------
// Fold
// ---------------------------------------------------------------------------

func snrDailyRow(grid, band, region string, slot int, n int64, snrs ...int) almanacDailyRow {
	var d regionDelta
	for _, s := range snrs {
		d.observeSpot(s)
	}
	return almanacDailyRow{Grid4: grid, Band: band, Region: region, Slot: slot, Count: n, SNR: d.SNR, GE: d.GE}
}

func TestAlmanacFoldWritesHistogramsFromSNRStart(t *testing.T) {
	today := almanacTestToday()
	d1, d2, d3 := today-4, today-3, today-2
	ym, dom1 := almanacYearMonthDOM(d1)
	_, dom2 := almanacYearMonthDOM(d2)
	_, dom3 := almanacYearMonthDOM(d3)
	if ym3, _ := almanacYearMonthDOM(d3); ym3 != ym {
		t.Skip("fixture days straddle a month")
	}
	st := newFakeAlmanacFoldStore()
	st.state.watermark, st.state.hasWatermark = d1-1, true
	st.snrSince, st.hasSNRSince = d2, true
	// d1 is the partial deploy day: its counters must not be stored.
	st.daily[d1] = []almanacDailyRow{snrDailyRow("JO32", "20m", "NA", 10, 3, -3, -3)}
	st.daily[d2] = []almanacDailyRow{snrDailyRow("JO32", "20m", "NA", 10, 4, -22, -12, 1)}
	st.daily[d3] = []almanacDailyRow{snrDailyRow("JO32", "20m", "NA", 11, 2, -7)}
	f := newTestAlmanacFolder(st, finalFlush(today))
	if err := f.runOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	enc := st.state.counts[fakeSeasonKey{"JO32", "20m", "NA", ym}]
	if len(enc) == 0 || enc[0] != almanacSparseVersion3 {
		t.Fatalf("fold must write v3: %x", enc)
	}
	var dense [almanacSeasonCountsLen]byte
	var hist [almanacSeasonCountsLen]almanacSNRHist
	if err := almanacSparseDecodeHist(enc, &dense, &hist); err != nil {
		t.Fatal(err)
	}
	p1, p2, p3 := almanacSegmentOffset(dom1)+10, almanacSegmentOffset(dom2)+10, almanacSegmentOffset(dom3)+11
	if dense[p1] != 3 || hist[p1] != (almanacSNRHist{}) {
		t.Fatalf("day before the SNR start: count %d hist %v, want 3 and no SNR data", dense[p1], hist[p1])
	}
	if dense[p2] != 4 || hist[p2] != (almanacSNRHist{1, 0, 1, 0, 0, 1}) {
		t.Fatalf("d2: count %d hist %v", dense[p2], hist[p2])
	}
	// d3's fold (a later read-modify-write) kept d2's histogram.
	if dense[p3] != 2 || hist[p3] != (almanacSNRHist{0, 0, 0, 1, 0, 0}) {
		t.Fatalf("d3: count %d hist %v", dense[p3], hist[p3])
	}
}

func TestAlmanacFoldStreamSQL(t *testing.T) {
	for _, c := range regionSNRColumnNames {
		if !strings.Contains(almanacFoldStreamSNRSQL, c+"::bigint") {
			t.Fatalf("SNR stream must read %s: %q", c, almanacFoldStreamSNRSQL)
		}
		if strings.Contains(almanacFoldStreamSQL, c) {
			t.Fatalf("the no-SNR stream must not reference %s (columns may be missing)", c)
		}
	}
	if strings.Count(almanacFoldStreamSQL, "0::bigint") != 1+almanacSNRTiers {
		t.Fatalf("no-SNR stream must keep the scan shape: %q", almanacFoldStreamSQL)
	}
	if almanacFoldUsesSNR(10, 11, true) || !almanacFoldUsesSNR(11, 11, true) || almanacFoldUsesSNR(20, 0, false) {
		t.Fatalf("almanacFoldUsesSNR drifted")
	}
}

// ---------------------------------------------------------------------------
// Reader: 30-day view
// ---------------------------------------------------------------------------

func TestAlmanacSNRTierFor(t *testing.T) {
	for db, want := range map[int]int{-40: -20, -23: -20, -18: -20, -17: -15, -12: -10, -8: -10, -7: -5, -3: -5, -2: 0, 0: 0, 30: 0} {
		if got := almanacSNRTierFloors[almanacSNRTierFor(db)]; got != want {
			t.Errorf("tier(%d) = %d, want %d", db, got, want)
		}
	}
}

func TestAlmanacParseMinSNR(t *testing.T) {
	get := func(q string) (*int, int, error) {
		return almanacParseMinSNR(httptest.NewRequest(http.MethodGet, "/api/almanac?qth=JO32"+q, nil))
	}
	if v, tier, err := get(""); v != nil || tier != -1 || err != nil {
		t.Fatalf("absent = any SNR")
	}
	if v, tier, err := get("&min_snr=-12"); err != nil || *v != -12 || tier != 2 {
		t.Fatalf("-12 → tier -10: %v %d %v", v, tier, err)
	}
	for _, bad := range []string{"abc", "-41", "31", "1.5", "-12dB"} {
		if _, _, err := get("&min_snr=" + bad); err == nil {
			t.Errorf("min_snr=%s must be rejected", bad)
		}
	}
}

// snrWorld: JO32 active on every band all window (no SNR), SNR collection
// from win.Start+10; after that, on 20m to NA:
//   - slot 26: 3 spots at −12 dB every day,
//   - slot 28: 3 spots at −3 dB every day,
//   - slot 30: 3 spots without SNR every day (as historic DX-cluster rows left),
//   - slot 32: even days 2 @ −12 + 2 @ +1, odd days 6 @ −12 + 1 @ +1.
//
// Days before the start carry the same spots (fold would not store their
// SNR; the reader must ignore it anyway).
func snrWorld(withSNR bool) *fakeAggStore {
	f := newAggWorld()
	win := almanacWindowFor(aggTestNow.Unix())
	f.activeAllBands("JO32", win.Start, win.Today, allSlots())
	f.snrSince, f.hasSNRSince = win.Start+10, true
	add := func(d int64, slot int, n int64, snr int) {
		if withSNR {
			f.addSNR("JO32", "20m", "NA", d, slot, n, snr)
		} else {
			f.add("JO32", "20m", "NA", d, slot, n)
		}
	}
	for d := win.Start; d <= win.Today; d++ {
		add(d, 26, 3, -12)
		add(d, 28, 3, -3)
		f.add("JO32", "20m", "NA", d, 30, 3)
		if (d-win.Start)%2 == 0 {
			add(d, 32, 2, -12)
			add(d, 32, 2, 1)
		} else {
			add(d, 32, 6, -12)
			add(d, 32, 1, 1)
		}
	}
	return f
}

func computeAggTier(t *testing.T, f *fakeAggStore, tier int) *almanacTypical {
	t.Helper()
	win := almanacWindowFor(aggTestNow.Unix())
	acc, err := readAlmanacAccum(context.Background(), f, "JO32", win, false, tier)
	if err != nil {
		t.Fatal(err)
	}
	return computeAlmanacTypical(acc)
}

func TestAlmanacNoFloorUnchangedBySNRData(t *testing.T) {
	a := computeAggTier(t, snrWorld(true), -1)
	b := computeAggTier(t, snrWorld(false), -1)
	if len(a.Lanes) != len(b.Lanes) {
		t.Fatalf("lanes %d vs %d", len(a.Lanes), len(b.Lanes))
	}
	for i := range a.Lanes {
		if a.Lanes[i] != b.Lanes[i] {
			t.Fatalf("lane %s/%s differs with SNR data present (any-SNR view must be unchanged)", a.Lanes[i].Band, a.Lanes[i].Region)
		}
		if a.Lanes[i].Share != ([almanacSlotsPerDay]uint16{}) {
			t.Fatalf("no share without a floor")
		}
	}
	l := findLane(t, a, "20m", "NA")
	if l.N[26] != 30 || l.M[26] != 30 || l.N[30] != 30 {
		t.Fatalf("any SNR: slot 26 %d/%d, slot 30 n=%d", l.N[26], l.M[26], l.N[30])
	}
}

func shareOf(t *testing.T, code uint16) (float64, bool) {
	t.Helper()
	return almanacShareValue(code)
}

func TestAlmanacFloorOpenSemantics(t *testing.T) {
	f := snrWorld(true)
	// Tier −15: −12 dB spots pass.
	l := findLane(t, computeAggTier(t, f, 1), "20m", "NA")
	if l.M[26] != 20 || l.N[26] != 20 {
		t.Fatalf("≥−15 slot 26: %d/%d, want 20/20 (days before the SNR start left out)", l.N[26], l.M[26])
	}
	if v, ok := shareOf(t, l.Share[26]); !ok || v != 1 {
		t.Fatalf("≥−15 slot 26 share = %v %v, want 1", v, ok)
	}
	// Cells with only SNR-less spots (historic DX-cluster rows): not open, no share.
	if l.N[30] != 0 || l.M[30] != 20 {
		t.Fatalf("cluster-only slot 30: %d/%d, want 0/20", l.N[30], l.M[30])
	}
	if _, ok := shareOf(t, l.Share[30]); ok {
		t.Fatalf("cluster-only slot must have no share")
	}
	// Tier −10: −12 dB spots fail, −3 dB pass.
	l = findLane(t, computeAggTier(t, f, 2), "20m", "NA")
	if l.N[26] != 0 || l.M[26] != 20 || l.N[28] != 20 {
		t.Fatalf("≥−10: slot 26 %d/%d, slot 28 n=%d", l.N[26], l.M[26], l.N[28])
	}
	if v, ok := shareOf(t, l.Share[26]); !ok || v != 0 {
		t.Fatalf("≥−10 slot 26 share = %v, want 0", v)
	}
	// Pooled share: Σ≥floor / Σ SNR spots = (10·2 + 10·1) / (10·4 + 10·7).
	if v, ok := shareOf(t, l.Share[32]); !ok || v != 0.273 {
		t.Fatalf("pooled share = %v, want 0.273 (30/110, not the mean of daily ratios)", v)
	}
	// Even days open (2 ≥ k), odd days not (1 < k).
	if l.N[32] != 10 {
		t.Fatalf("slot 32 n = %d, want 10", l.N[32])
	}
}

func TestAlmanacFloorWithoutSNRDataIsUnknown(t *testing.T) {
	f := snrWorld(true)
	f.hasSNRSince = false
	typ := computeAggTier(t, f, 1)
	l := findLane(t, typ, "20m", "NA")
	for s := 0; s < almanacSlotsPerDay; s++ {
		if l.M[s] != 0 || !l.unknown(s) {
			t.Fatalf("slot %d: m=%d; without SNR data a floor must read unknown, never closed", s, l.M[s])
		}
	}
}

func TestAlmanacHandlerMinSNR(t *testing.T) {
	f := snrWorld(true)
	s, _, _ := newTestAlmanacService(f)
	req := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/almanac?qth=JO32"+q, nil))
		return rec
	}
	for _, bad := range []string{"&min_snr=x", "&min_snr=-41", "&min_snr=31"} {
		if rec := req(bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status %d, want 400", bad, rec.Code)
		}
	}
	rec := req("&min_snr=-12")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		MinSNR       *int    `json:"min_snr"`
		SNRTier      *int    `json:"snr_tier"`
		SNRSince     *string `json:"snr_since"`
		SNRAvailable bool    `json:"snr_available"`
		Lanes        []struct {
			Band, Region string
			Share        []*float64 `json:"share"`
		} `json:"lanes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	win := almanacWindowFor(aggTestNow.Unix())
	if body.MinSNR == nil || *body.MinSNR != -12 || body.SNRTier == nil || *body.SNRTier != -10 ||
		!body.SNRAvailable || body.SNRSince == nil || *body.SNRSince != almanacDayString(win.Start+10) {
		t.Fatalf("snr fields = %+v", body)
	}
	found := false
	for _, l := range body.Lanes {
		if l.Band == "20m" && l.Region == "NA" {
			found = true
			if len(l.Share) != almanacSlotsPerDay || l.Share[28] == nil || *l.Share[28] != 1 || l.Share[30] != nil {
				t.Fatalf("share array wrong: %v", l.Share)
			}
		}
	}
	if !found {
		t.Fatalf("lane missing")
	}
	// Same tier → same cache entry; another tier → its own read.
	calls := f.txCalls
	if rec := req("&min_snr=-11"); rec.Code != http.StatusOK || f.txCalls != calls {
		t.Fatalf("-11 snaps to the cached -10 tier: tx calls %d → %d", calls, f.txCalls)
	}
	if rec := req("&min_snr=-16"); rec.Code != http.StatusOK || f.txCalls != calls+1 {
		t.Fatalf("-16 (tier -15) must read: tx calls %d → %d", calls, f.txCalls)
	}
	// Any SNR: no share, null floor fields; bare-grid4 key (widget summary).
	rec = req("")
	if strings.Contains(rec.Body.String(), `"share"`) || !strings.Contains(rec.Body.String(), `"min_snr":null`) {
		t.Fatalf("any-SNR body must carry no share and a null min_snr")
	}
	if s.peek("JO32") == nil || s.peek("JO32|snr-10") == nil || s.peek("JO32|snr-15") == nil {
		t.Fatalf("cache keys per tier missing")
	}
}

// ---------------------------------------------------------------------------
// Reader: seasonal drill-down
// ---------------------------------------------------------------------------

func TestAlmanacSeasonFloor(t *testing.T) {
	f := newFakeAggStore(aggToday() - 3)
	oct1, oct14 := seasonDay(2026, 10, 1), seasonDay(2026, 10, 14)
	f.snrSince, f.hasSNRSince = seasonDay(2026, 10, 5), true
	for d := oct1; d <= oct14; d++ {
		f.addSNR("JO32", "20m", "NA", d, 26, 3, -3)
		f.addSNR("JO32", "20m", "NA", d, 27, 1, -3)
		f.addSNR("JO32", "20m", "NA", d, 27, 3, -12)
	}
	f.setLayerIngest(almanacSeasonLayerPSKR, oct1, oct14, 1000)
	f.wsprDays("JO32", "20m", "NA", seasonDay(2025, 12, 1), seasonDay(2025, 12, 31), 26, 2)
	res, err := readAlmanacSeason(context.Background(), f, "JO32", 0, "20m", "NA", aggTestNow,
		almanacWSPRCoverage([]string{"JO32"}), 2)
	if err != nil {
		t.Fatal(err)
	}
	oct := seasonMonthOf(t, res, time.October)
	// Oct 5–14: 10 SNR-covered days.
	if oct.Days != 10 || oct.M[26] != 10 || oct.N[26] != 10 || oct.N[27] != 0 {
		t.Fatalf("oct: days %d slot26 %d/%d slot27 n=%d", oct.Days, oct.N[26], oct.M[26], oct.N[27])
	}
	if v, ok := almanacShareValue(oct.Share[27]); !ok || v != 0.25 {
		t.Fatalf("slot 27 share = %v, want 0.25", v)
	}
	if dec := seasonMonthOf(t, res, time.December); dec.Year != 0 {
		t.Fatalf("with a floor the WSPR fallback is not used: %+v", dec)
	}
	for _, l := range f.seasonLayers {
		if l == almanacSeasonLayerWSPR {
			t.Fatalf("WSPR layer read with a floor")
		}
	}
	// Handler: 400 on a bad floor; share + snr fields on a good one.
	s, _, _ := newTestAlmanacService(f)
	rec := almanacSeasonGet(s, "?qth=JO32&band=20m&region=NA&min_snr=99")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad min_snr: %d", rec.Code)
	}
	rec = almanacSeasonGet(s, "?qth=JO32&band=20m&region=NA&min_snr=-9")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"snr_tier":-10`) ||
		!strings.Contains(rec.Body.String(), `"share":[`) {
		t.Fatalf("season with floor: %d %s", rec.Code, rec.Body)
	}
}

// ---------------------------------------------------------------------------
// WSPR backfill bins
// ---------------------------------------------------------------------------

func TestAlmanacWSPRSNRBins(t *testing.T) {
	sql := almanacWSPRRingSQL("'JO32'", 0, 3600)
	for _, want := range []string{"countIf(snr < -20)", "countIf(snr >= -20 AND snr < -15)", "countIf(snr >= -5 AND snr < 0)", "countIf(snr >= 0)"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("ring SQL lacks %q: %s", want, sql)
		}
	}
	var r almanacWSPRAggRow
	if err := json.Unmarshal([]byte(`{"slot":20,"band":14,"rx4":"JO32","tx4":"FN20","c":6,"h":[1,"2",0,0,0,3]}`), &r); err != nil {
		t.Fatal(err)
	}
	ym := 202608
	m := newAlmanacWSPRMonth("JO32", []string{"JO32"}, ym, false)
	first, _ := almanacWSPRMonthDays(ym)
	m.addRing(first+2, r)
	k := almanacSegKey{Grid4: "JO32", Band: "20m", Region: almanacWSPRRegion("FN20")}
	enc := m.encode(k)
	var dense [almanacSeasonCountsLen]byte
	var hist [almanacSeasonCountsLen]almanacSNRHist
	if err := almanacSparseDecodeHist(enc, &dense, &hist); err != nil {
		t.Fatal(err)
	}
	p := almanacSegmentOffset(3) + 20
	if dense[p] != 6 || hist[p] != (almanacSNRHist{1, 2, 0, 0, 0, 3}) {
		t.Fatalf("WSPR cell: %d %v", dense[p], hist[p])
	}
}

// ---------------------------------------------------------------------------
// Busy cells: bins above 255 are scaled together, not clamped one by one
// ---------------------------------------------------------------------------

func TestAlmanacSNRHistScaleKeepsShares(t *testing.T) {
	// 3000 SNR spots: 300 / 600 / 900 / 700 / 400 / 100 per bin.
	h := almanacSNRHistFromCounts(3000, [almanacSNRTiers]int64{2700, 2100, 1200, 500, 100})
	if h != (almanacSNRHist{85, 170, 255, 198, 113, 28}) {
		t.Fatalf("scaled hist = %v", h)
	}
	for tier, want := range []float64{0.9, 0.7, 0.4, 500.0 / 3000, 100.0 / 3000} {
		if got := float64(h.atLeast(tier)) / float64(h.total()); math.Abs(got-want) > 0.005 {
			t.Fatalf("share at tier %d = %.4f, want %.4f (hist %v)", tier, got, want, h)
		}
	}
	// Every bin above 255: the share still follows the real distribution.
	h = almanacSNRHistFromCounts(21000, [almanacSNRTiers]int64{20000, 18000, 15000, 11000, 6000})
	if got := float64(h.atLeast(4)) / float64(h.total()); math.Abs(got-6000.0/21000) > 0.005 {
		t.Fatalf("all-bins-busy share = %.4f (hist %v)", got, h)
	}
	// A small bin next to a busy one keeps min(count, k): the open test
	// (≥ k) reads the same as from the raw counters.
	h = almanacSNRHistFromCounts(5003, [almanacSNRTiers]int64{3, 3, 3, 3, 1})
	if h != (almanacSNRHist{255, 0, 0, 0, 2, 1}) || h.atLeast(3) != 3 || h.atLeast(4) != 1 {
		t.Fatalf("small bins = %v", h)
	}
	// Up to 255 per bin nothing changes; a scaled bin never exceeds its count.
	if h = almanacSNRHistFromCounts(260, [almanacSNRTiers]int64{5, 4, 3, 2, 1}); h != (almanacSNRHist{255, 1, 1, 1, 1, 1}) {
		t.Fatalf("exact hist = %v", h)
	}
	if h = almanacSNRHistScale(&[almanacSNRBins]int64{1 << 60, -4, 3, 1, 0, 300}); h != (almanacSNRHist{255, 0, 2, 1, 0, 2}) {
		t.Fatalf("extreme hist = %v", h)
	}
}

// TestAlmanacWSPRBusyCellScaledOnce: a WSPR cell sums many (rx4, tx4) rows;
// it is scaled once from the full sums, not saturated add by add.
func TestAlmanacWSPRBusyCellScaledOnce(t *testing.T) {
	ym := 202608
	m := newAlmanacWSPRMonth("JO32", []string{"JO32"}, ym, false)
	first, _ := almanacWSPRMonthDays(ym)
	for i := 0; i < 100; i++ { // 100 rows of 9 / 3 / 0 / 0 / 0 / 6 spots
		m.addRing(first, almanacWSPRAggRow{Slot: 20, Band: 14, Rx4: "JO32", Tx4: "FN20", C: 18, H: []almanacWSPRInt{9, 3, 0, 0, 0, 6}})
	}
	k := almanacSegKey{Grid4: "JO32", Band: "20m", Region: almanacWSPRRegion("FN20")}
	var dense [almanacSeasonCountsLen]byte
	var hist [almanacSeasonCountsLen]almanacSNRHist
	_ = almanacSparseDecodeHist(m.encode(k), &dense, &hist) // the count, 1800, is above the fixture's byte
	if got := hist[almanacSegmentOffset(1)+20]; got != (almanacSNRHist{255, 85, 0, 0, 0, 170}) {
		t.Fatalf("WSPR busy cell = %v, want the 900/300/0/0/0/600 ratios", got)
	}
	if c := m.Cells[k][almanacSegmentOffset(1)+20]; c.Count != 1800 || c.Bins != [almanacSNRBins]uint32{900, 300, 0, 0, 0, 600} {
		t.Fatalf("WSPR busy cell stored as %+v", *c)
	}
}

// TestAlmanacBusyTailDayWeighsLikeFoldedDay: a busy day gives the same
// pooled share whether it is read from the daily tail or after its fold
// (the tail rows are scaled like the folded cells).
func TestAlmanacBusyTailDayWeighsLikeFoldedDay(t *testing.T) {
	win := almanacWindowFor(aggTestNow.Unix())
	const slot, tier = 20, 4 // tier 4: ≥ 0 dB
	busy := win.Today - 2    // the first day after the watermark
	share := func(folded bool) uint16 {
		f := newAggWorld()
		f.activeAllBands("JO32", win.Start, win.Today, allSlots())
		f.snrSince, f.hasSNRSince = win.Start, true
		for d := win.Start; d < win.Today; d++ {
			if d != busy {
				f.addSNR("JO32", "20m", "NA", d, slot, 4, 3) // quiet days: all ≥ 0 dB
			}
		}
		f.addSNR("JO32", "20m", "NA", busy, slot, 2900, -12)
		f.addSNR("JO32", "20m", "NA", busy, slot, 100, 3)
		if folded {
			f.foldDay(busy)
		}
		for _, l := range computeAggTier(t, f, tier).Lanes {
			if l.Band == "20m" && l.Region == "NA" {
				return l.Share[slot]
			}
		}
		t.Fatal("lane missing")
		return 0
	}
	tail, folded := share(false), share(true)
	if tail == 0 || tail != folded {
		t.Fatalf("share code from the tail = %d, after the fold = %d; want equal", tail, folded)
	}
}

// TestAlmanacTailSNRScaleAgainstPostgres checks that the tier tail SQL scales
// each daily row exactly like almanacSNRHistFromCounts. It runs on a TEMP
// table, so any database will do:
// HORST_TEST_POSTGRES_DSN=postgres://... go test -run TailSNRScaleAgainstPostgres
func TestAlmanacTailSNRScaleAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("HORST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set HORST_TEST_POSTGRES_DSN to a scratch database")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `CREATE TEMP TABLE dx_region_baseline_daily (
		target_grid4 TEXT, band TEXT, region TEXT, day_index BIGINT, slot_of_day INTEGER, spot_count INTEGER,
		snr_spots INTEGER NOT NULL DEFAULT 0, snr_ge_m20 INTEGER NOT NULL DEFAULT 0, snr_ge_m15 INTEGER NOT NULL DEFAULT 0,
		snr_ge_m10 INTEGER NOT NULL DEFAULT 0, snr_ge_m5 INTEGER NOT NULL DEFAULT 0, snr_ge_0 INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	type row struct {
		n  int64
		ge [almanacSNRTiers]int64
	}
	rows := []row{
		{3000, [almanacSNRTiers]int64{2700, 2100, 1200, 500, 100}},
		{21000, [almanacSNRTiers]int64{20000, 18000, 15000, 11000, 6000}},
		{5003, [almanacSNRTiers]int64{3, 3, 3, 3, 1}},
		{10, [almanacSNRTiers]int64{9, 7, 7, 4, 3}},
		{2, [almanacSNRTiers]int64{5, 1, 0, 0, 0}}, // inconsistent
		{0, [almanacSNRTiers]int64{}},
		{2000000000, [almanacSNRTiers]int64{1999999999, 1000000000, 400, 256, 255}},
	}
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 300; i++ {
		var r row
		prev := rng.Int63n(4000)
		r.n = prev
		for b := range r.ge {
			prev = rng.Int63n(prev + 1)
			r.ge[b] = prev
		}
		rows = append(rows, r)
	}
	// One row per slot of one square, so each SQL group is one daily row;
	// the last two rows share a slot in two squares of the ring (summed).
	for i, r := range rows {
		grid, slot := "JO32", i
		if i == len(rows)-1 {
			grid, slot = "JO33", i-1
		}
		if _, err := conn.Exec(ctx, `INSERT INTO dx_region_baseline_daily VALUES ($1,'20m','NA',100,$2,$3,$4,$5,$6,$7,$8,$9)`,
			grid, slot, r.n+1, r.n, r.ge[0], r.ge[1], r.ge[2], r.ge[3], r.ge[4]); err != nil {
			t.Fatal(err)
		}
	}
	for tier := 0; tier < almanacSNRTiers; tier++ {
		want := map[int][2]int64{}
		for i, r := range rows {
			slot := i
			if i == len(rows)-1 {
				slot = i - 1
			}
			h := almanacSNRHistFromCounts(r.n, r.ge)
			w := want[slot]
			want[slot] = [2]int64{w[0] + int64(h.total()), w[1] + int64(h.atLeast(tier))}
		}
		tx := &pgAlmanacReadTx{snrColumns: true}
		if tx.tx, err = conn.Begin(ctx); err != nil {
			t.Fatal(err)
		}
		seen := 0
		err := tx.tailCounts(ctx, []string{"JO32", "JO33"}, []int32{0, 0}, []string{"20m"}, 99, 100, 100, tier,
			func(_ int, _, _ string, _ int64, slot int, _, snr, ge int64) {
				seen++
				if w := want[slot]; snr != w[0] || ge != w[1] {
					t.Errorf("tier %d slot %d: SQL (snr %d, ge %d), Go (snr %d, ge %d)", tier, slot, snr, ge, w[0], w[1])
				}
			})
		_ = tx.tx.Rollback(ctx)
		if err != nil {
			t.Fatalf("tier %d: %v", tier, err)
		}
		if seen != len(want) {
			t.Fatalf("tier %d: %d groups, want %d", tier, seen, len(want))
		}
	}
}
