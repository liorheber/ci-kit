package prove

import (
	"context"
	"strings"
	"testing"
)

func TestJSExplorePackageCalls(t *testing.T) {
	requireJSInspector(t)
	for _, tc := range []struct {
		name, path, caller, fn, args string
		line                         int
		files                        map[string]string
	}{
		{"esm barrel", "src/rules/rate.mjs", "public/api.mjs", "price", "[1]", 3, map[string]string{
			"package.json": `{"exports":{".":{"import":"./public/api.mjs"}}}`,
			"src/rules/rate.mjs": `const hidden = {
  get rate() {
    return 5 + 1
  }
}
export default hidden`,
			"src/index.mjs": `export {default as fees} from './rules/rate.mjs'`,
			"public/api.mjs": `import {fees as table} from '../src/index.mjs'
export function price(n) {return n * table.rate}
export function unrelated(n) { return n * 99 }`,
		}},
		{"installed prototype", "lib/attach.js", "lib/meter.js", "default.prototype.price", "[[1],1]", 4, map[string]string{
			"lib/core.js": `module.exports = function Meter(n) { this.multiplier = n }`,
			"lib/attach.js": `const Meter = require('./core')
const operations = Meter.prototype
operations.price = function(n) {
  return n * this.multiplier + 1
}`,
			"lib/meter.js": `require('./attach'); module.exports = require('./core')`,
		}},
		{"private factory", "entry.cjs", "entry.cjs", "price", "[1]", 3, map[string]string{
			"entry.cjs": `const library = (function(){
  function rate(n) {
    return n + 1
  }
  function total(n) {return rate(n)}
  return {price(n){return total(n)},a(){},b(){},c(){},d(){},e(){},f(){},g(){},h(){}}
})()
module.exports = library`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orig := tc.files[tc.path]
			base := nodeFixture(t, tc.files)
			tc.files[tc.path] = strings.Replace(orig, "+ 1", "+ 2 - 1", 1)
			roots := [2]string{base, nodeFixture(t, tc.files)}
			edits := []Edit{{tc.path, tc.line, 1, tc.line, 1}}
			if ts, err := jsTargets(context.Background(), base, tc.path, []int{tc.line}); err != nil || len(ts) != 0 {
				t.Fatalf("unexpected plain targets %d, %v", len(ts), err)
			}
			ctx := withLineTrace(context.Background(), roots, edits, true)
			run := comparison{ctx: ctx, roots: roots, Report: &Report{Sources: map[string]int{}}, options: Options{Explore: true}, frontiers: map[*Coverage]*frontier{}}
			var candidate Target
			err := run.discover(ctx, edits, roots, tc.path, func(tg Target) {
				if !tg.Indirect || tg.Path != tc.caller || tg.Name != tc.fn {
					t.Fatalf("unexpected target %s %s (%v)", tg.Path, tg.Name, tg.Indirect)
				}
				candidate = tg
			})
			if err != nil || candidate.Name == "" || len(run.Skipped) != 1 || run.Skipped[0].Reason != "indirect_exports_only" {
				t.Fatal(err, candidate.Name, run.Skipped)
			}
			for _, in := range candidate.Inputs {
				if encode(in.Args) == tc.args {
					candidate.Inputs = []Input{in}
					break
				}
			}
			if len(candidate.Inputs) != 1 {
				t.Fatal("no usable example", len(candidate.Inputs))
			}
			run.batch(candidate, &Coverage{Path: tc.caller, Function: tc.fn})
			via := lineCoverage(ctx)[0].VerifiedCaller
			if len(run.Skipped) != 0 || run.Compared != 1 || via == nil || via.Path != tc.caller || via.Function != tc.fn {
				t.Fatal(run.Skipped, run.Compared, lineCoverage(ctx))
			}
		})
	}
}

