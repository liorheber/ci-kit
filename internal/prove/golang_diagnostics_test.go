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

func TestGoDiagnosticReceiver(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	const api = `package alerts
type Reporter interface { Errorf(string, ...interface{}) }
type Sink = Reporter
type testSink interface{ Reporter; Helper() }
type runner interface{ Reporter; FailNow() }
`
	const src = `package alerts
type notifier struct { log Sink; secret string }
func (n *notifier) Warn(label string, args ...any) bool { n.secret="hidden"; n.log.Errorf("low %s: %d",label,len(args));return false }
type wrapped struct {testSink}
func (w wrapped) Info() { w.Helper();w.Errorf("done") }
type custom struct { log runner }
func (c *custom) Try() { c.log.FailNow() }
type generic[T any] struct { log Sink; data T }
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, text := range []string{src, strings.Replace(src, "low %s:", "high %s:", 1)} {
		for name, source := range map[string]string{"api.go": api, "warn.go": text} {
			if err := os.WriteFile(filepath.Join(roots[i], name), []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "warn.go", []int{3, 5, 7})
	if err != nil || len(ts) != 3 {
		t.Fatal(err, len(ts))
	}
	target := ts[0]
	first := target.Inputs[0]
	if !first.Typed || encode(first.Kwargs) != `{"$streams":{"log":"Sink"}}` || encode(first.Args) != `["a",{}]` {
		t.Fatal(encode(first))
	}
	target.Inputs = []Input{first}
	report := Report{Sources: map[string]int{}}
	cmp := comparison{Report: &report, ctx: ctx, roots: roots}
	cmp.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if report.Compared != 1 || len(report.Changes) != 1 {
		t.Fatal(encode(report))
	}
	change := report.Changes[0]
	want := `{"args":[{"streams":{"log":{"diagnostics":["low a: 1"]}}},"a",{}]}`
	if encode(change.Before.After) != want || encode(change.After.After) != strings.Replace(want, "low", "high", 1) {
		t.Fatal(encode(change))
	}
	_, token, _ := strings.Cut(change.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: token})
	if err != nil || len(cases) != 1 {
		t.Fatal(err)
	}
	out, reason := pair(ctx, roots, target, []Input{cases[0].Input})
	if reason != "" || encode(change.Before) != encode(out[0][0]) || encode(change.After) != encode(out[1][0]) {
		t.Fatal(reason, encode(out))
	}
	embedded := ts[1].Inputs[0]
	embedded.Step = ts[1].Name
	lifecycle := ts[2].Inputs[0]
	lifecycle.Step = ts[2].Name
	wrong := first
	wrong.Kwargs = map[string]any{"$streams": map[string]string{"log": "Reporter"}}
	results, err := goRun(ctx, roots[0], target, []Input{embedded, lifecycle, wrong})
	if err != nil || !strings.Contains(encode(results[0].After), `"diagnostics":["done"]`) {
		t.Fatal(err, encode(results))
	}
	for _, got := range results[1:] {
		if got.Kind != "unsupported" || got.Value != "go_receiver" {
			t.Fatal(encode(got))
		}
	}
}
