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
		"For DX cluster spots (call + band, up to 50): is there evidence that the general area of the DX is reachable from the operator's area now, and with what SNR? "+
			"Per spot: confidence_pct for FT8, CW and SSB (0-100), the SNR of the paths (median, best) and the evidence behind it: live PSKReporter FT8/FT4 reports on that band between the operator's area and the DX area (squares around the DX, grown ring by ring until the evidence is enough, at most a third of the way to the DX and 2500 km; radius_km is the radius used, thin=true means the limit stopped it first), "+
			"weighted by their distance from the DX and their age (paths = distinct pairs of grid squares, reports, direction, nearest_km, newest_age_s). "+
			"A remote DX has few stations near it: stations_near_dx tells whether the region is silent (0, no data) or active but not reaching you (confidence 0 with stations_near_dx above 0). "+
			"The DX station's own reports play no role, and phone stations never appear in any feed, so the SSB figure is an estimate from FT8/FT4 SNR against the SSB floor, not a QSO. "+
			"Pass locator when the spot carries one. "+
			"Note: this tool is currently undergoing calibration, so treat the confidence figures as provisional.",
		mcpChaseCheck)
}
