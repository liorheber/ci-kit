package prove

import (
	"strings"
	"testing"
)

func TestTypedOneShotInputs(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"lookup.py": `from typing import Iterator, Callable
def first(*, values: Iterator[int], check: Callable[[int], int]):
    return check(next(values, -1))
`})
	ts, err := pythonTargets(ctx, root, "lookup.py", []int{3})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, ts)
	}
	var sample Input
	for _, in := range ts[0].Inputs {
		if in.Typed && strings.Contains(encode(in), `"$iterator":[1]`) {
			sample = in
			break
		}
	}
	if !sample.Typed {
		t.Fatal("no iterator example")
	}
	bad := Input{Args: []any{}, Typed: true, Kwargs: map[string]any{"values": map[string]any{"$iterator": make([]any, 513)}}}
	wrong := Input{Args: []any{}, Typed: true, Kwargs: map[string]any{"check": map[string]any{"$callback": "code"}}}
	result, err := pythonRun(ctx, root, ts[0], []Input{sample, bad, wrong})
	if err != nil || len(result) != 3 || encode(result[0].Value) != "1" || !strings.Contains(encode(result[0].After), `"$iterator":1`) || !strings.Contains(encode(result[0].After), `"$callback":[1]`) || result[1].Kind != "invalid_fixture" || result[2].Kind != "invalid_fixture" {
		t.Fatal(err, encode(result))
	}
}
