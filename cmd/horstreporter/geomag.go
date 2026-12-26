package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
)

// Planetary magnetic index, polled from GFZ Potsdam (CC BY 4.0) and kept in
// memory. geomag_store.go keeps the Kp history in Postgres. Kp covers three hours and is published after they end; Hp30 is the
// half-hour index on the same scale and stands in for the hours that Kp does
// not cover yet. The first poll loads more than a day, so the storm state is
// complete right after a start.

const (
	geomagSource        = "GFZ Potsdam"
	geomagPollInterval  = 10 * time.Minute
	geomagHistorySec    = 30 * 3600
	geomagStormWindow   = 24 * 3600
	geomagMaxAgeSec     = 6 * 3600 // no successful poll for this long: index not available
	geomagKpSec         = 3 * 3600
	geomagHp30Sec       = 1800
	geomagMaxBody       = 1 << 20
	geomagStormMinValue = 4.66 // Kp "5-" is published as 4.667
)

// geomagURL is a package variable so that tests can point it at a fake.
var geomagURL = "https://kp.gfz.de/app/json/"

type geomagSample struct {
	Start      int64
	Value      float64
	Definitive bool // Kp only: GFZ no longer corrects the value
}

type geomagSeries struct {
	Kp, Hp30  []geomagSample
	FetchedAt int64
}

// geomagLatest is the last good poll, nil before the first one.
var geomagLatest atomic.Pointer[geomagSeries]

// geomagStorm is the storm state at one moment. Value, From and To describe the
// strongest interval at storm level in the last 24 hours.
type geomagStorm struct {
	Available bool    `json:"available"`
	Active    bool    `json:"active"`
	Index     string  `json:"index,omitempty"` // "Kp" | "Hp30"
	Value     float64 `json:"value,omitempty"`
	From      int64   `json:"from,omitempty"`
	To        int64   `json:"to,omitempty"`
	Until     int64   `json:"until,omitempty"` // when the state ends if no new interval reaches storm level
	Source    string  `json:"source,omitempty"`
}

// stormAt decides the storm state. An interval counts while its end is less
// than 24 hours ago. GFZ publishes a preliminary Kp for the interval that still
// runs and corrects it until the end: at storm level it counts at once, below
// it Hp30 still decides. A complete Kp interval decides for its three hours.
func (g *geomagSeries) stormAt(now int64) geomagStorm {
	if g == nil || now-g.FetchedAt > geomagMaxAgeSec || len(g.Kp) == 0 {
		return geomagStorm{}
	}
	out := geomagStorm{Available: true}
	var peak float64 // unrounded out.Value
	take := func(index string, s geomagSample, length int64) {
		if s.Value < geomagStormMinValue || s.Start > now || s.Start+length <= now-geomagStormWindow {
			return
		}
		out.Until = max(out.Until, s.Start+length+geomagStormWindow)
		if s.Value <= peak {
			return
		}
		peak = s.Value
		out.Active, out.Index, out.Value, out.Source = true, index, r1(s.Value), geomagSource
		out.From, out.To = s.Start, min(s.Start+length, now)
	}
	var kpEnd int64
	for _, s := range g.Kp {
		take("Kp", s, geomagKpSec)
		if end := s.Start + geomagKpSec; end <= now {
			kpEnd = max(kpEnd, end)
		}
	}
	for _, s := range g.Hp30 {
		if s.Start >= kpEnd {
			take("Hp30", s, geomagHp30Sec)
		}
	}
	return out
}

// fetchGeomagIndex reads the intervals that start from from to to.
func fetchGeomagIndex(client *http.Client, index string, from, to int64) ([]geomagSample, error) {
	const layout = "2006-01-02T15:04:05Z"
	q := url.Values{
		"start": {time.Unix(from, 0).UTC().Format(layout)},
		"end":   {time.Unix(to, 0).UTC().Format(layout)},
		"index": {index},
	}
	resp, err := client.Get(geomagURL + "?" + q.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", index, resp.StatusCode)
	}
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(resp.Body, geomagMaxBody)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("%s: %w", index, err)
	}
	var times []time.Time
	var values []*float64
	if err := json.Unmarshal(raw["datetime"], &times); err != nil {
		return nil, fmt.Errorf("%s times: %w", index, err)
	}
	if err := json.Unmarshal(raw[index], &values); err != nil {
		return nil, fmt.Errorf("%s values: %w", index, err)
	}
	if len(times) != len(values) {
		return nil, fmt.Errorf("%s: %d times for %d values", index, len(times), len(values))
	}
	// Kp only: "def" or "pre" (preliminary). Without it no value is definitive.
	var status []string
	if raw["status"] != nil {
		if err := json.Unmarshal(raw["status"], &status); err != nil {
			return nil, fmt.Errorf("%s status: %w", index, err)
		}
	}
	out := make([]geomagSample, 0, len(values))
	for i, v := range values {
		// A missing value arrives as null or as a negative filler.
		if v != nil && *v >= 0 && *v <= 15 {
			out = append(out, geomagSample{Start: times[i].Unix(), Value: *v, Definitive: i < len(status) && status[i] == "def"})
		}
	}
	return out, nil
}

// pollGeomag replaces the series when Kp arrives. If only Hp30 fails, its old
// values stay: a storm that only Hp30 shows must not end with one bad read.
func pollGeomag(client *http.Client, now int64) error {
	kp, err := fetchGeomagIndex(client, "Kp", now-geomagHistorySec, now)
	if err != nil {
		return err
	}
	if len(kp) == 0 {
		return fmt.Errorf("Kp: no values")
	}
	hp, err := fetchGeomagIndex(client, "Hp30", now-geomagHistorySec, now)
	if old := geomagLatest.Load(); err != nil && old != nil {
		hp = old.Hp30
	}
	geomagLatest.Store(&geomagSeries{Kp: kp, Hp30: hp, FetchedAt: now})
	return err
}

func runGeomagPoller() {
	client := &http.Client{Timeout: 20 * time.Second}
	for {
		if err := pollGeomag(client, time.Now().Unix()); err != nil {
			logInfo("Magnetic index poll failed: %v", err)
		}
		if geomagLatest.Load() == nil {
			time.Sleep(time.Minute) // no value yet: do not wait for the full interval
			continue
		}
		time.Sleep(geomagPollInterval)
	}
}
