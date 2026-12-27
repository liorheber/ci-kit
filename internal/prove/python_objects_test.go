package prove

import (
	"strings"
	"testing"
)

func TestPythonObjectBoundaries(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"shipping.py": `from dataclasses import dataclass
@dataclass
class Order:
    weight: int
    destination: str = "zone"
def charge(*, order: "Order"):
    if not isinstance(order, Order):
        raise TypeError
    due = order.weight >= 273
    order.weight += 1
    return due, order.destination
`})
	targets, err := pythonTargets(ctx, root, "shipping.py", []int{9})
	if err != nil || len(targets) != 1 {
		t.Fatal(err, targets)
	}
	for _, in := range targets[0].Inputs {
		if !in.Typed || !strings.Contains(encode(in), `"weight":273`) {
			continue
		}
		_, token, _ := strings.Cut(replay("a", "b", targets[0], in), " --replay ")
		cases, err := readCases(Options{Replay: token}, "replay")
		if err != nil || len(cases) != 1 || inputKey(cases[0].Input) != inputKey(in) {
			t.Fatal("missing replay")
		}
		got, err := pythonRun(ctx, root, targets[0], []Input{cases[0].Input})
		if err != nil || len(got) != 1 || got[0].Kind != "return" || got[0].opaque || encode(got[0].Value) != `{"$tuple":[true,"zone"]}` || !strings.Contains(encode(got[0].After), `"weight":274`) {
			t.Fatalf("%v %s", err, encode(got))
		}
		return
	}
	t.Fatal("no dataclass boundary")
}

func TestPythonStaticObjectGuards(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"visit.py": `import ast
from dataclasses import dataclass, field
@dataclass
class Secret:
    value: str = field(repr=False)
def opaque(arg: Secret):
    return False
def inspect_node(item):
    if isinstance(item, ast.FunctionDef):
        return item.name
    raise TypeError
`})
	ts, err := pythonTargets(ctx, root, "visit.py", []int{7, 9})
	if err != nil || len(ts) != 2 {
		t.Fatal(err, ts)
	}
	matched := false
	for _, target := range ts {
		for _, in := range target.Inputs {
			if !in.Typed {
				continue
			}
			if target.Name != "inspect_node" {
				t.Fatal("generated hidden state")
			}
			out, err := pythonRun(ctx, root, target, []Input{in})
			if err != nil || len(out) != 1 || out[0].Kind != "return" || out[0].opaque {
				t.Fatal(err, out)
			}
			matched = true
		}
	}
	if !matched {
		t.Fatal("no syntax-node example")
	}
}
