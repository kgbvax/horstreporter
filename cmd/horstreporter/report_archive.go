package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// report_archive.go writes each finished UTC day of PSKReporter reports into
// one file (-report-archive-dir), and lets the raw reports of a day go only
// after its file holds the same number of reports for each band as the
// database. scripts/archive-export.sh gives the files to the home machine.
// Format, setup and operation: docs/runbooks/report-archive.md.
//
// Life of a day (one row in report_archive_days):
//
//	tracked   the day is over, its raw reports are kept
//	written   a good file exists
//	released  shortly before the raw reports reach their normal age, they were
//	          counted again: the file is still complete, the prune can run
//	lost      the volume was nearly full, so the prune ran without a release
//
// Files never change after they are published. When late reports make a file
// incomplete, a new revision with its own name replaces it.

const (
	archiveTickInterval = 15 * time.Minute
	archiveFirstDelay   = 5 * time.Minute
	// archiveStartHourUTC is when the file of the day before is due: after the
	// nightly fold of the permanent tables, in the quietest hours of the feed,
	// and hours after the last usual late report.
	archiveStartHourUTC = 3
	// archiveReleaseLead is how long before the normal age the second count
	// runs. It takes about ten minutes a day.
	archiveReleaseLead = 6 * time.Hour
	// archiveKeepDays is how long the server keeps a file.
	archiveKeepDays = 60
	// archiveDiskFull is the used fraction of the data volume from which raw
	// reports are deleted at the normal age without a good file.
	archiveDiskFull   = 0.90
	archiveTempPrefix = ".tmp-"
	// archiveHoleMin is how many arrivals of a half hour make a file without
	// any report of it suspicious.
	archiveHoleMin = 100
)

const reportArchiveSchemaStmt = `CREATE TABLE IF NOT EXISTS report_archive_days (
	day_index BIGINT PRIMARY KEY,
	revision INTEGER NOT NULL DEFAULT 0,
	reports BIGINT NOT NULL DEFAULT 0,
	bands JSONB,
	bytes BIGINT NOT NULL DEFAULT 0,
	written_at BIGINT,
	released_at BIGINT,
	lost_at BIGINT,
	note TEXT NOT NULL DEFAULT ''
);`

// archiveDay is one row of report_archive_days; a zero time means "not yet".
type archiveDay struct {
	Day                           int64
	Revision                      int
	Reports                       int64
	Bands                         map[string]int64
	Bytes                         int64
	WrittenAt, ReleasedAt, LostAt int64
	Note                          string
}

type archiveStore interface {
	archiveDays(ctx context.Context) ([]archiveDay, error) // by day
	// archiveFirstDay is the first day >= from with raw reports.
	archiveFirstDay(ctx context.Context, from int64) (day int64, ok bool, err error)
	trackArchiveDays(ctx context.Context, from, to int64) error
	archiveCount(ctx context.Context, from, to int64) (map[string]int64, error)
	archiveReports(ctx context.Context, from, to int64, rows []archivedReport) ([]archivedReport, error)
	// The three marks report false when the day is lost already: the row then
	// stays as it is.
	markArchiveWritten(ctx context.Context, d archiveDay) (bool, error)
	markArchiveReleased(ctx context.Context, day, at int64) (bool, error)
	// archiveArrivals is what the live ingest counted on arrival, for each half
	// hour of the day (another unit than reports: only "none" compares).
	archiveArrivals(ctx context.Context, day int64) ([48]int64, error)
	markArchiveLost(ctx context.Context, day, at int64, note string) (bool, error)
	archiveGapRecord(ctx context.Context, from, to int64) (archiveGaps, error)
}

type reportArchive struct {
	store         archiveStore
	dir           string
	retentionDays int
	diskUsed      func() (float64, error)
	arrivedFile   string
	now           func() time.Time
	pause         func(worked time.Duration)
	clockOK       func() bool

	// gate keeps "the day is not lost, publish it" and "give the day up, delete
	// its raw reports" apart.
	gate sync.Mutex

	mu   sync.Mutex
	days []archiveDay // last state, for /api/stats
}

// reportArchiver is nil without -report-archive-dir.
var reportArchiver *reportArchive

