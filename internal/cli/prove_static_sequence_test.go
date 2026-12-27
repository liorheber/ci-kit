package cli

import (
	"os/exec"
	"strings"
	"testing"
)

func TestProvePythonBaseMethodSequence(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const source = `class Account:
    def __init__(self, cents):
        self._cents = cents
        self._open = False
    def unlock(self, *, code):
        self._open = code == "K-44"
    def debit(self, cents):
        if self._open:
            self._cents -= cents
    @property
    def available(self):
        return self._cents // 100
`
	const example = `from store import Account as Wallet
raise AssertionError("test modules must never be imported")
def test_debit():
    account = Wallet(2130)
    account.unlock(code="K-44")
    account.debit(825)
    assert account.available == 13
`
	dir := t.TempDir()
	initGitRepo(t, dir)
	for _, change := range []bool{false, true} {
		code, test := source, example
		if change {
			code = strings.Replace(code, "-= cents", "+= cents", 1)
			test = strings.Replace(test, "825", "350", 1)
		}
		write(t, dir, "store.py", code)
		write(t, dir, "test_store.py", test)
		git(t, dir, "add", ".")
		git(t, dir, "commit", "-m", "revision")
	}
	result := proveResult(t, dir, 1, "--trust", "--base", "HEAD^")
	if len(result.Changes) != 1 {
		t.Fatalf("%+v", result)
	}
	c := result.Changes[0]
	if c.Input.Source != "test" || c.Function != "Account().debit" || len(c.Input.Setup) != 1 || c.Input.Setup[0].Function != "Account().unlock" || c.Input.Observe == nil || c.Input.Observe.Property != "available" || c.Input.Args[1] != float64(825) {
		t.Fatalf("%+v", c)
	}
	replayed := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
	if replayed.Compared != 1 || len(replayed.Changes) != 1 || replayed.Changes[0].Replay != c.Replay {
		t.Fatal(replayed)
	}
}
