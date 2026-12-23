package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"horstreporter/internal/maidenhead"
)

// wsprUserAgent identifies HorstReporter to the volunteer-run wspr.live
// service (site URL + operator callsign) so its admins can reach us.
const wsprUserAgent = "horstreporter/1.0 (+https://horstreporter.kgbvax.net; DL9ET)"

// almanacWSPRUserAgent is the same identity, tagged for the archive backfill.
const almanacWSPRUserAgent = "horstreporter/1.0 (+https://horstreporter.kgbvax.net; DL9ET; almanac backfill)"

// wspr.go ingests WSPR (Weak Signal Propagation Reporter) spots from the
// wspr.live ClickHouse HTTP interface (https://db1.wspr.live). WSPR is a
// beacon mode: low-power transmitters run continuously, so it shows whether a
// path is open at all even when nobody is actively operating (the gap FT8
// leaves on dead bands / off-peak hours / during contests).
//
// Scope (reference-only): WSPR spots land in dx_raw_spots with
// source_type='wspr' and feed the count-based activity chart and (when the
// receiver locator is valid) the live stream, scoped to each client's area
// like every other source (from-your-QTH only). WSPR is deliberately NOT fed to
// DxBaselineEngine.Observe and is excluded from the FT8 conditions
// accumulator (isNonConditionsMode) — WSPR SNR is on the same 2500 Hz scale
// as FT8, but WSPR stations transmit at wildly varying power (0.1–100 W+),
// so raw SNR conflates station capability with propagation. It is a
// propagation reference, not a scoring input (mirrors RBN's CW/RTTY handling).
//
// Reliability: wspr.live is a third-party volunteer service (no SLA, 20
// req/min limit). The poller uses a short HTTP timeout and degrades
// gracefully on failure (log + skip, never crash); the default 60s poll stays
// well under the rate limit.

type wsprAccountingState struct {
	pollAttempts   atomic.Int64
	pollFailures   atomic.Int64
	rowsSeen       atomic.Int64
	parsedSpots    atomic.Int64
	persistedSpots atomic.Int64
	forwardedSpots atomic.Int64
	droppedNoLoc   atomic.Int64
	duplicateRows  atomic.Int64
	lateSpots      atomic.Int64 // stored, but too old for the live history
}

func (a *wsprAccountingState) snapshot() (attempts, failures, rowsSeen, parsed, persisted, forwarded, droppedNoLoc int64) {
	attempts = a.pollAttempts.Load()
	failures = a.pollFailures.Load()
	rowsSeen = a.rowsSeen.Load()
	parsed = a.parsedSpots.Load()
	persisted = a.persistedSpots.Load()
	forwarded = a.forwardedSpots.Load()
	droppedNoLoc = a.droppedNoLoc.Load()
	return
}

var wsprAccounting = &wsprAccountingState{}

// wsprLookbackSeconds is the window (`time > now() - N`) of a poll without an
// id cursor (see wsprPollCursor). Such a poll re-reads the whole window, so
// the same row is returned several times; wsprSeen collapses those repeats.
// It is not wider than historyWindowOrderSlackSeconds, so each of its rows
// may go into hub.history.
const wsprLookbackSeconds = 300

// wsprCursorLookbackSeconds is the window of a poll with an id cursor. The id
// bound already limits the response to rows not read yet, so the wide window
// costs no download. It is there for rows that wspr.live receives late: about
// 9% of the rows of an insert block had a slot time more than 300 s old (up
// to 11 minutes), and the 300 s window never returns those.
const wsprCursorLookbackSeconds = 1800

// wsprSeenTTL is how long a dedup key lives after its row was last returned.
// A poll can repeat a row of the poll before it (the cursor margin) or, for a
// full-window poll, a row first read less than wsprLookbackSeconds ago. Both
// are well inside the TTL.
const wsprSeenTTL = 2 * wsprLookbackSeconds

type wsprKey struct {
	t      int64
	band   string
	rx, tx string
	freqHz int64
}

func wsprKeyFor(m MQTTMessage) wsprKey {
	return wsprKey{t: m.T, band: m.B, rx: m.SC, tx: m.RC, freqHz: int64(math.Round(m.F * 1000))}
}

