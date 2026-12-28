package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGoResultVisibility(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	root := t.TempDir()
	const src = `package view
type hidden struct{ data string }
func (h hidden) String() string {panic("unexpected formatting")}
type ignored struct{ Data string ` + "`json:\"-\"`" + ` }
type readable struct{ Public int; hidden int }
type marshaled struct{ secret int }
func (marshaled) MarshalJSON() ([]byte, error) {return []byte("17"),nil}
type text struct{ secret string }
func (t *text) MarshalText() ([]byte,error) {return []byte("public"),nil}
type node struct { *node }
type view struct { obj hidden }
func NewView() *view {return &view{}}
func (v *view) Change() {v.obj.data="private"}
func (v *view) Get() hidden {return v.obj}
func Pair() (int,hidden) {return 7,hidden{}}
func Build(which string) interface{} {
	h := hidden{"private"}
	switch which {
	case "direct": return h
	case "pointer": return &h
	case "ignored": return ignored{"private"}
	case "promoted": return struct{ hidden }{h}
	case "nested": return struct{ Part interface{} }{map[string][]interface{}{"data": {0, &h}}}
	case "map": return map[string]text{"a":{"private"}}
	case "unaddressable": return text{"private"}
	case "cycle":
		x := &node{}
		x.node = x
		return x
	case "empty": return struct{}{}
	case "visible": return struct{ readable }{readable{5,10}}
	case "mixed": return struct{ hidden; Count int }{h,7}
	case "nil": return (*hidden)(nil)
	case "json": return []marshaled{{20}}
	case "addressable": return []text{{"private"}}
	case "text": return &text{"private"}
	}
	return nil
}
`
	if err := os.WriteFile(filepath.Join(root, "view.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	inputs := []Input{
		{Step: "Pair"},
		{Step: "view.Change", Args: []any{[]any{}}, Kwargs: map[string]any{"$new": "NewView", "$observe": "Get"}},
	}
	for _, name := range []string{"direct", "pointer", "ignored", "promoted", "nested", "map", "unaddressable", "cycle"} {
		inputs = append(inputs, Input{Args: []any{name}})
	}
	n := len(inputs)
	var values []string
	for _, tc := range []struct{ name, want string }{
		{"empty", "{}"}, {"visible", `{"Public":5}`}, {"mixed", `{"Count":7}`}, {"nil", "null"},
		{"json", "[17]"}, {"addressable", `["public"]`}, {"text", `"public"`},
	} {
		inputs = append(inputs, Input{Args: []any{tc.name}})
		values = append(values, tc.want)
	}
	out, err := goRun(ctx, root, Target{Path: "view.go", Name: "Build"}, inputs)
	if err != nil {
		t.Fatal(err)
	}
	for i, got := range out {
		if i < n {
			if got.Kind != "unsupported" || got.Value != "go_result" {
				t.Errorf("%s: expected unsupported result, got %s", encode(inputs[i]), encode(got))
			}
		} else if got.Kind != "return" || encode(got.Value) != values[i-n] {
			t.Errorf("%s: want return %s, got %s", encode(inputs[i]), values[i-n], encode(got))
		}
	}
}
