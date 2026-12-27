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
