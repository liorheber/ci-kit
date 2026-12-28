package prove

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestJSExportedInstanceBoundaries(t *testing.T) {
	checkJSBoundary(t, "cost.mjs", `class Tax {
  #deduction;
  constructor(n) { this.#deduction = n }
  #cap(amount) { return amount >= 129 + this.#deduction }
  eligible(amount) { return this.#cap(amount) }
  other(amount) { return false }
}
export const city = new Tax(1)`, 4, "city.eligible", "[130]", false)
	checkJSBoundary(t, "weight.cjs", `function Scale() { this.cut = 1 }
Scale.prototype.heavy = function(n) { return n >= 973 + this.cut }
module.exports = new Scale()`, 2, "heavy", "[974]", false)
}

func TestJSExportedInstanceReplay(t *testing.T) {
	const src = `function Meter(units) {this.units=units}
Meter.prototype.read = function(n) { return this.units + n }
Meter.prototype.skip = function(n) {return 34}
const meter = new Meter(9)
Object.defineProperty(meter,'skip',{get(){throw Error("do not call")}})
Object.defineProperty(Meter.prototype,'danger',{get(){throw Error("do not call")}})
module.exports = {meter}`
	roots := [2]string{nodeFixture(t, map[string]string{"meter.cjs": src}), nodeFixture(t, map[string]string{"meter.cjs": strings.Replace(src, "+ n", "- n", 1)})}
	ctx := context.Background()
	targets, err := jsTargets(ctx, roots[0], "meter.cjs", []int{2, 3})
	if err != nil || len(targets) != 1 || targets[0].Name != "meter.read" || targets[0].Indirect || len(targets[0].Inputs) == 0 {
		t.Fatal(err, encode(targets))
	}
	target := targets[0]
	target.Inputs = target.Inputs[:1]
	report := Report{Sources: map[string]int{}}
	run := comparison{Report: &report, ctx: ctx, roots: roots}
	run.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	if len(report.Changes) != 1 {
		t.Fatal(encode(report))
	}
	change := report.Changes[0]
	if encode(change.Before.Value) != "10" || encode(change.After.Value) != "8" {
		t.Fatal(encode(change))
	}
	_, token, _ := strings.Cut(change.Replay, "--replay ")
	calls, err := loadCases(Options{Replay: token})
	if err != nil || len(calls) != 1 || calls[0].Function != target.Name {
		t.Fatal(err, encode(calls))
	}
	again, reason := pair(ctx, roots, target, []Input{calls[0].Input})
	if reason != "" || encode(again[0][0]) != encode(change.Before) || encode(again[1][0]) != encode(change.After) {
		t.Fatal(reason, encode(again))
	}
}

func TestJSExportedInstancePrototypeHelper(t *testing.T) {
	const src = `function Filter(){}
Filter.prototype.inner = function(n) { return n >= 157 }
Filter.prototype.outer = function(n) { return this.inner(n) }
Filter.prototype.plain = function(n) { return false }
module.exports = new Filter()`
	root := nodeFixture(t, map[string]string{"filter.cjs": src})
	targets, err := jsTargets(context.Background(), root, "filter.cjs", []int{2})
	if err != nil || len(targets) != 2 {
		t.Fatal(err, encode(targets))
	}
	for _, tt := range targets {
		if tt.Name != "inner" && tt.Name != "outer" || !strings.Contains(encode(tt.Inputs), `"args":[157]`) {
			t.Fatal(encode(tt))
		}
	}
}

func TestJSExportedInstanceTransformedTS(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript||!require('node:module').registerHooks)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript hooks")
	}
	checkJSBoundary(t, "service.ts", `class Service {
   constructor(private readonly quantity: number) {}
   accepts(n: number): boolean {
     return n + this.quantity >= 5;
   }
}
export const service = new Service(4)`, 4, "service.accepts", "[1]", false)
}
