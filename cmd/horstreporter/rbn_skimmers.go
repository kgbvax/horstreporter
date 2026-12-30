package main

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"horstreporter/internal/maidenhead"
)

// RBN skimmer locators and online states. The telnet spot line names the
// skimmer by call only; RBN publishes every skimmer with its grid on the status
// page (an HTML table: call, bands, grid, prefix, continent, zones, first and
// last contact). The grids change rarely, but the online state needs a fresh
// page. The bands column is not read: it names the bands of the last reports,
// not the bands on which the skimmer listens (rbn_heard.go learns those).

const (
	rbnSkimmerListURL      = "https://www.reversebeacon.net/cont_includes/status.php?t=skt"
	rbnSkimmerListInterval = 15 * time.Minute
	rbnSkimmerRetryDelay   = 10 * time.Minute
	rbnSkimmerFetchTimeout = 15 * time.Second
	rbnSkimmerMaxBody      = 4 << 20
	// rbnSkimmerOnlineMaxAge is how long the online states of a page count.
	// The locators of an old page stay in use.
	rbnSkimmerOnlineMaxAge = 3600
)

// rbnSkimmer is one row of the status page.
type rbnSkimmer struct {
	loc    string // upper-case locator
	online bool
}

type rbnSkimmerList struct {
	mu   sync.RWMutex
	list map[string]rbnSkimmer // normalized skimmer call -> row
	// fetchedAt is the unix second of the last successful fetch (0: never).
	fetchedAt atomic.Int64
	failures  atomic.Int64
}

var rbnSkimmers = &rbnSkimmerList{}

var (
	rbnRowPattern  = regexp.MustCompile(`(?is)<tr[^>]*>(.*?)</tr>`)
	rbnCellPattern = regexp.MustCompile(`(?is)<td[^>]*>(.*?)</td>`)
	rbnTagPattern  = regexp.MustCompile(`(?s)<[^>]+>`)
)

// parseRBNSkimmerList reads the status table: cell 0 is the skimmer call,
// cell 2 its grid, cell 8 "online" or the time since the last contact. Rows
// without a valid grid are skipped.
func parseRBNSkimmerList(page string) map[string]rbnSkimmer {
	out := make(map[string]rbnSkimmer, 512)
	for _, row := range rbnRowPattern.FindAllStringSubmatch(page, -1) {
		cells := rbnCellPattern.FindAllStringSubmatch(row[1], 9)
		if len(cells) < 3 {
			continue
		}
		call := normalizeSkimmerCall(cellText(cells[0][1]))
		loc := maidenhead.Normalize(cellText(cells[2][1]))
		if call == "" || loc == "" {
			continue
		}
		// Cell 8 starts with a hidden number for the sort order of the page.
		online := len(cells) > 8 && strings.HasSuffix(cellText(cells[8][1]), " online")
		out[call] = rbnSkimmer{loc: loc, online: online}
	}
	return out
}

func cellText(s string) string {
	return strings.TrimSpace(html.UnescapeString(rbnTagPattern.ReplaceAllString(s, "")))
}

// normalizeSkimmerCall maps a skimmer call to the status page's key: upper
// case without the telnet relay's "-#" marker ("W3LPL-#" -> "W3LPL",
// "VE6WZ-4-#" -> "VE6WZ-4").
func normalizeSkimmerCall(call string) string {
	call = strings.ToUpper(strings.TrimSpace(call))
	return strings.TrimSuffix(call, "-#")
}

// skimmerBaseCall drops a "-<n>" receiver suffix ("VE6WZ-4" -> "VE6WZ").
func skimmerBaseCall(call string) string {
	if i := strings.LastIndexByte(call, '-'); i > 0 {
		return call[:i]
	}
	return call
}

// find returns the row of a skimmer call as it appears in the telnet line
// (already upper case): the exact entry, else the same station without its
// receiver number. It allocates nothing for the common "-#" forms.
func (l *rbnSkimmerList) find(skimmer string) (rbnSkimmer, bool) {
	call := strings.TrimSuffix(skimmer, "-#")
	l.mu.RLock()
	defer l.mu.RUnlock()
	if s, ok := l.list[call]; ok {
		return s, true
	}
	if base := skimmerBaseCall(call); base != call {
		if s, ok := l.list[base]; ok {
			return s, true
		}
	}
	return rbnSkimmer{}, false
}

// lookup returns the grid of a skimmer call.
func (l *rbnSkimmerList) lookup(skimmer string) (string, bool) {
	s, ok := l.find(skimmer)
	return s.loc, ok
}

// online reports whether the page says that a skimmer is online. A page that is
// older than one hour says nothing.
func (l *rbnSkimmerList) online(skimmer string, now int64) bool {
	if now-l.fetchedAt.Load() > rbnSkimmerOnlineMaxAge {
		return false
	}
	s, _ := l.find(skimmer)
	return s.online
}

func (l *rbnSkimmerList) size() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.list)
}

func (l *rbnSkimmerList) set(list map[string]rbnSkimmer, now int64) {
	l.mu.Lock()
	l.list = list
	l.mu.Unlock()
	l.fetchedAt.Store(now)
}

// fetch downloads and parses the list once. An empty parse counts as a
// failure (the page changed shape), so the previous list stays.
func (l *rbnSkimmerList) fetch(client *http.Client, url string) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "horstreporter")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, rbnSkimmerMaxBody))
	if err != nil {
		return err
	}
	list := parseRBNSkimmerList(string(body))
	if len(list) == 0 {
		return fmt.Errorf("no skimmer rows with a grid")
	}
	l.set(list, time.Now().Unix())
	return nil
}

// startRBNSkimmerList refreshes the list forever. Failures retry sooner and
// keep the last good list; only the first failure after a success is logged.
func startRBNSkimmerList(url string) {
	client := &http.Client{Timeout: rbnSkimmerFetchTimeout}
	logged := false
	for {
		wait := rbnSkimmerListInterval
		if err := rbnSkimmers.fetch(client, url); err != nil {
			rbnSkimmers.failures.Add(1)
			if !logged {
				logInfo("RBN skimmer list fetch failed (%s): %v; keeping %d skimmers", url, err, rbnSkimmers.size())
				logged = true
			}
			wait = rbnSkimmerRetryDelay
		} else {
			logInfo("RBN skimmer list: %d skimmers with a grid", rbnSkimmers.size())
			logged = false
		}
		time.Sleep(wait)
	}
}
