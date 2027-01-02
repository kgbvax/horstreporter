package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sync/atomic"
	"time"
)

// The state of the sun for the VOACAP forecast of the page, as one number.
//
// The effective sunspot number comes from prop.kc2g.com. That site fits it every
// 15 minutes to what ionosondes (GIRO network) measured in the last 24 hours, so
// it is the state of the ionosphere now and not of the month. The daily sunspot
// number and the radio flux follow the sun, but the ionosphere follows them only
// loosely. scripts/check-voacap-days.mjs compares the inputs on real days.
//
// If that site has no fresh value, the number that NOAA SWPC predicts for the
// month stands in: a typical day. An embedded copy of its table covers an outage.

const (
	solarTodaySource = "KC2G, GIRO ionosondes"
	solarMonthSource = "NOAA SWPC"

	solarTodayInterval = 30 * time.Minute
	solarMonthInterval = 24 * time.Hour
	solarRetry         = 10 * time.Minute
	// The value of the day before was almost as good as that of the same day.
	solarTodayMaxAgeSec = 36 * 3600
	solarMaxBody        = 1 << 20
	solarMonthLayout    = "2006-01"

	// VOACAP's maps were made with the sunspot numbers before the revision of
	// 2015, which are lower by this factor. The effective number needs none: it
	// is fitted to the same kind of maps.
	voacapSunspotScale = 0.7
)

// Package variables so that tests can point them at a fake.
var (
	solarTodayURL = "https://prop.kc2g.com/api/essn.json?days=1"
	solarMonthURL = "https://services.swpc.noaa.gov/json/solar-cycle/predicted-solar-cycle.json"
)

// Refresh with: curl -s <solarMonthURL> > cmd/horstreporter/solar_predicted.json
//
//go:embed solar_predicted.json
var solarEmbedded []byte

// solarToday is the newest effective sunspot number, solarMonths the last good
// table of NOAA (month such as "2027-01" -> number). nil before the first poll.
var (
	solarToday  atomic.Pointer[solarEffective]
	solarMonths atomic.Pointer[map[string]float64]
)

type solarEffective struct {
	Number float64
	At     int64 // when the site made the fit
}

func parseSolarTable(raw []byte) (map[string]float64, error) {
	var rows []struct {
		Month string   `json:"time-tag"`
		SSN   *float64 `json:"predicted_ssn"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(rows))
	for _, r := range rows {
		if _, err := time.Parse(solarMonthLayout, r.Month); err == nil && r.SSN != nil && *r.SSN >= 0 && *r.SSN <= 400 {
			out[r.Month] = *r.SSN
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no predicted sunspot numbers")
	}
	return out, nil
}

func fetchSolar(client *http.Client, url string) ([]byte, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, solarMaxBody))
}

// pollSolarToday keeps the newest fit over 24 hours. The fit over 6 hours
// jumps more and is not better for a forecast of the next day.
func pollSolarToday(client *http.Client, now int64) error {
	raw, err := fetchSolar(client, solarTodayURL)
	if err != nil {
		return err
	}
	var series struct {
		Day []struct {
			Time int64    `json:"time"`
			SSN  *float64 `json:"ssn"`
		} `json:"24h"`
	}
	if err := json.Unmarshal(raw, &series); err != nil {
		return err
	}
	var newest *solarEffective
	for _, v := range series.Day {
		// The fit can go a little below zero at the minimum of the solar cycle.
		if v.SSN != nil && *v.SSN >= -50 && *v.SSN <= 400 && v.Time <= now+3600 && (newest == nil || v.Time > newest.At) {
			newest = &solarEffective{Number: max(0, *v.SSN), At: v.Time}
		}
	}
	if newest == nil {
		return fmt.Errorf("no effective sunspot number")
	}
	solarToday.Store(newest)
	return nil
}

func pollSolarMonths(client *http.Client) error {
	raw, err := fetchSolar(client, solarMonthURL)
	if err != nil {
		return err
	}
	months, err := parseSolarTable(raw)
	if err != nil {
		return err
	}
	solarMonths.Store(&months)
	return nil
}

func runSolarPoller() {
	client := &http.Client{Timeout: 20 * time.Second}
	var nextMonth time.Time
	for {
		now := time.Now()
		if !now.Before(nextMonth) {
			nextMonth = now.Add(solarMonthInterval)
			if err := pollSolarMonths(client); err != nil {
				logInfo("Predicted sunspot number poll failed: %v", err)
				nextMonth = now.Add(time.Hour)
			}
		}
		wait := solarTodayInterval
		if err := pollSolarToday(client, now.Unix()); err != nil {
			logInfo("Effective sunspot number poll failed: %v", err)
			wait = solarRetry
		}
		time.Sleep(wait)
	}
}

type solarResponse struct {
	Available bool   `json:"available"`
	Month     string `json:"month"` // the present UTC month
	// SunspotNumber is the input for VOACAP, a whole number as the program takes it.
	SunspotNumber int `json:"sunspot_number"`
	// Basis is "today" for the measured state of the ionosphere, "month" for a
	// typical day of the month.
	Basis      string `json:"basis,omitempty"`
	MeasuredAt int64  `json:"measured_at,omitempty"` // with basis today
	Source     string `json:"source,omitempty"`
}

func solarAt(today *solarEffective, months map[string]float64, now time.Time) solarResponse {
	out := solarResponse{Month: now.UTC().Format(solarMonthLayout)}
	if today != nil && now.Unix()-today.At <= solarTodayMaxAgeSec {
		out.Available, out.Basis, out.Source = true, "today", solarTodaySource
		out.SunspotNumber, out.MeasuredAt = int(math.Round(today.Number)), today.At
		return out
	}
	embedded, _ := parseSolarTable(solarEmbedded)
	for _, table := range []map[string]float64{months, embedded} {
		if v, ok := table[out.Month]; ok {
			out.Available, out.Basis, out.Source = true, "month", solarMonthSource
			out.SunspotNumber = int(math.Round(v * voacapSunspotScale))
			return out
		}
	}
	return out
}

// solarHandler serves /api/solar. The number is the same everywhere: no qth.
func solarHandler(w http.ResponseWriter, _ *http.Request) {
	var months map[string]float64
	if p := solarMonths.Load(); p != nil {
		months = *p
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "max-age=300")
	json.NewEncoder(w).Encode(solarAt(solarToday.Load(), months, time.Now()))
}
