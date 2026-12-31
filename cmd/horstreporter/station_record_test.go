package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStationRecordFinal(t *testing.T) {
	day := func(s string) int64 {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return utcDayIndex(d.Unix())
	}
	for _, c := range []struct {
		ym    int
		today string
		want  bool
	}{
		{202612, "2026-12-31", false},
		{202612, "2027-01-02", false},
		{202612, "2027-01-03", true},
		{202702, "2027-03-02", false},
		{202702, "2027-03-03", true},
		{202802, "2028-03-02", false}, // 29 days
		{202802, "2028-03-03", true},
	} {
		if got := stationRecordFinal(c.ym, day(c.today), day(c.today)); got != c.want {
			t.Errorf("month %d on %s: %v, want %v", c.ym, c.today, got, c.want)
		}
	}
	if stationRecordFinal(202612, day("2027-01-09"), day("2026-12-31")) {
		t.Error("the clock alone ends the month, no later day has counts")
	}
	if ym := stationRecordYM(day("2026-12-31")); ym != 202612 {
		t.Errorf("month of 31 December = %d", ym)
	}
	if ym := stationRecordYM(day("2027-01-01")); ym != 202701 {
		t.Errorf("month of 1 January = %d", ym)
	}
}

func TestStationRecordStatsWithoutPostgres(t *testing.T) {
	var r *stationRecorder
	if r.stats() != nil {
		t.Error("want null")
	}
	if b := (&stationRecorder{}).stats(); b.LastStoredMonth != "" || b.MonthsWaiting != nil {
		t.Errorf("before the first run: %+v, want an unknown state", b)
	}
}

// The export for the second machine must hold each table of the record.
func TestStationRecordTablesAreCopied(t *testing.T) {
	for _, file := range []string{"../../scripts/record-export.sh", "../../docs/runbooks/permanent-record-copies.md", "../../SCHEMA.md"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, table := range stationRecordTables {
			if !strings.Contains(string(b), table) {
				t.Errorf("%s does not name %s", file, table)
			}
		}
	}
}

// stationRecordRig is a scratch database with the daily and permanent tables.
type stationRecordRig struct {
	*testing.T
	*stationRecorder
}

func newStationRecordRig(t *testing.T) stationRecordRig {
	s := stationTestStore(t)
	drop := func() {
		if _, err := s.pool.Exec(context.Background(), `DROP TABLE IF EXISTS `+strings.Join(stationRecordTables, ", ")); err != nil {
			t.Error(err)
		}
	}
	drop()
	t.Cleanup(drop)
	r := stationRecordRig{t, &stationRecorder{store: s}}
	if err := s.ensureStationRecord(context.Background()); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r stationRecordRig) exec(sql string) {
	r.Helper()
	if _, err := r.store.pool.Exec(context.Background(), sql); err != nil {
		r.Fatal(err)
	}
}

func (r stationRecordRig) query(sql string) (out string) {
	r.Helper()
	if err := r.store.pool.QueryRow(context.Background(), `SELECT COALESCE(string_agg(r::text, ' ' ORDER BY r::text), '') FROM (`+sql+`) r`).Scan(&out); err != nil {
		r.Fatal(err)
	}
	return out
}

// add stores one half hour with the given rows, as the server does.
func (r stationRecordRig) add(start string, rows ...stationBlockSums) {
	r.Helper()
	at, err := time.Parse("2006-01-02 15:04", start)
	if err != nil {
		r.Fatal(err)
	}
	if err := r.store.writeStationHalfHour(context.Background(), stationHalfHour{Start: at.Unix(), CoveredMinutes: 30, World: 1000, Rows: rows}); err != nil {
		r.Fatal(err)
	}
}

// waitingMonths is months_waiting of the status, -1 = not known.
func (r stationRecordRig) waitingMonths() int {
	if n := r.stats().MonthsWaiting; n != nil {
		return *n
	}
	return -1
}

func (r stationRecordRig) entries(ym int, anchor, band string) []stationRecordEntry {
	r.Helper()
	var b []byte
	if err := r.store.pool.QueryRow(context.Background(), `SELECT counts FROM station_record_counts WHERE year_month=$1 AND cluster_anchor=$2 AND band=$3`, ym, anchor, band).Scan(&b); err != nil {
		r.Fatal(err)
	}
	out, err := decodeStationRecord(b)
	if err != nil {
		r.Fatal(err)
	}
	return out
}

