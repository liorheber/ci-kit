package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func goFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.org/probe\n\ngo 1.22\n",
		"main.go": `package main
import "errors"
type Meter struct { Value int }
func (m *Meter) add(n int) (int,error) {
	if n == 42 { return m.Value, errors.New("bad input") }
	if n < -2 { panic("negative") }
	m.Value += n
	return m.Value,nil
}
func both(x, y string) bool { return x == "EDGE" && y == "EDGE" }
func sum(xs ...int) int { var n int; for _, x := range xs { n += x }; return n }
func generic[T any](t T) T { return t }
func init() { println("init") }
func main() {}
`,
		"samples_test.go": `package main
func example() {
    both("One", "Two")
    both("One", "Two")
    both("bad", other())
    sum(-3, 7)
}`,
		"main_test.go": "package main\nfunc init(){ panic(\"repository test ran\") }\n",
		"excluded.go":  "//go:build ignore\n\npackage main\nfunc init(){ panic(\"excluded file ran\") }\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestGoTargets(t *testing.T) {
	root := goFixture(t)
	targets, err := goTargets(context.Background(), root, "main.go", []int{5, 6, 10, 12, 13, 14})
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 || targets[0].Name != "Meter.add" || targets[1].Name != "both" {
		t.Fatalf("targets: %+v", targets)
	}
	example := targets[1].Inputs[0]
	if example.Source != "test" || encode(example.Args) != `["One","Two"]` {
		t.Errorf("expected literal call from sibling test: %+v", example)
	}
	for i, want := range []string{`[{"Value":1},42]`, `["EDGE","EDGE"]`} {
		found := false
		for _, input := range targets[i].Inputs {
			if encode(input.Args) == want {
				found = true
			}
		}
		if !found || len(targets[i].Inputs) > 96 {
			t.Errorf("missing %s or too many inputs: %+v", want, targets[i])
		}
	}
}

func TestGoProbe(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	root := goFixture(t)
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	target := Target{Path: "main.go", Name: "Meter.add"}
	receiver := map[string]int{"Value": 2}
	inputs := []Input{
		{Args: []any{receiver, 3}},
		{Args: []any{receiver, 42}},
		{Args: []any{receiver, -5}},
		{Args: []any{receiver, "bad"}},
		{Args: []any{receiver, nil}},
		{Args: []any{receiver}},
	}
	got, err := goRun(ctx, root, target, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if encode(got[0].Value) != "5" || encode(got[0].After) != `{"args":[{"Value":5},3]}` || got[1].Kind != "throw" || got[2].Kind != "throw" || got[3].Kind != "unsupported" || got[4].Kind != "unsupported" || got[5].Kind != "unsupported" {
		t.Fatal(encode(got))
	}
	replayed, err := goRun(ctx, root, target, inputs[:1])
	if err != nil || encode(replayed) != encode(got[:1]) {
		t.Fatalf("replay %v: %s", err, encode(replayed))
	}
	target.Name = "sum"
	got, err = goRun(ctx, root, target, []Input{{Args: []any{}}, {Args: []any{1, 2, 3}}})
	if err != nil || encode(got[0].Value) != "0" || encode(got[1].Value) != "6" {
		t.Fatalf("variadic %v: %s", err, encode(got))
	}
	if n := len(ctx.Value(goCacheKey{}).(*goCache).binaries); n != 1 {
		t.Fatalf("expected one compiled probe for both functions, got %d", n)
	}
	if probes, _ := filepath.Glob(filepath.Join(root, "zz_cikit_*")); len(probes) != 0 {
		t.Fatal("probe source left behind", probes)
	}
}

func TestGoBoundaryChange(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	roots := [2]string{t.TempDir(), t.TempDir()}
	for side, op := range []string{">=", ">"} {
		text := "package limits\nfunc eligible(n int) bool { return n " + op + " 42 }\n"
		if err := os.WriteFile(filepath.Join(roots[side], "limits.go"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	targets, err := goTargets(ctx, roots[0], "limits.go", []int{2})
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets %v: %+v", err, targets)
	}
	report := Report{Sources: map[string]int{}}
	run := comparison{Report: &report, ctx: ctx, roots: roots}
	run.batch(targets[0], &Coverage{Path: targets[0].Path, Function: targets[0].Name})
	if len(report.Changes) != 1 || encode(report.Changes[0].Input.Args) != "[42]" ||
		report.Changes[0].Before.Value != true || report.Changes[0].After.Value != false {
		t.Fatal(encode(report))
	}
}
