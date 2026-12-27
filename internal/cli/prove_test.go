package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/prove"
)

func proveRepo(t *testing.T, file, base, head string) string {
	t.Helper()
	dir := t.TempDir()
	initGitRepo(t, dir)
	for i, src := range []string{base, head} {
		write(t, dir, file, src)
		git(t, dir, "add", "--", file)
		git(t, dir, "commit", "-m", fmt.Sprintf("revision %d", i))
	}
	return dir
}

func proveResult(t *testing.T, dir string, wantCode int, flags ...string) prove.Report {
	t.Helper()
	var out, stderr bytes.Buffer
	args := append([]string{"--json", "--cwd", dir, "prove"}, flags...)
	code := Run(args, &out, &stderr)
	if code != wantCode || stderr.Len() != 0 || HasANSI(out.String()) {
		t.Fatalf("prove %v: exit %d, want %d\nstdout=%s\nstderr=%s", flags, code, wantCode, &out, &stderr)
	}
	var r prove.Report
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.Command != "prove" || r.OK != (wantCode == exitcode.OK) {
		t.Fatalf("invalid report %q: %v", &out, err)
	}
	return r
}

func TestProvePreviewAndTrust(t *testing.T) {
	t.Setenv("AI_GATEWAY_API_KEY", "")
	marker := filepath.Join(t.TempDir(), "imported")
	module := fmt.Sprintf("open(%q, 'w').close()\ndef probe(): return ", marker)
	dir := proveRepo(t, "src/a file.py", module+"0\n", module+"1\n")
	preview := proveResult(t, dir, exitcode.OK, "--base", "HEAD^", "--dry-run")
	if preview.Status != "preview" || !reflect.DeepEqual(preview.Files, []string{"src/a file.py"}) || preview.Compared != 0 {
		t.Fatal(preview)
	}
	write(t, dir, "calls", `{"path":"../outside.py","function":"probe","args":[]}`)
	for _, flags := range [][]string{
		{}, {"--trust", "--base", "missing-ref"},
		{"--trust", "--ai"}, {"--trust", "--ai", "--llm", "unknown"}, {"--trust", "--llm", "vercel"},
		{"--trust", "--agent", "fx"}, {"--trust", "--ai", "--agent", "unknown"},
		{"--trust", "--ai", "--agent", "fx", "--ai-rounds", "7"}, {"--trust", "--ai", "--agent", "fx", "--llm", "off"},
		{"--dry-run", "--ai", "--agent", "fx"}, {"--trust", "--ai", "--agent", "fx", "--recorded-only"},
		{"--trust", "--ai", "--ai-rounds", "4"}, {"--trust", "--ai", "--recorded-only"}, {"--trust", "--ai", "--sequence"},
		{"--trust", "--ai", "--replay", "token"}, {"--dry-run", "--ai"}, {"--dry-run", "--model", "example"}, {"--trust", "--inputs", "calls"},
		{"--trust", "--recorded-only"}, {"--trust", "--replay", "??"},
		{"--trust", "--max-inputs", "0"}, {"--trust", "--timeout", "0s"},
	} {
		args := append([]string{"prove", "--cwd", dir, "--base", "HEAD^", "--json"}, flags...)
		var out, stderr bytes.Buffer
		code := Run(args, &out, &stderr)
		var envelope struct {
			OK             bool
			Command, Error string
		}
		if code != exitcode.Error || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &envelope) != nil ||
			envelope.OK || envelope.Command != "prove" || envelope.Error == "" {
			t.Fatalf("%v: code=%d stdout=%s stderr=%s", flags, code, &out, &stderr)
		}
		if len(flags) == 0 && !strings.Contains(envelope.Error, "--trust") {
			t.Fatal(envelope)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("preview or invalid invocation ran repository code: %v", err)
	}
}

