package main

import (
	"compress/gzip"
	"encoding/csv"
	"errors"
	"fmt"
	"go/format"
	"io"
	"iter"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"horstreporter/internal/maidenhead"
	"horstreporter/internal/region"
)

// The replay of the chase_check figure (chase_figure.go) on saved days.
//
// HORST_CHASE_REPLAY names a directory outside the repository with
//
//	raw/<day>T<hour>Z.csv.gz        the raw reports of one UTC hour, by time
//	baseline/region-<day>.csv.gz    dx_region_baseline_daily of one UTC day
//	baseline/almanac_ingest_slots.csv.gz
//
// These files hold callsigns and locators. The test prints counts and shares
// only. Without HORST_CHASE_REPLAY_FIT it grades every saved day that is not
// a day of the fit, and fails when JO32 misses a success criterion. With a list
// of days in HORST_CHASE_REPLAY_FIT it fits both sets on these days and prints
// them in the form of chase_figure_coef.go. A day with a missing hourly file
// stops both, unless HORST_CHASE_REPLAY_PARTIAL is set: then the output names
// the files. A file with only a header is a known gap of the server and counts
// as present.

const (
	chaseReplayHome = "JO32"
	// The most cases drawn for one area and time.
	chaseReplayMaxFar, chaseReplayMaxNear, chaseReplayMaxWeak = 600, 250, 200
	chaseReplaySeed                                           = 1
	// chaseReplayMinReports is how many reports in the predicted half hour make
	// a station active and well heard.
	chaseReplayMinReports = 5
	// chaseReplayMaxGapSec: a longer silence of the whole feed is a hole in the
	// saved data, and a time that touches it gives no cases.
	chaseReplayMaxGapSec = 300
	chaseReplayMinGroup  = 300
	chaseReplayRidge     = 3.0
	// chaseReplayAreaRidge pulls the own values of an area toward the shared
	// ones. It matters where an area has few cases, for example of a region
	// that it hardly ever hears. Between 10 and 300 the result is the same.
	chaseReplayAreaRidge = 100.0
)

// chaseReplayAreas are the 12 areas of the first fit. KG33, GG66 and MK82 have
// few receivers.
var chaseReplayAreas = []string{"JO32", "IO91", "JM19", "KP20", "FN31", "CM87", "PM95", "QF22", "RF80", "KG33", "GG66", "MK82"}

// chaseReplayMinutes are the times of an hour. The usual count of the half
// hour rests on one slot, the other two on two slots each.
var chaseReplayMinutes = []int64{15, 30, 45}

type chaseCaseKind uint8

const (
	chaseCaseFar  chaseCaseKind = iota // the cases of the success criteria
	chaseCaseNear                      // 3000 km and closer
	chaseCaseWeak                      // far, with 1 to 4 reports
)

// chaseReplayCase is one active station seen from one area at one time. It
// holds no call and no locator.
type chaseReplayCase struct {
	in     chaseFigureInput
	area   uint8
	kind   chaseCaseKind
	minute uint8
	truth  bool // a station in the area reported it in the next 30 minutes
}

// --- Reading ----------------------------------------------------------------

// chaseReadCSV calls row with the named columns of every row of a gzip CSV file
// with a header. The strings of a row live until the next one.
func chaseReadCSV(path string, cols []string, row func(v []string) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	r := csv.NewReader(z)
	r.ReuseRecord = true
	head, err := r.Read()
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	at := make([]int, len(cols))
	for i, c := range cols {
		if at[i] = slices.Index(head, c); at[i] < 0 {
			return fmt.Errorf("%s: no column %s", filepath.Base(path), c)
		}
	}
	v := make([]string, len(cols))
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		for i, c := range at {
			v[i] = rec[c]
		}
		if err := row(v); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
	}
}

// chaseRawStream reads the PSKReporter reports of the saved hours in order.
type chaseRawStream struct {
	next func() (MQTTMessage, error, bool)
	stop func()
	head *MQTTMessage // read but not yet wanted
	buf  []MQTTMessage
}

func chaseRawPath(dir string, hour int64) string {
	return filepath.Join(dir, "raw", time.Unix(hour, 0).UTC().Format("2006-01-02T15Z")+".csv.gz")
}

