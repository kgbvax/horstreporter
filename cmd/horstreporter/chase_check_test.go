package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func getChaseCheck(t *testing.T, q url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/chase_check?"+q.Encode(), nil)
	rec := httptest.NewRecorder()
	chaseCheckHandler(rec, req)
	return rec
}

func TestChaseCheckHandler(t *testing.T) {
	now := time.Now().Unix()
	withHubHistory(t, mcpChaseHistory(now))

	rec := getChaseCheck(t, url.Values{"qth": {"jo32"}, "calls": {"w1aw, VE3XYZ:40m,,W1AW"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("CORS header %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type %q", ct)
	}
	var out chaseCheckResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Stations) != 2 || out.Context.WindowMinutes != chaseDefaultMinutes {
		t.Fatalf("stations %d window %d", len(out.Stations), out.Context.WindowMinutes)
	}
	if st := chaseStationByCall(t, out, "W1AW", ""); st.Status != chaseStatusHeard {
		t.Errorf("W1AW: %+v", st)
	}
	if st := chaseStationByCall(t, out, "VE3XYZ", "40m"); st.Status == chaseStatusHeard {
		t.Errorf("VE3XYZ 40m was never reported: %+v", st)
	}
}

func TestChaseCheckHandlerRejectsBadInput(t *testing.T) {
	withHubHistory(t, nil)
	tooMany := make([]string, chaseMaxCalls+1)
	for i := range tooMany {
		tooMany[i] = "K" + strings.Repeat("A", 1+i%3) + string(rune('A'+i%26))
	}
	for name, c := range map[string]struct {
		q    url.Values
		want string
	}{
		"no qth":        {url.Values{"calls": {"W1AW"}}, "qth is required"},
		"no calls":      {url.Values{"qth": {"JO32"}}, "calls is required"},
		"only commas":   {url.Values{"qth": {"JO32"}, "calls": {" , ,"}}, "calls is required"},
		"too many":      {url.Values{"qth": {"JO32"}, "calls": {strings.Join(tooMany, ",")}}, "split the list"},
		"bad band":      {url.Values{"qth": {"JO32"}, "calls": {"W1AW:11m"}}, "unknown band"},
		"no call":       {url.Values{"qth": {"JO32"}, "calls": {":20m"}}, "needs a call"},
		"bad ssb floor": {url.Values{"qth": {"JO32"}, "calls": {"W1AW"}, "ssb_min_db": {"loud"}}, "ssb_min_db"},
	} {
		rec := getChaseCheck(t, c.q)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: status %d body %q, want 400 with %q", name, rec.Code, rec.Body.String(), c.want)
		}
	}
}

func TestParseChaseCallsRepeatedParam(t *testing.T) {
	reqs, err := parseChaseCalls([]string{"w1aw,ve3xyz:20M", "W1AW", " ve3xyz : 20m "})
	if err != nil {
		t.Fatal(err)
	}
	want := []chaseReq{{call: "W1AW"}, {call: "VE3XYZ", band: "20m"}}
	if len(reqs) != len(want) || reqs[0] != want[0] || reqs[1] != want[1] {
		t.Errorf("got %+v, want %+v", reqs, want)
	}
}
