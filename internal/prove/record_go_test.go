package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRecordGo(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	for _, dir := range []string{".", "src/cart"} {
		t.Run(dir, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, dir)
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
			put := func(name, data string) {
				if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if dir != "." {
				put("go.mod", "module test.example/cart\n\ngo 1.22\n")
			}
			changed := filepath.ToSlash(filepath.Join(dir, "cart.go"))
			put(changed, `package cart
type Cart struct{Total int}
func (c *Cart) Add(n int){c.Total+=n}
func quote(xs []int,opts map[string]int) int{x:=xs[0];xs[0]=0;return x+opts["fee"]}
func grouped(n,m int)int{return n+m}
func unsupported(x interface{}){}
func alias(x,y []int){}
func ignore(n int)int{return n}
func huge(x uint64){}
func concat(prefix string, names ...string){}
func unused(int){}
func init(){}
`)
			put(filepath.Join(dir, "shop.go"), "package cart\nfunc unchanged(n int){}\n")
			put(filepath.Join(dir, "cart_test.go"), `package cart
import "testing"
func TestCart(t *testing.T){
    c:=Cart{Total:1}
    c.Add(2*3)
    for n:=0;n<2;n++{
        xs:=[]int{7*3}
        alias(xs,xs)
        if quote(xs,map[string]int{"fee":2})!=23{t.Fatal()}
    }
    grouped(2,3)
    unsupported(5)
    unchanged(1)
    huge(9007199254740993)
    concat("hey","a","b")
    concat("none")
}
`)
			got, skipped, err := recordGo(context.Background(), Options{Trust: true, MaxInputs: 50}, root, dir, []string{changed})
			if err != nil || len(got) != 6 || skipped != 3 {
				t.Fatalf("got %+v, skipped %d, err %v", got, skipped, err)
			}
			for i, want := range []struct{ fn, args string }{
				{"Cart.Add", `[{"Total":1},6]`},
				{"quote", `[[21],{"fee":2}]`},
				{"grouped", `[2,3]`},
				{"huge", `[9007199254740993]`},
				{"concat", `["hey","a","b"]`},
				{"concat", `["none"]`},
			} {
				c := got[i]
				if c.Source != "recorded" || c.Path != changed || c.Function != want.fn || encode(c.Args) != want.args {
					t.Fatal(c)
				}
			}
		})
	}
}

func TestRecordGoInvalidPackage(t *testing.T) {
	for _, path := range []string{"../outside", "-run", "/absolute", "x/../bad", "foo\nbar"} {
		if _, _, err := recordGo(context.Background(), Options{}, t.TempDir(), path, nil); err == nil {
			t.Fatal(path)
		}
	}
}
