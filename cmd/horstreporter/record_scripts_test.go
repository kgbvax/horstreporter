package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// recordCopyRig runs scripts/record-fetch.sh against scripts/record-export.sh
// with a fake ssh (calls the export script like a forced command) and a fake
// pg_dump (prints $FAKE_DUMP).
type recordCopyRig struct {
	t                    *testing.T
	bin, state, dir      string
	exportPath, fetchCmd string
}

const goodDump = "CREATE TABLE a ();\n--\n-- PostgreSQL database dump complete\n--\n\n\\unrestrict x\n"

func newRecordCopyRig(t *testing.T) *recordCopyRig {
	t.Helper()
	for _, tool := range []string{"bash", "gzip", "flock", "sha256sum", "mkfifo"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is missing", tool)
		}
	}
	scripts, err := filepath.Abs("../../scripts")
	if err != nil {
		t.Fatal(err)
	}
	r := &recordCopyRig{t: t, bin: t.TempDir(), state: t.TempDir(), dir: filepath.Join(t.TempDir(), "copies"),
		exportPath: filepath.Join(scripts, "record-export.sh"), fetchCmd: filepath.Join(scripts, "record-fetch.sh")}
	r.script("pg_dump", `printf '%s' "$FAKE_DUMP"; exit "${FAKE_DUMP_EXIT:-0}"`)
	// Drops the options and the host; CUT_AT cuts the transfer after n bytes,
	// SPOIL_SUM changes the reported checksum.
	r.script("ssh", `while [ "$1" = -o ]; do shift 2; done; shift
export SSH_ORIGINAL_COMMAND="$*"
if [ "$1" != dump ] && [ -n "${SPOIL_SUM:-}" ]; then SSH_ORIGINAL_COMMAND="done $(printf '0%.0s' {1..64})"; fi
if [ "$1" = dump ] && [ -n "${CUT_AT:-}" ]; then "$EXPORT" | head -c "$CUT_AT"; exit 0; fi
exec "$EXPORT"`)
	return r
}

func (r *recordCopyRig) script(name, body string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.bin, name), []byte("#!/bin/bash\n"+body+"\n"), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

func (r *recordCopyRig) run(cmd *exec.Cmd, env ...string) (string, error) {
	cmd.Env = append(os.Environ(), "PATH="+r.bin+":"+os.Getenv("PATH"), "EXPORT="+r.exportPath,
		"HORST_RECORD_STATE_DIR="+r.state, "FAKE_DUMP="+goodDump, "SSH_ORIGINAL_COMMAND=")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *recordCopyRig) fetch(env ...string) (string, error) {
	return r.run(exec.Command(r.fetchCmd, "server", r.dir), env...)
}

func (r *recordCopyRig) files() string {
	r.t.Helper()
	var names []string
	_ = filepath.WalkDir(r.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(r.dir, p)
			names = append(names, rel)
		}
		return err
	})
	return strings.Join(names, " ")
}

func (r *recordCopyRig) status() string {
	b, _ := os.ReadFile(filepath.Join(r.state, "last-good.json"))
	return string(b)
}

func TestRecordCopyGood(t *testing.T) {
	r := newRecordCopyRig(t)
	before := time.Now()
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	today := time.Now().UTC().Format("2006-01-02")
	if before.UTC().Format("2006-01-02") != today {
		t.Skip("midnight passed during the test")
	}
	want := fmt.Sprintf("monthly/record-%s.sql.gz record-%s.sql.gz", today, today)
	if got := r.files(); got != want {
		t.Fatalf("files = %q, want %q", got, want)
	}
	st := recordCopyStats(filepath.Join(r.state, "last-good.json"), time.Now())
	if st == nil || st.LastGoodUnix < before.Unix() || st.AgeSeconds > 60 || st.Bytes == 0 {
		t.Fatalf("status = %+v (%s)", st, r.status())
	}
}

