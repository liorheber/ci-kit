package prove

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestJSWorkerFailuresRemainErrors(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"exit.mjs":    "export function run() { process.exit(0) }",
		"missing.mjs": "import './absent.mjs'; export function run() {}",
		"missing.cjs": "require('./absent.cjs'); exports.run = () => 1",
		"broken.mjs":  "export function run( {",
		"verbose.mjs": "const e=new Error('untrusted'); e.code='ERR_MODULE_NOT_FOUND'; e.stack='x'.repeat(32000); e.detail='x'.repeat(12000); throw e",
	})
	for file, want := range map[string]error{"exit.mjs": errProbeExit, "missing.mjs": errModuleMissing, "missing.cjs": errModuleMissing, "broken.mjs": errSourceSyntax, "verbose.mjs": errModuleMissing} {
		_, err := jsRun(context.Background(), root, Target{Path: file, Name: "run"}, []Input{{Source: "generated"}})
		if !errors.Is(err, want) {
			t.Fatalf("lost execution error for %s: %v", file, err)
		}
	}
}

func TestJSSynchronousStallPreservesIndependentComparisons(t *testing.T) {
	base := nodeFixture(t, map[string]string{"units.mjs": "export const units = n => n"})
	head := nodeFixture(t, map[string]string{"units.mjs": `
let dirty = false;
export function units(n) {
  if (n === 47) {
    dirty = true;
    while (true) {}
  }
  return dirty ? null : n === 83 ? 101 : n;
}`})
	target := Target{Path: "units.mjs", Name: "units"}
	for i := 0; i < 96; i++ {
		target.Inputs = append(target.Inputs, Input{Args: []any{i}, Source: "generated"})
	}
	run := comparison{
		ctx: context.Background(), roots: [2]string{base, head},
		Report: &Report{Sources: map[string]int{}},
	}
	coverage := Coverage{Path: target.Path, Function: target.Name}
	pending := run.batch(target, &coverage)
	if len(pending) != 0 || run.Compared != 95 || len(run.Changes) != 1 ||
		encode(run.Changes[0].Before.Value) != "83" || encode(run.Changes[0].After.Value) != "101" {
		t.Fatalf("lost comparisons or reused stalled state: compared %d, pending %d, changes %+v", run.Compared, len(pending), run.Changes)
	}
	if len(run.Skipped) != 1 || run.Skipped[0].Reason != "js_timeout" || run.Skipped[0].Count != 1 || !run.incomplete() {
		t.Fatalf("a stalled call must leave coverage incomplete: %+v", run.Skipped)
	}
}

func TestJSSynchronousStallStopsSequence(t *testing.T) {
	root := nodeFixture(t, map[string]string{"events.cjs": `
exports.begin = function* () { yield 1; while (true) {} };
exports.finish = () => require("fs").writeFileSync("unexpected", "");
`})
	observed, err := jsRun(context.Background(), root, Target{Path: "events.cjs", Name: "finish"}, []Input{
		{Step: "begin", Args: []any{}, Source: "generated"},
		{Args: []any{}, Source: "chosen"},
	})
	if err != nil || len(observed) != 2 || observed[0].Kind != "timeout" || observed[1].Kind != "timeout" {
		t.Fatalf("incomplete sequence: %+v err %v", observed, err)
	}
	if _, err := os.Stat(filepath.Join(root, "unexpected")); !os.IsNotExist(err) {
		t.Fatalf("sequence resumed after a stalled setup: %v", err)
	}
}

func TestJSCountdownGuesses(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"loops.mjs": `export function repeat(times) { let x = 0; while (times /* steps */ --) x++; return x === 7 ? 999999999 : x }
export function prefix(n) { while (--n) {} return n }
export function guarded(count) { if (count < 0 || !Number.isInteger(count)) return 0; while (count--) {} }
export function ordinary(count) { return "while (count--)" }
export function compared(count) { while (count-- > 0) {} }
`,
		"loops.test.mjs": "import {repeat} from './loops.mjs'; repeat(-3)",
	})
	targets, err := jsTargets(context.Background(), root, "loops.mjs", []int{1, 2, 3, 4, 5})
	if err != nil || len(targets) != 5 {
		t.Fatalf("discovery: %v %v", targets, err)
	}
	for _, target := range targets {
		seen := map[string]string{}
		for _, in := range target.Inputs {
			seen[encode(in.Args[0])] = in.Source
			if in.Source != "generated" || (target.Name != "repeat" && target.Name != "prefix") {
				continue
			}
			n, ok := in.Args[0].(json.Number)
			i, err := n.Int64()
			if !ok || err != nil || i < 0 || i > 1024 || (target.Name == "prefix" && i == 0) {
				t.Fatalf("%s generated unsafe countdown %v", target.Name, in.Args)
			}
		}
		switch target.Name {
		case "repeat":
			if seen["-3"] != "test" || seen["0"] != "generated" || seen["7"] != "generated" {
				t.Fatalf("lost test or boundary values: %v", seen)
			}
		case "prefix":
			if seen["1"] != "generated" {
				t.Fatalf("lost prefix boundary: %v", seen)
			}
		default:
			if seen["-1"] != "generated" || seen["0.5"] != "generated" {
				t.Fatalf("overconstrained %s: %v", target.Name, seen)
			}
		}
	}
}

func TestJSCountdownThroughLocalDefaults(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"defaults.mjs": `export function ternary(items, limit) { let left = limit == null ? items.length : limit; while (left--) {} }
export function reversed(items, limit) { var x = 0, length = (undefined !== limit) ? limit : items.length; while (length--) x++ }
export function chain(items, limit) { const n = limit ?? items.length; let left = n; while (--left) {} }
export function truthy(items, limit) { let left = limit ? limit : items.length; while (left--) {} }
export function guarded(items, limit) { let left = limit ?? items.length; if (left < 0) return; while (left--) {} }
export function rounded(items, limit) { let left = Math.abs(Math.floor(limit)); while (left--) {} }
export function checked(items, limit) { let left = limit > 0 ? limit : items.length; while (left--) {} }
export function reassigned(items, limit) { let left = limit; left = items.length; while (left--) {} }
`,
		"defaults.test.mjs": "import {ternary} from './defaults.mjs'; ternary([], -3)",
	})
	targets, err := jsTargets(context.Background(), root, "defaults.mjs", []int{1, 2, 3, 4, 5, 6, 7, 8})
	if err != nil || len(targets) != 8 {
		t.Fatalf("discovery: %v %v", targets, err)
	}
	for _, target := range targets {
		seen := map[string]string{}
		for _, in := range target.Inputs {
			if _, ok := in.Args[0].([]any); !ok {
				t.Fatalf("%s constrained the length source: %+v", target.Name, in)
			}
			seen[encode(in.Args[1])] = in.Source
		}
		switch target.Name {
		case "ternary", "reversed", "chain", "truthy":
			if seen["-1"] != "" || seen["0.5"] != "" || seen["1"] != "generated" ||
				(seen["0"] == "generated") != (target.Name != "chain") ||
				(target.Name == "ternary" && seen["-3"] != "test") {
				t.Fatalf("invalid countdown values for %s: %v", target.Name, seen)
			}
		default:
			if seen["-1"] != "generated" || seen["0.5"] != "generated" {
				t.Fatalf("overconstrained %s: %v", target.Name, seen)
			}
		}
	}
}
