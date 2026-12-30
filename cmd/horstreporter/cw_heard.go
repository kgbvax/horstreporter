package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"horstreporter/internal/maidenhead"
)

// cw_heard.go serves GET /api/cw_heard: for each asked CW station, do RBN
// receivers near the operator report it, or only receivers far away? It is the
// one place that decides this, so that a client (logotter) does not conclude
// "far away" from a missing answer. The reports come from rbn_heard.go.

const (
	// cwHeardVersion rises when the meaning of a field changes.
	cwHeardVersion  = 1
	cwHeardMaxCalls = 200

	// cwMinActive is how many receiver stations the near area needs before
	// their silence says something.
	cwMinActive = 3

	cwNear    = "near"
	cwFarOnly = "far_only"
	cwUnknown = "unknown"

	cwReasonIncomplete   = "data_incomplete"
	cwReasonNoReport     = "no_report"
	cwReasonFewReceivers = "too_few_receivers"
)

// cwNearRadiiKm are the sizes of the near area.
var cwNearRadiiKm = []int{500, 750, 1000}

// cwHeardBand is the near area on one band.
type cwHeardBand struct {
	Band     string `json:"band"`
	RadiusKm int    `json:"radius_km"`
	// ActiveReceivers counts the stations with a receiver in the area that is
	// online and covers the band.
	ActiveReceivers int `json:"active_receivers"`
}

// cwHeardNear is what the receivers in the near area report about a station.
type cwHeardNear struct {
	Receivers int `json:"receivers"`
	// The figures are over the best report of each receiver station.
	MedianSNRDb int `json:"median_snr_db"`
	BestSNRDb   int `json:"best_snr_db"`
	NearestKm   int `json:"nearest_km"`
}

type cwHeardStation struct {
	Call       string `json:"call"`
	Band       string `json:"band"`
	Audibility string `json:"audibility"`
	// Reason says why the audibility is unknown, else "".
	Reason string `json:"reason"`
	// HeardCalls are the forms of the call that were heard, near or far.
	HeardCalls []string `json:"heard_calls"`
	// AgeSec is the age of the newest near report. Without a near report it is
	// the age of the newest report, and null without any report.
	AgeSec *int64       `json:"age_s"`
	Near   *cwHeardNear `json:"near"`
}

type cwHeardResponse struct {
	Version       int              `json:"version"`
	GeneratedAt   int64            `json:"generated_at"`
	QTH           string           `json:"qth"`
	WindowMinutes int              `json:"window_minutes"`
	DataComplete  bool             `json:"data_complete"`
	Bands         []cwHeardBand    `json:"bands"`
	Stations      []cwHeardStation `json:"stations"`
}

// cwNearArea returns the smallest area with at least three active receiver
// stations, and how many it has. activeKm has one distance for each active
// station. Without such an area it is the largest one.
func cwNearArea(activeKm []float64) (radiusKm, active int) {
	for _, radiusKm = range cwNearRadiiKm {
		active = 0
		for _, km := range activeKm {
			if km <= float64(radiusKm) {
				active++
			}
		}
		if active >= cwMinActive {
			break
		}
	}
	return radiusKm, active
}

// cwAudibility decides how a station is heard. reportKm has the distance of
// each receiver that reported it. A near report is right in each case. "Only
// far away" needs proof: enough active receivers near the operator, and no
// missing report.
func cwAudibility(reportKm []float64, radiusKm, active int, complete bool) (audibility, reason string) {
	switch {
	case slices.ContainsFunc(reportKm, func(km float64) bool { return km <= float64(radiusKm) }):
		return cwNear, ""
	case !complete:
		return cwUnknown, cwReasonIncomplete
	case len(reportKm) == 0:
		return cwUnknown, cwReasonNoReport
	case active < cwMinActive:
		return cwUnknown, cwReasonFewReceivers
	}
	return cwFarOnly, ""
}

