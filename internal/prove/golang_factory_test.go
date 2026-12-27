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
