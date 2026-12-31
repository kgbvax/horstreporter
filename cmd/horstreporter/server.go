package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"horstreporter/internal/httpx"
	"horstreporter/internal/maidenhead"
)

// trustedProxies is the allowlist of CIDR ranges whose
// X-Forwarded-For header is trusted for per-IP rate limiting. When empty,
// X-Forwarded-For is never honored — the client IP is taken from RemoteAddr.
// This prevents a client from spoofing X-Forwarded-For to rotate the
// rate-limit key and bypass the per-IP subscribe cap. Configured via
// -push-trusted-proxy-cidr (main.go).
var trustedProxies []*net.IPNet

// setTrustedProxies parses a list of CIDR strings into the trusted-proxy
// allowlist. Invalid CIDRs return an error (fatal at startup). An empty list
// (or all-empty entries) clears the allowlist, disabling XFF trust.
func setTrustedProxies(cidrs []string) error {
	var nets []*net.IPNet
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		_, ipnet, err := net.ParseCIDR(c)
		if err != nil {
			return fmt.Errorf("bad CIDR %q: %w", c, err)
		}
		nets = append(nets, ipnet)
	}
	trustedProxies = nets
	return nil
}

// remoteAddrHost strips the port from r.RemoteAddr and returns the host
// (IP literal). Works for both "host:port" and "[ipv6]:port".
func remoteAddrHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// clientIPFromRequest extracts the client IP for rate limiting. It honors
// X-Forwarded-For ONLY when the direct TCP peer (RemoteAddr) is in the
// configured trusted-proxy allowlist (trustedProxies); otherwise it uses
// RemoteAddr. A proxy appends to whatever the client sent, so the chain is
// read from the right: the first address that is not itself a trusted proxy is
// the client. Entries to its left are client-controlled. Strips the port.
func clientIPFromRequest(r *http.Request) string {
	peer := remoteAddrHost(r)
	if !isTrustedProxy(net.ParseIP(peer)) {
		return peer
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	client := peer
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(strings.TrimSpace(hops[i]))
		if ip == nil {
			return peer
		}
		client = ip.String()
		if !isTrustedProxy(ip) {
			break
		}
	}
	return client
}

func isTrustedProxy(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, n := range trustedProxies {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

type countingResponseWriter struct {
	http.ResponseWriter
	bytesWritten int64
}

func (w *countingResponseWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.bytesWritten += int64(n)
	streamAccounting.bytesWire.Add(int64(n))
	return n, err
}

// Unwrap lets http.ResponseController reach the connection (write deadlines).
func (w *countingResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *countingResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// FlushError is what http.ResponseController calls first: unlike Flush it
// returns the error of a failed or timed-out write.
func (w *countingResponseWriter) FlushError() error {
	return http.NewResponseController(w.ResponseWriter).Flush()
}

type streamSpot struct {
	Lat             float64 `json:"lat"`
	Lng             float64 `json:"lng"`
	SNR             int     `json:"snr"`
	AgeSeconds      int64   `json:"ageSeconds"`
	Locator         string  `json:"locator"`
	ReporterLocator string  `json:"reporterLocator,omitempty"`
	SourceType      string  `json:"sourceType,omitempty"`
	Band            string  `json:"band"`
}

type squareDetailReport struct {
	Sender   string `json:"sender"`
	Receiver string `json:"receiver"`
	Band     string `json:"band"`
	SNR      int    `json:"snr"`
}

type squareDetailsResponse struct {
	Locator    string               `json:"locator"`
	Count      int                  `json:"count"`
	MinSNR     int                  `json:"min_snr"`
	MaxSNR     int                  `json:"max_snr"`
	AvgSNR     float64              `json:"avg_snr"`
	BestBand   string               `json:"best_band"`
	BandCounts map[string]int       `json:"band_counts,omitempty"`
	TopReports []squareDetailReport `json:"top_reports"`
}

// maxAreaRings caps the configurable area-of-interest radius (in grid-square
// rings) for region feeds. ~30 rings ≈ ±30° latitude — continental scale —
// while keeping the match O(1) per spot.
const maxAreaRings = 30

func squareDetailsHandler(w http.ResponseWriter, r *http.Request) {
	qth, surroundings := resolveQTHQuery(r)
	locator := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("locator")))
	if locator == "" {
		http.Error(w, "locator required", http.StatusBadRequest)
		return
	}
	if !maidenhead.IsLocator(locator) {
		http.Error(w, "valid locator required", http.StatusBadRequest)
		return
	}

	minutes, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("minutes")))
	if err != nil || minutes <= 0 {
		minutes = 15
	}
	if minutes > 60 {
		minutes = 60
	}

	minSnrMode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("min_snr_mode")))
	ssbMinDb := parseIntDefault(r.URL.Query().Get("ssb_min_db"), 0)
	cwMinDb := parseIntDefault(r.URL.Query().Get("cw_min_db"), -15)
	selectedBand := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("selected_band")))
	enabledBands := parseEnabledBands(r.URL.Query().Get("enabled_bands"))

	now := time.Now().Unix()
	cutoff := now - int64(minutes*60)
	hub.RLock()
	idx := historyWindowStartLocked(cutoff)
	historyCopy := hub.windowFromLocked(idx)
	hub.RUnlock()

	// rings=N|auto: match the same widened block a stream with rings shows.
	area := liveAreaForRequest(r, qth, surroundings, now)

	resp := buildSquareDetailsResponse(qth, surroundings, area, locator, minutes, minSnrMode, ssbMinDb, cwMinDb, selectedBand, enabledBands, historyCopy, now)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func resolveQTHQuery(r *http.Request) (string, bool) {
	qth := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("qth")))
	surroundings := r.URL.Query().Get("surroundings") == "true"
	if qth == "" {
		if call := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("callsign"))); call != "" {
			qth = call
		} else if loc := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("locator"))); loc != "" {
			qth = loc
		}
	}
	return qth, surroundings
}

