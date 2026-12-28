package prove

import (
	"context"
	"encoding/json"
	"os/exec"
	"testing"
)

func TestJSChangedExportBinding(t *testing.T) {
	for _, tc := range []struct{ file, src, name string }{
		{"api.mjs", "export { eligible as accepts };", "accepts"},
		{"api.mjs", "export default eligible;", "default"},
		{"api.cjs", "module.exports = eligible;", "default"},
		{"api.cjs", "exports.accepts = eligible;", "accepts"},
	} {
		checkJSBoundary(t, tc.file, "function eligible(amount) { return amount >= 719 }\n"+tc.src, 2, tc.name, "[719]", false)
	}
}

func TestJSChangedReExportUsesPublicAPI(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"index.mjs":      "export { regular as original } from './regular.mjs';\nexport { reduced as quote } from './reduced.mjs';",
		"regular.mjs":    "export function regular(amount) { return amount }",
		"reduced.mjs":    "export function reduced(amount) { return amount >= 823 ? 0 : 5 }",
		"index.test.mjs": "import {quote} from './index.mjs'; quote(917); throw Error('test must not run');",
	})
	targets, err := jsTargets(ctx, root, "index.mjs", []int{2})
	if err != nil || len(targets) != 1 || targets[0].Indirect || targets[0].Path != "index.mjs" || targets[0].Name != "quote" {
		t.Fatal(targets, err)
	}
	seen := map[string]string{}
	for _, in := range targets[0].Inputs {
		seen[encode(in.Args)] = in.Source
	}
	if seen["[823]"] != "generated" || seen["[917]"] != "test" {
		t.Fatal(seen)
	}
	out, err := jsRun(ctx, root, targets[0], []Input{{Args: []any{823}}})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "0" {
		t.Fatal(out, err)
	}
}

func TestJSChangedTypeScriptReExport(t *testing.T) {
	if err := exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run(); err != nil {
		t.Skip("Node with TS support required")
	}
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"index.mts":    "type Order = string;\nexport { price as fee, ship } from './checkout.mjs';",
		"checkout.mts": "type Order = { amount:number };\nexport function price(order:Order){return order.amount >= 513 ? 0 : 7}\nexport function ship(order:Opaque){return order.route()}",
	})
	targets, err := jsTargets(ctx, root, "index.mts", []int{2})
	if err != nil || len(targets) != 2 {
		t.Fatal(targets, err)
	}
	var boundary bool
	for _, tg := range targets {
		if tg.Indirect || tg.Name == "ship" && len(tg.Inputs) != 0 {
			t.Fatal(tg)
		}
		if tg.Name != "fee" {
			continue
		}
		for _, in := range tg.Inputs {
			arg, ok := in.Args[0].(map[string]any)
			if !ok {
				t.Fatal("wrong module alias", in)
			}
			n, ok := arg["amount"].(json.Number)
			if !ok {
				t.Fatal("lost annotation", in)
			}
			boundary = boundary || n.String() == "513"
		}
	}
	if !boundary {
		t.Fatal("missing threshold")
	}
}

func TestJSCommentDoesNotProveExport(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"index.mjs": "export { quote } from './fee.mjs';\n// export { quote } from './fee.mjs';",
		"fee.mjs":   "export function quote(n){ return n }",
	})
	targets, err := jsTargets(context.Background(), root, "index.mjs", []int{2})
	if err != nil || len(targets) != 0 {
		t.Fatal(targets, err)
	}
}

func TestJSAssignedHelperScope(t *testing.T) {
	const src = `const rates = {};
rates.accept = function(amount) { return amount >= 514 };
exports.accept = function(amount) { return rates.accept(amount) };
exports.other = function(rates) { return rates.accept(1) };
exports.help = function() { return "rates.accept(1)" };`
	checkJSBoundary(t, "fee.cjs", src, 2, "accept", "[514]", false)
}

