package main

import (
	"bytes"
	"context"
	"flag"
	"io/fs"
	"log"
	"net/http"
	_ "net/http/pprof"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"horstreporter"
	"horstreporter/internal/cty"
	"horstreporter/internal/httpx"
	"horstreporter/internal/qrzlookup"

	"golang.org/x/crypto/acme/autocert"
	"gopkg.in/natefinch/lumberjack.v2"
)

// maskDSN redacts the password in a DSN so it can be logged safely. It handles
// both URL-style DSNs (postgres://user:pw@host/db) and libpq key-value form
// ("host=… password=…"), which url.Parse does not treat as credentials.
var dsnPasswordKVRe = regexp.MustCompile(`(?i)(password\s*=\s*)("[^"]*"|'[^']*'|\S+)`)

func maskDSN(dsn string) string {
	masked := dsn
	if u, err := url.Parse(dsn); err == nil && u.User != nil {
		if _, hasPw := u.User.Password(); hasPw {
			u.User = url.UserPassword(u.User.Username(), "***")
			masked = u.String()
		}
	}
	return dsnPasswordKVRe.ReplaceAllString(masked, `${1}***`)
}

// dsnSource reports where the effective Postgres DSN came from, for an
// audit-friendly startup log line that never prints the secret itself.
func dsnSource(flagVal string) string {
	if strings.TrimSpace(flagVal) != "" {
		return "flag -dx-postgres-dsn"
	}
	if strings.TrimSpace(os.Getenv("DX_POSTGRES_DSN")) != "" {
		return "env DX_POSTGRES_DSN"
	}
	return "built-in default"
}

// loadCtyResolver returns the cty.dat resolver for DXCC entity lookup.
// It uses the embedded cty.dat by default; a non-empty path overrides
// it with a file (e.g. a fresher cty.dat) when readable.
func loadCtyResolver(path string) *cty.Resolver {
	if path != "" {
		if f, err := os.Open(path); err == nil {
			defer f.Close()
			if r, err := cty.Parse(f); err == nil {
				logInfo("cty.dat loaded from %s", path)
				return r
			} else {
				logInfo("cty.dat parse failed (%s): %v — falling back to embedded", path, err)
			}
		} else {
			logInfo("cty.dat not readable (%s): %v — falling back to embedded", path, err)
		}
	}
	r, err := cty.Parse(bytes.NewReader(horstreporter.CtyData))
	if err != nil {
		logInfo("embedded cty.dat parse failed: %v (labelling disabled)", err)
		return nil
	}
	logInfo("cty.dat: using embedded (%d bytes)", len(horstreporter.CtyData))
	return r
}

var compressStream bool
var dxBaseline *DxBaselineEngine
var wsprClimatology *WsprClimatologyEngine
var streamAccounting = &streamAccountingState{}
var propIntelAccounting = &propIntelAccountingState{}

const defaultLiveHistoryRetentionMinutes = 60

// propIntelAccountingState tracks /api/prop_intel request, error, and
// surge-detection counters. Mirrors the per-ingest accounting pattern
// (streamAccountingState / rbnAccountingState): atomic.Int64 fields
// with a snapshot() helper, surfaced via statsHandler under the
// prop_intel.* JSON keys. See U6 of the Propagation Intelligence Layer plan.
type propIntelAccountingState struct {
	requests       atomic.Int64
	errors         atomic.Int64
	surgesDetected atomic.Int64
}

func (a *propIntelAccountingState) snapshot() (requests, errors, surgesDetected int64) {
	requests = a.requests.Load()
	errors = a.errors.Load()
	surgesDetected = a.surgesDetected.Load()
	return
}

var maxClients int
var logLevel = "INFO"
var liveHistoryRetentionMinutes = defaultLiveHistoryRetentionMinutes

type streamAccountingState struct {
	sessionsStarted   atomic.Int64
	sessionsCompleted atomic.Int64
	activeSessions    atomic.Int64
	bytesTotal        atomic.Int64

	// Wire-level counters (v1 and v2), including sessions still open.
	bytesWire     atomic.Int64 // post-gzip bytes written to stream responses
	historyBytes  atomic.Int64 // post-gzip bytes of the initial history dumps
	spotsSent     atomic.Int64
	framesFlushed atomic.Int64
	resumeDelta   atomic.Int64
	resumeFull    atomic.Int64
}

func (a *streamAccountingState) startSession() {
	a.sessionsStarted.Add(1)
	a.activeSessions.Add(1)
}

func (a *streamAccountingState) completeSession(bytes int64) {
	if bytes < 0 {
		bytes = 0
	}
	a.bytesTotal.Add(bytes)
	a.sessionsCompleted.Add(1)
	a.activeSessions.Add(-1)
}

func (a *streamAccountingState) snapshot() (started, completed, active, bytesTotal int64, avgBytes float64) {
	started = a.sessionsStarted.Load()
	completed = a.sessionsCompleted.Load()
	active = a.activeSessions.Load()
	bytesTotal = a.bytesTotal.Load()
	if completed > 0 {
		avgBytes = float64(bytesTotal) / float64(completed)
	}
	return
}

func init() {
	if lvl := os.Getenv("LOG_LEVEL"); lvl != "" {
		logLevel = strings.ToUpper(lvl)
	}
}

