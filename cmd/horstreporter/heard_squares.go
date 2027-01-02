package main

// heard_squares.go — GET /api/heard_squares: the PSKReporter reports of the
// operator's area, counted per far-end grid square and band. It is the data of
// the map styles Grid and Active area without the single reports, for a client
// that draws its own map (logotter). The reports are the ones that /api/stream
// sends for the same parameters, so a square here equals a square on the page.

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"horstreporter/internal/maidenhead"
)

const (
	defaultHeardSquaresMinutes = 15
	maxHeardSquaresMinutes     = 60
	// heardSquaresCacheTTL keeps an answer for clients that poll the same area.
	heardSquaresCacheTTL        = 10 * time.Second
	heardSquaresCacheMaxEntries = 128
)

// heardSquareBand is one band of a square.
type heardSquareBand struct {
	Band    string `json:"band"`
	Reports int    `json:"reports"`
	// HeardUs is how many of the reports come from the square about a station
	// in the area. The others are reports from the area about the square.
	HeardUs int `json:"heard_us"`
	BestSNR int `json:"best_snr"`
	// Weight is the sum of sqrt(reports) over the exact far-end locations in
	// the square: the kernel weight of static/active-area.js aggregateSpots.
	Weight float64 `json:"weight"`
}

type heardSquare struct {
	Square string `json:"square"`
	// Score is the mean SNR of the strongest quarter of the reports on all
	// bands of the answer (static/utils.js topQuartileMean).
	Score float64 `json:"score"`
	// Bands has the band with the most reports first.
	Bands []heardSquareBand `json:"bands"`
}

type heardSquaresResponse struct {
	GeneratedAt int64  `json:"generated_at"`
	QTH         string `json:"qth"`
	// Now is the end of the report window: generated_at, or earlier by
	// FeedLagSeconds while the PSKReporter feed runs late (feed_lag.go).
	Now            int64         `json:"now"`
	FeedLagSeconds int64         `json:"feed_lag_seconds"`
	WindowMinutes  int           `json:"window_minutes"`
	Area           *liveArea     `json:"area,omitempty"`
	Reports        int           `json:"reports"`
	Squares        []heardSquare `json:"squares"`
	// Activity is present with active=1.
	Activity *heardActivity `json:"activity,omitempty"`
}

// heardActivity says where stations could have made a report: the stations that
// PSKReporter reports name in the newest 30 minutes, as sender or receiver.
// A block without a report proves something only if both ends were active.
type heardActivity struct {
	// Known is false while the feed is late or reports are missing. Near and
	// Blocks are then empty.
	Known bool `json:"known"`
	// Near counts the stations in the area, per band.
	Near map[string]int `json:"near"`
	// Blocks counts the stations per 6x6 block, named by its anchor square.
	Blocks map[string]map[string]int `json:"blocks"`
}

// heardSquaresHandler serves GET /api/heard_squares. The parameters are those
// of /api/stream, without the sources: only PSKReporter reports count, because
// RBN and WSPR use other SNR scales.
func heardSquaresHandler(w http.ResponseWriter, r *http.Request) {
	qth, surroundings := resolveQTHQuery(r)
	if !maidenhead.IsLocator(qth) {
		http.Error(w, "qth must be a Maidenhead locator", http.StatusBadRequest)
		return
	}
	minutes := defaultHeardSquaresMinutes
	if m, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("minutes"))); err == nil && m > 0 {
		minutes = min(m, maxHeardSquaresMinutes)
	}
	filter := newStreamClientFilter(r)
	wall := time.Now().Unix()
	area := liveAreaForRequest(r, qth, surroundings, wall)

	active := r.URL.Query().Get("active") == "1"
	key := heardSquaresKey(qth, surroundings, minutes, area, filter)
	if active {
		key += "|active"
	}
	body, ok := heardSquaresAnswers.get(key, wall)
	if !ok {
		now, lag, _ := evalNowFor(wall, minutes)
		// The view starts early enough for the shifted window.
		hist, release := snapshotHubHistoryWindow(now, minutes)
		squares, reports := countHeardSquares(hist, qth, surroundings, area, filter, now-int64(minutes)*60, now)
		release()
		resp := heardSquaresResponse{
			GeneratedAt: wall, QTH: qth, Now: now, FeedLagSeconds: lag, WindowMinutes: minutes,
			Area: area, Reports: reports, Squares: squares,
		}
		if active {
			activity, _ := currentRegionActivity(wall)
			resp.Activity = countHeardActivity(activity, cellReasonArea(qth, surroundings, area), filter)
		}
		var err error
		body, err = json.Marshal(resp)
		if err != nil {
			http.Error(w, "encoding failed", http.StatusInternalServerError)
			return
		}
		heardSquaresAnswers.put(key, wall, body)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Write(body)
}

