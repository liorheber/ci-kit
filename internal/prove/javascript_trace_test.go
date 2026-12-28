package prove

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func requireJSInspector(t *testing.T) {
	t.Helper()
	if exec.Command("node", "-e", "require('node:inspector')").Run() != nil {
		t.Skip("Node inspector unavailable")
	}
}

func TestJSExactTrace(t *testing.T) {
	requireJSInspector(t)
	const src = `const initial = 10;
function cost(x) {
  if (x === 2) return 5;
  // Non-executable line.
  if (x > 2) {
    return x * initial;
  }
  return x ? 1 : 0;
}
export const price = cost.bind(null);`
	roots := [2]string{nodeFixture(t, map[string]string{"lib.mjs": src}), nodeFixture(t, map[string]string{"lib.mjs": "\n" + src})}
	ctx := withLineTrace(context.Background(), roots, []Edit{{"mixed.py", 1, 1, 1, 1}, {"lib.mjs", 1, 10, 2, 10}}, true)
	target := Target{Path: "lib.mjs", Name: "price"}
	inputs := []Input{{Args: []any{1}}, {Args: []any{3}}, {Args: []any{2}}, {Args: []any{2}}}
	got, reason := pair(ctx, roots, target, inputs)
	if reason != "" {
		t.Fatal(reason)
	}
	for side, results := range got {
		for i, r := range results {
			if r.Kind != "return" || strings.Contains(encode(r), "lines") {
				t.Fatal(i, encode(r))
			}
			hits := map[int]bool{}
			for _, hit := range r.lines {
				if hit[0] != 1 {
					t.Fatal("mixed index", hit)
				}
				hits[hit[1]-side] = true
			}
			if hits[1] || hits[4] || hits[8] || hits[10] || hits[3] != (i >= 2) || hits[6] != (i == 1) {
				t.Errorf("side %d input %d: hits %v", side, i, r.lines)
			}
		}
	}
	for _, off := range []context.Context{withoutLineTrace(ctx), withLineTrace(context.Background(), roots, []Edit{{"lib.mjs", 1, 10, 1, 10}}, false)} {
		out, err := jsRun(off, roots[0], target, inputs)
		if err != nil || len(out) != len(inputs) {
			t.Fatal(err, out)
		}
		for i, r := range out {
			if len(r.lines) != 0 || encode(r) != encode(got[0][i]) {
				t.Fatal(i, r)
			}
		}
	}
}

func TestJSIndirectCommonJSTrace(t *testing.T) {
	requireJSInspector(t)
	root := nodeFixture(t, map[string]string{
		"api.cjs": `const {charges} = require('./lib file.cjs')
 exports.bill = n => charges(n)`,
		"lib file.cjs": `function sum(n) {
  let total = 0
  for (let i=0;i<n;i++) {
    total += i
  }
  return total
}
exports.charges = sum.bind(null)`})
	ctx := withLineTrace(context.Background(), [2]string{root, ""}, []Edit{{"lib file.cjs", 4, 1, 4, 1}}, true)
	got, err := jsRun(ctx, root, Target{Path: "api.cjs", Name: "bill"}, []Input{{Args: []any{10000}, Source: "generated"}, {Args: []any{0}, Source: "generated"}, {Args: []any{5}, Source: "generated"}})
	if err != nil || len(got) != 3 || encode(got[0].lines) != "[[0,4]]" || len(got[1].lines) != 0 || encode(got[2].lines) != "[[0,4]]" {
		t.Fatal(err, got)
	}
}

func TestJSTraceRequiresSynchronousOriginalSource(t *testing.T) {
	requireJSInspector(t)
	const src = `export function price(n) {
  return n + 3
}`
	for _, tc := range []struct{ name, src, api string }{
		{"source_map", src + "\n//# sourceMappingURL=price.js.map", "return price(n)"},
		{"deferred", src, "return Promise.resolve(n).then(price)"},
		{"result_projection", src, "return {get cost(){return price(n)}}"},
		{"short_circuit", "export function price(n) {\n return n && 5\n}", "return price(n)"},
		{"rejected", "export function price(n) {\n throw TypeError('no')\n}", "return price(n)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := nodeFixture(t, map[string]string{
				"api.mjs":   "import {price} from './price.mjs'; export function call(n){" + tc.api + "}",
				"price.mjs": tc.src,
			})
			ctx := withLineTrace(context.Background(), [2]string{root, ""}, []Edit{{"price.mjs", 2, 1, 2, 1}}, true)
			out, err := jsRun(ctx, root, Target{Path: "api.mjs", Name: "call"}, []Input{{Args: []any{2}}})
			if err != nil || len(out) != 1 || len(out[0].lines) != 0 {
				t.Fatal(err, out)
			}
		})
	}
}

func TestJSNoTracingFromTypeScript(t *testing.T) {
	if exec.Command("node", "-e", "if (!process.features.typescript) process.exit(1)").Run() != nil {
		t.Skip("requires TS stripping")
	}
	root := nodeFixture(t, map[string]string{
		"price.mjs": "export function price(n){\n  return n+1\n}",
		"api.mts":   "import {price} from './price.mjs'; export function total(n:number) {return price(n)}",
	})
	ctx := withLineTrace(context.Background(), [2]string{root, ""}, []Edit{{"price.mjs", 2, 1, 2, 1}}, true)
	out, err := jsRun(ctx, root, Target{Path: "api.mts", Name: "total"}, []Input{{Args: []any{3}}})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "4" || len(out[0].lines) != 0 {
		t.Fatal(err, out)
	}
}