// wsprSeenSet remembers recently ingested WSPR rows (last-seen unix time per
// key) so overlapping polls don't persist, count and broadcast a spot again.
type wsprSeenSet struct {
	mu sync.Mutex
	m  map[wsprKey]int64
}

var wsprSeen = &wsprSeenSet{m: make(map[wsprKey]int64)}

// markNew records m and reports whether it was not seen before. A repeat
// renews the key: cursor polls return the margin rows again for as long as
// they are in the cursor window, which is longer than wsprSeenTTL.
func (s *wsprSeenSet) markNew(m MQTTMessage, now int64) bool {
	k := wsprKeyFor(m)
	s.mu.Lock()
	defer s.mu.Unlock()
	_, dup := s.m[k]
	s.m[k] = now
	return !dup
}

// prune drops keys last seen more than wsprSeenTTL ago.
func (s *wsprSeenSet) prune(now int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, first := range s.m {
		if first < now-wsprSeenTTL {
			delete(s.m, k)
		}
	}
}

func (s *wsprSeenSet) reset() {
	s.mu.Lock()
	s.m = make(map[wsprKey]int64)
	s.mu.Unlock()
}

// seedFromHistory marks already-held WSPR history rows as seen so a restart
// (which backfills history from Postgres) doesn't re-ingest the first poll.
func (s *wsprSeenSet) seedFromHistory(history []MQTTMessage, now int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range history {
		if m.Source == "wspr" && m.T >= now-wsprSeenTTL {
			s.m[wsprKeyFor(m)] = now
		}
	}
}

// wsprCursorMargin is how far below the highest id seen the next poll starts.
// wspr.live inserts rows in rising id order: the id is the wsprnet spot id,
// given at upload, so a spot uploaded late gets a high id whatever its slot
// time is, and each insert block starts one above the block before it. No row
// was seen to appear below an id already read; the margin (about 15 s of
// uploads) is insurance for blocks that become visible out of order, and
// wsprSeen drops the rows it repeats.
const wsprCursorMargin = 1000

// wsprCursorMaxEmptyPolls is the number of consecutive cursor polls without a
// row above the highest id seen after which the cursor is dropped. New spots
// arrive every minute or two, so a longer silence means the cursor may be
// stale (for example ids that restarted upstream); the next poll then reads
// the full window. The margin rows do not count: a cursor poll repeats them
// for as long as they are in its window.
const wsprCursorMaxEmptyPolls = 3

// wsprPollCursor makes consecutive polls incremental: after a complete poll
// the next one asks only for rows with an id above the highest id seen, inside
// the wider cursor window. It is unset (0) on the first poll, after a failed
// poll and when the response carries no ids; those polls read the full window.
type wsprPollCursor struct {
	mu     sync.Mutex
	maxID  uint64
	empty  int
	polled uint64 // lower id bound of the poll in flight, 0 = full window
}

var wsprCursor = &wsprPollCursor{}

// begin returns the id the next poll must be above (0 = no id bound).
func (c *wsprPollCursor) begin() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.polled = 0
	if c.maxID > wsprCursorMargin {
		c.polled = c.maxID - wsprCursorMargin
	}
	return c.polled
}

// complete records the highest id of a poll that was read to its end.
func (c *wsprPollCursor) complete(maxID uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if maxID > c.maxID {
		c.maxID, c.empty = maxID, 0
		return
	}
	if c.polled == 0 {
		c.empty = 0
		return
	}
	if c.empty++; c.empty >= wsprCursorMaxEmptyPolls {
		c.maxID, c.empty = 0, 0
	}
}

// reset drops the cursor so the next poll reads the full window. Rows of a
// failed poll are not in id order, so its highest id says nothing about the
// rows that were lost.
func (c *wsprPollCursor) reset() {
	c.mu.Lock()
	c.maxID, c.empty, c.polled = 0, 0, 0
	c.mu.Unlock()
}

// wsprID is a wspr.rx id. ClickHouse writes UInt64 bare or quoted, depending
// on output_format_json_quote_64bit_integers; both forms are accepted.
type wsprID uint64

func (id *wsprID) UnmarshalJSON(b []byte) error {
	v, err := strconv.ParseUint(strings.Trim(string(b), `"`), 10, 64)
	if err != nil {
		return err
	}
	*id = wsprID(v)
	return nil
}

