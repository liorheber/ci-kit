package prove

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestGoReflectedValues(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	root := t.TempDir()
	const src = `package samples
import r "reflect"
type Reader struct{}
func (Reader) Echo(v r.Value) r.Value {
	if v.IsValid() && v.Kind() == r.String && v.String() == "threshold" { return r.ValueOf(47) }
	return v
}
func Change(v r.Value) {
	switch x := v.Interface().(type) {
	case []interface{}:
		x[0] = int64(x[0].(int))
	case map[string]interface{}:
		x["updated"] = x["a"]
	}
}
func Cycle(v r.Value) {
	x := v.Interface().(map[string]interface{})
	x["loop"] = x
}
func Result(which string) interface{} {
	switch which {
	case "private": return r.ValueOf(struct{ hidden string }{"hidden text"}).Field(0)
	case "opaque": return r.ValueOf(struct{ hidden string }{"hidden text"})
	case "callback": return r.ValueOf(func(){})
	case "typedNil": return r.ValueOf([]int(nil))
	case "typedEmpty": return r.ValueOf([]int{})
	case "cycle":
		x := make([]interface{}, 1)
		x[0] = x
		return r.ValueOf(x)
	default: return r.Value{}
	}
}
`
	if err := os.WriteFile(filepath.Join(root, "sample.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, root, "sample.go", []int{5})
	if err != nil || len(targets) != 1 || targets[0].Name != "Reader.Echo" {
		t.Fatalf("targets %v %s", err, encode(targets))
	}
	seen := map[string]bool{}
	for _, input := range targets[0].Inputs {
		seen[encode(input.Args[1])] = true
	}
	for _, want := range []string{`null`, `""`, `false`, `0`, `0.5`, `[]`, `[1,"a"]`, `{}`, `{"a":1}`, `"threshold"`, `47`} {
		if !seen[want] {
			t.Errorf("missing generated argument %s", want)
		}
	}
	largeType := "int"
	if strconv.IntSize == 32 {
		largeType = "int64"
	}
	echo := func(v any) Input { return Input{Args: []any{map[string]any{}, v}} }
	result := func(op string) Input { return Input{Step: "Result", Args: []any{op}} }
	tests := []struct {
		input       Input
		kind, value string
	}{
		{echo(nil), "return", `{"$reflect":null}`},
		{echo(""), "return", `{"$reflect":"string","value":""}`},
		{echo(false), "return", `{"$reflect":"bool","value":false}`},
		{echo(0), "return", `{"$reflect":"int","value":0}`},
		{echo(0.5), "return", `{"$reflect":"float64","value":0.5}`},
		{echo("threshold"), "return", `{"$reflect":"int","value":47}`},
		{echo(json.Number("9007199254740993")), "return", `{"$reflect":"` + largeType + `","value":9007199254740993}`},
		{echo(json.Number("18446744073709551615")), "return", `{"$reflect":"uint64","value":18446744073709551615}`},
		{echo(json.Number("18446744073709551616")), "unsupported", `"go_argument"`},
		{Input{Step: "Cycle", Args: []any{map[string]any{}}}, "unsupported", `"go_snapshot"`},
		{result("private"), "unsupported", `"go_result"`},
		{result("opaque"), "unsupported", `"go_result"`},
		{result("callback"), "unsupported", `"go_result"`},
		{result("cycle"), "unsupported", `"go_result"`},
		{result("typedNil"), "return", `{"$reflect":"[]int","value":null}`},
		{result("typedEmpty"), "return", `{"$reflect":"[]int","value":[]}`},
		{result("invalid"), "return", `{"$reflect":null}`},
	}
	var inputs []Input
	for _, tt := range tests {
		inputs = append(inputs, tt.input)
	}
	out, err := goRun(ctx, root, targets[0], inputs)
	if err != nil {
		t.Fatal(err)
	}
	for i, tt := range tests {
		if got := out[i]; got.Kind != tt.kind || got.After != nil || encode(got.Value) != tt.value {
			t.Errorf("input %s: got %s, want %s %s", encode(tt.input), encode(got), tt.kind, tt.value)
		}
	}
	mutations, err := goRun(ctx, root, Target{Path: "sample.go", Name: "Change"}, []Input{
		{Args: []any{[]any{1}}},
		{Args: []any{map[string]any{"a": []any{json.Number("9007199254740993")}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := mutations[0]; got.Kind != "return" || !strings.Contains(encode(got.After), `"$reflect":"int64"`) {
		t.Errorf("type-only mutation: %s", encode(got))
	}
	if got := mutations[1]; got.Kind != "return" || !strings.Contains(encode(got.After), `"updated"`) || strings.Count(encode(got.After), "9007199254740993") != 2 {
		t.Errorf("nested integer mutation: %s", encode(got))
	}
}

func TestGoWritableReflectReplay(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package fixture
import r "reflect"
func Update(v r.Value) []r.Value {
 if v.Kind()==r.Ptr {v=v.Elem()}
 if v.CanSet() && v.Kind()==r.Int { v.SetInt(9) }
 return []r.Value{v}
}
func Fields(v r.Value) map[string]r.Value {
 if v.Kind()!=r.Struct || v.NumField()==0 {return nil}
 f:=v.Field(0)
 if f.CanSet() && f.Kind()==r.Int {f.SetInt(9)}
 return map[string]r.Value{"first": f}
}
func Types(t r.Type) []r.Type {return []r.Type{t,t.Elem(),nil}}
func Results(which string) interface{} {
 switch which{
 case "nil":return []r.Value(nil)
 case "empty":return []r.Value{}
 case "types":return map[string]r.Type{"key":r.TypeOf(1)}
 case "bad":return []r.Value{r.ValueOf(1),r.ValueOf(struct{hidden string}{"private"}).Field(0)}
 case "huge":return make([]r.Value,4097)
 case "fun":return map[string]r.Value{"x":r.ValueOf(func(){})}
 }
 return nil
}
`
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, source := range []string{src, strings.ReplaceAll(src, "SetInt(9)", "SetInt(4)")} {
		if err := os.WriteFile(filepath.Join(roots[i], "demo.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	targets, err := goTargets(ctx, roots[0], "demo.go", []int{5, 11, 14})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Target{}
	for _, tt := range targets {
		byName[tt.Name] = tt
	}
	for _, tc := range []struct{ name, fixture string }{
		{"Update", `[{"$pointer":1}]`},
		{"Update", `[{"$settable":1}]`},
		{"Fields", `[{"$settable":{"$struct":{"Count":2,"Name":"abc"}}}]`},
		{"Types", `[{"$pointer":1}]`},
	} {
		tt := byName[tc.name]
		var found Input
		for _, in := range tt.Inputs {
			if in.Typed && encode(in.Args) == tc.fixture {
				found = in
				break
			}
		}
		if !found.Typed {
			t.Fatalf("%s: no %s in %s", tc.name, tc.fixture, encode(tt.Inputs))
		}
		_, token, _ := strings.Cut(replay("base", "head", tt, found), "--replay ")
		cases, err := loadCases(Options{Replay: token})
		if err != nil || len(cases) != 1 {
			t.Fatal(err)
		}
		for i, root := range roots {
			out, err := goRun(ctx, root, tt, []Input{found, cases[0].Input})
			if err != nil || len(out) != 2 || out[0].Kind != "return" || encode(out[0]) != encode(out[1]) {
				t.Fatal(err, encode(out))
			}
			if tc.name == "Types" {
				if encode(out[0].Value) != `[{"$type":"*int"},{"$type":"int"},null]` {
					t.Fatal(encode(out[0]))
				}
				continue
			}
			want := []string{`"value":9`, `"value":4`}[i]
			if !strings.Contains(encode(out[0].Value), want) || !strings.Contains(encode(out[0].After), want) {
				t.Fatal(tc.name, encode(out[0]))
			}
		}
	}
	var inputs []Input
	for _, name := range []string{"nil", "empty", "types", "bad", "huge", "fun"} {
		inputs = append(inputs, Input{Step: "Results", Args: []any{name}})
	}
	for _, arg := range []any{map[string]any{"$pointer": nil}, map[string]any{"$pointer": 1, "extra": 1}, map[string]any{"$settable": map[string]any{"$pointer": 1}}} {
		inputs = append(inputs, Input{Typed: true, Args: []any{arg}})
	}
	out, err := goRun(ctx, roots[0], byName["Update"], inputs)
	if err != nil || len(out) != len(inputs) {
		t.Fatal(err, encode(out))
	}
	for i, want := range []string{"null", "[]", `{"key":{"$type":"int"}}`} {
		if out[i].Kind != "return" || encode(out[i].Value) != want {
			t.Fatal(i, encode(out[i]))
		}
	}
	for _, v := range out[3:] {
		if v.Kind != "unsupported" {
			t.Fatal(encode(v))
		}
	}
}
