package main

// mcp.go — the /mcp endpoint (-mcp-enable): a Model Context Protocol server
// over streamable HTTP, stateless, read-only. The tools return compact,
// already-compared answers about band conditions relative to their normal,
// to other areas, to other bands and to earlier today, plus live reports and
// feed health. The tools themselves live in mcp_tools_*.go and call the
// existing HTTP handlers in-process (mcp_call.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// mcpMaxConcurrent bounds the tool calls running at once, and separately
	// the in-process handler evaluations they fan out to (callAPI).
	mcpMaxConcurrent = 8
	// mcpToolTimeout bounds one tool call. The Almanac and the from-here
	// normal have their own, shorter, budgets. It bounds the queueing for a
	// slot; a handler that has started runs to its own end.
	mcpToolTimeout = 30 * time.Second
	mcpVersion     = "1.0.0"
)

var (
	// mcpDefaultQTH is the -mcp-default-qth fallback for tools called
	// without a qth.
	mcpDefaultQTH string
	mcpSem        = make(chan struct{}, mcpMaxConcurrent)
	// mcpEvalSem is apart from mcpSem: a tool call holds an mcpSem slot while
	// it waits for evaluations, so sharing one channel would deadlock.
	mcpEvalSem = make(chan struct{}, mcpMaxConcurrent)
)

const mcpInstructions = `HorstReporter: live HF/VHF propagation from PSKReporter (FT8/FT4), RBN (CW/RTTY) and WSPR reports, with each band compared against its own normal for the same time of day.

The "qth" is the operator's own station (a Maidenhead locator such as JO32, or a callsign); every analysis is from that point of view. Ratios: vs_normal 1.0 = usual for this hour, 2.0 = twice the usual activity, 0.5 = half. Levels: above (>= 1.5x), normal, below (<= 0.67x), low_sample (too few reports to judge), no_baseline (no history to compare against). In band_conditions and whats_unusual a band can name its meaning: per_station compares the sent reports per station (do stations get out better or worse; above >= 1.4x, below <= 0.71x, plus weak and too_few), all_reports compares the total, which also grows with more operators. rank_bands and compare_areas always compare all reports.

Start with whats_unusual or rank_bands for "should I get on the air", band_conditions for an overview, path_conditions for band x region detail, today_vs_typical and band_timeline for "is today like a normal day", seasonal_pattern for the month x hour record, compare_areas for other places, who_heard for one callsign (digital and CW reports only: SSB/phone stations never appear; for "can I work this DX spot" use chase_check with its call and band (chance that somebody near you hears it, and SNR from live paths to the DX area), path_conditions for one band and region, or rank_bands with mode=ssb). geomagnetic_index gives Kp now and per day. Check feed_lag_seconds: a late PSKReporter feed makes everything read low.`

// newMCPHandler builds the /mcp handler. defaultQTH may be empty.
func newMCPHandler(defaultQTH string) http.Handler {
	mcpDefaultQTH = strings.ToUpper(strings.TrimSpace(defaultQTH))
	server := newMCPServer()
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

func newMCPServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:    "horstreporter",
		Title:   "HorstReporter propagation",
		Version: mcpVersion,
	}, &mcp.ServerOptions{Instructions: mcpInstructions})
	registerMCPNormalTools(s)
	registerMCPCompareTools(s)
	registerMCPLiveTools(s)
	registerMCPChaseTools(s)
	registerMCPResources(s)
	registerMCPPrompts(s)
	return s
}

// mcpAddTool registers a read-only tool behind the concurrency bound and the
// per-call timeout. Out carries a "summary" line plus the compact data; the
// SDK sends it as structured content and as JSON text.
func mcpAddTool[In, Out any](s *mcp.Server, name, title, desc string, h func(context.Context, In) (Out, error)) {
	t := &mcp.Tool{
		Name:        name,
		Title:       title,
		Description: desc,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptrBool(false)},
	}
	mcp.AddTool(s, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		ctx, cancel := context.WithTimeout(ctx, mcpToolTimeout)
		defer cancel()
		select {
		case mcpSem <- struct{}{}:
			defer func() { <-mcpSem }()
		case <-ctx.Done():
			return nil, zero, ctx.Err()
		}
		out, err := h(ctx, in)
		if err != nil {
			return nil, zero, err
		}
		return nil, out, nil
	})
}

