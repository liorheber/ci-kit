package prove

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func pythonFixture(t *testing.T, files map[string]string) (context.Context, string) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	root := t.TempDir()
	for path, body := range files {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, root
}

func TestPythonTargets(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"prices.py": `raise RuntimeError("discovery must not import")
def unchanged():
    pass
def price(n: int, *, enabled=True):
    return enabled and n >= -42
`,
		"tests/test_prices.py": `from prices import price as quote
assert quote(272, enabled=False)
quote(dynamic_value())
@pytest.mark.parametrize("n, want", [(-333, False), (444, True)])
def test_price(n, want):
    assert quote(n) == want
raise RuntimeError("never run the test suite")
`,
		"test_different.py": "from another import price\nprice(999)\n",
	})
	targets, err := pythonTargets(ctx, root, "prices.py", []int{5})
	if err != nil || len(targets) != 1 || targets[0].Name != "price" {
		t.Fatalf("targets: %v, %v", targets, err)
	}
	inputs := targets[0].Inputs
	if len(inputs) < 3 || len(inputs) > 96 || inputs[0].Source != "test" ||
		fmt.Sprint(inputs[0].Args) != "[272]" || inputs[0].Kwargs["enabled"] != false {
		t.Fatalf("expected literal test first, got %v", inputs)
	}
	if inputs[1].Source != "test" || fmt.Sprint(inputs[1].Args) != "[-333]" ||
		inputs[2].Source != "test" || fmt.Sprint(inputs[2].Args) != "[444]" {
		t.Fatalf("missing parametrized calls: %v", inputs[:3])
	}
	seen := map[string]bool{}
	for _, in := range inputs[3:] {
		if in.Source != "generated" {
			t.Fatalf("unrelated test call: %v", in)
		}
		seen[fmt.Sprint(in.Args)] = true
	}
	for _, key := range []string{"[-43]", "[-42]", "[-41]"} {
		if !seen[key] {
			t.Fatalf("missing branch probe %s", key)
		}
	}
}

func TestPythonRun(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"src/pkg/__init__.py":  "",
		"src/pkg/constants.py": "N = 9007199254740993\n",
		"src/pkg/ops.py": `import os
from .constants import N
print("import noise")
class Ops:
    async def process(self, items, *, mode="normal"):
        os.write(1, b"function noise")
        if mode == "throw":
            raise ValueError("do not leak me")
        if mode == "opaque":
            return object()
        items.append(2)
        return {"value": N, "items": items}
`,
	})
	targets, err := pythonTargets(ctx, root, "src/pkg/ops.py", []int{7})
	if err != nil || len(targets) != 1 || targets[0].Name != "Ops.process" {
		t.Fatalf("targets: %v, %v", targets, err)
	}
	results, err := pythonRun(ctx, root, targets[0], []Input{
		{Args: []any{[]int{1}}},
		{Args: []any{nil}, Kwargs: map[string]any{"mode": "throw"}},
		{Args: []any{nil}, Kwargs: map[string]any{"mode": "opaque"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"kind":"return","value":{"items":[1,2],"value":9007199254740993},"after":{"args":[[1,2]],"kwargs":{}}},{"kind":"throw","value":"ValueError"},{"kind":"unsupported","value":null}]`
	if string(got) != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestPythonTypedProbes(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"checks.py": `from typing import Literal
def check(names: list[str], mode: Literal["strict", "loose"], *, validate=True):
    return len(names) > 6 and mode == "strict" and validate
`,
	})
	targets, err := pythonTargets(ctx, root, "checks.py", []int{3})
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets: %v, %v", targets, err)
	}
	var reached bool
	for _, in := range targets[0].Inputs {
		items, ok := in.Args[0].([]any)
		if !ok || in.Args[1] != "strict" && in.Args[1] != "loose" {
			t.Fatalf("invalid arguments: %v", in)
		}
		for _, item := range items {
			if _, ok := item.(string); !ok {
				t.Fatalf("expected strings: %v", items)
			}
		}
		if v, ok := in.Kwargs["validate"]; ok {
			if _, valid := v.(bool); !valid {
				t.Fatalf("expected boolean: %v", v)
			}
		}
		if len(items) == 7 && in.Args[1] == "strict" && in.Kwargs["validate"] != false {
			reached = true
		}
	}
	if !reached {
		t.Fatal("did not exercise true branch")
	}
}
