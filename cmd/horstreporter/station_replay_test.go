package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"testing"
)

// The replays read a saved export of the database from a directory outside the
// repository, named by HORST_STATION_REPLAY:
//
//	raw/<UTC hour>.csv.gz                dx_raw_spots, ordered by time
//	baseline/region-<day>.csv.gz         dx_region_baseline_daily
//	baseline/almanac_ingest_slots.csv.gz the table of that name
//
// It holds reports of real stations. The tests print counts and shares only.

func stationReplayDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("HORST_STATION_REPLAY")
	if dir == "" {
		t.Skip("HORST_STATION_REPLAY is not set")
	}
	return dir
}

// replayCSV calls row for each line after the header. The fields are only valid
// during the call.
func replayCSV(t *testing.T, path string, row func(f [][]byte)) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	var fields [][]byte
	for line := 0; sc.Scan(); line++ {
		if line == 0 {
			continue
		}
		fields = fields[:0]
		for rest, more := sc.Bytes(), true; more; {
			var f []byte
			f, rest, more = bytes.Cut(rest, []byte{','})
			if bytes.Equal(f, []byte(`""`)) {
				f = nil
			}
			fields = append(fields, f)
		}
		row(fields)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("%s: %v", filepath.Base(path), err)
	}
}

func replayInt(t *testing.T, f []byte) int64 {
	n, err := strconv.ParseInt(string(f), 10, 64)
	if err != nil {
		t.Fatal("not a number in the export")
	}
	return n
}

// replaySpots streams the raw reports in time order. The strings are shared
// between the messages, as a window of millions of them stays in memory.
func replaySpots(t *testing.T, dir string, spot func(MQTTMessage)) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dir, "raw", "*.csv.gz"))
	if len(files) == 0 {
		t.Fatal("no raw files")
	}
	sort.Strings(files)
	shared := map[string]string{}
	text := func(b []byte) string {
		s, ok := shared[string(b)]
		if !ok {
			s = string(b)
			shared[s] = s
		}
		return s
	}
	for _, f := range files {
		if len(shared) > 1_000_000 {
			shared = map[string]string{}
		}
		replayCSV(t, f, func(r [][]byte) {
			spot(MQTTMessage{
				T: replayInt(t, r[0]), B: text(r[1]), SC: text(r[2]), RC: text(r[3]), SL: text(r[4]), RL: text(r[5]),
				MD: text(r[6]), RP: int(replayInt(t, r[7])), Source: text(r[9]),
			})
		})
	}
}

// replayWorld reads the PSKReporter totals of almanac_ingest_slots.
func replayWorld(t *testing.T, dir string) map[fromHereDaySlot]int64 {
	t.Helper()
	world := map[fromHereDaySlot]int64{}
	replayCSV(t, filepath.Join(dir, "baseline", "almanac_ingest_slots.csv.gz"), func(r [][]byte) {
		if string(r[2]) == almanacSeasonLayerPSKR {
			world[fromHereDaySlot{Day: replayInt(t, r[0]), Slot: int(replayInt(t, r[1]))}] = replayInt(t, r[3])
		}
	})
	return world
}

