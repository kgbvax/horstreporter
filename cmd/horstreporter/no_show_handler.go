package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	noShowAnswerSec   = 20 // one evaluation per area and this many seconds
	noShowHistoryWait = 8 * time.Second
	noShowAlmanacWait = 2 * time.Second
	noShowAnswerWait  = 15 * time.Second
)

var noShowAnswers = newAsyncCache[noShowResponse](256, noShowAnswerWait, "no-show answer")

// noShowWorldMemo keeps the newest worldwide total: it is the same for every
// area, and counting it walks the whole window.
type noShowWorldMemo struct {
	mu    sync.Mutex
	key   int64
	value float64
}

var noShowWorld noShowWorldMemo

func (m *noShowWorldMemo) total(history []MQTTMessage, from, now int64) float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if key := now / noShowAnswerSec; key != m.key {
		m.key, m.value = key, noShowWorldTotal(history, from, now)
	}
	return m.value
}

// noShowSlots limits the evaluations of different areas that run at once: each
// one reads the history from Postgres and walks the live window.
var noShowSlots = make(chan struct{}, 3)

// noShowGrid resolves a locator or a callsign to its 4-character square, ""
// when the place is not known. The centre of a callsign's country is not the
// operator's place, so it does not count.
func noShowGrid(qth string) string {
	if validAlmanacLocator(qth) {
		return qth[:4]
	}
	if s := almanacSvc; s != nil && s.resolve != nil {
		if area, err := s.resolve(qth); err == nil && !area.Approximate() {
			return area.Grid4
		}
	}
	return ""
}

// noShowAlmanac reads the Almanac, nil when it is not there within
// noShowAlmanacWait. A cold read takes longer and then fills its cache.
func noShowAlmanac(ctx context.Context, grid4 string) *almanacSnapshot {
	done := make(chan *almanacSnapshot, 1)
	go func() {
		snap, err := almanacSvc.get(ctx, grid4, -1)
		if err != nil {
			done <- nil
			return
		}
		done <- &snap
	}()
	select {
	case snap := <-done:
		return snap
	case <-time.After(noShowAlmanacWait):
		return nil
	}
}

// noShowAt evaluates one square at wall-clock second wallNow.
func noShowAt(ctx context.Context, grid4 string, wallNow int64) noShowResponse {
	lag, _ := pskrFeedLag.estimate(wallNow)
	if lag < feedLagApplyMinSec {
		lag = 0
	}
	openingsUnknown := false
	index := geomagLatest.Load()
	in := noShowInput{Now: wallNow - min(lag, noShowMaxLagSec), LagSec: lag, Storm: index.stormAt(wallNow), Recovery: noShowRecovery(grid4, index.recoveryAt(wallNow))}
	if grid4 != "" && lag <= noShowMaxLagSec {
		squares := noShowSquares(grid4)
		in.History = noShowHistoryFor(squares, in.Now, noShowHistoryWait)
		if in.History != nil {
			from := in.Now - noShowWindowMinutes*60
			history, release := snapshotPropIntelHistory(in.Now, noShowWindowMinutes)
			defer release()
			_, _, _, in.Live, _ = scanPropIntelV2WindowMode(history, []propIntelSourceProfile{propIntelProfilesByName["pskr"]}, squares, nil, in.Now, from, from, true, 0)
			in.LiveWorld = noShowWorld.total(history, from, in.Now)
			in.Home = string(regionFromLocatorCached(grid4))
			in.Closed = func(missing []propIntelCellKey) map[propIntelCellKey]bool {
				// Beacon reports do not share the PSKReporter lag.
				return noShowClosed(history, squares, from, wallNow, missing)
			}
			in.NextOpening = func(skip map[propIntelCellKey]bool, prefer map[string]bool) *noShowOpening {
				snap := noShowAlmanac(ctx, grid4)
				if snap == nil {
					openingsUnknown = true
					return nil
				}
				// The same rules as the list, from the values read above.
				facts := newAlmanacFacts(almanacFactsInput{
					At: in.Now, LagSec: lag, CompleteFrom: liveHistoryCompleteFrom(),
					History: in.History, Live: in.Live, LiveWorld: in.LiveWorld, Home: in.Home,
				})
				return noShowNextOpening(almanacAgenda(snap.typical, snap.today, wallNow, facts), skip, prefer)
			}
		}
	}
	out := evaluateNoShow(in)
	out.OpeningsUnknown = openingsUnknown
	if grid4 == "" {
		// A callsign without a known square: there is no area to look at.
		out.Paths.Status, out.Paths.Reason = noShowTooLittle, "no_square"
		if !out.Storm.Active {
			out.State = noShowTooLittle
		}
	}
	out.Grid4, out.GeneratedAt, out.FeedLagSeconds = grid4, wallNow, lag
	return out
}

// noShowHandler serves /api/no_show?qth=<locator|callsign>. The area is always
// the 3×3 squares around the QTH, so every client gets the same answer.
func noShowHandler(w http.ResponseWriter, r *http.Request) {
	qth, _ := resolveQTHQuery(r)
	if qth == "" {
		http.Error(w, "qth required", http.StatusBadRequest)
		return
	}
	grid4 := noShowGrid(qth)
	now := time.Now().Unix()
	e := noShowAnswers.get(grid4+"|"+strconv.FormatInt(now/noShowAnswerSec, 10), func(ctx context.Context) (noShowResponse, error) {
		select {
		case noShowSlots <- struct{}{}:
			defer func() { <-noShowSlots }()
		case <-ctx.Done():
			return noShowResponse{}, ctx.Err()
		}
		return noShowAt(ctx, grid4, now), nil
	})
	if !e.wait(noShowAnswerWait) {
		http.Error(w, "no-show evaluation unavailable", http.StatusServiceUnavailable)
		return
	}
	out := e.val
	out.QTH = qth
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
