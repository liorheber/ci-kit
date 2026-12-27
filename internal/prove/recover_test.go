package prove

import (
	"context"
	"testing"
)

func recoveryFixture(ctx context.Context, base, head string, values ...int) (*comparison, Target) {
	report := &Report{Sources: map[string]int{}, Coverage: []Coverage{{Path: "items.py", Function: "cost", Inputs: len(values)}}}
	run := &comparison{ctx: ctx, Report: report, roots: [2]string{base, head}}
	target := Target{Path: "items.py", Name: "cost"}
	for _, n := range values {
		target.Inputs = append(target.Inputs, Input{Source: "generated", Args: []any{n}})
	}
	return run, target
}
func TestRecoverAbortedBatch(t *testing.T) {
	ctx, base := pythonFixture(t, map[string]string{"items.py": "def cost(n): return n * 2\n"})
	_, head := pythonFixture(t, map[string]string{"items.py": `import os
def cost(n):
    if n==2: os._exit(5)
    return n*2 + (n==4)
`})
	run, target := recoveryFixture(ctx, base, head, 1, 2, 3, 4)
	run.batch(target, &run.Coverage[0])
	if run.Compared != 3 || len(run.Changes) != 1 || encode(run.Changes[0].Input.Args) != "[4]" || encode(run.Changes[0].Before.Value) != "8" || encode(run.Changes[0].After.Value) != "9" || run.recoveryPairs != 4 {
		t.Fatal(encode(run.Report))
	}
	if len(run.Skipped) != 1 || run.Skipped[0].Reason != "head_execution_failed" || run.Skipped[0].Count != 1 || !run.incomplete() {
		t.Fatal(run.Skipped)
	}
}

func TestRecoverDoesNotHideTransientExits(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"items.py": `import os
seen = 0
def cost(n):
    global seen
    seen += 1
    if seen==3: os._exit(5)
    return n
`})
	run, target := recoveryFixture(ctx, root, root, 1, 2, 3, 4)
	run.batch(target, &run.Coverage[0])
	if run.Compared != 4 || len(run.Skipped) != 1 || run.Skipped[0].Reason != "unstable_batch" || !run.incomplete() {
		t.Fatal(encode(run.Report))
	}
	run, target = recoveryFixture(ctx, root, root, 1, 2, 3, 4)
	run.recoveryPairs = 32
	run.batch(target, &run.Coverage[0])
	if run.Compared != 0 || len(run.Skipped) != 1 || run.Skipped[0].Count != 4 {
		t.Fatal(encode(run.Report))
	}
}

func TestRecoveryBoundaries(t *testing.T) {
	plain := Input{Source: "generated"}
	for _, in := range []Input{{Source: "recorded"}, {Source: "replay"}, {Source: "chosen"}, {Source: "contract"}, {Source: "generated", PriorArgs: [][]any{{1}}}, {Source: "test", Step: "run"}} {
		if canSplit([]Input{plain, in}) {
			t.Fatalf("retry would split %#v", in)
		}
	}
	if canSplit([]Input{plain}) {
		t.Fatal("single call cannot be split")
	}
}
