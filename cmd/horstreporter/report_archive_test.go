package main

import (
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const archiveTestDay = int64(20810) // 2026-12-23

// fakeArchiveStore holds raw reports in memory.
type fakeArchiveStore struct {
	reports  []archivedReport
	days     map[int64]*archiveDay
	hide     int // reports that archiveReports does not return, as a broken reader would
	fail     error
	arrivals [48]int64
	onRead   func() // runs while a file is written
}

func (f *fakeArchiveStore) archiveDays(context.Context) ([]archiveDay, error) {
	var out []archiveDay
	for _, k := range slices.Sorted(maps.Keys(f.days)) {
		out = append(out, *f.days[k])
	}
	return out, f.fail
}

func (f *fakeArchiveStore) archiveFirstDay(_ context.Context, from int64) (int64, bool, error) {
	first, ok := int64(0), false
	for _, r := range f.reports {
		if d := utcDayIndex(r.Time); d >= from && (!ok || d < first) {
			first, ok = d, true
		}
	}
	return first, ok, nil
}

func (f *fakeArchiveStore) trackArchiveDays(_ context.Context, from, to int64) error {
	for d := from; d <= to; d++ {
		if f.days[d] == nil {
			f.days[d] = &archiveDay{Day: d}
		}
	}
	return nil
}

func (f *fakeArchiveStore) archiveCount(_ context.Context, from, to int64) (map[string]int64, error) {
	out := map[string]int64{}
	for _, r := range f.reports {
		if r.Time >= from && r.Time < to {
			out[r.Band]++
		}
	}
	return out, nil
}

func (f *fakeArchiveStore) archiveReports(_ context.Context, from, to int64, rows []archivedReport) ([]archivedReport, error) {
	if f.onRead != nil {
		f.onRead()
	}
	for _, r := range f.reports[min(f.hide, len(f.reports)):] {
		if r.Time >= from && r.Time < to {
			rows = append(rows, r)
		}
	}
	return rows, nil
}

func (f *fakeArchiveStore) markArchiveWritten(_ context.Context, d archiveDay) (bool, error) {
	old := f.days[d.Day]
	if old.LostAt > 0 {
		return false, nil
	}
	d.ReleasedAt = old.ReleasedAt
	*old = d
	return true, nil
}

func (f *fakeArchiveStore) markArchiveReleased(_ context.Context, day, at int64) (bool, error) {
	f.days[day].ReleasedAt = at
	return true, nil
}

func (f *fakeArchiveStore) markArchiveLost(_ context.Context, day, at int64, note string) (bool, error) {
	f.days[day].LostAt, f.days[day].Note = at, note
	return true, nil
}

func (f *fakeArchiveStore) archiveArrivals(context.Context, int64) ([48]int64, error) {
	return f.arrivals, nil
}

func (f *fakeArchiveStore) archiveGapRecord(context.Context, int64, int64) (archiveGaps, error) {
	return archiveGaps{NotRunning: []archiveSpan{{1, 2}}}, nil
}

type archiveRig struct {
	*reportArchive
	t     *testing.T
	store *fakeArchiveStore
	clock time.Time
	used  float64
}

// newArchiveRig starts at 04:00 UTC on the day after archiveTestDay, with 6
// days of retention and four reports on archiveTestDay.
func newArchiveRig(t *testing.T) *archiveRig {
	start := archiveTestDay * 86400
	report := func(at int64, band, sender string) archivedReport {
		return archivedReport{Time: start + at, Band: band, Mode: "FT8", SignalDB: -12, Sender: sender, SenderLocator: "", Receiver: "K1ABC/P", ReceiverLocator: "FN31PR"}
	}
	r := &archiveRig{t: t, used: 0.4, store: &fakeArchiveStore{days: map[int64]*archiveDay{}, reports: []archivedReport{
		report(0, "20m", "DL1ABC"), report(5, "40m", "DL1ABC"), report(5, "20m", "ÄÖ"), report(86399, "20m", "DL1ABC")}}}
	r.at(28)
	r.reportArchive = newReportArchive(r.store, t.TempDir(), "", "", 6)
	r.now = func() time.Time { return r.clock }
	r.pause = func(time.Duration) {}
	r.clockOK = func() bool { return true }
	r.diskUsed = func() (float64, error) { return r.used, nil }
	return r
}

// at sets the clock to hours after the start of archiveTestDay.
func (r *archiveRig) at(hours int) {
	r.clock = time.Unix(archiveTestDay*86400, 0).Add(time.Duration(hours) * time.Hour)
}

func (r *archiveRig) mustTick() {
	r.t.Helper()
	if err := r.tick(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *archiveRig) names() string {
	r.t.Helper()
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return strings.Join(out, " ")
}

// cutoff is what the raw prune may delete at the current clock, as hours after
// the start of archiveTestDay.
func (r *archiveRig) cutoff() int64 {
	r.t.Helper()
	c, err := r.pruneCutoff(context.Background(), r.clock.Unix()-6*86400)
	if err != nil {
		r.t.Fatal(err)
	}
	return (c - archiveTestDay*86400) / 3600
}

func (r *archiveRig) manifest(base string) archiveManifest {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.dir, base+".json"))
	if err != nil {
		r.t.Fatal(err)
	}
	var m archiveManifest
	if err := json.Unmarshal(b, &m); err != nil {
		r.t.Fatal(err)
	}
	return m
}

