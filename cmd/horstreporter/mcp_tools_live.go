package main

// mcp_tools_live.go — MCP tool groups C and D: live reports (who_heard,
// area_heard, square_details), feed health (feed_status) and the magnetic
// index (geomagnetic_index).

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---------------------------------------------------------------------------
// who_heard
// ---------------------------------------------------------------------------

const (
	mcpWhoHeardDefaultMinutes = 15
	mcpWhoHeardMaxMinutes     = 60
	mcpWhoHeardDefaultLimit   = 50
	mcpWhoHeardMaxLimit       = 300
)

type mcpWhoHeardIn struct {
	Callsign      string `json:"callsign" jsonschema:"the transmitting station's callsign"`
	Minutes       int    `json:"minutes,omitempty" jsonschema:"window in minutes, default 15, max 60"`
	Band          string `json:"band,omitempty" jsonschema:"only this band, e.g. 20m"`
	SenderLocator string `json:"sender_locator,omitempty" jsonschema:"the sender's locator for distances, when the reports carry none"`
	Limit         int    `json:"limit,omitempty" jsonschema:"max receivers listed, default 50, max 300 (farthest first)"`
}

type mcpHeardBy struct {
	Receiver string `json:"receiver"`
	Locator  string `json:"locator,omitempty"`
	Band     string `json:"band"`
	Source   string `json:"source"`
	Mode     string `json:"mode,omitempty"`
	Reports  int    `json:"reports"`
	BestSNR  int    `json:"best_snr"`
	Km       int    `json:"km,omitempty"`
	Region   string `json:"region,omitempty"`
	AgeSec   int64  `json:"last_age_s"`
}

type mcpHeardBand struct {
	Band      string         `json:"band"`
	Receivers int            `json:"receivers"`
	MaxKm     int            `json:"max_km"`
	BestSNR   int            `json:"best_snr"`
	Regions   map[string]int `json:"regions"`
}

type mcpWhoHeardOut struct {
	Summary       string         `json:"summary"`
	Callsign      string         `json:"callsign"`
	SenderLocator string         `json:"sender_locator,omitempty"`
	WindowMinutes int            `json:"window_minutes"`
	TotalReports  int            `json:"total_reports"`
	Receivers     int            `json:"receivers"`
	Bands         []mcpHeardBand `json:"bands"`
	HeardBy       []mcpHeardBy   `json:"heard_by"`
	Truncated     bool           `json:"truncated,omitempty"`
}

// whoHeardScan aggregates the reports of sender call in hist between
// cutoff and now. RBN and WSPR store the reporting station first, so their
// sender is RC and their receiver SC (see isReporterFirstSource).
func whoHeardScan(hist []MQTTMessage, call, band string, cutoff, now int64) (rows map[string]*mcpHeardBy, senderLoc string, senderLocT int64, total int) {
	rows = map[string]*mcpHeardBy{}
	for i := range hist {
		m := &hist[i]
		if m.T < cutoff || m.T > now {
			continue
		}
		src := sourceTypeForMessage(*m)
		snd, rcv, sl, rl := m.SC, m.RC, m.SL, m.RL
		if isReporterFirstSource(src) {
			snd, rcv, sl, rl = m.RC, m.SC, m.RL, m.SL
		}
		if !strings.EqualFold(strings.TrimSpace(snd), call) {
			continue
		}
		b := normalizeBand(m.B)
		if band != "" && b != band {
			continue
		}
		total++
		if sl = strings.TrimSpace(sl); sl != "" && m.T >= senderLocT {
			senderLoc, senderLocT = sl, m.T
		}
		rc := strings.ToUpper(strings.TrimSpace(rcv))
		if rc == "" {
			rc = "?"
		}
		key := rc + "|" + b
		r := rows[key]
		if r == nil {
			r = &mcpHeardBy{Receiver: rc, Band: b, Source: src, Mode: strings.ToUpper(strings.TrimSpace(m.MD)), BestSNR: m.RP}
			rows[key] = r
		}
		r.Reports++
		if m.RP > r.BestSNR {
			r.BestSNR = m.RP
		}
		if loc := strings.TrimSpace(rl); loc != "" {
			r.Locator = loc
		}
		if age := now - m.T; r.Reports == 1 || age < r.AgeSec {
			r.AgeSec = max(0, age)
		}
	}
	return rows, senderLoc, senderLocT, total
}

