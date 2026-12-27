package prove

import (
	"strings"
	"testing"
)

func TestPythonDispatchConstructors(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"nodes.py": `import ast
class Registry:
    handlers = {ast.ClassDef: 1, ast.BinOp: 2, ast.FunctionDef: 3, object: 0}
class Analyzer:
    def __init__(self, node, flag=False):
        self.count = Registry.handlers[type(node)]
        self.node = node
    def read(self):
        if isinstance(self.node, ast.ClassDef):
            self.node.name = "changed"
        return self.count
class Transform:
    def __init__(self, cls, options, enabled):
        self.cls = cls
        self.count = len(cls.__dict__)
    def apply(self):
        old = hasattr(self.cls, "added")
        self.cls.added = True
        return old
`})
	targets, err := pythonTargets(ctx, root, "nodes.py", []int{11, 18})
	if err != nil || len(targets) != 2 {
		t.Fatal(err, targets)
	}
	for _, target := range targets {
		var calls []Input
		for _, c := range target.Inputs {
			if c.Typed {
				calls = append(calls, c)
			}
		}
		if len(calls) < 3 {
			t.Fatal(target.Name, calls)
		}
		got, err := pythonRun(ctx, root, target, calls)
		if err != nil || len(got) != len(calls) {
			t.Fatal(target.Name, err)
		}
		for _, r := range got {
			if r.Kind != "return" || r.opaque {
				t.Fatal(target.Name, encode(r))
			}
		}
		if strings.Contains(target.Name, "Analyzer") {
			if len(got) != 3 || !strings.Contains(encode(got[0].After), "changed") || encode(got[1].Value) != "2" {
				t.Fatal(encode(got))
			}
		} else if got[0].Value != false || got[1].Value != false {
			t.Fatal(encode(got))
		}
	}
	bad := Input{Typed: true, Args: []any{map[string]any{"$ast": "not an expression()"}}}
	got, err := pythonRun(ctx, root, targets[0], []Input{bad})
	if err != nil || len(got) != 1 || got[0].Kind != "invalid_fixture" {
		t.Fatal(err, got)
	}
}

func TestPythonDispatchMethodShapes(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{"handlers.py": `import ast
class Visitor:
    table = {ast.Module: 1, ast.ClassDef: 2}
    def __init__(self, node):
        self.key = Visitor.table[type(node)]
    def inspect(self, other):
        return (other.name, len(other.decorator_list))
`})
	ts, err := pythonTargets(ctx, root, "handlers.py", []int{7})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, ts)
	}
	got, err := pythonRun(ctx, root, ts[0], ts[0].Inputs)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got {
		if r.Kind == "return" && !r.opaque && strings.Contains(encode(r.Value), "Entry") {
			return
		}
	}
	t.Fatal(encode(got))
}

func TestPythonScopedSyntaxDispatch(t *testing.T) {
	const code = `import ast, contextlib
class Tree:
    accepted = {ast.Module: 1, ast.FunctionDef: 2}
    def __init__(self, parent):
        self.depth = Tree.accepted[type(parent)]
        self.path = []
    @contextlib.contextmanager
    def inside(self, parent):
        self.path.append(parent)
        try:
            yield
        finally:
            self.path.pop()
    def visit_BinOp(self, term):
        assert self.path
        return [self.depth, type(term.op).__name__]
`
	ctx, root := pythonFixture(t, map[string]string{"tree.py": code})
	ts, err := pythonTargets(ctx, root, "tree.py", []int{15})
	if err != nil || len(ts) != 1 || ts[0].Name != "Tree().visit_BinOp" {
		t.Fatal(err, ts)
	}
	var cases []Input
	for _, in := range ts[0].Inputs {
		if in.Typed && strings.Contains(encode(in), `"context"`) && strings.Contains(encode(in), `"$ast":"BinOp"`) {
			_, token, ok := strings.Cut(replay("a", "b", ts[0], in), "--replay ")
			decoded, err := readCases(Options{Replay: token}, "replay")
			if !ok || err != nil || len(decoded) != 1 || inputKey(decoded[0].Input) != inputKey(in) {
				t.Fatal("scope not preserved on replay", err)
			}
			cases = append(cases, decoded[0].Input)
		}
	}
	if len(cases) == 0 {
		t.Fatal("no typed scoped examples")
	}
	out, err := pythonRun(ctx, root, ts[0], cases)
	if err != nil || len(out) != len(cases) {
		t.Fatal(err, out)
	}
	for _, v := range out {
		if v.Kind != "return" || v.opaque || !strings.Contains(encode(v.Value), "Add") {
			t.Fatal(encode(v))
		}
	}
}