func toStreamSpot(spot Spot) streamSpot {
	return streamSpot{
		Lat:             spot.Lat,
		Lng:             spot.Lng,
		SNR:             spot.SNR,
		AgeSeconds:      spot.AgeSeconds,
		Locator:         spot.Locator,
		ReporterLocator: spot.ReporterLocator,
		SourceType:      spot.SourceType,
		Band:            spot.Band,
	}
}

// streamSpotCalls is the v1 spot frame with calls=true: the default frame's
// fields in the same order, plus the callsigns, mode, sender locator, spot
// time, frequency and transmit period start a machine client needs. A
// separate type keeps the default frame byte-for-byte unchanged.
type streamSpotCalls struct {
	Lat             float64 `json:"lat"`
	Lng             float64 `json:"lng"`
	SNR             int     `json:"snr"`
	AgeSeconds      int64   `json:"ageSeconds"`
	Locator         string  `json:"locator"`
	ReporterLocator string  `json:"reporterLocator,omitempty"`
	SourceType      string  `json:"sourceType,omitempty"`
	Band            string  `json:"band"`
	Sender          string  `json:"sender"`
	Receiver        string  `json:"receiver"`
	Mode            string  `json:"mode"`
	SenderLocator   string  `json:"senderLocator"`
	T               int64   `json:"t"`
	FreqHz          int64   `json:"f,omitempty"`
	TTx             int64   `json:"t_tx,omitempty"`
}

// toStreamSpotCalls builds the calls=true frame. sender/receiver are the
// transmitting and the receiving station for every source: RBN and WSPR
// store the reporting station in SC (Spot.Sender), so they are swapped back.
func toStreamSpotCalls(spot Spot) streamSpotCalls {
	sender, receiver := spot.Sender, spot.Receiver
	if isReporterFirstSource(spot.SourceType) {
		sender, receiver = receiver, sender
	}
	return streamSpotCalls{
		Lat:             spot.Lat,
		Lng:             spot.Lng,
		SNR:             spot.SNR,
		AgeSeconds:      spot.AgeSeconds,
		Locator:         spot.Locator,
		ReporterLocator: spot.ReporterLocator,
		SourceType:      spot.SourceType,
		Band:            spot.Band,
		Sender:          sender,
		Receiver:        receiver,
		Mode:            spot.Mode,
		SenderLocator:   spot.SenderLocator,
		T:               spot.T,
		FreqHz:          spot.FreqHz,
		TTx:             spot.TTx,
	}
}

// streamClientFilter carries the band/SNR filters the browser requests so the
// server can avoid sending spots the client will immediately discard. This cuts
// both server-side serialization cost and the on-the-wire byte count.
type streamClientFilter struct {
	enabledBands map[string]struct{}
	minSnrMode   string
	ssbMinDb     int
	cwMinDb      int
	// excludeRBN/excludeWSPR drop whole sources (include_*=false on the
	// stream). Zero value keeps every source.
	excludeRBN  bool
	excludeWSPR bool
}

// newStreamClientFilter reads the band/SNR filter (shared with /api/history).
func newStreamClientFilter(r *http.Request) streamClientFilter {
	return streamFilterFromQuery(r.URL.Query(), "", false)
}