func newReportArchive(store archiveStore, dir, diskPath, arrivedFile string, retentionDays int) *reportArchive {
	if diskPath == "" {
		diskPath = dir
	}
	return &reportArchive{store: store, dir: dir, arrivedFile: arrivedFile, retentionDays: retentionDays, now: time.Now,
		diskUsed: func() (float64, error) { return almanacDiskUsedFraction(diskPath) },
		clockOK:  archiveClockOK,
		// Works half of the time at most, so that the live app keeps the
		// database and the disk for itself.
		pause: func(worked time.Duration) { time.Sleep(min(worked, 30*time.Second)) }}
}

func (a *reportArchive) run() {
	_, _ = a.refresh(context.Background()) // for /api/stats, the tick reports errors
	time.Sleep(archiveFirstDelay)
	for {
		if err := a.lockedTick(context.Background()); err != nil {
			logError("Report archive: %v", err)
		}
		time.Sleep(archiveTickInterval)
	}
}

// archiveClockOK compares the clock with the timestamps of the arriving
// reports. A clock that runs ahead would end days early and age raw reports, so
// the archive and its prune do nothing until the two agree. A silent feed also
// stops them, which costs nothing: then no new raw reports arrive either.
func archiveClockOK() bool {
	lag, measured := pskrFeedLag.estimate(time.Now().Unix())
	return measured && lag < (feedLagBuckets-1)*feedLagBucketSec
}

