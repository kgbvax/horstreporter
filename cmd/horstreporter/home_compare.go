package main

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"horstreporter/internal/maidenhead"
	"horstreporter/internal/region"
)

// home_compare.go: GET /api/home_compare?qth=<current>&home=<home>, the data
// behind the "vs Home" view of the Conditions dock. It returns the normal day
// (fromHereDayCurves: mean reports per 30-minute UTC slot over the last 28
// complete days) of two equal-size areas for every HF band and region. Unlike
// prop_intel/v2 it keeps the paths that are quiet right now. The browser
// compares the two (static/home-compare.js), so a change of the time of day
// needs no request.

const (
	// homeCompareRadius is the fixed area radius of both places (5×5 squares):
	// the adaptive live area could give two different sizes.
	homeCompareRadius = 2
	// homeCompareWait is how long one request waits for both areas. A slower
	// (cold) query goes on in the background and the client asks again.
	homeCompareWait = 2 * time.Second
	kmPerDegree     = 111.2
)

type homeComparePlace struct {
	QTH         string  `json:"qth"`
	Grid4       string  `json:"grid4"`
	Approximate bool    `json:"approximate"`
	Radius      int     `json:"radius"`
	Squares     int     `json:"squares"`
	Lat         float64 `json:"lat"`
	Lng         float64 `json:"lng"`
	WidthKm     int     `json:"width_km"`
	HeightKm    int     `json:"height_km"`
}

type homeComparePath struct {
	Band   string    `json:"band"`
	Region string    `json:"region"`
	Here   []float64 `json:"here"`
	Home   []float64 `json:"home"`
}

type homeCompareResponse struct {
	Pending     bool             `json:"pending"`
	Day         string           `json:"day"` // UTC day the reference period ends before
	NormalDays  int              `json:"normal_days"`
	SlotMinutes int              `json:"slot_minutes"`
	Here        homeComparePlace `json:"here"`
	Home        homeComparePlace `json:"home"`
	// CoveredDays is, per slot, how many reference days had PSKReporter ingest.
	// A slot without coverage reads 0 in the curves, which is not silence.
	CoveredDays []int             `json:"covered_days,omitempty"`
	Paths       []homeComparePath `json:"paths,omitempty"`
}

// homeCompareError tells the client which of the two places failed and why.
type homeCompareError struct {
	Error  string `json:"error"`
	Place  string `json:"place,omitempty"`  // "qth" | "home"
	Reason string `json:"reason,omitempty"` // "invalid" | "not_found" | "same_place"
}

func writeHomeCompareError(w http.ResponseWriter, status int, e homeCompareError) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(e)
}

// homeCompareSquares is the 5×5 block around a square. It wraps at the 180°
// meridian (maidenhead.SquaresWithinRings clips there), so that a place in Fiji
// or New Zealand is not compared with fewer squares. Rows beyond a pole do not
// exist.
func homeCompareSquares(grid4 string) []string {
	cx, cy, ok := maidenhead.SquareXY(grid4)
	if !ok {
		return nil
	}
	var out []string
	for dx := -homeCompareRadius; dx <= homeCompareRadius; dx++ {
		for dy := -homeCompareRadius; dy <= homeCompareRadius; dy++ {
			if y := cy + dy; y >= 0 && y < 180 {
				out = append(out, maidenhead.SquareXYToLocator((cx+dx+180)%180, y))
			}
		}
	}
	return out
}

func newHomeComparePlace(qth string, a almanacArea, squares int) homeComparePlace {
	lat, lng := maidenhead.ToLatLng(a.Grid4)
	side := float64(2*homeCompareRadius + 1)
	round10 := func(km float64) int { return int(math.Round(km/10)) * 10 }
	return homeComparePlace{
		QTH: qth, Grid4: a.Grid4, Approximate: a.Approximate(),
		Radius: homeCompareRadius, Squares: squares, Lat: lat, Lng: lng,
		WidthKm:  round10(side * 2 * kmPerDegree * math.Cos(lat*math.Pi/180)),
		HeightKm: round10(side * kmPerDegree),
	}
}

