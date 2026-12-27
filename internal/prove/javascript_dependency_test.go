package prove

import (
	"context"
	"os/exec"
	"testing"
)

func TestTypeScriptLocalEnumDependency(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript || !require('node:module').registerHooks)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript hooks")
	}
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"package.json": `{"type":"module"}`,
		"prices.ts":    "import {Unit} from './types';\nexport function total(qty:number) { return qty * Unit.Box }",
		"types.ts":     "export enum Unit { Each=1, Box=12 }",
	})
	ts, err := jsTargets(ctx, root, "prices.ts", []int{2})
	if err != nil || len(ts) != 1 || ts[0].Name != "total" {
		t.Fatal(err, ts)
	}
	out, err := jsRun(ctx, root, ts[0], []Input{{Args: []any{4}}})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "48" {
		t.Fatal(err, out)
	}
}

func TestJSPairedRandomStream(t *testing.T) {
	const sample = "const initial = Math.random(); export function take() { return [initial, Math.random()] }"
	roots := [2]string{nodeFixture(t, map[string]string{"draw.mjs": sample}), nodeFixture(t, map[string]string{"draw.mjs": sample})}
	tgt := Target{Path: "draw.mjs", Name: "take"}
	inputs := []Input{{Args: []any{}, Source: "generated"}}
	seen := map[string]bool{}
	for seed := 0; seed < 3; seed++ {
		out, reason := pair(pairedContext(context.Background(), seed), roots, tgt, inputs)
		if reason != "" || out[0][0].Kind != "return" || encode(out[0]) != encode(out[1]) {
			t.Fatalf("%s %s", reason, encode(out))
		}
		key := encode(out[0])
		if seen[key] {
			t.Fatal("same output across seeds", key)
		}
		seen[key] = true
	}
}

func TestTransformedTSMethod(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript||!require('node:module').registerHooks)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript hooks")
	}
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"units.ts": "export enum Unit { Each=1, Box=12 }",
		"price.ts": `import {Unit} from './units';
export class Order {
    constructor(private readonly amount: number) {}
    price(tax: number): number {
        return this.amount * Unit.Box + tax;
    }
    unrelated() { return 9; }
}`,
	})
	ts, err := jsTargets(ctx, root, "price.ts", []int{5})
	if err != nil || len(ts) != 1 || ts[0].Name != "Order.prototype.price" || len(ts[0].Inputs) == 0 {
		t.Fatal(err, encode(ts))
	}
	in := ts[0].Inputs[0]
	if encode(in.Args) != "[[1],1]" {
		t.Fatal(encode(in.Args))
	}
	out, err := jsRun(ctx, root, ts[0], []Input{in})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "13" {
		t.Fatal(err, out)
	}
}

func TestTransformedTSImportedProperties(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript||!require('node:module').registerHooks)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript hooks")
	}
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"models.ts": `type Amount = number;
export interface Record { count: Amount }
export type Unit = 'box' | 'piece'
throw Error('type-only import was evaluated')`,
		"price.ts": `import type { Record as Item, Unit } from './models.js';
type Amount = string;
export class Order {
    constructor(private readonly item: Item, private unit: Unit, private owner?: Unknown) {}
    price(info?: Unknown) {
        return this.item.count * (this.unit === 'box' ? 12 : 1);
    }
}`,
	})
	ts, err := jsTargets(ctx, root, "price.ts", []int{6})
	if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 || encode(ts[0].Inputs[0].Args) != `[[{"count":1},"box"]]` {
		t.Fatal(err, encode(ts))
	}
	out, err := jsRun(ctx, root, ts[0], ts[0].Inputs[:1])
	if err != nil || len(out) != 1 || encode(out[0].Value) != "12" {
		t.Fatal(err, out)
	}
}

func TestJSPrototypeGetterAndChain(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"meter.cjs": `function Meter() { this.count = 4 }
const methods = Meter.prototype
methods.read = function(n) {
  if (n == null) return this.count
  this.count = n
  return this
}
methods.measure = function() { return this.read() }
methods.total = function() { return this.measure() * 2 }
methods.cycle = function() { return this.cycle() }
Object.defineProperty(methods,'trap',{get(){throw Error('getter')}})
module.exports = Meter`,
	})
	ts, err := jsTargets(ctx, root, "meter.cjs", []int{4})
	if err != nil || len(ts) != 3 {
		t.Fatal(err, encode(ts))
	}
	want := map[string]string{"default.prototype.read": "4", "default.prototype.measure": "4", "default.prototype.total": "8"}
	for _, tg := range ts {
		for _, in := range tg.Inputs {
			if encode(in.Args) != "[[]]" {
				continue
			}
			out, err := jsRun(ctx, root, tg, []Input{in})
			if err != nil || len(out) != 1 || encode(out[0].Value) != want[tg.Name] {
				t.Fatal(err, tg.Name, out)
			}
			delete(want, tg.Name)
			break
		}
	}
	if len(want) > 0 {
		t.Fatal(want)
	}
}

