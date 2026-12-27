package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoInterfaceConstructionAndConcreteArguments(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	const src = `package feature
type Reader interface{ Read(x any) int }
type source struct{ scale int }
func NewReader(scale int) Reader { return &source{scale:scale} }
func (s *source) Read(x any) int {
 switch y:=x.(type) {
 case *int64: *y += int64(s.scale);return int(*y)
 case []byte: return len(y)
 }
 if value,ok:=x.(uint16);ok{return int(value)+s.scale}
 return 0
}
func(s *source) Hidden() int{return 1}
type other struct{}
func (s *other) Read(any)int{return 42}
func NewDifferent() Reader{return &other{}}
func NewNil() Reader{return (*source)(nil)}
func NewEmpty() Reader{return nil}
func NewOpaque() any{return &source{}}
func Shadow(x any) int{if x:=any("a");x!=nil{_,_=x.(int)};return 0}
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, source := range []string{src, strings.ReplaceAll(src, "scale:scale", "scale:scale+1")} {
		if err := os.WriteFile(filepath.Join(roots[i], "reader.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, roots[0], "reader.go", []int{6, 13, 20})
	if err != nil {
		t.Fatal(err)
	}
	var target Target
	for _, tt := range targets {
		switch tt.Name {
		case "source.Read":
			target = tt
		case "Shadow", "source.Hidden":
			if strings.Contains(encode(tt.Inputs), "$as") || strings.Contains(encode(tt.Inputs), "$new") {
				t.Fatal(encode(tt))
			}
		}
	}
	var call Input
	for _, in := range target.Inputs {
		if in.Kwargs["$new"] == "NewReader" && encode(in.Args) == `[[1],{"$as":"*int64","value":1}]` && in.Typed {
			call = in
		}
	}
	if !call.Typed || !strings.Contains(encode(target.Inputs), `"$as":"[]byte"`) || !strings.Contains(encode(target.Inputs), `"$as":"uint16"`) {
		t.Fatalf("missing typed call %s", encode(target))
	}
	target.Inputs = []Input{call}
	report := Report{Sources: map[string]int{}}
	cmp := comparison{Report: &report, ctx: ctx, roots: roots}
	cmp.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if len(report.Changes) != 1 {
		t.Fatal(encode(report))
	}
	c := report.Changes[0]
	if encode(c.Before.Value) != "2" || encode(c.After.Value) != "3" || !strings.Contains(encode(c.After.After), `"$reflect":"*int64"`) {
		t.Fatal(encode(c))
	}
	_, tok, _ := strings.Cut(c.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: tok})
	if err != nil || len(cases) != 1 || !cases[0].Typed {
		t.Fatal(err)
	}
	replayed, reason := pair(ctx, roots, target, []Input{cases[0].Input})
	if reason != "" || encode(replayed[0][0]) != encode(c.Before) || encode(replayed[1][0]) != encode(c.After) {
		t.Fatal(reason, encode(replayed))
	}
	var invalid []Input
	for _, key := range []string{"NewNil", "NewEmpty", "NewDifferent", "NewOpaque"} {
		invalid = append(invalid, Input{Args: []any{[]any{}, nil}, Kwargs: map[string]any{"$new": key}})
	}
	for _, spec := range []any{
		map[string]any{"$as": "**int", "value": 1},
		map[string]any{"$as": "int", "value": nil},
		map[string]any{"$as": "int", "value": 1, "extra": true},
		map[string]any{"$as": "uint16", "value": -1},
	} {
		invalid = append(invalid, Input{Args: []any{[]any{1}, spec}, Typed: true, Kwargs: call.Kwargs})
	}
	out, err := goRun(ctx, roots[0], target, invalid)
	if err != nil || len(out) != len(invalid) {
		t.Fatal(err)
	}
	for _, got := range out {
		if got.Kind != "unsupported" {
			t.Fatal(encode(got))
		}
	}
}
