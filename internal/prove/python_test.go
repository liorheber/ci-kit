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

func TestPythonCallerAcrossNamespace(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"src/our/store/limits.py": "LIMIT = 10\n",
		"src/our/store/pricing.py": `from .limits import LIMIT as maximum

def _within(n):
    return n <= maximum

def quote(n: int):
    return 0 if _within(n) else 10

def unrelated(n):
    return 2 * n
`,
		"src/other.py":        "from another.limits import LIMIT\ndef budget(): return LIMIT\n",
		"tests/test_price.py": "from our.store.pricing import quote\nassert quote(11) == 10\n",
	})
	targets, err := pythonTargets(ctx, root, "src/our/store/limits.py", []int{1})
	if err != nil || len(targets) != 2 || targets[0].Name != "_within" || targets[1].Name != "quote" {
		t.Fatalf("targets: %v, %v", targets, err)
	}
	quote := targets[1]
	if quote.Path != "src/our/store/pricing.py" || quote.Inputs[0].Source != "test" {
		t.Fatalf("expected a test call for the unchanged caller: %v", quote)
	}
	got, err := pythonRun(ctx, root, quote, quote.Inputs[:1])
	if err != nil || encode(got) != `[{"kind":"return","value":10}]` {
		t.Fatalf("namespace package call: %v, %v", got, err)
	}
}

func TestPythonRequiredConstructor(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"cart.py": `class Cart:
    def __init__(self, price: int, *, fee: int):
        self.unit = price + fee
    def total(self, amount: int):
        return self.unit * amount
`,
		"test_cart.py": "from cart import Cart\nassert Cart(8, fee=2).total(3) == 30\n",
	})
	targets, err := pythonTargets(ctx, root, "cart.py", []int{3})
	if err != nil || len(targets) != 1 || targets[0].Name != "Cart().total" {
		t.Fatalf("targets: %v, %v", targets, err)
	}
	cart := targets[0]
	if len(cart.Inputs) < 2 || cart.Inputs[0].Source != "test" {
		t.Fatalf("missing constructor example: %v", cart)
	}
	got, err := pythonRun(ctx, root, cart, cart.Inputs[:2])
	if err != nil || got[0].Kind != "return" || encode(got[0].Value) != "30" || got[1].Kind != "return" {
		t.Fatalf("constructor: %v, %v", got, err)
	}
}

func TestPythonGeneratorAndSetup(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"stream.py": `from dataclasses import dataclass
from datetime import date
from decimal import Decimal

@dataclass
class Entry:
    amount: Decimal
    due: date

state = 0
def configure(amount):
    global state
    state = amount

def stream(n):
    for i in range(n):
        yield Entry(Decimal(state), date(2000, 12, 31))

async def asynchronous():
    yield state

def failed():
    yield 1
    raise ValueError("not serializable")
`,
	})
	var got []Outcome
	request := map[string]any{"path": "stream.py", "name": "stream", "inputs": []any{
		map[string]any{"step": "configure", "args": []int{12}},
		map[string]any{"args": []int{1}},
		map[string]any{"args": []int{129}},
		map[string]any{"step": "asynchronous"},
		map[string]any{"step": "failed"},
	}}
	if err := pythonRequest(ctx, root, request, &got); err != nil {
		t.Fatal(err)
	}
	const want = `[{"kind":"return","value":null},{"kind":"return","value":{"$generator":[{"$dataclass":"Entry","fields":{"amount":{"$decimal":"12"},"due":{"$date":"2000-12-31"}}}]}},{"kind":"unsupported","value":null},{"kind":"return","value":{"$async_generator":[12]}},{"kind":"throw","value":"ValueError"}]`
	if encode(got) != want {
		t.Fatalf("got %s, want %s", encode(got), want)
	}
}

func TestPythonCompoundBoundary(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"checks.py": `LIMIT = (1 << 53) + 1
def check(record: dict):
    return record["plan"] in ("pro", "team") and record["user"].get("id") == LIMIT

def large(n: int):
    return n == LIMIT
`,
	})
	targets, err := pythonTargets(ctx, root, "checks.py", []int{1})
	if err != nil || len(targets) != 2 {
		t.Fatalf("expected a target for each caller, got %v, %v", targets, err)
	}
	for _, target := range targets {
		got, err := pythonRun(ctx, root, target, target.Inputs)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, outcome := range got {
			found = found || outcome.Value == true
		}
		if !found {
			t.Errorf("did not reach branch in %s", target.Name)
		}
	}
}

func TestPythonDataclassProperty(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"cart.py": `from dataclasses import dataclass
@dataclass
class Item:
    price: int
    @property
    def gross(self):
        return self.price + 7
`,
	})
	ts, err := pythonTargets(ctx, root, "cart.py", []int{7})
	if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 {
		t.Fatalf("targets: %v, %v", ts, err)
	}
	got, err := pythonRun(ctx, root, ts[0], ts[0].Inputs[:1])
	if err != nil || encode(got) != `[{"kind":"return","value":7}]` {
		t.Fatalf("property: %v, %v", got, err)
	}
}