// countHeardActivity counts the stations of the shared walk in the area and per
// 6x6 block. A station with two locators counts once per place.
func countHeardActivity(a *regionActivity, area *liveArea, filter streamClientFilter) *heardActivity {
	out := &heardActivity{Near: map[string]int{}, Blocks: map[string]map[string]int{}}
	if a == nil || area == nil {
		return out
	}
	out.Known = true
	wanted := func(band uint8) bool {
		_, ok := filter.enabledBands[inScopeBandNames[band]]
		return ok || len(filter.enabledBands) == 0
	}
	type stationIn struct {
		hash  uint64
		block int // -1 for the area
		band  uint8
	}
	seen := map[stationIn]struct{}{}
	first := func(k activeStationKey, block int) bool {
		s := stationIn{k.hash, block, k.band}
		_, dup := seen[s]
		seen[s] = struct{}{}
		return !dup
	}
	area.eachSquare(area.Radius, func(sq uint16) {
		for _, k := range a.pskrSquares[sq] {
			if wanted(k.band) && first(k, -1) {
				out.Near[inScopeBandNames[k.band]]++
			}
		}
	})
	for sq, stations := range a.pskrSquares {
		ax, ay := maidenhead.ClusterAnchorXY(int(sq)/180, int(sq)%180)
		anchor := ""
		for _, k := range stations {
			if !wanted(k.band) || !first(k, ax*180+ay) {
				continue
			}
			if anchor == "" {
				anchor = maidenhead.SquareXYToLocator(ax, ay)
			}
			if out.Blocks[anchor] == nil {
				out.Blocks[anchor] = map[string]int{}
			}
			out.Blocks[anchor][inScopeBandNames[k.band]]++
		}
	}
	return out
}

