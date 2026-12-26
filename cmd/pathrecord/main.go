// Command pathrecord reads files with PSKReporter reports and writes two small
// records without callsigns: the near edge of the skip zone and the sporadic E
// openings on 6m and 10m. It runs offline and uses no database.
// Method, tests and limits: docs/reference/path-record.md.
package main

import (
	"bufio"
	"compress/gzip"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"horstreporter/internal/maidenhead"
)

const slotSec = 900

// report is one report, reduced to what the two records need.
type report struct {
	slot             int64
	band             string
	sender, receiver uint64 // hashes
	senderSquare     string
	km               float64
	lat, lon         float64 // middle of the path
}

func main() {
	out := flag.String("out", ".", "directory for skip-edge.csv and openings.csv")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: pathrecord [-out DIR] FILE.csv[.gz]...")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*out, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "pathrecord:", err)
		os.Exit(1)
	}
}

func run(out string, files []string) error {
	skip, open := newSkipCounter(), newOpeningCounter()
	for _, f := range files {
		if err := readFile(f, func(r report) { skip.add(r); open.add(r) }); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
	}
	return errors.Join(
		writeCSV(filepath.Join(out, "skip-edge.csv"), skipHeader, skip.rows()),
		writeCSV(filepath.Join(out, "openings.csv"), openingHeader, open.rows()))
}

func writeCSV(path string, header []string, rows [][]string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	return errors.Join(w.Write(header), w.WriteAll(rows), f.Close())
}

func readFile(path string, each func(report)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var in io.Reader = bufio.NewReaderSize(f, 1<<20)
	if strings.HasSuffix(path, ".gz") {
		if in, err = gzip.NewReader(in); err != nil {
			return err
		}
	}
	return readReports(in, each)
}

// readReports finds the columns by name. Without source_type, all rows count as
// PSKReporter reports.
func readReports(in io.Reader, each func(report)) error {
	c := csv.NewReader(in)
	c.ReuseRecord = true
	header, err := c.Read()
	if err != nil {
		return err
	}
	col := map[string]int{}
	for i, name := range header {
		col[name] = i
	}
	for _, name := range []string{"spot_time", "band", "sender_callsign", "receiver_callsign", "sender_locator", "receiver_locator"} {
		if _, ok := col[name]; !ok {
			return fmt.Errorf("column %s is missing", name)
		}
	}
	source, hasSource := col["source_type"]
	for {
		row, err := c.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		band := row[col["band"]]
		if _, ok := skipBands[band]; !ok && openingMaxMedianKm[band] == 0 {
			continue
		}
		from, to := row[col["sender_locator"]], row[col["receiver_locator"]]
		if hasSource && row[source] != "mqtt" || !maidenhead.IsLocator(from) || !maidenhead.IsLocator(to) {
			continue
		}
		t, err := strconv.ParseInt(row[col["spot_time"]], 10, 64)
		if err != nil {
			return err
		}
		km, lat, lon := path(from, to)
		each(report{
			slot: t / slotSec, band: strings.Clone(band),
			sender:       hash(row[col["sender_callsign"]]),
			receiver:     hash(row[col["receiver_callsign"]]),
			senderSquare: strings.ToUpper(from[:4]), km: km, lat: lat, lon: lon,
		})
	}
}

// hash is the same on each run, so the two halves of the receivers are too.
func hash(callsign string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(callsign))
	return h.Sum64()
}

// path returns the great-circle distance and the middle of the path.
func path(from, to string) (km, lat, lon float64) {
	const rad = math.Pi / 180
	vec := func(locator string) (x, y, z float64) {
		la, lo := maidenhead.ToLatLng(locator)
		return math.Cos(la*rad) * math.Cos(lo*rad), math.Cos(la*rad) * math.Sin(lo*rad), math.Sin(la * rad)
	}
	x1, y1, z1 := vec(from)
	x2, y2, z2 := vec(to)
	km = 6371 * math.Acos(max(-1, min(1, x1*x2+y1*y2+z1*z2)))
	x, y, z := x1+x2, y1+y2, z1+z2
	return km, math.Atan2(z, math.Hypot(x, y)) / rad, math.Atan2(y, x) / rad
}
