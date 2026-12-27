package prove

import (
	"context"
	"strings"
	"testing"
)

func TestJSFallbackRequiresPairedCaller(t *testing.T) {
	requireJSInspector(t)
	const bundle = `const api = (function() {
 function check(n) {
   return n + 1
 }
 function total(n) { return check(n) }
 return {total, a(){},b(){},c(){},d(){},e(){},f(){},g(){},h(){}}
})()
module.exports = api`
	for _, tc := range []struct {
		name, src, other, path, caller string
		line                           int
		want                           bool
	}{
		{"UMD helper", bundle, strings.Replace(bundle, "n + 1", "1 + n", 1), "index.cjs", "total", 3, true},
		{"installed prototype", `const Item = require('./item')
const methods = Item.prototype
methods.price = function(n) {
 return this.count * n + 1
}`, `const Item = require('./item')
const methods = Item.prototype
methods.price = function(n) {
 return 1 + this.count * n
}`, "lib/attach.js", "default.prototype.price", 4, true},
		{"factory initialization", "function build(x){return n=>n+x}\nmodule.exports=build(1)", "function build(x){return n=>n+x}\nmodule.exports=build(2-1)", "index.cjs", "default", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			makeRoot := func(src string) string {
				return nodeFixture(t, map[string]string{tc.path: src, "lib/item.js": "module.exports = function Item(n){this.count=n}", "lib/entry.js": "require('./attach');module.exports = require('./item')"})
			}
			roots := [2]string{makeRoot(tc.src), makeRoot(tc.other)}
			edits := []Edit{{tc.path, tc.line, 1, tc.line, 1}}
			run := comparison{roots: roots, Report: &Report{Sources: map[string]int{}, Edits: edits}, frontiers: map[*Coverage]*frontier{}}
			var fallback jsFallback
			lookup := fallback.discovery(ctx, tc.path, false)
			var target Target
			err := run.discover(lookup, edits, roots, tc.path, func(tg Target) {
				fallback.remember(lookup, tc.path, tg)
				if tg.Name == tc.caller {
					target = tg
				}
			})
			if err != nil || !target.Indirect || len(target.Inputs) == 0 || len(run.Skipped) != 1 {
				t.Fatalf("initial discovery: %v, target %+v skipped %v", err, target, run.Skipped)
			}
			run.ctx = fallback.trace(ctx, roots, run.Report)
			if trace := jsCallerTrace(run.ctx, roots[0], Target{Path: target.Path, Name: "unrelated"}); trace != nil {
				t.Fatal("traced unrelated call")
			}
			target.Inputs = target.Inputs[:1]
			run.batch(target, &Coverage{Path: target.Path, Function: target.Name})
			via := lineCoverage(run.ctx)[0].VerifiedCaller
			if run.Compared != 1 || len(run.Changes) != 0 || (via != nil) != tc.want || (len(run.Skipped) == 0) != tc.want {
				t.Fatal(run.Compared, run.Skipped, via, run.Changes)
			}
			if via != nil && (via.Path != target.Path || via.Function != target.Name) {
				t.Fatal(via)
			}
		})
	}
}