func stationRecordRow(locator string, stations, once, reports, reporters int) stationBlockSums {
	return stationBlockSums{Block: stationBlockIndex(locator), Band: station20m,
		stationSums: stationSums{Stations: stations, Once: once, Reports: reports, Reporters: reporters}}
}

var (
	third     = time.Date(2027, 1, 3, 0, 5, 0, 0, time.UTC)
	february  = time.Date(2027, 2, 3, 0, 5, 0, 0, time.UTC)
	noMonths  = `SELECT 1 FROM station_record_months UNION ALL SELECT 2 FROM station_record_slots UNION ALL SELECT 3 FROM station_record_counts`
	monthRows = `SELECT year_month, half_hours, entries, stations, stations_once, sent_reports, reporting_stations FROM station_record_months`
)

func TestStationRecordAgainstPostgres(t *testing.T) {
	r := newStationRecordRig(t)
	jo32 := stationBlockAnchor(stationBlockIndex("JO32"))
	r.add("2026-12-26 13:00", stationRecordRow("JO32", 3, 1, 8, 2), stationRecordRow("FN31", 0, 0, 0, 4))
	r.add("2026-12-27 08:00", stationRecordRow("JO32", 0, 0, 0, 4))
	r.add("2026-12-27 08:30")
	r.add("2026-12-31 23:30", stationRecordRow("JO32", 300, 20, 70_000, 200))
	r.add("2027-01-01 00:00", stationRecordRow("JO32", 9, 9, 9, 9))

	r.runOnce(time.Date(2027, 1, 2, 23, 59, 0, 0, time.UTC))
	if got := r.query(noMonths); got != "" || r.waitingMonths() != 0 {
		t.Fatalf("before the month is final: %q, %+v", got, r.stats())
	}

	r.runOnce(third)
	want := []stationRecordEntry{
		{Pos: 25*48 + 26, stationSums: stationSums{Stations: 3, Once: 1, Reports: 8, Reporters: 2}},
		{Pos: 26*48 + 16, stationSums: stationSums{Reporters: 4}},
		{Pos: 1487, stationSums: stationSums{Stations: 300, Once: 20, Reports: 70_000, Reporters: 200}},
	}
	if got := r.entries(202612, jo32, "20m"); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := r.query(monthRows); got != "(202612,4,4,303,21,70008,210)" {
		t.Errorf("month row %s", got)
	}
	daily := r.query(`SELECT * FROM dx_station_halfhour_coverage WHERE day_index < 20819`)
	if got := r.query(`SELECT * FROM station_record_slots`); got != daily || got == "" {
		t.Errorf("slots %q, want %q", got, daily)
	}
	if s := r.stats(); s.LastStoredMonth != "2026-12" || r.waitingMonths() != 0 || s.LastErrorUnix != 0 {
		t.Errorf("stats %+v", *s)
	}

	// A second run writes nothing, also after a restart.
	before := r.query(`SELECT xmin, * FROM station_record_months`)
	again := &stationRecorder{store: r.store}
	again.runOnce(third)
	if got := r.query(`SELECT xmin, * FROM station_record_months`); got != before || again.stats().LastStoredMonth != "2026-12" || again.stats().LastErrorUnix != 0 {
		t.Errorf("second run: %q, want %q; %+v", got, before, again.stats())
	}
}

func TestStationRecordStoresWaitingMonthsInOrder(t *testing.T) {
	r := newStationRecordRig(t)
	r.add("2026-12-26 13:00")
	r.add("2027-01-05 13:00", stationRecordRow("JO32", 1, 1, 1, 1))
	r.add("2027-02-01 00:00")
	r.exec(`ALTER TABLE station_record_months ADD CONSTRAINT december_only CHECK (year_month = 202612)`)
	logs := captureLogs(t)
	r.runOnce(february)
	if got := r.query(monthRows); got != "(202612,1,0,0,0,0,0)" {
		t.Errorf("months %s, want December without stations", got)
	}
	if s := r.stats(); s.LastStoredMonth != "2026-12" || r.waitingMonths() != 1 || s.LastErrorUnix != february.Unix() {
		t.Errorf("stats after a failure %+v", *s)
	}

	r.runOnce(february.Add(time.Hour))
	if n := strings.Count(logs.String(), "is not stored"); n != 1 {
		t.Errorf("%d log lines for the failure in one day, want 1", n)
	}
	r.runOnce(february.Add(24 * time.Hour))
	if n := strings.Count(logs.String(), "is not stored"); n != 2 {
		t.Errorf("%d log lines after a day, want 2", n)
	}

	r.exec(`ALTER TABLE station_record_months DROP CONSTRAINT december_only`)
	r.runOnce(february.Add(25 * time.Hour))
	if s := r.stats(); s.LastStoredMonth != "2027-01" || r.waitingMonths() != 0 {
		t.Errorf("stats after the repair %+v", *s)
	}
}

