package prove

import (
	"context"
	"encoding/json"
	"testing"
)

func TestJSGeneratedCallbacks(t *testing.T) {
	root := nodeFixture(t, map[string]string{"hooks.cjs": `exports.tools = {};
exports.wrap = exports.tools.wrap = function(callback) {
  const left = Array.from(arguments).slice(1);
  return function() { return callback.apply(this, left.concat(Array.from(arguments))); };
};
exports.link = exports.tools.link = function(target) {
  const size = arguments.length;
  if (size <= 1) throw Error("name required");
  for (let i = 1; i < size; i++) {
    const key = arguments[i];
    target[key] = target[key].bind(target);
  }
  return target;
};
exports.plain = function(obj) { return "obj.apply()"; };
`})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "hooks.cjs", []int{4, 11, 15})
	if err != nil || len(targets) != 5 {
		t.Fatal(targets, err)
	}
	for _, target := range targets {
		var typed []Input
		for _, in := range target.Inputs {
			if in.Typed {
				typed = append(typed, in)
			}
		}
		if target.Name == "plain" {
			if len(typed) > 0 {
				t.Fatalf("invented callback for %s", target.Name)
			}
			continue
		}
		out, err := jsRun(ctx, root, target, typed)
		if err != nil || len(out) == 0 {
			t.Fatal(target.Name, err)
		}
		last := out[len(out)-1]
		if last.Kind != "return" || last.opaque {
			t.Fatalf("%s: %+v", target.Name, last)
		}
		switch target.Name {
		case "wrap", "tools.wrap":
			if encode(last.Value) != `{"args":["left",2,"right",4],"receiver":null}` {
				t.Fatal(target.Name, encode(last))
			}
		case "link", "tools.link":
			if encode(last.Value) != `{"args":[3,"right"],"receiver":"owner"}` ||
				encode(last.After) != `{"args":[{"run":{"$js":"observed-callable","value":"run"}},"run"],"then":[{"invoke":[3,"right"],"property":"run"}]}` {
				t.Fatal(target.Name, encode(last))
			}
		}
	}
}

func TestJSCallbackFixtureBoundaries(t *testing.T) {
	root := nodeFixture(t, map[string]string{"hooks.mjs": `
export function inspect(x) {
  if (x.change) x.extra = () => 'not observed';
  if (x.getter) return {get run() { throw Error("do not read"); }};
  return x;
}`})
	var inputs []Input
	if err := json.Unmarshal([]byte(`[
		{"args":[{"$callback":"args"}]},
		{"typed":true,"args":[{"$literal":{"$callback":"args"}}]},
		{"typed":true,"args":[{"$callback":"other"}]},
		{"typed":true,"args":[{"run":{"$callback":"args"}}],"then":[{"property":"run","invoke":[1]}]},
		{"typed":true,"args":[{"run":{"$callback":"args"},"change":true}],"then":[{"property":"run","invoke":[1]}]},
		{"typed":true,"args":[{"getter":true}],"then":[{"property":"run","invoke":[]}]}
	]`), &inputs); err != nil {
		t.Fatal(err)
	}
	out, err := jsRun(context.Background(), root, Target{Name: "inspect", Path: "hooks.mjs"}, inputs)
	if err != nil || len(out) != len(inputs) || encode(out[0].Value) != `{"$callback":"args"}` ||
		encode(out[0]) != encode(out[1]) || out[2].Kind != "invalid_fixture" ||
		encode(out[3].Value) != `{"args":[1],"receiver":null}` || out[3].After != nil || out[3].opaque ||
		!out[4].opaque || out[4].Kind != "return" || out[5].Kind != "unsupported" {
		t.Fatalf("callback observations: %+v %v", out, err)
	}
}

func TestJSCallbackWrapperUsesSameOwnerAndKey(t *testing.T) {
	root := nodeFixture(t, map[string]string{"wrap.mjs": `
function attach(task, context, ...prefix) { return (...args) => task.apply(context,[...prefix,...args]) }
export function configure(box) {
  for (const label of Array.from(arguments).slice(1)) box[label] = attach(box[label], box, label, 42);
  return box;
}
export function other(box) {
  for (const label of Array.from(arguments).slice(1)) box[label] = attach(box[otherKey], box);
  return box;
}
export function elsewhere(box) {
  for (const label of Array.from(arguments).slice(1)) box[label] = attach(box[label], parent);
  return box;
}`})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "wrap.mjs", []int{4, 8, 12})
	if err != nil || len(targets) != 3 {
		t.Fatal(targets, err)
	}
	for _, target := range targets {
		var calls []Input
		for _, in := range target.Inputs {
			if in.Typed {
				calls = append(calls, in)
			}
		}
		if target.Name != "configure" {
			if len(calls) != 0 {
				t.Fatal(target.Name, calls)
			}
			continue
		}
		got, err := jsRun(ctx, root, target, calls)
		if err != nil || len(got) != 2 || encode(got[0].Value) != `{"args":["run",42],"receiver":"owner"}` {
			t.Fatal(encode(got), err)
		}
	}
}
