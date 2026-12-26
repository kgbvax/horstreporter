package main

import (
	"cmp"
	"slices"
	"strconv"
	"time"
)

// The skip zone is the ring around a station that shortwave jumps over. Its near
// edge for a band is the shortest distance at which stations hear each other
// through the ionosphere.
const (
	skipBinKm       = 50
	skipBins        = 40 // up to 2,000 km
	skipFirstBin    = 2  // below 100 km the ground wave carries the signal
	skipLastBin     = 35 // the peak lies below 1,800 km
	skipMinPairs    = 300
	skipMinRefPairs = 60 // for three bins together
	skipEdgeShare   = 1.0 / 3
	skipRefBand     = "40m"
	skipRefFromHour = 10 // UTC, noon in central Europe
	skipRefToHour   = 14
)

var skipBands = map[string]bool{"40m": true, "30m": true}

// skipPlaces are the places where an ionosonde confirmed the method.
var skipPlaces = []struct {
	name                           string
	latFrom, latTo, lonFrom, lonTo float64
}{
	{"dourbes", 45, 55, 0, 10},
	{"pruhonice", 45, 55, 10, 20},
	{"rome", 40, 45, 10, 20},
}

type skipKey struct {
	place int
	band  string
	slot  int64
}

type pairKey struct {
	key              skipKey
	bin              int
	sender, receiver uint64
}

type distances [skipBins]int

type skipCounter struct {
	counts map[skipKey]*distances
	seen   map[pairKey]struct{}
	slot   int64
}

func newSkipCounter() *skipCounter {
	return &skipCounter{counts: map[skipKey]*distances{}, seen: map[pairKey]struct{}{}}
}

// add counts each pair of stations once for each quarter hour, so a pair that
// transmits all the time has no more weight than others.
func (c *skipCounter) add(r report) {
	bin := int(r.km / skipBinKm)
	if !skipBands[r.band] || bin >= skipBins {
		return
	}
	for i, p := range skipPlaces {
		if r.lat < p.latFrom || r.lat >= p.latTo || r.lon < p.lonFrom || r.lon >= p.lonTo {
			continue
		}
		k := skipKey{i, r.band, r.slot}
		// Files are in time order, or nearly: a pair older than an hour is over.
		if r.slot > c.slot {
			c.slot = r.slot
			for old := range c.seen {
				if old.key.slot < r.slot-4 {
					delete(c.seen, old)
				}
			}
		}
		pair := pairKey{k, bin, r.sender, r.receiver}
		if _, ok := c.seen[pair]; ok {
			return
		}
		c.seen[pair] = struct{}{}
		if c.counts[k] == nil {
			c.counts[k] = &distances{}
		}
		c.counts[k][bin]++
		return
	}
}

var skipHeader = []string{"start_utc", "band", "place", "pairs", "edge_km"}

// rows has one line for each quarter hour with enough pairs. edge_km is 0 when
// the band also carries the shortest distances.
func (c *skipCounter) rows() [][]string {
	refs := make([]distances, len(skipPlaces))
	for k, d := range c.counts {
		if h := k.slot % 96 / 4; k.band == skipRefBand && h >= skipRefFromHour && h < skipRefToHour {
			for i, n := range d {
				refs[k.place][i] += n
			}
		}
	}
	keys := make([]skipKey, 0, len(c.counts))
	for k := range c.counts {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b skipKey) int {
		return cmp.Or(cmp.Compare(a.slot, b.slot), cmp.Compare(a.band, b.band), cmp.Compare(a.place, b.place))
	})
	var rows [][]string
	for _, k := range keys {
		var d distances
		pairs := 0
		for _, s := range []int64{k.slot - 1, k.slot, k.slot + 1} {
			if near := c.counts[skipKey{k.place, k.band, s}]; near != nil {
				for i, n := range near {
					d[i] += n
					pairs += n
				}
			}
		}
		if edge, ok := skipEdge(d, refs[k.place]); ok {
			rows = append(rows, []string{utc(k.slot), k.band, skipPlaces[k.place].name, strconv.Itoa(pairs), strconv.Itoa(edge)})
		}
	}
	return rows
}

// skipEdge divides the distances by those of the same place at noon on 40m, when
// no distance is skipped. That removes the pattern of where stations live. From the
// peak, it walks inward to the distance where the ratio falls below a third.
func skipEdge(d, ref distances) (km int, ok bool) {
	pairs := 0
	for _, n := range d {
		pairs += n
	}
	if pairs < skipMinPairs {
		return 0, false
	}
	sum3 := func(v distances, i int) (n int) {
		for _, x := range v[max(0, i-1):min(skipBins, i+2)] {
			n += x
		}
		return n
	}
	var ratio [skipBins]float64
	for i := range ratio {
		if r := sum3(ref, i); r >= skipMinRefPairs {
			ratio[i] = float64(sum3(d, i)) / float64(r)
		}
	}
	peak := skipFirstBin
	for i := skipFirstBin; i <= skipLastBin; i++ {
		if ratio[i] > ratio[peak] {
			peak = i
		}
	}
	if ratio[peak] == 0 {
		return 0, false
	}
	for i := peak; i > skipFirstBin; i-- {
		if ratio[i] < ratio[peak]*skipEdgeShare {
			return (i + 1) * skipBinKm, true
		}
	}
	return 0, true
}

func utc(slot int64) string {
	return time.Unix(slot*slotSec, 0).UTC().Format("2006-01-02T15:04Z")
}