// countHeardSquares counts the reports of the window [cutoff, now] per far-end
// square. history is a read-only view of hub.history.
func countHeardSquares(history []MQTTMessage, qth string, surroundings bool, area *liveArea, filter streamClientFilter, cutoff, now int64) ([]heardSquare, int) {
	client := &Client{qthSet: maidenhead.QTHSquares(qth, surroundings)}
	if area != nil {
		client.areaActive = true
		client.areaX, client.areaY, client.areaRings = area.x, area.y, area.Radius
	}
	type spotKey struct {
		band     string
		lat, lng int32 // 1/1000 degree, as aggregateSpots
	}
	type squareAcc struct {
		snrs  []int
		bands map[string]*heardSquareBand
		spots map[spotKey]int
	}
	accs := make(map[string]*squareAcc)
	reports := 0
	for i := range history {
		m := &history[i]
		// The view may start a little before cutoff (ordering slack).
		if m.T < cutoff || m.T > now || sourceTypeForMessage(*m) != "mqtt" {
			continue
		}
		s, ok := matchAndCreateSpot(client, *m, now)
		if !ok || !filter.spotAllowed(s) || len(s.Locator) < 4 {
			continue
		}
		band := normalizeBand(s.Band)
		if band == "" {
			continue
		}
		reports++
		sq := s.Locator[:4]
		acc := accs[sq]
		if acc == nil {
			acc = &squareAcc{bands: map[string]*heardSquareBand{}, spots: map[spotKey]int{}}
			accs[sq] = acc
		}
		acc.snrs = append(acc.snrs, s.SNR)
		b := acc.bands[band]
		if b == nil {
			b = &heardSquareBand{Band: band, BestSNR: s.SNR}
			acc.bands[band] = b
		}
		b.Reports++
		b.BestSNR = max(b.BestSNR, s.SNR)
		// matchAndCreateSpot takes the receiver as the far end when the sender
		// is in the area.
		if strings.EqualFold(s.Locator, m.RL) {
			b.HeardUs++
		}
		acc.spots[spotKey{band, int32(math.Round(s.Lat * 1000)), int32(math.Round(s.Lng * 1000))}]++
	}

	out := make([]heardSquare, 0, len(accs))
	for sq, acc := range accs {
		for k, n := range acc.spots {
			acc.bands[k.band].Weight += math.Sqrt(float64(n))
		}
		row := heardSquare{Square: sq, Score: roundTo(topQuartileMeanSNR(acc.snrs), 10), Bands: make([]heardSquareBand, 0, len(acc.bands))}
		for _, b := range acc.bands {
			b.Weight = roundTo(b.Weight, 100)
			row.Bands = append(row.Bands, *b)
		}
		sort.Slice(row.Bands, func(i, j int) bool {
			a, b := row.Bands[i], row.Bands[j]
			if a.Reports != b.Reports {
				return a.Reports > b.Reports
			}
			return a.Band < b.Band
		})
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Square < out[j].Square })
	return out, reports
}

// topQuartileMeanSNR is the mean of the strongest quarter of snrs, at least
// one (static/utils.js topQuartileMean). It sorts snrs in place.
func topQuartileMeanSNR(snrs []int) float64 {
	if len(snrs) == 0 {
		return 0
	}
	sort.Sort(sort.Reverse(sort.IntSlice(snrs)))
	k := (len(snrs) + 3) / 4
	sum := 0
	for _, v := range snrs[:k] {
		sum += v
	}
	return float64(sum) / float64(k)
}

func roundTo(v, steps float64) float64 { return math.Round(v*steps) / steps }

func heardSquaresKey(qth string, surroundings bool, minutes int, area *liveArea, f streamClientFilter) string {
	bands := make([]string, 0, len(f.enabledBands))
	for b := range f.enabledBands {
		bands = append(bands, b)
	}
	sort.Strings(bands)
	radius := -1
	if area != nil {
		radius = area.Radius
	}
	return fmt.Sprintf("%s|%t|%d|%d|%s|%s|%d|%d", qth[:4], surroundings, minutes, radius, strings.Join(bands, ","), f.minSnrMode, f.ssbMinDb, f.cwMinDb)
}

// heardSquaresCache keeps encoded answers for heardSquaresCacheTTL.
type heardSquaresCache struct {
	mu      sync.Mutex
	entries map[string]heardSquaresEntry
}

type heardSquaresEntry struct {
	at   int64
	body []byte
}

var heardSquaresAnswers heardSquaresCache

func (c *heardSquaresCache) get(key string, now int64) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || now-e.at >= int64(heardSquaresCacheTTL/time.Second) {
		return nil, false
	}
	return e.body, true
}

func (c *heardSquaresCache) put(key string, now int64, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= heardSquaresCacheMaxEntries {
		// Every entry lives for seconds only, so a full cache starts again.
		c.entries = nil
	}
	if c.entries == nil {
		c.entries = map[string]heardSquaresEntry{}
	}
	c.entries[key] = heardSquaresEntry{at: now, body: body}
}

func (c *heardSquaresCache) reset() {
	c.mu.Lock()
	c.entries = nil
	c.mu.Unlock()
}
