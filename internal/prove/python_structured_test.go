package prove

import (
	"strings"
	"testing"
)

func TestPythonStructuredProbes(t *testing.T) {
	for _, tc := range []struct {
		name, code string
	}{
		{"dynamic key and correlated boundary", `def check(batch, *, limits):
    if batch.get("region") != "west":
        return False
    rows = batch.get("observations", [])
    for row in rows:
        station = row["id"]
        reading = row["temperature"]
        if reading <= 7:
            continue
        if reading >= limits.get(station, 0):
            return True
    return False
`},
		{"two nested loops", `def check(plan):
    for phase in plan["workflow"]["phases"]:
        for task in phase["tasks"]:
            if task["category"] == "review" and task["priority"] >= 37:
                return True
    return False
`},
		{"alias in lookup", `def check(settings, source):
    account = source["owner"]
    if account != "intake":
        return False
    access = settings[account]
    return access["version"] >= 63
`},
		{"separate nested argument paths", `def check(start, finish):
    if start["metadata"]["format"] != "unix":
        return False
    return finish["timestamp"] >= start["timestamp"]
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := 1 + strings.Count(tc.code[:strings.Index(tc.code, ">=")], "\n")
			ctx, base := pythonFixture(t, map[string]string{"process.py": tc.code})
			_, head := pythonFixture(t, map[string]string{"process.py": strings.Replace(tc.code, ">=", ">", 1)})
			targets, err := pythonTargets(ctx, base, "process.py", []int{line})
			if err != nil || len(targets) != 1 || len(targets[0].Inputs) > 96 {
				t.Fatal(err, targets)
			}
			target := targets[0]
			run := comparison{Report: &Report{Sources: map[string]int{}}, ctx: ctx, roots: [2]string{base, head}}
			run.batch(target, &Coverage{Path: target.Path, Function: target.Name})
			if len(run.Changes) == 0 {
				t.Fatalf("missed boundary in %d inputs", len(target.Inputs))
			}
			change := run.Changes[0]
			if change.Input.Source != "generated" || change.Before.Value != true || change.After.Value != false || change.Replay == "" {
				t.Fatalf("expected confirmed true → false, got %+v", change)
			}
		})
	}
}

func TestPythonStructuredProbeLimits(t *testing.T) {
	code := `raise RuntimeError("never import during discovery")
def process(records, key):
    if key == "a":
        return records[key] == 2 and records["a"]["nested"] == 9
def ambiguous(records):
    return records[0]["choice"] == 9 and records["entries"] == 2
def many(records, lookups):
` + strings.Repeat("    if records['field'] > lookups[records['id']]: return False\n", 200)
	ctx, root := pythonFixture(t, map[string]string{"process.py": code})
	a, err := pythonTargets(ctx, root, "process.py", []int{})
	if err != nil || len(a) != 3 {
		t.Fatal(err, a)
	}
	b, err := pythonTargets(ctx, root, "process.py", []int{})
	if err != nil || encode(a) != encode(b) {
		t.Fatal("non-deterministic discovery", err)
	}
	for _, target := range a {
		if len(target.Inputs) < 1 || len(target.Inputs) > 96 {
			t.Fatalf("bad probe count for %s: %d", target.Name, len(target.Inputs))
		}
	}
}