func TestJSPrototypeMethodAlias(t *testing.T) {
	const src = `function Card(points) { this.points = points; }
const methods = Card.prototype;
methods.eligible = function(delta) { return this.points + delta >= 411 };
Object.defineProperty(methods, 'danger', { get() { throw Error('discovery touched getter'); } });
module.exports = Card;`
	checkJSBoundary(t, "card.cjs", src, 3, "default.prototype.eligible", "[[1],411]", false)
}

func TestJSDelegatedCallback(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{"api.mjs": `export function update(obj, callback){return callback.call(obj, obj)}
export function other(obj, callback){return "callback.call(obj, obj)"}`})
	targets, err := jsTargets(ctx, root, "api.mjs", []int{1, 2})
	if err != nil || len(targets) != 2 {
		t.Fatal(targets, err)
	}
	for _, tg := range targets {
		var typed []Input
		for _, in := range tg.Inputs {
			if in.Typed {
				typed = append(typed, in)
			}
		}
		if tg.Name == "other" {
			if len(typed) > 0 {
				t.Fatal("string mistaken for call")
			}
			continue
		}
		res, err := jsRun(ctx, root, tg, typed)
		if err != nil || len(res) == 0 || encode(res[0].Value) != `{"args":[{}],"receiver":null}` {
			t.Fatal(res, err)
		}
	}
}

func TestJSReturnNamedClosure(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{"api.mjs": `export function discount(n){
 function price(amount){return amount >= 419 ? n : 0}
 price.info = function() {return 'example'}
 return price
}`})
	targets, err := jsTargets(ctx, root, "api.mjs", []int{2})
	if err != nil || len(targets) != 1 {
		t.Fatal(targets, err)
	}
	for _, in := range targets[0].Inputs {
		if len(in.Then) == 1 && string(in.Then[0].Invoke) == "[419]" && encode(in.Args) == "[1]" {
			out, err := jsRun(ctx, root, targets[0], []Input{in})
			if err != nil || len(out) != 1 || encode(out[0].Value) != "1" {
				t.Fatal(out, err)
			}
			return
		}
	}
	t.Fatal("missing returned function call")
}

func TestJSNonEmptySearchProbe(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"scan.mjs": `export function scan(text, needle) { let i=0; while ((i=text.indexOf(needle,i)) >= 0) i+=needle.length; return i }
export function guarded(text, needle){ if (!needle.length) return; let i=0; while ((i=text.indexOf(needle,i)) >= 0) i+=needle.length; return i }`,
		"scan.test.mjs": "import {scan} from './scan.mjs'; scan('a','')",
	})
	targets, err := jsTargets(ctx, root, "scan.mjs", []int{1, 2})
	if err != nil || len(targets) != 2 {
		t.Fatal(targets, err)
	}
	for _, tg := range targets {
		empty := false
		for _, in := range tg.Inputs {
			if in.Args[1] == "" {
				empty = true
			}
			if tg.Name == "scan" && in.Source == "generated" {
				if n, ok := in.Args[1].(string); !ok || n == "" {
					t.Fatal(in)
				}
			}
		}
		if !empty {
			t.Fatalf("%s lost explicit or guarded empty input", tg.Name)
		}
	}
}

func TestJSTypeScriptReExportRespectsEmittedSource(t *testing.T) {
	if err := exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run(); err != nil {
		t.Skip("Node with TS support required")
	}
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"index.mts":      "export { quote } from './fees.mjs';",
		"fees.mjs":       "export function quote(value){return value+1}",
		"fees.mts":       "export function quote(value:string){return value.trim()}",
		"index.test.mts": "import {quote} from './index.mts'; quote(932);",
	})
	targets, err := jsTargets(ctx, root, "index.mts", []int{1})
	if err != nil || len(targets) != 1 || len(targets[0].Inputs) != 1 {
		t.Fatal(targets, err)
	}
	test := targets[0].Inputs[0]
	if test.Source != "test" || encode(test.Args) != "[932]" {
		t.Fatal(test)
	}
	out, err := jsRun(ctx, root, targets[0], []Input{test})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "933" {
		t.Fatal(out, err)
	}
}
