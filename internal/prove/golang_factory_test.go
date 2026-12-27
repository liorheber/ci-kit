package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoConstructorShapes(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	root := t.TempDir()
	const src = `package sample
type Size int
type List struct { entries []Size; extra *[]Size }
func Arbitrary() *List { panic("not a factory") }
func NewOrder(items map[string]Size) *List { panic("unsupported parameter") }
func newSortedList(items []Size, extra *[]Size) *List { return &List{items,extra} }
func (x *List) First() Size { return x.entries[0]+(*x.extra)[0] }
type Label struct { text string }
func NewDefaultLabel() *Label { return &Label{"chosen"} }
func (l Label) Text() string { return l.text }
type Meter struct { value Size }
func NewWithStart(n Size) Meter {return Meter{n}}
func (m *Meter) Tick() {m.value++}
func (m *Meter) Reading() Size {return m.value}
type Distance int
func NewDistance(i int) *Distance { v := Distance(i); return &v }
func (d *Distance) Feet() int { return int(*d)*3 }
`
	if err := os.WriteFile(filepath.Join(root, "sample.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	for _, tc := range []struct {
		line            int
		key, args, want string
	}{
		{7, "newSortedList", "[[[1],[1]]]", `{"kind":"return","value":2}`},
		{10, "NewDefaultLabel", "[[]]", `{"kind":"return","value":"chosen"}`},
		{13, "NewWithStart", "[[1]]", `{"kind":"return","value":null,"after":{"observed":2}}`},
	} {
		ts, err := goTargets(ctx, root, "sample.go", []int{tc.line})
		if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 {
			t.Fatal(err, encode(ts))
		}
		gen := ts[0].Inputs[0]
		if gen.Kwargs["$new"] != tc.key || encode(gen.Args) != tc.args {
			t.Errorf("expected %s %s, got %s", tc.key, tc.args, encode(gen))
			continue
		}
		_, token, _ := strings.Cut(replay("base", "head", ts[0], gen), "--replay ")
		cases, err := loadCases(Options{Replay: token})
		if err != nil || len(cases) != 1 {
			t.Fatal(err)
		}
		out, err := goRun(ctx, root, ts[0], []Input{gen, cases[0].Input})
		if err != nil || encode(out[0]) != tc.want || encode(out[1]) != tc.want {
			t.Errorf("%s: %v %s", tc.key, err, encode(out))
		}
	}
	// Explicit calls have always allowed a pointer to a named scalar.
	manual := Input{Args: []any{[]any{4}}, Kwargs: map[string]any{"$new": "NewDistance"}}
	distance, err := goRun(ctx, root, Target{Path: "sample.go", Name: "Distance.Feet"}, []Input{manual})
	if err != nil || encode(distance[0].Value) != "12" {
		t.Fatal(err, encode(distance))
	}

	var bad []Input
	for _, tc := range []struct {
		name string
		arg  []any
	}{
		{"Arbitrary", []any{}}, {"NewOrder", []any{map[string]int{"a": 1}}},
		{"NewDefaultLabel", []any{}}, {"newSortedList", []any{[]int{1}, "bad"}},
		{"newSortedList", []any{[]int{1}, []any{true}}},
	} {
		bad = append(bad, Input{Args: []any{tc.arg}, Kwargs: map[string]any{"$new": tc.name}})
	}
	out, err := goRun(ctx, root, Target{Path: "sample.go", Name: "List.First"}, bad)
	if err != nil {
		t.Fatal(err)
	}
	for i, got := range out {
		if got.Kind != "unsupported" || got.Value != "go_receiver" {
			t.Errorf("%s: %s", encode(bad[i]), encode(got))
		}
	}
}

func TestGoConstructorPriority(t *testing.T) {
	root := t.TempDir()
	const source = `package sample
type Mode int
type Flag struct{ mode Mode }
func NewFlag(mode Mode) *Flag {return &Flag{mode}}
func New() *Flag {return &Flag{1}}
func (f *Flag) Enabled() bool {return f.mode != 0}
`
	if err := os.WriteFile(filepath.Join(root, "sample.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	ts, err := goTargets(context.Background(), root, "sample.go", []int{6})
	if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 || ts[0].Inputs[0].Kwargs["$new"] != "New" {
		t.Fatal(err, encode(ts))
	}
}

func TestGoConstructorWithRecordedEffect(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	const src = `package delivery
import "net/http"
type Store struct{ code *int }
func NewStore() *Store { n:=202;return &Store{&n} }
func (s *Store) ServeHTTP(w http.ResponseWriter,r *http.Request) { w.WriteHeader(*s.code) }
func (s *Store) Emit(send func(int)) {send(*s.code)}
func (s *Store) Clear() {*s.code=0}
func (s *Store) Read(r *http.Request) { *s.code=len(r.URL.Path) }
`
	if err := os.WriteFile(filepath.Join(root, "delivery.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, root, "delivery.go", []int{5, 6, 7, 8})
	if err != nil || len(targets) != 4 {
		t.Fatal(err, len(targets))
	}
	for i, tt := range targets {
		in := tt.Inputs[0]
		if i >= 2 {
			for _, x := range tt.Inputs {
				if x.Kwargs["$new"] != nil {
					t.Fatal("unobservable", tt.Name)
				}
			}
			continue
		}
		if !in.Typed || in.Kwargs["$new"] != "NewStore" {
			t.Fatal(tt.Name, encode(in))
		}
		_, tok, _ := strings.Cut(replay("base", "head", tt, in), "--replay ")
		cases, err := loadCases(Options{Replay: tok})
		if err != nil || len(cases) != 1 {
			t.Fatal(err)
		}
		out, err := goRun(ctx, root, tt, []Input{in, cases[0].Input})
		if err != nil || out[0].Kind != "return" || !strings.Contains(encode(out[0].After), "202") || encode(out[0]) != encode(out[1]) {
			t.Fatal(err, encode(out))
		}
	}
	manual := Input{Args: []any{[]any{}, map[string]any{"$request": "/"}}, Typed: true, Kwargs: map[string]any{"$new": "NewStore"}}
	out, err := goRun(ctx, root, targets[3], []Input{manual})
	if err != nil || out[0].Kind != "unsupported" || out[0].Value != "go_receiver" {
		t.Fatal(err, encode(out))
	}
}

func TestGoAlternateConstructorsReplay(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	const src = `package sample
type Rate struct { n *int }
type Options struct { Start int }
func NewRate(key string) *Rate { return nil }
func NewWithOptions(opts Options) *Rate { return &Rate{&opts.Start} }
type Reader interface { Read() int }
func NewReader() Reader { n:=3; return &Rate{&n} }
func (r *Rate) Read() int { return *r.n }
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, code := range []string{src, strings.Replace(src, "return *r.n", "return *r.n+1", 1)} {
		if err := os.WriteFile(filepath.Join(roots[i], "rate.go"), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, roots[0], "rate.go", []int{8})
	if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 || len(ts[0].Inputs) > 96 {
		t.Fatal(err, encode(ts))
	}
	target := ts[0]
	var calls []Input
	for _, name := range []string{"NewRate", "NewWithOptions", "NewReader"} {
		for _, in := range target.Inputs[:min(6, len(target.Inputs))] {
			if in.Kwargs["$new"] != name {
				continue
			}
			_, token, _ := strings.Cut(replay("base", "head", target, in), "--replay ")
			loaded, err := loadCases(Options{Replay: token})
			if err != nil || len(loaded) != 1 {
				t.Fatal(err)
			}
			calls = append(calls, loaded[0].Input)
			break
		}
	}
	if len(calls) != 3 || target.Inputs[0].Kwargs["$new"] != "NewRate" {
		t.Fatal("missing alternative or incorrect priority", encode(calls))
	}
	out, why := pair(ctx, roots, target, calls)
	if why != "" {
		t.Fatal(why)
	}
	for side := range roots {
		if out[side][0].Kind != "unsupported" || encode(out[side][1].Value) != encode(1+side) || encode(out[side][2].Value) != encode(3+side) {
			t.Fatal(encode(out))
		}
	}
}