// streamFilterFromQuery parses the filter from q, reading each parameter as
// prefix+name (the resume protocol sends the previous filter as prev_*).
// withSources also honours include_rbn/include_wspr.
func streamFilterFromQuery(q url.Values, prefix string, withSources bool) streamClientFilter {
	f := streamClientFilter{
		enabledBands: parseEnabledBands(q.Get(prefix + "enabled_bands")),
		minSnrMode:   strings.ToLower(strings.TrimSpace(q.Get(prefix + "min_snr_mode"))),
		ssbMinDb:     parseIntDefault(q.Get(prefix+"ssb_min_db"), 0),
		cwMinDb:      parseIntDefault(q.Get(prefix+"cw_min_db"), -15),
	}
	if withSources {
		f.excludeRBN = !parseIncludeFlag(q, prefix+"include_rbn")
		f.excludeWSPR = !parseIncludeFlag(q, prefix+"include_wspr")
	}
	return f
}

// parseIncludeFlag reads a boolean query flag that defaults to true.
func parseIncludeFlag(q url.Values, name string) bool {
	raw := strings.TrimSpace(q.Get(name))
	if raw == "" {
		return true
	}
	return strings.EqualFold(raw, "true") || raw == "1"
}

func (f streamClientFilter) spotAllowed(s Spot) bool {
	switch s.SourceType {
	case "rbn":
		if f.excludeRBN {
			return false
		}
	case "wspr":
		if f.excludeWSPR {
			return false
		}
	}
	if len(f.enabledBands) > 0 {
		if _, ok := f.enabledBands[strings.ToLower(strings.TrimSpace(s.Band))]; !ok {
			return false
		}
	}
	// SNR thresholds are calibrated for FT8/MQTT spots; RBN shares them, while
	// WSPR (and any other non-PSKR source) stays unfiltered by SNR because it
	// uses a different scale.
	if s.SourceType != "" && s.SourceType != "mqtt" && s.SourceType != "rbn" {
		return true
	}
	switch f.minSnrMode {
	case "ssb":
		if s.SNR < f.ssbMinDb {
			return false
		}
	case "cw":
		if s.SNR < f.cwMinDb {
			return false
		}
	}
	return true
}

func parseIntDefault(raw string, fallback int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
		return v
	}
	return fallback
}

func parseEnabledBands(raw string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		band := strings.ToLower(strings.TrimSpace(part))
		if band == "" {
			continue
		}
		set[band] = struct{}{}
	}
	return set
}

func bandAllowed(band, selectedBand string, enabledBands map[string]struct{}) bool {
	if selectedBand != "" && selectedBand != "all" && band != selectedBand {
		return false
	}
	if len(enabledBands) == 0 {
		return true
	}
	_, ok := enabledBands[strings.ToLower(strings.TrimSpace(band))]
	return ok
}

func buildSquareDetailsResponse(qth string, surroundings bool, area *liveArea, locator string, minutes int, minSnrMode string, ssbMinDb, cwMinDb int, selectedBand string, enabledBands map[string]struct{}, history []MQTTMessage, now int64) squareDetailsResponse {
	resp := squareDetailsResponse{
		Locator:    locator,
		BandCounts: make(map[string]int),
		TopReports: []squareDetailReport{},
	}

	if qth == "" || locator == "" {
		return resp
	}

	client := &Client{qthSet: maidenhead.QTHSquares(qth, surroundings)}
	if area != nil {
		client.areaActive = true
		client.areaX, client.areaY, client.areaRings = area.x, area.y, area.Radius
	}
	cutoff := now - int64(minutes*60)
	seenPairs := make(map[string]struct{})
	var sumSNR int
	first := true
	type report struct {
		sender   string
		receiver string
		band     string
		snr      int
	}
	var reports []report

	for _, m := range history {
		if m.T < cutoff || m.T > now {
			continue
		}

		spot, ok := matchAndCreateSpot(client, m, now)
		if !ok || !strings.HasPrefix(strings.ToUpper(spot.Locator), locator) {
			continue
		}

		if first {
			resp.MinSNR = spot.SNR
			resp.MaxSNR = spot.SNR
			first = false
		} else {
			if spot.SNR < resp.MinSNR {
				resp.MinSNR = spot.SNR
			}
			if spot.SNR > resp.MaxSNR {
				resp.MaxSNR = spot.SNR
			}
		}
		resp.Count++
		sumSNR += spot.SNR
		resp.BandCounts[spot.Band]++
		pairKey := spot.Sender + "|" + spot.Receiver + "|" + spot.Band
		if _, exists := seenPairs[pairKey]; exists {
			continue
		}
		seenPairs[pairKey] = struct{}{}
		reports = append(reports, report{sender: spot.Sender, receiver: spot.Receiver, band: spot.Band, snr: spot.SNR})
	}

	if resp.Count == 0 {
		resp.MinSNR = 0
		resp.MaxSNR = 0
		resp.BestBand = ""
		resp.TopReports = []squareDetailReport{}
		return resp
	}

	resp.AvgSNR = float64(sumSNR) / float64(resp.Count)
	bestBand := ""
	bestCount := 0
	for band, count := range resp.BandCounts {
		if count > bestCount {
			bestBand = band
			bestCount = count
		}
	}
	resp.BestBand = bestBand

	sort.Slice(reports, func(i, j int) bool {
		if reports[i].snr == reports[j].snr {
			return reports[i].band < reports[j].band
		}
		return reports[i].snr > reports[j].snr
	})
	for i := 0; i < len(reports) && i < 10; i++ {
		resp.TopReports = append(resp.TopReports, squareDetailReport{
			Sender:   reports[i].sender,
			Receiver: reports[i].receiver,
			Band:     reports[i].band,
			SNR:      reports[i].snr,
		})
	}
	return resp
}

