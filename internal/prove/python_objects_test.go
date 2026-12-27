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

func TestPythonSizedSequence(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"sequence.py": `class Window:
    __slots__ = ("_rows",)
    def __init__(self, source): self._rows=tuple(source)
    def __getitem__(self,i): return self._rows[i]
    def __len__(self): return len(self._rows)
    def copy(self): return Window(self._rows)
class Infinite(Window):
    def __getitem__(self,i): return i
class Lookup(Window):
    def keys(self): raise AssertionError("not a sequence")
def make(mode):
    if mode==1: return Infinite([42])
    if mode==2: return Lookup([])
    if mode==3: return Window(range(513))
    if mode==4: return Window([object()])
    return [Window([7,4])]
`})
	var inputs []Input
	for i := 0; i < 5; i++ {
		inputs = append(inputs, Input{Args: []any{i}})
	}
	got, err := pythonRun(ctx, root, Target{Path: "sequence.py", Name: "make"}, inputs)
	if err != nil || len(got) != 5 || encode(got[0].Value) != `[{"$sequence":"Window","items":[7,4]}]` {
		t.Fatal(err, encode(got))
	}
	for _, o := range got[1:] {
		if o.Kind != "unsupported" {
			t.Fatal(encode(got))
		}
	}
	ts, err := pythonTargets(ctx, root, "sequence.py", []int{6})
	if err != nil || len(ts) == 0 {
		t.Fatal(ts, err)
	}
	for _, target := range ts {
		if target.Name != "Window().copy" {
			continue
		}
		out, err := pythonRun(ctx, root, target, target.Inputs)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range out {
			if o.Kind == "return" && !o.opaque {
				return
			}
		}
	}
	t.Fatal("no valid constructor input")
}

func TestPythonDispatchOnIterableReceiver(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"tree.py": `from ast import BinOp as Operation
import ast as syntax
TABLE = {Operation: 3, syntax.FunctionDef: 8}
class Summary:
    def __init__(self, scale, nodes, position, *, label):
        self.values = [TABLE[type(child)] for child in nodes]
    def size(self):
        return sum(self.values)
`})
	ts, err := pythonTargets(ctx, root, "tree.py", []int{8})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, ts)
	}
	var typed []Input
	for _, in := range ts[0].Inputs {
		if in.Typed {
			typed = append(typed, in)
		}
	}
	if len(typed) == 0 || len(typed) > 24 {
		t.Fatal(typed)
	}
	got, err := pythonRun(ctx, root, ts[0], typed)
	if err != nil || !strings.Contains(encode(got), `"value":3`) || !strings.Contains(encode(got), `"value":8`) {
		t.Fatal(err, encode(got))
	}
}
