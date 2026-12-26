package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
	"time"
)

const replayStormDay, replayStormEnd = 20811, 20814 // 24 and 27 December 2026

func missesRegion(r noShowResponse, region string) bool {
	for _, b := range r.Paths.Missing {
		for _, p := range b.Regions {
			if p.Region == region {
				return true
			}
		}
	}
	return false
}

// TestNoShowReplay runs the shipped rule over saved half hours. It is skipped
// unless HORST_NO_SHOW_REPLAY names a directory (outside the repository) with
//
//	area-<square>.csv  grid4,band,slot,region,day,count of the 3×3 squares
//	ingest.csv         day,slot,layer,spot_total
//	Kp.json, Hp30.json answers of the GFZ service for the same days
//
// The live window of a replayed half hour is that half hour itself. The storm
// and the three days after it do not count as ordinary days; -v prints each
// change of the answer on those days. The rule for the days after a storm is
// tested on the other days as if a storm had ended before each of them.
func TestNoShowReplay(t *testing.T) {
	dir := os.Getenv("HORST_NO_SHOW_REPLAY")
	if dir == "" {
		t.Skip("HORST_NO_SHOW_REPLAY is not set")
	}
	readCSV := func(name string) [][]string {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	num := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	index := func(name string) []geomagSample {
		raw, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]json.RawMessage
		var at []time.Time
		var v []float64
		if json.Unmarshal(raw, &doc) != nil || json.Unmarshal(doc["datetime"], &at) != nil || json.Unmarshal(doc[name], &v) != nil {
			t.Fatalf("%s: unreadable", name)
		}
		var out []geomagSample
		for i := range v {
			out = append(out, geomagSample{Start: at[i].Unix(), Value: v[i]})
		}
		return out
	}
	kp, hp := index("Kp"), index("Hp30")
	// Only intervals that had ended were published at that moment.
	published := func(s []geomagSample, length, now int64) []geomagSample {
		return s[:sort.Search(len(s), func(i int) bool { return s[i].Start+length > now })]
	}
	world := map[fromHereDaySlot]int64{}
	for _, r := range readCSV("ingest.csv") {
		world[fromHereDaySlot{Day: num(r[0]), Slot: int(num(r[1]))}] = num(r[3])
	}
	files, _ := filepath.Glob(filepath.Join(dir, "area-*.csv"))
	if len(files) == 0 {
		t.Fatal("no area files")
	}
	recoveryHits, recoveryDays := 0, 0
	for _, f := range files {
		square := filepath.Base(f)[5:9]
		var rows []fromHereCountRow
		firstDay, lastDay := int64(1<<40), int64(0)
		for _, r := range readCSV(filepath.Base(f)) {
			row := fromHereCountRow{Band: r[1], Slot: int(num(r[2])), Region: r[3], Day: num(r[4]), Count: num(r[5])}
			firstDay, lastDay = min(firstDay, row.Day), max(lastDay, row.Day)
			rows = append(rows, row)
		}
		h := newNoShowHistory(rows, world)
		quietDays, noShowDays, normalSlots, slots := map[int64]bool{}, map[int64]bool{}, 0, 0
		afterStorm, recoveryFrom := map[int64]bool{}, int64(0)
		covered := noShowRecovery(square, &geomagRecovery{}) // nil: this square has no recovery
		signBefore17, messageAt, shown := false, int64(0), ""
		for abs := (firstDay + noShowHistoryDays) * 48; abs < (lastDay+1)*48; abs++ {
			now, day := (abs+1)*1800, abs/48
			ds := fromHereDaySlot{Day: day, Slot: int(abs % 48)}
			index := &geomagSeries{Kp: published(kp, geomagKpSec, now), Hp30: published(hp, geomagHp30Sec, now), FetchedAt: now}
			storm, recovery := index.stormAt(now), noShowRecovery(square, index.recoveryAt(now))
			live := map[propIntelCellKey]int{}
			for k, m := range h.Counts {
				live[k] = int(m[ds])
			}
			in := noShowInput{Now: now, Storm: storm, Recovery: recovery, History: h, Live: live, LiveWorld: float64(world[ds])}
			got := evaluateNoShow(in)
			slots++
			if got.Paths.LooksNormal {
				normalSlots++
			}
			if day >= replayStormDay && day <= replayStormEnd {
				line := fmt.Sprintf("%s sign=%v", got.State, got.Sign)
				for _, b := range got.Paths.Missing {
					line += " " + b.Band
					for _, p := range b.Regions {
						line += "/" + p.Region
					}
				}
				if line != shown {
					t.Logf("%s %s UTC: %s", square, time.Unix(now, 0).UTC().Format("2 Jan 15:04"), line)
				}
				shown = line
			}
			if recovery != nil && recoveryFrom == 0 && day >= replayStormDay {
				recoveryFrom = now
			}
			if day == replayStormDay && storm.Active && now <= unixAt(day, 17, 0) {
				signBefore17 = true
			}
			if day == replayStormDay && now > unixAt(day, 17, 0) && got.State == noShowActive && missesRegion(got, "NA") && messageAt == 0 {
				messageAt = now
			}
			if day < replayStormDay || day > replayStormEnd {
				quietDays[day] = true
				in.Storm, in.Recovery = geomagStorm{}, covered
				if covered != nil && evaluateNoShow(in).State == noShowActive {
					afterStorm[day] = true
				}
				if got.State == noShowActive {
					noShowDays[day] = true
				}
			}
		}
		t.Logf("%s: no-show on %d %v of %d other days, looks normal in %d of %d half hours; 24 Dec evening message at %s",
			square, len(noShowDays), noShowDays, len(quietDays), normalSlots, slots, time.Unix(messageAt, 0).UTC().Format("15:04"))
		if covered != nil {
			from := "not in this data"
			if recoveryFrom != 0 {
				from = time.Unix(recoveryFrom, 0).UTC().Format("2 Jan 15:04")
			}
			t.Logf("%s: the rule after a storm on %d %v of %d other days, recovery from: %s", square, len(afterStorm), afterStorm, len(quietDays), from)
			recoveryHits, recoveryDays = recoveryHits+len(afterStorm), recoveryDays+len(quietDays)
			if want := unixAt(replayStormDay+1, 21, 0); lastDay > replayStormDay && recoveryFrom != want {
				t.Errorf("%s: recovery from %d, want %d", square, recoveryFrom, want)
			}
		}
		if len(noShowDays)*20 > len(quietDays) {
			t.Errorf("%s: no-show on %d of %d other days", square, len(noShowDays), len(quietDays))
		}
		if square == "JO32" && (!signBefore17 || messageAt == 0 || messageAt > unixAt(replayStormDay, 18, 0)) {
			t.Errorf("JO32 on 24 December: storm sign before 17:00 %v, message at %s", signBefore17, time.Unix(messageAt, 0).UTC())
		}
	}
	if t.Logf("the rule after a storm: %d of %d days", recoveryHits, recoveryDays); recoveryHits*10 > recoveryDays {
		t.Errorf("the rule after a storm applies on more than one ordinary day in 10")
	}
}