// cwHeardReq is one validated entry of the calls parameter.
type cwHeardReq struct{ call, band string }

// parseCWHeardQuery reads qth and calls. The operator's locator must have four
// or six characters. A callsign is refused: it gives only the centre of a
// country, which is too rough for an area of 500 km.
func parseCWHeardQuery(r *http.Request) (qth string, reqs []cwHeardReq, err error) {
	q := r.URL.Query()
	qth = strings.ToUpper(strings.TrimSpace(q.Get("qth")))
	if qth == "" {
		return "", nil, chaseInputErrorf("qth is required: the operator's Maidenhead locator, for example JO32 or JO32kl")
	}
	if maidenhead.Normalize(qth) != qth {
		return "", nil, chaseInputErrorf("qth %q is not a Maidenhead locator with four or six characters, for example JO32 or JO32kl", qth)
	}
	entries := 0
	for _, e := range strings.Split(strings.Join(q["calls"], ","), ",") {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		if entries++; entries > cwHeardMaxCalls {
			return "", nil, chaseInputErrorf("at most %d calls per request: split the list", cwHeardMaxCalls)
		}
		call, band, _ := strings.Cut(e, ":")
		req := cwHeardReq{strings.ToUpper(strings.TrimSpace(call)), normBandArg(band)}
		if req.call == "" || req.band == "" || strings.Contains(req.band, ":") {
			return "", nil, chaseInputErrorf("entry %q: use CALL:band, for example K1ABC:20m", e)
		}
		if !slices.Contains(cwHeardBands, req.band) {
			return "", nil, chaseInputErrorf("unknown band %q for %s; use one of %s", req.band, req.call, strings.Join(cwHeardBands, ", "))
		}
		if !slices.Contains(reqs, req) {
			reqs = append(reqs, req)
		}
	}
	if len(reqs) == 0 {
		return "", nil, chaseInputErrorf("calls is required: at least one entry CALL:band, for example K1ABC:20m")
	}
	return qth, reqs, nil
}

