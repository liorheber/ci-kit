package prove

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func nodeFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not installed")
	}
	root := t.TempDir()
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestJSTypeScriptBoundaries(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"price.ts": "export const unchanged = () => true;\n" +
			"export function shipping(amount: number): number {\n" +
			"  return amount >= 73 ? 0 : 5;\n}\n",
		"price.test.ts": "import {shipping} from './price.ts'; shipping(89); throw Error('never execute tests');",
	})
	if err := exec.Command("node", "-e", "if (!process.features.typescript) process.exit(1)").Run(); err != nil {
		t.Skip("Node with built-in TS stripping required")
	}
	targets, err := jsTargets(ctx, root, "price.ts", []int{3})
	if err != nil || len(targets) != 1 || targets[0].Name != "shipping" || targets[0].Path != "price.ts" {
		t.Fatalf("discovery: %v %v", targets, err)
	}
	target := targets[0]
	seen := map[string]string{}
	for _, input := range target.Inputs {
		if len(input.Args) != 1 {
			t.Fatalf("bad arity: %+v", input)
		}
		if _, ok := input.Args[0].(json.Number); !ok {
			t.Fatalf("number expected: %#v", input.Args)
		}
		seen[encode(input.Args[0])] = input.Source
	}
	if seen["89"] != "test" || seen["72"] != "generated" || seen["73"] != "generated" || seen["74"] != "generated" {
		t.Fatal(seen)
	}
	results, err := jsRun(ctx, root, target, []Input{{Args: []any{72}}, {Args: []any{73}}})
	if err != nil || encode(results[0].Value) != "5" || encode(results[1].Value) != "0" {
		t.Fatalf("execution: %v %v", results, err)
	}
}

func TestJSCommonJSAndMutations(t *testing.T) {
	root := nodeFixture(t, map[string]string{"sort.cjs": `
console.log("imported");
module.exports = {
  async sort(xs) {
    if (!xs) throw new TypeError("need values");
    console.log("sorting");
    xs.sort();
  }
};`})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "sort.cjs", []int{7})
	if err != nil || len(targets) != 1 || targets[0].Name != "sort" {
		t.Fatalf("discovery: %v %v", targets, err)
	}
	out, err := jsRun(ctx, root, targets[0], []Input{
		{Args: []any{[]any{2, 1}}},
		{Args: []any{nil}},
		{Kwargs: map[string]any{"xs": 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Kind != "return" || encode(out[0].After) != `{"args":[[1,2]]}` || encode(out[0].Value) != `{"$js":"undefined"}` {
		t.Fatalf("unexpected mutation: %+v", out[0])
	}
	if out[1].Kind != "throw" || out[1].Value != "TypeError" || out[2].Kind != "unsupported" {
		t.Fatal(out)
	}
}

func TestJSDefaultExportAndSpecialValues(t *testing.T) {
	root := nodeFixture(t, map[string]string{"helper.mjs": "export const value = 1;",
		"main file.mjs": `import {value} from './helper.mjs';
export default x => x === 0 ? value / x : new WeakMap();`})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "main file.mjs", []int{2})
	if err != nil || len(targets) != 1 || targets[0].Name != "default" {
		t.Fatalf("discovery: %v %v", targets, err)
	}
	out, err := jsRun(ctx, root, targets[0], []Input{{Args: []any{0}}, {Args: []any{1}}})
	if err != nil {
		t.Fatal(err)
	}
	if encode(out[0].Value) != `{"$js":"Infinity"}` || out[1].Kind != "unsupported" {
		t.Fatal(out)
	}
}

func TestJSClassMethods(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"fees.mjs": `export default class Fees {
  constructor() { this.count = 0 }
  get unsafe() { throw new Error() }
  async next(n) { return n + ++this.count }
}
export class Rates {
  constructor(size) { this.size = size }
  static fee = 5
  static lookup(n) { return n + this.fee }
  calculate(n) { return n * this.size }
}`,
		"__tests__/fees.test.mjs": `import Charges from '../fees.mjs';
new Charges().next(78);
new Charges('unexpected').next(79);`,
	})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "fees.mjs", []int{2, 3, 4, 7, 9, 10})
	if err != nil || len(targets) != 2 {
		t.Fatalf("expected one static and one instance method: %v %v", targets, err)
	}
	want := map[string]string{"default.next": "8", "Rates.lookup": "12"}
	for _, target := range targets {
		if target.Name == "default.next" {
			tests := []string{}
			for _, in := range target.Inputs {
				if in.Source == "test" {
					tests = append(tests, encode(in.Args))
				}
			}
			if len(tests) != 1 || tests[0] != "[78]" {
				t.Fatalf("wrong instance arguments: %v", tests)
			}
		}
		call := Input{Args: []any{7}}
		got, err := jsRun(ctx, root, target, []Input{call, call})
		if err != nil || encode(got[0].Value) != want[target.Name] || encode(got[1].Value) != want[target.Name] {
			t.Fatalf("%s receiver not preserved: %v %v", target.Name, got, err)
		}
	}
}

func TestJSClassConstructionFailureIsUnsupported(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"tools.cjs": `module.exports = class {
  constructor() { throw new Error("not configured") }
  add(n) { return n + 1 }
}`,
	})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "tools.cjs", []int{3})
	if err != nil || len(targets) != 1 || targets[0].Name != "default.add" {
		t.Fatalf("discovery: %v %v", targets, err)
	}
	got, err := jsRun(ctx, root, targets[0], []Input{{Args: []any{7}}})
	if err != nil || got[0].Kind != "unsupported" {
		t.Fatalf("unexpected constructor result: %v %v", got, err)
	}
}

func TestJSNeighboringTestLiterals(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"src/codec.js": "exports.label = text => text.trim();",
		"tests/unit.js": `const { label: pretty } = require('../src/codec');
pretty('can\'t ("stop")');
pretty(dynamic);
pretty(compute());
// pretty('ignored');
const sample = "pretty('not a real call')";
throw new Error('never execute tests');`,
		"src/neighbor.spec.ts": `import {label as l} from './codec.js';
l("quoted 'text'");
l(['one', 'two']);`,
		"src/other.test.js": `import {label} from './codec.js.bak'; label('wrong module');`,
	})
	targets, err := jsTargets(context.Background(), root, "src/codec.js", []int{1})
	if err != nil || len(targets) != 1 {
		t.Fatalf("discovery: %v %v", targets, err)
	}
	want := map[string]bool{`["can't (\"stop\")"]`: true, `["quoted 'text'"]`: true, `[["one","two"]]`: true}
	for _, in := range targets[0].Inputs {
		if in.Source == "test" {
			key := encode(in.Args)
			if !want[key] {
				t.Fatalf("unexpected literal: %s", key)
			}
			delete(want, key)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing test inputs: %v", want)
	}
}

func TestJSPrivateHelperViaPublicCaller(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"fees.cjs": `function calculate(n) {
  return n >= 549 ? 0 : 5;
}
exports.quote = n => calculate(n);
exports.example = () => "calculate(23)";`,
	})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "fees.cjs", []int{2})
	if err != nil || len(targets) != 1 || targets[0].Name != "quote" {
		t.Fatalf("expected the public caller: %v %v", targets, err)
	}
	for _, in := range targets[0].Inputs {
		if encode(in.Args) == "[549]" {
			out, err := jsRun(ctx, root, targets[0], []Input{in})
			if err != nil || encode(out[0].Value) != "0" {
				t.Fatalf("unexpected output: %v %v", out, err)
			}
			return
		}
	}
	t.Fatal("missing helper boundary")
}