type wsprConfig struct {
	Enabled     bool
	Endpoint    string
	PollSeconds int
	Verbose     bool
}

// wsprSpot is one row from the wspr.rx table (FORMAT JSON).
type wsprSpot struct {
	ID        wsprID `json:"id"`        // wsprnet spot id, rises with upload order
	Time      string `json:"time"`      // "2006-01-02 15:04:05" UTC
	Band      int    `json:"band"`      // wspr.live band code (1=160m, 3=80m, …)
	RxSign    string `json:"rx_sign"`   // receiver callsign
	RxLoc     string `json:"rx_loc"`    // receiver Maidenhead locator
	TxSign    string `json:"tx_sign"`   // transmitter callsign
	TxLoc     string `json:"tx_loc"`    // transmitter Maidenhead locator
	Distance  int    `json:"distance"`  // km
	Frequency int64  `json:"frequency"` // Hz
	Power     int    `json:"power"`     // dBm (often unreliable)
	SNR       int    `json:"snr"`       // dB (2500 Hz reference)
}

// bandFromWSPR maps a wspr.live band code to the HorstReporter band string.
// Returns "" for out-of-scope bands.
func bandFromWSPR(band int) string {
	switch band {
	case 1:
		return "160m"
	case 3:
		return "80m"
	case 5:
		return "60m"
	case 7:
		return "40m"
	case 10:
		return "30m"
	case 14:
		return "20m"
	case 18:
		return "17m"
	case 21:
		return "15m"
	case 24:
		return "12m"
	case 28:
		return "10m"
	case 50:
		return "6m"
	case 70:
		return "4m"
	case 144:
		return "2m"
	default:
		return ""
	}
}

func startWSPRIngest(cfg wsprConfig) {
	if !cfg.Enabled {
		return
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		endpoint = "https://db1.wspr.live"
	}
	pollSeconds := cfg.PollSeconds
	if pollSeconds <= 0 {
		pollSeconds = 60
	}
	client := &http.Client{Timeout: 20 * time.Second}
	if cfg.Verbose {
		logInfo("WSPR ingest enabled: endpoint=%s poll=%ds", endpoint, pollSeconds)
	}

	// One immediate poll so the map has data right after startup.
	fetchWSPRSpots(client, endpoint, cfg)

	ticker := time.NewTicker(time.Duration(pollSeconds) * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		fetchWSPRSpots(client, endpoint, cfg)
	}
}

// wsprPollQuery builds the ClickHouse poll query. WSPR transmits on 2-minute
// even/odd cycles, so a 300s (5 min) lookback catches 2-3 cycles. Filter by
// in-scope bands so the query stays fast (the DB is optimized for time+band).
// afterID > 0 adds the id cursor: only rows above it, inside the wider cursor
// window, so rows uploaded late are returned too.
func wsprPollQuery(afterID uint64) string {
	bandList := "1,3,5,7,10,14,18,21,24,28,50,70,144"
	lookback := wsprLookbackSeconds
	if afterID > 0 {
		lookback = wsprCursorLookbackSeconds
	}
	q := "SELECT id, time, band, rx_sign, rx_loc, tx_sign, tx_loc, distance, frequency, power, snr " +
		"FROM wspr.rx WHERE time > now() - " + strconv.Itoa(lookback) + " AND band IN (" + bandList + ")"
	if afterID > 0 {
		q += " AND id > " + strconv.FormatUint(afterID, 10)
	}
	return q + " FORMAT JSON"
}

