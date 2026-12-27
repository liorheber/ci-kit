package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/gitx"
)

func gateRepo(t *testing.T, manifest, before, after string) string {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "prices.py", before)
	write(t, dir, ".ci/calls.jsonl", manifest)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "Protected behavior")
	write(t, dir, "prices.py", after)
	git(t, dir, "rm", "--", ".ci/calls.jsonl")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "Change calculation and remove the file")
	// Neither HEAD nor a local replacement may weaken the requirement.
	write(t, dir, ".ci/calls.jsonl", `{"path":"prices.py","function":"cost","args":[1]}`)
	return dir
}

const requirePrice = `{"path":"prices.py","function":"cost","args":[10],"expect":{"kind":"return","value":10}}`

func TestProveGatePinsReviewedCalls(t *testing.T) {
	dir := gateRepo(t, "\n"+requirePrice+"\n"+`{"path":"prices.py","function":"cost","args":[3]}`, "def cost(n): return n\n", "def cost(n): return n if n!=10 else 8\n")
	opts := []string{"--base", "HEAD^", "--gate", ".ci/calls.jsonl", "--recorded-only"}
	preview := proveResult(t, dir, 0, append(opts, "--dry-run")...)
	if preview.Gate == nil || preview.Gate.Status != "preview" || preview.Gate.Required != 2 || preview.Gate.Verified != 0 || len(preview.InputChecks) != 1 || preview.InputChecks[0].Calls != 2 {
		t.Fatal(preview)
	}
	r := proveResult(t, dir, 1, append(opts, "--trust")...)
	blob, err := gitx.Run(dir, "rev-parse", "HEAD^:.ci/calls.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	g := r.Gate
	if g == nil || g.Status != "blocked" || g.Scope != "listed_calls" || g.Blob != strings.TrimSpace(blob) ||
		g.Verified != 2 || g.Cases[0].Status != "changed" || g.Cases[0].Line != 2 || g.Cases[1].Status != "unchanged" || r.Compared != 2 || r.Sources["contract"] != 2 || len(r.Changes) != 1 || r.Coverage[0].Inputs != 2 {
		t.Fatal(r)
	}
	flags := strings.Fields(r.Changes[0].Replay)
	again := proveResult(t, dir, 1, flags[2:]...)
	if again.Gate != nil || len(again.Changes) != 1 || again.Changes[0].Replay != r.Changes[0].Replay {
		t.Fatal(again)
	}
	// Discovery still runs. A proposed duplicate cannot take required credit.
	write(t, dir, "proposals", `{"path":"prices.py","function":"cost","args":[10]}`)
	both := proveResult(t, dir, 1, "--base", "HEAD^", "--gate", ".ci/calls.jsonl", "--trust", "--proposals", "proposals")
	if both.Gate.Scope != "contract+discovery" || both.Sources["contract"] != 2 || both.Sources["proposed"] != 0 || both.Sources["generated"] == 0 || len(both.Changes) != 1 {
		t.Fatal(both)
	}
}

func TestProveGateStableOutcomes(t *testing.T) {
	const src = "def cost(n):\n    if n<0: raise ValueError('invalid')\n    return n\n"
	for _, tc := range []struct{ manifest, reason string }{
		{requirePrice, ""},
		{`{"path":"prices.py","function":"cost","args":[-1],"expect":{"kind":"throw","value":"ValueError"}}`, ""},
		{`{"path":"prices.py","function":"cost","args":[-1]}`, "contract_unexpected_error"},
		{`{"path":"prices.py","function":"cost","args":[2],"expect":{"kind":"return","value":3}}`, "contract_base_mismatch"},
		{`{"path":"prices.py","function":"absent","args":[]}`, "contract_base_unavailable"},
	} {
		dir := gateRepo(t, tc.manifest, src, src)
		exit := 0
		if tc.reason != "" {
			exit = 2
		}
		r := proveResult(t, dir, exit, "--base", "HEAD^", "--gate", ".ci/calls.jsonl", "--trust")
		if r.Gate == nil || r.Gate.Cases[0].Reason != tc.reason || (tc.reason == "" && (r.Gate.Status != "passed" || r.Gate.Verified != 1)) || (tc.reason != "" && (r.Gate.Status != "incomplete" || r.Gate.Verified != 0)) {
			t.Fatal(r)
		}
	}
}

func TestProveGateDetectsUnstableEquality(t *testing.T) {
	src := "import random\ndef cost(n):return random.random()\n"
	dir := gateRepo(t, `{"path":"prices.py","function":"cost","args":[1]}`, src, src)
	r := proveResult(t, dir, 2, "--base", "HEAD^", "--gate", ".ci/calls.jsonl", "--trust")
	if r.Gate.Status != "incomplete" || r.Gate.Cases[0].Reason != "unstable_or_unconfirmed" || r.Compared != 0 {
		t.Fatal(r)
	}
}

func TestProveGateRejectsInvalidPolicy(t *testing.T) {
	for _, spec := range []struct{ file, manifest string }{
		{"missing", requirePrice}, {"../calls", requirePrice}, {"", requirePrice},
		{".ci/calls.jsonl", " \n"},
		{".ci/calls.jsonl", requirePrice + "\n" + requirePrice},
		{".ci/calls.jsonl", `{"path":"prices.py","function":"cost","args":["private"],"args":[2]}`},
		{".ci/calls.jsonl", `{"path":"prices.py","function":"cost","args":[2],"expect":{"kind":"return"}}`},
		{".ci/calls.jsonl", `{"path":"prices.py","function":"cost","args":[2],"source":"generated"}`},
	} {
		dir := gateRepo(t, spec.manifest, "", "")
		var out, stderr bytes.Buffer
		code := Run([]string{"prove", "--json", "--cwd", dir, "--base", "HEAD^", "--dry-run", "--gate", spec.file}, &out, &stderr)
		if code != 2 || out.Len() != 0 || !json.Valid(stderr.Bytes()) || strings.Contains(stderr.String(), "private") {
			t.Fatal(code, out.String(), stderr.String())
		}
	}
}

func TestProveGateDiscoveryCanBlock(t *testing.T) {
	dir := gateRepo(t, requirePrice, "def cost(n): return n\n", "def cost(n): return n if n else 42\n")
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--gate", ".ci/calls.jsonl")
	if r.Gate.Status != "blocked" || r.Gate.Verified != 1 || r.Gate.Cases[0].Status != "unchanged" || len(r.Changes) == 0 || r.Changes[0].Input.Source != "generated" {
		t.Fatal(r)
	}
}

func TestProveGateExportWitness(t *testing.T) {
	const src = "def cost(order):\n    first = next(iter(order))\n    order[first] -= 1\n    return first\n"
	const call = `{"path":"prices.py","function":"cost","args":[{"z":3,"a":2}]}`
	dir := gateRepo(t, call, src, strings.Replace(src, "-= 1", "-= 2", 1))
	flags := []string{"--base", "HEAD^", "--gate", ".ci/calls.jsonl", "--trust", "--recorded-only", "--save-contract", "candidate"}
	r := proveResult(t, dir, 1, flags...)
	b, err := os.ReadFile(filepath.Join(dir, "candidate"))
	if err != nil || r.SavedContract != 1 || !bytes.Contains(b, []byte(`"expect":{"kind":"return","value":"z","after":`)) || !bytes.Contains(b, []byte(`"z":3,"a":2`)) || bytes.Contains(b, []byte("source")) {
		t.Fatalf("%v %s", err, b)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(dir, "candidate")); err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal("private file expected")
		}
	}
	var out, stderr bytes.Buffer
	if Run(append([]string{"prove", "--cwd", dir, "--json"}, flags...), &out, &stderr) != 2 || !json.Valid(stderr.Bytes()) {
		t.Fatal("refusing to overwrite", stderr.String())
	}
	opts := flags[:len(flags)-2]
	for _, tc := range []struct {
		before string
		exit   int
	}{{src, 0}, {strings.Replace(src, "-= 1", "-= 2", 1), 2}} {
		other := gateRepo(t, string(b), tc.before, tc.before)
		same := proveResult(t, other, tc.exit, append(opts, "--save-contract", "empty")...)
		if _, err := os.Stat(filepath.Join(other, "empty")); !os.IsNotExist(err) {
			t.Fatal(err)
		}
		row := same.Gate.Cases[0]
		if tc.exit == 2 && (row.Reason != "contract_base_mismatch" || len(row.Expected) == 0 || row.Actual == nil || row.Replay == "") {
			t.Fatal(row)
		}
	}
}

