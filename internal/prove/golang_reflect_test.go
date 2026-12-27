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