// cwHeardHandler serves GET /api/cw_heard.
func cwHeardHandler(w http.ResponseWriter, r *http.Request) {
	qth, reqs, err := parseCWHeardQuery(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	now := time.Now().Unix()
	resp := rbnHeard.answer(qth, reqs, now)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	json.NewEncoder(w).Encode(resp)
}

// answer builds the response from the index alone, without hub.history.
func (x *rbnHeardIndex) answer(qth string, reqs []cwHeardReq, now int64) *cwHeardResponse {
	x.mu.RLock()
	defer x.mu.RUnlock()

	resp := &cwHeardResponse{Version: cwHeardVersion, GeneratedAt: now, QTH: qth,
		WindowMinutes: rbnHeardWindowSec / 60, DataComplete: x.completeLocked(now),
		Stations: make([]cwHeardStation, 0, len(reqs))}

	// A receiver without a known place is neither near nor far.
	lat, lon := maidenhead.ToLatLng(qth)
	km := make(map[*rbnReceiver]float64, len(x.receivers))
	for _, rx := range x.receivers {
		if loc := rx.locator(); loc != "" {
			rxLat, rxLon := maidenhead.ToLatLng(loc)
			km[rx] = haversineKm(lat, lon, rxLat, rxLon)
		}
	}

	areas := make(map[string]cwHeardBand)
	for _, req := range reqs {
		if _, ok := areas[req.band]; !ok {
			a := cwHeardBand{Band: req.band}
			a.RadiusKm, a.ActiveReceivers = cwNearArea(activeStationsKm(km, req.band, now))
			areas[req.band] = a
			resp.Bands = append(resp.Bands, a)
		}
	}

	found := x.freshReportsLocked(reqs, now)
	for _, req := range reqs {
		resp.Stations = append(resp.Stations, cwStationAnswer(req, found[req], km, areas[req.band], resp.DataComplete, now))
	}
	return resp
}

// activeStationsKm has one distance for each station with a receiver that is
// active on the band: online, and it covers the band. Several receivers of one
// call are one station, at the distance of the nearest.
func activeStationsKm(km map[*rbnReceiver]float64, band string, now int64) []float64 {
	stations := make(map[string]float64)
	for rx, d := range km {
		if !rx.covers(band, now) || !rx.online(now) {
			continue
		}
		base := skimmerBaseCall(rx.call)
		if old, ok := stations[base]; !ok || d < old {
			stations[base] = d
		}
	}
	out := make([]float64, 0, len(stations))
	for _, d := range stations {
		out = append(out, d)
	}
	return out
}

// freshReportsLocked returns the reports of the last 30 minutes for each entry.
// The reports of all forms of a call that share one row of the chase queue
// count together. Without such a report, the forms with a prefix count
// ("DL/W1AW" for "W1AW").
func (x *rbnHeardIndex) freshReportsLocked(reqs []cwHeardReq, now int64) map[cwHeardReq][]*rbnHeardReport {
	fresh := func(key rbnHeardKey) (out []*rbnHeardReport) {
		for _, el := range x.stations[key] {
			if r := el.Value.(*rbnHeardReport); r.seen >= now-rbnHeardWindowSec {
				out = append(out, r)
			}
		}
		return out
	}
	found := make(map[cwHeardReq][]*rbnHeardReport, len(reqs))
	missing := make(map[rbnHeardKey][]cwHeardReq)
	for _, req := range reqs {
		key := rbnHeardKey{cwRowCall(req.call), req.band}
		if found[req] = fresh(key); len(found[req]) == 0 {
			missing[key] = append(missing[key], req)
		}
	}
	if len(missing) == 0 {
		return found
	}
	for key := range x.stations {
		i := strings.LastIndexByte(key.row, '/')
		if i < 0 {
			continue
		}
		for _, req := range missing[rbnHeardKey{key.row[i+1:], key.band}] {
			found[req] = append(found[req], fresh(key)...)
		}
	}
	return found
}

// cwStationAnswer judges one station from its reports.
func cwStationAnswer(req cwHeardReq, reports []*rbnHeardReport, km map[*rbnReceiver]float64, area cwHeardBand, complete bool, now int64) cwHeardStation {
	s := cwHeardStation{Call: req.call, Band: req.band, HeardCalls: []string{}}
	var reportKm []float64
	var newest, newestNear int64
	nearest := 0.0
	bestSNR := make(map[string]int) // near receiver station -> its best report
	for _, r := range reports {
		d, ok := km[r.rx]
		if !ok {
			continue
		}
		reportKm = append(reportKm, d)
		newest = max(newest, r.seen)
		if !slices.Contains(s.HeardCalls, r.call) {
			s.HeardCalls = append(s.HeardCalls, r.call)
		}
		if d > float64(area.RadiusKm) {
			continue
		}
		newestNear = max(newestNear, r.seen)
		if len(bestSNR) == 0 || d < nearest {
			nearest = d
		}
		base := skimmerBaseCall(r.rx.call)
		if old, ok := bestSNR[base]; !ok || r.snr > old {
			bestSNR[base] = r.snr
		}
	}
	slices.Sort(s.HeardCalls)
	s.Audibility, s.Reason = cwAudibility(reportKm, area.RadiusKm, area.ActiveReceivers, complete)
	if len(bestSNR) > 0 {
		newest = newestNear
		snrs := make([]int, 0, len(bestSNR))
		for _, snr := range bestSNR {
			snrs = append(snrs, snr)
		}
		s.Near = &cwHeardNear{Receivers: len(snrs), MedianSNRDb: medianInt(snrs), BestSNRDb: slices.Max(snrs),
			NearestKm: int(nearest + 0.5)}
	}
	if newest > 0 {
		age := max(0, now-newest)
		s.AgeSec = &age
	}
	return s
}
