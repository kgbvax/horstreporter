package main

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"horstreporter/internal/maidenhead"
	"horstreporter/internal/region"
)

// replayCellPlaces are the 14 places of the measurement the limits come from.
// The limits were chosen with the first seven.
var replayCellPlaces = []string{"JO32", "IO91", "FN31", "EM12", "PM95", "KP20", "RF72", "QF56", "GG66", "DM04", "CN87", "JN45", "KO85", "KG33"}

// replayRegionSource answers from saved rows of dx_region_baseline_daily and
// almanac_ingest_slots.
type replayRegionSource struct {
	rows  map[string]map[int][]replayRegionRow // by square and slot
	world map[fromHereDaySlot]int64
}

// replayRegionRow is packed: the saved days have millions of rows.
type replayRegionRow struct {
	count        int32
	day          uint16
	band, region uint8
}

func (s *replayRegionSource) FromHereCounts(_ context.Context, grids []string, slots []int, dayFrom, dayTo int64) (out []fromHereCountRow, cov map[fromHereDaySlot]bool, err error) {
	for _, g := range grids {
		for _, slot := range slots {
			for _, r := range s.rows[g][slot] {
				if day := int64(r.day); day >= dayFrom && day <= dayTo {
					out = append(out, fromHereCountRow{Band: inScopeBandNames[r.band], Region: string(region.AllRegions()[r.region]), Slot: slot, Day: day, Count: int64(r.count)})
				}
			}
		}
	}
	cov = map[fromHereDaySlot]bool{}
	for k, n := range s.world {
		if n > 0 {
			cov[k] = true
		}
	}
	return out, cov, nil
}

func (s *replayRegionSource) IngestTotals(context.Context, []int, int64, int64) (map[fromHereDaySlot]int64, error) {
	return s.world, nil
}

