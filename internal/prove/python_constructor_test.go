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
