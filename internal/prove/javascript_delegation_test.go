package prove

import (
	"context"
	"testing"
)

func TestJSDelegatedCallbacks(t *testing.T) {
	root := nodeFixture(t, map[string]string{"wrap.cjs": `exports.tools = {};
exports.tools.prepend = exports.prepend = function(task) {
  const before = Array.prototype.slice.call(arguments, 1);
  return function(){ return task.apply(this, before.concat(Array.from(arguments))); };
};
exports.tools.label = exports.label = function(prefix, fn) { return exports.prepend(fn, prefix); };
exports.other = (left, right) => unknown(right, left);
exports.ignore = (left, right) => exports.prepend(right, left + 1);
exports.a = {make: exports.prepend}; exports.b = {make: () => 1};
exports.conflict = (left, right) => exports.make(right, left);
`})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "wrap.cjs", []int{6, 7, 8, 10})
	if err != nil || len(targets) != 5 {
		t.Fatal(targets, err)
	}
	for _, target := range targets {
		var calls []Input
		for _, in := range target.Inputs {
			if in.Typed {
				calls = append(calls, in)
			}
		}
		if target.Name != "label" && target.Name != "tools.label" {
			if len(calls) > 0 {
				t.Fatal(target.Name, calls)
			}
			continue
		}
		if len(calls) < 3 || len(calls) > 12 {
			t.Fatal(target.Name, calls)
		}
		in := calls[2]
		if encode(in.Args[1]) != `{"$callback":"args"}` {
			t.Fatal(in)
		}
		out, err := jsRun(ctx, root, target, []Input{in, in})
		want := encode(map[string]any{"args": []any{in.Args[0], "right", 4}, "receiver": nil})
		if err != nil || len(out) != 2 || encode(out[0].Value) != want || encode(out[1].Value) != want {
			t.Fatal(target.Name, encode(out), err)
		}
	}
}