// TestStationReplay is the test of the band word on saved days. For each block,
// band and half hour of the day it compares two days: does the change of a
// number agree with the change for stations that are not part of it? A random
// half of the stations heard on both days is the reference, all other stations
// give the new number (reports per station) and the present one (all reports).
// The case is clear when the reference changed by at least 20%.
func TestStationReplay(t *testing.T) {
	dir := stationReplayDir(t)
	const minStations, minReference = 10, 5
	type cell struct{ block, band, slot int }
	type halfHour struct {
		day   int64
		sent  map[uint64]int // reports per station
		world int
	}
	cells := map[cell][]halfHour{}
	complete, seen := 0, 0

	c, h := newStationCounter(), stationTestHub()
	flush := func(now int64) {
		c.pass(h, now)
		h.dropFrontLocked(len(h.history))
	}
	collect := func(start int64) {
		seen++
		minutes, ok := c.minuteReports(start)
		if !ok || stationCoveredMinutes(start, minutes[:]) < stationWindowMinutes {
			return
		}
		complete++
		world := sumInts(minutes[:])
		for block, stations := range c.blocks {
			perBand := map[int]map[uint64]int{}
			for k, s := range stations {
				n := 0
				for m := start / 60; m < start/60+stationWindowMinutes && k.kind%2 == stationTx; m++ {
					n += int(s.n[m%stationRingMinutes])
				}
				if n == 0 {
					continue
				}
				band := int(k.kind / 2)
				if perBand[band] == nil {
					perBand[band] = map[uint64]int{}
				}
				perBand[band][k.hash] = n
			}
			for band, sent := range perBand {
				if len(sent) >= minStations {
					k := cell{block, band, utcSlotOfDay(start)}
					cells[k] = append(cells[k], halfHour{day: utcDayIndex(start), sent: sent, world: world})
				}
			}
		}
	}
	setLiveHistory(t, 0, 0, 0)
	open := int64(-1) // the half hour being filled
	replaySpots(t, dir, func(m MQTTMessage) {
		if hh := m.T / 1800; hh != open {
			if open >= 0 {
				flush((open + 1) * 1800)
				collect(open * 1800)
			}
			open = hh
		} else if len(h.history) >= 100_000 {
			flush(m.T)
		}
		h.history = append(h.history, m)
	})
	flush((open + 1) * 1800)
	collect(open * 1800)

	// A feed that ran low on one day is not a change of the band.
	worlds := map[int][]float64{}
	for k, days := range cells {
		for _, d := range days {
			worlds[k.slot] = append(worlds[k.slot], float64(d.world))
		}
	}
	keys := make([]cell, 0, len(cells))
	for k := range cells {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.block != b.block {
			return a.block < b.block
		}
		if a.band != b.band {
			return a.band < b.band
		}
		return a.slot < b.slot
	})

	groups := []struct{ from, to int }{{10, 20}, {20, 30}, {30, 50}, {50, 80}, {80, math.MaxInt}}
	type tally struct{ clear, agree, contrary int }
	results := make([]struct {
		pairs    int
		now, new tally
	}, len(groups))
	clearChange := math.Log(1.2)
	judge := func(s *tally, number, reference float64) {
		s.clear++
		switch {
		case number*reference > 0:
			s.agree++
		case math.Abs(number) >= clearChange:
			s.contrary++
		}
	}
	rng := rand.New(rand.NewSource(1))
	for _, k := range keys {
		low := noShowFeedMinShare * medianOf(worlds[k.slot])
		days := slices.DeleteFunc(cells[k], func(d halfHour) bool { return float64(d.world) < low })
		for i := range days {
			for j := i + 1; j < len(days); j++ {
				a, b := days[i].sent, days[j].sent
				type both struct {
					id   uint64
					a, b int
				}
				var common []both
				for id, n := range a {
					if m := b[id]; m > 0 {
						common = append(common, both{id, n, m})
					}
				}
				if len(common) < 2*minReference {
					continue
				}
				// The hashes differ from run to run. Stations with equal counts
				// are interchangeable, so this order makes the result repeatable.
				slices.SortFunc(common, func(x, y both) int {
					if x.a != y.a {
						return x.a - y.a
					}
					return x.b - y.b
				})
				rng.Shuffle(len(common), func(x, y int) { common[x], common[y] = common[y], common[x] })
				reference := map[uint64]bool{}
				var changes []float64
				for _, s := range common[:len(common)/2] {
					reference[s.id] = true
					changes = append(changes, math.Log(float64(s.b)/float64(s.a)))
				}
				sums := func(day map[uint64]int) (s stationSums) {
					for id, n := range day {
						if reference[id] {
							continue
						}
						s.Stations++
						s.Reports += n
						if n == 1 {
							s.Once++
						}
					}
					return s
				}
				sa, sb := sums(a), sums(b)
				va, okA := sa.perStation()
				vb, okB := sb.perStation()
				others := min(sa.Stations, sb.Stations)
				g := slices.IndexFunc(groups, func(g struct{ from, to int }) bool { return others >= g.from && others < g.to })
				if g < 0 || !okA || !okB {
					continue
				}
				r := &results[g]
				r.pairs++
				if ref := medianOf(changes); math.Abs(ref) >= clearChange {
					judge(&r.new, math.Log(vb/va), ref)
					judge(&r.now, math.Log(float64(sb.Reports)/float64(sa.Reports)), ref)
				}
			}
		}
	}

	share := func(n, of int) float64 { return 100 * float64(n) / float64(max(1, of)) }
	t.Logf("%d of %d half hours are complete", complete, seen)
	var all struct{ now, new tally }
	add := func(sum *tally, v tally) {
		sum.clear, sum.agree, sum.contrary = sum.clear+v.clear, sum.agree+v.agree, sum.contrary+v.contrary
	}
	for i, g := range groups {
		r := results[i]
		t.Logf("%d stations and more: %d pairs, %d clear; per station agrees %.0f%%, contrary %.0f%%; all reports agree %.0f%%, contrary %.0f%%",
			g.from, r.pairs, r.new.clear, share(r.new.agree, r.new.clear), share(r.new.contrary, r.new.clear), share(r.now.agree, r.now.clear), share(r.now.contrary, r.now.clear))
		if g.from >= stationEnough {
			add(&all.new, r.new)
			add(&all.now, r.now)
		}
	}
	t.Logf("20 stations and more together: %d clear; per station agrees %.1f%%, all reports agree %.1f%%", all.new.clear, share(all.new.agree, all.new.clear), share(all.now.agree, all.now.clear))
	if all.new.clear == 0 || all.new.agree <= all.now.agree || 3*all.new.agree < 2*all.new.clear {
		t.Error("the reports per station do not agree more often than all reports, and in two of three clear cases")
	}
}