func ptrBool(b bool) *bool { return &b }

// mcpQTH resolves a tool's qth argument against -mcp-default-qth.
func mcpQTH(in string) (string, error) {
	q := strings.ToUpper(strings.TrimSpace(in))
	if q == "" {
		q = mcpDefaultQTH
	}
	if q == "" {
		return "", fmt.Errorf("qth is required: pass the operator's Maidenhead locator (for example JO32) or callsign")
	}
	return q, nil
}

// ---------------------------------------------------------------------------
// Resources and prompts
// ---------------------------------------------------------------------------

const mcpGlossary = `# HorstReporter glossary

- qth: the operator's own station, the point of view of every analysis. A locator is matched at its 4-character square.
- rings / area: the block of grid squares around the qth. rings=auto widens a sparse square ring by ring (up to 7x7 squares); "widened" says it happened.
- vs_normal, meaning all_reports (activity_ratio; also when no meaning is given): live reports with an end in the operator's 6x6-square cluster, divided by the cluster baseline for the same UTC half-hours. 1.0 = usual. More operators on the air also raise it.
- level, meaning all_reports: above (>= 1.5x), normal, below (<= 0.67x), low_sample (observed and expected both under 20), no_baseline (no comparable history).
- vs_normal, meaning per_station: sent reports per station of the same 6x6 squares in the last 30 minutes, divided by the median of the last weeks at this time of day (28 good days, at least 10). Only stations that were heard at least twice count. It tells whether stations get out better or worse than usual, not how many operators are on the air.
- level, meaning per_station: above (>= 1.4x), normal, below (<= 0.71x), weak (at least 40 stations usually, under 20 now, and stations here still report others: the band itself is poor), too_few (under 20 stations now: no judgement). For weak and too_few there is no ratio, and vs_normal is 0.
- stations_note: more (>= 1.25x) or fewer (<= 0.8x) stations heard than usual. "stations" are the ones heard at least twice, not all operators.
- meaning_reason: why a band still has the meaning all_reports: learning (under 10 good days of station counts at this time of day), few_stations (usually under 20 stations here), incomplete (the reports of the last 30 minutes or the stored counts are not complete).
- rank_bands, compare_areas, surprise, dx_surge and rising always compare all reports.
- reach_vs_normal / reach_level: live 90th-percentile path distance against the baseline's: longer (>= 1.3x), typical, shorter.
- path cell: one band x far-end region, counted from the operator's area (from-here view). expected = mean PSKReporter count for this clock window over the last 28 days; z = how many standard deviations above that mean.
- silent: a path that usually has at least 5 reports at this hour and has none now.
- no_show: usual paths (median of at least 10 reports per half hour in the last 14 days, open on 90% of them) on 80m to 20m that now have at most 20% of that median. state: storm (magnetic storm, paths not judged missing on several bands), no_show (probably not the operator's radio), recovery (a storm ended up to 2 days ago, or 5 days after Kp 8- and more; the paths across the Atlantic on 40m and 80m can still be weak), uncertain (one or few paths missing), clear, blind (feed or history not usable), too_little (no usual path here at this hour, or no exact square known). gap_until: present when usual paths were missing on several bands for at least 90 minutes up to that time (unix seconds) and look better now, but not normal. Storm = Kp 5 or more in the last 24 hours; it and the recovery are context, not a proven cause. beacons_fail_too: WSPR beacons are active at both ends and no report of any source crosses. The path is still one that is usually open at this hour.
- kp: planetary magnetic index, 0 to 9, one value per 3 hours UTC, from GFZ Potsdam. level: quiet, unsettled (from 3-), active (from 4-), storm (from 5-). preliminary: GFZ can still correct the value. The same for every qth, and context for bad paths, not a proven cause.
- chase_check: confidence_pct.ft8 is the chance in percent that a station in the operator's area reports the DX station in the next 30 minutes, if the DX station is active and at least 5 reports show it in that time. It is no promise for the operator's own station. With 1 to 4 reports it is far too high. cw and ssb are estimates without a test. figure.basis: usual (live reports and usual counts) or no_usual (live reports alone). figure.confirmed: true only where a test on saved days covers the figure; figure.not_confirmed lists the reasons. heard_near: receivers in the area reported this very station in the last 30 minutes. figure_version 2 marks this meaning.
- open / ssb / cw (paths): see "Mode rules" below; evidence lists per source the best SNR and the floors applied.
- mode / ssb_share / cw_share (bands): see "Mode rules" below.
- almanac n of m: of the last 30 days on which the slot could be observed (m), on how many the path was open (n). "Usually open" = n/m >= 0.5.
- feed_lag_seconds: how far the window moved back because the PSKReporter feed runs late. While it is late, the newest minutes are missing.
- regions: EU Europe, NA North America, SA South America, AF Africa, AS Asia, JA Japan, OC Oceania, VK Australia, KH6 Hawaii, CAR Caribbean, AN Antarctica.
`

