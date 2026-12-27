package prove

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	if err != nil || len(targets) != 3 {
		t.Fatalf("expected one static and two instance methods: %d %v", len(targets), err)
	}
	want := map[string]string{"default.next": "8", "Rates.lookup": "12", "Rates.prototype.calculate": "21"}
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
		if target.Name == "Rates.prototype.calculate" {
			call.Args = []any{[]any{3}, 7}
		}
		got, err := jsRun(ctx, root, target, []Input{call, call})
		if err != nil || encode(got[0].Value) != want[target.Name] || encode(got[1].Value) != want[target.Name] {
			t.Fatalf("%s receiver not preserved: %v %v", target.Name, got, err)
		}
	}
}

func TestJSClassConstructionFailureIsObserved(t *testing.T) {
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
	if err != nil || got[0].Kind != "throw" || got[0].Value != "Error" {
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

func TestJSTransitiveConstantThroughCallableNamespace(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"pricing.cjs": `const threshold = 741;
const allowed = n => n >= threshold;
function charge(amount) { return allowed(amount) ? 0 : 1; }
module.exports = () => 'threshold';
module.exports.cart = {
  quote(amount) { return charge(amount) },
  unaffected() { return this.threshold }
};`,
	})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "pricing.cjs", []int{1})
	if err != nil || len(targets) != 1 || targets[0].Name != "cart.quote" {
		t.Fatalf("expected only cart.quote, got %d targets, err %v", len(targets), err)
	}
	for _, in := range targets[0].Inputs {
		if encode(in.Args) == "[741]" {
			out, err := jsRun(ctx, root, targets[0], []Input{in})
			if err != nil || encode(out[0].Value) != "0" {
				t.Fatalf("bad boundary result: %v %v", out, err)
			}
			return
		}
	}
	t.Fatal("transitive boundary absent")
}

func TestJSReadTestObjectsAtPackageEntryPoint(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"package.json":  `{"name":"sample","main":"lib/tools.cjs"}`,
		"lib/tools.cjs": `exports.read = o => o.item.id;`,
		"tests/unit/tools.js": `const tools = require('../..');
tools.read({ item: { id: 782, label: 'hello, world', }, flags: [true, false,], },);
tools.read({ item: { id: calculated }, flags: [false] });
tools.read({[key]: 1});
throw Error('Tests should not execute');`,
		"tests/more.js": `const {read} = require('sample');
read({item: {id: 1957}});`,
	})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "lib/tools.cjs", []int{1})
	if err != nil || len(targets) != 1 {
		t.Fatalf("expected read, got %d targets, err %v", len(targets), err)
	}
	var inputs []Input
	for _, in := range targets[0].Inputs {
		if in.Source == "test" {
			inputs = append(inputs, in)
		}
	}
	if len(inputs) != 2 {
		t.Fatalf("unexpected test literals: %+v", inputs)
	}
	out, err := jsRun(ctx, root, targets[0], inputs)
	if err != nil || encode(out[0].Value) != "1957" || encode(out[1].Value) != "782" {
		t.Fatalf("unexpected test output: %v %v", out, err)
	}
}

func TestJSConstructorEditAndSetupSequence(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"cart.mjs": `export class Cart {
  constructor(initial) { this.items = initial }
  add(n) { this.items += n }
  count() { return this.items }
}`,
		"cart.test.mjs": `import {Cart} from './cart.mjs';
new Cart(815).count();`,
	})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "cart.mjs", []int{2})
	if err != nil || len(targets) != 2 {
		t.Fatalf("expected 2 methods, got %d: %v", len(targets), err)
	}
	for _, target := range targets {
		if target.Name != "Cart.prototype.count" {
			continue
		}
		count := target.Inputs[0]
		if count.Source != "test" || encode(count.Args) != "[[815]]" {
			t.Fatalf("constructor call missing: %+v", count)
		}
		add := Input{Step: "Cart.prototype.add", Args: []any{[]any{815}, 3}}
		out, err := jsRun(ctx, root, target, []Input{add, count})
		if err != nil || encode(out[1].Value) != "818" {
			t.Fatalf("bad sequence: %v %v", out, err)
		}
		out, err = jsRun(ctx, root, target, []Input{{Args: add.Args, Step: add.Step}, {Args: []any{[]any{100}}}})
		if err != nil || encode(out[1].Value) != "100" {
			t.Fatalf("reused different constructor: %v %v", out, err)
		}
		return
	}
	t.Fatal("count missing")
}

