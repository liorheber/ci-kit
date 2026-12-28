package prove

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPrepareValidation(t *testing.T) {
	const pair = `"args":[],"prepare":[{"function":"enable","args":[]}]`
	for _, s := range []string{
		`{"path":"a.js","function":"A.go",` + pair + `}`,
		`{"path":"a.py","function":"go",` + pair + `}`,
		`{"path":"a.py","function":"A.go",` + pair + `,"prior_args":[[]]}`,
		`{"path":"a.py","function":"A._go",` + pair + `}`,
		`{"path":"a.py","function":"A.go","args":[],"prepare":[{"property":"_hidden"}]}`,
		`{"path":"a.py","function":"A.go","args":[],"prepare":[{"property":"a.b"}]}`,
	} {
		var c Case
		if json.Unmarshal([]byte(s), &c) == nil && c.validate() == nil {
			t.Fatal(s)
		}
	}
	s := `{"path":"a.py","function":"A.go",` + pair + `}`
	var c Case
	if err := json.Unmarshal([]byte(s), &c); err != nil || c.validate() != nil {
		t.Fatal(c, err)
	}
	if _, err := sequenceCases([]Case{c}); err == nil {
		t.Fatal("prepare accepted in a sequence")
	}
	if _, ok := aiCall(s); ok {
		t.Fatal("model selected a preparation operation")
	}
}

func TestPythonPrepareAndIterators(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"meter.py": `import itertools
class Meter:
    def __init__(self, n):
        self.n = n
    def bump(self, opts):
        self.n += opts.pop('delta')
    def reading(self):
        return self.n
def seq(n):
    return iter(range(n))
async def aseq(n):
    for i in range(n):
        yield i
`})
	var c Case
	if err := json.Unmarshal([]byte(`{"path":"meter.py","function":"Meter().reading","args":[{"args":[10]}],"prepare":[{"function":"bump","args":[{"delta":4}]}]}`), &c); err != nil {
		t.Fatal(err)
	}
	out, err := pythonRun(ctx, root, Target{Path: c.Path, Name: c.Function}, []Input{c.Input})
	if err != nil || encode(out[0].Value) != "14" || !strings.Contains(encode(out[0].After), `"prepare":[{"args":[{}],"function":"bump"}]`) {
		t.Fatal(encode(out), err)
	}
	for _, fn := range []string{"seq", "aseq"} {
		out, err := pythonRun(ctx, root, Target{Path: c.Path, Name: fn}, []Input{{Args: []any{512}}, {Args: []any{513}}})
		if err != nil || out[0].Kind != "return" || !strings.Contains(encode(out[0]), "510,511]") || out[1].Kind != "unsupported" {
			t.Fatal(fn, err)
		}
	}
}

func TestPythonCopyProjections(t *testing.T) {
	const src = `import copy
UNSET = object()
class Canvas:
    def __init__(self):
        self.width = 0
        self._scale = 0
    @property
    def scale(self):
        return self._scale
    def resize(self, width=0, *, pixels=UNSET):
        assert pixels is UNSET
        other = copy.copy(self)
        other.width = width
        return other
    def stretch(self):
        other = object.__new__(self.__class__)
        other.__dict__.update(self.__dict__)
        other._scale = 4
        return other
    def opaque(self):
        other = copy.deepcopy(self)
        other._hidden = 42
        return other
`
	ctx, root := pythonFixture(t, map[string]string{"draw.py": src})
	ts, err := pythonTargets(ctx, root, "draw.py", []int{13, 18, 22})
	if err != nil || len(ts) != 3 {
		t.Fatal(err, ts)
	}
	found := 0
	for _, target := range ts {
		for _, in := range target.Inputs {
			if len(in.Then) == 0 {
				continue
			}
			if target.Name == "Canvas.opaque" || strings.HasPrefix(in.Then[0].Property, "_") {
				t.Fatal("generated projection of hidden state", encode(in))
			}
			if target.Name == "Canvas.resize" && encode(in.Kwargs) != `{"width":1}` {
				continue
			}
			want := "4"
			if target.Name == "Canvas.resize" {
				want = "1"
			}
			out, err := pythonRun(ctx, root, target, []Input{in})
			if err != nil || len(out) != 1 || out[0].Kind != "return" || encode(out[0].Value) != want {
				t.Fatal(err, encode(in), encode(out))
			}
			found++
			break
		}
	}
	if found != 2 {
		t.Fatal("missing public clone observations", found)
	}
}

func TestPythonSequencePreparation(t *testing.T) {
	const source = `class Basket:
    def __init__(self, multiplier):
        self.lines = []
        self.other = []
        self.multiplier = multiplier
    def add(self, row):
        self.lines.append(row)
        return self
    def ignored(self, row):
        self.other.append(row)
    def _private(self, row):
        self.lines.append(row)
    def _total(self):
        return sum(row["price"] for row in self.lines)
    def total(self):
        return self._total() * self.multiplier

class Counters:
    def __init__(self):
        self.items = []
    def add(self, entries):
        self.items.extend(entries)
    def first(self):
        return self.items[0] * 7
`
	ctx, root := pythonFixture(t, map[string]string{"store.py": source})
	_, head := pythonFixture(t, map[string]string{"store.py": strings.ReplaceAll(source, " * ", " * 2 * ")})
	targets, err := pythonTargets(ctx, root, "store.py", []int{15, 23})
	if err != nil || len(targets) != 2 {
		t.Fatal(err, targets)
	}
	for _, target := range targets {
		run := comparison{Report: &Report{Sources: map[string]int{}}, ctx: ctx, roots: [2]string{root, head}}
		run.batch(target, &Coverage{Path: target.Path, Function: target.Name})
		if len(run.Changes) == 0 {
			t.Errorf("%s missed populated state", target.Name)
			continue
		}
		for _, change := range run.Changes {
			ops := change.Input.Prepare
			if len(ops) != 1 || ops[0].Function != "add" || change.Replay == "" || change.Before.Kind != "return" || change.After.Kind != "return" {
				t.Fatalf("%s unexpected setup: %+v", target.Name, change)
			}
		}
	}
}