const archiveTestBase = "pskreporter-2026-12-23"

func archiveTestFiles(base string) string {
	return base + ".json " + base + ".parquet " + base + ".sha256"
}

func TestArchiveNormalDay(t *testing.T) {
	r := newArchiveRig(t)
	r.at(26) // 02:00 UTC: too early
	r.mustTick()
	if r.names() != "" || r.cutoff() >= 0 {
		t.Fatalf("files %q before the start hour", r.names())
	}
	r.at(28)
	r.mustTick()
	if got := r.names(); got != archiveTestFiles(archiveTestBase) {
		t.Fatalf("files = %q", got)
	}
	got, err := readArchiveFile(filepath.Join(r.dir, archiveTestBase+".parquet"), func() {})
	if err != nil {
		t.Fatal(err)
	}
	var want archiveContents
	want.add(r.store.reports)
	if got.sum != want.sum || !maps.Equal(got.bands, map[string]int64{"20m": 3, "40m": 1}) {
		t.Errorf("file = %+v, want %+v", got, want)
	}
	m := r.manifest(archiveTestBase)
	if m.Reports != 4 || m.Day != "2026-12-23" || m.File != archiveTestBase+".parquet" || len(m.Gaps.NotRunning) != 1 {
		t.Errorf("manifest = %+v", m)
	}
	if st := r.stats(); st.LastWrittenDay != "2026-12-23" || st.DaysNotHome != 1 || st.DaysToWrite != 0 || st.LastHomeDay != "" {
		t.Errorf("stats = %+v", st)
	}

	// Written, but the prune waits for the second count.
	r.at(6*24 + 5)
	if got := r.cutoff(); got != 0 {
		t.Errorf("cutoff before the release = %d h, want 0", got)
	}
	r.mustTick()
	if got := r.cutoff(); got != 5 {
		t.Errorf("cutoff after the release = %d h, want 5", got)
	}
	// The next day has no release yet.
	r.at(7*24 + 5)
	if got := r.cutoff(); got != 24 {
		t.Errorf("cutoff = %d h, want 24", got)
	}
}

func TestArchiveIncompleteFileKeepsTheRawReports(t *testing.T) {
	r := newArchiveRig(t)
	r.store.hide = 1
	r.at(6*24 + 20)
	if err := r.tick(context.Background()); err == nil || !strings.Contains(err.Error(), "20m: 2 reports in the file, 3 in the database") {
		t.Fatalf("tick = %v", err)
	}
	if strings.Contains(r.names(), "2026-12-23") || r.cutoff() != 0 {
		t.Fatalf("files %q, cutoff %d h", r.names(), r.cutoff())
	}
	r.store.hide = 0
	r.mustTick() // writes
	r.mustTick() // counts again
	if !strings.Contains(r.names(), archiveTestFiles(archiveTestBase)) || r.cutoff() != 20 {
		t.Errorf("files %q, cutoff %d h, want a file and 20", r.names(), r.cutoff())
	}
}

