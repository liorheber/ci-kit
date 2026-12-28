package prove

import (
	"testing"
)

// None of these checks has a literal call site. Matching a constraint is just
// a way to choose an input. Verify that real execution reaches the branch.
func TestPythonBranchProbes(t *testing.T) {
	for _, test := range []struct{ name, body string }{
		{"adjacent parameters", `def select(code: str, count: int, *, region="local", enabled=True):
    return (enabled and region in ("metro", "south") and 5 * count + 7 == 9422
            and code.startswith("PX") and code.endswith("Q") and len(code) == 13)
`},
		{"local expressions", `def select(count, enabled: bool, trial: bool):
    weight = 15 * count + 3
    return enabled and not trial and weight == 18 * 491
`},
		{"negative scale", `LIMIT = 3
def select(value: int):
    return 2 - LIMIT * value == -18589
`},
		{"large integer", `def select(value: int):
    return value * 2 - 1 == 18014398509481985
`},
		{"positional defaults", `def select(kind="box", /, count=1, *, label="old"):
    return kind == "box" and 12 * count == 6756 and label == "old"
`},
		{"string fragments", `def select(value: str):
    return value.startswith("ad:") and "--" in value and value.lower().endswith(".tsv") and len(value) == 27
`},
		{"method", `class Ticket:
    def select(self, mode, *, units, valid=True):
        return mode == "double" and valid and 7 * units - 17 == 7081
`},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, root := pythonFixture(t, map[string]string{"shop.py": test.body})
			targets, err := pythonTargets(ctx, root, "shop.py", []int{2})
			if err != nil || len(targets) != 1 {
				t.Fatalf("targets: %v, %v", targets, err)
			}
			target := targets[0]
			cases := target.Inputs[:min(len(target.Inputs), 16)]
			outcomes, err := pythonRun(ctx, root, target, cases)
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range outcomes {
				if o.Kind == "return" && o.Value == true {
					return
				}
			}
			t.Fatalf("missed branch, tried %v", cases)
		})
	}
}

func TestPythonBranchDefaultsAndBounds(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"bounds.py": `def select(count, /, flags=None, *, label="blue"):
    return 9 * count + 3 == 4557 and len(label) < 1000000000
`})
	targets, err := pythonTargets(ctx, root, "bounds.py", []int{2})
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets: %v, %v", targets, err)
	}
	found := false
	for _, in := range targets[0].Inputs {
		if len(encode(in)) > 4200 {
			t.Fatal("unbounded generated example")
		}
		if encode(in.Args) == "[506]" && len(in.Kwargs) == 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("should omit unrelated positional and keyword defaults")
	}
}