func TestPythonContextIsolation(t *testing.T) {
	const code = `from contextlib import contextmanager
class Reader:
    active = 0
    def __init__(self):
        self.state = Reader.active
    @contextmanager
    def enable(self, n):
        Reader.active += n
        try:
            yield
        finally:
            Reader.active -= n
    @contextmanager
    def broken(self):
        yield
        raise ValueError()
    @contextmanager
    def empty(self):
        raise RuntimeError()
        yield
    @contextmanager
    def _private(self):
        yield
    @property
    def trap(self):
        Reader.active += 100
        return self.enable
    def raw(self):
        Reader.active += 100
        yield
    def value(self, fail):
        if fail:
            raise LookupError()
        return [self.state, Reader.active]
`
	ctx, root := pythonFixture(t, map[string]string{"reader.py": code})
	sample := func(name string, fail bool, args ...any) Input {
		op := map[string]any{"function": name, "args": append([]any{}, args...)}
		return Input{Typed: true, Args: []any{map[string]any{"args": []any{}, "context": op}, fail}}
	}
	calls := []Input{
		sample("enable", false, 4), sample("enable", true, 3),
		sample("broken", false), sample("empty", false), sample("_private", false),
		sample("trap", false), sample("raw", false), sample("enable", false, 1, 2, 3, 4, 5),
		sample("enable", false, 6),
	}
	target := Target{Path: "reader.py", Name: "Reader().value"}
	out, err := pythonRun(ctx, root, target, calls)
	if err != nil || len(out) != len(calls) {
		t.Fatal(err, out)
	}
	if encode(out[0].Value) != "[0,4]" || out[1].Kind != "throw" || out[1].Value != "LookupError" ||
		encode(out[len(out)-1].Value) != "[0,6]" {
		t.Fatal(encode(out))
	}
	for _, bad := range out[2 : len(out)-1] {
		if bad.Kind != "invalid_fixture" {
			t.Fatal(encode(bad))
		}
	}
	shared := sample("enable", false, 5)
	shared.Source = "setup"
	plain := sample("enable", false, 5)
	plain.Typed = false
	for _, in := range []Input{shared, plain} {
		got, err := pythonRun(ctx, root, target, []Input{in})
		if err != nil || len(got) != 1 || got[0].Kind != "invalid_fixture" {
			t.Fatal(err, got)
		}
	}
}

func TestPythonContextFactoryFromLocalDispatch(t *testing.T) {
	const source = `import ast
from contextlib import contextmanager
class Numbering: pass
class Formatting: pass
class _Internal: pass
class RuleBook:
    table = {ast.List: Numbering, ast.Name: Formatting, ast.Return: _Internal, ast.If: int}
class Printer:
    def __init__(self, value):
        self.layers = []
        mode = RuleBook.table[type(value)]
        with self.layer(mode):
            self.expected = type(self.layers[-1])
    @contextmanager
    def layer(self, make):
        self.layers.append(make())
        try:
            yield
        finally:
            self.layers.pop()
    def output(self):
        assert self.layers
        assert type(self.layers[-1]) is self.expected
        return self.expected.__name__
`
	ctx, root := pythonFixture(t, map[string]string{"paint.py": source})
	ts, err := pythonTargets(ctx, root, "paint.py", []int{23})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, ts)
	}
	var calls []Input
	for _, in := range ts[0].Inputs {
		if !strings.Contains(encode(in), `"context"`) {
			continue
		}
		if !in.Typed || !strings.Contains(encode(in), `"$type"`) || strings.Contains(encode(in), "_Internal") {
			t.Fatal(encode(in))
		}
		calls = append(calls, in)
	}
	if len(calls) != 2 {
		t.Fatal("expected only two public local classes", encode(calls))
	}
	out, err := pythonRun(ctx, root, ts[0], calls)
	if err != nil || len(out) != 2 || out[0].Value != "Numbering" || out[1].Value != "Formatting" {
		t.Fatal(err, encode(out))
	}
	// No inference through dynamic substitutions or arbitrary calls.
	dynamic := strings.Replace(source, "with self.layer(mode):", "with self.layer(choose(mode)):", 1)
	ctx, root = pythonFixture(t, map[string]string{"paint.py": dynamic})
	ts, err = pythonTargets(ctx, root, "paint.py", []int{23})
	if err != nil || len(ts) != 1 || strings.Contains(encode(ts[0].Inputs), `"context"`) {
		t.Fatal("unexpected context through dynamic call", err)
	}
}
