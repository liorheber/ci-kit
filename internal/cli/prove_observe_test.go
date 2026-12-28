package cli

import (
	"os/exec"
	"strings"
	"testing"
)

func TestProvePythonObservedMutation(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const src = `class Counter:
    def __init__(self):
        self._amount = 0
    def bump(self):
        self._amount += 1
    @property
    def value(self):
        return self._amount
`
	dir := proveRepo(t, "counter.py", src, strings.Replace(src, "+= 1", "+= 2", 1))
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust")
	if len(r.Changes) != 1 {
		t.Fatal(r)
	}
	x := r.Changes[0]
	if x.Input.Observe == nil || x.Input.Observe.Property != "value" || x.Before.Value != nil || x.After.Value != nil || x.Before.After.(map[string]any)["observed"] != float64(1) || x.After.After.(map[string]any)["observed"] != float64(2) {
		t.Fatal(x)
	}
	again := proveResult(t, dir, 1, strings.Fields(x.Replay)[2:]...)
	if again.Changes[0].Replay != x.Replay {
		t.Fatal(again)
	}
}