func TestJSTypeScriptSiblingImports(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"price.ts": `import { tax } from './tax.js';
import { fee } from './fee';
export const total = (n: number) => n + tax + fee;`,
		"fee.ts": "export const fee: number = 2;",
		"tax.ts": "export const tax: number = 3;",
	})
	if err := exec.Command("node", "-e", "if (!process.features.typescript || !require('node:module').registerHooks) process.exit(1)").Run(); err != nil {
		t.Skip("Node with built-in TS stripping and synchronous hooks required")
	}
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "price.ts", []int{3})
	if err != nil || len(targets) != 1 {
		t.Fatalf("expected total, got %d targets, err %v", len(targets), err)
	}
	out, err := jsRun(ctx, root, targets[0], []Input{{Args: []any{7}}})
	if err != nil || encode(out[0].Value) != "12" {
		t.Fatalf("bad imported value: %v %v", out, err)
	}
}

func TestJSSiblingCallerOfChangedConstant(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"limits.cjs": "exports.price = 513;\nexports.tax = 2;",
		"purchase.cjs": `const {price: fee} = require('./limits.cjs')
exports.pay = n => n >= fee;
exports.other = n => n + 1;`,
		"irrelevant.cjs": `const {tax} = require('./limits.cjs');
exports.compute = n => tax * n;`,
		"limits.test.cjs": `const {price} = require('./limits.cjs');
exports.test = () => price;`,
	})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "limits.cjs", []int{1})
	if err != nil || len(targets) != 1 || targets[0].Path != "purchase.cjs" || targets[0].Name != "pay" {
		t.Fatalf("bad sibling discovery: %d %v", len(targets), err)
	}
	for _, in := range targets[0].Inputs {
		if encode(in.Args) == "[513]" {
			out, err := jsRun(ctx, root, targets[0], []Input{in})
			if err != nil || encode(out[0].Value) != "true" {
				t.Fatalf("bad boundary result: %v %v", out, err)
			}
			return
		}
	}
	t.Fatal("missing constant boundary")
}

func TestJSObjectBoundaryAndIterables(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"groups.mjs": `export function* inspect(input) { yield new Set([input.details.score >= 734]) }
export function view({items}) { return new Uint8Array([items]) }`,
	})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, "groups.mjs", []int{1, 2})
	if err != nil || len(targets) != 2 {
		t.Fatalf("expected two targets: %d %v", len(targets), err)
	}
	for _, target := range targets {
		want, result := `[{"details":{"score":734}}]`, `{"$js":"iterable","value":[{"$js":"set","value":[true]}]}`
		if target.Name == "view" {
			want, result = `[{"items":1}]`, `{"$js":"Uint8Array","value":[1]}`
		}
		found := false
		for _, in := range target.Inputs {
			if encode(in.Args) != want {
				continue
			}
			out, err := jsRun(ctx, root, target, []Input{in})
			if err != nil || encode(out[0].Value) != result {
				t.Fatalf("bad output %s: %v %v", target.Name, out, err)
			}
			found = true
		}
		if !found {
			t.Fatalf("missing object input %s", want)
		}
	}
}

// A named CommonJS export may also be visible via the default namespace.
// It is one instance method, not a second method requiring constructor args.
func TestJSCommonJSClassAlias(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"tools.cjs": `exports.Tool = class Tool { read() { return 3 } };`,
	})
	targets, err := jsTargets(context.Background(), root, "tools.cjs", []int{1})
	if err != nil || len(targets) != 1 || targets[0].Name != "Tool.read" {
		t.Fatalf("expected Tool.read once, got %v, err %v", targets, err)
	}
}

