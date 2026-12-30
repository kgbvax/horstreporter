package main

import (
	"container/list"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"horstreporter/internal/maidenhead"
)

// rbn_heard.go knows which RBN receivers reported each CW station, and which
// receivers listen on which band. /api/cw_heard answers from it.
//
// The index takes each RBN report before the live path drops the ones without
// a DX locator: for "who hears this station" only the place of the receiver
// matters. hub.history lacks those reports, so it cannot answer this.
//
// A receiver covers a band when it reported a CW station there in the last
// four days. The bands on the RBN status page do not say this. They are the
// bands of the last reports only, so a closed band has no receiver there.

const (
	// rbnHeardWindowSec is how long a report counts.
	rbnHeardWindowSec = 30 * 60
	// rbnHeardMaxReports bounds the index. A quiet hour has about 24k reports,
	// and repeats of one receiver need no room.
	rbnHeardMaxReports = 250_000
	// rbnBandMemorySec is how long a CW report proves that a receiver covers a
	// band. dx_raw_spots keeps its rows for the same time by default.
	rbnBandMemorySec = 4 * 24 * 3600
	// rbnReceiverOnlineSec: a receiver with a report on any band in this time
	// is online, whatever the status page says.
	rbnReceiverOnlineSec = 15 * 60

	rbnLearnHourSec      = 3600
	rbnLearnTries        = 3
	rbnLearnPause        = 2 * time.Second
	rbnLearnRetryPause   = 30 * time.Second
	rbnLearnQueryTimeout = 30 * time.Second
)

// rbnReceiver is one RBN receiver. "VE6WZ-4" and "VE6WZ-5" are two receivers
// of one station.
type rbnReceiver struct {
	call string           // as on the status page: "W3LPL", "VE6WZ-4"
	loc  string           // from its last report with a known locator, or ""
	seen int64            // last report on any band and in any mode
	cw   map[string]int64 // band -> last CW report
}

// rbnHeardKey names a station on a band. row is the call without /P, /M, /MM,
// /QRP and /A (cwRowCall).
type rbnHeardKey struct{ row, band string }

// rbnHeardReport is the last report of one receiver about one call on a band.
type rbnHeardReport struct {
	key  rbnHeardKey
	call string // as it was heard, for example "DL1ABC/P"
	rx   *rbnReceiver
	seen int64
	snr  int
}

// rbnHeardIndex holds the CW reports of the last 30 minutes. The RBN session
// is the only writer of reports. Strings are cloned on insert, because a
// substring keeps its whole telnet line in memory.
type rbnHeardIndex struct {
	mu         sync.RWMutex
	stations   map[rbnHeardKey][]*list.Element
	reports    *list.List // *rbnHeardReport, oldest first
	receivers  map[string]*rbnReceiver
	maxReports int
	// completeSince is the time from which on no report is missing. 0: the
	// link to the relay is down.
	completeSince int64

	droppedAtLimit atomic.Int64
	learnedHours   atomic.Int64
}

func newRBNHeardIndex() *rbnHeardIndex {
	return &rbnHeardIndex{
		stations:   make(map[rbnHeardKey][]*list.Element),
		reports:    list.New(),
		receivers:  make(map[string]*rbnReceiver),
		maxReports: rbnHeardMaxReports,
	}
}

var rbnHeard = newRBNHeardIndex()

// cwHeardBands are the bands that a report can have (bandFromFrequencyKHz).
var cwHeardBands = append(slices.Clone(propIntelBandOrder), "70cm")

// cwRowCall is the call under which the chase queue lists all forms of a
// station: "DL1ABC/P" -> "DL1ABC". A prefix stays ("EA8/DL1ABC"), because the
// station is then in another country.
func cwRowCall(call string) string {
	for {
		i := strings.LastIndexByte(call, '/')
		if i <= 0 {
			return call
		}
		switch call[i+1:] {
		case "P", "M", "MM", "QRP", "A":
			call = call[:i]
		default:
			return call
		}
	}
}

// observe takes one RBN report, live or from dx_raw_spots. m.SC is the
// receiver and m.RC the station (handleRBNSpot).
func (x *rbnHeardIndex) observe(m MQTTMessage) {
	x.mu.Lock()
	defer x.mu.Unlock()
	rx := x.receiverLocked(m.SC)
	rx.seen = max(rx.seen, m.T)
	if loc := maidenhead.Normalize(m.SL); loc != "" && loc != rx.loc {
		rx.loc = strings.Clone(loc)
	}
	if m.MD != "CW" || !slices.Contains(cwHeardBands, m.B) {
		return
	}
	rx.noteCW(m.B, m.T)

	key := rbnHeardKey{cwRowCall(m.RC), m.B}
	for _, el := range x.stations[key] {
		if r := el.Value.(*rbnHeardReport); r.rx == rx && r.call == m.RC {
			if m.T >= r.seen {
				r.seen, r.snr = m.T, m.RP
				x.reports.MoveToBack(el)
			}
			return
		}
	}
	if x.reports.Len() >= x.maxReports {
		oldest := x.reports.Front()
		// A dropped report that still counts leaves a hole in the window.
		if t := oldest.Value.(*rbnHeardReport).seen; t >= m.T-rbnHeardWindowSec {
			x.droppedAtLimit.Add(1)
			if x.completeSince != 0 {
				x.completeSince = max(x.completeSince, t+1)
			}
		}
		x.removeLocked(oldest)
	}
	call := strings.Clone(m.RC)
	key = rbnHeardKey{cwRowCall(call), strings.Clone(m.B)}
	x.stations[key] = append(x.stations[key],
		x.reports.PushBack(&rbnHeardReport{key: key, call: call, rx: rx, seen: m.T, snr: m.RP}))
}