// lockedTick keeps a second server on the same directory out.
func (a *reportArchive) lockedTick(ctx context.Context) error {
	f, err := os.OpenFile(filepath.Join(a.dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close() // also unlocks
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("another process works in %s: %w", a.dir, err)
	}
	if !a.clockOK() {
		return nil
	}
	return a.tick(ctx)
}

func archiveDayName(day int64) string {
	return time.Unix(day*86400, 0).UTC().Format(time.DateOnly)
}

// archiveBaseName is the file name of a day without its extension.
func archiveBaseName(day int64, revision int) string {
	name := "pskreporter-" + archiveDayName(day)
	if revision > 1 {
		name += fmt.Sprintf(".r%d", revision)
	}
	return name
}

var archiveNameRe = regexp.MustCompile(`^pskreporter-(\d{4}-\d{2}-\d{2})(\.r\d+)?\.(parquet|json|sha256)$`)

// tick does all work that is due. One day that fails does not stop the others.
func (a *reportArchive) tick(ctx context.Context) error {
	if err := a.track(ctx); err != nil {
		return err
	}
	days, err := a.refresh(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range days {
		var err error
		switch {
		case d.LostAt > 0:
			err = a.describeLostDay(ctx, d)
		case d.WrittenAt == 0:
			err = a.writeDay(ctx, d)
		case d.ReleasedAt > 0 && !a.fileMissing(d):
		case d.ReleasedAt > 0 || a.releaseDue(d.Day):
			err = a.release(ctx, d)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", archiveDayName(d.Day), err))
		} else if d.WrittenAt > 0 {
			a.removeRevisionsBefore(d.Day, d.Revision) // a crash can leave them behind
		}
	}
	errs = append(errs, a.removeOldFiles())
	if _, err := a.refresh(ctx); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (a *reportArchive) refresh(ctx context.Context) ([]archiveDay, error) {
	days, err := a.store.archiveDays(ctx)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.days = days
	a.mu.Unlock()
	return days, nil
}

// track adds a row for each day that ended. The first time, it starts at the
// first day that the raw table still holds.
func (a *reportArchive) track(ctx context.Context) error {
	last := utcDayIndex(a.now().Add(-archiveStartHourUTC*time.Hour).Unix()) - 1
	days, err := a.store.archiveDays(ctx)
	if err != nil {
		return err
	}
	var from int64
	if len(days) > 0 {
		from = days[len(days)-1].Day + 1
	} else {
		// Older rows are not a day but reporters with a wrong clock.
		first, ok, err := a.store.archiveFirstDay(ctx, last-int64(a.retentionDays))
		if err != nil || !ok {
			return err
		}
		from = first
	}
	if from > last {
		return nil
	}
	return a.store.trackArchiveDays(ctx, from, last)
}

// writeDay writes and tests the next revision of a day and publishes it.
func (a *reportArchive) writeDay(ctx context.Context, d archiveDay) error {
	started := a.now()
	next := archiveDay{Day: d.Day, Revision: d.Revision + 1}
	// A crash between the last file and the database row leaves a published
	// name behind, and a published name never gets other contents.
	for a.published(archiveBaseName(d.Day, next.Revision)) {
		next.Revision++
	}
	base := archiveBaseName(d.Day, next.Revision)
	tmp := filepath.Join(a.dir, archiveTempPrefix+base+".parquet")
	defer os.Remove(tmp) // gone already after a success

	database, err := a.fillFile(ctx, d.Day, tmp, &next)
	if err != nil {
		return err
	}
	if diff := sameBandCounts(next.Bands, database); diff != "" {
		return fmt.Errorf("the file is not complete and is written again: %s", diff)
	}
	sum, size, err := fileSHA256(tmp)
	if err != nil {
		return err
	}
	next.Bytes, next.WrittenAt = size, a.now().Unix()

	a.gate.Lock()
	defer a.gate.Unlock()
	if lost, err := a.isLost(ctx, d.Day); err != nil {
		return err
	} else if lost {
		return errors.New("the raw reports were given up while the file was written, the file is not used")
	}
	if err := os.Rename(tmp, filepath.Join(a.dir, base+".parquet")); err != nil {
		return err
	}
	if err := a.publish(ctx, next, base, sum); err != nil {
		return err
	}
	if ok, err := a.store.markArchiveWritten(ctx, next); err != nil || !ok {
		return errors.Join(err, errors.New("the day could not be marked as written"))
	}
	if next.Note != "" {
		logError("Report archive: %s: %s", base, next.Note)
	}
	a.removeRevisionsBefore(d.Day, next.Revision)
	logInfo("Report archive: %s holds %d reports in %d bytes (%s)", base, next.Reports, next.Bytes, a.now().Sub(started).Round(time.Second))
	return nil
}

// fillFile copies one day into the file at path, reads the file back and
// returns the counts of the database. The counts of the file go into d.
func (a *reportArchive) fillFile(ctx context.Context, day int64, path string, d *archiveDay) (map[string]int64, error) {
	w, err := newArchiveFileWriter(path)
	if err != nil {
		return nil, err
	}
	closed := false
	defer func() {
		if !closed {
			_ = w.f.Close()
		}
	}()
	database := make(map[string]int64)
	var rows []archivedReport
	var halfHours [48]int64
	for from := day * 86400; from < (day+1)*86400; from += archiveBlockSec {
		began := time.Now()
		// The count is a query of its own and comes first: a report that
		// arrives in between makes the counts differ, and the day is repeated.
		counts, err := a.store.archiveCount(ctx, from, from+archiveBlockSec)
		if err != nil {
			return nil, err
		}
		for band, n := range counts {
			database[band] += n
		}
		if rows, err = a.store.archiveReports(ctx, from, from+archiveBlockSec, rows[:0]); err != nil {
			return nil, err
		}
		halfHours[(from%86400)/1800] += int64(len(rows))
		if err := w.writeBlock(rows); err != nil {
			return nil, err
		}
		a.pause(time.Since(began))
	}
	closed = true
	if err := w.close(); err != nil {
		return nil, err
	}
	began := time.Now()
	got, err := readArchiveFile(path, func() {
		a.pause(time.Since(began))
		began = time.Now()
	})
	if err != nil {
		return nil, fmt.Errorf("the new file cannot be read: %w", err)
	}
	if got.sum != w.written.sum || got.rows != w.written.rows {
		return nil, errors.New("the new file does not hold what was written")
	}
	d.Bands, d.Reports = got.bands, got.rows
	arrivals, err := a.store.archiveArrivals(ctx, day)
	if err != nil {
		return nil, err
	}
	d.Note = holesNote(halfHours, arrivals)
	return database, nil
}

// holesNote names the half hours in which reports arrived but none is in the
// file: they were never stored, or deleted before the archive ran. The file
// then equals the database and still is not the whole day.
func holesNote(stored, arrivals [48]int64) string {
	var spans []string
	for i := 0; i < 48; i++ {
		first := i
		for i < 48 && stored[i] == 0 && arrivals[i] >= archiveHoleMin {
			i++
		}
		if i > first {
			spans = append(spans, fmt.Sprintf("%02d:%02d to %02d:%02d", first/2, first%2*30, i/2, i%2*30))
		}
	}
	if spans == nil {
		return ""
	}
	return "Reports arrived in these times (UTC), but the database held none when the file was written: " + strings.Join(spans, ", ") + "."
}

func (a *reportArchive) isLost(ctx context.Context, day int64) (bool, error) {
	days, err := a.store.archiveDays(ctx)
	for _, d := range days {
		if d.Day == day {
			return d.LostAt > 0, err
		}
	}
	return false, err
}

// release counts the raw reports again, shortly before the prune wants them.
func (a *reportArchive) release(ctx context.Context, d archiveDay) error {
	database := make(map[string]int64)
	for from := d.Day * 86400; from < (d.Day+1)*86400; from += archiveBlockSec {
		began := time.Now()
		counts, err := a.store.archiveCount(ctx, from, from+archiveBlockSec)
		if err != nil {
			return err
		}
		for band, n := range counts {
			database[band] += n
		}
		a.pause(time.Since(began))
	}
	diff := sameBandCounts(d.Bands, database)
	fewer := false
	for band, n := range d.Bands {
		fewer = fewer || database[band] < n
	}
	broken := a.testPublished(archiveBaseName(d.Day, d.Revision))
	switch {
	case fewer && broken != nil:
		note := fmt.Sprintf("The file on the server is damaged or missing, and raw reports of the day are already deleted. The home machine can have the file. (%v)", broken)
		_, err := a.store.markArchiveLost(ctx, d.Day, a.now().Unix(), note)
		return errors.Join(errors.New(note), err)
	case fewer:
		// Something deleted raw reports without waiting for this archive. The
		// file is the better copy: never replace it with what is left.
		logError("Report archive: %s: the database lost reports after the file was written (%s), the file stays", archiveDayName(d.Day), diff)
	case diff != "" || broken != nil:
		logInfo("Report archive: %s is written again (%s%v)", archiveDayName(d.Day), diff, broken)
		if err := a.writeDay(ctx, d); err != nil {
			return err
		}
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	_, err := a.store.markArchiveReleased(ctx, d.Day, a.now().Unix())
	return err
}

func (a *reportArchive) releaseDue(day int64) bool {
	age := a.now().Sub(time.Unix(day*86400, 0))
	return age >= max(time.Duration(a.retentionDays)*24*time.Hour-archiveReleaseLead, 48*time.Hour)
}

// pruneCutoff limits the cutoff of the raw prune to the days that are
// released. On a nearly full volume it gives the days up instead and records
// the loss.
func (a *reportArchive) pruneCutoff(ctx context.Context, cutoff int64) (int64, error) {
	if !a.clockOK() {
		return 0, errors.New("the clock and the feed do not agree, or the feed is silent")
	}
	a.gate.Lock()
	defer a.gate.Unlock()
	days, err := a.store.archiveDays(ctx)
	if err != nil {
		return 0, err
	}
	if len(days) == 0 {
		return 0, nil // the first tick did not run yet
	}
	for _, d := range days {
		start := d.Day * 86400
		if start >= cutoff {
			return cutoff, nil
		}
		if d.LostAt > 0 || d.ReleasedAt > 0 && !a.fileMissing(d) {
			continue
		}
		used, err := a.diskUsed()
		if err != nil {
			return start, fmt.Errorf("disk probe: %w", err)
		}
		if used < archiveDiskFull {
			if d.ReleasedAt > 0 {
				return start, fmt.Errorf("the file of %s is gone, the next run writes it again", archiveDayName(d.Day))
			}
			return start, nil
		}
		note := "The data volume was nearly full. The raw reports were deleted before a complete file existed."
		if d.WrittenAt > 0 {
			note = "The data volume was nearly full. The raw reports were deleted before the last count, so late reports can be missing in the file."
		}
		ok, err := a.store.markArchiveLost(ctx, d.Day, a.now().Unix(), note)
		if err != nil {
			return start, err
		}
		if ok {
			logError("Report archive: %s: %s (%.0f%% used)", archiveDayName(d.Day), note, used*100)
		}
	}
	return min(cutoff, (days[len(days)-1].Day+1)*86400), nil
}

// archiveGaps is the part of the gap record that goes with a day.
type archiveGaps struct {
	Quarters []archiveGapQuarter `json:"quarters"`
	Runs     []archiveRun        `json:"runs"`
	// NotRunning lists the times of the day without a running program. It
	// starts with the first run that the record knows.
	NotRunning []archiveSpan `json:"not_running"`
}

type archiveGapQuarter struct {
	Start   int64  `json:"start_unix"`
	Source  string `json:"source"`
	Run     int64  `json:"run_unix"`
	Arrived int64  `json:"arrived"`
	Skipped int64  `json:"skipped"`
	Stored  int64  `json:"stored"`
	Lost    int64  `json:"lost"`
	Waiting int64  `json:"unknown"` // neither stored nor lost: waiting when the program ended
	LateDay int64  `json:"late_day"`
	Delay   *int32 `json:"delay_p50_s"`
}

type archiveRun struct {
	Started  int64  `json:"started_unix"`
	LastSeen int64  `json:"last_seen_unix"`
	Stopped  *int64 `json:"stopped_unix"` // null: still running, or it ended without a clean stop
	Version  string `json:"version"`
}

type archiveSpan struct {
	From int64 `json:"from_unix"`
	To   int64 `json:"to_unix"`
}

// spansWithoutRun returns the times in [from, to) that no run covers. runs are
// sorted by start and include the last one before from. Time before the first
// run ever recorded is unknown and not a gap.
func spansWithoutRun(runs []archiveRun, from, to int64) []archiveSpan {
	out := []archiveSpan{}
	if len(runs) == 0 {
		return out
	}
	covered := max(from, runs[0].Started)
	for _, r := range runs {
		if r.Started > covered && covered < to {
			out = append(out, archiveSpan{covered, min(r.Started, to)})
		}
		end := r.LastSeen
		if r.Stopped != nil {
			end = *r.Stopped
		}
		covered = max(covered, end)
	}
	if covered < to {
		out = append(out, archiveSpan{covered, to})
	}
	return out
}

type archiveManifest struct {
	Day       string           `json:"day"`
	Source    string           `json:"source"`
	File      string           `json:"file"` // "" = there is no file for this day
	Revision  int              `json:"revision"`
	Reports   int64            `json:"reports"`
	Bands     map[string]int64 `json:"reports_by_band"`
	WrittenAt int64            `json:"written_unix"`
	Note      string           `json:"note"`
	Gaps      archiveGaps      `json:"gap_record"`
}

// publish writes the description of a day and then the checksum file. The
// checksum file comes last: a day without it is not offered to the home
// machine. sum is the checksum of the Parquet file, "" when there is none.
func (a *reportArchive) publish(ctx context.Context, d archiveDay, base, sum string) error {
	gaps, err := a.store.archiveGapRecord(ctx, d.Day*86400, (d.Day+1)*86400)
	if err != nil {
		return err
	}
	m := archiveManifest{Day: archiveDayName(d.Day), Source: "PSKReporter, modes FT8 and FT4", Revision: d.Revision,
		Reports: d.Reports, Bands: d.Bands, WrittenAt: d.WrittenAt, Note: d.Note, Gaps: gaps}
	if sum != "" {
		m.File = base + ".parquet"
	}
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	jsonPath := filepath.Join(a.dir, base+".json")
	if err := writeFileAtomic(jsonPath, append(b, '\n')); err != nil {
		return err
	}
	jsonSum, _, err := fileSHA256(jsonPath)
	if err != nil {
		return err
	}
	list := fmt.Sprintf("%s  %s.json\n", jsonSum, base)
	if sum != "" {
		list += fmt.Sprintf("%s  %s.parquet\n", sum, base)
	}
	return writeFileAtomic(filepath.Join(a.dir, base+".sha256"), []byte(list))
}

// fileMissing looks for the file of a released day whose raw reports can still
// be there. Older days are not tested: their raw reports are gone.
func (a *reportArchive) fileMissing(d archiveDay) bool {
	if a.retentionDays <= 0 || d.Day < utcDayIndex(a.now().Unix())-int64(a.retentionDays)-10 || d.Day < a.oldestKeptDay() {
		return false
	}
	base := archiveBaseName(d.Day, d.Revision)
	st, err := os.Stat(filepath.Join(a.dir, base+".parquet"))
	return err != nil || st.Size() != d.Bytes || !a.published(base)
}

// testPublished compares the files of a day with their checksums.
func (a *reportArchive) testPublished(base string) error {
	list, err := os.ReadFile(filepath.Join(a.dir, base+".sha256"))
	if err != nil {
		return err
	}
	for _, name := range []string{base + ".json", base + ".parquet"} {
		sum, _, err := fileSHA256(filepath.Join(a.dir, name))
		if err != nil {
			return err
		}
		if !strings.Contains(string(list), sum+"  "+name+"\n") {
			return fmt.Errorf("%s does not fit its checksum", name)
		}
	}
	return nil
}

func (a *reportArchive) published(base string) bool {
	_, err := os.Stat(filepath.Join(a.dir, base+".sha256"))
	return err == nil
}

// describeLostDay publishes the gap record of a day that has no file.
func (a *reportArchive) describeLostDay(ctx context.Context, d archiveDay) error {
	base := archiveBaseName(d.Day, 1)
	if d.WrittenAt > 0 || a.published(base) || d.Day < a.oldestKeptDay() {
		return nil
	}
	return a.publish(ctx, d, base, "")
}

func (a *reportArchive) oldestKeptDay() int64 {
	return utcDayIndex(a.now().Unix()) - archiveKeepDays
}

// removeOldFiles deletes the archive's own files after archiveKeepDays, and
// what an interrupted run left behind.
func (a *reportArchive) removeOldFiles() error {
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return err
	}
	oldest := archiveDayName(a.oldestKeptDay())
	var errs []error
	for _, e := range entries {
		m := archiveNameRe.FindStringSubmatch(strings.TrimPrefix(e.Name(), archiveTempPrefix))
		if m != nil && (m[1] < oldest || strings.HasPrefix(e.Name(), archiveTempPrefix)) {
			errs = append(errs, os.Remove(filepath.Join(a.dir, e.Name())))
		}
	}
	return errors.Join(errs...)
}

// removeRevisionsBefore deletes the files that a newer revision replaced. The
// checksum file goes first, so the day is no longer offered.
func (a *reportArchive) removeRevisionsBefore(day int64, revision int) {
	for r := 1; r < revision; r++ {
		for _, ext := range []string{".sha256", ".json", ".parquet"} {
			if err := os.Remove(filepath.Join(a.dir, archiveBaseName(day, r)+ext)); err != nil && !os.IsNotExist(err) {
				logError("Report archive: %v", err)
			}
		}
	}
}

// reportArchiveStats is report_archive in /api/stats. /api/stats is public, so
// it holds dates and counts of days only.
type reportArchiveStats struct {
	LastWrittenDay string `json:"last_written_day"` // "" = none yet
	LastHomeDay    string `json:"last_home_day"`    // last day that arrived at home, "" = none yet
	DaysNotHome    int    `json:"days_not_home"`    // written, still on the server, not at home
	DaysToWrite    int    `json:"days_to_write"`    // over, without a good file
	DaysLost       int    `json:"days_lost"`        // raw reports deleted before the last count
	DaysWithHoles  int    `json:"days_with_holes"`  // file written, but reports of some half hours were not in the database
}

func (a *reportArchive) stats() *reportArchiveStats {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	days := a.days
	a.mu.Unlock()
	arrived := readArrivedDays(a.arrivedFile)
	oldest := a.oldestKeptDay()
	st := &reportArchiveStats{}
	for base := range arrived {
		if m := archiveNameRe.FindStringSubmatch(base + ".json"); m != nil {
			st.LastHomeDay = max(st.LastHomeDay, m[1])
		}
	}
	for _, d := range days {
		if d.LostAt > 0 {
			st.DaysLost++
		}
		switch {
		case d.WrittenAt > 0:
			st.LastWrittenDay = archiveDayName(d.Day)
			if d.Note != "" && d.LostAt == 0 {
				st.DaysWithHoles++
			}
			if d.Day >= oldest && !arrived[archiveBaseName(d.Day, d.Revision)] {
				st.DaysNotHome++
			}
		case d.LostAt == 0:
			st.DaysToWrite++
		}
	}
	return st
}

// readArrivedDays reads the list that scripts/archive-export.sh appends to:
// "<base name> <checksum> <unix time>" for each day that arrived at home.
func readArrivedDays(path string) map[string]bool {
	out := map[string]bool{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if fields := strings.Fields(sc.Text()); len(fields) == 3 {
			out[fields[0]] = true
		}
	}
	return out
}
