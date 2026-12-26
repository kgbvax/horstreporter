package main

import (
	"encoding/json"
	"os"
	"time"
)

// record_copy.go reports the age of the last good copy of the permanent
// tables (docs/runbooks/permanent-record-copies.md). scripts/record-export.sh
// writes the status file after the home machine tested a copy and sent back
// its checksum; this process only reads it.

// recordCopyStatusPath is -record-copy-status; empty = not configured.
var recordCopyStatusPath string

// recordCopyStatsBlock is record_copy in /api/stats.
type recordCopyStatsBlock struct {
	// LastGoodUnix is when the server started the last copy that arrived
	// complete; 0 = no good copy yet.
	LastGoodUnix int64 `json:"last_good_unix"`
	// AgeSeconds is the age of that copy (-1 = no good copy yet).
	AgeSeconds int64 `json:"age_seconds"`
	Bytes      int64 `json:"bytes"`
}

// recordCopyStats reads the status file; nil when the flag is not set. A
// missing or damaged file reads as "no good copy", never as a fresh one.
func recordCopyStats(path string, now time.Time) *recordCopyStatsBlock {
	if path == "" {
		return nil
	}
	none := &recordCopyStatsBlock{AgeSeconds: -1}
	b, err := os.ReadFile(path)
	if err != nil {
		return none
	}
	var f struct {
		DumpedUnix int64 `json:"dumped_unix"`
		Bytes      int64 `json:"bytes"`
	}
	if json.Unmarshal(b, &f) != nil || f.DumpedUnix <= 0 {
		return none
	}
	return &recordCopyStatsBlock{
		LastGoodUnix: f.DumpedUnix,
		AgeSeconds:   max(now.Unix()-f.DumpedUnix, 0),
		Bytes:        f.Bytes,
	}
}
