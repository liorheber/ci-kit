package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/prove"
)

func TestProveIsolatesIndependentGoCalls(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	// The writer really changed. The independent reader has identical
	// behavior in both commits unless a previous probe polluted its cwd.
	const src = `package store

import "os"

func Write() string {
	const version = "old"
	if err := os.WriteFile("receipt", []byte(version), 0600); err != nil { panic(err) }
	return version
}

func Read() string {
	b, err := os.ReadFile("receipt")
	if os.IsNotExist(err) { return "empty" }
	if err != nil { panic(err) }
	return string(b)
}
`
	dir := proveRepo(t, "store/receipt.go", src, strings.Replace(src, `"old"`, `"new"`, 1))
	write(t, dir, "calls.jsonl", `{"path":"store/receipt.go","function":"Write","args":[]}
{"path":"store/receipt.go","function":"Read","args":[]}
`)
	compare := func() prove.Report {
		t.Helper()
		r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--recorded-only", "--chosen", "calls.jsonl")
		if r.Targets != 2 || r.Exercised != 2 || r.Compared != 2 || r.Sources["chosen"] != 2 || len(r.Skipped) != 0 || len(r.Changes) != 1 {
			t.Fatalf("independent calls must compare both targets and report only the writer: %+v", r)
		}
		return r
	}
	first, second := compare(), compare()
	if !reflect.DeepEqual(first.Changes, second.Changes) || !reflect.DeepEqual(first.Coverage, second.Coverage) {
		t.Fatalf("comparison was not reproducible: %+v vs %+v", first, second)
	}
	c := first.Changes[0]
	if c.Function != "Write" || c.Before.Kind != "return" || c.After.Kind != "return" || c.Before.Value != "old" || c.After.Value != "new" {
		t.Fatalf("unexpected writer result: %+v", c)
	}
	if !strings.HasPrefix(c.Replay, "ci-kit prove ") {
		t.Fatalf("missing replay: %q", c.Replay)
	}
	replay := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if replay.Compared != 1 || len(replay.Changes) != 1 || replay.Changes[0].Replay != c.Replay ||
		!reflect.DeepEqual(replay.Changes[0].Before, c.Before) || !reflect.DeepEqual(replay.Changes[0].After, c.After) {
		t.Fatalf("writer did not replay independently: %+v", replay)
	}

	// Setup and the target deliberately share one workspace. This also
	// verifies that the writer actually persisted the otherwise hidden data.
	write(t, dir, "calls.jsonl", `{"path":"store/receipt.go","function":"Read","args":[],"setup":[{"function":"Write","args":[]}]}`)
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--recorded-only", "--chosen", "calls.jsonl")
	if r.Compared != 1 || len(r.Changes) != 1 || r.Changes[0].Function != "Read" ||
		r.Changes[0].Before.Value != "old" || r.Changes[0].After.Value != "new" || len(r.Changes[0].Input.Setup) != 1 {
		t.Fatalf("explicit setup lost its effects: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, "store", "receipt")); !os.IsNotExist(err) {
		t.Fatalf("the caller's working tree was modified: %v", err)
	}
}

func TestProveRestoresSameSizeWritesWithPreservedTimestamp(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	// A same-length, in-place rewrite with the original mtime preserves
	// the inode, size, mode and modification time of the tracked file.
	const src = `import os
from pathlib import Path
data = Path(__file__).with_name("stock.txt")

def save():
    before = data.stat()
    data.write_bytes(b"AAA")
    os.utime(data, ns=(before.st_atime_ns, before.st_mtime_ns))
    return True

def read():
    return data.read_text()
`
	dir := t.TempDir()
	initGitRepo(t, dir)
	for _, version := range []string{"AAA", "BBB"} {
		write(t, dir, "stock.txt", "abc")
		write(t, dir, "store.py", strings.Replace(src, "AAA", version, 1))
		git(t, dir, "add", "stock.txt", "store.py")
		git(t, dir, "commit", "-m", version)
	}
	write(t, dir, "calls.jsonl", `{"path":"store.py","function":"save","args":[]}
{"path":"store.py","function":"read","args":[]}
`)
	r := proveResult(t, dir, exitcode.OK, "--base", "HEAD^", "--trust", "--recorded-only", "--chosen", "calls.jsonl")
	if r.Status != "unchanged" || r.Compared != 2 || r.Exercised != 2 || r.Sources["chosen"] != 2 || len(r.Skipped) != 0 || len(r.Changes) != 0 {
		t.Fatalf("independent reader saw a previous write: %+v", r)
	}
}

func TestProveDetectsTransientFileInBatch(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	// Together the two calls leave the file tree looking pristine. Running
	// the reader against the writer's state would hide a real difference.
	const src = `from pathlib import Path

def cache(action):
    pending = Path(__file__).with_name("pending")
    if action == "prime":
        pending.write_text("ready")
        return 0
    if pending.exists():
        pending.unlink()
        return 1
    return "old"
`
	dir := proveRepo(t, "cache.py", src, strings.Replace(src, `"old"`, `"new"`, 1))
	write(t, dir, "calls.jsonl", `{"path":"cache.py","function":"cache","args":["prime"]}
{"path":"cache.py","function":"cache","args":["check"]}
`)
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--recorded-only", "--chosen", "calls.jsonl")
	if r.Compared != 2 || r.Sources["chosen"] != 2 || len(r.Skipped) != 0 || len(r.Changes) != 1 {
		t.Fatalf("transient file masked a change: %+v", r)
	}
	c := r.Changes[0]
	if !reflect.DeepEqual(c.Input.Args, []any{"check"}) || c.Before.Value != "old" || c.After.Value != "new" || !strings.HasPrefix(c.Replay, "ci-kit prove ") {
		t.Fatalf("incorrect change: %+v", c)
	}
	again := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if again.Compared != 1 || len(again.Changes) != 1 || again.Changes[0].Replay != c.Replay ||
		!reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) {
		t.Fatalf("independent reader did not replay: %+v", again)
	}
}
