package cli

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func pythonMethodWorkload(t *testing.T, workload string) string {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	src := `class Cart:
    def __init__(self, prices, *, tax=2):
        self.prices = prices
        self.tax = tax
        prices.append(1)
    def add(self, item):
        self.prices.append(item)
    def total(self, *, extra=0):
        return (sum(self.prices) + extra) * self.tax
    @staticmethod
    def fee(amount=4):
        return amount
    @classmethod
    def label(cls, prefix):
        return prefix + cls.__name__
class Counter:
    def value(self):
        return 3
`
	write(t, dir, "cart.py", src)
	write(t, dir, "run.py", "from cart import Cart, Counter\n"+workload)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "cart.py", strings.NewReplacer("* self.tax", "* (self.tax + 1)", "amount=4", "amount=5", "prefix +", "prefix.upper() +", "return 3", "return 4").Replace(src))
	git(t, dir, "commit", "-am", "head")
	return dir
}

func TestProveRecordPythonMethods(t *testing.T) {
	dir := pythonMethodWorkload(t, `assert Cart([2], tax=3).total(extra=4) == 21
assert Cart.fee() == 4
assert Cart.label("a") == "aCart"
assert Counter().value() == 3
`)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--record", "run.py", "--recorded-only", "--trust")
	want := map[string][2]any{"Cart().total": {21.0, 28.0}, "Cart.fee": {4.0, 5.0}, "Cart.label": {"aCart", "ACart"}, "Counter().value": {3.0, 4.0}}
	if r.Compared != len(want) || len(r.Changes) != len(want) || len(r.Skipped) != 0 {
		t.Fatal(r)
	}
	for _, c := range r.Changes {
		if want[c.Function] != [2]any{c.Before.Value, c.After.Value} {
			t.Fatal(c)
		}
		delete(want, c.Function)
	}
}

func TestProveRecordPythonMethodSequence(t *testing.T) {
	dir := pythonMethodWorkload(t, `cart = Cart([2], tax=3)
cart.add(5)
cart.add(5)
assert cart.total(extra=1) == 42
`)
	flags := []string{"--base", "HEAD^", "--record", "run.py", "--recorded-only", "--trust"}
	single := proveResult(t, dir, 2, flags...)
	if single.Status != "partial" || single.Compared != 1 || len(single.Skipped) != 1 || single.Skipped[0].Count != 2 {
		t.Fatal(single)
	}
	r := proveResult(t, dir, 1, append(flags, "--sequence")...)
	if r.Compared != 3 || len(r.Changes) != 1 || len(r.Changes[0].Input.Setup) != 2 || r.Changes[0].Before.Value != 42.0 || r.Changes[0].After.Value != 56.0 {
		t.Fatal(r)
	}
	c := r.Changes[0]
	replay := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
	if replay.Compared != 1 || !reflect.DeepEqual(c.Input.Setup, replay.Changes[0].Input.Setup) || replay.Changes[0].After.Value != 56.0 {
		t.Fatal(replay)
	}
}

func TestProveRejectsAmbiguousPythonMethodSequences(t *testing.T) {
	for _, script := range []string{
		"Cart([1]).add(3)\nCart([1]).total()",
		"cart = Cart([1])\ncart.tax = 7\ncart.total()",
		"cart = Cart([1])\ncart.add(2)\ncart.prices.append(7)\ncart.total()",
		"class Sub(Cart): pass\nSub.label('a')",
	} {
		dir := pythonMethodWorkload(t, script)
		var out, stderr strings.Builder
		code := Run([]string{"prove", "--cwd", dir, "--json", "--base", "HEAD^", "--trust", "--sequence", "--record", "run.py"}, &out, &stderr)
		if code != 2 || out.Len() != 0 || !strings.Contains(stderr.String(), "incomplete recording") {
			t.Fatalf("%s: code %d stdout %s stderr %s", script, code, out.String(), stderr.String())
		}
	}
}