func moduleFromCaller(skip int) string {
	_, file, _, ok := runtime.Caller(skip)
	if !ok {
		return "UNKNOWN"
	}
	base := filepath.Base(file)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	name = strings.ReplaceAll(name, "-", "_")
	if name == "" {
		return "UNKNOWN"
	}
	return strings.ToUpper(name)
}

func logWithLevel(level, format string, v ...interface{}) {
	module := moduleFromCaller(3)
	prefix := "[" + level + "][" + module + "] " + format
	log.Printf(prefix, v...)
}

func logDebug(format string, v ...interface{}) {
	if logLevel == "DEBUG" {
		logWithLevel("DEBUG", format, v...)
	}
}

func logInfo(format string, v ...interface{}) {
	if logLevel == "DEBUG" || logLevel == "INFO" {
		logWithLevel("INFO", format, v...)
	}
}

func logError(format string, v ...interface{}) {
	logWithLevel("ERROR", format, v...)
}

func logFatal(format string, v ...interface{}) {
	module := moduleFromCaller(3)
	prefix := "[FATAL][" + module + "] " + format
	log.Fatalf(prefix, v...)
}

func main() {
	// Soft heap limit: on the memory-constrained prod box (3.8GB, Postgres
	// alongside) the GC's GOGC=100 target let RSS balloon past what the box
	// can host and the OOM killer fired in a crash loop during evening FT8
	// peaks (Sep 4). The limit makes GC run before the balloon crosses the
	// box budget; it is soft, so the process still exceeds it if it must.
	// An explicit GOMEMLIMIT env var takes precedence.
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(2400 << 20)
	}
	port := flag.String("port", "8080", "HTTP/HTTPS server port")
	certFile := flag.String("cert", "", "Path to TLS certificate file")
	keyFile := flag.String("key", "", "Path to TLS key file")
	domain := flag.String("domain", "", "Domain for Let's Encrypt (enables automatic TLS)")
	dev := flag.Bool("dev", false, "Enable development mode (disables caching of static files)")
	flag.BoolVar(&compressStream, "compress", true, "Enable gzip compression for the SSE stream, JSON API responses and static assets (use -compress=false to disable)")
	enablePprof := flag.Bool("pprof", false, "Enable pprof profiling on localhost:6060")
	logLevelFlag := flag.String("log-level", "", "Log level: DEBUG, INFO, WARN (default: INFO if env LOG_LEVEL not set)")
	logFile := flag.String("log-file", "", "Path to the log file (enables file logging with rotation)")
	logMaxAge := flag.Int("log-max-age", 30, "Maximum number of days to retain old log files")
	logMaxBackups := flag.Int("log-max-backups", 7, "Maximum number of old log files to retain")
	logMaxSize := flag.Int("log-max-size", 100, "Maximum size in megabytes of the log file before it gets rotated")
	flag.IntVar(&maxClients, "max-clients", 150, "Maximum number of concurrent SSE clients (0 = unlimited)")
	dxBaselineFile := flag.String("dx-baseline-file", "dx_baseline.json", "Path to persistent DX baseline bucket storage")
	wsprClimatologyFile := flag.String("wspr-climatology-file", "wspr_climatology.json", "Path to persistent WSPR climatology bucket storage (JSONL fallback when Postgres is not configured)")
	propBaselineFile := flag.String("prop-baseline-file", "prop_baseline.json", "Path to persistent unified per-source climatology storage (JSONL fallback when Postgres is not configured); imports -wspr-climatology-file as WSPR seed on first run")
	dxPostgresDSN := flag.String("dx-postgres-dsn", "", "Postgres DSN for DX baseline and raw spot storage (falls back to env DX_POSTGRES_DSN, then the built-in default; keep secrets out of argv via the env var)")
	dxPostgresFailFast := flag.Bool("dx-postgres-fail-fast", true, "Exit immediately when Postgres init/migration fails")
	mcpEnable := flag.Bool("mcp-enable", false, "Serve a read-only Model Context Protocol endpoint at /mcp (streamable HTTP, stateless)")
	mcpDefaultQTHFlag := flag.String("mcp-default-qth", "", "Locator or callsign the /mcp tools use when a call carries no qth")
	rbnEnable := flag.Bool("rbn-enable", false, "Enable optional RBN (Reverse Beacon Network) CW/RTTY telnet ingest")
	rbnEndpoint := flag.String("rbn-endpoint", "telnet.reversebeacon.net:7000", "RBN raw telnet endpoint (host:port). :7000 = CW/RTTY no-auth; :7001 = FT8 (redundant with PSKReporter)")
	rbnCallsign := flag.String("rbn-callsign", "", "Callsign sent at the RBN relay's \"enter your call\" prompt (required-in-practice to get a spot stream; no password/auth). Falls back to env RBN_CALLSIGN")
	rbnReconnectSeconds := flag.Int("rbn-reconnect-seconds", 15, "Delay before reconnecting to RBN after disconnect")
	rbnVerbose := flag.Bool("rbn-verbose", false, "Enable verbose RBN connection logging")
	rbnSkimmerURL := flag.String("rbn-skimmer-list-url", rbnSkimmerListURL, "RBN skimmer status page that lists each skimmer's grid and online state (fetched every 15 min while -rbn-enable)")
	qrzUsername := flag.String("qrz-username", "", "QRZ.com XML username for RBN callsign locator lookups (needs an XML subscription). Falls back to env QRZ_USERNAME")
	qrzPassword := flag.String("qrz-password", "", "QRZ.com XML password. Falls back to env QRZ_PASSWORD (prefer the env var: flags show in ps)")
	geomagEnable := flag.Bool("geomag-enable", true, "Poll the planetary magnetic index (Kp and Hp30, GFZ Potsdam) every 10 minutes for /api/geomag and the storm part of /api/no_show, and keep the Kp history in Postgres.")
	solarEnable := flag.Bool("solar-enable", true, "Poll the effective sunspot number (prop.kc2g.com, every 30 minutes) and the predicted one (NOAA SWPC, daily) for /api/solar, which the VOACAP forecast of the page uses. Without it the embedded monthly table answers.")
	wsprEnable := flag.Bool("wspr-enable", false, "Enable optional WSPR ingest (wspr.live ClickHouse HTTP interface)")
	wsprEndpoint := flag.String("wspr-endpoint", "https://db1.wspr.live", "WSPR ClickHouse HTTP endpoint (base URL)")
	wsprPollSeconds := flag.Int("wspr-poll-seconds", 60, "Seconds between WSPR polls (wspr.live rate-limits to ~20 req/min)")
	wsprVerbose := flag.Bool("wspr-verbose", false, "Enable verbose WSPR polling logs")
	ctyPath := flag.String("cty-path", os.Getenv("CTY_DAT_PATH"), "Path to AD1C cty.dat for DXCC entity lookup (empty uses the embedded copy)")
	liveHistoryRetentionFlag := flag.Int("live-history-minutes", defaultLiveHistoryRetentionMinutes, "Maximum age of retained live spots in minutes")
	dxBaselineMaxEventsFlag := flag.Int("dx-baseline-max-events", defaultDxBaselineMaxEvents, "Maximum number of retained DX baseline events")
	dxRawSpotRetentionDaysFlag := flag.Int("dx-raw-spot-retention-days", 4, "Delete dx_raw_spots rows older than this many days (0 disables retention).")
	// 35d covers the 30-day regionCalendarStats / WsprRegionCalendarStats lookback
	// (propIntelRegionBaselineDaysBack = 30) with headroom.
	dxRegionBaselineRetentionDaysFlag := flag.Int("dx-region-baseline-retention-days", 35, "Delete rows of dx_region_baseline_daily, dx_station_halfhour and dx_station_halfhour_coverage older than this many day_index days (0 disables retention). The station tables also wait until station_record_months has the month.")
	// Almanac seasonal record (U3): folds final days of dx_region_baseline_daily
	// into the permanent packed record and gates that table's prune by the fold
	// watermark. Runs on its own ticker, independent of the retention flag.
	almanacFoldEnableFlag := flag.Bool("almanac-fold-enable", true, "Fold final days of dx_region_baseline_daily into the permanent Almanac seasonal record and gate that table's retention prune by the fold watermark (false: no fold, prune ungated).")
	almanacDiskPathFlag := flag.String("almanac-disk-path", "", "Filesystem path whose disk usage gates the Almanac prune grace period (prod: the Postgres data directory). Unset or unreadable counts as over 80% full: the 7-day grace is skipped.")
	// Almanac WSPR archive backfill (U5); the parsed areas also gate the
	// drill-down's WSPR layer and are pre-warmed after each fold.
	almanacWSPRBackfillAreasFlag := flag.String("almanac-wspr-backfill-areas", "",
		"Comma-separated grid4 areas (e.g. JO32) whose r=2 ring gets the Almanac WSPR layer backfilled from the wspr.live archive. Empty = off.")
	almanacWSPRBackfillYearsFlag := flag.Int("almanac-wspr-backfill-years", 3,
		"How many years of complete months the Almanac WSPR backfill covers (newest first; never before 2008-03).")
	// Almanac SNR backfill (almanac_snr_backfill.go): one-off, guarded by
	// dx_meta almanac_snr_backfill_done. The cutoff (the SNR columns' add
	// time) is recorded in dx_meta by the ALTER; the deploy that added the
	// columns before that record existed (prod) needs it passed explicitly:
	// -almanac-snr-backfill-cutoff-unix 1790609737 (2026-09-28 15:35:37 UTC).
	almanacSNRBackfillFlag := flag.Bool("almanac-snr-backfill", true,
		"One-off: backfill the Almanac SNR counters of dx_region_baseline_daily from dx_raw_spots for the days before the SNR collection start, re-fold them and lower almanac_snr_since_day (false: skip).")
	almanacSNRBackfillCutoffFlag := flag.Int64("almanac-snr-backfill-cutoff-unix", 0,
		"Unix time the SNR columns were added (live SNR counting start) for the SNR backfill's partial deploy day; 0 = dx_meta almanac_snr_columns_added_unix. Prod: 1790609737.")
	pushTrustedProxyCIDRFlag := flag.String("push-trusted-proxy-cidr", "", "Comma-separated CIDR ranges of trusted TLS-terminating proxies whose X-Forwarded-For header is honored for per-IP rate limiting of /api/history (e.g. \"10.0.0.0/8,172.16.0.0/12\"). When unset, X-Forwarded-For is NOT trusted and the client IP is taken from RemoteAddr — this prevents spoofed-XFF rate-limit bypass. (The name predates the removal of Web Push.)")
	almanacRecordRepairFlag := flag.Bool("almanac-record-repair", true,
		"Store the days that dx_region_baseline_daily still holds again with complete counts (needs -almanac-fold-enable and -almanac-disk-path; false: skip).")
	flag.StringVar(&recordCopyStatusPath, "record-copy-status", "",
		"File that scripts/record-export.sh writes after a good copy of the permanent tables; its age is shown in /api/stats. Empty = not shown.")
	reportArchiveDirFlag := flag.String("report-archive-dir", "",
		"Directory for one Parquet file per UTC day with all PSKReporter reports (docs/runbooks/report-archive.md). Raw reports are then deleted only after the file of their day is complete. Empty = no archive.")
	reportArchiveDiskPathFlag := flag.String("report-archive-disk-path", "",
		"A path on the volume of dx_raw_spots: when that volume is 90% full, raw reports are deleted at their normal age without a file. Empty = the volume of -report-archive-dir.")
	reportArchiveArrivedFlag := flag.String("report-archive-arrived-file", "",
		"File in which scripts/archive-export.sh lists the days that arrived at the home machine, for /api/stats.")
	flag.Parse()
	// hub.history starts empty; the startup backfill (if any) moves this back.
	liveHistoryCompleteSince.Store(time.Now().Unix())

	// Override logLevel from flag if provided
	if *logLevelFlag != "" {
		logLevel = strings.ToUpper(*logLevelFlag)
	}

	// Configure log file early so all startup messages (Postgres init, backfill, etc.) go to the file.
	if *logFile != "" {
		log.SetOutput(&lumberjack.Logger{
			Filename:   *logFile,
			MaxSize:    *logMaxSize,
			MaxBackups: *logMaxBackups,
			MaxAge:     *logMaxAge,
			Compress:   true,
		})
		logInfo("Logging configured to write to file: %s (MaxAge: %d days, MaxBackups: %d, MaxSize: %d MB)", *logFile, *logMaxAge, *logMaxBackups, *logMaxSize)
	}

	if *liveHistoryRetentionFlag > 0 {
		liveHistoryRetentionMinutes = *liveHistoryRetentionFlag
	}
	if *dxBaselineMaxEventsFlag > 0 {
		dxBaselineMaxEvents = *dxBaselineMaxEventsFlag
	}

	// Configure the trusted-proxy allowlist for X-Forwarded-For handling
	// in per-IP rate limiting (/api/history). Without this, XFF is never trusted, so a
	// spoofed X-Forwarded-For header cannot rotate the rate-limit key.
	if *pushTrustedProxyCIDRFlag != "" {
		if err := setTrustedProxies(strings.Split(*pushTrustedProxyCIDRFlag, ",")); err != nil {
			log.Fatalf("invalid -push-trusted-proxy-cidr: %v", err)
		}
	}

	// Resolve the Postgres DSN: explicit flag wins (for ad-hoc/dev), then the
	// DX_POSTGRES_DSN env var (the production path — keeps the secret out of
	// argv / systemctl status), then the built-in default.
	dxPostgresDSNResolved := strings.TrimSpace(*dxPostgresDSN)
	if dxPostgresDSNResolved == "" {
		dxPostgresDSNResolved = strings.TrimSpace(os.Getenv("DX_POSTGRES_DSN"))
	}
	if dxPostgresDSNResolved == "" {
		dxPostgresDSNResolved = defaultDxPostgresDSN
	}

	logInfo("DX postgres DSN source: %s", dsnSource(*dxPostgresDSN))

	dxBaseline = newDxBaselineEngine(strings.TrimSpace(*dxBaselineFile))
	// Wire the prop_intel engine to the same baseline so it can reuse the
	// Postgres store (regionCalendarStats). Set up early so the handler
	// always has a baseline reference even if EnablePostgres fails below.
	propIntel.baseline = dxBaseline
	// The first FT8 climatology load takes seconds (8-19 s on prod); start it
	// once startup has settled instead of on the first request.
	time.AfterFunc(20*time.Second, propIntel.WarmFT8)
	// Construct the WSPR climatology engine. JSONL fallback path is always
	// set; the Postgres store is wired after EnablePostgres succeeds.
	wsprClimatology = newWsprClimatologyEngine(strings.TrimSpace(*wsprClimatologyFile))
	if err := wsprClimatology.Load(); err != nil {
		logInfo("WSPR climatology JSONL load failed (continuing with empty buckets): %v", err)
	}
	// Unified per-source climatology (v2). Imports the v1 WSPR JSONL as its
	// WSPR seed; a distinct engine/table from wsprClimatology (both stay live).
	propBaseline = newPropBaselineEngine(strings.TrimSpace(*propBaselineFile), strings.TrimSpace(*wsprClimatologyFile))
	if err := propBaseline.Load(); err != nil {
		logInfo("prop baseline JSONL load failed (continuing with empty buckets): %v", err)
	}
	// Wire the DXCC cty.dat resolver into the baseline engine so the regional
	// baseline can derive the operator's region for callsign targets (DXCC
	// entity centroid → region). The cty resolver is always available
	// (embedded cty.dat).
	dxBaseline.SetCtyResolver(loadCtyResolver(strings.TrimSpace(*ctyPath)))
	// Set by the startup spot-cache backfill below; recorded as the live
	// history's gap/completeness when ingest starts.
	var backfilledThrough int64
	backfillLanded := false
	if err := dxBaseline.EnablePostgres(dxPostgresDSNResolved); err != nil {
		if *dxPostgresFailFast {
			logFatal("DX postgres init failed (dsn=%s, fail-fast=true): %v", maskDSN(dxPostgresDSNResolved), err)
		}
		logInfo("DX postgres init failed (dsn=%s, fail-fast=false). Continuing with in-memory fallback: %v", maskDSN(dxPostgresDSNResolved), err)
	} else {
		logInfo("DX postgres initialized (dsn=%s)", maskDSN(dxPostgresDSNResolved))
		// /api/almanac reader (U2), started before the fold so the fold's
		// post-run pre-warm sees almanacSvc (happens-before).
		if st := dxBaseline.Store(); st != nil {
			almanacAreas, err := parseAlmanacWSPRBackfillAreas(*almanacWSPRBackfillAreasFlag)
			if err != nil {
				logError("almanac WSPR backfill disabled: %v", err)
				almanacAreas = nil
			}
			almanacSvc = startAlmanacService(st, dxBaseline.resolveAlmanacArea, almanacAreas)
			// WSPR archive backfill (U5): no-op unless -almanac-wspr-backfill-areas is set.
			startAlmanacWSPRBackfill(context.Background(), st, *wsprEndpoint, *almanacDiskPathFlag,
				almanacAreas, *almanacWSPRBackfillYearsFlag)
			if *almanacFoldEnableFlag {
				folder := startAlmanacFold(st, *almanacDiskPathFlag, almanacAreas)
				if *almanacRecordRepairFlag {
					startAlmanacRecordRepair(st, folder, *almanacDiskPathFlag)
				}
			}
			// One-off SNR backfill (background, after a start delay).
			if *almanacSNRBackfillFlag {
				startAlmanacSNRBackfill(st, *almanacSNRBackfillCutoffFlag)
			}
		}
		// Wire the WSPR climatology to the same Postgres pool and ensure the
		// wspr_region_baseline_daily table exists.
		wsprClimatology.SetStore(dxBaseline.Store())
		if st := dxBaseline.Store(); st != nil {
			if err := st.ensureWsprRegionBaseline(context.Background()); err != nil {
				logInfo("WSPR climatology table creation failed (continuing with in-memory fallback): %v", err)
				wsprClimatology.SetStore(nil)
			} else {
				logInfo("WSPR climatology Postgres table ensured (wspr_region_baseline_daily)")
				stopCh := make(chan struct{})
				go wsprClimatology.FlushPendingAsync(30*time.Second, stopCh)
				_ = stopCh
				wsprClimatology.WarmStats()
			}
			// Unified per-source climatology (v2): same pool, own table.
			propBaseline.SetStore(dxBaseline.Store())
			if st := dxBaseline.Store(); st != nil {
				if err := st.ensurePropRegionBaseline(context.Background()); err != nil {
					logInfo("prop baseline table creation failed (continuing with in-memory fallback): %v", err)
					propBaseline.SetStore(nil)
				} else {
					logInfo("prop baseline Postgres table ensured (prop_region_baseline_daily)")
					stopCh := make(chan struct{})
					go propBaseline.FlushPendingAsync(30*time.Second, stopCh)
					_ = stopCh
					propBaseline.WarmStats()
					// Seed non-WSPR sources from dx_raw_spots (resumable,
					// day-chunked, idempotent — see prop_baseline_backfill.go).
					st.startPropBaselineBackfill()
				}
			}
		}
		// Station counts per half hour (station_store.go). A failure here is not
		// fatal: the queue creates the tables again before its first write.
		if st := dxBaseline.Store(); st != nil {
			stationHalfHours = newStationHalfHourQueue(st.ensureStationHalfHours, st.writeStationHalfHour)
			if err := st.ensureStationHalfHours(context.Background()); err != nil {
				logError("station count tables: creation failed (will retry): %v", err)
			}
			go stationHalfHours.run()
			// The prune below asks its tables, so they are created now.
			stationRecord = &stationRecorder{store: st, queue: stationHalfHours}
			if err := st.ensureStationRecord(context.Background()); err != nil {
				logError("station record tables: creation failed (will retry): %v", err)
			}
			go stationRecord.run()
		}
		backfillMinutes := liveHistoryRetentionMinutes
		if backfillMinutes <= 0 {
			backfillMinutes = defaultLiveHistoryRetentionMinutes
		}
		// Load the window in 15-minute chunks, copied into ONE slice
		// preallocated from a count query. Peak memory is then the live
		// set + one chunk: materializing the whole window at once, or
		// appending chunk-by-chunk (repeated multi-GB reallocs), transiently
		// doubled RSS and OOM-killed the memory-constrained prod box in a
		// ~90s crash loop during evening FT8 peaks.
		const backfillChunkMinutes = 15
		windowEnd := time.Now().Unix()
		windowStart := windowEnd - int64(backfillMinutes*60)
		count, err := dxBaseline.CountSpotsBetweenFiltered(windowStart, windowEnd)
		if err != nil {
			logInfo("Startup spot-cache backfill count failed, continuing uncounted: %v", err)
		}
		merged := make([]MQTTMessage, 0, count+count/20+1024)
		totalLoaded := 0
		var backfillErr error
		for chunkStart := windowStart; chunkStart < windowEnd; chunkStart += backfillChunkMinutes * 60 {
			chunkEnd := chunkStart + backfillChunkMinutes*60
			if chunkEnd > windowEnd {
				chunkEnd = windowEnd
			}
			cached, err := dxBaseline.LoadSpotsBetweenFiltered(chunkStart, backfillQueryEnd(chunkEnd, windowEnd))
			if err != nil {
				backfillErr = err
				break
			}
			for i := range cached {
				if cached[i].T > backfilledThrough {
					backfilledThrough = cached[i].T
				}
				if !keepStoredSpot(cached[i]) {
					continue
				}
				merged = append(merged, cached[i])
				totalLoaded++
			}
		}
		if backfillErr != nil {
			logInfo("Startup spot-cache backfill failed after %d spots (last %d minutes): %v", totalLoaded, backfillMinutes, backfillErr)
		} else if totalLoaded > 0 {
			hub.Lock()
			hub.replaceHistoryLocked(merged)
			wsprSeen.seedFromHistory(merged, time.Now().Unix())
			hub.Unlock()
			liveHistoryCompleteSince.Store(windowStart)
			backfillLanded = true
			logInfo("Startup spot-cache backfill loaded %d spots from dx_raw_spots (last %d minutes)", totalLoaded, backfillMinutes)
		} else {
			logInfo("Startup spot-cache backfill found no spots in dx_raw_spots for the last %d minutes", backfillMinutes)
		}
	}

	if *enablePprof {
		go func() {
			logInfo("Starting internal pprof server on localhost:6060")
			if err := http.ListenAndServe("localhost:6060", nil); err != nil {
				logError("pprof server exited: %v", err)
			}
		}()
	}

	// hub.history now holds the backfilled window (if any) and nothing from
	// its newest spot until ingest starts here: the old process's unflushed
	// tail, the restart downtime and the startup work above. Record that gap
	// so the band-vs-normal ratio doesn't count it as quiet air; without a
	// backfill, history is complete only from now on.
	ingestStart := time.Now().Unix()
	if backfillLanded && backfilledThrough > 0 {
		liveHistoryGapStart.Store(backfilledThrough)
		liveHistoryGapEnd.Store(ingestStart)
	} else {
		liveHistoryCompleteSince.Store(ingestStart)
	}
	dxBaseline.ExpectSource("mqtt")
	recordProgramStop()
	go startMQTT()

	// The callsign cache, fed from PSKReporter/WSPR history: /api/call_square
	// and /api/chase_check read it on every server, RBN only when enabled.
	go startCallLocatorWalker()

	// Station counts per block and band. They start after the backfill and the
	// gap record above, which decide which minutes count as complete.
	go runStationCounts(hub, stationCounts, stationHalfHours)

	if *geomagEnable {
		go runGeomagPoller()
		if st := geomagHistory(); st != nil {
			go runGeomagSync(st)
		}
	}

	if *solarEnable {
		go runSolarPoller()
	}

	// Optional RBN and WSPR ingests.
	if *rbnEnable || *wsprEnable {
		if *rbnEnable {
			dxBaseline.ExpectSource("rbn")
			rbnCall := strings.TrimSpace(*rbnCallsign)
			if rbnCall == "" {
				rbnCall = strings.TrimSpace(os.Getenv("RBN_CALLSIGN"))
			}
			// RBN only needs a callsign for identification at the relay prompt (no
			// password). Legacy fallback: the DX-cluster ingest is gone, but prod may
			// still carry the station callsign only in DXCLUSTER_USERNAME (its old
			// env var), so keep reading it when -rbn-callsign/RBN_CALLSIGN is unset.
			if rbnCall == "" {
				rbnCall = strings.TrimSpace(os.Getenv("DXCLUSTER_USERNAME"))
			}
			// Locators for the call-only RBN spots: the skimmer list, the
			// callsign cache (its walker runs always, see above) and, with
			// credentials, QRZ lookups (call_locators.go).
			go startRBNSkimmerList(strings.TrimSpace(*rbnSkimmerURL))
			// Which receiver listens on which band, for /api/cw_heard.
			if st := dxBaseline.Store(); st != nil {
				go rbnHeard.learnBands(time.Now().Unix(), st.loadRBNReceiverBands, time.Sleep)
			}
			if client := qrzlookup.NewClient(firstNonEmpty(*qrzUsername, os.Getenv("QRZ_USERNAME")), firstNonEmpty(*qrzPassword, os.Getenv("QRZ_PASSWORD"))); client != nil {
				w := newQRZWorker(client, callLocators, dxBaseline.callLocatorStore())
				qrzLookups = w
				go func() {
					if n := w.loadPersisted(); n > 0 {
						logInfo("QRZ: loaded %d cached callsign locators", n)
					}
					w.run()
				}()
				logInfo("QRZ callsign lookups enabled for RBN")
			}
			reconnectDelay := time.Duration(*rbnReconnectSeconds) * time.Second
			go startRBNIngest(rbnConfig{
				Enabled:        true,
				Endpoint:       strings.TrimSpace(*rbnEndpoint),
				ReconnectDelay: reconnectDelay,
				Verbose:        *rbnVerbose,
				Callsign:       rbnCall,
			})
		}

		if *wsprEnable {
			dxBaseline.ExpectSource("wspr")
			go startWSPRIngest(wsprConfig{
				Enabled:     true,
				Endpoint:    strings.TrimSpace(*wsprEndpoint),
				PollSeconds: *wsprPollSeconds,
				Verbose:     *wsprVerbose,
			})
		}
	}

	go func() {
		for range time.Tick(5 * time.Minute) {
			pruneLiveHistory(time.Now().Unix(), liveHistoryRetentionMinutes)
			rbnHeard.prune(time.Now().Unix())
		}
	}()

	// WSPR climatology JSONL save loop (fallback when Postgres is nil).
	go wsprClimatology.SaveLoop(5*time.Minute, nil)
	go propBaseline.SaveLoop(5*time.Minute, nil)

	appMux := http.NewServeMux()
	var fileServer http.Handler
	if *dev {
		logInfo("Development mode enabled: Serving static files directly from the disk.")
		fileServer = http.FileServer(http.Dir("static"))
		appMux.Handle("/", noCache(fileServer))
	} else {
		staticFS, err := fs.Sub(horstreporter.StaticFiles, "static")
		if err != nil {
			logFatal("Failed to load embedded static files: %v", err)
		}
		appMux.Handle("/", cachedStaticHandler(staticFS))
	}
	appMux.HandleFunc("/api/stream", streamHandler)
	appMux.HandleFunc("/api/stats", statsHandler)
	appMux.HandleFunc("/api/dx_conditions", dxConditionsHandler)
	appMux.HandleFunc("/api/hot_bands", hotBandsHandler)
	appMux.HandleFunc("/api/no_show", noShowHandler)
	appMux.HandleFunc("/api/geomag", geomagHandler)
	appMux.HandleFunc("/api/solar", solarHandler)
	appMux.HandleFunc("/api/prop_intel", propIntelHandler)
	appMux.HandleFunc("/api/prop_intel/summary", propIntelSummaryHandler)
	// Unified multi-source contract (prop_intel_v2.go). v1 above stays frozen
	// for horstapp compatibility.
	appMux.HandleFunc("/api/prop_intel/v2", propIntelV2Handler)
	// QTH propagation Almanac (U2): 30-day "opened N of M days" lanes + agenda.
	// 503 without Postgres.
	appMux.HandleFunc("/api/almanac", almanacHandler)
	// Seasonal month × hour drill-down (U4) for one band + region.
	appMux.HandleFunc("/api/almanac/season", almanacSeasonHandler)
	// Normal day of two places side by side ("vs Home" view). 503 without Postgres.
	appMux.HandleFunc("/api/home_compare", homeCompareHandler)
	appMux.HandleFunc("/api/places", placesHandler)
	appMux.HandleFunc("/api/call_square", callSquareHandler)
	appMux.HandleFunc("/api/square_details", squareDetailsHandler)
	// Stations that PSKReporter receivers in an area heard (75auto band survey).
	appMux.HandleFunc("/api/area_heard", areaHeardHandler)
	// The reports of an area per far-end square and band (the map of logotter).
	appMux.HandleFunc("/api/heard_squares", heardSquaresHandler)
	appMux.HandleFunc("/api/chase_check", chaseCheckHandler)
	// Who hears a CW station, near the operator or far away (logotter).
	appMux.HandleFunc("/api/cw_heard", cwHeardHandler)
	appMux.HandleFunc("/api/history", historyHandler)
	// Read-only MCP endpoint (mcp.go); the tools call the handlers above in-process.
	if *mcpEnable {
		appMux.Handle("/mcp", newMCPHandler(*mcpDefaultQTHFlag))
		logInfo("MCP endpoint enabled at /mcp (default qth %q)", *mcpDefaultQTHFlag)
	}

	// One file per day with all PSKReporter reports. With a wrong path the app
	// still runs, but it keeps the raw reports and logs the error.
	if *reportArchiveDirFlag != "" {
		if st := dxBaseline.postgresStore(); st != nil {
			reportArchiver = newReportArchive(st, *reportArchiveDirFlag, *reportArchiveDiskPathFlag, *reportArchiveArrivedFlag, *dxRawSpotRetentionDaysFlag)
			go reportArchiver.run()
			logInfo("Report archive enabled: %s", *reportArchiveDirFlag)
		} else {
			logError("Report archive: -report-archive-dir needs Postgres")
		}
	}

	// dx_raw_spots retention loop: prune rows older than the configured
	// window once an hour. Disabled when retention is set to 0 days.
	if dxBaseline != nil && *dxRawSpotRetentionDaysFlag > 0 {
		retentionDays := *dxRawSpotRetentionDaysFlag
		go func() {
			// First run shortly after startup so any backlog is cleared
			// without waiting an hour; afterwards, hourly.
			firstDelay := 2 * time.Minute
			t := time.NewTimer(firstDelay)
			defer t.Stop()
			for {
				<-t.C
				cutoff := time.Now().Unix() - int64(retentionDays)*24*60*60
				if reportArchiver != nil {
					limited, err := reportArchiver.pruneCutoff(context.Background(), cutoff)
					if err != nil {
						logError("Report archive: raw reports are kept: %v", err)
					}
					cutoff = limited
				}
				n, err := dxBaseline.PruneRawSpotsOlderThan(cutoff)
				if err != nil {
					logInfo("dx_raw_spots prune failed (cutoff=%d, retention=%dd): %v", cutoff, retentionDays, err)
				} else if n > 0 {
					logInfo("dx_raw_spots prune deleted %d rows older than %d days", n, retentionDays)
				}
				t.Reset(1 * time.Hour)
			}
		}()
		logInfo("dx_raw_spots retention enabled: %d days", retentionDays)
	}

	// dx_region_baseline_daily retention loop: the table is keyed by day_index
	// and only read over a ~30-day window (regionCalendarStats), so rows older
	// than the configured window are dead weight that would otherwise grow the
	// table unbounded. Prune once an hour; disabled when retention is 0 days. The
	// prune is sargable on the day_index index (built by initSchema / the
	// migrate_add_region_day_index.sql migration).
	if dxBaseline != nil && *dxRegionBaselineRetentionDaysFlag > 0 {
		regionRetentionDays := *dxRegionBaselineRetentionDaysFlag
		go func() {
			firstDelay := 3 * time.Minute
			t := time.NewTimer(firstDelay)
			defer t.Stop()
			for {
				<-t.C
				cutoff := utcDayIndex(time.Now().Unix()) - int64(regionRetentionDays)
				n, err := dxBaseline.PruneRegionBaselinesOlderThan(cutoff)
				if err != nil {
					logInfo("region baseline prune failed (cutoff day_index=%d, retention=%dd): %v", cutoff, regionRetentionDays, err)
				} else if n > 0 {
					logInfo("region baseline prune deleted %d rows older than %d days", n, regionRetentionDays)
				}
				t.Reset(1 * time.Hour)
			}
		}()
		logInfo("region baseline retention enabled: %d days", regionRetentionDays)
	}

	var appHandler http.Handler = appMux
	if compressStream {
		appHandler = httpx.Middleware(appMux)
	}

	if *domain != "" {
		logInfo("HorstReporter starting HTTPS server with Let's Encrypt for domain %s on port %s...", *domain, *port)
		m := &autocert.Manager{
			Cache:      autocert.DirCache("certs"), // Stores certificates in a local "certs" folder
			Prompt:     autocert.AcceptTOS,
			HostPolicy: autocert.HostWhitelist(*domain),
		}
		server := newHTTPServer(":"+*port, appHandler)
		server.TLSConfig = m.TLSConfig()
		if err := server.ListenAndServeTLS("", ""); err != nil {
			logFatal("HTTPS server failed: %v", err)
		}
	} else if *certFile != "" && *keyFile != "" {
		logInfo("HorstReporter starting HTTPS server with provided certs on port %s...", *port)
		if err := newHTTPServer(":"+*port, appHandler).ListenAndServeTLS(*certFile, *keyFile); err != nil {
			logFatal("HTTPS server failed: %v", err)
		}
	} else {
		logInfo("HorstReporter starting HTTP server on port %s...", *port)
		if err := newHTTPServer(":"+*port, appHandler).ListenAndServe(); err != nil {
			logFatal("HTTP server failed: %v", err)
		}
	}
}

