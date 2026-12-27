package prove

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestAICallProtocol(t *testing.T) {
	const fields = `"function":"f","args":[1]`
	for _, s := range []string{
		`{"path":"../f.py",` + fields + `}`,
		`{"path":"f.py",` + fields + `,"ARGS":[]}`,
		`{"path":"f.py",` + fields + `,"step":""}`,
		`{"path":"f.py",` + fields + `,"source":"recorded"}`,
		`{"path":"f.py",` + fields + `,"setup":[]}`,
		`{"path":"f.py",` + fields + `,"typed":true}`,
		`{"path":"f.py",` + fields + `,"then":[]}`,
		`{"path":"f.js",` + fields + `,"kwargs":{}}`,
		`{"path":"f.py",` + fields + `,"kwargs":{"k":0,"k":1}}`,
		`{"path":"f.py",` + fields + `}{}`,
		`{"path":"f.py",` + fields + `,"args":[]}`,
		`{"path":"f.py",` + fields + `,"kwargs":{"too":"` + strings.Repeat("a", 4096) + `"}}`,
		`{"path":"f.py","function":"f","args":` + strings.Repeat("[", 15) + strings.Repeat("]", 15) + `}`,
	} {
		if _, ok := aiCall(s); ok {
			t.Errorf("accepted %q", s)
		}
	}
	c, ok := aiCall(`{"path":"f.py","function":"f","args":[{"z":12345678901234567890,"a":1}],"kwargs":{"x":2}}`)
	if !ok || c.Source != "ai" || !strings.Contains(encode(c), `{"z":12345678901234567890,"a":1}`) {
		t.Fatal(c)
	}
}

func TestAIFeedbackAndReplay(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=Example", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
	git("init", "-q")
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range []string{"<=", "<"} {
		write("cost.py", `def price(item):
    if isinstance(item, dict) and item.get("kind") == "express":
        grams = item.get("grams")
        return type(grams) is int and 0 < grams `+op+` 1750
    return False
def hidden(): return False
`)
		git("add", "cost.py")
		git("commit", "-qm", "fixture")
	}
	write("calls", `{"path":"cost.py","function":"price","args":["recording-private"]}
{"path":"cost.py","function":"hidden","args":[]}`)
	write("notes", "pr-private")
	write("cost.py", "workspace-private")
	const first = `{"path":"cost.py","function":"price","args":[{"kind":"express","grams":1234}]}`
	const second = `{"path":"cost.py","function":"price","args":[{"kind":"express","grams":1750}]}`
	rounds := 0
	o := Options{Cwd: dir, Base: "HEAD^", Head: "HEAD", Trust: true, AI: true, AIRounds: 3, Timeout: 30 * time.Second, MaxInputs: 2048, Inputs: "calls", Description: "notes", Choose: func(ctx context.Context, req []byte) ([]string, error) {
		rounds++
		var q aiRequest
		if json.Unmarshal(req, &q) != nil || strings.Contains(string(req), "-private") || len(q.Targets) != 1 || q.Targets[0].Function != "price" || q.Round != rounds || len(q.Excerpts) != 1 {
			t.Fatalf("bad request %s", req)
		}
		if rounds == 1 {
			return []string{first, first, `{"path":"cost.py","function":"hidden","args":[]}`}, nil
		}
		if !reflect.DeepEqual(q.Feedback, []callFeedback{{Status: "same", Base: []int{4}, Head: []int{4}}}) || len(q.Previous) != 1 || len(q.Observed) != 1 || !reflect.DeepEqual(q.Observed[0].Head, []int{4}) {
			t.Fatalf("missing feedback %s", req)
		}
		return []string{first, second}, nil
	}}
	r, err := Run(o)
	if err != nil || r.Status != "changed" || len(r.Changes) != 1 || r.Sources["ai"] != 2 || r.AI.Eligible != 1 || r.AI.Exercised != 1 || rounds != 2 || r.AI.Rounds[0].Rejected != 1 || r.AI.Rounds[1].Duplicates != 1 || r.AI.Rounds[1].Changes != 1 {
		t.Fatalf("report %s %v", encode(r), err)
	}
	c := r.Changes[0]
	if c.Input.Source != "ai" || c.Before.Value != true || c.After.Value != false || strings.Contains(c.Replay, "--ai") {
		t.Fatal(c)
	}
	o.AI = false
	o.Inputs = ""
	_, o.Replay, _ = strings.Cut(c.Replay, " --replay ")
	replay, err := Run(o)
	if err != nil || len(replay.Changes) != 1 || replay.Changes[0].Replay != c.Replay || replay.AI != nil || rounds != 2 {
		t.Fatal(err, replay)
	}
	o.Replay = ""
	o.AI = true
	o.Choose = func(context.Context, []byte) ([]string, error) { return nil, errors.New("sensitive response body") }
	failure, err := Run(o)
	if err != nil || failure.OK || failure.Status != "partial" || failure.AI.Status != "provider_failed" || strings.Contains(encode(failure), "sensitive response") {
		t.Fatal(failure, err)
	}
}