// TestCellReasonsReplay runs the shipped rule every 15 minutes over the saved
// reports. A "closed" cell is wrong when a report of any source connects the
// live area with the region in the next 30 minutes. The usual values come from
// the days before the replayed one.
func TestCellReasonsReplay(t *testing.T) {
	dir := stationReplayDir(t)
	const keep = cellSilentMinutes*60 + historyWindowOrderSlackSeconds
	src := &replayRegionSource{rows: map[string]map[int][]replayRegionRow{}, world: replayWorld(t, dir)}
	for _, p := range replayCellPlaces {
		for _, sq := range maidenhead.SquaresWithinRings(p, cellCrossRadius) {
			src.rows[sq] = map[int][]replayRegionRow{}
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "baseline", "region-*.csv.gz"))
	if len(files) == 0 {
		t.Fatal("no region files")
	}
	for _, f := range files {
		replayCSV(t, f, func(r [][]byte) {
			if slots := src.rows[string(r[0])]; slots != nil {
				slot := int(replayInt(t, r[2]))
				band := inScopeBandIndex(string(r[1]))
				if reg, ok := regionIndex[region.Region(r[3])]; ok && band >= 0 {
					slots[slot] = append(slots[slot], replayRegionRow{band: uint8(band), region: uint8(reg), day: uint16(replayInt(t, r[4])), count: int32(replayInt(t, r[5]))})
				}
			}
		})
	}
	withFromHereSource(t, src)
	fromHereWait = time.Minute
	savedStore := noShowStore
	noShowStore = func() noShowSource { return src }
	worldTotalsCache.reset()
	t.Cleanup(func() { noShowStore = savedStore; worldTotalsCache.reset() })
	setLiveHistory(t, 0, 0, 0)
	withRetention(t, cellSilentMinutes)
	resetAreaIndex(t)

	type evaluation struct {
		at     int64
		place  int
		area   *liveArea
		closed []cellReason
	}
	var pending []evaluation
	type tally struct{ closed, wrong int }
	var total [2]tally // the places the limits were chosen with, and the others
	perPlace := make([]tally, len(replayCellPlaces))
	perBand := map[string]*tally{}
	nobody, moments, judged, unchecked := 0, 0, 0, 0
	var walks time.Duration
	var log crossingLog
	var walked int

	regions := newRawRegionMemo()
	// crossings are the cells that a report of [from, to] connects with the area.
	crossings := func(win historyWindow, area *liveArea, from, to int64) map[propIntelCellKey]bool {
		out := map[propIntelCellKey]bool{}
		r := areaIdx.lookup(areaIndexKey{x: area.x, y: area.y, radius: cellCrossRadius}, win, 0, 0)
		if !r.ok {
			t.Fatal("the index does not serve the replay")
		}
		for _, i := range r.pos {
			m := &win.msgs[i]
			band := feedBandIndex(m.B)
			if m.T <= from || m.T > to || band < 0 {
				continue
			}
			sl, rl := strings.TrimSpace(m.SL), strings.TrimSpace(m.RL)
			for _, end := range [2][2]string{{sl, rl}, {rl, sl}} {
				if reg := regions.get(end[1]); reg >= 0 && area.contains(end[0]) {
					out[propIntelCellKey{band: inScopeBandNames[band], region: string(region.AllRegions()[reg])}] = true
				}
			}
		}
		return out
	}

	msgs := make([]MQTTMessage, 0, 3_200_000)
	first, seq := 0, uint64(1) // msgs[first] is the oldest kept message and has number seq
	drop := func(now int64) {
		n := sort.Search(len(msgs)-first, func(i int) bool { return msgs[first+i].T >= now-keep })
		first, seq = first+n, seq+uint64(n)
	}
	evaluate := func(now int64) {
		drop(now)
		win := historyWindow{msgs: msgs[first:], firstSeq: seq, hubFirst: seq}
		if len(win.msgs) == 0 {
			pending = nil
			return
		}
		moments++
		start := time.Now()
		activity := countRegionActivity(win, now, now)
		walks, walked = walks+time.Since(start), walked+len(win.msgs)

		// The 30 minutes since an evaluation are over: was it right?
		for len(pending) > 0 && pending[0].at <= now-1800 {
			p := pending[0]
			pending = pending[1:]
			if p.at != now-1800 || !activity.complete() {
				unchecked += len(p.closed)
				continue
			}
			crossed := crossings(win, p.area, p.at, now)
			for _, c := range p.closed {
				b := perBand[c.Band]
				if b == nil {
					b = &tally{}
					perBand[c.Band] = b
				}
				for _, s := range []*tally{&total[p.place/7], &perPlace[p.place], b} {
					s.closed++
					if crossed[cellKey(c.Band, c.Region)] {
						s.wrong++
					}
				}
			}
		}

		usualWorld := startUsualWorldTotal(now, cellActiveMinutes)(time.Minute)
		if usualWorld <= 0 || activity.world < noShowFeedMinShare*usualWorld || !activity.complete() {
			return
		}
		judged++
		halfHour := now - now%1800
		for i, place := range replayCellPlaces {
			area, _ := resolveLiveAreaFrom(place, true, now, win.msgs)
			usual := usualPathReports(fromHereNormalsFor(area.squares(), halfHour+1800, 30), fromHereNormalsFor(area.squares(), halfHour+3600, 30))
			e := evaluation{at: now, place: i, area: area}
			for _, r := range cellReasonsAt(newAreaActivity(win, area, activity, &log), activity, nil, usual) {
				// The table does not show these two regions.
				if r.Region == string(region.AN) || r.Region == string(region.KH6) {
					continue
				}
				if r.Reason == cellReasonNobody {
					nobody++
				} else {
					e.closed = append(e.closed, r)
				}
			}
			pending = append(pending, e)
		}
	}

	next := int64(0)
	replaySpots(t, dir, func(m MQTTMessage) {
		if next == 0 {
			next = m.T - m.T%900 + 3600
		}
		for m.T >= next {
			evaluate(next)
			next += 900
		}
		if len(msgs) == cap(msgs) {
			drop(m.T)
			msgs = msgs[:copy(msgs, msgs[first:])]
			first = 0
		}
		msgs = append(msgs, m)
	})
	evaluate(next)

	share := func(s tally) float64 { return 100 * float64(s.wrong) / float64(max(1, s.closed)) }
	for i, p := range replayCellPlaces {
		t.Logf("%s: %d closed, %.1f%% wrong", p, perPlace[i].closed, share(perPlace[i]))
	}
	for _, b := range inScopeBandNames {
		if s := perBand[b]; s != nil {
			t.Logf("%s: %d closed, %.1f%% wrong", b, s.closed, share(*s))
		}
	}
	all := tally{closed: total[0].closed + total[1].closed, wrong: total[0].wrong + total[1].wrong}
	t.Logf("%d of %d moments judged; %d nobody; %d closed cells without a complete half hour after them", judged, moments, nobody, unchecked)
	t.Logf("walk of the region activity: %d ms on average for %d reports", (walks / time.Duration(max(1, moments))).Milliseconds(), walked/max(1, moments))
	t.Logf("closed: %d, wrong %.1f%% (places of the choice %.1f%%, other places %.1f%%)", all.closed, share(all), share(total[0]), share(total[1]))
	if all.closed == 0 || share(all) > 10 {
		t.Error("more than 10% of the closed cells are wrong")
	}
}