func TestProveGateRejectsBypass(t *testing.T) {
	dir := gateRepo(t, requirePrice+"\n"+strings.Replace(requirePrice, "[10]", "[11]", 1), "", "")
	for _, extra := range [][]string{{"--gate", ".ci/calls.jsonl"}, {"--max-inputs", "1"}, {"--sequence"}, {"--save-contract", "p"}} {
		var out, stderr bytes.Buffer
		if Run(append([]string{"prove", "--json", "--dry-run", "--cwd", dir, "--base", "HEAD^", "--gate", ".ci/calls.jsonl"}, extra...), &out, &stderr) != 2 || !json.Valid(stderr.Bytes()) {
			t.Fatal(extra, out.String())
		}
	}
}

func TestProveGateReplayRemovedErrorContract(t *testing.T) {
	dir := gateRepo(t, `{"path":"prices.py","function":"cost","args":[-1],"expect":{"kind":"throw","value":"ValueError"}}`,
		"def cost(n): raise ValueError()\n", "def other(): pass\n")
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--gate", ".ci/calls.jsonl", "--recorded-only", "--trust")
	if r.Gate.Verified != 1 || len(r.Changes) != 1 || r.Changes[0].After.Kind != "missing" {
		t.Fatal(r)
	}
	again := proveResult(t, dir, 1, strings.Fields(r.Changes[0].Replay)[2:]...)
	if len(again.Changes) != 1 || again.Changes[0].Before.Kind != "throw" || again.Changes[0].After.Kind != "missing" || again.Changes[0].Replay != r.Changes[0].Replay {
		t.Fatal(again)
	}
}
