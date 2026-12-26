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
// memory. geomag_store.go keeps the Kp history in Postgres. Kp covers three
// hours and is published after they end; Hp30 is the half-hour index on the same
// scale and stands in for the hours that Kp does not cover yet. Each poll loads the whole history that the storm and the
// recovery need, so both are complete right after a start.

const (
	geomagSource        = "GFZ Potsdam"
	geomagPollInterval  = 10 * time.Minute
	geomagHp30HistSec   = 30 * 3600
	geomagKpHistSec     = 16 * 86400 // a five-day recovery, its storm day and ten days of storms in a row
	geomagStormWindow   = 24 * 3600
	geomagMaxAgeSec     = 6 * 3600 // no successful poll for this long: index not available
	geomagKpSec         = 3 * 3600
	geomagHp30Sec       = 1800
	geomagMaxBody       = 1 << 20
	geomagStormMinValue = 4.66 // Kp "5-" is published as 4.667
	geomagStrongMin     = 7.66 // Kp "8-" is published as 7.667

	// How long the Atlantic paths can stay weak after a storm: measured on 104
	// storms, see the storm recovery plan in docs/plans.
	geomagRecoverySec       = 2 * 86400
	geomagStrongRecoverySec = 5 * 86400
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

// geomagRecovery is the time after a storm in which its effect can last. Value
// and Ended describe the strongest storm whose recovery still runs.
type geomagRecovery struct {
	Region    string  `json:"region"` // far end of the paths that can be weak, set per place
	Value     float64 `json:"value"`  // highest Kp of that storm
	Ended     int64   `json:"ended"`
	Until     int64   `json:"until"`                // latest end of all recoveries that run
	SignUntil int64   `json:"sign_until,omitempty"` // the same for strong storms only
	Source    string  `json:"source"`
}

// recoveryAt decides the recovery from the complete Kp intervals alone. It is
// nil while a storm is active and without a usable index. Intervals at storm
// level belong to one storm while its 24 hours still run when the next begins.
func (g *geomagSeries) recoveryAt(now int64) *geomagRecovery {
	if storm := g.stormAt(now); !storm.Available || storm.Active {
		return nil
	}
	var out geomagRecovery
	var strongest, peak float64 // unrounded: of out, and of the storm that is read
	var ended int64             // of the storm that is read
	finish := func() {
		length := int64(geomagRecoverySec)
		if peak >= geomagStrongMin {
			length = geomagStrongRecoverySec
		}
		until := ended + length
		if peak == 0 || until <= now {
			return
		}
		out.Until = max(out.Until, until)
		if peak >= geomagStrongMin {
			out.SignUntil = max(out.SignUntil, until)
		}
		if peak >= strongest {
			strongest, out.Value, out.Ended = peak, r1(peak), ended
		}
	}
	for _, s := range g.Kp {
		end := s.Start + geomagKpSec
		if s.Value < geomagStormMinValue || end > now {
			continue
		}
		if s.Start > ended {
			finish()
			peak = 0
		}
		peak, ended = max(peak, s.Value), end+geomagStormWindow
	}
	finish()
	if out.Until == 0 {
		return nil
	}
	out.Source = geomagSource
	return &out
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
	kp, err := fetchGeomagIndex(client, "Kp", now-geomagKpHistSec, now)
	if err != nil {
		return err
	}
	if len(kp) == 0 {
		return fmt.Errorf("Kp: no values")
	}
	hp, err := fetchGeomagIndex(client, "Hp30", now-geomagHp30HistSec, now)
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
