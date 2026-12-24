package main

// mcp_call.go — the in-process bridge between the MCP tools (mcp_tools_*.go)
// and the existing HTTP handlers. A tool builds a query, runs the handler
// against a recorder and decodes the JSON into the handler's own response
// type. Every rule the HTTP API applies (QTH resolution, rings=auto, the
// late-feed window shift, caches, Postgres timeouts and negative caches)
// therefore applies to the MCP tools unchanged.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
)

// mcpAPIError is a non-200 answer of an in-process handler call.
type mcpAPIError struct {
	Path   string
	Status int
	Body   string
}

func (e *mcpAPIError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("%s: HTTP %d", e.Path, e.Status)
	}
	return fmt.Sprintf("%s: %s (HTTP %d)", e.Path, e.Body, e.Status)
}

// callAPI runs handler h for path?q in-process and decodes its JSON body.
func callAPI[T any](ctx context.Context, h http.HandlerFunc, path string, q url.Values) (*T, error) {
	target := path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	// One slot per evaluation. An abandoned or timed-out call starts none.
	select {
	case mcpEvalSem <- struct{}{}:
		defer func() { <-mcpEvalSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	rec := httptest.NewRecorder()
	h(rec, req)
	if rec.Code != http.StatusOK {
		body := strings.TrimSpace(rec.Body.String())
		if len(body) > 300 {
			body = body[:300]
		}
		return nil, &mcpAPIError{Path: path, Status: rec.Code, Body: body}
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		return nil, fmt.Errorf("%s: decode: %w", path, err)
	}
	return &out, nil
}

// r2 rounds to 2 decimals and maps NaN/Inf to 0 (JSON cannot carry them).
func r2(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	return math.Round(x*100) / 100
}

// r1 rounds to 1 decimal, NaN/Inf to 0.
func r1(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	return math.Round(x*10) / 10
}

func ptrF(x float64) *float64 { return &x }