// historySizeSamples bounds how many messages the size estimate reads.
const historySizeSamples = 4096

// estimateHistoryBytes extrapolates the footprint of history from an even
// sample: walking a ~1M-message history on every stats request was wasted work.
func estimateHistoryBytes(history []MQTTMessage) int64 {
	step := len(history)/historySizeSamples + 1
	var sum, n int64
	for i := 0; i < len(history); i += step {
		m := &history[i]
		// base struct size (~112 bytes) + string lengths
		sum += 112 + int64(len(m.SC)+len(m.SL)+len(m.RC)+len(m.RL)+len(m.B)+len(m.MD))
		n++
	}
	if n == 0 {
		return 0
	}
	return sum * int64(len(history)) / n
}

func statsHandler(w http.ResponseWriter, r *http.Request) {
	// Scan a zero-copy view outside the lock: walking a ~1M-message history
	// under RLock stalled the ingest append (and every other history reader
	// queued behind it) for the length of the scan on each stats poll.
	hub.RLock()
	numClients := len(hub.clients)
	history := hub.windowFromLocked(0)
	hub.RUnlock()
	historySize := len(history)
	var historyMinutes int
	var historySizeBytes int64
	if historySize > 0 {
		oldest := history[0].T
		now := time.Now().Unix()
		historyMinutes = int((now - oldest) / 60)
		historySizeBytes = estimateHistoryBytes(history)
	}
	started, completed, active, bytesTotal, avgBytes := streamAccounting.snapshot()
	rbnAttempts, rbnConnected, rbnLinesSeen, rbnParsed, rbnPersisted, rbnForwarded, rbnDroppedNoLoc := rbnAccounting.snapshot()
	wsprAttempts, wsprFailures, wsprRowsSeen, wsprParsed, wsprPersisted, wsprForwarded, wsprDroppedNoLoc := wsprAccounting.snapshot()
	dxBaselineEventCount := 0
	dxBaselineHistoryMinutes := 0
	if dxBaseline != nil {
		_, dxBaselineEventCount, dxBaselineHistoryMinutes = dxBaseline.Stats(time.Now().Unix())
	}
	// The raw estimate, before the per-window cap evalNowFor applies.
	feedLagRaw, feedLagMeasured := pskrFeedLag.estimate(time.Now().Unix())
	propIntelReqs, propIntelErrs, propIntelSurges := propIntelAccounting.snapshot()
	// Persistence health: dx_raw_spots history depends on the raw flush
	// succeeding; surface last success + failure streak so an outage is
	// visible from the API instead of only in the log.
	var postgres *postgresStatsBlock
	if dxBaseline != nil && dxBaseline.Store() != nil {
		rawOK, rawStreak, baseOK, baseStreak := dxBaseline.Store().FlushHealth()
		postgres = &postgresStatsBlock{
			RawFlushLastOKUnix:      rawOK,
			RawFlushFailStreak:      rawStreak,
			BaselineFlushLastOKUnix: baseOK,
			BaselineFlushFailStreak: baseStreak,
			AlmanacFold:             almanacFoldStats(dxBaseline.Store()),
			AlmanacSNRBackfill:      almanacSNRBackfillState.stats(),
			AlmanacRecord:           almanacRecordRepairState.stats(),
			StationHalfHours:        stationHalfHours.stats(),
			StationRecord:           stationRecord.stats(),
		}
	}

	stats := struct {
		ActiveConnections    int                   `json:"active_connections"`
		HistorySize          int                   `json:"history_size"`
		HistoryMinutes       int                   `json:"history_minutes"`
		HistoryRetentionMins int                   `json:"history_retention_minutes"`
		HistorySizeKB        int64                 `json:"history_size_kb"`
		SessionsTotal        int64                 `json:"sessions_total"`
		SessionsCompleted    int64                 `json:"sessions_completed"`
		SessionsActive       int64                 `json:"sessions_active"`
		SessionBytesTotal    int64                 `json:"session_bytes_total"`
		SessionBytesAvg      float64               `json:"session_bytes_avg"`
		DxBaselineEventCount int                   `json:"dx_baseline_event_count"`
		DxBaselineHistoryM   int                   `json:"dx_baseline_history_minutes"`
		DxBaselineMaxEvents  int                   `json:"dx_baseline_max_events"`
		PSKRFeedLagSeconds   int64                 `json:"pskr_feed_lag_seconds"`
		PSKRFeedLagMeasured  bool                  `json:"pskr_feed_lag_measured"`
		RbnConnAttempt       int64                 `json:"rbn_connect_attempts"`
		RbnConnected         int64                 `json:"rbn_connected_sessions"`
		RbnLinesSeen         int64                 `json:"rbn_lines_seen"`
		RbnParsed            int64                 `json:"rbn_parsed_spots"`
		RbnPersisted         int64                 `json:"rbn_persisted_spots"`
		RbnForwarded         int64                 `json:"rbn_live_forwarded"`
		RbnDroppedLoc        int64                 `json:"rbn_dropped_no_locator"`
		RbnLocators          *rbnLocatorStatsBlock `json:"rbn_locators"`
		RbnHeard             rbnHeardStatsBlock    `json:"rbn_heard"`
		WsprPollAttempts     int64                 `json:"wspr_poll_attempts"`
		WsprPollFailures     int64                 `json:"wspr_poll_failures"`
		WsprRowsSeen         int64                 `json:"wspr_rows_seen"`
		WsprParsed           int64                 `json:"wspr_parsed_spots"`
		WsprPersisted        int64                 `json:"wspr_persisted_spots"`
		WsprForwarded        int64                 `json:"wspr_live_forwarded"`
		WsprDroppedLoc       int64                 `json:"wspr_dropped_no_locator"`
		WsprDuplicateRows    int64                 `json:"wspr_duplicate_rows"`
		StreamBytesWire      int64                 `json:"stream_bytes_wire_total"`
		StreamHistoryBytes   int64                 `json:"stream_history_bytes_total"`
		StreamSpotsSent      int64                 `json:"stream_spots_sent_total"`
		StreamFrames         int64                 `json:"stream_frames_total"`
		StreamResumeDelta    int64                 `json:"stream_resume_delta_total"`
		StreamResumeFull     int64                 `json:"stream_resume_full_total"`
		Postgres             *postgresStatsBlock   `json:"postgres,omitempty"`
		PropIntel            *propIntelStatsBlock  `json:"prop_intel"`
		RecordCopy           *recordCopyStatsBlock `json:"record_copy,omitempty"`
		ReportArchive        *reportArchiveStats   `json:"report_archive,omitempty"`
	}{
		ActiveConnections:    numClients,
		HistorySize:          historySize,
		HistoryMinutes:       historyMinutes,
		HistoryRetentionMins: liveHistoryRetentionMinutes,
		HistorySizeKB:        historySizeBytes / 1024,
		SessionsTotal:        started,
		SessionsCompleted:    completed,
		SessionsActive:       active,
		SessionBytesTotal:    bytesTotal,
		SessionBytesAvg:      avgBytes,
		DxBaselineEventCount: dxBaselineEventCount,
		DxBaselineHistoryM:   dxBaselineHistoryMinutes,
		DxBaselineMaxEvents:  dxBaselineMaxEvents,
		PSKRFeedLagSeconds:   feedLagRaw,
		PSKRFeedLagMeasured:  feedLagMeasured,
		RbnConnAttempt:       rbnAttempts,
		RbnConnected:         rbnConnected,
		RbnLinesSeen:         rbnLinesSeen,
		RbnParsed:            rbnParsed,
		RbnPersisted:         rbnPersisted,
		RbnForwarded:         rbnForwarded,
		RbnDroppedLoc:        rbnDroppedNoLoc,
		RbnLocators:          rbnLocatorStats(),
		RbnHeard:             rbnHeard.stats(time.Now().Unix()),
		WsprPollAttempts:     wsprAttempts,
		WsprPollFailures:     wsprFailures,
		WsprRowsSeen:         wsprRowsSeen,
		WsprParsed:           wsprParsed,
		WsprPersisted:        wsprPersisted,
		WsprForwarded:        wsprForwarded,
		WsprDroppedLoc:       wsprDroppedNoLoc,
		WsprDuplicateRows:    wsprAccounting.duplicateRows.Load(),
		StreamBytesWire:      streamAccounting.bytesWire.Load(),
		StreamHistoryBytes:   streamAccounting.historyBytes.Load(),
		StreamSpotsSent:      streamAccounting.spotsSent.Load(),
		StreamFrames:         streamAccounting.framesFlushed.Load(),
		StreamResumeDelta:    streamAccounting.resumeDelta.Load(),
		StreamResumeFull:     streamAccounting.resumeFull.Load(),
		Postgres:             postgres,
		PropIntel: &propIntelStatsBlock{
			Requests:       propIntelReqs,
			Errors:         propIntelErrs,
			SurgesDetected: propIntelSurges,
		},
		RecordCopy:    recordCopyStats(recordCopyStatusPath, time.Now()),
		ReportArchive: reportArchiver.stats(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}

// rbnLocatorStatsBlock is rbn_locators in /api/stats: where RBN spots got
// their locators (call_locators.go, rbn_skimmers.go, qrz_worker.go).
type rbnLocatorStatsBlock struct {
	SkimmerList        int   `json:"skimmer_list_size"`
	SkimmerListFetched int64 `json:"skimmer_list_fetched_unix"`
	SkimmerFromList    int64 `json:"skimmer_from_list"`
	SkimmerFromCache   int64 `json:"skimmer_from_cache"`
	SkimmerMissing     int64 `json:"skimmer_missing"`
	DXFromFeed         int64 `json:"dx_from_feed"`
	DXFromQRZ          int64 `json:"dx_from_qrz"`
	DXNoGrid           int64 `json:"dx_no_grid"`
	DXMissing          int64 `json:"dx_missing"`
	CacheFeed          int   `json:"cache_feed_calls"`
	CacheQRZ           int   `json:"cache_qrz_calls"`
	CacheNegative      int   `json:"cache_negative_calls"`
	QRZEnabled         bool  `json:"qrz_enabled"`
	QRZAuthFailed      bool  `json:"qrz_auth_failed"`
	QRZQueue           int   `json:"qrz_queue"`
	QRZLookups         int64 `json:"qrz_lookups"`
	QRZFound           int64 `json:"qrz_found"`
	QRZNoGrid          int64 `json:"qrz_no_grid"`
	QRZErrors          int64 `json:"qrz_errors"`
	QRZDropped         int64 `json:"qrz_dropped"`
	QRZLoaded          int64 `json:"qrz_loaded_from_db"`
}

func rbnLocatorStats() *rbnLocatorStatsBlock {
	a := rbnAccounting
	feed, qrz, neg := callLocators.counts()
	b := &rbnLocatorStatsBlock{
		SkimmerList:        rbnSkimmers.size(),
		SkimmerListFetched: rbnSkimmers.fetchedAt.Load(),
		SkimmerFromList:    a.skimmerFromList.Load(),
		SkimmerFromCache:   a.skimmerFromCache.Load(),
		SkimmerMissing:     a.skimmerMissing.Load(),
		DXFromFeed:         a.dxFromFeed.Load(),
		DXFromQRZ:          a.dxFromQRZ.Load(),
		DXNoGrid:           a.dxNoGrid.Load(),
		DXMissing:          a.dxMissing.Load(),
		CacheFeed:          feed,
		CacheQRZ:           qrz,
		CacheNegative:      neg,
	}
	if w := qrzLookups; w != nil {
		b.QRZEnabled = true
		b.QRZAuthFailed = w.stats.authFailed.Load()
		b.QRZQueue = w.queued()
		b.QRZLookups = w.stats.lookups.Load()
		b.QRZFound = w.stats.found.Load()
		b.QRZNoGrid = w.stats.noGrid.Load()
		b.QRZErrors = w.stats.errors.Load()
		b.QRZDropped = w.stats.dropped.Load()
		b.QRZLoaded = w.stats.loaded.Load()
	}
	return b
}

// propIntelStatsBlock is the prop_intel.* sub-object in /api/stats.
// Mirrors the flat per-ingest counter layout but nested under prop_intel
// to keep the namespace clean (the plan's accounting requirement, U6).
// postgresStatsBlock is the postgres.* sub-object in /api/stats: flush
// health for the two persistence pipelines (raw spots = history archive,
// baseline = band conditions). A nonzero streak or a stale last-ok timestamp
// means persistence is down.
type postgresStatsBlock struct {
	RawFlushLastOKUnix      int64 `json:"raw_flush_last_ok_unix"`
	RawFlushFailStreak      int64 `json:"raw_flush_fail_streak"`
	BaselineFlushLastOKUnix int64 `json:"baseline_flush_last_ok_unix"`
	BaselineFlushFailStreak int64 `json:"baseline_flush_fail_streak"`
	// AlmanacFold is the Almanac seasonal-record fold health (U3).
	AlmanacFold *almanacFoldStatsBlock `json:"almanac_fold"`
	// AlmanacSNRBackfill is the one-off SNR backfill's status (null when
	// -almanac-snr-backfill=false).
	AlmanacSNRBackfill *almanacSNRBackfillStatsBlock `json:"almanac_snr_backfill"`
	// AlmanacRecord is the repair of the days with cut-off counts (null when
	// -almanac-record-repair=false).
	AlmanacRecord *almanacRecordStats `json:"almanac_record"`
	// StationHalfHours is the health of the station counts per half hour.
	StationHalfHours *stationHalfHourStatsBlock `json:"station_halfhours"`
	// StationRecord is the permanent monthly record of these counts.
	StationRecord *stationRecordStatsBlock `json:"station_record"`
}

// almanacFoldStatsBlock is postgres.almanac_fold in /api/stats. A watermark
// stuck below today−2, a nonzero fail_streak or a growing lost_days means
// seasonal history is not being preserved.
type almanacFoldStatsBlock struct {
	Enabled bool `json:"enabled"`
	// WatermarkDay is the last folded UTC day_index (-1 until known);
	// WatermarkDate is the same day as YYYY-MM-DD.
	WatermarkDay  int64  `json:"watermark_day"`
	WatermarkDate string `json:"watermark_date,omitempty"`
	FailStreak    int64  `json:"fail_streak"`
	LastOKUnix    int64  `json:"last_ok_unix"`
	// LostDays counts rows in almanac_lost_days (days pruned unfolded).
	LostDays int64 `json:"lost_days"`
	// LateRegionDrops counts live spots whose region-baseline keys were
	// dropped by the 24 h / +10 min timestamp clamp since start.
	LateRegionDrops int64 `json:"late_region_drops"`
	// OverflowRegionDrops counts region-baseline keys dropped since start
	// because the unflushed backlog was full (dxPendingRegionMaxKeys).
	OverflowRegionDrops int64 `json:"overflow_region_drops"`
	// PruneGateFailStreak counts consecutive daily prunes that skipped
	// dx_region_baseline_daily because the fold gate could not be evaluated.
	PruneGateFailStreak int64 `json:"prune_gate_fail_streak"`
}

func almanacFoldStats(st *dxPostgresStore) *almanacFoldStatsBlock {
	if st == nil {
		return nil
	}
	b := &almanacFoldStatsBlock{WatermarkDay: -1, LateRegionDrops: st.RegionLateDrops(), OverflowRegionDrops: st.RegionOverflowDrops(), PruneGateFailStreak: st.PruneGateFailStreak()}
	if f := st.AlmanacFolder(); f != nil {
		h := f.health()
		b.Enabled = true
		b.WatermarkDay = h.WatermarkDay
		b.FailStreak = h.FailStreak
		b.LastOKUnix = h.LastOKUnix
		b.LostDays = h.LostDays
		if h.WatermarkDay >= 0 {
			b.WatermarkDate = almanacDayString(h.WatermarkDay)
		}
	}
	return b
}

type propIntelStatsBlock struct {
	Requests       int64 `json:"requests"`
	Errors         int64 `json:"errors"`
	SurgesDetected int64 `json:"surges_detected"`
}

func dxConditionsHandler(w http.ResponseWriter, r *http.Request) {
	qth := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("qth")))
	if qth == "" {
		if call := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("callsign"))); call != "" {
			qth = call
		} else if loc := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("locator"))); loc != "" {
			qth = loc
		}
	}

	if qth == "" {
		http.Error(w, "qth required", http.StatusBadRequest)
		return
	}

	minutes := defaultDxWindowMinutes
	if raw := strings.TrimSpace(r.URL.Query().Get("minutes")); raw != "" {
		if m, err := strconv.Atoi(raw); err == nil && m > 0 {
			minutes = m
		}
	}
	if minutes > maxDxWindowMinutes {
		minutes = maxDxWindowMinutes
	}

	cwMinDb := defaultDxCwViableMinDb
	if raw := strings.TrimSpace(r.URL.Query().Get("cw_min_db")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			cwMinDb = v
		}
	}

	surroundings := r.URL.Query().Get("surroundings") == "true"

	now := time.Now().Unix()

	area := liveAreaForRequest(r, qth, surroundings, now)
	// The window ends where the PSKReporter feed is, not at the wall clock,
	// while the feed runs late (feed_lag.go).
	evalNow, feedLag, feedLagRaw := evalNowFor(now, minutes)
	win := snapshotHubHistoryWindowSeq(evalNow, minutes)

	resp := dxConditionsResponse{
		QTH:              qth,
		Surroundings:     surroundings,
		WindowMinutes:    minutes,
		CwMinDb:          cwMinDb,
		CurrentSlotOfDay: utcSlotOfDay(now),
		GeneratedAt:      now,
		BaselineBuckets:  0,
		BaselineEventCnt: 0,
		BaselineHistoryM: 0,
		OverallScore:     0,
		Confidence:       0,
		Condition:        "Poor",
		BestBands:        []string{},
		Bands:            []dxBandCondition{},
	}

	if dxBaseline != nil {
		resp = dxBaseline.EvaluateAreaWindow(qth, surroundings, minutes, cwMinDb, win, evalNow, area)
	}
	resp.GeneratedAt = now
	resp.FeedLagSeconds = feedLag
	resp.PSKRFeedLagSeconds = feedLagRaw
	resp.StationBands = stationBandsFor(stationWordOn, resp.OperatorCluster, now)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func hotBandsHandler(w http.ResponseWriter, r *http.Request) {
	qth, surroundings := resolveQTHQuery(r)
	if qth == "" {
		http.Error(w, "qth required", http.StatusBadRequest)
		return
	}

	minutes := defaultDxWindowMinutes
	if raw := strings.TrimSpace(r.URL.Query().Get("minutes")); raw != "" {
		if m, err := strconv.Atoi(raw); err == nil && m > 0 {
			minutes = m
		}
	}
	if minutes > maxDxWindowMinutes {
		minutes = maxDxWindowMinutes
	}

	cwMinDb := defaultDxCwViableMinDb
	if raw := strings.TrimSpace(r.URL.Query().Get("cw_min_db")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			cwMinDb = v
		}
	}

	currentBand := normalizeBand(strings.TrimSpace(r.URL.Query().Get("current_band")))

	// Opt-in knobs; without them the response is the default top-3 list.
	opts := parseHotBandsOptions(r.URL.Query())

	now := time.Now().Unix()

	area := liveAreaForRequest(r, qth, surroundings, now)
	evalNow, feedLag, _ := evalNowFor(now, minutes)
	win := snapshotHubHistoryWindowSeq(evalNow, minutes)

	resp := hotBandsResponse{
		QTH:              qth,
		Surroundings:     surroundings,
		CurrentBand:      currentBand,
		CurrentSlotOfDay: utcSlotOfDay(now),
		GeneratedAt:      now,
		Recommendations:  []hotBandRecommendation{},
	}

	if dxBaseline != nil {
		resp = dxBaseline.HotBandsAreaWindow(qth, surroundings, minutes, cwMinDb, currentBand, win, evalNow, area, opts)
		if len(opts.Include) > 0 {
			resp.StationBands = stationBandsFor(stationWordOn, dxBaseline.deriveOperatorCluster(qth), now)
		}
	}
	resp.GeneratedAt = now
	resp.FeedLagSeconds = feedLag

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// noCache is a middleware that sets headers to prevent caching of static files.
// This is useful for development to ensure the latest files are always served.
func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate") // HTTP 1.1.
		w.Header().Set("Pragma", "no-cache")                                   // HTTP 1.0.
		w.Header().Set("Expires", "0")                                         // Proxies.
		h.ServeHTTP(w, r)
	})
}

