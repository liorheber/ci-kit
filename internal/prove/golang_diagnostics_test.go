package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoDiagnostics(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const source = `package sample
type Sink interface { Errorf(string, ...interface{}) }
type TestSink interface { Sink; Helper() }
type Reporter = TestSink
func Check(s Reporter, label string, args ...any) bool {
	s.Helper()
	s.Errorf("status: %s", label)
	s.Errorf("items: %d", len(args))
	return false
}
func Fatal(s interface { Sink; FailNow() }) {}
func Wrong(s interface { Errorf(string) }) {}
func Overflow(s Sink) { for i := 0; i < 33; i++ { s.Errorf("%d", i) } }
func Long(s Sink) { s.Errorf("%20000s", "a") }
func Binary(s Sink) { s.Errorf("\xff") }
func Echo(v any) any { return v }
func Silent(s Sink) bool {return s != nil}
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, prefix := range []string{"status", "state"} {
		if err := os.WriteFile(filepath.Join(roots[i], "check.go"), []byte(strings.Replace(source, "status", prefix, 1)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "check.go", []int{7})
	if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 {
		t.Fatalf("discovery: %s %v", encode(ts), err)
	}
	target := ts[0]
	gen := target.Inputs[0]
	if !gen.Typed || encode(gen.Args) != `[{"$diagnostics":true},"a",{}]` {
		t.Fatalf("first generated call: %s", encode(gen))
	}
	target.Inputs = []Input{gen}
	report := Report{Sources: map[string]int{}}
	run := comparison{Report: &report, ctx: ctx, roots: roots}
	run.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if len(report.Changes) != 1 {
		t.Fatal(encode(report))
	}
	c := report.Changes[0]
	if c.Before.Value != false || c.After.Value != false ||
		encode(c.Before.After) != `{"args":[{"diagnostics":["status: a","items: 1"]},"a",{}]}` ||
		encode(c.After.After) != `{"args":[{"diagnostics":["state: a","items: 1"]},"a",{}]}` {
		t.Fatal(encode(c))
	}
	_, token, _ := strings.Cut(c.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: token})
	if err != nil || len(cases) != 1 || !cases[0].Typed {
		t.Fatal(err, encode(cases))
	}
	out, reason := pair(ctx, roots, target, []Input{cases[0].Input})
	if reason != "" || encode(out[0][0]) != encode(c.Before) || encode(out[1][0]) != encode(c.After) {
		t.Fatal(reason, encode(out))
	}

	first := gen.Args[0]
	untyped := gen
	untyped.Typed = false
	inputs := []Input{untyped}
	for _, arg := range []any{map[string]any{"$diagnostics": false}, map[string]any{"$diagnostics": true, "extra": 1}} {
		inputs = append(inputs, Input{Typed: true, Step: "Silent", Args: []any{arg}})
	}
	for _, step := range []string{"Fatal", "Wrong", "Overflow", "Long", "Binary", "Echo", "Silent"} {
		inputs = append(inputs, Input{Typed: true, Step: step, Args: []any{first}})
	}
	results, err := goRun(ctx, roots[0], target, inputs)
	if err != nil {
		t.Fatal(err)
	}
	for i, got := range results[:8] {
		expected := "go_argument"
		if i >= 5 {
			expected = "go_snapshot"
		}
		if got.Kind != "unsupported" || got.Value != expected {
			t.Errorf("input %s produced %s", encode(inputs[i]), encode(got))
		}
	}
	if encode(results[8].Value) != `{"$diagnostics":true}` || encode(results[9]) != `{"kind":"return","value":true}` {
		t.Fatal(encode(results[8:]))
	}
}