func (x *rbnHeardIndex) receiverLocked(skimmer string) *rbnReceiver {
	call := normalizeSkimmerCall(skimmer)
	rx := x.receivers[call]
	if rx == nil {
		call = strings.Clone(call)
		rx = &rbnReceiver{call: call, cw: make(map[string]int64)}
		x.receivers[call] = rx
	}
	return rx
}

func (x *rbnHeardIndex) removeLocked(el *list.Element) {
	key := x.reports.Remove(el).(*rbnHeardReport).key
	rest := slices.DeleteFunc(x.stations[key], func(e *list.Element) bool { return e == el })
	if len(rest) == 0 {
		delete(x.stations, key)
		return
	}
	x.stations[key] = rest
}

// linkUp says that the relay delivers reports. The first call after a start or a
// loss of the link ends the gap. A restart has a gap also with stored reports,
// because the program was not running for a while.
func (x *rbnHeardIndex) linkUp(now int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.completeSince == 0 {
		x.completeSince = now
	}
}

func (x *rbnHeardIndex) linkDown() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.completeSince = 0
}

// completeLocked reports whether the index has every report of the last
// 30 minutes.
func (x *rbnHeardIndex) completeLocked(now int64) bool {
	return x.completeSince != 0 && x.completeSince <= now-rbnHeardWindowSec
}

// prune drops the reports that no longer count and the receivers without a
// report in the last four days.
func (x *rbnHeardIndex) prune(now int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for el := x.reports.Front(); el != nil && el.Value.(*rbnHeardReport).seen < now-rbnHeardWindowSec; el = x.reports.Front() {
		x.removeLocked(el)
	}
	for call, rx := range x.receivers {
		if rx.seen < now-rbnBandMemorySec {
			delete(x.receivers, call)
		}
	}
}

func (r *rbnReceiver) noteCW(band string, t int64) {
	if old, ok := r.cw[band]; !ok {
		r.cw[strings.Clone(band)] = t
	} else if t > old {
		r.cw[band] = t
	}
}

// covers reports whether the receiver listens on the band, also when it hears
// nothing there now.
func (r *rbnReceiver) covers(band string, now int64) bool {
	t, ok := r.cw[band]
	return ok && t >= now-rbnBandMemorySec
}

func (r *rbnReceiver) online(now int64) bool {
	return r.seen >= now-rbnReceiverOnlineSec || rbnSkimmers.online(r.call, now)
}

// locator is the grid from the status page, else from the last report.
func (r *rbnReceiver) locator() string {
	if loc, ok := rbnSkimmers.lookup(r.call); ok {
		return loc
	}
	return r.loc
}

// rbnBandSeen is the last CW report of a receiver on a band in one hour of
// dx_raw_spots.
type rbnBandSeen struct {
	skimmer, band string
	seen          int64
}

func (x *rbnHeardIndex) learn(rows []rbnBandSeen) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, row := range rows {
		if !slices.Contains(cwHeardBands, row.band) {
			continue
		}
		rx := x.receiverLocked(row.skimmer)
		rx.seen = max(rx.seen, row.seen)
		rx.noteCW(row.band, row.seen)
	}
}

// learnBands reads the bands of the receivers from the stored reports of the
// last four days, one hour for each query and the newest hour first. A failed
// hour goes to the end of the line. After rbnLearnTries failures it is left
// out, and the live reports fill its part.
func (x *rbnHeardIndex) learnBands(now int64, load func(start, end int64) ([]rbnBandSeen, error), pause func(time.Duration)) {
	type hour struct {
		start int64
		tries int
	}
	var queue []hour
	for start := now - rbnLearnHourSec; start >= now-rbnBandMemorySec; start -= rbnLearnHourSec {
		queue = append(queue, hour{start: start})
	}
	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]
		rows, err := load(h.start, h.start+rbnLearnHourSec)
		if err == nil {
			x.learn(rows)
			x.learnedHours.Add(1)
			pause(rbnLearnPause)
			continue
		}
		if h.tries++; h.tries < rbnLearnTries {
			queue = append(queue, h)
		} else {
			logError("RBN receiver bands: the hour from %d stays out after %d tries: %v", h.start, h.tries, err)
		}
		pause(rbnLearnRetryPause)
	}
	logInfo("RBN receiver bands: learned from %d hours of stored reports", x.learnedHours.Load())
}

// rbnHeardStatsBlock is rbn_heard in /api/stats.
type rbnHeardStatsBlock struct {
	Reports        int   `json:"reports"`
	ReportLimit    int   `json:"report_limit"`
	DroppedAtLimit int64 `json:"dropped_at_limit"`
	Receivers      int   `json:"receivers"`
	LearnedHours   int64 `json:"learned_hours"`
	Complete       bool  `json:"complete"`
}

func (x *rbnHeardIndex) stats(now int64) rbnHeardStatsBlock {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return rbnHeardStatsBlock{
		Reports:        x.reports.Len(),
		ReportLimit:    x.maxReports,
		DroppedAtLimit: x.droppedAtLimit.Load(),
		Receivers:      len(x.receivers),
		LearnedHours:   x.learnedHours.Load(),
		Complete:       x.completeLocked(now),
	}
}