func TestJSTypeScriptBooleanRefactor(t *testing.T) {
	if err := exec.Command("node", "-e", "if (!process.features.typescript) process.exit(1)").Run(); err != nil {
		t.Skip("Node with built-in TS stripping required")
	}
	ctx := context.Background()
	var roots [2]string
	for i, expr := range []string{"!!opts.enabled", "opts.enabled"} {
		roots[i] = nodeFixture(t, map[string]string{
			"active.ts": "export function active(opts:{enabled:boolean}) {return " + expr + "}",
		})
	}
	targets, err := jsTargets(ctx, roots[0], "active.ts", []int{1})
	if err != nil || len(targets) != 1 {
		t.Fatalf("expected active: %v %v", targets, err)
	}
	target := targets[0]
	if len(target.Inputs) != 2 || encode(target.Inputs[0].Args) != `[{"enabled":true}]` || encode(target.Inputs[1].Args) != `[{"enabled":false}]` {
		t.Fatalf("invalid generated arguments: %v", target.Inputs)
	}
	out, reason := pair(ctx, roots, target, target.Inputs)
	if reason != "" || encode(out[0]) != encode(out[1]) || out[0][0].Kind != "return" {
		t.Fatalf("unexpected refactor result: %v %s", out, reason)
	}
}

func TestJSTypeScriptNestedFieldsAndAliases(t *testing.T) {
	if err := exec.Command("node", "-e", "if (!process.features.typescript) process.exit(1)").Run(); err != nil {
		t.Skip("Node with built-in TS stripping required")
	}
	root := nodeFixture(t, map[string]string{
		"active.ts": `type Mode = 'normal' | 'fast';
interface Options {
  readonly flags: boolean[];
  profile: {name: string; score: number};
  mode?: Mode;
}
export function active(opts:Options) {
  return opts.profile.score > 755 && opts.flags.includes(true)
}
export class Profile {
  constructor(opts:{enabled:boolean}) { this.enabled=opts.enabled }
  check(enabled?:boolean) { return enabled ?? this.enabled }
}`,
	})
	targets, err := jsTargets(context.Background(), root, "active.ts", []int{8, 11})
	if err != nil || len(targets) != 2 {
		t.Fatalf("targets: %v %v", targets, err)
	}
	seen := map[string]bool{}
	for _, target := range targets {
		for _, in := range target.Inputs {
			switch target.Name {
			case "Profile.prototype.check":
				switch encode(in.Args) {
				case `[[{"enabled":true}]]`, `[[{"enabled":false}]]`:
					seen["omitted"] = true
				case `[[{"enabled":true}],true]`, `[[{"enabled":true}],false]`, `[[{"enabled":false}],true]`, `[[{"enabled":false}],false]`:
					seen["present"] = true
				default:
					t.Fatalf("invalid constructor input: %v", in)
				}
			case "active":
				obj := in.Args[0].(map[string]any)
				flags := obj["flags"].([]any)
				for _, v := range flags {
					if _, ok := v.(bool); !ok {
						t.Fatalf("expected boolean array: %v", in)
					}
				}
				if len(flags) > 0 {
					seen["array"] = true
				}
				profile := obj["profile"].(map[string]any)
				if _, ok := profile["name"].(string); !ok {
					t.Fatalf("expected string: %v", in)
				}
				if profile["score"].(json.Number).String() == "755" {
					seen["boundary"] = true
				}
				switch obj["mode"] {
				case nil:
					seen["optional"] = true
				case "normal", "fast":
					seen["literal"] = true
				default:
					t.Fatalf("invalid mode: %v", in)
				}
			}
		}
	}
	if len(seen) != 6 {
		t.Fatalf("missing typed examples: %v", seen)
	}
}