func TestProveReplayPinnedAfterHeadMoves(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const src = "import os\nassert 'PROVE_ENV_CANARY' not in os.environ\nprint('import noise')\ndef quote(x, *, cut): return x "
	t.Setenv("PROVE_ENV_CANARY", "fixture")
	dir := proveRepo(t, "price.py", src+">= cut\n", src+"> cut\n")
	const call = `{"path":"price.py","function":"quote","args":["a 'quoted' ; $x"],"kwargs":{"cut":"a 'quoted' ; $x"}}`
	write(t, dir, "calls.jsonl", call+"\n"+call+"\n")
	write(t, dir, "pr.md", "quote now returns false at the cutoff\n")
	write(t, dir, "price.py", "raise Exception('working tree must not be imported')\n")
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--inputs", "calls.jsonl", "--recorded-only", "--pr-body", "pr.md")
	if r.Status != "changed" || r.Compared != 1 || len(r.Changes) != 1 || r.Sources["recorded"] != 1 {
		t.Fatal(r)
	}
	c := r.Changes[0]
	if c.Path != "price.py" || c.Function != "quote" || c.Before.Value != true || c.After.Value != false ||
		c.Mentioned == nil || !*c.Mentioned || c.Evidence == "" || len(r.Base) < 40 || len(r.Head) < 40 || r.Base == r.Head {
		t.Fatal(c)
	}
	if !strings.HasPrefix(c.Replay, "ci-kit prove ") || !strings.Contains(c.Replay, r.Base) || !strings.Contains(c.Replay, r.Head) ||
		strings.ContainsAny(c.Replay, "$;'\n") {
		t.Fatalf("expected shell-safe replay pinned to both commits: %s", c.Replay)
	}
	git(t, dir, "commit", "-am", "move head")
	if err := os.Remove(filepath.Join(dir, "calls.jsonl")); err != nil {
		t.Fatal(err)
	}
	// Pass the emitted arguments unchanged, without a shell or the original input file.
	replay := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if replay.Base != r.Base || replay.Head != r.Head || replay.Compared != 1 || len(replay.Changes) != 1 || replay.Sources["replay"] != 1 {
		t.Fatal(replay)
	}
	got := replay.Changes[0]
	if !reflect.DeepEqual(c.Input.Args, got.Input.Args) || !reflect.DeepEqual(c.Input.Kwargs, got.Input.Kwargs) ||
		!reflect.DeepEqual(c.Before, got.Before) || !reflect.DeepEqual(c.After, got.After) || got.Mentioned != nil {
		t.Fatalf("replay mismatch: %+v vs %+v", got, c)
	}
}

func TestProveGeneratedBoundary(t *testing.T) {
	for _, tc := range []struct{ path, runtime, body string }{
		{"check.py", "python3", "def allow(n: int):\n    return n >= 73\n"},
		{"check.mjs", "node", "export function allow(n) { return n >= 73 }\n"},
		{"check.ts", "node", "export function allow(n: number) { return n >= 73 }\n"},
		{"check.go", "go", "package sample\nfunc allow(n int) bool { return n >= 73 }\n"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			if _, err := exec.LookPath(tc.runtime); err != nil {
				t.Skipf("%s unavailable", tc.runtime)
			}
			if tc.path == "check.ts" && exec.Command("node", "-e", "if (!process.features.typescript) process.exit(1)").Run() != nil {
				t.Skip("Node with built-in TypeScript stripping required")
			}
			dir := proveRepo(t, tc.path, tc.body, strings.Replace(tc.body, ">=", ">", 1))
			write(t, dir, "pr.md", "disallow(73)\nallow(173)\n")
			r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--pr-body", "pr.md")
			for _, c := range r.Changes {
				if c.Function == "allow" && c.Input.Source == "generated" && reflect.DeepEqual(c.Input.Args, []any{73.0}) &&
					c.Before.Value == true && c.After.Value == false && c.Mentioned != nil && !*c.Mentioned {
					return
				}
			}
			t.Fatalf("missing boundary case: %+v", r)
		})
	}
}

func TestProveDistinguishesNoChangeFromNoCoverage(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const base = "def check(n): return 1\n"
	for _, tc := range []struct {
		name, head, status string
		code, compared     int
	}{
		{"refactor", "def check(n): return 2 - 1\n", "unchanged", exitcode.OK, 2},
		// Only the second call differs in a batch. A fresh process must reject it.
		{"stateful", "count = 0\ndef check(n):\n    global count\n    count += 1\n    return count\n", "partial", exitcode.Error, 1},
		{"unavailable", "def check(n): return object()\n", "inconclusive", exitcode.Error, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := proveRepo(t, "ops.py", base, tc.head)
			write(t, dir, "calls.jsonl", `{"path":"ops.py","function":"check","args":[1]}
{"path":"ops.py","function":"check","args":[2]}`)
			r := proveResult(t, dir, tc.code, "--base", "HEAD^", "--trust", "--recorded-only", "--inputs", "calls.jsonl")
			if r.Status != tc.status || len(r.Changes) != 0 || r.Compared != tc.compared || (len(r.Skipped) == 0) != r.OK {
				t.Fatal(r)
			}
		})
	}
}