func TestTransformedTSConstructorDefault(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript||!require('node:module').registerHooks)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript hooks")
	}
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"parent.ts": "export class Parent { readonly count = 2 }",
		"child.ts": `import { Parent } from './parent';
interface Options {
  /** public size */
  count: number // required
}
export class Child extends Parent {
    constructor(private item: Options | Parent, private source: Parent | null, flag = true) {
      super()
      if (!flag) throw Error()
    }
    total() {
        return this.item.count + (this.source ?? this).count;
    }
}`,
	})
	ts, err := jsTargets(ctx, root, "child.ts", []int{12})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, encode(ts))
	}
	for _, in := range ts[0].Inputs {
		if encode(in.Args) != `[[{"count":1},null]]` {
			continue
		}
		out, err := jsRun(ctx, root, ts[0], []Input{in})
		if err != nil || len(out) != 1 || encode(out[0].Value) != "3" {
			t.Fatal(err, out)
		}
		return
	}
	t.Fatal("missing omitted constructor argument", encode(ts))
}

func TestTypeScriptErasedSiblingImport(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript||!require('node:module').registerHooks)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript hooks")
	}
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"package.json": `{"type":"module"}`,
		"models.ts": `export interface Record { count: number }
export type Unit = 'box' | 'piece'
export const price = 7
globalThis.loaded = true`,
		"price.ts": `import { Record as Item, price, Unit } from './models.js';
export function total(item: Item, unit: Unit) { return globalThis.loaded && item.count * (unit === 'box' ? price : 1); }`,
		"invalid.ts": `import { Record } from './models.js';
export function total(item: Record) { return Record; }`,
	})
	ts, err := jsTargets(ctx, root, "price.ts", []int{2})
	if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 {
		t.Fatal(err, encode(ts))
	}
	out, err := jsRun(ctx, root, ts[0], ts[0].Inputs[:1])
	if err != nil || len(out) != 1 || encode(out[0].Value) != "7" {
		t.Fatal(err, out)
	}
	if _, err := jsTargets(ctx, root, "invalid.ts", []int{2}); err == nil {
		t.Fatal("erased a runtime dependency")
	}
}

func TestJSReturnedInstanceSerialization(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"meter.mjs": `class Meter {
  #count = 4
  add(n) { this.#count += n; return this }
  get internal() { throw Error('private') }
  toJSON(key) { return {count:this.#count, key} }
}
class Trap { get toJSON() { return () => 5 } }
class Cycle { toJSON() { return {self:this} } }
export function add(n) {
  return n === 0 ? new Trap() : n === 1 ? new Cycle() : new Meter().add(n)
}`,
	})
	out, err := jsRun(ctx, root, Target{Path: "meter.mjs", Name: "add"}, []Input{{Args: []any{2}}, {Args: []any{0}}, {Args: []any{1}}})
	if err != nil || len(out) != 3 || encode(out[0].Value) != `{"$js":"toJSON","value":{"count":6,"key":""}}` || out[1].Kind != "unsupported" || out[2].Kind != "unsupported" {
		t.Fatal(err, out)
	}
}

func TestJSPackageSubpathExtensions(t *testing.T) {
	if err := exec.Command("node", "-e", "if (!require('node:module').register) process.exit(1)").Run(); err != nil {
		t.Skip("module.register required")
	}
	ctx := context.Background()
	enabled := context.WithValue(ctx, jsResolveKey{}, true)
	root := nodeFixture(t, map[string]string{
		"main.mjs":                             "import a from 'plain/part'; import b from '@group/lib/sub/name';\nexport function price(n){return a+b+n}",
		"denied.mjs":                           "import c from 'private/part'; export function price(n){return n+c}",
		"node_modules/plain/package.json":      `{"type":"module"}`,
		"node_modules/plain/part.js":           "export default 1",
		"node_modules/@group/lib/package.json": `{"type":"module"}`,
		"node_modules/@group/lib/sub/name.js":  "export default 2",
		"node_modules/private/package.json":    `{"type":"module","exports":{"./part.js":"./part.js"}}`,
		"node_modules/private/part.js":         "export default 4",
	})
	if _, err := jsTargets(ctx, root, "main.mjs", []int{2}); err == nil {
		t.Fatal("unexpected implicit fallback")
	}
	if _, err := jsTargets(enabled, root, "denied.mjs", []int{1}); err == nil {
		t.Fatal("exports restrictions ignored")
	}
	ts, err := jsTargets(enabled, root, "main.mjs", []int{2})
	if err != nil || len(ts) != 1 {
		t.Fatal(ts, err)
	}
	out, err := jsRun(enabled, root, ts[0], []Input{{Args: []any{6}}})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "9" {
		t.Fatal(out, err)
	}
}

