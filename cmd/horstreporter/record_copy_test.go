package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecordCopyStats(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	if recordCopyStats("", now) != nil {
		t.Fatal("an unset flag must report nothing")
	}
	path := filepath.Join(t.TempDir(), "last-good.json")
	none := recordCopyStatsBlock{AgeSeconds: -1}
	if got := recordCopyStats(path, now); got == nil || *got != none {
		t.Fatalf("missing file = %+v", got)
	}
	for content, want := range map[string]recordCopyStatsBlock{
		`{"dumped_unix":1799990000,"bytes":42}`: {LastGoodUnix: 1_799_990_000, AgeSeconds: 10_000, Bytes: 42},
		`{"dumped_unix":17999`:                  none,
		`{}`:                                    none,
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := recordCopyStats(path, now); got == nil || *got != want {
			t.Errorf("%s = %+v, want %+v", content, got, want)
		}
	}
}