func mcpWhoHeard(_ context.Context, in mcpWhoHeardIn) (mcpWhoHeardOut, error) {
	call := strings.ToUpper(strings.TrimSpace(in.Callsign))
	if call == "" {
		return mcpWhoHeardOut{}, fmt.Errorf("callsign is required")
	}
	minutes := in.Minutes
	if minutes <= 0 {
		minutes = mcpWhoHeardDefaultMinutes
	}
	minutes = min(minutes, mcpWhoHeardMaxMinutes)
	limit := in.Limit
	if limit <= 0 {
		limit = mcpWhoHeardDefaultLimit
	}
	limit = min(limit, mcpWhoHeardMaxLimit)

	now := time.Now().Unix()
	cutoff := now - int64(minutes)*60
	hist, release := snapshotHubHistoryWindow(now, minutes)
	rows, senderLoc, _, total := whoHeardScan(hist, call, normBandArg(in.Band), cutoff, now)
	release()
	if in.SenderLocator != "" {
		senderLoc = strings.TrimSpace(in.SenderLocator)
	}

	out := mcpWhoHeardOut{Callsign: call, SenderLocator: senderLoc, WindowMinutes: minutes, TotalReports: total,
		Bands: []mcpHeardBand{}, HeardBy: []mcpHeardBy{}}
	bands := map[string]*mcpHeardBand{}
	receivers := map[string]bool{}
	for _, r := range rows {
		if senderLoc != "" && r.Locator != "" {
			r.Km = int(math.Round(distanceKmForLocators(senderLoc, r.Locator)))
		}
		if r.Locator != "" {
			if reg := dxPulseRegionForLocator(strings.ToUpper(r.Locator)); reg != dxPulseRegionUnknown {
				r.Region = string(reg)
			}
		}
		receivers[r.Receiver] = true
		hb := bands[r.Band]
		if hb == nil {
			hb = &mcpHeardBand{Band: r.Band, BestSNR: r.BestSNR, Regions: map[string]int{}}
			bands[r.Band] = hb
		}
		hb.Receivers++
		hb.MaxKm = max(hb.MaxKm, r.Km)
		hb.BestSNR = max(hb.BestSNR, r.BestSNR)
		if r.Region != "" {
			hb.Regions[r.Region]++
		}
		out.HeardBy = append(out.HeardBy, *r)
	}
	out.Receivers = len(receivers)
	for _, hb := range bands {
		out.Bands = append(out.Bands, *hb)
	}
	sort.Slice(out.Bands, func(i, j int) bool { return bandRank(out.Bands[i].Band) < bandRank(out.Bands[j].Band) })
	sort.Slice(out.HeardBy, func(i, j int) bool {
		a, b := out.HeardBy[i], out.HeardBy[j]
		if a.Km != b.Km {
			return a.Km > b.Km
		}
		if a.BestSNR != b.BestSNR {
			return a.BestSNR > b.BestSNR
		}
		return a.Receiver+a.Band < b.Receiver+b.Band
	})
	if len(out.HeardBy) > limit {
		out.HeardBy, out.Truncated = out.HeardBy[:limit], true
	}
	out.Summary = whoHeardSummary(out)
	return out, nil
}

