package main

import (
	"cmp"
	"math"
	"slices"
	"strconv"
)

// A sporadic E opening: small dense clouds at a height of about 100 km reflect
// 6m and 10m for minutes or hours, over 500 to 2,400 km in one hop.
const (
	openingLocalKm    = 200 // up to here the signal needs no ionosphere
	openingFromKm     = 500
	openingToKm       = 2400
	openingMinHop     = 0.6 // share of the one-hop distances among all beyond openingLocalKm
	openingMinMedian  = 900
	openingLatStep    = 5
	openingLonStep    = 10
	openingMaxGap     = 2 // slots: at most one quarter hour is missing between two parts
	openingMinSlots   = 2
	openingMinShared  = 0.5 // share of the quarter hours that both halves of the receivers find
	openingHalvesOfRx = 2
)

// openingMaxMedianKm: 10m can also open through the F2 layer at the longer
// distances, so its limit is lower.
var openingMaxMedianKm = map[string]float64{"6m": 2200, "10m": 1800}

// openingLimits are the smallest counts of one box in a quarter hour, and of a
// whole opening.
type openingLimits struct{ stations, squares, reports float64 }

var (
	allReceivers  = openingLimits{stations: 10, squares: 6, reports: 100}
	halfReceivers = openingLimits{stations: 5, squares: 3, reports: 50}
)

// box is a field of path midpoints in one quarter hour.
type box struct {
	slot     int64
	lat, lon int
}

type openingCounter struct{ reports map[string]map[box][]report }

func newOpeningCounter() *openingCounter {
	return &openingCounter{reports: map[string]map[box][]report{"6m": {}, "10m": {}}}
}

func (c *openingCounter) add(r report) {
	boxes := c.reports[r.band]
	if boxes == nil || r.km <= openingLocalKm {
		return
	}
	floor := func(v float64, step int) int { return int(math.Floor(v/float64(step))) * step }
	b := box{r.slot, floor(r.lat, openingLatStep), floor(r.lon, openingLonStep)}
	boxes[b] = append(boxes[b], r)
}

var openingHeader = []string{"start_utc", "end_utc", "band", "proven", "both_halves", "reports", "senders", "receivers", "median_km", "lat_from", "lat_to", "lon_from", "lon_to"}

// rows lists the openings of each band in time order. An opening is proven when
// two separate halves of the receivers both find it.
func (c *openingCounter) rows() [][]string {
	var rows [][]string
	for _, band := range []string{"6m", "10m"} {
		boxes := c.reports[band]
		var half [openingHalvesOfRx]map[box]bool
		for h := range half {
			half[h] = map[box]bool{}
			part := map[box][]report{}
			for b, rs := range boxes {
				for _, r := range rs {
					if r.receiver%openingHalvesOfRx == uint64(h) {
						part[b] = append(part[b], r)
					}
				}
			}
			for _, o := range findOpenings(part, band, halfReceivers) {
				for _, b := range o.boxes {
					half[h][b] = true
				}
			}
		}
		for _, o := range findOpenings(boxes, band, allReceivers) {
			rows = append(rows, o.row(band, o.shared(half)))
		}
	}
	return rows
}

type opening struct {
	boxes   []box
	reports []report
}

