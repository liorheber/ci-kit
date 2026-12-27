package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoConstructorOptions(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package sample
type Number int
type Limit struct { Max Number ` + "`json:\"max,omitempty\"`" + ` }
type Options struct { Limit Limit ` + "`json:\"limit\"`" + `; Enabled bool }
type Meter struct { opts *Options }
func NewMeter(opt *Options) *Meter { return &Meter{opt} }
func NewCopy(opt Options) *Meter { return &Meter{&opt} }
func (m *Meter) Reading() Number { return m.opts.Limit.Max }
func (m *Meter) Increase() { m.opts.Limit.Max++ }
type Source interface { Read() Number }
type reader struct { settings Options }
func NewReader(opt Options) Source { return &reader{opt} }
func (r *reader) Read() Number { return r.settings.Limit.Max }
type hidden struct { value int }
func NewHidden(opt *Options) *hidden { return &hidden{int(opt.Limit.Max)} }
func (h *hidden) Step() { h.value++ }
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, code := range []string{src, strings.Replace(src, "max,omitempty", "ceiling,omitempty", 1)} {
		if err := os.WriteFile(filepath.Join(roots[i], "sample.go"), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// A stale or inconsistent sibling test must not turn another
	// package's literal or a non-pointer into an example for this API.
	const unresolved = `package sample
func examples() {
	NewMeter(&other.Options{Limit:Limit{Max:700}}).Reading()
	NewMeter(Options{Limit:Limit{Max:701}}).Reading()
}
`
	if err := os.WriteFile(filepath.Join(roots[0], "unresolved_test.go"), []byte(unresolved), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, roots[0], "sample.go", []int{8, 9, 13, 16})
	if err != nil || len(targets) != 4 {
		t.Fatal(err, len(targets))
	}
	for i, target := range targets {
		in := target.Inputs[0]
		if in.Kwargs["$new"] != []string{"NewMeter", "NewMeter", "NewReader", "NewHidden"}[i] ||
			encode(in.Args) != `[[{"Enabled":true,"limit":{"max":1}}]]` {
			t.Fatalf("%s: bad generated options %s", target.Name, encode(in))
		}
		out, err := goRun(ctx, roots[0], target, []Input{in})
		if err != nil {
			t.Fatal(err)
		}
		switch i {
		case 0, 2:
			if encode(out[0]) != `{"kind":"return","value":1}` {
				t.Fatal(encode(out))
			}
		case 1:
			if out[0].Kind != "return" || !strings.Contains(encode(out[0].After), `"constructor_args"`) ||
				!strings.Contains(encode(out[0].After), `"value":2`) {
				t.Fatal(encode(out))
			}
		case 3:
			if out[0].Kind != "unsupported" || out[0].Value != "go_snapshot" {
				t.Fatal(encode(out))
			}
		}
	}

	// Validate both sides, even for replayed fixtures from an older version.
	// Never convert a stale field into an implicit zero.
	var calls []Input
	for _, key := range []string{"max", "ceiling", "Max"} {
		calls = append(calls, Input{Kwargs: map[string]any{"$new": "NewCopy"}, Args: []any{[]any{map[string]any{"Limit": map[string]any{key: 7}}}}})
	}
	out, why := pair(ctx, roots, targets[0], calls)
	if why != "" {
		t.Fatal(why)
	}
	for side := range roots {
		for j, x := range out[side] {
			if j == 2 || j == side {
				if x.Kind != "return" || encode(x.Value) != "7" {
					t.Fatal(side, j, encode(x))
				}
			} else if x.Kind != "unsupported" || x.Value != "go_receiver" {
				t.Fatal(side, j, encode(x))
			}
		}
	}
}

func TestGoRejectUnsupportedConstructorOptions(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package sample
import "image"
type Meter struct{ value int }
func (m *Meter) Reading() int { return m.value }
type Limit struct{ Max int }
type Options struct{ Limit Limit ` + "`json:\"limit\"`" + ` }
func NewMeter(opt Options) *Meter { return &Meter{opt.Limit.Max} }
type Cycle struct{ Next *Cycle }
func NewCycle(opt Cycle) *Meter {return &Meter{}}
type Hidden struct{ private int; Max int }
func NewHidden(opt Hidden) *Meter {return &Meter{}}
type Secret struct{ Max int ` + "`json:\"-\"`" + ` }
func NewSecret(opt *Secret) *Meter {return &Meter{}}
type Codec struct{ Max int }
func (*Codec) UnmarshalJSON([]byte) error {return nil}
func NewCodec(opt Codec) *Meter {return &Meter{}}
type Promoted struct{ Limit }
func NewPromoted(opt Promoted) *Meter {return &Meter{}}
type Invalid struct{ Limit Limit; Max int ` + "`json:\"Limit\"`" + ` }
func NewInvalid(opt Invalid) *Meter {return &Meter{}}
type Wide struct{ A,B,C,D,E,F,G,H,I,J,K,L,M int }
func NewWide(opt Wide) *Meter {return &Meter{}}
type Triple struct{ Entry Options }
type Deep struct{ Entry Triple }
func NewDeep(opt Deep) *Meter {return &Meter{}}
func NewImported(opt image.Point) *Meter {return &Meter{}}
func NewList(opt []Options) *Meter {return &Meter{}}
`
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "sample.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	p, err := readGoPackage(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	var calls []Input
	add := func(factory string, x any) {
		calls = append(calls, Input{Kwargs: map[string]any{"$new": factory}, Args: []any{[]any{x}}})
	}
	for _, name := range []string{"NewCycle", "NewHidden", "NewSecret", "NewCodec", "NewPromoted", "NewInvalid", "NewWide", "NewDeep", "NewImported", "NewList"} {
		if p.constructorParams(p.funcs[name].fn, "Meter", true) != nil {
			t.Fatalf("generated unsupported %s", name)
		}
		add(name, map[string]any{})
	}
	for _, x := range []any{nil, 2, map[string]any{"nope": 1}, map[string]any{"limit": nil}, map[string]any{"limit": map[string]any{"Max": "3"}},
		map[string]any{"limit": map[string]any{"Max": nil}}, map[string]any{"limit": map[string]any{"unknown": 2}},
		map[string]any{"Limit": map[string]any{}, "limit": map[string]any{}}} {
		add("NewMeter", x)
	}
	out, err := goRun(ctx, root, Target{Path: "sample.go", Name: "Meter.Reading"}, calls)
	if err != nil {
		t.Fatal(err)
	}
	for i, x := range out {
		if x.Kind != "unsupported" || x.Value != "go_receiver" {
			t.Fatalf("accepted %s: %s", encode(calls[i]), encode(x))
		}
	}
}
