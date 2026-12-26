package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type callSquareResponse struct {
	Call   string `json:"call"`
	Square string `json:"square"`
}

// callSquareHandler tells the page which square to write into its address for
// a callsign. Only locators from reports count: a QRZ home grid or a country
// centre can be a different square than the one the station works from. The
// answer has four characters, so that a shared address points to no home.
// Calls and squares stay out of the log.
func callSquareHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	call := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("call")))
	if !isAlmanacCallsignShape(call) {
		http.Error(w, "call must be a callsign", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(callSquareResponse{
		Call:   call,
		Square: callLocators.feedSquare(call, time.Now().Unix()),
	})
}
