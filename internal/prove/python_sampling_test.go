package prove

import "testing"

func TestPythonPairedSampling(t *testing.T) {
	const code = `import random
at_import = random.random()
def draw():
    return [at_import, random.sample(range(100), 4)]
`
	ctx, root := pythonFixture(t, map[string]string{"choose.py": code})
	_, head := pythonFixture(t, map[string]string{"choose.py": code})
	tgt := Target{Path: "choose.py", Name: "draw"}
	roots := [2]string{root, head}
	inputs := []Input{{Args: []any{}, Source: "recorded"}}
	seen := map[string]bool{}
	for seed := 0; seed < 3; seed++ {
		results, reason := pair(pairedContext(ctx, seed), roots, tgt, inputs)
		if reason != "" || results[0][0].Kind != "return" || encode(results[0][0]) != encode(results[1][0]) {
			t.Fatalf("seed %d yielded different samples: %v %v", seed, reason, results)
		}
		value := encode(results[0][0])
		if seen[value] {
			t.Fatal("same random state reused across confirmations")
		}
		seen[value] = true
	}
}

func TestPythonSamplingConfirmation(t *testing.T) {
	const code = `import random
def draw():
    return random.random() + `
	for _, tc := range []struct {
		name, base, head string
		wantChanges      int
	}{
		{"unstable output", code + "1", code + "2", 0},
		{"stable change", "import random\ndef draw(): return len(random.sample(range(10), 3))", "import random\ndef draw(): return len(random.sample(range(10), 4))", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, root := pythonFixture(t, map[string]string{"choose.py": tc.base})
			_, head := pythonFixture(t, map[string]string{"choose.py": tc.head})
			run := comparison{Report: &Report{Sources: map[string]int{}}, ctx: ctx, roots: [2]string{root, head}}
			tgt := Target{Path: "choose.py", Name: "draw", Inputs: []Input{{Source: "recorded", Args: []any{}}}}
			run.batch(tgt, &Coverage{Path: tgt.Path, Function: tgt.Name})
			if len(run.Changes) != tc.wantChanges || run.Compared != tc.wantChanges {
				t.Fatalf("%+v", run.Report)
			}
			if tc.wantChanges == 0 && (len(run.Skipped) != 1 || run.Skipped[0].Reason != "unstable_or_unconfirmed") {
				t.Fatalf("%+v", run.Skipped)
			}
		})
	}
}
