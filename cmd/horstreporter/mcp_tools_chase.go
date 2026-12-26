package main

// mcp_tools_chase.go — MCP tool chase_check, a thin wrapper around
// GET /api/chase_check (chase_check.go): it builds the query and calls the
// handler in-process, like the other tools (mcp_call.go). It adds one
// summary sentence to the answer.

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpChaseCallIn struct {
	Call    string `json:"call" jsonschema:"the DX station's callsign, e.g. 3Y0K"`
	Band    string `json:"band" jsonschema:"the band of the spot, e.g. 20m"`
	Locator string `json:"locator,omitempty" jsonschema:"the DX station's Maidenhead locator if known; empty = looked up, else the DXCC entity centre"`
}

type mcpChaseIn struct {
	QTH      string           `json:"qth,omitempty" jsonschema:"operator's Maidenhead locator or callsign; defaults to the server default"`
	Calls    []mcpChaseCallIn `json:"calls" jsonschema:"the spots to check (call and band), at most 50, e.g. [{\"call\":\"3Y0K\",\"band\":\"20m\"}]"`
	Minutes  int              `json:"minutes,omitempty" jsonschema:"window in minutes, default 30, max 60"`
	SSBMinDb *int             `json:"ssb_min_db,omitempty" jsonschema:"own SSB floor in dB replacing the default 0"`
	CWMinDb  *int             `json:"cw_min_db,omitempty" jsonschema:"own CW floor in dB replacing the default -18"`
}

// mcpChaseOut is the API answer plus its summary sentence.
type mcpChaseOut struct {
	Summary string `json:"summary"`
	chaseCheckResponse
}

// mcpChaseQuery turns the tool input into the /api/chase_check query.
func mcpChaseQuery(qth string, in mcpChaseIn) url.Values {
	entries := make([]string, 0, len(in.Calls))
	for _, c := range in.Calls {
		e := strings.TrimSpace(c.Call) + ":" + strings.TrimSpace(c.Band)
		if l := strings.TrimSpace(c.Locator); l != "" {
			e += ":" + l
		}
		entries = append(entries, e)
	}
	q := url.Values{"qth": {qth}, "calls": {strings.Join(entries, ",")}}
	if in.Minutes > 0 {
		q.Set("minutes", strconv.Itoa(in.Minutes))
	}
	if in.SSBMinDb != nil {
		q.Set("ssb_min_db", strconv.Itoa(*in.SSBMinDb))
	}
	if in.CWMinDb != nil {
		q.Set("cw_min_db", strconv.Itoa(*in.CWMinDb))
	}
	return q
}

func mcpChaseCheck(ctx context.Context, in mcpChaseIn) (mcpChaseOut, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return mcpChaseOut{}, err
	}
	out, err := callAPI[chaseCheckResponse](ctx, chaseCheckHandler, "/api/chase_check", mcpChaseQuery(qth, in))
	if err != nil {
		return mcpChaseOut{}, err
	}
	return mcpChaseOut{Summary: chaseSummary(out), chaseCheckResponse: *out}, nil
}

func registerMCPChaseTools(s *mcp.Server) {
	mcpAddTool(s, "chase_check", "Is the DX's area reachable from here now?",
		"For DX cluster spots (call + band, up to 50): how likely is it that somebody near the operator hears the DX, is there evidence that its general area is reachable now, and with what SNR? "+
			"Per spot: confidence_pct. Its ft8 figure is the chance in percent that a station in the operator's area reports the DX station in the next 30 minutes, if the DX is active and at least 5 reports show it in that time. "+
			"It is no promise for the operator's own station. With only 1 to 4 reports of the DX the figure is far too high: in a replay it stated 18% on average and 2.5% came true. "+
			"The cw and ssb figures are the ft8 figure times the share of paths strong enough for the mode: estimates without a test. "+
			"figure.confirmed=false means that no test covers this figure, and figure.not_confirmed says why (area, place = only the country is known, distance = 3000 km or closer, band, region, no_usual = no usual values). "+
			"heard_near = reports of this very DX station by receivers in the operator's area in the last 30 minutes. "+
			"confidence_pct is null when no_figure_reason is feed_late (reports late or incomplete) or unknown_station. "+
			"The answer also has the SNR of the paths (median, best) and the evidence: live PSKReporter FT8/FT4 reports on that band between the operator's area and the DX area (squares around the DX, grown ring by ring until the evidence is enough, at most a third of the way to the DX and 2500 km; radius_km is the radius used, thin=true means the limit stopped it first), "+
			"weighted by their distance from the DX and their age (paths = distinct pairs of grid squares, reports, direction, nearest_km, newest_age_s). "+
			"A remote DX has few stations near it: stations_near_dx tells whether the region is silent (0, no data) or active but not reaching you (paths 0 with stations_near_dx above 0). "+
			"The DX station's own reports are never part of the evidence, and phone stations never appear in any feed, so the SSB figure is derived from FT8/FT4 SNR against the SSB floor. "+
			"Pass locator when the spot carries one.",
		mcpChaseCheck)
}
