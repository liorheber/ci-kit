package prove

import (
	"context"
	"testing"
)

func TestPythonTraceIndirectCalls(t *testing.T) {
	ctx, base := pythonFixture(t, map[string]string{
		"entry.py": "from lib.rules import charge\ndef order(n): return charge(n)\n",
		"lib/rules.py": `fee = 1
def charge(n):
    if n < 0:
        raise ValueError
    if n == 10:
        return 0
    return fee
`,
	})
	_, head := pythonFixture(t, map[string]string{
		"entry.py": "from lib.rules import charge\ndef order(n): return charge(n)\n",
		"lib/rules.py": `# shifted
fee = 2
def charge(n):
    if n < 0:
        raise ValueError
    if n == 10:
        return 0
    return fee
`,
	})
	roots := [2]string{base, head}
	ctx = withLineTrace(ctx, roots, []Edit{
		{"lib/rules.py", 1, 1, 1, 2},
		{"lib/rules.py", 4, 1, 5, 1},
		{"lib/rules.py", 6, 2, 7, 2},
		{"other.py", 1, 1, 1, 1},
	}, false)
	target := Target{Path: "entry.py", Name: "order"}
	results, reason := pair(ctx, roots, target, []Input{
		{Args: []any{-3}}, {Args: []any{10}}, {Args: []any{1}},
	})
	if reason != "" {
		t.Fatalf("could not compare: %s", reason)
	}
	// Lines must stay out of result equality, even across line shifts.
	if encode(results[0][1]) != encode(results[1][1]) || encode(results[0][1]) != `{"kind":"return","value":0}` {
		t.Fatalf("trace altered result: %s vs %s", encode(results[0][1]), encode(results[1][1]))
	}
	// Discard the first call as a baseline rejection. Importing the fee
	// constant and executing the rejected branch must leave no evidence.
	for _, i := range []int{2, 1, 1} {
		collectLineHits(ctx, results[0][i], results[1][i], false)
	}
	const want = `[{"path":"lib/rules.py","base":[6,7],"head":[7,8]},{"path":"other.py","base":[],"head":[]}]`
	if got := encode(lineCoverage(ctx)); got != want {
		t.Fatalf("observed %s, want %s", got, want)
	}
}

func TestPythonTraceGuards(t *testing.T) {
	roots := [2]string{"base", "head"}
	ctx := withLineTrace(context.Background(), roots, []Edit{{"example.ts", 1, 2, 1, 4}}, false)
	if lineCoverage(ctx) != nil {
		t.Fatal("unexpected Python trace on TypeScript edit")
	}
	ctx = withLineTrace(ctx, roots, []Edit{
		{"entry.py", 0, 0, 1, 3},
		{"entry.py", 3, 0, 7, 1},
	}, false)
	if lineTraceRequest(ctx, "base") != nil || lineTraceRequest(ctx, "other") != nil ||
		len(lineTraceRequest(ctx, "head")) != 1 {
		t.Fatal("pure insertion should trace head only")
	}
	bad := Outcome{lines: []LineHit{{-1, 2}, {1, 1}, {0, 0}, {0, 4}, {0, 8}, {0, 2}, {0, 7}}}
	collectLineHits(ctx, bad, bad, false)
	if got := encode(lineCoverage(ctx)); got != `[{"path":"entry.py","base":[],"head":[2,7]}]` {
		t.Fatalf("out of range hit accepted: %s", got)
	}
}

