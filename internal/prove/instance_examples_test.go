package prove

import (
	"context"
	"testing"
)

func TestInstanceExamplesBoundedToImportedReceiver(t *testing.T) {
	ctx, root := pythonFixture(t, map[string]string{
		"cart.py": `class Cart:
    def __init__(self, tax=4):
        self.tax = tax
    def checkout(self, amount):
        return self.tax + amount
`,
		"test_cart.py": `from cart import Cart
def test_optional():
    from cart import Cart as Basket
    x = Basket(tax=10)
    assert x.checkout(840) == 850

def test_other():
    from unrelated import Cart
    x = Cart()
    x.checkout(841)

def test_escaped():
    x = Cart()
    changed = x
    x.checkout(842)

def test_reassign():
    x = Cart()
    x = something_else()
    x.checkout(843)

def test_dynamic():
    x = Cart()
    x.configure(get_mode())
    x.checkout(844)

def test_shadow(Cart):
    x = Cart()
    x.checkout(845)
`,
	})
	for _, skip := range []bool{false, true} {
		ts, err := pythonTargets(context.WithValue(ctx, skipPythonTestsKey{}, skip), root, "cart.py", []int{5})
		if err != nil {
			t.Fatal(err)
		}
		tests := 0
		for _, target := range ts {
			for _, in := range target.Inputs {
				if in.Source != "test" {
					continue
				}
				tests++
				if target.Name != "Cart().checkout" || encode(in.Args) != `[{"args":[],"kwargs":{"tax":10}},840]` {
					t.Fatal(target.Name, encode(in))
				}
			}
		}
		if skip && (tests != 0 || len(ts) != 1) || !skip && (tests != 1 || len(ts) != 2) {
			t.Fatal(skip, tests, len(ts))
		}
	}
}

func TestSwapKeywordOrder(t *testing.T) {
	result := swapKeyword([]byte(`{"z":1,"p": {"q":3,"b":4},"a":12}`), "p", []byte(`{"j":5,"i":6}`))
	if string(result) != `{"z":1,"p": {"j":5,"i":6},"a":12}` {
		t.Fatalf("%s", result)
	}
}
