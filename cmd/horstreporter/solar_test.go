package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeSolar answers both sources with what body and status hold at the moment.
func fakeSolar(t *testing.T) (client *http.Client, body *string, status *int) {
	t.Helper()
	body, status = new(string), new(int)
	*status = http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(*status)
		fmt.Fprint(w, *body)
	}))
	today, month, savedToday, savedMonths := solarTodayURL, solarMonthURL, solarToday.Load(), solarMonths.Load()
	solarTodayURL, solarMonthURL = srv.URL, srv.URL
	t.Cleanup(func() {
		srv.Close()
		solarTodayURL, solarMonthURL = today, month
		solarToday.Store(savedToday)
		solarMonths.Store(savedMonths)
	})
	return srv.Client(), body, status
}

func TestPollSolarToday(t *testing.T) {
	client, body, status := fakeSolar(t)
	now := int64(1_798_891_200)
	good := fmt.Sprintf(`{"24h":[{"time":%d,"ssn":38.2},{"time":%d,"ssn":40.6},{"time":%d,"ssn":null}],"6h":[{"time":%d,"ssn":99}]}`,
		now-1800, now-900, now-100, now-50)
	*body = good
	if err := pollSolarToday(client, now); err != nil {
		t.Fatal(err)
	}
	if got := *solarToday.Load(); got != (solarEffective{Number: 40.6, At: now - 900}) {
		t.Errorf("newest 24-hour fit: %+v", got)
	}
	// A bad answer keeps the last good value.
	for _, bad := range []struct {
		body   string
		status int
	}{{`{"24h":[]}`, 200}, {`{"24h":[{"time":5,"ssn":999}]}`, 200}, {"<html>", 200}, {good, 503}} {
		*body, *status = bad.body, bad.status
		if pollSolarToday(client, now) == nil || solarToday.Load().Number != 40.6 {
			t.Errorf("%+v replaced the value", bad)
		}
	}
	*body, *status = fmt.Sprintf(`{"24h":[{"time":%d,"ssn":-3.5}]}`, now), http.StatusOK
	if err := pollSolarToday(client, now); err != nil || solarToday.Load().Number != 0 {
		t.Errorf("below zero: %v, %+v", err, solarToday.Load())
	}
}

func TestPollSolarMonths(t *testing.T) {
	client, body, _ := fakeSolar(t)
	*body = `[{"time-tag":"2027-01","predicted_ssn":60},{"time-tag":"2027-02","predicted_ssn":null},{"time-tag":"x","predicted_ssn":5}]`
	if err := pollSolarMonths(client); err != nil {
		t.Fatal(err)
	}
	if got := *solarMonths.Load(); len(got) != 1 || got["2027-01"] != 60 {
		t.Errorf("table: %v", got)
	}
	*body = "[]"
	if pollSolarMonths(client) == nil || len(*solarMonths.Load()) != 1 {
		t.Error("an empty answer replaced the table")
	}
}

func TestSolarAt(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	months := map[string]float64{"2027-01": 60}
	fresh := &solarEffective{Number: 40.4, At: now.Unix() - 900}
	if got, want := solarAt(fresh, months, now), (solarResponse{Available: true, Month: "2027-01", SunspotNumber: 40, Basis: "today",
		MeasuredAt: fresh.At, Source: solarTodaySource}); got != want {
		t.Errorf("today: %+v, want %+v", got, want)
	}
	old := &solarEffective{Number: 40.4, At: now.Unix() - solarTodayMaxAgeSec - 1}
	if got, want := solarAt(old, months, now), (solarResponse{Available: true, Month: "2027-01", SunspotNumber: 42, Basis: "month", Source: solarMonthSource}); got != want {
		t.Errorf("too old: %+v, want %+v", got, want)
	}
	if got := solarAt(nil, nil, now); got.Basis != "month" || got.SunspotNumber < 15 || got.SunspotNumber > 100 {
		t.Errorf("embedded table: %+v", got)
	}
	if got := solarAt(nil, nil, now.AddDate(70, 0, 0)); got.Available {
		t.Errorf("a month in no table: %+v", got)
	}
}