func TestAIRejectComputedExports(t *testing.T) {
	p := prepareAI([]aiExcerpt{{Path: "x.js", Head: []string{"1*: export function round(x) {return x}"}}})
	for i, name := range []string{"dynamicName", "round.dynamicName", "round", "default", "round().eval", "round"} {
		p.register(Target{Path: "x.js", Name: name}, i)
	}
	if !reflect.DeepEqual(p.targets, []int{2, 3, 5}) {
		t.Fatal(p.targets)
	}
}

func TestAISelectionLimits(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p := prepareAI([]aiExcerpt{{Path: "calc.go", Head: []string{"func Count(x int) int"}}})
	p.register(Target{Path: "calc.go", Name: "Count"}, 0)
	r := Report{Coverage: []Coverage{{Path: "calc.go", Function: "Count", Inputs: 1}}}
	choose := func(ctx context.Context, data []byte) ([]string, error) {
		if d, ok := ctx.Deadline(); !ok || time.Until(d) > 2500*time.Millisecond {
			t.Fatal("unbounded provider")
		}
		return nil, nil
	}
	run := comparison{Report: &r, ctx: ctx, options: Options{Choose: choose, AIRounds: 3, MaxInputs: 2}}
	run.assist(p)
	if r.AI.Status != "no_new_comparisons" || len(r.AI.Rounds) != 1 || !r.incomplete() {
		t.Fatal(r)
	}
	run.options.MaxInputs = 1
	run.assist(p)
	if r.AI.Status != "no_eligible_targets" || len(r.AI.Rounds) != 0 {
		t.Fatal(r)
	}
	stats := AIRound{}
	calls := make([]string, 20)
	for i := range calls {
		calls[i] = `{"path":"calc.go","function":"Count","args":[1]}`
	}
	run.tryCalls(p, map[string]int{"calc.go\x00Count": 0}, calls, &stats)
	if stats.Limited != 20 || stats.Accepted != 0 {
		t.Fatal(stats)
	}
}

func TestAIClaudeCLI(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("requires /bin/sh")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "claude")
	stub := func(s string) {
		if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+s), 0700); err != nil {
			t.Fatal(err)
		}
	}
	stub(`test -z "$PROVE_PRIVATE" || exit 2
test "$1" = "-p" && test "$2" = "--tools" && test -z "$3" || exit 2
test -z "$AI_GATEWAY_API_KEY" || exit 2
test "$(/bin/cat)" = '{"round":1}' || exit 2
case "$PWD" in */ci-kit-inputs-*) ;; *) exit 2 ;; esac
printf '{"calls":["example"]}'`)
	t.Setenv("PROVE_PRIVATE", "not-for-model")
	t.Setenv("AI_GATEWAY_API_KEY", "private-test-value")
	t.Setenv("PATH", dir)
	chooser, err := NewChooser("claude-cli", "")
	if err != nil {
		t.Fatal(err)
	}
	calls, err := chooser(context.Background(), []byte(`{"round":1}`))
	if err != nil || !reflect.DeepEqual(calls, []string{"example"}) {
		t.Fatal(err, calls)
	}
	stub("echo private-data; exit 1")
	if _, err := chooser(context.Background(), nil); err == nil || strings.Contains(err.Error(), "private-data") {
		t.Fatal(err)
	}
	stub("/bin/sleep 10")
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := chooser(ctx, nil); err == nil || time.Since(start) > 3*time.Second {
		t.Fatal("failed to cancel")
	}
}

func TestFXClaudeStructuredActions(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("requires /bin/sh")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	planner, err := newInputModel("claude-cli", "default", nil, fxInstructions, fxSchema)
	if err != nil {
		t.Fatal(err)
	}
	const valid = `{"strategy":"inspect","inspect":true,"calls":[]}`
	for i, envelope := range []string{
		`{"result":"private-data","is_error":false,"structured_output":` + valid + `}`,
		`{"is_error":true,"structured_output":` + valid + `}`,
		`{"is_error":false,"result":"private-data"}`,
		`{"is_error":false,"structured_output":null}`,
		`{"is_error":false,"structured_output":{},"structured_output":` + valid + `}`,
		valid,
	} {
		script := `#!/bin/sh
test "$2" = "--tools" && test -z "$3" || exit 1
while test "$#" -gt 0; do
  if test "$1" = "--json-schema"; then
    test "$2" = '` + encode(fxSchema) + `' || exit 2
    printf '%s' '` + envelope + `'
    exit 0
  fi
  shift
done
exit 3
`
		if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		got, err := planner(context.Background(), []byte("{}"))
		if i == 0 {
			if err != nil || string(got) != valid {
				t.Fatalf("expected only structured_output %s %v", got, err)
			}
		} else if err == nil || len(got) > 0 || strings.Contains(err.Error(), "private-data") {
			t.Fatal("accepted unstructured or ambiguous CLI response")
		}
	}
}