func TestRecordCopyBadTransferKeepsTheGoodOne(t *testing.T) {
	for name, env := range map[string][]string{
		"cut off":           {"CUT_AT=20"},
		"cut before gzip":   {"CUT_AT=0"},
		"dump failed":       {"FAKE_DUMP_EXIT=1"},
		"dump not complete": {"FAKE_DUMP=CREATE TABLE a ();"},
		"wrong checksum":    {"SPOIL_SUM=1"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRecordCopyRig(t)
			if out, err := r.fetch(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			files, status := r.files(), r.status()
			if out, err := r.fetch(env...); err == nil {
				t.Fatalf("a bad copy was accepted: %s", out)
			}
			if r.files() != files || r.status() != status {
				t.Fatalf("files %q → %q, status %q → %q", files, r.files(), status, r.status())
			}
		})
	}
}

func TestRecordCopyRetention(t *testing.T) {
	r := newRecordCopyRig(t)
	if err := os.MkdirAll(filepath.Join(r.dir, "monthly"), 0o755); err != nil {
		t.Fatal(err)
	}
	month := time.Now().UTC().Format("2006-01")
	for _, n := range []string{"record-2020-01-05.sql.gz", "record-2020-01-12.sql.gz", "record-2020-01-19.sql.gz",
		"notes.txt", "monthly/record-2020-01-05.sql.gz", "monthly/record-" + month + "-01.sql.gz"} {
		if err := os.WriteFile(filepath.Join(r.dir, n), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := r.fetch("HORST_RECORD_KEEP=2"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got := r.files()
	for _, want := range []string{"notes.txt", "monthly/record-2020-01-05.sql.gz", "monthly/record-" + month + "-01.sql.gz", " record-2020-01-19.sql.gz"} {
		if !strings.Contains(got, want) {
			t.Errorf("%s is gone: %s", want, got)
		}
	}
	if strings.Contains(got, "2020-01-12") || strings.Count(got, "monthly/") != 2 {
		t.Errorf("files = %s", got)
	}
}

// Two runs at once: the server refuses the second one, and the first one still
// ends with a good copy.
func TestRecordCopyTwoRunsAtOnce(t *testing.T) {
	r := newRecordCopyRig(t)
	started := filepath.Join(r.state, "started")
	r.script("pg_dump", `touch "$HORST_RECORD_STATE_DIR/started"
while [ ! -e "$HORST_RECORD_STATE_DIR/go" ]; do sleep 0.05; done
printf '%s' "$FAKE_DUMP"`)
	type result struct {
		out string
		err error
	}
	first := make(chan result, 1)
	go func() {
		out, err := r.fetch()
		first <- result{out, err}
	}()
	for i := 0; ; i++ {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if i > 200 {
			t.Fatal("the first run did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	out, err := r.fetch()
	if werr := os.WriteFile(filepath.Join(r.state, "go"), nil, 0o644); werr != nil {
		t.Fatal(werr)
	}
	if err == nil || !strings.Contains(out, "another copy is running") {
		t.Errorf("second run: %v, %s", err, out)
	}
	if res := <-first; res.err != nil {
		t.Fatalf("first run: %v, %s", res.err, res.out)
	}
	if got := r.files(); strings.Count(got, ".sql.gz") != 2 || strings.Contains(got, ".record.") {
		t.Errorf("files = %s", got)
	}
}

// A clock in the past must neither delete a copy nor report a good one.
func TestRecordCopyWrongClock(t *testing.T) {
	r := newRecordCopyRig(t)
	if out, err := r.fetch(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	files, status := r.files(), r.status()
	r.script("date", `case "$*" in *%Y*) echo 2020-01-01;; *) exec /bin/date "$@";; esac`)
	if out, err := r.fetch("HORST_RECORD_KEEP=1"); err == nil || !strings.Contains(out, "newer than today") {
		t.Fatalf("%v: %s", err, out)
	}
	if r.files() != files || r.status() != status {
		t.Fatalf("files %q → %q", files, r.files())
	}
}

func TestRecordExportRefusesOtherCommands(t *testing.T) {
	r := newRecordCopyRig(t)
	for _, c := range []string{"", "sh", "dump; id", "dump x", "done", "done abc", "done $(id)"} {
		if out, err := r.run(exec.Command(r.exportPath), "SSH_ORIGINAL_COMMAND="+c); err == nil || !strings.Contains(out, "refused") {
			t.Errorf("%q: err=%v out=%q", c, err, out)
		}
	}
}
