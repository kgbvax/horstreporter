package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// archiveCopyRig runs scripts/archive-fetch.sh against scripts/archive-export.sh
// with a fake ssh. CUT=<name part> stops the transfer of such a file after 5 bytes.
type archiveCopyRig struct {
	t                       *testing.T
	bin, state, server, dir string
}

func newArchiveCopyRig(t *testing.T) *archiveCopyRig {
	t.Helper()
	for _, tool := range []string{"bash", "flock", "sha256sum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is missing", tool)
		}
	}
	r := &archiveCopyRig{t: t, bin: t.TempDir(), state: t.TempDir(), server: t.TempDir(), dir: filepath.Join(t.TempDir(), "home")}
	fake := `#!/bin/bash
[ "$1" = -n ] || exit 9
shift
while [ "$1" = -o ]; do shift 2; done; shift
export SSH_ORIGINAL_COMMAND="$*"
echo "$*" >>"$HORST_ARCHIVE_STATE_DIR/log"
if [ -n "${CUT:-}" ] && [[ "$*" == get*"$CUT"* ]]; then "$EXPORT" | head -c 5; exit 255; fi
if [ -n "${SPOIL:-}" ] && [[ "$*" == get*"$SPOIL"* ]]; then "$EXPORT" | tr a-z A-Z; exit 0; fi
if [ -n "${NODONE:-}" ] && [[ "$*" == done* ]]; then exit 255; fi
exec "$EXPORT"`
	if err := os.WriteFile(filepath.Join(r.bin, "ssh"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *archiveCopyRig) script(name string, args []string, env ...string) (string, error) {
	r.t.Helper()
	scripts, err := filepath.Abs("../../scripts")
	if err != nil {
		r.t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(scripts, name), args...)
	cmd.Env = append(os.Environ(), "PATH="+r.bin+":"+os.Getenv("PATH"), "EXPORT="+filepath.Join(scripts, "archive-export.sh"),
		"HORST_ARCHIVE_DIR="+r.server, "HORST_ARCHIVE_STATE_DIR="+r.state)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *archiveCopyRig) fetch(env ...string) (string, error) {
	return r.script("archive-fetch.sh", []string{"server", r.dir}, env...)
}

// day puts a finished day on the server.
func (r *archiveCopyRig) day(base, contents string) {
	r.t.Helper()
	list := ""
	for _, ext := range []string{".json", ".parquet"} {
		data := []byte(contents + ext)
		if err := os.WriteFile(filepath.Join(r.server, base+ext), data, 0o644); err != nil {
			r.t.Fatal(err)
		}
		list += fmt.Sprintf("%x  %s%s\n", sha256.Sum256(data), base, ext)
	}
	if err := os.WriteFile(filepath.Join(r.server, base+".sha256"), []byte(list), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *archiveCopyRig) home(name string) string {
	b, err := os.ReadFile(filepath.Join(r.dir, name))
	if err != nil {
		return "missing"
	}
	return string(b)
}

func (r *archiveCopyRig) arrived() map[string]bool {
	return readArrivedDays(filepath.Join(r.state, "arrived"))
}

func (r *archiveCopyRig) requests() string {
	log := filepath.Join(r.state, "log")
	b, _ := os.ReadFile(log)
	_ = os.Remove(log)
	return string(b)
}

func TestArchiveCopyFetchesEveryMissingDay(t *testing.T) {
	r := newArchiveCopyRig(t)
	for d := 1; d <= 21; d++ {
		r.day(fmt.Sprintf("pskreporter-2026-12-%02d", d), fmt.Sprintf("day %d", d))
	}
	// Not finished (no checksum file), and a file of somebody else.
	_ = os.WriteFile(filepath.Join(r.server, "pskreporter-2026-12-22.parquet"), []byte("half"), 0o644)
	_ = os.WriteFile(filepath.Join(r.server, "secret.sha256"), []byte("x"), 0o644)
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := r.home("2026/pskreporter-2026-12-07.parquet"); got != "day 7.parquet" {
		t.Errorf("day 7 = %q", got)
	}
	if n := len(r.arrived()); n != 21 {
		t.Errorf("%d days arrived, want 21", n)
	}
	check := exec.Command("sha256sum", "-c", "--quiet", "pskreporter-2026-12-21.sha256")
	check.Dir = filepath.Join(r.dir, "2026")
	if out, err := check.CombinedOutput(); err != nil {
		t.Errorf("the checksum file does not fit: %s", out)
	}
	r.requests()
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := r.requests(); got != "list\n" {
		t.Errorf("a second run asked for %q", got)
	}
}

func TestArchiveCopyContinuesATransfer(t *testing.T) {
	r := newArchiveCopyRig(t)
	r.day("pskreporter-2026-12-01", "first")
	r.day("pskreporter-2026-12-02", "second")
	if out, err := r.fetch("CUT=2026-12-01.parquet"); err == nil {
		t.Fatalf("a cut transfer counts as good: %s", out)
	}
	if got := r.home("2026/pskreporter-2026-12-01.parquet"); got != "missing" {
		t.Errorf("the unfinished file is in place: %q", got)
	}
	if a := r.arrived(); a["pskreporter-2026-12-01"] || !a["pskreporter-2026-12-02"] {
		t.Errorf("arrived = %v, want only 2 December", a)
	}
	r.requests()
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := r.requests(); !strings.Contains(got, "get pskreporter-2026-12-01.parquet 5\n") {
		t.Errorf("the transfer did not continue at byte 5: %q", got)
	}
	if got := r.home("2026/pskreporter-2026-12-01.parquet"); got != "first.parquet" {
		t.Errorf("file = %q", got)
	}
}

func TestArchiveCopyRefusesSpoiledData(t *testing.T) {
	r := newArchiveCopyRig(t)
	r.day("pskreporter-2026-12-01", "first")
	if out, err := r.fetch("SPOIL=parquet"); err == nil {
		t.Fatalf("spoiled data counts as good: %s", out)
	}
	if r.home("2026/pskreporter-2026-12-01.parquet") != "missing" || len(r.arrived()) != 0 {
		t.Fatal("spoiled data was kept")
	}
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	// The server changes a published name: the good day at home stays.
	r.day("pskreporter-2026-12-01", "changed")
	_ = os.Remove(filepath.Join(r.state, "arrived"))
	if out, err := r.fetch(); err == nil {
		t.Fatalf("a changed file is no problem: %s", out)
	}
	if got := r.home("2026/pskreporter-2026-12-01.parquet"); got != "first.parquet" {
		t.Errorf("the complete file was replaced: %q", got)
	}
}

func TestArchiveCopyNewRevisionAndLateConfirmation(t *testing.T) {
	r := newArchiveCopyRig(t)
	r.day("pskreporter-2026-12-01", "first")
	if out, err := r.fetch("NODONE=1"); err == nil {
		t.Fatalf("an unconfirmed day is no problem: %s", out)
	}
	r.requests()
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := r.requests(); strings.Contains(got, "get") || !r.arrived()["pskreporter-2026-12-01"] {
		t.Errorf("want only a confirmation, got %q", got)
	}
	for _, ext := range []string{".sha256", ".json", ".parquet"} {
		_ = os.Remove(filepath.Join(r.server, "pskreporter-2026-12-01"+ext))
	}
	r.day("pskreporter-2026-12-01.r2", "second")
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if r.home("2026/pskreporter-2026-12-01.r2.parquet") != "second.parquet" ||
		r.home("2026/pskreporter-2026-12-01.parquet") != "missing" ||
		r.home("replaced/pskreporter-2026-12-01.parquet") != "first.parquet" {
		t.Error("the new revision did not replace the old one")
	}
}

func TestArchiveCopySurvivesOldTrouble(t *testing.T) {
	r := newArchiveCopyRig(t)
	r.day("pskreporter-2026-12-01", "one")
	r.day("pskreporter-2026-12-02", "two")
	r.day("pskreporter-2026-12-02.r2", "two again") // the server died before it removed the first revision
	r.day("pskreporter-2026-12-03", "three")
	_ = os.Remove(filepath.Join(r.server, "pskreporter-2026-12-01.parquet"))
	lock := filepath.Join(r.dir, ".partial", "lock")
	if err := os.MkdirAll(lock, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := r.fetch(); err == nil {
		t.Fatalf("a fresh lock was ignored: %s", out)
	}
	old := time.Now().Add(-7 * time.Hour)
	_ = os.Chtimes(lock, old, old)
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if r.home("2026/pskreporter-2026-12-03.parquet") != "three.parquet" || r.home("2026/pskreporter-2026-12-02.r2.parquet") != "two again.parquet" ||
		r.home("2026/pskreporter-2026-12-02.parquet") != "missing" {
		t.Error("the good days did not arrive")
	}

	// Home damage: a file lost its contents, and an older revision was left.
	if err := os.Truncate(filepath.Join(r.dir, "2026/pskreporter-2026-12-03.parquet"), 0); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(r.dir, "2026/pskreporter-2026-12-02.parquet"), []byte("two"), 0o644)
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if r.home("2026/pskreporter-2026-12-03.parquet") != "three.parquet" || r.home("2026/pskreporter-2026-12-02.parquet") != "missing" ||
		r.home("2026/pskreporter-2026-12-02.r2.parquet") != "two again.parquet" {
		t.Error("the damage was not repaired")
	}
}

func TestArchiveExportRefusesOtherCommands(t *testing.T) {
	r := newArchiveCopyRig(t)
	r.day("pskreporter-2026-12-01", "first")
	_ = os.WriteFile(filepath.Join(filepath.Dir(r.server), "x.json"), []byte("secret"), 0o644)
	for _, cmd := range []string{"", "ls", "get /etc/passwd 0", "get ../x.json 0", "get pskreporter-2026-12-01.parquet", "list; id",
		"get pskreporter-2026-12-01.parquet 0; id", "get pskreporter-2026-12-01.parquet -5", "rm pskreporter-2026-12-01.parquet",
		"done pskreporter-2026-12-01 " + strings.Repeat("0", 64), "done pskreporter-2026-12-09 " + strings.Repeat("0", 64)} {
		if out, err := r.script("archive-export.sh", nil, "SSH_ORIGINAL_COMMAND="+cmd); err == nil {
			t.Errorf("%q was accepted: %s", cmd, out)
		}
	}
	if len(r.arrived()) != 0 {
		t.Error("a refused command recorded an arrival")
	}
}
