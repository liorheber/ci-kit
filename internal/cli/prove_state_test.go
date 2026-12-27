package cli

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProveReceiverSequence(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const base = `class Mixer:
    def __init__(self):
        self._ready = False
        self._shade = 0
    @property
    def matte(self):
        self._ready = True
        return self
    def blend(self, amount: int):
        if not self._ready or type(amount) is not int:
            raise ValueError()
        self._shade = 5 if amount >= 3 else 0
        return self
    @property
    def intensity(self):
        return self._shade
`
	for _, tc := range []struct {
		edit string
		exit int
	}{{"amount > 3", exitcode.Findings}, {"3 <= amount", exitcode.OK}} {
		dir := proveRepo(t, "mixer.py", base, strings.Replace(base, "amount >= 3", tc.edit, 1))
		r := proveResult(t, dir, tc.exit, "--base", "HEAD^", "--trust", "--save-inputs", "compared.jsonl")
		if r.Compared == 0 || r.SavedInputs != r.Compared {
			t.Fatal(r)
		}
		if tc.exit == exitcode.OK {
			continue
		}
		c := r.Changes[0]
		if c.Function != "Mixer.blend" || len(c.Input.Prepare) != 1 || c.Input.Prepare[0].Property != "matte" || len(c.Input.Then) != 1 || c.Input.Then[0].Property != "intensity" || c.Before.Value != float64(5) || c.After.Value != float64(0) {
			t.Fatal(c)
		}
		replay := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
		if len(replay.Changes) != 1 || replay.Changes[0].Replay != c.Replay {
			t.Fatal(replay)
		}
		saved := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--inputs", "compared.jsonl", "--recorded-only")
		if saved.Changes[0].Replay != c.Replay {
			t.Fatal(saved)
		}
	}
}

func TestProveClosureReplay(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node unavailable")
	}
	const base = "export function plan() { return async amount => amount >= 47 ? 2 : 0 }"
	for _, tc := range []struct {
		edit string
		exit int
	}{{"amount > 47", exitcode.Findings}, {"47 <= amount", exitcode.OK}} {
		dir := proveRepo(t, "price.mjs", base, strings.Replace(base, "amount >= 47", tc.edit, 1))
		r := proveResult(t, dir, tc.exit, "--base", "HEAD^", "--trust", "--save-inputs", "compared.jsonl")
		if r.Compared == 0 || r.SavedInputs != r.Compared {
			t.Fatal(r)
		}
		if tc.exit == exitcode.OK {
			continue
		}
		c := r.Changes[0]
		if c.Function != "plan" || len(c.Input.Then) != 1 || string(c.Input.Then[0].Invoke) != "[47]" || c.Before.Value != float64(2) || c.After.Value != float64(0) {
			t.Fatal(c)
		}
		replay := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
		if len(replay.Changes) != 1 || replay.Changes[0].Replay != c.Replay {
			t.Fatal(replay)
		}
		saved := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--inputs", "compared.jsonl", "--recorded-only")
		if saved.Changes[0].Replay != c.Replay {
			t.Fatal(saved)
		}
	}
}

func TestProveCallbackReplay(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node unavailable")
	}
	const base = `export function prefix(fn) {
      const args = Array.prototype.slice.call(arguments,1);
      return function() { return fn.apply(this, args.concat(Array.from(arguments))); };
    }`
	dir := proveRepo(t, "curry.mjs", base, strings.Replace(base, "args.concat(Array.from(arguments))", "Array.from(arguments).concat(args)", 1))
	write(t, dir, "cases.jsonl", `{"path":"curry.mjs","function":"prefix","typed":true,"args":[{"$callback":"args"},"a"],"then":[{"invoke":["b"]}]}
`)
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--chosen", "cases.jsonl", "--recorded-only")
	c := r.Changes[0]
	if !c.Input.Typed || !strings.Contains(c.Replay, "--replay") {
		t.Fatal(c)
	}
	replay := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if len(replay.Changes) != 1 || replay.Changes[0].Replay != c.Replay {
		t.Fatal(replay)
	}
}