// programStopLimit bounds the last flush: the next start waits for it.
const programStopLimit = 20 * time.Second

// recordProgramStop writes the queued reports and the time of the stop when
// the service manager ends the program (SIGTERM) or on Ctrl-C.
func recordProgramStop() {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	go func() {
		sig := <-stop
		logInfo("Stopping on %s", sig)
		dxBaseline.StopStore(programStopLimit)
		os.Exit(0)
	}()
}

// Read-side limits for the public listeners: they bound slow-header
// (slowloris) and idle keep-alive connections. There is deliberately no
// ReadTimeout / WriteTimeout — those cover the whole request and would cut
// the long-lived /api/stream response; the stream sets its own per-write
// deadline (streamWriteTimeout).
const (
	httpReadHeaderTimeout = 10 * time.Second
	httpIdleTimeout       = 120 * time.Second
)

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		IdleTimeout:       httpIdleTimeout,
	}
}

// backfillQueryEnd is the inclusive end of one startup-backfill chunk query.
// The loader includes both ends, so every chunk but the last stops one second
// short of the next chunk's start; else boundary spots are loaded twice.
func backfillQueryEnd(chunkEnd, windowEnd int64) int64 {
	if chunkEnd < windowEnd {
		return chunkEnd - 1
	}
	return chunkEnd
}

func pruneLiveHistory(now int64, retentionMinutes int) {
	if retentionMinutes <= 0 {
		retentionMinutes = defaultLiveHistoryRetentionMinutes
	}
	cutoff := now - int64(retentionMinutes*60)

	hub.Lock()
	defer hub.Unlock()

	// History is in arrival order, not T order: prune at cutoff minus the
	// ordering slack so a late-arriving old report cannot hide in-retention
	// spots that arrived before it (see historyWindowStartLocked).
	keepIdx := historyWindowStartLocked(cutoff)

	if keepIdx == len(hub.history) {
		if len(hub.history) > 0 {
			hub.dropFrontLocked(len(hub.history))
		}
		return
	}
	if keepIdx > 0 {
		// Reslice in place instead of make+copy of the retained tail. Readers
		// hold zero-copy views of the slice (Hub.windowFromLocked); moving the
		// slice start never writes to the elements those views point at, so
		// dropping the expired prefix is safe — and it avoids an ~86MB tail
		// copy under the write lock that blocked the 20k/min ingest append
		// path every 5 min. The backing array self-compacts on the next
		// append-driven reallocation, so the dead prefix is reclaimed shortly.
		hub.dropFrontLocked(keepIdx)
	}
}