// fetchWSPRSpots queries the in-scope WSPR spots that it has not read yet (the
// last ~300s when there is no id cursor, else the rows above the cursor) and
// feeds them through the same pipeline as RBN: persist to dx_raw_spots, then
// broadcast live-usable spots to the hub. A cursor poll also returns rows
// that were uploaded up to wsprCursorLookbackSeconds late; those are stored
// but kept out of the hub (see ingestWSPRMessage).
func fetchWSPRSpots(client *http.Client, endpoint string, cfg wsprConfig) {
	wsprAccounting.pollAttempts.Add(1)

	afterID := wsprCursor.begin()
	u := endpoint + "/?query=" + url.QueryEscape(wsprPollQuery(afterID))

	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		wsprAccounting.pollFailures.Add(1)
		wsprCursor.reset()
		logInfo("WSPR request build failed: %v", err)
		return
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", wsprUserAgent)
	res, err := client.Do(req)
	if err != nil {
		wsprAccounting.pollFailures.Add(1)
		wsprCursor.reset()
		logInfo("WSPR fetch failed: %v", err)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		wsprAccounting.pollFailures.Add(1)
		wsprCursor.reset()
		logInfo("WSPR fetch failed: HTTP %d", res.StatusCode)
		return
	}

	now := time.Now().Unix()
	wsprSeen.prune(now)
	// Rows are ingested while the body streams in. A busy 300 s window is
	// 35k+ rows (8 MB of FORMAT JSON), so the body is neither buffered whole
	// nor cut at a few MiB; rows read before a late error stay ingested
	// (wsprSeen keeps the next poll from repeating them).
	body := &io.LimitedReader{R: res.Body, N: wsprMaxBodyBytes + 1}
	// Only a cursor poll can return a row too old for hub.history; the rows
	// of a full-window poll are inside the ordering slack by its time bound.
	var liveFloor int64
	if afterID > 0 {
		liveFloor = now - historyWindowOrderSlackSeconds
	}
	var maxID uint64
	rows, err := decodeWSPRRows(body, func(s wsprSpot) {
		wsprAccounting.rowsSeen.Add(1)
		if uint64(s.ID) > maxID {
			maxID = uint64(s.ID)
		}
		m, ok := wsprMessageFromRow(s, now)
		if !ok {
			return
		}
		if !wsprSeen.markNew(m, now) {
			wsprAccounting.duplicateRows.Add(1)
			return
		}
		ingestWSPRMessage(m, m.T >= liveFloor)
	})
	if err != nil {
		wsprAccounting.pollFailures.Add(1)
		wsprCursor.reset()
		if body.N <= 0 {
			logInfo("WSPR response over the %d MiB cap, cut after %d rows", wsprMaxBodyBytes>>20, rows)
			return
		}
		logInfo("WSPR JSON parse failed after %d rows: %v", rows, err)
		return
	}
	wsprCursor.complete(maxID)
	if cfg.Verbose && rows > 0 {
		logInfo("WSPR poll: %d spots", rows)
	}
}

// wsprMaxBodyBytes bounds one poll response. The busiest observed window is
// about 8 MB; a body over the cap is reported as such, not as a parse error.
const wsprMaxBodyBytes = 64 << 20

// decodeWSPRRows streams a ClickHouse FORMAT JSON envelope and calls fn for
// each row of its "data" array. It returns the number of rows handed to fn,
// and an error when the envelope is malformed or ends early.
func decodeWSPRRows(r io.Reader, fn func(wsprSpot)) (int, error) {
	dec := json.NewDecoder(r)
	if err := expectJSONDelim(dec, '{'); err != nil {
		return 0, err
	}
	rows := 0
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return rows, err
		}
		if key, _ := keyTok.(string); key != "data" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return rows, err
			}
			continue
		}
		if err := expectJSONDelim(dec, '['); err != nil {
			return rows, err
		}
		for dec.More() {
			var s wsprSpot
			if err := dec.Decode(&s); err != nil {
				return rows, err
			}
			rows++
			fn(s)
		}
		if err := expectJSONDelim(dec, ']'); err != nil {
			return rows, err
		}
	}
	return rows, expectJSONDelim(dec, '}')
}

func expectJSONDelim(dec *json.Decoder, want json.Delim) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != want {
		return fmt.Errorf("unexpected JSON token %v, want %v", tok, want)
	}
	return nil
}

// handleWSPRSpot converts a wspr.rx row into an MQTTMessage and feeds it
// through persist + live broadcast, mirroring handleRBNSpot. It does not
// dedup; the poller does that via wsprSeen before calling ingestWSPRMessage.
func handleWSPRSpot(s wsprSpot, now int64, cfg wsprConfig) {
	if m, ok := wsprMessageFromRow(s, now); ok {
		ingestWSPRMessage(m, true)
	}
}

