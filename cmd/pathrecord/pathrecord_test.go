package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const noon = int64(1_798_290_000 / 86400 * 96) // midnight UTC as a slot; +48 is noon

func TestSkipEdge(t *testing.T) {
	var ref, all, zone, few distances
	for i := range ref {
		ref[i] = 100 + 40*(i%7) // stations live at uneven distances
		all[i] = ref[i] / 2
		if i >= 18 { // nothing below 900 km
			zone[i] = ref[i] / 2
		}
		few[i] = 5
	}
	cases := []struct {
		name string
		d    distances
		want int
		ok   bool
	}{
		{"all distances heard", all, 0, true},
		{"nothing below 900 km", zone, 900, true},
		{"too few pairs", few, 0, false},
	}
	for _, c := range cases {
		km, ok := skipEdge(c.d, ref)
		if ok != c.ok || math.Abs(float64(km-c.want)) > skipBinKm {
			t.Errorf("%s: got %d km %v, want about %d km %v", c.name, km, ok, c.want, c.ok)
		}
	}
	if _, ok := skipEdge(all, distances{}); ok {
		t.Error("an edge without a noon reference")
	}
}

func TestSkipCounterCountsAPairOnce(t *testing.T) {
	c := newSkipCounter()
	r := report{slot: noon, band: "40m", sender: 1, receiver: 2, km: 420, lat: 50, lon: 5}
	c.add(r)
	c.add(r)
	r.receiver = 3
	c.add(r)
	r.slot++
	c.add(r)
	r.lat = 10 // no known place
	c.add(r)
	if got := c.counts[skipKey{0, "40m", noon}][8]; got != 2 {
		t.Errorf("first quarter hour: %d pairs, want 2", got)
	}
	if got := c.counts[skipKey{0, "40m", noon + 1}][8]; got != 1 || len(c.counts) != 2 {
		t.Errorf("second quarter hour: %d pairs in %d counts, want 1 in 2", got, len(c.counts))
	}
}

// cloud adds the reports of n senders and n receivers around one midpoint.
func cloud(c *openingCounter, band string, slot int64, n int, km float64, lon float64) {
	for i := range n * n {
		c.add(report{slot: slot, band: band, sender: uint64(i % n), receiver: uint64(i / n), senderSquare: fmt.Sprint(i % n), km: km, lat: 42, lon: lon})
	}
}

func TestOpenings(t *testing.T) {
	cases := []struct {
		name string
		add  func(*openingCounter)
		want int
	}{
		{"one hop, many stations", func(c *openingCounter) { cloud(c, "6m", noon, 12, 1500, 5); cloud(c, "6m", noon+1, 12, 1500, 5) }, 1},
		{"one quarter hour only", func(c *openingCounter) { cloud(c, "6m", noon, 12, 1500, 5) }, 0},
		{"local reports only", func(c *openingCounter) { cloud(c, "6m", noon, 12, 400, 5); cloud(c, "6m", noon+1, 12, 400, 5) }, 0},
		{"too few stations", func(c *openingCounter) { cloud(c, "6m", noon, 9, 1500, 5); cloud(c, "6m", noon+1, 9, 1500, 5) }, 0},
		{"10m at the distances of the F2 layer", func(c *openingCounter) { cloud(c, "10m", noon, 12, 2100, 5); cloud(c, "10m", noon+1, 12, 2100, 5) }, 0},
		{"a cloud that moves is one opening", func(c *openingCounter) { cloud(c, "6m", noon, 12, 1500, 5); cloud(c, "6m", noon+2, 12, 1500, -5) }, 1},
		{"a gap of half an hour makes two", func(c *openingCounter) {
			for _, s := range []int64{0, 1, 4, 5} {
				cloud(c, "6m", noon+s, 12, 1500, 5)
			}
		}, 2},
		{"across the date line", func(c *openingCounter) { cloud(c, "6m", noon, 12, 1500, 175); cloud(c, "6m", noon+1, 12, 1500, -175) }, 1},
	}
	for _, tc := range cases {
		c := newOpeningCounter()
		tc.add(c)
		if rows := c.rows(); len(rows) != tc.want {
			t.Errorf("%s: %d openings, want %d: %v", tc.name, len(rows), tc.want, rows)
		}
	}
}

func TestOpeningNeedsBothHalvesOfTheReceivers(t *testing.T) {
	proven := slices.Index(openingHeader, "proven")
	c := newOpeningCounter()
	cloud(c, "6m", noon, 12, 1500, 5)
	cloud(c, "6m", noon+1, 12, 1500, 5)
	if rows := c.rows(); rows[0][proven] != "true" {
		t.Errorf("both halves hear it: %v", rows)
	}
	c = newOpeningCounter()
	for s := range int64(2) {
		for i := range 144 { // receivers with even numbers only
			c.add(report{slot: noon + s, band: "6m", sender: uint64(i % 12), receiver: uint64(i / 12 * 2), senderSquare: fmt.Sprint(i % 12), km: 1500, lat: 42, lon: 5})
		}
	}
	if rows := c.rows(); len(rows) != 1 || rows[0][proven] != "false" {
		t.Errorf("one half hears it: %v", rows)
	}
}

func TestReadReports(t *testing.T) {
	const head = "spot_time,band,sender_callsign,receiver_callsign,sender_locator,receiver_locator,source_type\n"
	var got []report
	err := readReports(strings.NewReader(head+
		"1798290000,40m,S1,R1,JO32,JN58td,mqtt\n"+
		"1798290000,40m,S1,R1,JO32,JN58td,rbn\n"+
		"1798290000,20m,S1,R1,JO32,JN58td,mqtt\n"+
		"1798290000,40m,S1,R1,,JN58td,mqtt\n"), func(r report) { got = append(got, r) })
	if err != nil || len(got) != 1 {
		t.Fatalf("got %d reports, %v; want 1", len(got), err)
	}
	if r := got[0]; r.km < 540 || r.km > 600 || r.lat < 50 || r.lat > 51 || r.lon < 9 || r.lon > 10 || r.senderSquare != "JO32" {
		t.Errorf("JO32 to JN58td: %+v", r)
	}
	if err := readReports(strings.NewReader("spot_time,band\n"), func(report) {}); err == nil {
		t.Error("no error for a file without the columns of the stations")
	}
}

func TestOutputHasNoCallsigns(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.csv")
	b := strings.Builder{}
	b.WriteString("spot_time,band,sender_callsign,receiver_callsign,sender_locator,receiver_locator\n")
	for s := range 2 {
		for i := range 144 {
			fmt.Fprintf(&b, "%d,6m,TX%dX,RX%dX,JN%02d,KN%02d\n", (noon+int64(s))*slotSec, i%12, i/12, i%12, i/12)
		}
	}
	if err := os.WriteFile(in, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(dir, []string{in}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"openings.csv", "skip-edge.csv"} {
		out, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "TX") || strings.Contains(string(out), "RX") {
			t.Errorf("%s holds a callsign:\n%s", f, out)
		}
		if f == "openings.csv" && strings.Count(string(out), "\n") < 2 {
			t.Errorf("no opening in %s:\n%s", f, out)
		}
	}
}