func TestArchiveLateReportsMakeARevision(t *testing.T) {
	r := newArchiveRig(t)
	r.mustTick()
	late := r.store.reports[0]
	late.Receiver = "W1AW"
	r.store.reports = append(r.store.reports, late)
	r.at(6*24 - 5)
	r.mustTick()
	if !strings.Contains(r.names(), archiveTestFiles(archiveTestBase+".r2")) || strings.Contains(r.names(), archiveTestBase+".json") {
		t.Errorf("files = %q", r.names())
	}
	if m := r.manifest(archiveTestBase + ".r2"); m.Revision != 2 || m.Reports != 5 {
		t.Errorf("manifest = %+v", m)
	}
	if r.store.days[archiveTestDay].ReleasedAt == 0 {
		t.Error("the day is not released")
	}
}

func TestArchiveFileMissingBeforeTheRelease(t *testing.T) {
	r := newArchiveRig(t)
	r.mustTick()
	for _, ext := range []string{".json", ".parquet", ".sha256"} {
		_ = os.Remove(filepath.Join(r.dir, archiveTestBase+ext))
	}
	r.at(6*24 - 5)
	r.mustTick()
	if !strings.Contains(r.names(), archiveTestFiles(archiveTestBase+".r2")) {
		t.Errorf("files = %q", r.names())
	}
}

func TestArchiveFullVolume(t *testing.T) {
	r := newArchiveRig(t)
	r.store.hide = 1 // no good file is possible
	r.at(6*24 + 5)
	r.used = 0.89
	_ = r.tick(context.Background())
	if got := r.cutoff(); got != 0 {
		t.Fatalf("cutoff at 89%% = %d h, want 0", got)
	}
	r.used = 0.90
	if got := r.cutoff(); got != 5 {
		t.Fatalf("cutoff at 90%% = %d h, want 5", got)
	}
	_ = r.tick(context.Background())
	if m := r.manifest(archiveTestBase); m.File != "" || !strings.Contains(m.Note, "nearly full") {
		t.Errorf("manifest = %+v", m)
	}
	if _, err := os.Stat(filepath.Join(r.dir, archiveTestBase+".sha256")); err != nil {
		t.Error("the home machine does not get the record of the lost day")
	}
	if st := r.stats(); st.DaysLost != 1 {
		t.Errorf("stats = %+v", st)
	}
}

func TestArchivePruneHoldsOnTrouble(t *testing.T) {
	r := newArchiveRig(t)
	r.at(6*24 + 5)
	if got := r.cutoff(); got > 0 {
		t.Errorf("cutoff before the first tick = %d h", got)
	}
	_ = r.store.trackArchiveDays(context.Background(), archiveTestDay, archiveTestDay)
	r.diskUsed = func() (float64, error) { return 0, errors.New("statfs failed") }
	if c, err := r.pruneCutoff(context.Background(), r.clock.Unix()); err == nil || c != archiveTestDay*86400 {
		t.Errorf("a broken disk probe gives %d (%v)", c, err)
	}
	r.store.fail = errors.New("no database")
	if c, err := r.pruneCutoff(context.Background(), r.clock.Unix()); err == nil || c != 0 {
		t.Errorf("a broken database gives %d (%v)", c, err)
	}
}