func whoHeardSummary(o mcpWhoHeardOut) string {
	if o.TotalReports == 0 {
		return fmt.Sprintf("Nobody reported %s in the last %d min. SSB/phone stations never appear in these feeds; for a phone contact use path_conditions with the station's band and region.", o.Callsign, o.WindowMinutes)
	}
	parts := make([]string, 0, len(o.Bands))
	for _, b := range o.Bands {
		s := fmt.Sprintf("%s %d receivers", b.Band, b.Receivers)
		if b.MaxKm > 0 {
			s += fmt.Sprintf(" up to %d km", b.MaxKm)
		}
		parts = append(parts, s)
	}
	return fmt.Sprintf("%s heard by %d stations in the last %d min (%d reports): %s.", o.Callsign, o.Receivers, o.WindowMinutes, o.TotalReports, strings.Join(parts, "; "))
}

// ---------------------------------------------------------------------------
// area_heard
// ---------------------------------------------------------------------------

type mcpAreaHeardIn struct {
	QTH          string `json:"qth,omitempty" jsonschema:"Maidenhead locator of the area (a callsign is not accepted); defaults to the server default"`
	Surroundings *bool  `json:"surroundings,omitempty" jsonschema:"true (default) = the 3x3 block of squares around the qth"`
	Minutes      int    `json:"minutes,omitempty" jsonschema:"window in minutes, default 15, max 60"`
	Modes        string `json:"modes,omitempty" jsonschema:"comma list of modes, default FT8,FT4"`
	Limit        int    `json:"limit,omitempty" jsonschema:"max stations listed, default 100 (most receivers first)"`
}

type mcpAreaHeardOut struct {
	Summary       string             `json:"summary"`
	QTH           string             `json:"qth"`
	Squares       []string           `json:"squares"`
	WindowMinutes int                `json:"window_minutes"`
	Count         int                `json:"count"`
	Stations      []areaHeardStation `json:"stations"`
	Truncated     bool               `json:"truncated,omitempty"`
}

func mcpAreaHeard(ctx context.Context, in mcpAreaHeardIn) (mcpAreaHeardOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpAreaHeardOut{}, err
	}
	sur := in.Surroundings == nil || *in.Surroundings
	q := url.Values{"qth": {qth}, "surroundings": {strconv.FormatBool(sur)}}
	if in.Minutes > 0 {
		q.Set("minutes", strconv.Itoa(in.Minutes))
	}
	if in.Modes != "" {
		q.Set("modes", in.Modes)
	}
	resp, err := callAPI[areaHeardResponse](ctx, areaHeardHandler, "/api/area_heard", q)
	if err != nil {
		return mcpAreaHeardOut{}, err
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 100
	}
	st := resp.Stations
	sort.SliceStable(st, func(i, j int) bool { return st[i].Receivers > st[j].Receivers })
	out := mcpAreaHeardOut{QTH: resp.QTH, Squares: resp.Squares, WindowMinutes: resp.WindowMinutes, Count: resp.Count, Stations: st}
	if out.Stations == nil {
		out.Stations = []areaHeardStation{}
	}
	if len(out.Stations) > limit {
		out.Stations, out.Truncated = out.Stations[:limit], true
	}
	perBand := map[string]int{}
	for _, s := range resp.Stations {
		perBand[s.Band]++
	}
	bands := make([]string, 0, len(perBand))
	for b := range perBand {
		bands = append(bands, b)
	}
	sort.Slice(bands, func(i, j int) bool { return bandRank(bands[i]) < bandRank(bands[j]) })
	parts := make([]string, 0, len(bands))
	for _, b := range bands {
		parts = append(parts, fmt.Sprintf("%s %d", b, perBand[b]))
	}
	out.Summary = fmt.Sprintf("Receivers in %s heard %d stations in the last %d min", resp.QTH, resp.Count, resp.WindowMinutes)
	if len(parts) > 0 {
		out.Summary += ": " + strings.Join(parts, ", ")
	}
	out.Summary += "."
	return out, nil
}

// ---------------------------------------------------------------------------
// square_details
// ---------------------------------------------------------------------------

