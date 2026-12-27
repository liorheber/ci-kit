package cli

import (
	"os/exec"
	"strings"
	"testing"
)

func TestProveGoConstructorReplay(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	const src = `package sample
type Counter struct { n int }
func NewCounter(n int, opts ...func(*Counter)) (*Counter, error) { if opts != nil { panic("options") }; return &Counter{n:n}, nil }
func (c *Counter) Add(x int) { if c.n == 17 { c.n += x } }
func (c *Counter) Value() int { return c.n }
`
	dir := proveRepo(t, "counter.go", src, strings.Replace(src, "+= x", "-= x", 1))
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust")
	if len(r.Changes) == 0 {
		t.Fatal(r)
	}
	c := r.Changes[0]
	if c.Function != "Counter.Add" || c.Input.Kwargs["$new"] != "NewCounter" || c.Input.Kwargs["$observe"] != "Value" ||
		c.Before.After.(map[string]any)["observed"] != float64(18) || c.After.After.(map[string]any)["observed"] != float64(16) {
		t.Fatal(c)
	}
	replay := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
	if replay.Compared != 1 || replay.Changes[0].Replay != c.Replay {
		t.Fatal(replay)
	}
}
