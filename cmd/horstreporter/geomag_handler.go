package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

const (
	geomagRecentCount = 8 // 3-hour intervals: 24 hours
	geomagMaxDays     = 400
	geomagDaysTimeout = 5 * time.Second
)

type geomagValue struct {
	Value       float64 `json:"value"`
	Level       string  `json:"level"` // quiet | unsettled | active | storm
	From        int64   `json:"from"`
	To          int64   `json:"to"` // in the future while the interval runs
	Preliminary bool    `json:"preliminary"`
}

type geomagResponse struct {
	Available   bool         `json:"available"`
	GeneratedAt int64        `json:"generated_at"`
	FetchedAt   int64        `json:"fetched_at,omitempty"`
	Source      string       `json:"source"`
	Kp          *geomagValue `json:"kp,omitempty"`
	Hp30        *geomagValue `json:"hp30,omitempty"`
	Storm       geomagStorm  `json:"storm"`
	// Recent holds the last 24 hours of Kp, oldest first, kp included.
	Recent []geomagValue `json:"recent,omitempty"`
	Days   []geomagDay   `json:"days,omitempty"`
	// DaysUnavailable: days were asked for, but the history is not readable.
	DaysUnavailable bool `json:"days_unavailable,omitempty"`
}

// geomagLevel names a value. The limits are the published values of 3-, 4- and
// 5- (2.667, 3.667, 4.667).
func geomagLevel(v float64) string {
	switch {
	case v >= geomagStormMinValue:
		return "storm"
	case v >= 3.66:
		return "active"
	case v >= 2.66:
		return "unsettled"
	}
	return "quiet"
}

// geomagStarted returns the newest n intervals that have started, oldest first.
func geomagStarted(samples []geomagSample, length, now int64, n int) []geomagValue {
	out := []geomagValue{}
	for _, s := range samples {
		if s.Start <= now {
			out = append(out, geomagValue{Value: r1(s.Value), Level: geomagLevel(s.Value), From: s.Start, To: s.Start + length, Preliminary: !s.Definitive})
		}
	}
	return out[max(0, len(out)-n):]
}

// answerAt describes the index at one moment, without the daily history.
func (g *geomagSeries) answerAt(now int64) geomagResponse {
	out := geomagResponse{GeneratedAt: now, Source: geomagSource, Storm: g.stormAt(now)}
	if g == nil {
		return out
	}
	out.FetchedAt = g.FetchedAt
	recent := geomagStarted(g.Kp, geomagKpSec, now, geomagRecentCount)
	if !out.Storm.Available || len(recent) == 0 || now-recent[len(recent)-1].To > geomagMaxAgeSec {
		return out
	}
	out.Available, out.Recent, out.Kp = true, recent, &recent[len(recent)-1]
	if hp := geomagStarted(g.Hp30, geomagHp30Sec, now, 1); len(hp) == 1 && now-hp[0].To <= geomagMaxAgeSec {
		out.Hp30 = &hp[0]
	}
	return out
}

// geomagHandler serves /api/geomag. The index is planetary, so there is no qth.
// days=N adds the last N UTC days, today included, from Postgres.
func geomagHandler(w http.ResponseWriter, r *http.Request) {
	days := 0
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > geomagMaxDays {
			http.Error(w, "days must be 1 to "+strconv.Itoa(geomagMaxDays), http.StatusBadRequest)
			return
		}
		days = n
	}
	now := time.Now().Unix()
	out := geomagLatest.Load().answerAt(now)
	if days > 0 {
		out.DaysUnavailable = true
		if st := geomagHistory(); st != nil {
			ctx, cancel := context.WithTimeout(r.Context(), geomagDaysTimeout)
			defer cancel()
			list, err := st.geomagDays(ctx, (now/86400-int64(days)+1)*86400)
			if err != nil {
				logInfo("Kp history read failed: %v", err)
			} else {
				out.Days, out.DaysUnavailable = list, false
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