type mcpSquareIn struct {
	Locator string `json:"locator" jsonschema:"the grid square to inspect, e.g. FN42"`
	QTH     string `json:"qth,omitempty" jsonschema:"operator's locator or callsign (the reports are those that touch it); defaults to the server default"`
	Minutes int    `json:"minutes,omitempty" jsonschema:"window in minutes, default 15, max 60"`
}

type mcpSquareOut struct {
	Summary string                 `json:"summary"`
	Details *squareDetailsResponse `json:"details"`
}

func mcpSquareDetails(ctx context.Context, in mcpSquareIn) (mcpSquareOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpSquareOut{}, err
	}
	q := url.Values{"qth": {qth}, "locator": {strings.TrimSpace(in.Locator)}, "rings": {"auto"}}
	if in.Minutes > 0 {
		q.Set("minutes", strconv.Itoa(in.Minutes))
	}
	resp, err := callAPI[squareDetailsResponse](ctx, squareDetailsHandler, "/api/square_details", q)
	if err != nil {
		return mcpSquareOut{}, err
	}
	if resp.TopReports == nil {
		resp.TopReports = []squareDetailReport{}
	}
	s := fmt.Sprintf("%s: %d reports with %s", resp.Locator, resp.Count, qth)
	if resp.Count > 0 {
		s += fmt.Sprintf(", best band %s, SNR %d..%d dB (avg %.1f)", resp.BestBand, resp.MinSNR, resp.MaxSNR, resp.AvgSNR)
	}
	return mcpSquareOut{Summary: s + ".", Details: resp}, nil
}

// ---------------------------------------------------------------------------
// feed_status
// ---------------------------------------------------------------------------

type mcpFeedStatusIn struct{}

type mcpStatsSubset struct {
	ActiveConnections   int                 `json:"active_connections"`
	HistorySize         int                 `json:"history_size"`
	HistoryMinutes      int                 `json:"history_minutes"`
	PSKRFeedLagSeconds  int64               `json:"pskr_feed_lag_seconds"`
	PSKRFeedLagMeasured bool                `json:"pskr_feed_lag_measured"`
	Postgres            *postgresStatsBlock `json:"postgres,omitempty"`
}

type mcpFeedStatusOut struct {
	Summary            string `json:"summary"`
	HistoryReports     int    `json:"history_reports"`
	HistoryMinutes     int    `json:"history_minutes"`
	ActiveStreams      int    `json:"active_streams"`
	PSKRFeedLagSeconds int64  `json:"pskr_feed_lag_seconds"`
	PSKRLagMeasured    bool   `json:"pskr_feed_lag_measured"`
	Postgres           string `json:"postgres"`
	RawFlushAgeSec     *int64 `json:"raw_flush_age_s,omitempty"`
	RawFlushFailStreak int64  `json:"raw_flush_fail_streak,omitempty"`
}

func mcpFeedStatus(ctx context.Context, _ mcpFeedStatusIn) (mcpFeedStatusOut, error) {
	st, err := callAPI[mcpStatsSubset](ctx, statsHandler, "/api/stats", nil)
	if err != nil {
		return mcpFeedStatusOut{}, err
	}
	out := mcpFeedStatusOut{HistoryReports: st.HistorySize, HistoryMinutes: st.HistoryMinutes, ActiveStreams: st.ActiveConnections,
		PSKRFeedLagSeconds: st.PSKRFeedLagSeconds, PSKRLagMeasured: st.PSKRFeedLagMeasured, Postgres: "not configured"}
	if pg := st.Postgres; pg != nil {
		out.Postgres = "ok"
		if pg.RawFlushLastOKUnix > 0 {
			age := time.Now().Unix() - pg.RawFlushLastOKUnix
			out.RawFlushAgeSec = &age
		}
		out.RawFlushFailStreak = pg.RawFlushFailStreak
		if pg.RawFlushFailStreak > 0 {
			out.Postgres = "flush failing"
		}
	}
	lag := "on time"
	switch {
	case !st.PSKRFeedLagMeasured:
		lag = "not measured yet"
	case st.PSKRFeedLagSeconds >= 60:
		lag = fmt.Sprintf("%d min late", (st.PSKRFeedLagSeconds+30)/60)
	case st.PSKRFeedLagSeconds > 0:
		lag = fmt.Sprintf("%d s late", st.PSKRFeedLagSeconds)
	}
	out.Summary = fmt.Sprintf("PSKReporter feed %s; %d reports over %d min in memory; Postgres %s.", lag, st.HistorySize, st.HistoryMinutes, out.Postgres)
	return out, nil
}

