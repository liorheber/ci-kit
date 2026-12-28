package prove

import (
	"encoding/json"
	"testing"
)

func TestScalarCrossover(t *testing.T) {
	for _, pair := range [][2]any{{"1", 1}, {true, "true"}, {nil, nil}, {[]any{1}, []any{2}}, {json.RawMessage("1"), 2}} {
		if sameScalarKind(pair[0], pair[1]) {
			t.Fatal(pair)
		}
	}
	c := &Coverage{Path: "code.mjs", Function: "fee"}
	seeds := []Input{{Args: []any{1, "a"}}, {Args: []any{json.Number("9007199254740993"), "b"}}}
	r := comparison{options: Options{Explore: true}, frontiers: map[*Coverage]*frontier{}}
	for i := 0; i < 40; i++ {
		r.track(&Coverage{Path: "empty.js"}, []Input{{Args: []any{}}, {Typed: true, Args: seeds[0].Args}})
	}
	r.track(c, seeds)
	f := r.frontiers[c]
	if f == nil || len(r.frontiers) != 1 {
		t.Fatal(len(r.frontiers))
	}
	for _, in := range seeds {
		f.observe(in, false)
	}
	f.observe(Input{Receiver: json.RawMessage("{}"), Args: seeds[0].Args}, true)
	if len(f.seeds) != 2 {
		t.Fatal(f.seeds)
	}
	calls := f.next(c, 24)
	if len(calls) != 2 || encode(calls[0].Args) != `[9007199254740993,"a"]` || encode(calls[1].Args) != `[1,"b"]` || len(f.next(c, 24)) != 0 {
		t.Fatal(encode(calls))
	}
}
