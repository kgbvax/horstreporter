package main

// mcp_tools_chase.go — MCP tool chase_check, a thin wrapper around
// GET /api/chase_check (chase_check.go): it builds the query and calls the
// handler in-process, like the other tools (mcp_call.go).

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpChaseCallIn struct {
	Call string `json:"call" jsonschema:"the DX station's callsign, e.g. VP8PJ"`
	Band string `json:"band,omitempty" jsonschema:"only this band, e.g. 20m; empty = any band"`
}

type mcpChaseIn struct {
	QTH      string           `json:"qth,omitempty" jsonschema:"operator's Maidenhead locator or callsign; defaults to the server default"`
	Calls    []mcpChaseCallIn `json:"calls" jsonschema:"the stations to check, at most 50, e.g. [{\"call\":\"VP8PJ\"},{\"call\":\"3B8M\",\"band\":\"20m\"}]"`
	Minutes  int              `json:"minutes,omitempty" jsonschema:"window in minutes, default 30, max 60"`
	SSBMinDb *int             `json:"ssb_min_db,omitempty" jsonschema:"own SSB floor in dB (-10..30) replacing the pskr default 0, as in path_conditions"`
	CWMinDb  *int             `json:"cw_min_db,omitempty" jsonschema:"own CW floor in dB (-40..20) replacing the pskr default -18, as in path_conditions"`
}

// mcpChaseQuery turns the tool input into the /api/chase_check query.
func mcpChaseQuery(qth string, in mcpChaseIn) url.Values {
	entries := make([]string, 0, len(in.Calls))
	for _, c := range in.Calls {
		e := strings.TrimSpace(c.Call)
		if e == "" {
			e = ":" // the handler rejects an entry without a call
		}
		if b := strings.TrimSpace(c.Band); b != "" {
			e += ":" + b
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

func mcpChaseCheck(ctx context.Context, in mcpChaseIn) (chaseCheckResponse, error) {
	qth, err := mcpQTH(in.QTH)
	if err != nil {
		return chaseCheckResponse{}, err
	}
	out, err := callAPI[chaseCheckResponse](ctx, chaseCheckHandler, "/api/chase_check", mcpChaseQuery(qth, in))
	if err != nil {
		return chaseCheckResponse{}, err
	}
	return *out, nil
}

func registerMCPChaseTools(s *mcp.Server) {
	mcpAddTool(s, "chase_check", "Can I work these stations now?",
		"For a list of DX callsigns (up to 50, e.g. a chase or wanted list), in one call: per station the live activity (bands and modes seen, freshest report, receivers, best SNR from receivers near the operator), "+
			"the DXCC entity and far-end region, and the path from the operator's area to that region per band with the ssb / cw open flags and evidence exactly as path_conditions gives them, plus a one-line verdict. "+
			"Phone stations never appear in the feeds, so 'not heard' with an SSB-open path means tune for it (status tune_for_it), not off the air. Use it instead of one who_heard call per station.",
		mcpChaseCheck)
}
