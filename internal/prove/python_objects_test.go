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

func TestPythonSlotRecords(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"data.py": `class Entry:
    __slots__ = ("number", "message", "__weakref__")
    def __init__(self): self.number = 5
    @property
    def trap(self): raise AssertionError("must not run")
class Event(Entry):
    __slots__ = "details"
class Hidden(Entry):
    __slots__ = "_secret"
class Shadow(Entry):
    __slots__ = ()
    @property
    def message(self): raise AssertionError("must not run")
class Dynamic(Entry): pass
def read(mode):
    if mode == 0:
        event = Event()
        event.details = {"code": 7}
        return [event]
    if mode==1:
        h=Hidden()
        h._secret = "private"
        return h
    if mode==2: return Dynamic()
    if mode==3: return Shadow()
    if mode==4:
        x=Entry()
        x.message=x
        return x
    if mode==5: return {"$slots":"Entry", "fields":{"number":5}}
    return Entry()
`})
	var inputs []Input
	for i := 0; i <= 6; i++ {
		inputs = append(inputs, Input{Args: []any{i}})
	}
	got, err := pythonRun(ctx, root, Target{Path: "data.py", Name: "read"}, inputs)
	if err != nil || len(got) != len(inputs) {
		t.Fatal(err, got)
	}
	if encode(got[0].Value) != `[{"$slots":"Event","fields":{"details":{"code":7},"number":5},"unset":["message"]}]` || strings.Contains(encode(got), "private") || encode(got[5]) == encode(got[6]) {
		t.Fatal(encode(got))
	}
	for _, o := range got[1:5] {
		if o.Kind != "unsupported" {
			t.Fatal(encode(got))
		}
	}
}

func TestPythonContainerObservations(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"data.py": `from collections import deque
def read():
    return [range(2, 8, 2), bytearray(b"ok"), deque([3], maxlen=4), {"a": 2}.items()]
`})
	got, err := pythonRun(ctx, root, Target{Path: "data.py", Name: "read"}, []Input{{Args: []any{}}})
	if err != nil || len(got) != 1 || encode(got[0].Value) != `[{"$range":[2,8,2]},{"$bytearray":"6f6b"},{"$deque":[3],"maxlen":4},{"$dict_items":[{"$tuple":["a",2]}]}]` {
		t.Fatal(err, encode(got))
	}
}
