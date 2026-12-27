package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoWritableOutput(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	const src = `package decoder
import ("encoding/json";"errors")
type data []byte
type dest = interface{}
func Load(src data, value dest) error {
 if x,ok:=value.(*interface{});ok && string(src)=="0" {
  *x=int(0)
  return nil
 }
 return json.Unmarshal(src,value)
}
func Parse(result any, text string) error { return json.Unmarshal([]byte(text),result) }
func Echo(x interface{}) string { if _,ok:=x.(map[string]interface{});ok{return "map"};return "other" }
func Bad(x interface{}) error {if v,ok:=x.(*interface{});ok{*v=v;return nil};return errors.New("bad") }
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for side, root := range roots {
		source := src
		if side == 1 {
			source = strings.Replace(src, "*x=int(0)", "*x=float64(0)", 1)
		}
		if err := os.WriteFile(filepath.Join(root, "decode.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, roots[0], "decode.go", []int{5, 12, 13})
	if err != nil || len(targets) != 3 {
		t.Fatal(err, len(targets))
	}
	for i, target := range targets {
		count := 0
		for _, in := range target.Inputs {
			if in.Typed {
				count++
			}
		}
		if (i == 2 && count != 0) || (i < 2 && (count < 12 || count > 16)) {
			t.Fatalf("typed calls for %s: %d", target.Name, count)
		}
	}
	target := targets[0]
	target.Inputs = target.Inputs[:13]
	report := Report{Sources: map[string]int{}}
	cmp := comparison{Report: &report, ctx: ctx, roots: roots}
	cmp.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if report.Compared != 8 || len(report.Changes) != 1 {
		t.Fatal(encode(report))
	}
	c := report.Changes[0]
	if !strings.Contains(encode(c.Before.After), `"$reflect":"int"`) || !strings.Contains(encode(c.After.After), `"$reflect":"float64"`) {
		t.Fatal(encode(c))
	}
	_, tok, _ := strings.Cut(c.Replay, "--replay ")
	cases, err := loadCases(Options{Replay: tok})
	if err != nil || len(cases) != 1 || !cases[0].Typed {
		t.Fatal(err, encode(cases))
	}
	r, reason := pair(ctx, roots, target, []Input{cases[0].Input})
	if reason != "" || encode(r[0][0]) != encode(c.Before) || encode(r[1][0]) != encode(c.After) {
		t.Fatal(reason, encode(r))
	}
	typed := func(spec any) Input { return Input{Typed: true, Args: []any{spec}} }
	valid := typed(map[string]any{"$out": "any"})
	untyped := valid
	untyped.Typed = false
	tests := []Input{untyped, valid, typed(map[string]any{"$out": "other"}), typed(map[string]any{"$out": "int", "x": 1}), typed(map[string]any{"$out": nil})}
	out, err := goRun(ctx, roots[0], targets[2], tests)
	if err != nil || out[0].Value != "map" || out[1].Value != "other" {
		t.Fatal(err, encode(out))
	}
	for _, v := range out[2:] {
		if v.Kind != "unsupported" || v.Value != "go_argument" {
			t.Fatal(encode(out))
		}
	}
	out, err = goRun(ctx, roots[0], Target{Path: "decode.go", Name: "Bad"}, []Input{valid})
	if err != nil || out[0].Kind != "unsupported" || out[0].Value != "go_snapshot" {
		t.Fatal(err, encode(out))
	}
}
