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