func TestArchiveKeepsFilesSixtyDays(t *testing.T) {
	r := newArchiveRig(t)
	r.mustTick()
	for _, n := range []string{"notes.txt", archiveTempPrefix + archiveTestBase + ".parquet"} {
		if err := os.WriteFile(filepath.Join(r.dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.at(60 * 24)
	if err := r.removeOldFiles(); err != nil {
		t.Fatal(err)
	}
	if got := r.names(); got != "notes.txt "+archiveTestFiles(archiveTestBase) {
		t.Errorf("files after 60 days = %q", got)
	}
	r.at(61 * 24)
	if err := r.removeOldFiles(); err != nil {
		t.Fatal(err)
	}
	if got := r.names(); got != "notes.txt" {
		t.Errorf("files after 61 days = %q", got)
	}
}

func TestArchiveNeverReplacesAFileWithLess(t *testing.T) {
	r := newArchiveRig(t)
	r.mustTick()
	r.store.reports = r.store.reports[3:] // a prune that did not wait
	r.at(6*24 - 5)
	r.mustTick()
	if m := r.manifest(archiveTestBase); m.Reports != 4 || strings.Contains(r.names(), ".r2") {
		t.Errorf("files %q, manifest %+v", r.names(), m)
	}
	// With the file gone too, the loss is recorded and nothing pretends to be complete.
	_ = os.Remove(filepath.Join(r.dir, archiveTestBase+".parquet"))
	if err := r.tick(context.Background()); err == nil || r.store.days[archiveTestDay].LostAt == 0 {
		t.Errorf("tick = %v, day = %+v", err, r.store.days[archiveTestDay])
	}
	if strings.Contains(r.names(), ".r2") {
		t.Errorf("files = %q", r.names())
	}
}

func TestArchiveNamesHoles(t *testing.T) {
	r := newArchiveRig(t)
	for i := range r.store.arrivals {
		r.store.arrivals[i] = 1000
	}
	r.store.arrivals[10] = 0
	r.mustTick()
	want := "00:30 to 05:00, 05:30 to 23:30."
	if m := r.manifest(archiveTestBase); !strings.HasSuffix(m.Note, want) {
		t.Errorf("note = %q, want the end %q", m.Note, want)
	}
	if st := r.stats(); st.DaysWithHoles != 1 {
		t.Errorf("stats = %+v", st)
	}
}

func TestArchiveDayGivenUpDuringTheWrite(t *testing.T) {
	r := newArchiveRig(t)
	r.at(6*24 + 5)
	r.used = 0.95
	_ = r.track(context.Background())
	r.store.onRead = func() {
		r.store.onRead = nil
		r.cutoff()
		r.store.reports = r.store.reports[2:]
	}
	if err := r.tick(context.Background()); err == nil {
		t.Error("the tick reports no problem")
	}
	if strings.Contains(r.names(), archiveTestBase) {
		t.Fatalf("a partial file is published: %q", r.names())
	}
	r.mustTick()
	if m := r.manifest(archiveTestBase); m.File != "" || m.Note == "" {
		t.Errorf("manifest = %+v", m)
	}
}

func TestArchiveDamagedFileIsWrittenAgain(t *testing.T) {
	for name, released := range map[string]bool{"before the release": false, "after the release": true} {
		t.Run(name, func(t *testing.T) {
			r := newArchiveRig(t)
			r.mustTick()
			r.at(6*24 - 5)
			if released {
				r.mustTick()
			}
			if err := os.Truncate(filepath.Join(r.dir, archiveTestBase+".parquet"), 10); err != nil {
				t.Fatal(err)
			}
			if c, err := r.pruneCutoff(context.Background(), (archiveTestDay+1)*86400); c != archiveTestDay*86400 || released && err == nil {
				t.Errorf("cutoff = %d (%v), want the raw reports kept", c, err)
			}
			r.mustTick()
			if !strings.Contains(r.names(), archiveTestFiles(archiveTestBase+".r2")) || r.testPublished(archiveTestBase+".r2") != nil {
				t.Errorf("files = %q", r.names())
			}
		})
	}
}

func TestArchiveWaitsForAPlausibleClock(t *testing.T) {
	r := newArchiveRig(t)
	r.clockOK = func() bool { return false }
	if err := r.lockedTick(context.Background()); err != nil || len(r.store.days) != 0 {
		t.Errorf("tick = %v, days = %v", err, r.store.days)
	}
	if c, err := r.pruneCutoff(context.Background(), 5); c != 0 || err == nil {
		t.Errorf("cutoff = %d (%v)", c, err)
	}
	pskrFeedLag.reset()
	defer pskrFeedLag.reset()
	now := time.Now().Unix()
	if archiveClockOK() {
		t.Error("a silent feed confirms the clock")
	}
	for range 100 {
		pskrFeedLag.observe(now-3*86400, now)
	}
	if archiveClockOK() {
		t.Error("a clock three days ahead passes")
	}
	pskrFeedLag.reset()
	for range 100 {
		pskrFeedLag.observe(now-60, now)
	}
	if !archiveClockOK() {
		t.Error("a normal feed does not confirm the clock")
	}
}

func TestSpansWithoutRun(t *testing.T) {
	stop := func(v int64) *int64 { return &v }
	runs := []archiveRun{{Started: 50, LastSeen: 80, Stopped: stop(90)}, {Started: 120, LastSeen: 150}, {Started: 160, LastSeen: 400}}
	for _, c := range []struct {
		runs     []archiveRun
		from, to int64
		want     string
	}{
		{runs, 100, 200, "[{100 120} {150 160}]"},
		{runs, 60, 130, "[{90 120}]"},
		{runs, 0, 100, "[{90 100}]"}, // before 50 nothing was recorded
		{runs[:1], 100, 200, "[{100 200}]"},
		{nil, 100, 200, "[]"},
	} {
		if got := fmt.Sprint(spansWithoutRun(c.runs, c.from, c.to)); got != c.want {
			t.Errorf("%d to %d = %s, want %s", c.from, c.to, got, c.want)
		}
	}
}

// TestReportArchiveAgainstPostgres runs the real queries, the gap record and
// the prune. It needs an empty scratch database:
// HORST_TEST_POSTGRES_DSN=postgres://... go test -run ReportArchiveAgainstPostgres
func TestReportArchiveAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("HORST_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set HORST_TEST_POSTGRES_DSN to a scratch database")
	}
	ctx := context.Background()
	s, err := newDxPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range []gapSource{gapPSKR, gapRBN} {
		s.expectGapSource(src)
	}
	now := time.Now().Unix()
	day := utcDayIndex(now) - 6
	msg := MQTTMessage{SC: "DL1ABC", RC: "K1ABC", SL: "JO31AA", RL: "FN31", MD: "FT8", RP: -5}
	for i := range int64(3000) {
		msg.T = day*86400 + i*28
		_ = s.observe(msg, []string{"20m", "40m"}[i%2], 1, 1, 1)
	}
	msg.SL = ""
	s.observeRawOnly(msg, "6m")
	s.observeRawSource(msg, "20m", "rbn")
	s.skipReport(now)
	s.Close() // flushes and records the stop

	if s.pool, err = pgxpool.New(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	defer s.pool.Close()
	for sql, want := range map[string]int64{
		`SELECT count(*) FROM dx_raw_spots`:                                                      3002,
		`SELECT sum(arrived)::bigint FROM ingest_quarters WHERE source = 'mqtt'`:                 3002,
		`SELECT sum(stored)::bigint FROM ingest_quarters WHERE source = 'mqtt'`:                  3001,
		`SELECT sum(skipped)::bigint FROM ingest_quarters`:                                       1,
		`SELECT sum(late_day)::bigint FROM ingest_quarters WHERE source = 'mqtt'`:                3001,
		`SELECT sum(stored)::bigint FROM ingest_quarters WHERE source = 'rbn'`:                   1,
		`SELECT count(*) FROM program_runs WHERE stopped_at IS NOT NULL`:                         1,
		`SELECT count(*) FROM ingest_quarters WHERE source = 'wspr'`:                             0,
		`SELECT count(*) FROM ingest_quarters WHERE delay_p50_s IS NOT NULL AND source = 'mqtt'`: 1,
	} {
		var got int64
		if err := s.pool.QueryRow(ctx, sql).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %d (%v), want %d", sql, got, err, want)
		}
	}

	a := newReportArchive(s, t.TempDir(), "", "", 5)
	a.pause = func(time.Duration) {}
	a.clockOK = func() bool { return true }
	a.now = func() time.Time { return time.Unix((day+6)*86400+5*3600, 0) }
	for range 2 { // write, then release
		if err := a.tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	days, err := s.archiveDays(ctx)
	if err != nil || len(days) != 6 {
		t.Fatalf("days = %+v (%v)", days, err)
	}
	if d := days[0]; d.Reports != 3001 || d.Bands["6m"] != 1 || d.Bands["20m"] != 1500 || d.ReleasedAt == 0 {
		t.Errorf("first day = %+v", d)
	}
	if d := days[5]; d.WrittenAt == 0 || d.ReleasedAt != 0 || d.Reports != 0 {
		t.Errorf("empty last day = %+v", d)
	}
	cutoff, err := a.pruneCutoff(ctx, (day+1)*86400+100)
	if err != nil || cutoff != (day+1)*86400+100 {
		t.Fatalf("cutoff = %d (%v)", cutoff, err)
	}
	if n, err := s.pruneRawSpotsOlderThan(cutoff); err != nil || n != 3002 {
		t.Errorf("pruned %d rows (%v)", n, err)
	}
	if ok, err := s.markArchiveLost(ctx, days[5].Day, 1, "x"); !ok || err != nil {
		t.Errorf("a day could not be marked as lost (%v)", err)
	}
	if ok, err := s.markArchiveWritten(ctx, days[5]); ok || err != nil {
		t.Errorf("a lost day became written (%v)", err)
	}
	g, err := s.archiveGapRecord(ctx, utcDayIndex(now)*86400, now)
	if err != nil || len(g.Runs) != 1 || len(g.Quarters) == 0 || g.Runs[0].Version == "" {
		t.Errorf("gap record = %+v (%v)", g, err)
	}
}

// csvArchiveStore serves the hours of one exported day from
// <dir>/YYYY-MM-DDTHHZ.csv.gz (columns of dx_raw_spots).
type csvArchiveStore struct {
	fakeArchiveStore
	dir  string
	hour int64
}

func (c *csvArchiveStore) archiveCount(ctx context.Context, from, to int64) (map[string]int64, error) {
	if from/3600 != c.hour {
		c.hour, c.reports = from/3600, c.reports[:0]
		f, err := os.Open(filepath.Join(c.dir, time.Unix(from, 0).UTC().Format("2006-01-02T15Z")+".csv.gz"))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		z, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		r := csv.NewReader(z)
		r.ReuseRecord = true
		header, err := r.Read()
		if err != nil {
			return nil, err
		}
		col := map[string]int{}
		for i, h := range header {
			col[h] = i
		}
		texts := map[string]string{}
		for {
			rec, err := r.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			if rec[col["source_type"]] != "mqtt" {
				continue
			}
			text := func(name string) string {
				v := rec[col[name]]
				if texts[v] == "" {
					texts[strings.Clone(v)] = strings.Clone(v)
				}
				return texts[v]
			}
			t, _ := strconv.ParseInt(rec[col["spot_time"]], 10, 64)
			db, _ := strconv.Atoi(rec[col["signal_report_db"]])
			c.reports = append(c.reports, archivedReport{Time: t, Band: text("band"), Mode: text("mode"), SignalDB: int32(db),
				Sender: text("sender_callsign"), SenderLocator: text("sender_locator"), Receiver: text("receiver_callsign"), ReceiverLocator: text("receiver_locator")})
		}
	}
	return c.fakeArchiveStore.archiveCount(ctx, from, to)
}

// TestReportArchiveRealDay writes the file of an exported day and logs its
// size, time and memory. The export holds callsigns and stays outside the repo:
// HORST_ARCHIVE_CSV=<dir> HORST_ARCHIVE_OUT=<dir> go test -run ReportArchiveRealDay -v
func TestReportArchiveRealDay(t *testing.T) {
	dir, out := os.Getenv("HORST_ARCHIVE_CSV"), os.Getenv("HORST_ARCHIVE_OUT")
	if dir == "" || out == "" {
		t.Skip("set HORST_ARCHIVE_CSV and HORST_ARCHIVE_OUT")
	}
	store := &csvArchiveStore{dir: dir}
	store.days = map[int64]*archiveDay{archiveTestDay: {Day: archiveTestDay}}
	a := newReportArchive(store, out, "", "", 6)
	var blocks int
	var encode time.Duration
	var peak uint64
	a.pause = func(time.Duration) {
		blocks++
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		peak = max(peak, m.HeapInuse)
	}
	began := time.Now()
	if err := a.writeDay(context.Background(), *store.days[archiveTestDay]); err != nil {
		t.Fatal(err)
	}
	encode = time.Since(began)
	d := store.days[archiveTestDay]
	t.Logf("%d reports, %d bytes, %.2f bytes per report, %s with the CSV reading, %d MB heap at most", d.Reports, d.Bytes,
		float64(d.Bytes)/float64(d.Reports), encode.Round(time.Second), peak>>20)
}