func TestPythonTraceSetupAndConfirmation(t *testing.T) {
	ctx, base := pythonFixture(t, map[string]string{"cfg.py": `rate = 0
def configure():
    global rate
    rate = 3
def cost():
    return rate
`})
	_, head := pythonFixture(t, map[string]string{"cfg.py": `rate = 0
def configure():
    global rate
    rate = 4
def cost():
    return rate
`})
	roots := [2]string{base, head}
	ctx = withLineTrace(ctx, roots, []Edit{{"cfg.py", 4, 1, 4, 1}}, false)
	c := Coverage{Path: "cfg.py", Function: "cost"}
	tgt := Target{Path: c.Path, Name: c.Function, Inputs: []Input{{
		Args: []any{}, Source: "chosen", Setup: []SetupCall{{Function: "configure", Args: []any{}}},
	}}}
	run := comparison{Report: &Report{Sources: map[string]int{}}, ctx: ctx, roots: roots}
	run.batch(tgt, &c)
	if run.Compared != 1 || len(run.Changes) != 1 {
		t.Fatalf("expected confirmed setup difference, got %s", encode(run.Report))
	}
	if got := encode(lineCoverage(ctx)); got != `[{"path":"cfg.py","base":[4],"head":[4]}]` {
		t.Fatalf("setup hit was lost: %s", got)
	}
}

func TestPythonTraceMustNotCreateFindings(t *testing.T) {
	const code = "import sys\ndef checking():\n    return sys.gettrace() is not None\n"
	ctx, base := pythonFixture(t, map[string]string{"inspect_state.py": code})
	_, head := pythonFixture(t, map[string]string{"inspect_state.py": "# comment\n" + code})
	roots := [2]string{base, head}
	ctx = withLineTrace(ctx, roots, []Edit{{"inspect_state.py", 0, 0, 1, 1}}, false)
	c := Coverage{Path: "inspect_state.py", Function: "checking"}
	run := comparison{Report: &Report{Sources: map[string]int{}}, ctx: ctx, roots: roots}
	run.batch(Target{Path: c.Path, Name: c.Function, Inputs: []Input{{Args: []any{}, Source: "chosen"}}}, &c)
	if len(run.Changes) > 0 {
		t.Fatalf("instrumentation alone triggered a finding: %s", encode(run.Changes))
	}
}

func TestTraceMixedLanguages(t *testing.T) {
	roots := [2]string{"base", "head"}
	edits := []Edit{{"entry.mjs", 3, 1, 4, 1}, {"model.py", 1, 1, 2, 1}, {"main.ts", 1, 2, 2, 3}}
	ctx := withLineTrace(context.Background(), roots, edits, false)
	if jsLineTraceRequest(ctx, "base") != nil || len(lineCoverage(ctx)) != 1 {
		t.Fatal(lineCoverage(ctx))
	}
	ctx = withLineTrace(context.Background(), roots, edits, true)
	js, py := jsLineTraceRequest(ctx, "head"), lineTraceRequest(ctx, "head")
	if len(js) != 2 || len(py) != 2 || js[0].Path != "entry.mjs" || py[1].Path != "model.py" || js[1].Path != "" || py[0].Path != "" {
		t.Fatal(js, py)
	}
	before := Outcome{lines: []LineHit{{0, 3}, {1, 1}}}
	after := Outcome{lines: []LineHit{{0, 4}, {1, 2}}}
	if !collectLineHits(ctx, before, after, true) || collectLineHits(ctx, before, after, true) {
		t.Fatal("bad novelty")
	}
	if got := encode(lineCoverage(ctx)); got != `[{"path":"entry.mjs","base":[3],"head":[4]},{"path":"model.py","base":[],"head":[]}]` {
		t.Fatal(got)
	}
	if !collectLineHits(ctx, before, after, false) || jsLineTraceRequest(withoutLineTrace(ctx), "base") != nil {
		t.Fatal("missing Python evidence or traced replay")
	}
}