func TestStationRecordProofFails(t *testing.T) {
	packed := func(a, b int) string {
		return fmt.Sprintf(`'\x%x'::bytea`, encodeStationRecord([]stationRecordEntry{
			{Pos: 25*48 + 16, stationSums: stationSums{Reporters: a}}, {Pos: 25*48 + 17, stationSums: stationSums{Reporters: b}}}))
	}
	// Each trigger changes a row on its way into the record.
	for name, c := range map[string]struct{ table, body, daily string }{
		"changed count":        {"station_record_counts", `NEW.counts := ` + packed(4, 6), ""},
		"exchanged half hours": {"station_record_counts", `NEW.counts := ` + packed(5, 4), ""},
		"damaged value":        {"station_record_counts", `NEW.counts := '\x02'::bytea`, ""},
		"wrong band":           {"station_record_counts", `NEW.band := '15m'`, ""},
		"missing row":          {"station_record_counts", `RETURN NULL`, ""},
		"changed completeness": {"station_record_slots", `NEW.covered_minutes := 29`, ""},
		"missing half hour":    {"station_record_slots", `RETURN NULL`, ""},
		"unknown block": {"", "", `INSERT INTO dx_station_halfhour (day_index, slot_of_day, stations, stations_once, sent_reports, reporting_stations, cluster_anchor, band)
			VALUES (20813, 16, 1, 1, 1, 1, 'XX99', '20m')`},
	} {
		t.Run(name, func(t *testing.T) {
			r := newStationRecordRig(t)
			r.add("2026-12-26 08:00", stationRecordRow("JO32", 0, 0, 0, 4))
			r.add("2026-12-26 08:30", stationRecordRow("JO32", 0, 0, 0, 5))
			if c.daily != "" {
				r.exec(c.daily)
			}
			if c.table != "" {
				r.exec(`CREATE OR REPLACE FUNCTION station_record_tamper() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN ` + c.body + `; RETURN NEW; END $$`)
				r.exec(`CREATE TRIGGER tamper BEFORE INSERT ON ` + c.table + ` FOR EACH ROW EXECUTE FUNCTION station_record_tamper()`)
				t.Cleanup(func() { r.exec(`DROP FUNCTION station_record_tamper CASCADE`) })
			}
			_, err := r.store.storeStationMonth(context.Background(), 202612)
			if !errors.Is(err, errStationRecordProof) && !errors.Is(err, errStationRecordMalformed) {
				t.Errorf("err = %v, want a failed proof", err)
			}
			if got := r.query(noMonths); got != "" {
				t.Errorf("the record holds %q after a failed proof", got)
			}
		})
	}
}

func TestStationRecordWaitsForQueuedHalfHours(t *testing.T) {
	r := newStationRecordRig(t)
	r.add("2026-12-26 08:00")
	r.add("2027-01-01 00:00")
	r.queue = newStationHalfHourQueue(nil, nil)
	r.queue.put(stationHalfHour{Start: time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC).Unix()})
	r.runOnce(third)
	if s := r.stats(); r.waitingMonths() != 1 || s.LastErrorUnix == 0 {
		t.Errorf("stored without the half hour that waits: %+v", *s)
	}
	r.queue = newStationHalfHourQueue(nil, nil)
	r.queue.put(stationHalfHour{Start: third.Unix()})
	r.runOnce(third)
	if s := r.stats(); s.LastStoredMonth != "2026-12" {
		t.Errorf("a half hour of the next month holds December back: %+v", *s)
	}
}