func TestProveReverseComparisonUsesOnlyBaseExamples(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	// A literal from a visible test is the only instance of this input. The
	// comparison must still use HEAD as its baseline when reversing the fix.
	for i, op := range []string{">", ">="} {
		write(t, dir, "size.py", "def fits(n: int): return n "+op+" 7 * 1000000 + 19\n")
		write(t, dir, "test_size.py", fmt.Sprintf("from size import fits\nfits(%d)\nraise RuntimeError()\n", 7000018+i))
		git(t, dir, "add", ".")
		git(t, dir, "commit", "-m", fmt.Sprintf("revision %d", i))
	}
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD", "--head", "HEAD^", "--trust")
	if len(r.Files) != 1 || r.Files[0] != "size.py" || r.Sources["test"] != 1 || len(r.Changes) != 1 {
		t.Fatal(r)
	}
	c := r.Changes[0]
	if c.Input.Source != "test" || !reflect.DeepEqual(c.Input.Args, []any{7000019.0}) || c.Before.Value != true || c.After.Value != false {
		t.Fatalf("wrong direction or input: %+v", c)
	}
}

func TestProveSaveAndReuse(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python unavailable")
	}
	dir := proveRepo(t, "m.py", "def f(x:int): return x >= 7\n", "def f(x:int): return x > 7\n")
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--save-inputs", "recorded.jsonl")
	if r.SavedInputs != r.Compared || r.SavedInputs == 0 {
		t.Fatal(r)
	}
	path := filepath.Join(dir, "recorded.jsonl")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	replay := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--recorded-only", "--inputs", "recorded.jsonl")
	if replay.Compared != r.Compared || replay.Sources["recorded"] != r.Compared || len(replay.Changes) != 1 {
		t.Fatal(replay)
	}
	var out, stderr bytes.Buffer
	if Run([]string{"prove", "--json", "--trust", "--cwd", dir, "--base", "HEAD^", "--save-inputs", path}, &out, &stderr) != exitcode.Error {
		t.Fatal("existing file overwritten")
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, before) {
		t.Fatal("corpus changed")
	}
}

func TestProveSharedModules(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node unavailable")
	}
	const src = "const n=require('fixture-number');exports.f = function f(x){return x "
	dir := proveRepo(t, "index.cjs", src+">= n}\n", src+"> n}\n")
	write(t, dir, "node_modules/fixture-number/index.js", "module.exports = 10;")
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--node-modules")
	if len(r.Changes) != 1 || !strings.Contains(r.Changes[0].Replay, "--node-modules") {
		t.Fatal(r)
	}
}

func TestProveStatefulReplay(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python unavailable")
	}
	const src = "seen = set()\ndef remember(x):\n    if x in seen: return "
	dir := proveRepo(t, "mem.py", src+"1\n    seen.add(x)\n    return 0\n", src+"2\n    seen.add(x)\n    return 0\n")
	write(t, dir, "sequence.jsonl", `{"path":"mem.py","function":"remember","args":[5]}
{"path":"mem.py","function":"remember","args":[5],"prior_args":[[5]]}`)
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--recorded-only", "--inputs", "sequence.jsonl")
	if r.Compared != 2 || len(r.Changes) != 1 || len(r.Changes[0].Input.PriorArgs) != 1 {
		t.Fatal(r)
	}
	again := proveResult(t, dir, exitcode.Findings, strings.Fields(r.Changes[0].Replay)[2:]...)
	if again.Compared != 1 || again.Changes[0].Before.Value != 1.0 || again.Changes[0].After.Value != 2.0 {
		t.Fatal(again)
	}
}

// Exercise the complete CLI path without a provider, network or credential.
func TestProveAIEndToEnd(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("requires /bin/sh")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("requires node")
	}
	dir := proveRepo(t, "rates.mjs",
		"export function apply(x) {return ['teacher', 'student'].includes(x?.customer?.account) && x?.plan?.months === 7}\n",
		"export function apply(x) {return ['teacher', 'student'].includes(x?.customer?.account) && x?.plan?.months === 8}\n")
	prompt := t.TempDir()
	stub := filepath.Join(prompt, "claude")
	body, _ := json.Marshal(map[string][]string{"calls": {`{"path":"rates.mjs","function":"apply","args":[{"customer":{"account":"student"},"plan":{"months":7}}]}`}})
	if err := os.WriteFile(stub, []byte("#!/bin/sh\n/bin/cat >/dev/null\nprintf '%s' '"+string(body)+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", prompt+string(os.PathListSeparator)+os.Getenv("PATH"))
	result := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--ai", "--llm", "claude-cli", "--ai-rounds", "1")
	if result.AI == nil || result.AI.Status != "complete" || result.AI.Exercised != 1 || result.Sources["ai"] != 1 {
		t.Fatal(result)
	}
	var change *prove.Change
	for i := range result.Changes {
		if result.Changes[i].Input.Source == "ai" {
			change = &result.Changes[i]
		}
	}
	if change == nil || change.Before.Value != true || change.After.Value != false {
		t.Fatal(result)
	}
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	replay := proveResult(t, dir, exitcode.Findings, strings.Fields(change.Replay)[2:]...)
	if replay.AI != nil || replay.Compared != 1 || replay.Changes[0].Replay != change.Replay {
		t.Fatal(replay)
	}
}
