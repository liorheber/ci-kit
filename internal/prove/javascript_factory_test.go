package prove

import (
	"context"
	"strings"
	"testing"
)

func TestJSFactoryReceiver(t *testing.T) {
	const src = `function Length(n) { this.units = n }
function units(n) { return new Length(n) }
units.ops = Length.prototype = {
  valueOf() { return this.units },
  shift(n) { this.units += n; return this }
}
function Plan(n) { this.units = n }
units.plan = n => new Plan(n)
Object.assign(units.plan.api = Plan.prototype, {
  toJSON() { return {total:this.units} },
  charge(n) { this.units += n; return true }
})
module.exports=units`
	roots := [2]string{
		nodeFixture(t, map[string]string{"units.cjs": src}),
		nodeFixture(t, map[string]string{"units.cjs": strings.ReplaceAll(src, "+= n", "-= n")}),
	}
	ctx := context.Background()
	targets, err := jsTargets(ctx, roots[0], "units.cjs", []int{5, 11})
	if err != nil || len(targets) != 2 {
		t.Fatal(err, encode(targets))
	}
	for _, tt := range targets {
		if len(tt.Inputs) == 0 || !tt.Inputs[0].Typed || encode(tt.Inputs[0].Args) != `[{"$factory":[1]},1]` {
			t.Fatalf("%s: %s", tt.Name, encode(tt.Inputs))
		}
		tt.Inputs = tt.Inputs[:1]
		report := Report{Sources: map[string]int{}}
		run := comparison{Report: &report, ctx: ctx, roots: roots}
		run.batch(tt, &Coverage{Path: tt.Path, Function: tt.Name})
		if len(report.Changes) != 1 {
			t.Fatal(encode(report))
		}
		c := report.Changes[0]
		switch tt.Name {
		case "ops.shift":
			if encode(c.Before.Value) != `{"$js":"valueOf","value":2}` || encode(c.After.Value) != `{"$js":"valueOf","value":0}` {
				t.Fatal(encode(c))
			}
		case "plan.api.charge":
			if c.Before.Value != true || c.After.Value != true || !strings.Contains(encode(c.Before.After), `"total":2`) || !strings.Contains(encode(c.After.After), `"total":0`) {
				t.Fatal(encode(c))
			}
		default:
			t.Fatal(tt.Name)
		}
		_, token, _ := strings.Cut(c.Replay, "--replay ")
		cases, err := loadCases(Options{Replay: token})
		if err != nil || len(cases) != 1 || !cases[0].Typed {
			t.Fatal(err, encode(cases))
		}
		again, reason := pair(ctx, roots, tt, []Input{cases[0].Input})
		if reason != "" || encode(again[0][0]) != encode(c.Before) || encode(again[1][0]) != encode(c.After) {
			t.Fatal(reason, encode(again))
		}
	}
}

func TestJSFactoryRejectsUnverifiedReceiver(t *testing.T) {
	root := nodeFixture(t, map[string]string{"product.mjs": `export function create() { return {good:true} }
create.api = { valueOf() { return true }, touch() { throw Error("wrong receiver") } }
class Trap { get valueOf() { return () => 5 } }
class Ref { valueOf() { return this } }
export function read(n) { return n ? new Trap() : new Ref() }`})
	ctx := context.Background()
	in := Input{Typed: true, Args: []any{map[string]any{"$factory": []any{}}}}
	out, err := jsRun(ctx, root, Target{Path: "product.mjs", Name: "create.api.touch"}, []Input{in})
	if err != nil || len(out) != 1 || out[0].Kind != "unsupported" {
		t.Fatal(err, encode(out))
	}
	out, err = jsRun(ctx, root, Target{Path: "product.mjs", Name: "read"}, []Input{in, {Args: []any{0}}, {Args: []any{1}}})
	if err != nil || len(out) != 3 || out[0].Kind != "invalid_fixture" || out[1].Kind != "unsupported" || out[2].Kind != "unsupported" {
		t.Fatal(err, encode(out))
	}
}

func TestJSFactoryOptionalTrailingParameters(t *testing.T) {
	root := nodeFixture(t, map[string]string{"size.cjs": `function Size(n) { this.n=n }
function size(value = Date.now(), options) {
  if (typeof value !== "number" || options !== undefined) throw new TypeError()
  return new Size(value)
}
size.api = Size.prototype = {
  valueOf() {return this.n},
  double() {this.n *= 2; return this}
}
module.exports=size`})
	ctx := context.Background()
	ts, err := jsTargets(ctx, root, "size.cjs", []int{8})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, encode(ts))
	}
	for _, in := range ts[0].Inputs {
		if in.Typed && strings.Contains(encode(in.Args), `"$factory":[]`) {
			t.Fatal("generated a clock-dependent default", encode(in))
		}
	}
	for _, in := range ts[0].Inputs {
		if in.Typed && encode(in.Args) == `[{"$factory":[1]}]` {
			out, err := jsRun(ctx, root, ts[0], []Input{in})
			if err != nil || len(out) != 1 || encode(out[0].Value) != `{"$js":"valueOf","value":2}` {
				t.Fatal(err, encode(out))
			}
			return
		}
	}
	t.Fatal(encode(ts))
}
