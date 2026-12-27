package prove

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoDeepPublicCallers(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const core = `package meter
type counter struct { offset *int }
func (s *counter) total(n int) int {return *s.offset+n}
func (s *counter) read(n int) int {return s.total(n)}
func (s *counter) sum(n int) int {if n==0{return s.start(2)};return s.read(n)}
func (s *counter) start(n int) int {return s.sum(n)}
`
	const api = `package meter
func Measure(n int) int {delta:=6; c:=&counter{offset:&delta}; return c.start(n)}
func Inspect(n int) int {var c counter; c.offset=&n; return c.start(n)}
type other struct{}
func (other) start(n int) int {return n}
func WrongReceiver(n int) int { c:=other{}; return c.start(n) }
func WrongType(n int) int { type counter = other; c:=counter{}; return c.start(n) }
func MethodValue(n int) int { c:=counter{}; _=c.start; return n }
func InterfaceArg(c interface{ start(int) int }) int {return c.start(3)}
func Closure(n int) int { c:=counter{}; f:=func()int{return c.start(2)}; _=f;return n }
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, src := range []string{core, strings.Replace(core, "*s.offset+n", "*s.offset-n", 1)} {
		for name, text := range map[string]string{"core.go": src, "api.go": api} {
			if err := os.WriteFile(filepath.Join(roots[i], name), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "core.go", []int{3})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tt := range ts {
		names = append(names, tt.Name)
	}
	if got := strings.Join(names, ","); got != "counter.total,counter.read,counter.sum,counter.start,Measure,Inspect" {
		t.Fatal(got)
	}
	target := ts[4]
	target.Inputs = target.Inputs[:1]
	report := Report{Sources: map[string]int{}}
	cmp := comparison{Report: &report, ctx: ctx, roots: roots}
	cmp.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if report.Compared != 1 || len(report.Changes) != 1 || report.Changes[0].Function != "Measure" {
		t.Fatal(encode(report))
	}
	c := report.Changes[0]
	if encode(c.Before.Value) != "7" || encode(c.After.Value) != "5" {
		t.Fatal(encode(c))
	}
	_, token, _ := strings.Cut(c.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: token})
	if err != nil || len(cases) != 1 {
		t.Fatal(err, encode(cases))
	}
	out, reason := pair(ctx, roots, target, []Input{cases[0].Input})
	if reason != "" || encode(out[0][0]) != encode(c.Before) || encode(out[1][0]) != encode(c.After) {
		t.Fatal(reason, encode(out))
	}
}

func TestGoDeepCallerLimits(t *testing.T) {
	for _, test := range []struct {
		name, fields, more   string
		depth, entries, want int
	}{
		{"empty receiver", "", "", 8, 8, 4},
		{"private state", "mode bool", "", 7, 1, 1},
		{"bound depth", "mode bool", "", 9, 1, 0},
		{"public state", "Mode bool", "", 6, 1, 0},
		{"factory", "mode bool", "func NewWorker() *worker {return &worker{}}", 6, 1, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			var src strings.Builder
			fmt.Fprintf(&src, "package chain\ntype worker struct{%s}\nfunc (w worker) f0() int {return 1}\n", test.fields)
			for i := 1; i < test.depth; i++ {
				fmt.Fprintf(&src, "func (w worker) f%d() int{return w.f%d()}\n", i, i-1)
			}
			for i := 0; i < test.entries; i++ {
				fmt.Fprintf(&src, "func Public%d() int{v:=worker{};return v.f%d()}\n", i, test.depth-1)
			}
			src.WriteString(test.more)
			if err := os.WriteFile(filepath.Join(root, "chain.go"), []byte(src.String()), 0600); err != nil {
				t.Fatal(err)
			}
			ts, err := goTargets(context.Background(), root, "chain.go", []int{3})
			if err != nil {
				t.Fatal(err)
			}
			if len(ts) != 4+test.want {
				t.Fatalf("got %d, expected %d", len(ts), 4+test.want)
			}
			for i, tt := range ts[4:] {
				if tt.Name != fmt.Sprintf("Public%d", i) {
					t.Fatal(tt.Name)
				}
			}
		})
	}
}

func TestGoDeepCallerKeepsOrdinaryBudget(t *testing.T) {
	root := t.TempDir()
	var src strings.Builder
	src.WriteString(`package cap
func edited() int{return 1}
type engine struct{total int}
func (e *engine) inner() int{return edited()+e.total}
func (e *engine) middle() int{return e.inner()}
func (e *engine) outer() int{return e.middle()}
func First() int{q:=engine{};return q.outer()}
func Second() int{q:=engine{};return q.outer()}
`)
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&src, "func Test%d() int{return edited()}\n", i)
	}
	if err := os.WriteFile(filepath.Join(root, "worker.go"), []byte(src.String()), 0600); err != nil {
		t.Fatal(err)
	}
	ts, err := goTargets(context.Background(), root, "worker.go", []int{2})
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != 25 || ts[24].Name != "First" {
		t.Fatalf("expected one spare indirect target, got %d ending at %s", len(ts), ts[len(ts)-1].Name)
	}
	for i := 0; i < 20; i++ {
		if ts[i+2].Name != fmt.Sprintf("Test%d", i) {
			t.Fatal("displaced ordinary target", ts[i+2].Name)
		}
	}
}
