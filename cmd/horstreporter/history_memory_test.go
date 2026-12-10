package main

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"
)

// BenchmarkHistoryMemory reports the memory hub.history retains per report:
// it ingests full PSKReporter payloads (the realPSKRPayload shape, with `f`
// and `t_tx`) through the production ingest path, then measures the live heap
// with and without the history slice. Run:
//
//	go test ./cmd/horstreporter -run '^$' -bench HistoryMemory -benchtime 1x
func BenchmarkHistoryMemory(b *testing.B) {
	const n = 200_000
	topics := make([]string, n)
	payloads := make([][]byte, n)
	for i := range payloads {
		sc, rc := fmt.Sprintf("DL%dET", i%900), fmt.Sprintf("UW%dZM", i%700)
		sl, rl := fmt.Sprintf("JO%02dWE", i%100), fmt.Sprintf("KN%02dWE", (i/7)%100)
		topics[i] = pskrTopic("40m", "FT8", sc, rc, sl, rl)
		payloads[i] = []byte(fmt.Sprintf(`{"sq":%d,"f":%d,"md":"FT8","rp":%d,"t":1795479045,"t_tx":1795479030,"sc":"%s","sl":"%s","rc":"%s","rl":"%s","sa":230,"ra":288,"b":"40m"}`,
			75191951747+i, 7074000+i%3000, -24+i%30, sc, sl, rc, rl))
	}
	for it := 0; it < b.N; it++ {
		hub.Lock()
		savedClients, savedHistory := hub.clients, hub.history
		hub.clients = make(map[*Client]bool)
		hub.history = make([]MQTTMessage, 0, n)
		hub.Unlock()
		savedBaseline := dxBaseline
		dxBaseline = nil

		for i := range payloads {
			ingestPSKRMessage(topics[i], payloads[i])
		}
		var with, without runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&with)
		hub.Lock()
		got := len(hub.history)
		hub.history = nil
		hub.Unlock()
		runtime.GC()
		runtime.ReadMemStats(&without)

		hub.Lock()
		hub.clients, hub.history = savedClients, savedHistory
		hub.Unlock()
		dxBaseline = savedBaseline

		if got != n {
			b.Fatalf("history holds %d reports, want %d", got, n)
		}
		retained := float64(with.HeapAlloc) - float64(without.HeapAlloc)
		b.ReportMetric(float64(unsafe.Sizeof(MQTTMessage{})), "struct-B")
		b.ReportMetric(retained/n, "heap-B/report")
		b.ReportMetric(retained/n*1e6/(1<<20), "MiB/1M-reports")
	}
}