func TestIndirectVerificationNeedsOneCompletePair(t *testing.T) {
	const original = `function internal(n) {
  const x = n * 2
  return x + 1
}
export function price(n) {return internal(n)}`
	const changed = `function internal(n) {
  const x = n + n
  return 1 + x
}
export function price(n) {return internal(n)}`
	roots := [2]string{nodeFixture(t, map[string]string{"pay.mjs": original}), nodeFixture(t, map[string]string{"pay.mjs": changed})}
	ctx := withLineTrace(context.Background(), roots, []Edit{{"pay.mjs", 2, 2, 2, 2}}, true)
	target := Target{Path: "pay.mjs", Name: "price"}
	run := comparison{Report: &Report{}, ctx: ctx, roots: roots, options: Options{Explore: true}}
	run.skip(target, "indirect_exports_only", 1)
	run.skip(target, "base_rejected", 1)
	input := Input{Args: []any{1}}
	part := Outcome{Kind: "return", Value: 3, lines: []LineHit{{0, 2}, {0, 2}, {0, 4}}}
	all := Outcome{Kind: "return", Value: 3, lines: []LineHit{{0, 2}, {0, 3}}}
	run.verifyCaller(target, input, part, all)
	run.verifyCaller(target, input, all, part)
	if len(run.Skipped) != 2 {
		t.Fatal("verified disjoint calls")
	}
	run.verifyCaller(target, input, all, all)
	if len(run.Skipped) != 1 || run.Skipped[0].Reason != "base_rejected" || lineCoverage(ctx)[0].VerifiedCaller == nil {
		t.Fatal(run.Skipped)
	}
	for _, edit := range []Edit{{"pay.mjs", 2, 0, 2, 2}, {"pay.mjs", 2, 2, 2, 2}} {
		run.ctx = withLineTrace(context.Background(), roots, []Edit{edit}, true)
		run.skip(target, "indirect_exports_only", 1)
		run.verifyCaller(target, Input{Args: []any{2}}, all, all)
		if len(run.Skipped) != 2 || lineCoverage(run.ctx)[0].VerifiedCaller != nil {
			t.Fatal("accepted missing or irreproducible evidence")
		}
	}
}

func TestIndirectVerificationScopesSharedReplay(t *testing.T) {
	const api = "export function read(n) { return n }"
	roots := [2]string{nodeFixture(t, map[string]string{"api.mjs": api}), nodeFixture(t, map[string]string{"api.mjs": api})}
	target := Target{Path: "api.mjs", Name: "read", Indirect: true}
	files := []string{"a.mjs", "unlinked.mjs", "partial.mjs", "b.mjs", "limit.mjs"}
	edits := []Edit{}
	var fallback jsFallback
	for _, file := range files {
		edits = append(edits, Edit{file, 1, 1, 1, 1})
		ctx := fallback.discovery(context.Background(), file, false)
		caller := target
		if file == "unlinked.mjs" {
			caller.Name = "another"
		}
		fallback.remember(ctx, file, caller)
	}
	for _, test := range []struct {
		name string
		arg  int
		want []string
	}{
		{"two slots remaining", 1, []string{"unlinked.mjs", "partial.mjs", "limit.mjs"}},
		{"replay mismatch", 2, files},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := comparison{Report: &Report{Edits: edits}, roots: roots}
			for _, file := range files {
				run.skip(Target{Path: file}, "indirect_exports_only", 1)
			}
			run.skip(target, "base_rejected", 1)
			run.ctx = fallback.trace(context.Background(), roots, run.Report)
			trace := run.ctx.Value(lineTraceKey{}).(*lineTrace)
			trace.checked = make(map[string]*CallerEvidence)
			for i := range 10 {
				trace.checked[string(rune('a'+i))+".js"] = nil
			}
			// A guest can claim an unrelated file or supply disjoint hits.
			// The shared normal replay must not validate either one.
			before := Outcome{Kind: "return", Value: 1, lines: []LineHit{{0, 1}, {1, 1}, {2, 1}, {3, 1}, {4, 1}}}
			after := Outcome{Kind: "return", Value: 1, lines: []LineHit{{0, 1}, {1, 1}, {2, 2}, {3, 1}, {4, 1}}}
			run.verifyCaller(target, Input{Args: []any{test.arg}}, before, after)
			if len(trace.checked) > 12 || len(run.Skipped) != len(test.want)+1 || run.Skipped[len(test.want)].Reason != "base_rejected" {
				t.Fatal(trace.checked, run.Skipped)
			}
			for i, path := range test.want {
				if run.Skipped[i].Path != path || run.Skipped[i].Reason != "indirect_exports_only" || trace.checked[path] != nil {
					t.Fatal(trace.checked, run.Skipped)
				}
			}
		})
	}
}