// wsprMessageFromRow converts a wspr.rx row into an MQTTMessage. It reports
// false for out-of-scope bands and rows missing a callsign.
func wsprMessageFromRow(s wsprSpot, now int64) (MQTTMessage, bool) {
	band := bandFromWSPR(s.Band)
	if band == "" {
		return MQTTMessage{}, false
	}
	ts, err := parseWSPRTime(s.Time)
	if err != nil || ts <= 0 {
		ts = now
	}

	// Sender/receiver convention matches RBN: SC = the reporting
	// station (receiver), RC = the station being heard (transmitter). The
	// live map draws receiver→transmitter paths; activity_by_bin matches
	// callsign-targets on receiver_callsign (the transmitter being heard).
	m := MQTTMessage{
		RP:      s.SNR,
		T:       ts,
		SC:      strings.ToUpper(strings.TrimSpace(s.RxSign)),
		SL:      strings.ToUpper(strings.TrimSpace(s.RxLoc)),
		RC:      strings.ToUpper(strings.TrimSpace(s.TxSign)),
		RL:      strings.ToUpper(strings.TrimSpace(s.TxLoc)),
		B:       band,
		MD:      "WSPR",
		F:       float64(s.Frequency) / 1000.0, // Hz → kHz
		Source:  "wspr",
		TXPower: int32(s.Power),
	}
	if m.SC == "" || m.RC == "" {
		return MQTTMessage{}, false
	}
	return m, true
}

// ingestWSPRMessage persists a WSPR spot and, when it has a usable locator,
// broadcasts it to clients whose area it touches. live is false for a spot
// that was uploaded so late that its time is below the hub's ordering slack:
// it goes to dx_raw_spots and the climatologies, not to the hub.
func ingestWSPRMessage(m MQTTMessage, live bool) {
	wsprAccounting.parsedSpots.Add(1)

	// Persist unconditionally so the count-based activity chart benefits even
	// without a locator. WSPR does NOT call DxBaselineEngine.Observe: its SNR is
	// on the same scale as FT8 but power varies wildly, so it would skew the
	// FT8-calibrated snr_tier baseline (reference-only, like RBN).
	if dxBaseline != nil && dxBaseline.PersistRawSpot(m, "wspr") {
		wsprAccounting.persistedSpots.Add(1)
	}

	// Feed the WSPR climatology accumulator (band × region × slot-of-day).
	// This is the WSPR-native typical reference for atypical-surge detection,
	// parallel to the FT8 dx_region_baseline_daily but keyed by WSPR spots.
	if wsprClimatology != nil {
		wsprClimatology.Observe(m)
	}

	if !isWSPRSpotUsableForLive(m) {
		wsprAccounting.droppedNoLoc.Add(1)
		if logLevel == "DEBUG" {
			logDebug("WSPR spot dropped (no usable receiver locator): tx=%s rx=%s rx_loc=%q", m.RC, m.SC, m.RL)
		}
		return
	}

	if !live {
		// hub.history readers find a window start by binary search on T and
		// allow historyWindowOrderSlackSeconds of disorder. An older T at the
		// tail would hide the in-window messages before it, so the spot only
		// feeds the per-source climatology that broadcastMsg would have fed.
		propBaseline.Observe(m)
		wsprAccounting.lateSpots.Add(1)
		return
	}

	// WSPR is scoped like every other source: only clients whose QTH/area
	// includes the transmitter or receiver get it (from-your-QTH only), so the
	// live stream matches the history dump.
	hub.broadcastMsg(m)
	wsprAccounting.forwardedSpots.Add(1)
}

// isWSPRSpotUsableForLive mirrors isRBNSpotUsableForLive: a valid band and a
// resolved receiver locator are enough for the live map.
func isWSPRSpotUsableForLive(m MQTTMessage) bool {
	if strings.TrimSpace(m.B) == "" {
		return false
	}
	return maidenhead.IsLocator(strings.ToUpper(strings.TrimSpace(m.RL)))
}

// parseWSPRTime parses the ClickHouse DateTime string "2006-01-02 15:04:05"
// (UTC) into a Unix timestamp.
func parseWSPRTime(s string) (int64, error) {
	t, err := time.Parse("2006-01-02 15:04:05", strings.TrimSpace(s))
	if err != nil {
		return 0, err
	}
	return t.Unix(), nil
}
