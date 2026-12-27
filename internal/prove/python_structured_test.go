package prove

import (
	"strings"
	"testing"
)

func TestPythonStructuredProbes(t *testing.T) {
	for _, tc := range []struct {
		name, code string
	}{
		{"aliased nested lookup", `def check(packet):
    metadata = packet.get("header", {})
    version = metadata["version"]
    if metadata["codec"] != "binary":
        return False
    return version >= 121
`},
		{"membership guards need sibling keys", `def check(packet):
    if "signature" not in packet or "mode" not in packet["header"]:
        return False
    return packet["header"]["version"] >= 23
`},
		{"substring guard is not a mapping", `def check(packet):
    contact = packet["contact"]
    if "@" not in contact["email"]:
        return False
    return contact["count"] >= 43
`},
		{"fixed nonzero array positions", `def check(packet):
    if packet["rows"][0]["role"] != "leader":
        return False
    if packet["rows"][2]["role"] != "member":
        return False
    return packet["rows"][2]["points"] >= 113
`},
		{"nonzero array position and dynamic key", `def check(packet):
    zone = packet["zones"][3]["name"]
    if zone != "central":
        return False
    return packet["limits"][zone] >= 177
`},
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

func TestPythonStructuredIndexBounds(t *testing.T) {
	const code = `raise RuntimeError("discovery must not import the module")
def check(packet):
    data = packet["data"]
    return data[1000000000]["x"] == 23 or data[8]["x"] == 45 or data[7]["x"] == 63
`
	ctx, root := pythonFixture(t, map[string]string{"process.py": code})
	targets, err := pythonTargets(ctx, root, "process.py", []int{4})
	if err != nil || len(targets) != 1 {
		t.Fatal(err, targets)
	}
	found := false
	for _, in := range targets[0].Inputs {
		if len(in.Args) == 0 {
			continue
		}
		packet, _ := in.Args[0].(map[string]any)
		rows, ok := packet["data"].([]any)
		if ok {
			if len(rows) > 8 {
				t.Fatalf("unbounded list length: %d", len(rows))
			}
			found = found || len(rows) == 8 && encode(rows[7]) == `{"x":63}`
		}
	}
	if !found {
		t.Fatal("missing bounded index")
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

func TestPythonTransformInputs(t *testing.T) {
	for _, tc := range []struct {
		name, code, expr, replacement string
	}{
		{"stored mapping", `class Invoice:
    def __init__(self, data):
        self.settings = data
    def amount(self):
        return self.settings["price"]["net"] + 1
`, "+ 1", "+ 2"},
		{"helper with dynamic selector", `class Invoice:
    def __init__(self, *, data):
        self.rates = data
    def _rate(self, region):
        return self.rates[region]["rate"]
    def amount(self, data):
        return self._rate(data["region"]) + 1
`, "+ 1", "+ 2"},
		{"row loop through helper", `class Invoice:
    def __init__(self, data, /):
        self.settings = data
    def _count(self):
        return sum(entry["units"] for entry in self.settings["items"])
    def amount(self):
        return self._count() * 3
`, "* 3", "* 4"},
		{"arithmetic on an alias", `def transform(order):
    row = order["payload"]
    return row["amount"] * row["units"]
`, " * ", " + "},
		{"lookup by another argument", `def transform(table, selector):
    entry = table[selector["key"]]
    return entry["score"] + 1
`, "+ 1", "+ 2"},
		{"nested comprehension", `def transform(data):
    return sum(line["units"] + 1 for group in data["groups"] for line in group["entries"])
`, "+ 1", "+ 2"},
		{"dictionary comprehension", `def transform(data):
    return {r["key"].strip(): r["amount"] + 1 for r in data["rows"]}
`, "+ 1", "+ 2"},
		{"outer variable restored", `def transform(row):
    result = [row["count"] for row in row["items"]]
    return result[0] + row["extra"]
`, "+ row", "- row"},
		{"mixed text and number", `def transform(data):
    return data["name"].upper() * data["count"]
`, ".upper()", ".lower()"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, base := pythonFixture(t, map[string]string{"process.py": tc.code})
			_, head := pythonFixture(t, map[string]string{"process.py": strings.Replace(tc.code, tc.expr, tc.replacement, 1)})
			targets, err := pythonTargets(ctx, base, "process.py", []int{strings.Count(tc.code, "\n")})
			if err != nil || len(targets) != 1 || len(targets[0].Inputs) > 96 {
				t.Fatal(err, targets)
			}
			target := targets[0]
			run := comparison{Report: &Report{Sources: map[string]int{}}, ctx: ctx, roots: [2]string{base, head}}
			run.batch(target, &Coverage{Path: target.Path, Function: target.Name})
			if len(run.Changes) == 0 {
				t.Fatalf("no change in %d inputs", len(target.Inputs))
			}
			change := run.Changes[0]
			if change.Input.Source != "generated" || change.Before.Kind != "return" || change.After.Kind != "return" || change.Replay == "" {
				t.Fatalf("expected confirmed returns, got %+v", change)
			}
		})
	}
}