func TestTransformedTSFreeFunctions(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript||!require('node:module').registerHooks)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript hooks")
	}
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{"price.ts": `export enum Method { Ground=5, Air=10 }
export function cost(n: number): number {
  return n >= 42 ? Method.Ground : Method.Air;
}
export function untouched(n: number) { return n }
export const extra = (n: number) => {
  return n > 42 ? Method.Ground : Method.Air;
}`})
	ts, err := jsTargets(ctx, root, "price.ts", []int{3, 7})
	if err != nil || len(ts) != 2 {
		t.Fatal(err, encode(ts))
	}
	want := map[string]string{"cost": "5", "extra": "10"}
	for _, target := range ts {
		for _, input := range target.Inputs {
			if encode(input.Args) != "[42]" {
				continue
			}
			out, err := jsRun(ctx, root, target, []Input{input})
			if err != nil || len(out) != 1 || encode(out[0].Value) != want[target.Name] {
				t.Fatal(err, encode(out))
			}
			delete(want, target.Name)
			break
		}
	}
	if len(want) > 0 {
		t.Fatal(want, encode(ts))
	}
}

func TestTSOptInErasedPackageType(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript||!require('node:module').registerHooks)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript hooks")
	}
	root := nodeFixture(t, map[string]string{
		"package.json":                    `{"type":"module"}`,
		"node_modules/units/package.json": `{"type":"module","exports":"./index.js"}`,
		"node_modules/units/index.js":     `globalThis.loads=(globalThis.loads??0)+1; export const unit=4`,
		"cart.ts": `import {Amount as Cost, unit} from 'units'
export function fee(n: number) {const v: Cost=n; return v*unit+globalThis.loads}`,
		"broken.ts": `import {Amount} from 'units'
export function missing(n: Amount) {return Amount}`,
		"comment.ts": `import {Amount} from 'units'
// const x: Amount
export function other(n: number) {return n}`,
		"types.ts": `export interface Price { cost: number }
export const rate = 3`,
		"index.ts": `export * from "./types.ts"`,
		"generic.ts": `import {
  Price,
  rate
} from "./index.ts"
interface Cost extends Price {}
export function total<T extends Price>(x: T) {return x.cost * rate}`,
		"pair.ts": `import {Price, rate} from "./index.ts"
type Pair<T,U> = {left:T, right:U}
export function cost(n: number) { return ({left:n, right:{cost:n}} as Pair<number, Price>).left * rate }`,
		"unused.ts": `import {Unknown as Other} from "./index.ts"
export function test(n: number) {return n}`,
		"class.ts": `import {Price} from "./index.ts"
export class Offer extends Price { cost() {return 0} }`,
		"missing.ts": `import {Amount} from 'no-module'
export function absent(n: Amount) {return 3}`,
	})
	ctx := context.Background()
	if _, err := jsTargets(ctx, root, "cart.ts", []int{2}); err == nil {
		t.Fatal("package import altered without --resolve-js")
	}
	ctx = context.WithValue(ctx, jsResolveKey{}, true)
	ts, err := jsTargets(ctx, root, "cart.ts", []int{2})
	if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 {
		t.Fatal(err, encode(ts))
	}
	out, err := jsRun(ctx, root, ts[0], []Input{{Args: []any{3}}})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "13" {
		t.Fatal(err, encode(out))
	}
	out, err = jsRun(ctx, root, Target{Path: "generic.ts", Name: "total"}, []Input{{Args: []any{map[string]any{"cost": 4}}}})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "12" {
		t.Fatal(err, encode(out))
	}
	out, err = jsRun(ctx, root, Target{Path: "pair.ts", Name: "cost"}, []Input{{Args: []any{4}}})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "12" {
		t.Fatal(err, encode(out))
	}
	for _, file := range []string{"broken.ts", "missing.ts", "comment.ts", "class.ts", "unused.ts"} {
		if _, err := jsTargets(ctx, root, file, []int{2}); err == nil {
			t.Fatal("missing runtime import erased", file)
		}
	}
}