// cachedStaticHandler serves the embedded static assets with content-based ETags
// and Cache-Control: no-cache. Embedded files have a zero modtime, so the stock
// http.FileServer emits no validators and browsers fall back to heuristic
// caching — which serves stale JS/HTML after a redeploy. The plain ES-module
// import paths can't be content-hashed into filenames without a build step, so
// instead we attach a per-file content ETag and require revalidation: unchanged
// assets return a cheap 304, and a redeploy (new content -> new ETag) is picked
// up immediately. ETags are precomputed once at startup.
func cachedStaticHandler(staticFS fs.FS) http.Handler {
	etags := make(map[string]string)
	gzVariants := make(map[string]httpx.StaticVariant)
	_ = fs.WalkDir(staticFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, readErr := fs.ReadFile(staticFS, p)
		if readErr != nil {
			return nil
		}
		sum := sha256.Sum256(b)
		etag := `"` + hex.EncodeToString(sum[:16]) + `"`
		etags["/"+p] = etag
		if compressStream {
			if v, ok := httpx.BuildStaticVariant(p, b, etag); ok {
				gzVariants["/"+p] = v
			}
		}
		return nil
	})

	fileServer := http.FileServer(http.FS(staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lookup := r.URL.Path
		if lookup == "" || strings.HasSuffix(lookup, "/") {
			lookup += "index.html"
		}
		if etag, ok := etags[lookup]; ok {
			w.Header().Set("ETag", etag)
			w.Header().Set("Cache-Control", "no-cache")
		}
		if v, ok := gzVariants[lookup]; ok {
			// Same content under two representations: tell caches.
			w.Header().Add("Vary", "Accept-Encoding")
			if r.Header.Get("Range") == "" && httpx.AcceptsGzip(r) && (r.URL.Path == lookup || r.URL.Path == "/") {
				w.Header().Set("ETag", v.ETag)
				w.Header().Set("Content-Type", v.ContentType)
				w.Header().Set("Content-Encoding", "gzip")
				// ServeContent handles If-None-Match against the gz ETag.
				http.ServeContent(w, r, lookup, time.Time{}, bytes.NewReader(v.Body))
				return
			}
		}
		// http.ServeContent (used by FileServer) honors the ETag we set above for
		// If-None-Match, returning 304 when the client's copy is current.
		fileServer.ServeHTTP(w, r)
	})
}
