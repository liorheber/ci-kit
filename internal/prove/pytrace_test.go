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
	})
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
		collectLineHits(ctx, results[0][i], results[1][i])
	}
	const want = `[{"path":"lib/rules.py","base":[6,7],"head":[7,8]},{"path":"other.py","base":[],"head":[]}]`
	if got := encode(lineCoverage(ctx)); got != want {
		t.Fatalf("observed %s, want %s", got, want)
	}
}

func TestPythonTraceGuards(t *testing.T) {
	roots := [2]string{"base", "head"}
	ctx := withLineTrace(context.Background(), roots, []Edit{{"example.ts", 1, 2, 1, 4}})
	if lineCoverage(ctx) != nil {
		t.Fatal("unexpected Python trace on TypeScript edit")
	}
	ctx = withLineTrace(ctx, roots, []Edit{
		{"entry.py", 0, 0, 1, 3},
		{"entry.py", 3, 0, 7, 1},
	})
	if lineTraceRequest(ctx, "base") != nil || lineTraceRequest(ctx, "other") != nil ||
		len(lineTraceRequest(ctx, "head")) != 1 {
		t.Fatal("pure insertion should trace head only")
	}
	bad := Outcome{lines: []LineHit{{-1, 2}, {1, 1}, {0, 0}, {0, 4}, {0, 8}, {0, 2}, {0, 7}}}
	collectLineHits(ctx, bad, bad)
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
	ctx = withLineTrace(ctx, roots, []Edit{{"cfg.py", 4, 1, 4, 1}})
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
	ctx = withLineTrace(ctx, roots, []Edit{{"inspect_state.py", 0, 0, 1, 1}})
	c := Coverage{Path: "inspect_state.py", Function: "checking"}
	run := comparison{Report: &Report{Sources: map[string]int{}}, ctx: ctx, roots: roots}
	run.batch(Target{Path: c.Path, Name: c.Function, Inputs: []Input{{Args: []any{}, Source: "chosen"}}}, &c)
	if len(run.Changes) > 0 {
		t.Fatalf("instrumentation alone triggered a finding: %s", encode(run.Changes))
	}
}