func TestJSTypeScriptRequiredAfterDefault(t *testing.T) {
	if err := exec.Command("node", "-e", "if (!process.features.typescript) process.exit(1)").Run(); err != nil {
		t.Skip("Node with built-in TS stripping required")
	}
	root := nodeFixture(t, map[string]string{
		"required.ts": `export function required(a:boolean = false, b:ReadonlyArray<string>) { return b.length }
export function opaque(a:ExternalOptions) { return a.setting }`,
		"required.test.ts": `import {opaque} from './required.ts'; opaque({setting: true});`,
	})
	targets, err := jsTargets(context.Background(), root, "required.ts", []int{1, 2})
	if err != nil || len(targets) != 2 {
		t.Fatalf("targets %v, err %v", targets, err)
	}
	for _, target := range targets {
		if target.Name == "opaque" {
			if len(target.Inputs) != 1 || target.Inputs[0].Source != "test" {
				t.Fatalf("opaque type should use tests only: %v", target)
			}
			continue
		}
		if len(target.Inputs) == 0 {
			t.Fatal("missing generated typed arguments")
		}
		for _, in := range target.Inputs {
			if len(in.Args) != 2 {
				t.Fatalf("missing required parameter: %v", in)
			}
			if _, ok := in.Args[0].(bool); !ok {
				t.Fatalf("invalid boolean: %v", in)
			}
			for _, v := range in.Args[1].([]any) {
				if _, ok := v.(string); !ok {
					t.Fatalf("invalid string array: %v", in)
				}
			}
		}
	}
}

func TestJSPromiseTimeoutResumesFreshProcess(t *testing.T) {
	root := nodeFixture(t, map[string]string{"pricing.mjs": `
let stale = false;
export async function quote(x) {
  if (x === 0) {
    stale = true;
    await new Promise(() => {});
  }
  if (x < 0) throw new RangeError();
  return stale ? -1 : x * 2;
}`})
	observed, err := jsRun(context.Background(), root, Target{Path: "pricing.mjs", Name: "quote"}, []Input{
		{Args: []any{4}, Source: "chosen"},
		{Args: []any{0}, Source: "generated"},
		{Args: []any{7}, Source: "generated"},
		{Args: []any{-2}, Source: "generated"},
	})
	if err != nil || len(observed) != 4 || encode(observed[0].Value) != "8" || observed[1].Kind != "timeout" ||
		encode(observed[2].Value) != "14" || observed[3].Kind != "throw" || observed[3].Value != "RangeError" {
		t.Fatalf("stalled promise lost calls, contaminated state, or masked exceptions: %+v err %v", observed, err)
	}
}

func TestJSAsyncGeneratorTimeoutStopsSequence(t *testing.T) {
	root := nodeFixture(t, map[string]string{"events.cjs": `
exports.begin = async function* () {
  yield "ready";
  await new Promise(() => {});
};
exports.finish = () => { require("fs").writeFileSync("unexpected",""); };
`})
	observed, err := jsRun(context.Background(), root, Target{Path: "events.cjs", Name: "finish"}, []Input{
		{Step: "begin", Args: []any{}, Source: "generated"},
		{Args: []any{}, Source: "chosen"},
	})
	if err != nil || len(observed) != 2 || observed[0].Kind != "timeout" || observed[1].Kind != "timeout" {
		t.Fatalf("incomplete setup: %+v err %v", observed, err)
	}
	if _, err := os.Stat(filepath.Join(root, "unexpected")); !os.IsNotExist(err) {
		t.Fatalf("should not execute remaining sequence after timeout: %v", err)
	}
}

func TestJSBoundCallable(t *testing.T) {
	for _, module := range []struct{ file, statement string }{
		{"price.mjs", "export default discount.bind(null, 11)"},
		{"price.cjs", "module.exports = discount.bind(null, 11)"},
		{"price.ts", "export default discount.bind(null, 11)"},
	} {
		t.Run(module.file, func(t *testing.T) {
			params := "fee, amount"
			if module.file == "price.ts" {
				if err := exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run(); err != nil {
					t.Skip("no TypeScript")
				}
				params = "fee: number, amount: number"
			}
			dir := nodeFixture(t, map[string]string{module.file: "function discount(" + params + ") {\n return amount >= 73 ? fee : 0;\n}\n" + module.statement})
			ctx := context.Background()
			targets, err := jsTargets(ctx, dir, module.file, []int{2})
			if err != nil || len(targets) != 1 || !targets[0].Indirect {
				t.Fatal(targets, err)
			}
			for _, input := range targets[0].Inputs {
				if encode(input.Args) != "[73]" {
					continue
				}
				out, err := jsRun(ctx, dir, targets[0], []Input{input})
				if err != nil || len(out) != 1 || encode(out[0].Value) != "11" {
					t.Fatal(out, err)
				}
				return
			}
			t.Fatal("did not recover numeric boundary")
		})
	}
}

