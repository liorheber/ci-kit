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

func TestPythonNestedStreams(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"groups.py": `import itertools
def groups(mode):
    if mode == 1:
        return itertools.groupby([1, 1, 2])
    if mode == 2:
        return (iter([1]), itertools.repeat(1))
    if mode == 3:
        return (iter(range(256)), iter(range(257)))
    if mode == 4:
        return [iter([1]), iter([2])]
    if mode == 5:
        return [(1 // n for n in [2, 0])]
    return iter([object()])
`})
	var inputs []Input
	for i := 0; i < 6; i++ {
		inputs = append(inputs, Input{Args: []any{i}})
	}
	got, err := pythonRun(ctx, root, Target{Path: "groups.py", Name: "groups"}, inputs)
	if err != nil || len(got) != 6 {
		t.Fatal(err, got)
	}
	if got[0].Kind != "unsupported" || got[2].Kind != "unsupported" || got[3].Kind != "unsupported" || encode(got[1].Value) != `{"$generator":[{"$tuple":[1,{"$generator":[1,1]}]},{"$tuple":[2,{"$generator":[2]}]}]}` || encode(got[4].Value) != `[{"$generator":[1]},{"$generator":[2]}]` || got[5].Kind != "throw" || got[5].Value != "ZeroDivisionError" {
		t.Fatal(encode(got))
	}
}

func TestPythonVariadicStreams(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"ordered.py": `def weave(*streams, **options):
    for batch in zip(*streams):
        yield from batch
`})
	ts, err := pythonTargets(ctx, root, "ordered.py", []int{2})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, ts)
	}
	for _, in := range ts[0].Inputs {
		if encode(in.Args) == `[[1,3],[2,4]]` {
			got, err := pythonRun(ctx, root, ts[0], []Input{in})
			if err != nil || len(got) != 1 || encode(got[0].Value) != `{"$generator":[1,2,3,4]}` {
				t.Fatal(err, got)
			}
			return
		}
	}
	t.Fatal(ts[0].Inputs)
}