// missingChaseHours names the hours of the given days without a raw file.
func missingChaseHours(dir string, days []int64) ([]string, error) {
	var out []string
	for _, d := range days {
		for h := int64(0); h < 24; h++ {
			path := chaseRawPath(dir, d*86400+h*3600)
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				out = append(out, strings.TrimSuffix(filepath.Base(path), ".csv.gz"))
			} else if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// newChaseRawStream opens the files of the given hours. A missing hour is a
// hole that the gap check finds, and missingChaseHours names it.
func newChaseRawStream(dir string, hours []int64) *chaseRawStream {
	texts := map[string]string{}
	text := func(s string) string {
		if t, ok := texts[s]; ok {
			return t
		}
		s = strings.Clone(s)
		texts[s] = s
		return s
	}
	last := int64(0)
	seq := func(yield func(MQTTMessage, error) bool) {
		for _, h := range hours {
			err := chaseReadCSV(chaseRawPath(dir, h), []string{"spot_time", "band", "sender_callsign", "receiver_callsign", "sender_locator", "receiver_locator", "mode", "signal_report_db", "source_type"}, func(v []string) error {
				if v[8] != "mqtt" {
					return nil
				}
				at, err := strconv.ParseInt(v[0], 10, 64)
				if err != nil {
					return errors.New("unreadable time")
				}
				if at < last {
					return errors.New("the rows are not in the order of time")
				}
				last = at
				snr, err := strconv.Atoi(v[7])
				if err != nil {
					return errors.New("unreadable signal report")
				}
				if !yield(MQTTMessage{T: at, B: text(v[1]), SC: text(v[2]), RC: text(v[3]), SL: text(v[4]), RL: text(v[5]), MD: text(v[6]), RP: snr, Source: "mqtt"}, nil) {
					return io.EOF
				}
				return nil
			})
			if errors.Is(err, io.EOF) {
				return
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				yield(MQTTMessage{}, err)
				return
			}
		}
	}
	next, stop := iter.Pull2(iter.Seq2[MQTTMessage, error](seq))
	return &chaseRawStream{next: next, stop: stop}
}

// span returns the reports with from <= T <= to. from must not fall between
// calls.
func (s *chaseRawStream) span(from, to int64) ([]MQTTMessage, error) {
	drop := sort.Search(len(s.buf), func(i int) bool { return s.buf[i].T >= from })
	s.buf = slices.Delete(s.buf, 0, drop)
	for {
		if s.head == nil {
			m, err, ok := s.next()
			if err != nil {
				return nil, err
			}
			if !ok {
				return s.buf, nil
			}
			s.head = &m
		}
		if s.head.T > to {
			return s.buf, nil
		}
		if s.head.T >= from {
			s.buf = append(s.buf, *s.head)
		}
		s.head = nil
	}
}

// chaseSpanHasGap reports whether the feed is silent for too long inside
// [from, to].
func chaseSpanHasGap(msgs []MQTTMessage, from, to int64) bool {
	prev := from
	for i := range msgs {
		if msgs[i].T-prev > chaseReplayMaxGapSec {
			return true
		}
		prev = msgs[i].T
	}
	return to-prev > chaseReplayMaxGapSec
}

// chaseReplayUsual holds the saved daily counts around every area: per UTC
// day, area and ring of squares the count per band, region and slot.
type chaseReplayUsual struct {
	covered map[fromHereDaySlot]bool
	days    map[int64][]chaseRingCounts // one entry per area
}

type chaseRingCounts [liveAreaMaxRadius + 1][clusterBandSlots][11][almanacSeasonSlotsPerDay]int32

func loadChaseReplayUsual(dir string, areas []string, dayFrom, dayTo int64) (*chaseReplayUsual, error) {
	u := &chaseReplayUsual{covered: map[fromHereDaySlot]bool{}, days: map[int64][]chaseRingCounts{}}
	err := chaseReadCSV(filepath.Join(dir, "baseline", "almanac_ingest_slots.csv.gz"), []string{"day_index", "slot_of_day", "layer", "spot_total"}, func(v []string) error {
		day, err1 := strconv.ParseInt(v[0], 10, 64)
		slot, err2 := strconv.Atoi(v[1])
		n, err3 := strconv.ParseInt(v[3], 10, 64)
		if err := errors.Join(err1, err2, err3); err != nil {
			return errors.New("unreadable number")
		}
		if v[2] == almanacSeasonLayerPSKR && n > 0 {
			u.covered[fromHereDaySlot{Day: day, Slot: slot}] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Which areas a square belongs to, and in which ring.
	type member struct{ area, ring int }
	squares := map[[2]int][]member{}
	for i, a := range areas {
		cx, cy, ok := maidenhead.SquareXY(a)
		if !ok {
			return nil, fmt.Errorf("area %d is no square", i)
		}
		for _, sq := range maidenhead.SquaresWithinRings(a, liveAreaMaxRadius) {
			x, y, _ := maidenhead.SquareXY(sq)
			squares[[2]int{x, y}] = append(squares[[2]int{x, y}], member{i, max(absInt(x-cx), absInt(y-cy))})
		}
	}
	regions := allRegionStrings()
	for day := dayFrom; day <= dayTo; day++ {
		path := filepath.Join(dir, "baseline", "region-"+time.Unix(day*86400, 0).UTC().Format(time.DateOnly)+".csv.gz")
		counts := make([]chaseRingCounts, len(areas))
		err := chaseReadCSV(path, []string{"target_grid4", "band", "slot_of_day", "region", "spot_count"}, func(v []string) error {
			x, y, ok := maidenhead.SquareXYFold(v[0])
			in := squares[[2]int{x, y}]
			b, r := inScopeBandIndex(v[1]), slices.Index(regions, v[3])
			if !ok || len(in) == 0 || b < 0 || r < 0 {
				return nil
			}
			slot, err1 := strconv.Atoi(v[2])
			n, err2 := strconv.Atoi(v[4])
			if err1 != nil || err2 != nil || slot < 0 || slot >= almanacSeasonSlotsPerDay {
				return errors.New("unreadable number")
			}
			for _, m := range in {
				counts[m.area][m.ring][b][r][slot] += int32(n)
			}
			return nil
		})
		if errors.Is(err, os.ErrNotExist) {
			continue // the day counts as not covered
		}
		if err != nil {
			return nil, err
		}
		u.days[day] = counts
	}
	return u, nil
}

// daySums is what FromHereDaySums answers for the area on the given UTC day.
func (u *chaseReplayUsual) daySums(area, radius int, today int64) fromHereDaySums {
	out := fromHereDaySums{covered: map[int]int{}}
	var sum [clusterBandSlots][11][almanacSeasonSlotsPerDay]int64
	for day := today - fromHereNormalDays; day < today; day++ {
		counts, ok := u.days[day]
		if !ok {
			continue
		}
		for slot := 0; slot < almanacSeasonSlotsPerDay; slot++ {
			if !u.covered[fromHereDaySlot{Day: day, Slot: slot}] {
				continue
			}
			out.covered[slot]++
			for ring := 0; ring <= radius; ring++ {
				for b := range sum {
					for r := range sum[b] {
						sum[b][r][slot] += int64(counts[area][ring][b][r][slot])
					}
				}
			}
		}
	}
	for b := range sum {
		for r, reg := range allRegionStrings() {
			for slot, n := range sum[b][r] {
				if n > 0 {
					out.sums = append(out.sums, fromHereSlotSum{Band: inScopeBandNames[b], Region: reg, Slot: slot, Sum: n})
				}
			}
		}
	}
	return out
}

// --- Cases --------------------------------------------------------------------

type chaseReplayStats struct {
	times, gaps int
	perDay      []chaseReplayDay
	noUsual     int // areas and times without usual values
	late        int // areas and times that the server's own rule refuses
}

// chaseReplayDay counts the times of one UTC day.
type chaseReplayDay struct {
	day         int64
	times, gaps int
}

func (s chaseReplayStats) String() string {
	out := fmt.Sprintf("%d times, %d left out for missing reports, %d areas and times without usual values, %d refused as late", s.times, s.gaps, s.noUsual, s.late)
	for _, d := range s.perDay {
		out += fmt.Sprintf("\n  %s: %d times, %d left out", time.Unix(d.day*86400, 0).UTC().Format(time.DateOnly), d.times, d.gaps)
	}
	return out
}

// chaseReplayCases replays the given UTC days for every area.
func chaseReplayCases(dir string, areas []string, days []int64) ([]chaseReplayCase, chaseReplayStats, error) {
	var stats chaseReplayStats
	if len(days) == 0 {
		return nil, stats, errors.New("no days to replay")
	}
	days = slices.Clone(days)
	slices.Sort(days)
	usual, err := loadChaseReplayUsual(dir, areas, days[0]-fromHereNormalDays, days[len(days)-1]-1)
	if err != nil {
		return nil, stats, err
	}
	hourSet := map[int64]bool{}
	for _, d := range days {
		for h := int64(-1); h <= 24; h++ {
			hourSet[d*86400+h*3600] = true
		}
	}
	hours := make([]int64, 0, len(hourSet))
	for h := range hourSet {
		hours = append(hours, h)
	}
	slices.Sort(hours)
	stream := newChaseRawStream(dir, hours)
	defer stream.stop()

	const half = chaseFigureMinutes * 60
	var cases []chaseReplayCase
	for _, d := range days {
		stats.perDay = append(stats.perDay, chaseReplayDay{day: d})
		today := &stats.perDay[len(stats.perDay)-1]
		sums := make([][liveAreaMaxRadius + 1]*fromHereDaySums, len(areas)) // of this day
		for hour := int64(0); hour < 24; hour++ {
			for _, minute := range chaseReplayMinutes {
				now := d*86400 + hour*3600 + minute*60
				msgs, err := stream.span(now-half, now+half)
				if err != nil {
					return nil, stats, err
				}
				if chaseSpanHasGap(msgs, now-half, now+half) {
					stats.gaps++
					today.gaps++
					continue
				}
				stats.times++
				today.times++
				split := sort.Search(len(msgs), func(i int) bool { return msgs[i].T > now })
				active := chaseActiveStations(msgs[split:], now)
				perArea := make([][]chaseReplayCase, len(areas))
				refused := make([]bool, len(areas))
				noUsual := make([]bool, len(areas))
				var wg sync.WaitGroup
				slots := make(chan struct{}, runtime.GOMAXPROCS(0))
				for i := range areas {
					wg.Add(1)
					go func() {
						defer wg.Done()
						slots <- struct{}{}
						defer func() { <-slots }()
						home, _ := resolveLiveAreaFrom(areas[i], true, now, msgs[:split])
						if sums[i][home.Radius] == nil {
							s := usual.daySums(i, home.Radius, d)
							sums[i][home.Radius] = &s
						}
						u := chaseUsualAt(*sums[i][home.Radius], now)
						noUsual[i] = u == nil
						perArea[i], refused[i] = chaseAreaCases(uint8(i), home, u, now, msgs[:split], msgs[split:], active)
						for j := range perArea[i] {
							perArea[i][j].minute = uint8(minute)
						}
					}()
				}
				wg.Wait()
				for i := range areas {
					cases = append(cases, perArea[i]...)
					if refused[i] {
						stats.late++
					}
					if noUsual[i] {
						stats.noUsual++
					}
				}
			}
		}
	}
	return cases, stats, nil
}

type chaseActiveKey struct{ band, call string }

type chaseActive struct {
	chaseActiveKey
	reports int
	locator string
}

// chaseActiveStations lists the stations that somebody reported on a fitted
// band in the half hour after now, in a random order that is the same in
// every run.
func chaseActiveStations(after []MQTTMessage, now int64) []chaseActive {
	found := map[chaseActiveKey]*chaseActive{}
	for i := range after {
		m := &after[i]
		if _, fitted := chaseCoefUsual.band[m.B]; !fitted || m.SC == "" || !maidenhead.IsLocator(strings.ToUpper(m.SL)) {
			continue
		}
		k := chaseActiveKey{m.B, m.SC}
		a := found[k]
		if a == nil {
			a = &chaseActive{chaseActiveKey: k}
			found[k] = a
		}
		a.reports++
		a.locator = m.SL
	}
	out := make([]chaseActive, 0, len(found))
	for _, a := range found {
		out = append(out, *a)
	}
	slices.SortFunc(out, func(a, b chaseActive) int {
		return strings.Compare(a.call+" "+a.band, b.call+" "+b.band)
	})
	rand.New(rand.NewSource(chaseReplaySeed+now)).Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// chaseReplayHist thins the reports out for one area. The figure needs only
// those with an end in the home area (TestChaseFigureNeedsOnlyHomeReports). The
// first one of each minute and the newest one stay too, because the late-feed
// rule reads them.
func chaseReplayHist(before []MQTTMessage, home *liveArea) []MQTTMessage {
	var hist []MQTTMessage
	minute := int64(-1)
	for i := range before {
		m := &before[i]
		first := m.T/60 != minute
		minute = m.T / 60
		if first || i == len(before)-1 || home.contains(m.SL) || home.contains(m.RL) {
			hist = append(hist, *m)
		}
	}
	return hist
}

// chaseAreaCases draws the cases of one area at one time and runs the server's
// calculation on the reports up to now.
func chaseAreaCases(area uint8, home *liveArea, usual *chaseUsual, now int64, before, after []MQTTMessage, active []chaseActive) (cases []chaseReplayCase, late bool) {
	heard := map[chaseActiveKey]bool{}
	for i := range after {
		if m := &after[i]; home.contains(m.RL) {
			heard[chaseActiveKey{m.B, m.SC}] = true
		}
	}
	lat, lon := maidenhead.ToLatLng(home.Centre)
	var spots []chaseSpot
	left := [3]int{chaseReplayMaxFar, chaseReplayMaxNear, chaseReplayMaxWeak}
	for _, a := range active {
		p := chasePlace{locator: strings.ToUpper(a.locator), from: "request"}
		p.lat, p.lon = maidenhead.ToLatLng(p.locator)
		km := haversineKm(lat, lon, p.lat, p.lon)
		kind := chaseCaseFar
		switch {
		case km <= chaseFigureMinKm && a.reports < chaseReplayMinReports:
			continue
		case km <= chaseFigureMinKm:
			kind = chaseCaseNear
		case a.reports < chaseReplayMinReports:
			kind = chaseCaseWeak
		}
		if left[kind] == 0 {
			continue
		}
		left[kind]--
		spots = append(spots, chaseSpot{call: a.call, band: a.band, place: p, distKm: km})
		cases = append(cases, chaseReplayCase{area: area, kind: kind, truth: heard[a.chaseActiveKey]})
	}
	w := chaseWindow{from: now - chaseFigureMinutes*60, end: now}
	readings, late := chaseEvaluate(chaseInput{
		chaseScope: chaseScope{home: home, now: now, shown: w, fig: w},
		hist:       chaseReplayHist(before, home), usual: usual, cwFloor: chaseDefaultCWFloorDb, ssbFloor: dxSSBViableMinDb,
	}, spots)
	if late {
		return nil, true
	}
	for i := range cases {
		cases[i].in = readings[i].in
	}
	return cases, false
}

// --- Grading --------------------------------------------------------------------

// chaseStated is the figure as the answer shows it, in percent.
type chaseStated func(area uint8, in chaseFigureInput) int

func chaseShipped(area uint8, in chaseFigureInput) int {
	return chaseConfidenceOf(chaseChance(chaseReplayAreas[area], in), chaseStrength{}).FT8
}

// chaseFrom states the figures of one pair for each area.
func chaseFrom(pairs []chaseCoefPair) chaseStated {
	return func(area uint8, in chaseFigureInput) int {
		return chaseConfidenceOf(pairs[area].chance(in), chaseStrength{}).FT8
	}
}

// withoutUsual states the figure of the second set for the same case.
func (f chaseStated) withoutUsual() chaseStated {
	return func(area uint8, in chaseFigureInput) int {
		in.usual, in.hasUsual = 0, false
		return f(area, in)
	}
}

var chaseGroupEnds = [5]int{10, 30, 50, 70, 101}

type chaseGroup struct{ n, stated, heard int }

func (g chaseGroup) statedPct() float64 { return float64(g.stated) / float64(max(1, g.n)) }
func (g chaseGroup) realPct() float64   { return 100 * float64(g.heard) / float64(max(1, g.n)) }
func (g chaseGroup) miss() float64      { return g.realPct() - g.statedPct() }

type chaseGrade struct {
	n      int
	brier  float64
	groups [5]chaseGroup
	from30 chaseGroup
}

func gradeChase(cases []chaseReplayCase, stated chaseStated, want func(*chaseReplayCase) bool) chaseGrade {
	var g chaseGrade
	for i := range cases {
		c := &cases[i]
		if !want(c) {
			continue
		}
		s, y := stated(c.area, c.in), 0
		if c.truth {
			y = 1
		}
		g.n++
		g.brier += math.Pow(float64(s)/100-float64(y), 2)
		add := func(to *chaseGroup) { to.n++; to.stated += s; to.heard += y }
		for k, end := range chaseGroupEnds {
			if s < end {
				add(&g.groups[k])
				break
			}
		}
		if s >= 30 {
			add(&g.from30)
		}
	}
	g.brier /= float64(max(1, g.n))
	return g
}

func (g chaseGrade) String() string {
	if g.n == 0 {
		return "no cases"
	}
	s := fmt.Sprintf("%7d cases, Brier %.3f |", g.n, g.brier)
	for _, k := range g.groups {
		if k.n == 0 {
			s += "      -       |"
			continue
		}
		s += fmt.Sprintf(" %2.0f>%2.0f (%d) |", k.statedPct(), k.realPct(), k.n)
	}
	return s
}

// chaseMisses lists the success criteria that the far cases of an area miss.
func chaseMisses(cases []chaseReplayCase, area uint8, stated chaseStated) []string {
	var out []string
	far := func(c *chaseReplayCase) bool { return c.area == area && c.kind == chaseCaseFar }
	all := gradeChase(cases, stated, far)
	for _, g := range all.groups {
		if g.n >= chaseReplayMinGroup && math.Abs(g.miss()) > 7 {
			out = append(out, fmt.Sprintf("all bands: stated %.0f%%, heard %.0f%% in %d cases", g.statedPct(), g.realPct(), g.n))
		}
	}
	if all.n == 0 || all.brier > 0.15 {
		out = append(out, fmt.Sprintf("Brier score %.3f in %d cases", all.brier, all.n))
	}
	if all.groups[4].n < chaseReplayMinGroup {
		out = append(out, fmt.Sprintf("only %d cases state 70%% or more", all.groups[4].n))
	}
	for _, band := range propIntelBandOrder {
		for _, g := range gradeChase(cases, stated, func(c *chaseReplayCase) bool { return far(c) && c.in.band == band }).groups {
			if g.n >= chaseReplayMinGroup && math.Abs(g.miss()) > 10 {
				out = append(out, fmt.Sprintf("%s: stated %.0f%%, heard %.0f%% in %d cases", band, g.statedPct(), g.realPct(), g.n))
			}
		}
	}
	return out
}

// chaseReplayReport prints the tables of every area: numbers only.
func chaseReplayReport(w io.Writer, areas []string, cases []chaseReplayCase, stated chaseStated) {
	fmt.Fprintf(w, "At most %d far, %d near and %d weak cases for each area and time, drawn with seed %d.\n", chaseReplayMaxFar, chaseReplayMaxNear, chaseReplayMaxWeak, chaseReplaySeed)
	fmt.Fprintf(w, "Groups 0-10, 10-30, 30-50, 50-70, 70-100%%: stated>heard (cases).\n")
	for i, name := range areas {
		row := func(label string, stated chaseStated, want func(*chaseReplayCase) bool) chaseGrade {
			g := gradeChase(cases, stated, func(c *chaseReplayCase) bool { return c.area == uint8(i) && want(c) })
			fmt.Fprintf(w, "  %-22s %s\n", label, g)
			return g
		}
		far := func(c *chaseReplayCase) bool { return c.kind == chaseCaseFar }
		fmt.Fprintf(w, "%s\n", name)
		all := row("all bands", stated, far)
		for _, band := range propIntelBandOrder {
			if _, fitted := chaseCoefUsual.band[band]; fitted {
				row(band, stated, func(c *chaseReplayCase) bool { return far(c) && c.in.band == band })
			}
		}
		row("heard near before", stated, func(c *chaseReplayCase) bool { return far(c) && c.in.heard })
		row("not heard near before", stated, func(c *chaseReplayCase) bool { return far(c) && !c.in.heard })
		row("at the half hour", stated, func(c *chaseReplayCase) bool { return far(c) && c.minute == 30 })
		row("between two slots", stated, func(c *chaseReplayCase) bool { return far(c) && c.minute != 30 })
		row("1 to 4 reports", stated, func(c *chaseReplayCase) bool { return c.kind == chaseCaseWeak })
		row("3000 km and closer", stated, func(c *chaseReplayCase) bool { return c.kind == chaseCaseNear })
		row("without usual values", stated.withoutUsual(), far)
		fmt.Fprintf(w, "  30%% or more: %.0f%% of the cases, %.0f%% of them heard\n", 100*float64(all.from30.n)/float64(max(1, all.n)), all.from30.realPct())
		verdict := func(label string, misses []string) {
			if len(misses) == 0 {
				misses = []string{"all criteria met"}
			}
			fmt.Fprintf(w, "  %s: %s\n", label, strings.Join(misses, "; "))
		}
		verdict("criteria", chaseMisses(cases, uint8(i), stated))
		verdict("criteria without usual values", chaseMisses(cases, uint8(i), stated.withoutUsual()))
	}
}

// --- Fit ------------------------------------------------------------------------

// fitChaseCoef is a logistic regression with a ridge penalty on every value but
// c0. The penalty pulls each value toward its value in toward, or toward 0
// without one. se holds the standard error of each value. Cases in a region
// without a name stay out, because these take the average region value.
func fitChaseCoef(cases []chaseReplayCase, withUsual bool, toward *chaseCoef, ridge float64) (coef, se chaseCoef, n int) {
	regions, bands := allRegionStrings(), []string{}
	for _, b := range propIntelBandOrder {
		if _, ok := chaseCoefUsual.band[b]; ok {
			bands = append(bands, b)
		}
	}
	const iC0, iPaths, iUsual, iHeard, iHeardPaths, iRegion = 0, 1, 2, 3, 4, 5
	iBand := iRegion + len(regions)
	k := iBand + len(bands)
	type term struct {
		at int
		x  float64
	}
	terms := func(c *chaseReplayCase, to []term) []term {
		r, b := slices.Index(regions, c.in.region), slices.Index(bands, c.in.band)
		if c.kind != chaseCaseFar || r < 0 || b < 0 || withUsual && !c.in.hasUsual {
			return nil
		}
		lt := math.Log1p(c.in.pathSum)
		to = append(to[:0], term{iC0, 1}, term{iPaths, lt}, term{iRegion + r, 1}, term{iBand + b, 1})
		if withUsual {
			to = append(to, term{iUsual, math.Log1p(c.in.usual)})
		}
		if c.in.heard {
			to = append(to, term{iHeard, 1}, term{iHeardPaths, -lt})
		}
		return to
	}

	prior := make([]float64, k)
	if toward != nil {
		prior[iC0], prior[iPaths], prior[iUsual], prior[iHeard], prior[iHeardPaths] = toward.c0, toward.paths, toward.usual, toward.heard, toward.heardPaths
		for i, r := range regions {
			prior[iRegion+i] = toward.region[r]
		}
		for i, b := range bands {
			prior[iBand+i] = toward.band[b]
		}
	}
	w := slices.Clone(prior)
	var inv [][]float64
	var buf []term
	for iter := 0; iter < 50; iter++ {
		hess, grad := make([][]float64, k), make([]float64, k)
		for i := range hess {
			hess[i] = make([]float64, k)
			hess[i][i], grad[i] = ridge, -ridge*(w[i]-prior[i])
		}
		hess[iC0][iC0], grad[iC0] = 1e-6, 0
		n = 0
		for i := range cases {
			xs := terms(&cases[i], buf)
			if xs == nil {
				continue
			}
			buf = xs
			n++
			var z float64
			for _, x := range xs {
				z += w[x.at] * x.x
			}
			p := 1 / (1 + math.Exp(-z))
			g := -p
			if cases[i].truth {
				g++
			}
			for _, a := range xs {
				grad[a.at] += g * a.x
				for _, b := range xs {
					hess[a.at][b.at] += p * (1 - p) * a.x * b.x
				}
			}
		}
		inv = invertMatrix(hess)
		var step float64
		for i := range w {
			var d float64
			for j := range grad {
				d += inv[i][j] * grad[j]
			}
			w[i] += d
			step = math.Max(step, math.Abs(d))
		}
		if step < 1e-7 {
			break
		}
	}
	build := func(v func(i int) float64) chaseCoef {
		c := chaseCoef{c0: v(iC0), paths: v(iPaths), heard: v(iHeard), heardPaths: v(iHeardPaths), region: map[string]float64{}, band: map[string]float64{}}
		if withUsual {
			c.usual = v(iUsual)
		}
		for i, r := range regions {
			c.region[r] = v(iRegion + i)
		}
		for i, b := range bands {
			c.band[b] = v(iBand + i)
		}
		return c
	}
	return build(func(i int) float64 { return w[i] }), build(func(i int) float64 { return math.Sqrt(inv[i][i]) }), n
}

// invertMatrix inverts a symmetric positive definite matrix.
func invertMatrix(m [][]float64) [][]float64 {
	k := len(m)
	a := make([][]float64, k)
	for i := range a {
		a[i] = append(slices.Clone(m[i]), make([]float64, k)...)
		a[i][k+i] = 1
	}
	for c := range a {
		p := c
		for r := c + 1; r < k; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[p][c]) {
				p = r
			}
		}
		a[c], a[p] = a[p], a[c]
		d := a[c][c]
		for j := range a[c] {
			a[c][j] /= d
		}
		for r := range a {
			if f := a[r][c]; r != c && f != 0 {
				for j := range a[r] {
					a[r][j] -= f * a[c][j]
				}
			}
		}
	}
	for i := range a {
		a[i] = a[i][k:]
	}
	return a
}

// fitChaseAreas fits the shared pair on all cases and then an own pair for each
// area. counts holds the number of cases of the two shared sets.
func fitChaseAreas(cases []chaseReplayCase, areas int) (shared chaseCoefPair, own []chaseCoefPair, counts [2]int) {
	shared.usual, _, counts[0] = fitChaseCoef(cases, true, nil, chaseReplayRidge)
	shared.noUsual, _, counts[1] = fitChaseCoef(cases, false, nil, chaseReplayRidge)
	for a := 0; a < areas; a++ {
		var mine []chaseReplayCase
		for _, c := range cases {
			if int(c.area) == a && c.kind == chaseCaseFar {
				mine = append(mine, c)
			}
		}
		var p chaseCoefPair
		p.usual, _, _ = fitChaseCoef(mine, true, &shared.usual, chaseReplayAreaRidge)
		p.noUsual, _, _ = fitChaseCoef(mine, false, &shared.noUsual, chaseReplayAreaRidge)
		own = append(own, p)
	}
	return shared, own, counts
}

// chaseFitSource prints the result of fitChaseAreas in the form of
// chase_figure_coef.go.
func chaseFitSource(days, areas []string, shared chaseCoefPair, own []chaseCoefPair) string {
	var b strings.Builder
	fmt.Fprintf(&b, "var chaseFigureFitDays = %#v\n\nvar chaseCoefUsual = %s\n\nvar chaseCoefNoUsual = %s\n\nvar chaseAreaCoef = map[string]*chaseCoefPair{\n",
		days, chaseCoefSource(shared.usual), chaseCoefSource(shared.noUsual))
	for i, a := range areas {
		fmt.Fprintf(&b, "%q: {\nusual: %s,\nnoUsual: %s,\n},\n", a, chaseCoefSource(own[i].usual), chaseCoefSource(own[i].noUsual))
	}
	b.WriteString("}\n")
	src, err := format.Source([]byte("package p\n" + b.String()))
	if err != nil {
		return err.Error()
	}
	return strings.TrimPrefix(string(src), "package p\n")
}

// chaseCoefSource prints a set as a Go value.
func chaseCoefSource(c chaseCoef) string {
	var b strings.Builder
	fmt.Fprintf(&b, "chaseCoef{\n\tc0: %.3f, paths: %.3f, ", c.c0, c.paths)
	if c.usual != 0 {
		fmt.Fprintf(&b, "usual: %.3f, ", c.usual)
	}
	fmt.Fprintf(&b, "heard: %.3f, heardPaths: %.3f,\n", c.heard, c.heardPaths)
	list := func(field string, keys []string, v map[string]float64) {
		var parts []string
		for _, k := range keys {
			if x, ok := v[k]; ok {
				parts = append(parts, fmt.Sprintf("%q: %.3f", k, x))
			}
		}
		fmt.Fprintf(&b, "\t%s: map[string]float64{%s},\n", field, strings.Join(parts, ", "))
	}
	list("region", allRegionStrings(), c.region)
	list("band", propIntelBandOrder, c.band)
	b.WriteString("}")
	return b.String()
}

// --- The replay -----------------------------------------------------------------

func parseChaseDays(list []string) ([]int64, error) {
	var out []int64
	for _, s := range list {
		at, err := time.Parse(time.DateOnly, strings.TrimSpace(s))
		if err != nil {
			return nil, err
		}
		out = append(out, utcDayIndex(at.Unix()))
	}
	return out, nil
}

// unusedChaseDays lists the days with raw files that are no days of the fit.
func unusedChaseDays(dir string, fit []string) ([]int64, error) {
	files, err := filepath.Glob(filepath.Join(dir, "raw", "*Z.csv.gz"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range files {
		if day, _, ok := strings.Cut(filepath.Base(f), "T"); ok && !slices.Contains(fit, day) && !slices.Contains(names, day) {
			names = append(names, day)
		}
	}
	return parseChaseDays(names)
}

// chaseCompleteDays stops a replay of days with missing files before it runs
// for hours on part of a day.
func chaseCompleteDays(dir string, days []int64, partial bool) (note string, err error) {
	missing, err := missingChaseHours(dir, days)
	if err != nil || len(missing) == 0 {
		return "", err
	}
	note = "no raw file for " + strings.Join(missing, ", ")
	if !partial {
		return "", fmt.Errorf("%s; HORST_CHASE_REPLAY_PARTIAL=1 runs on the rest", note)
	}
	return note, nil
}

func TestChaseReplay(t *testing.T) {
	dir := os.Getenv("HORST_CHASE_REPLAY")
	if dir == "" {
		t.Skip("HORST_CHASE_REPLAY is not set")
	}
	replay := func(days []int64) ([]chaseReplayCase, chaseReplayStats) {
		note, err := chaseCompleteDays(dir, days, os.Getenv("HORST_CHASE_REPLAY_PARTIAL") != "")
		if err != nil {
			t.Fatal(err)
		}
		if note != "" {
			t.Log("INCOMPLETE DAYS: " + note)
		}
		cases, stats, err := chaseReplayCases(dir, chaseReplayAreas, days)
		if err != nil {
			t.Fatal(err)
		}
		return cases, stats
	}
	if fit := os.Getenv("HORST_CHASE_REPLAY_FIT"); fit != "" {
		names := strings.Split(fit, ",")
		days, err := parseChaseDays(names)
		if err != nil {
			t.Fatal(err)
		}
		cases, stats := replay(days)
		t.Log(stats)
		shared, own, n := fitChaseAreas(cases, len(chaseReplayAreas))
		if n[0] == 0 || n[1] == 0 {
			t.Fatalf("no cases for a set: %v", n)
		}
		t.Logf("shared values fitted on %d and %d cases:\n\n%s", n[0], n[1], chaseFitSource(names, chaseReplayAreas, shared, own))
		var b strings.Builder
		b.WriteString("The new values on the days of their own fit. This is no test of them.\n")
		chaseReplayReport(&b, chaseReplayAreas, cases, chaseFrom(own))
		t.Log(b.String())
		return
	}

	days, err := unusedChaseDays(dir, chaseFigureFitDays)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) == 0 {
		t.Fatal("no saved day outside the days of the fit: there is nothing to grade")
	}
	cases, stats := replay(days)
	t.Logf("%d unused days, %v", len(days), stats)
	var b strings.Builder
	chaseReplayReport(&b, chaseReplayAreas, cases, chaseShipped)
	t.Log(b.String())
	home := uint8(slices.Index(chaseReplayAreas, chaseReplayHome))
	for _, miss := range chaseMisses(cases, home, chaseShipped) {
		t.Errorf("%s misses a success criterion: %s", chaseReplayHome, miss)
	}
}

// --- Tests of the replay itself ---------------------------------------------------

func writeChaseGz(t *testing.T, path, header string, rows []string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := gzip.NewWriter(f)
	if _, err := io.WriteString(z, header+"\n"+strings.Join(rows, "\n")+"\n"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
}

// chaseGeneratedDir writes the hours 10 and 11 UTC of 20 December 2026 with
// invented stations, seen from JO32:
//
//	XX1AAA (FN31)  a report each minute from FN20, and one from JO32 at 10:40
//	XX2BBB (PM95)  a report each minute from PM96, never from JO32
//	XX3CCC (FN31)  4 reports between 10:31 and 10:34, one of them from JO32
//	XX4DDD (JN58)  a report each minute from JO32
//
// silent drops the reports of these minutes after 10:00.
func chaseGeneratedDir(t *testing.T, silent func(minute int64) bool) (dir string, day int64) {
	t.Helper()
	dir = t.TempDir()
	start := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).Unix()
	day = utcDayIndex(start)
	rows := map[int64][]string{}
	for minute := int64(0); minute < 120; minute++ {
		if silent(minute) {
			continue
		}
		add := func(sender, senderLoc, receiver, receiverLoc string) {
			at := start + minute*60 + 7
			rows[minute/60] = append(rows[minute/60], fmt.Sprintf("%d,20m,%s,%s,%s,%s,FT8,-10,%s,mqtt,,", at, sender, receiver, senderLoc, receiverLoc, receiverLoc))
		}
		add("XX1AAA", "FN31aa", "N0CALL", "FN20")
		add("XX2BBB", "PM95", "N1CALL", "PM96")
		add("XX4DDD", "JN58", "N2CALL", "JO32")
		if minute == 40 {
			add("XX1AAA", "FN31aa", "N2CALL", "JO32we")
		}
		if minute >= 31 && minute <= 33 {
			add("XX3CCC", "FN31", "N0CALL", "FN20")
		}
		if minute == 34 {
			add("XX3CCC", "FN31", "N2CALL", "JO32")
		}
		rows[minute/60] = append(rows[minute/60], fmt.Sprintf("%d,20m,XX9WSP,N2CALL,FN31,JO32,WSPR,-10,JO32,wspr,,", start+minute*60+7))
	}
	for h := int64(0); h < 2; h++ {
		writeChaseGz(t, filepath.Join(dir, "raw", time.Unix(start+h*3600, 0).UTC().Format("2006-01-02T15Z")+".csv.gz"),
			"spot_time,band,sender_callsign,receiver_callsign,sender_locator,receiver_locator,mode,signal_report_db,source_grid4,source_type,spotter_callsign,frequency_khz", rows[h])
	}
	var ingest []string
	for d := day - 4; d < day; d++ {
		for slot := 0; slot < almanacSeasonSlotsPerDay; slot++ {
			ingest = append(ingest, fmt.Sprintf("%d,%d,pskr,1000", d, slot))
		}
		writeChaseGz(t, filepath.Join(dir, "baseline", "region-"+time.Unix(d*86400, 0).UTC().Format(time.DateOnly)+".csv.gz"),
			"target_grid4,band,slot_of_day,region,day_index,spot_count,snr_spots", []string{
				fmt.Sprintf("JO32,20m,21,NA,%d,60,0", d), fmt.Sprintf("JO31,20m,22,NA,%d,30,0", d),
				fmt.Sprintf("JO30,20m,21,NA,%d,5000,0", d), // outside the 3x3 squares
			})
	}
	writeChaseGz(t, filepath.Join(dir, "baseline", "almanac_ingest_slots.csv.gz"), "day_index,slot_of_day,layer,spot_total", ingest)
	return dir, day
}

func TestChaseReplayReadsGeneratedDirectory(t *testing.T) {
	dir, day := chaseGeneratedDir(t, func(int64) bool { return false })
	cases, stats, err := chaseReplayCases(dir, []string{"JO32"}, []int64{day})
	if err != nil {
		t.Fatal(err)
	}
	// 10:30, 10:45, 11:15 and 11:30 have an hour of reports around them.
	if stats.times != 4 || stats.late != 0 || stats.noUsual != 0 {
		t.Fatalf("stats %+v", stats)
	}
	var far, near, weak []chaseReplayCase
	for _, c := range cases {
		switch c.kind {
		case chaseCaseFar:
			far = append(far, c)
		case chaseCaseNear:
			near = append(near, c)
		case chaseCaseWeak:
			weak = append(weak, c)
		}
	}
	// XX1AAA and XX2BBB at each time, XX4DDD near, XX3CCC once.
	if len(far) != 8 || len(near) != 4 || len(weak) != 1 {
		t.Fatalf("%d far, %d near, %d weak cases", len(far), len(near), len(weak))
	}
	if !weak[0].truth || weak[0].minute != 30 || weak[0].in.region != "NA" {
		t.Errorf("the station with 4 reports: %+v", weak[0])
	}
	truths, signs := 0, 0
	for _, c := range far {
		if c.truth {
			truths++
			// Only at 10:30 the report of 10:40 lies ahead.
			if c.minute != 30 || c.in.region != "NA" || c.in.heard {
				t.Errorf("heard: %+v", c)
			}
			if !c.in.hasUsual || c.in.usual != 60 {
				t.Errorf("usual count at the half hour: %+v", c.in)
			}
		}
		if c.in.heard {
			signs++
			// 10:45: half of the slot of 10:30 and half of the slot of 11:00.
			if c.minute != 45 || c.in.usual != 45 {
				t.Errorf("heard before: %+v", c)
			}
		}
		// The reports of XX3CCC are a path to FN31 at 10:45, for XX1AAA only.
		if (c.in.pathSum > 0) != (c.minute == 45 && c.in.region == "NA") {
			t.Errorf("path sum: %+v", c)
		}
	}
	if truths != 1 || signs != 1 {
		t.Errorf("%d heard, %d with the sign, want 1 and 1", truths, signs)
	}

	// The station with 4 reports counts in its own table alone.
	if g := gradeChase(cases, chaseShipped, func(c *chaseReplayCase) bool { return c.kind == chaseCaseFar }); g.n != 8 {
		t.Errorf("graded %d far cases", g.n)
	}
	var b strings.Builder
	chaseReplayReport(&b, []string{"JO32"}, cases, chaseShipped)
	for _, call := range []string{"XX1", "N0CALL", "FN31", "PM95"} {
		if strings.Contains(b.String(), call) {
			t.Errorf("the report holds %s", call)
		}
	}
	if len(chaseMisses(cases, 0, chaseShipped)) == 0 {
		t.Error("8 cases cannot meet the criteria")
	}
	if days, err := unusedChaseDays(dir, nil); err != nil || !slices.Equal(days, []int64{day}) {
		t.Errorf("saved days %v %v", days, err)
	}
	if days, _ := unusedChaseDays(dir, []string{"2026-12-20"}); len(days) != 0 {
		t.Errorf("a day of the fit is graded: %v", days)
	}
}

// A half hour without raw reports gives no cases, and so no false "not heard".
func TestChaseReplaySkipsMissingReports(t *testing.T) {
	dir, day := chaseGeneratedDir(t, func(m int64) bool { return m >= 60 && m < 90 })
	cases, stats, err := chaseReplayCases(dir, []string{"JO32"}, []int64{day})
	if err != nil {
		t.Fatal(err)
	}
	if stats.times != 1 {
		t.Fatalf("stats %+v, want only 10:30", stats)
	}
	if want := "2026-12-20: 1 times, 71 left out"; !strings.Contains(stats.String(), want) {
		t.Errorf("the output %q lacks %q", stats, want)
	}
	for _, c := range cases {
		if c.minute != 30 {
			t.Errorf("case beside the gap: %+v", c)
		}
	}
}

// A day that is only partly there stops the replay and names the files.
func TestChaseReplayNamesMissingFiles(t *testing.T) {
	dir, day := chaseGeneratedDir(t, func(int64) bool { return false })
	_, err := chaseCompleteDays(dir, []int64{day}, false)
	if err == nil || !strings.Contains(err.Error(), "2026-12-20T09Z") || strings.Contains(err.Error(), "T10Z") || strings.Contains(err.Error(), "T11Z") {
		t.Errorf("hours 10 and 11 exist, the others do not: %v", err)
	}
	if note, err := chaseCompleteDays(dir, []int64{day}, true); err != nil || !strings.Contains(note, "2026-12-20T23Z") {
		t.Errorf("a partial run names the files: %q %v", note, err)
	}
	for h := int64(0); h < 24; h++ {
		if h != 10 && h != 11 {
			writeChaseGz(t, chaseRawPath(dir, day*86400+h*3600), "spot_time", nil)
		}
	}
	if note, err := chaseCompleteDays(dir, []int64{day}, false); note != "" || err != nil {
		t.Errorf("a file with only a header is present: %q %v", note, err)
	}
}

func TestChaseReplayCriteria(t *testing.T) {
	// 1000 cases for each stated value, heard as often as real says.
	build := func(pairs ...[2]int) (cases []chaseReplayCase, stated chaseStated) {
		for _, p := range pairs {
			for i := 0; i < 1000; i++ {
				cases = append(cases, chaseReplayCase{in: chaseFigureInput{band: "20m", usual: float64(p[0])}, truth: i < p[1]*10})
			}
		}
		return cases, func(_ uint8, in chaseFigureInput) int { return int(in.usual) }
	}
	for name, c := range map[string]struct {
		pairs [][2]int
		want  string
	}{
		"good":             {[][2]int{{2, 1}, {20, 26}, {90, 90}}, ""},
		"a group misses":   {[][2]int{{2, 1}, {20, 28}, {90, 90}}, "all bands: stated 20%, heard 28%"},
		"a band misses":    {[][2]int{{2, 1}, {20, 31}, {90, 90}}, "20m: stated 20%, heard 31%"},
		"no high group":    {[][2]int{{2, 1}, {60, 60}}, "only 0 cases state 70% or more"},
		"the score is bad": {[][2]int{{50, 50}, {72, 72}}, "Brier score"},
	} {
		cases, stated := build(c.pairs...)
		got := strings.Join(chaseMisses(cases, 0, stated), "; ")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Cases drawn from known values: the fit finds each of them.
func TestChaseFitFindsKnownValues(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	truth := chaseCoef{c0: -1.5, paths: 0.8, usual: 0.4, heard: 2.5, heardPaths: 0.3, region: map[string]float64{}, band: map[string]float64{}}
	// The penalty pulls the sum of the region values and of the band values to
	// 0, so the known values must have that sum too.
	for i, r := range region.AllRegions() {
		truth.region[string(r)] = 0.2 * float64(i-5)
	}
	bands := []string{"80m", "40m", "30m", "20m", "17m", "15m", "12m", "10m"}
	for i, b := range bands {
		truth.band[b] = 0.1 * (float64(i) - 3.5)
	}
	for _, withUsual := range []bool{true, false} {
		want := truth
		if !withUsual {
			want.usual = 0
		}
		cases := make([]chaseReplayCase, 60000)
		for i := range cases {
			in := chaseFigureInput{pathSum: math.Expm1(3 * rng.Float64()), heard: rng.Intn(4) == 0, hasUsual: withUsual,
				region: string(region.AllRegions()[rng.Intn(11)]), band: bands[rng.Intn(8)]}
			if withUsual {
				in.usual = math.Expm1(5 * rng.Float64())
			}
			cases[i] = chaseReplayCase{in: in, truth: rng.Float64() < want.chance(in)}
		}
		// These must not count.
		cases = append(cases, chaseReplayCase{kind: chaseCaseWeak, in: cases[0].in}, chaseReplayCase{in: chaseFigureInput{region: "??", band: "20m", hasUsual: true}})
		got, se, n := fitChaseCoef(cases, withUsual, nil, chaseReplayRidge)
		if n != 60000 {
			t.Fatalf("fitted on %d cases", n)
		}
		check := func(name string, got, want, se float64) {
			// The error of c0, regions and bands also holds their common shift,
			// so a fixed limit applies beside it.
			if math.Abs(got-want) > min(4*se, 0.15) {
				t.Errorf("usual %v, %s: %.3f, want %.3f with error %.3f", withUsual, name, got, want, se)
			}
		}
		check("c0", got.c0, want.c0, se.c0)
		check("paths", got.paths, want.paths, se.paths)
		check("usual", got.usual, want.usual, se.usual)
		check("heard", got.heard, want.heard, se.heard)
		check("heardPaths", got.heardPaths, want.heardPaths, se.heardPaths)
		for k := range want.region {
			check(k, got.region[k], want.region[k], se.region[k])
		}
		for k := range want.band {
			check(k, got.band[k], want.band[k], se.band[k])
		}
	}
}

// An own set stays at the shared one without cases, and leaves it when many
// cases say so.
func TestChaseAreaFitPullsTowardTheSharedSet(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	shared := chaseCoef{c0: -1, paths: 0.7, usual: 0.3, heard: 2, heardPaths: 0.2, region: map[string]float64{"NA": -1, "EU": 1}, band: map[string]float64{"20m": 0.5}}
	none, _, n := fitChaseCoef(nil, true, &shared, chaseReplayAreaRidge)
	if n != 0 || math.Abs(none.paths-0.7) > 1e-9 || math.Abs(none.region["NA"]+1) > 1e-9 || math.Abs(none.c0+1) > 1e-9 {
		t.Errorf("without cases: %+v", none)
	}
	truth := shared
	truth.c0 = -2.5
	cases := make([]chaseReplayCase, 40000)
	for i := range cases {
		in := chaseFigureInput{pathSum: math.Expm1(3 * rng.Float64()), usual: math.Expm1(4 * rng.Float64()), hasUsual: true, region: "NA", band: "20m"}
		cases[i] = chaseReplayCase{in: in, truth: rng.Float64() < truth.chance(in)}
	}
	got, _, _ := fitChaseCoef(cases, true, &shared, chaseReplayAreaRidge)
	in := usualInput(5, 10)
	if p, want := got.chance(in), truth.chance(in); math.Abs(p-want) > 0.02 {
		t.Errorf("own set states %.3f, want %.3f", p, want)
	}
}

// The values here are invented: a renewal of the shipped sets must not touch
// this test.
func TestChaseCoefSource(t *testing.T) {
	c := chaseCoef{c0: -1.2345, paths: 0.5, usual: 0.25, heard: 2, heardPaths: 0.125,
		region: map[string]float64{"KH6": -0.75, "EU": 1}, band: map[string]float64{"20m": -0.5, "80m": 0.0625}}
	want := `chaseCoef{
	c0: -1.234, paths: 0.500, usual: 0.250, heard: 2.000, heardPaths: 0.125,
	region: map[string]float64{"EU": 1.000, "KH6": -0.750},
	band: map[string]float64{"80m": 0.062, "20m": -0.500},
}`
	if got := chaseCoefSource(c); got != want {
		t.Errorf("source form: %s", got)
	}
	c.usual = 0
	if got := chaseCoefSource(c); strings.Contains(got, "usual:") {
		t.Errorf("a set without usual values: %s", got)
	}
}
