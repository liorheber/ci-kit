package prove

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoReflectedStruct(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	root := t.TempDir()
	const src = `package sample
import ("io"; r "reflect")
type Writer struct { sink io.Writer }
func NewWriter(w io.Writer) *Writer { return &Writer{sink:w} }
func (w *Writer) Emit(v r.Value) r.Value {
	if v.Kind() != r.Struct { return r.ValueOf(v.Kind().String()) }
	if v.NumField() > 0 { io.WriteString(w.sink,v.Type().Field(0).Name) }
	return v
}
func Plain(v r.Value) string {return v.Kind().String()}
`
	if err := os.WriteFile(filepath.Join(root, "sample.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, root, "sample.go", []int{7})
	if err != nil || len(targets) != 1 || targets[0].Name != "Writer.Emit" {
		t.Fatalf("targets %v %s", err, encode(targets))
	}
	target := targets[0]
	var generated Input
	for _, in := range target.Inputs {
		if in.Typed && in.Kwargs["$writer"] == "NewWriter" && strings.Contains(encode(in.Args), "Count") {
			generated = in
			break
		}
	}
	if !generated.Typed {
		t.Fatal("no generated writer plus struct")
	}
	plain, err := goTargets(ctx, root, "sample.go", []int{10})
	if err != nil || len(plain) != 1 {
		t.Fatalf("ordinary target: %v %s", err, encode(plain))
	}
	for _, in := range plain[0].Inputs {
		if in.Typed {
			t.Fatalf("unexpected typed input for Plain: %s", encode(in))
		}
	}
	_, token, _ := strings.Cut(replay("base", "head", target, generated), "--replay ")
	cases, err := loadCases(Options{Replay: token})
	if err != nil || len(cases) != 1 || !cases[0].Typed {
		t.Fatalf("typed replay: %v %s", err, encode(cases))
	}
	call := func(raw string) Input {
		return Input{Typed: true, Kwargs: generated.Kwargs, Args: []any{json.RawMessage(raw)}}
	}
	untyped := generated
	untyped.Typed = false
	inputs := []Input{generated, cases[0].Input, call(`{"$struct":{"Name":"abc","Count":2}}`), untyped, call(`{"$struct":{}}`)}
	for _, bad := range []string{
		`{"$struct":{"private":1}}`, `{"$struct":{"Á":1}}`, `{"$struct":{"A-B":1}}`,
		`{"$struct":{"A":null}}`, `{"$struct":{"A":[]}}`, `{"$struct":{"A":{}}}`,
		`{"$struct":{"A":1,"B":2,"C":3,"D":4,"E":5,"F":6,"G":7,"H":8,"I":9}}`,
		`{"$struct":{},"extra":1}`, `{"$struct":null}`, `{"$struct":{"ABCDEFGHIJKLMNOPQRSTUVWXYZ1234567":1}}`,
	} {
		inputs = append(inputs, call(bad))
	}
	out, err := goRun(ctx, root, target, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if got := out[0]; got.Kind != "return" || encode(got.After) != `{"writer":"Q291bnQ="}` || encode(got.Value) != `{"$reflect":"struct { Count int; Name string }","value":{"Count":{"$reflect":"int","value":2},"Name":{"$reflect":"string","value":"abc"}}}` {
		t.Fatalf("snapshot: %s", encode(got))
	}
	if encode(out[1]) != encode(out[0]) || encode(out[2]) != encode(out[0]) {
		t.Fatalf("replay or reordered fields: %s", encode(out[:3]))
	}
	if encode(out[3].Value) != `{"$reflect":"string","value":"map"}` || encode(out[4].Value) != `{"$reflect":"struct {}","value":{}}` {
		t.Fatalf("untyped or empty struct: %s", encode(out[3:5]))
	}
	for i, got := range out[5:] {
		if got.Kind != "unsupported" || got.Value != "go_argument" {
			t.Errorf("invalid descriptor %s: %s", encode(inputs[5+i]), encode(got))
		}
	}
}