func homeCompareHandler(w http.ResponseWriter, r *http.Request) {
	var areas [2]almanacArea
	var qths [2]string
	for i, place := range [2]string{"qth", "home"} {
		qths[i] = normalizeQTHToken(r.URL.Query().Get(place))
		area, err := dxBaseline.resolveAlmanacArea(qths[i])
		switch {
		case errors.Is(err, errAlmanacUnresolved):
			writeHomeCompareError(w, http.StatusNotFound, homeCompareError{Error: err.Error(), Place: place, Reason: "not_found"})
			return
		case errors.Is(err, errAlmanacInvalidQTH):
			writeHomeCompareError(w, http.StatusBadRequest, homeCompareError{Error: err.Error(), Place: place, Reason: "invalid"})
			return
		case err != nil:
			writeHomeCompareError(w, http.StatusInternalServerError, homeCompareError{Error: "qth resolution failed", Place: place})
			return
		}
		areas[i] = area
	}
	if strings.EqualFold(areas[0].Grid4, areas[1].Grid4) {
		writeHomeCompareError(w, http.StatusBadRequest, homeCompareError{Error: "qth and home are in the same grid square", Reason: "same_place"})
		return
	}

	// One clock for both places, so that they share the reference period.
	now := time.Now().Unix()
	var entries [2]*asyncEntry[fromHereDaySums]
	var places [2]homeComparePlace
	for i, a := range areas {
		grids := homeCompareSquares(a.Grid4)
		places[i] = newHomeComparePlace(qths[i], a, len(grids))
		if entries[i] = fromHereDayEntry(grids, now); entries[i] == nil {
			writeHomeCompareError(w, http.StatusServiceUnavailable, homeCompareError{Error: "no baseline data (no Postgres)"})
			return
		}
	}

	deadline := time.Now().Add(homeCompareWait)
	pending := false
	for _, e := range entries {
		if e.wait(time.Until(deadline)) {
			continue
		}
		if e.failed() {
			// The cache keeps a failure this long, so an earlier retry is useless.
			w.Header().Set("Retry-After", "60")
			writeHomeCompareError(w, http.StatusServiceUnavailable, homeCompareError{Error: "baseline data temporarily unavailable"})
			return
		}
		pending = true
	}

	resp := homeCompareResponse{
		Pending:     pending,
		Day:         time.Unix(now, 0).UTC().Format(time.DateOnly),
		NormalDays:  fromHereNormalDays,
		SlotMinutes: 24 * 60 / almanacSeasonSlotsPerDay,
		Here:        places[0],
		Home:        places[1],
	}
	if pending {
		body, err := json.Marshal(resp)
		if err != nil {
			http.Error(w, "encode error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		// The client polls the same URL: a cached "pending" would stall it.
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(body)
		return
	}
	resp.CoveredDays, resp.Paths = homeComparePaths(entries[0].val, entries[1].val)
	writeAlmanacJSON(w, resp)
}

// homeComparePaths pairs the day curves of both places over the HF bands and
// valid regions. A path that one place lacks reads 0 there; a path that both
// lack is left out.
func homeComparePaths(here, home fromHereDaySums) ([]int, []homeComparePath) {
	covered := make([]int, almanacSeasonSlotsPerDay)
	for s := range covered {
		// The same ingest feeds both; the lower count is the safe one if a
		// repair ran between the two reads.
		covered[s] = min(here.covered[s], home.covered[s])
	}
	a := computeFromHereDayCurves(here.sums, here.covered).ByCell
	b := computeFromHereDayCurves(home.sums, home.covered).ByCell
	paths := []homeComparePath{}
	for _, band := range almanacInScopeBands {
		for _, reg := range region.AllRegions() {
			key := propIntelCellKey{band: band, region: string(reg)}
			ca, cb := a[key], b[key]
			if ca == nil && cb == nil {
				continue
			}
			if ca == nil {
				ca = make([]float64, almanacSeasonSlotsPerDay)
			}
			if cb == nil {
				cb = make([]float64, almanacSeasonSlotsPerDay)
			}
			paths = append(paths, homeComparePath{Band: band, Region: string(reg), Here: ca, Home: cb})
		}
	}
	return covered, paths
}