func TestJSPackageRequiresRealCall(t *testing.T) {
	requireJSInspector(t)
	const rules = `const state = {
  get fee() {
    return 5 + 1
  }
}
export default state`
	const api = `import settings from './rules.mjs'
export function total(enabled) {
  if (enabled) return settings.fee
  return 6
}`
	// Each revision can exercise the getter and both calls return 6, but
	// neither input exercises it in both revisions.
	roots := [2]string{
		nodeFixture(t, map[string]string{"rules.mjs": rules, "api.mjs": api}),
		nodeFixture(t, map[string]string{
			"rules.mjs": strings.Replace(rules, "5 + 1", "1 + 5", 1),
			"api.mjs":   strings.Replace(api, "if (enabled)", "if (!enabled)", 1),
		}),
	}
	edits := []Edit{{"rules.mjs", 3, 1, 3, 1}}
	ctx := withLineTrace(context.Background(), roots, edits, true)
	run := comparison{ctx: ctx, roots: roots, Report: &Report{Sources: map[string]int{}}, options: Options{Explore: true}, frontiers: map[*Coverage]*frontier{}}
	var target Target
	err := run.discover(ctx, edits, roots, "rules.mjs", func(tg Target) { target = tg })
	if err != nil || target.Name != "total" || !target.Indirect {
		t.Fatal(err, target)
	}
	target.Inputs = []Input{{Args: []any{false}, Source: "generated"}, {Args: []any{true}, Source: "generated"}}
	run.batch(target, &Coverage{Path: target.Path, Function: target.Name})
	coverage := lineCoverage(ctx)[0]
	if run.Compared != 2 || len(coverage.Base) != 1 || len(coverage.Head) != 1 || len(run.Skipped) != 1 ||
		run.Skipped[0].Reason != "indirect_exports_only" || coverage.VerifiedCaller != nil {
		t.Fatal(run.Skipped, coverage)
	}
}

func TestJSPackageExcludesUnrelatedRoutes(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"package.json": `{"exports":{".":"./outer.mjs","./test":"./test.mjs","./nested":"./nested/index.mjs"}}`,
		"lib/hidden.mjs": `export default {get value(){
  return 3
}}`,
		"test.mjs":            `import x from './lib/hidden.mjs'; export const test=()=>x.value`,
		"outer.mjs":           `const hint = "import x from './lib/hidden.mjs'"; export const show=()=>hint`,
		"nested/package.json": `{}`,
		"nested/index.mjs":    `import item from '../lib/hidden.mjs'; export const use=()=>item.value`,
		"lib/hidden.spec.mjs": `import x from './hidden.mjs'; export const test=()=>x.value`,
		"lib/notes.js": `// require('./hidden.mjs')
exports.read=()=>1`,
	})
	ctx := withLineTrace(context.Background(), [2]string{root, ""}, []Edit{{"lib/hidden.mjs", 2, 1, 2, 1}}, true)
	ts, err := jsTargets(ctx, root, "lib/hidden.mjs", []int{2})
	if err != nil || len(ts) > 0 {
		t.Fatal(err, ts)
	}
}

func TestJSFactoryTraceRequiresVerifiedReceiver(t *testing.T) {
	requireJSInspector(t)
	const src = `function Scale(n) { this.n=n }
function create(n) {
  if (n === 0) return {}
  return new Scale(n)
}
create.api = Scale.prototype = {
  valueOf() { return this.n },
  add(n) {
    return this.n + n
  }
}
module.exports = create`
	root := nodeFixture(t, map[string]string{"entry.cjs": src})
	ctx := withLineTrace(context.Background(), [2]string{root, ""}, []Edit{{"entry.cjs", 1, 11, 1, 11}}, true)
	factory := func(value, arg any) Input {
		return Input{Typed: true, Args: []any{map[string]any{"$factory": []any{value}}, arg}}
	}
	out, err := jsRun(ctx, root, Target{Path: "entry.cjs", Name: "api.add"}, []Input{
		factory(2, 4), factory(0, 4), factory(2, map[string]any{"$callback": "args"}), factory([]any{1}, 4),
	})
	if err != nil || len(out) != 4 || encode(out[0].lines) != "[[0,9]]" || encode(out[0].Value) != "6" || out[1].Kind != "unsupported" {
		t.Fatal(err, out)
	}
	for _, r := range out[1:] {
		if len(r.lines) != 0 {
			t.Fatal("unexpected hits", r.lines)
		}
	}
}
