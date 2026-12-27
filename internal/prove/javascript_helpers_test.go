package prove

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func checkJSBoundary(t *testing.T, file, src string, line int, name, args string, indirect bool) {
	t.Helper()
	root := nodeFixture(t, map[string]string{file: src})
	ctx := context.Background()
	targets, err := jsTargets(ctx, root, file, []int{line})
	if err != nil || len(targets) != 1 || targets[0].Name != name || targets[0].Indirect != indirect {
		var got []string
		for _, target := range targets {
			got = append(got, target.Name)
		}
		t.Fatalf("expected only %s (indirect=%t), got %v, err=%v", name, indirect, got, err)
	}
	for _, input := range targets[0].Inputs {
		if encode(input.Args) != args {
			continue
		}
		got, err := jsRun(ctx, root, targets[0], []Input{input})
		if err != nil || len(got) != 1 || got[0].Kind != "return" || got[0].Value != true {
			t.Fatalf("%s%s: %+v %v", name, args, got, err)
		}
		return
	}
	t.Fatalf("missing %s%s", name, args)
}

func TestJSClassScopedHelpers(t *testing.T) {
	const src = `export class Pricing {
  #limit = 731;
  #test(n) { return n >= this.#limit }
  #apply(n) { return this.#test(n) }
  accepts(n) { return this.#apply(n) }
  static accepts(n) { return n > 8 }
  example() { return "this.#test(n)" }
}
export class Other {
  #test(n) { return false }
  accepts(n) { return this.#test(n) }
}`
	checkJSBoundary(t, "pricing.mjs", src, 2, "Pricing.prototype.accepts", "[[],731]", false)
	checkJSBoundary(t, "pricing.mjs", strings.Replace(src, "n >= this.#limit", "n >= 743", 1), 3, "Pricing.prototype.accepts", "[[],743]", false)
}

func TestJSPrivateStaticHelper(t *testing.T) {
	const src = `module.exports = class Shipping {
  static #eligible(n) {
    return n >= 413;
  }
  static check(n) { return Shipping.#eligible(n) }
  other(n) { return n > 8 }
}`
	checkJSBoundary(t, "shipping.cjs", src, 3, "default.check", "[413]", false)
}

func TestJSHelperShadowedByParameter(t *testing.T) {
	const src = `const limit = 971;
export const accepts = n => n >= limit;
export function echo(limit) { return limit }
export const map = limit => limit;
export class Other { limit(n) { return n } }`
	checkJSBoundary(t, "limits.mjs", src, 1, "accepts", "[971]", false)
}

func TestJSTypedHelpers(t *testing.T) {
	if err := exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run(); err != nil {
		t.Skip("Node with TS support required")
	}
	const src = `export class Pricing {
  #eligible(n: number): boolean { return n >= 315; }
  accepts(n: number) { return this.#eligible(n) }
  unrelated(n: number) { return n + 1 }
}`
	checkJSBoundary(t, "pricing.mts", src, 2, "Pricing.accepts", "[315]", false)
	const bound = `const eligible = (fee: number, n: number): boolean => n >= 783;
export const accepts = eligible.bind(null, 10);
`
	checkJSBoundary(t, "shipping.mts", bound, 1, "accepts", "[783]", true)
}

func TestJSBoundUnknownTypeRemainsUncovered(t *testing.T) {
	if err := exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run(); err != nil {
		t.Skip("Node with TS support required")
	}
	root := nodeFixture(t, map[string]string{"shipping.mts": `const select = (x: number, v: Unknown) => v.use(x);
export const lookup = select.bind(null, 3);
export function unrelated(n: number) { return n + 1 }`})
	ts, err := jsTargets(context.Background(), root, "shipping.mts", []int{1})
	if err != nil || len(ts) != 1 || ts[0].Name != "lookup" || !ts[0].Indirect || len(ts[0].Inputs) != 0 {
		t.Fatal(ts, err)
	}
}

func TestJSESMRecordingLimits(t *testing.T) {
	if err := exec.Command("node", "-e", "if (!require('node:module').registerHooks) process.exit(1)").Run(); err != nil {
		t.Skip("requires Node with synchronous hooks")
	}
	root := nodeFixture(t, map[string]string{
		"shared.mjs": `if (globalThis.used) throw Error('duplicate module');
globalThis.used = true;
export const key = 13;`,
		"huge.mjs": strings.Repeat(" ", 256<<10) + "export function skip(v) { return v }",
		"api.mjs": `import {key} from './shared.mjs';
export function take(input) { return input + key }
export let read = () => 55;
export { read as default };
export const other = "export default function fake() {}";
`,
		"record.mjs": `import {key} from './shared.mjs';
import {skip} from './huge.mjs';
import read, {take} from './api.mjs';
if (skip(key)!==13 || read()!==55 || take(4)!==17) throw Error();
take(4);
take(5);
take(Symbol.for('bad').description + 'x'.repeat(4096));`,
	})
	req := []byte(`{"path":"record.mjs","files":["api.mjs","huge.mjs"],"limit":1}`)
	out, err := runProcess(context.Background(), root, req, "node", "--eval", nodeRecorder)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Calls   []Case
		Skipped int
		Limited bool
	}
	if err := json.Unmarshal(out, &result); err != nil || !result.Limited || result.Skipped != 1 ||
		len(result.Calls) != 1 || result.Calls[0].Function != "take" || encode(result.Calls[0].Args) != "[4]" {
		t.Fatal(result, err)
	}
}