func registerMCPResources(s *mcp.Server) {
	addJSON := func(uri, name, desc string, v any) {
		body, _ := json.Marshal(v)
		s.AddResource(&mcp.Resource{URI: uri, Name: name, Description: desc, MIMEType: "application/json"},
			func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(body)}}}, nil
			})
	}
	addJSON("horstreporter://reference/bands", "bands", "The canonical band list, HF to VHF.", propIntelBandOrder)
	addJSON("horstreporter://reference/regions", "regions", "The 11 far-end region codes and their names.", regionDisplayNames())
	glossary := mcpGlossary + "\n## Mode rules (SSB / CW possible)\n\nFT8/FT4 SNR is on a 2.5 kHz reference, so a 0 dB FT8 decode is not a 0 dB voice signal, and the floors leave that margin. SSB uses the same 0 dB bar per band and per path.\n\n- " +
		mcpBandModeRule() + ".\n- " + pathModeRule() + ".\n"
	s.AddResource(&mcp.Resource{URI: "horstreporter://reference/glossary", Name: "glossary",
		Description: "What the ratios, levels and flags in the tool answers mean.", MIMEType: "text/markdown"},
		func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "horstreporter://reference/glossary", MIMEType: "text/markdown", Text: glossary}}}, nil
		})
}

func registerMCPPrompts(s *mcp.Server) {
	s.AddPrompt(&mcp.Prompt{
		Name:        "should_i_get_on_the_air",
		Title:       "Should I get on the air?",
		Description: "Checks what is unusual now, what usually opens now, and how each band compares with its normal.",
		Arguments: []*mcp.PromptArgument{
			{Name: "qth", Description: "Maidenhead locator or callsign (optional when the server has a default)"},
			{Name: "mode", Description: "ssb, cw or ft8 (default ft8)"},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		qth, mode := req.Params.Arguments["qth"], req.Params.Arguments["mode"]
		if mode == "" {
			mode = "ft8"
		}
		where := "my station"
		if qth != "" {
			where = qth
		}
		text := fmt.Sprintf(`I operate %s from %s. Should I get on the air now, and on which band?

1. Call whats_unusual for %[2]s.
2. Call today_vs_typical for %[2]s.
3. Call rank_bands for %[2]s with mode %[1]s.

Answer with the best one or two bands and the regions they reach, say whether that is better or worse than a normal day at this hour, and name the next usual opening. Mention a late feed (feed_lag_seconds > 0) if there is one.`, mode, where)
		return &mcp.GetPromptResult{
			Description: "Band choice for right now",
			Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}},
		}, nil
	})
}