// findOpenings joins touching boxes that pass the tests.
func findOpenings(boxes map[box][]report, band string, limit openingLimits) []opening {
	good := map[box][]report{}
	for b, rs := range boxes {
		if hop := oneHop(rs, band, limit); hop != nil {
			good[b] = hop
		}
	}
	order := make([]box, 0, len(good))
	for b := range good {
		order = append(order, b)
	}
	slices.SortFunc(order, func(a, b box) int {
		return cmp.Or(cmp.Compare(a.slot, b.slot), cmp.Compare(a.lat, b.lat), cmp.Compare(a.lon, b.lon))
	})
	var found []opening
	seen := map[box]bool{}
	for _, first := range order {
		if seen[first] {
			continue
		}
		seen[first] = true
		var o opening
		for queue := []box{first}; len(queue) > 0; {
			b := queue[0]
			queue = queue[1:]
			o.boxes = append(o.boxes, b)
			o.reports = append(o.reports, good[b]...)
			for ds := int64(-openingMaxGap); ds <= openingMaxGap; ds++ {
				for _, dlat := range []int{-openingLatStep, 0, openingLatStep} {
					for _, dlon := range []int{-openingLonStep, 0, openingLonStep} {
						near := box{b.slot + ds, b.lat + dlat, wrapLon(b.lon + dlon)}
						if good[near] != nil && !seen[near] {
							seen[near] = true
							queue = append(queue, near)
						}
					}
				}
			}
		}
		if len(o.slots()) >= openingMinSlots && float64(len(o.reports)) >= limit.reports {
			found = append(found, o)
		}
	}
	return found
}

func wrapLon(lon int) int { return (lon+540)%360 - 180 }

// oneHop returns the one-hop reports of a box, or nil when they are too few, come
// from too few places, or do not have the shape of sporadic E.
func oneHop(rs []report, band string, limit openingLimits) []report {
	var hop []report
	senders, squares, receivers := map[uint64]bool{}, map[string]bool{}, map[uint64]int{}
	most := 0
	for _, r := range rs {
		if r.km < openingFromKm || r.km > openingToKm {
			continue
		}
		hop = append(hop, r)
		senders[r.sender], squares[r.senderSquare] = true, true
		receivers[r.receiver]++
		most = max(most, receivers[r.receiver])
	}
	if float64(len(senders)) < limit.stations || float64(len(receivers)) < limit.stations || float64(len(squares)) < limit.squares ||
		most*2 > len(hop) || float64(len(hop)) < openingMinHop*float64(len(rs)) {
		return nil
	}
	if m := medianKm(hop); m < openingMinMedian || m > openingMaxMedianKm[band] {
		return nil
	}
	return hop
}

func medianKm(rs []report) float64 {
	km := make([]float64, len(rs))
	for i, r := range rs {
		km[i] = r.km
	}
	slices.Sort(km)
	return (km[(len(km)-1)/2] + km[len(km)/2]) / 2
}

func (o opening) slots() map[int64]bool {
	s := map[int64]bool{}
	for _, b := range o.boxes {
		s[b.slot] = true
	}
	return s
}

// shared is the share of the quarter hours that every half of the receivers also
// finds, in one of the fields of the opening.
func (o opening) shared(half [openingHalvesOfRx]map[box]bool) float64 {
	type field struct{ lat, lon int }
	fields := map[field]bool{}
	for _, b := range o.boxes {
		fields[field{b.lat, b.lon}] = true
	}
	slots, both := o.slots(), 0
	for s := range slots {
		n := 0
		for _, h := range half {
			for f := range fields {
				if h[box{s, f.lat, f.lon}] {
					n++
					break
				}
			}
		}
		if n == len(half) {
			both++
		}
	}
	return float64(both) / float64(len(slots))
}

func (o opening) row(band string, shared float64) []string {
	senders, receivers := map[uint64]bool{}, map[uint64]bool{}
	for _, r := range o.reports {
		senders[r.sender], receivers[r.receiver] = true, true
	}
	lo, hi := o.boxes[0], o.boxes[0]
	for _, b := range o.boxes {
		lo = box{min(lo.slot, b.slot), min(lo.lat, b.lat), min(lo.lon, b.lon)}
		hi = box{max(hi.slot, b.slot), max(hi.lat, b.lat), max(hi.lon, b.lon)}
	}
	n := strconv.Itoa
	return []string{utc(lo.slot), utc(hi.slot + 1), band, strconv.FormatBool(shared >= openingMinShared), strconv.FormatFloat(shared, 'f', 2, 64),
		n(len(o.reports)), n(len(senders)), n(len(receivers)), n(int(math.Round(medianKm(o.reports)))),
		n(lo.lat), n(hi.lat + openingLatStep), n(lo.lon), n(hi.lon + openingLonStep)}
}