func TestStationPruneWaitsForRecord(t *testing.T) {
	r := newStationRecordRig(t)
	ctx := context.Background()
	prune := func(cutoff int64) {
		t.Helper()
		c, err := r.store.stationRecordCutoff(ctx, cutoff)
		if err != nil {
			t.Fatal(err)
		}
		at := func() (int64, error) { return c, nil }
		if _, err := pruneRegionBaselinesGated(func() (int64, error) { return 0, errors.New("no such table here") }, at, r.store.pruneDayIndexedBaselineOlderThan, &r.store.pruneGateFailStreak); err != nil {
			t.Fatal(err)
		}
	}
	const march20 = 20897
	if c, err := r.store.stationRecordCutoff(ctx, 20862); err != nil || c != 20862 {
		t.Errorf("empty tables: cutoff %d, %v", c, err)
	}

	r.add("2026-12-26 08:00", stationRecordRow("JO32", 1, 1, 1, 1))
	r.add("2027-01-01 00:00", stationRecordRow("JO32", 2, 2, 2, 2))
	r.runOnce(third)
	r.add("2027-02-10 00:00", stationRecordRow("JO32", 3, 3, 3, 3))
	const days = `SELECT DISTINCT day_index FROM dx_station_halfhour UNION ALL SELECT DISTINCT day_index FROM dx_station_halfhour_coverage`
	prune(march20 - 35)
	if got := r.query(days); got != "(20819) (20819) (20859) (20859)" {
		t.Errorf("January is not stored, days left: %s", got)
	}

	r.runOnce(february)
	prune(march20 - 35)
	if got := r.query(days); got != "(20859) (20859)" {
		t.Errorf("January is stored, days left: %s", got)
	}
	if got := r.query(monthRows); got != "(202612,1,1,1,1,1,1) (202701,1,1,2,2,2,2)" {
		t.Errorf("record after the prune: %s", got)
	}

	r.exec(`ALTER TABLE station_record_months RENAME TO station_record_months_away`)
	t.Cleanup(func() { r.exec(`DROP TABLE IF EXISTS station_record_months_away`) })
	if _, err := r.store.stationRecordCutoff(ctx, march20); err == nil {
		t.Error("an unreadable record must give an error, not a cutoff")
	}
}

// TestStationRecordFullMonth stores one month with as many rows as December
// 2026 and logs the time and size. Set HORST_STATION_RECORD_FULL=1.
func TestStationRecordFullMonth(t *testing.T) {
	if os.Getenv("HORST_STATION_RECORD_FULL") == "" {
		t.Skip("set HORST_STATION_RECORD_FULL=1")
	}
	r := newStationRecordRig(t)
	anchors := make([]string, 0, 648)
	for b := range 648 {
		anchors = append(anchors, "('"+stationBlockAnchor(b)+"',"+fmt.Sprint(b)+")")
	}
	// 648 blocks with 7 bands. Each pair has a fixed share of half hours,
	// together about 1,070 of 4,536 pairs per half hour.
	r.exec(`INSERT INTO dx_station_halfhour (day_index, slot_of_day, stations, stations_once, sent_reports, reporting_stations, cluster_anchor, band)
		SELECT d, s, n, n/4, n*12, n/2+1, a, b FROM (
			SELECT d, s, a, b, (1 + 40*random()^4)::int AS n, i
			FROM (VALUES ` + strings.Join(anchors, ",") + `) x(a, i), unnest(array['80m','40m','30m','20m','17m','15m','10m']) b,
				generate_series(20819, 20849) d, generate_series(0, 47) s
			WHERE random() + 0*(d+s) < 0.94 * ((i % 100) / 100.0)^3) y`)
	r.exec(`INSERT INTO dx_station_halfhour_coverage SELECT d, s, 30, 1000000, 990000 FROM generate_series(20819, 20849) d, generate_series(0, 47) s`)
	r.exec(`ANALYZE dx_station_halfhour`)
	began := time.Now()
	sum, err := r.store.storeStationMonth(context.Background(), 202701)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d half hours in %s; %s", sum.Entries, time.Since(began), r.query(`SELECT count(*), sum(length(counts)), pg_total_relation_size('station_record_counts') + pg_total_relation_size('station_record_slots') FROM station_record_counts`))
}