// ---------------------------------------------------------------------------
// geomagnetic_index
// ---------------------------------------------------------------------------

type mcpGeomagIn struct {
	Days int `json:"days,omitempty" jsonschema:"also list the highest and mean Kp of the last days (UTC, today included), max 400"`
}

type mcpGeomagOut struct {
	Summary string `json:"summary"`
	geomagResponse
}

func mcpGeomag(ctx context.Context, in mcpGeomagIn) (mcpGeomagOut, error) {
	q := url.Values{}
	if in.Days != 0 {
		q.Set("days", strconv.Itoa(in.Days))
	}
	res, err := callAPI[geomagResponse](ctx, geomagHandler, "/api/geomag", q)
	if err != nil {
		return mcpGeomagOut{}, err
	}
	out := mcpGeomagOut{geomagResponse: *res}
	if res.Kp == nil {
		out.Summary = "The magnetic index is not available now."
	} else {
		k, pre := res.Kp, ""
		if k.Preliminary {
			pre = ", preliminary"
		}
		out.Summary = fmt.Sprintf("Kp %.1f (%s%s) for %s-%s UTC.", k.Value, k.Level, pre,
			time.Unix(k.From, 0).UTC().Format("2 Jan 15:04"), time.Unix(k.To, 0).UTC().Format("15:04"))
		if st := res.Storm; st.Active {
			out.Summary += fmt.Sprintf(" Magnetic storm in the last 24 hours: %s %.1f.", st.Index, st.Value)
		} else {
			out.Summary += " No storm in the last 24 hours."
		}
	}
	if res.DaysUnavailable {
		out.Summary += " The daily history is not available."
	}
	return out, nil
}

func registerMCPLiveTools(s *mcp.Server) {
	mcpAddTool(s, "who_heard", "Who heard a callsign",
		"Which stations reported one transmitting callsign in the last minutes (PSKReporter, RBN, WSPR): per receiver the band, best SNR, distance and region, plus a per-band roll-up. 'Who hears me right now?' Only digital (FT8/FT4, WSPR) and CW/RTTY signals are ever reported: a station on SSB or other phone never shows up here, so an empty answer does not mean it is off the air. For whether a phone (or CW) contact is likely, use chase_check for DX spots (call and band) or path_conditions with the band and the station's region.",
		mcpWhoHeard)
	mcpAddTool(s, "area_heard", "Stations heard in an area",
		"Stations that PSKReporter receivers in the area (the qth square, by default the 3x3 block) heard in the last minutes, with how many receivers heard each.",
		mcpAreaHeard)
	mcpAddTool(s, "square_details", "One grid square's reports",
		"Reports between the operator's area and one grid square in the last minutes: count, SNR range, best band, top reports.",
		mcpSquareDetails)
	mcpAddTool(s, "feed_status", "Feed and server health",
		"How late the PSKReporter feed runs, how much live history is in memory, and whether Postgres persistence is healthy. Check it when every band reads unusually low.",
		mcpFeedStatus)
	mcpAddTool(s, "geomagnetic_index", "Kp magnetic index",
		"The planetary magnetic index Kp (GFZ Potsdam): the current 3-hour value with its level, the last 24 hours, the storm state, and with days the highest and mean Kp per UTC day. The same for every place. A high Kp can explain weak paths, above all long and polar ones, but it is context and not a proven cause.",
		mcpGeomag)
}