func TestJSDiscoveryLargeResponse(t *testing.T) {
	var source strings.Builder
	var edits []int
	for i := 1; i <= 128; i++ {
		fmt.Fprintf(&source, "exports.calculate%d = function(a,b){ return a === %d ? b : 0 };\n", i, i)
		edits = append(edits, i)
	}
	root := nodeFixture(t, map[string]string{"big.cjs": source.String()})
	targets, err := jsTargets(context.Background(), root, "big.cjs", edits)
	if err != nil || len(targets) != len(edits) {
		t.Fatalf("got %d targets, want %d: %v", len(targets), len(edits), err)
	}
}

func TestJSRecorderLargePipe(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"sample.cjs": "exports.observe = s => s.length",
		"record.cjs": "const {observe} = require('./sample.cjs'); for(let i = 0; i < 200; ++i) observe('🦊'.repeat(512) + i)",
	})
	request := []byte(`{"path":"record.cjs","files":["sample.cjs"],"limit":200}`)
	data, err := runProcess(context.Background(), root, request, "node", "--input-type=commonjs", "--eval", nodeRecorder)
	if err != nil {
		t.Fatal(err)
	}
	var result struct{ Calls []Case }
	if err := json.Unmarshal(data, &result); err != nil || len(result.Calls) != 200 {
		t.Fatalf("got %d calls: %v", len(result.Calls), err)
	}
	if got := result.Calls[199].Args[0]; got != strings.Repeat("🦊", 512)+"199" {
		t.Fatal("corrupted UTF-8 across pipe writes")
	}
}

func TestJSOptionalExtensionResolution(t *testing.T) {
	if err := exec.Command("node", "-e", "if (!require('node:module').register) process.exit(1)").Run(); err != nil {
		t.Skip("module.register required")
	}
	ctx := context.Background()
	enabled := context.WithValue(ctx, jsResolveKey{}, true)
	root := nodeFixture(t, map[string]string{
		"package.json":          `{"type":"module"}`,
		"main.mjs":              "import {fee} from './lib/fee';\nexport function price(n) { return fee + n; }",
		"lib/fee.js":            "import {tax} from '../tax'; import {discount} from './discount'; export const fee = tax - discount;",
		"lib/discount/index.js": "export const discount = 3;",
		"tax.mjs":               "export const tax = 5;",
	})
	if _, err := jsTargets(ctx, root, "main.mjs", []int{2}); err == nil {
		t.Fatal("default must preserve Node resolution")
	}
	targets, err := jsTargets(enabled, root, "main.mjs", []int{2})
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets %v, err %v", targets, err)
	}
	out, err := jsRun(enabled, root, targets[0], []Input{{Args: []any{6}}})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "8" {
		t.Fatal(out, err)
	}
}

func TestJSOptionalExtensionResolutionLimits(t *testing.T) {
	if err := exec.Command("node", "-e", "if (!require('node:module').register) process.exit(1)").Run(); err != nil {
		t.Skip("module.register required")
	}
	ctx := context.WithValue(context.Background(), jsResolveKey{}, true)
	root := nodeFixture(t, map[string]string{
		"outside.js":   "export default 1",
		"src/one.js":   "export default 1",
		"src/many.js":  "export default 1",
		"src/many.mjs": "export default 2",
	})
	dir := filepath.Join(root, "src")
	tests := []string{"one", "./one.missing", "../outside", "./many", "./one?version=1"}
	if os.Symlink(filepath.Join(root, "outside.js"), filepath.Join(dir, "link.js")) == nil {
		tests = append(tests, "./link")
	}
	for _, name := range tests {
		if err := os.WriteFile(filepath.Join(dir, "main.mjs"), []byte(fmt.Sprintf("import x from %q; export const f = () => x;", name)), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := jsTargets(ctx, dir, "main.mjs", []int{1}); err == nil {
			t.Errorf("unexpected resolution of %q", name)
		}
	}
}
