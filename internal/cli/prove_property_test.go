package cli

import (
	"os/exec"
	"strings"
	"testing"
)

const pointsAccount = `class Account:
    def __init__(self):
        self._points = 40
    def credit(self):
        self._points += 7
    @property
    def balance(self):
        """Current points."""
        return self._points
`

func TestProvePythonDocumentedGetter(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	dir := proveRepo(t, "account.py", pointsAccount, strings.Replace(pointsAccount, "+= 7", "-= 7", 1))
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust")
	if len(r.Changes) != 1 || r.Changes[0].Input.Observe == nil || r.Changes[0].Input.Observe.Property != "balance" {
		t.Fatal(r)
	}

	// A method with any executable statement before its return is not a simple getter.
	unsafe := strings.Replace(pointsAccount, "return self._points", "self._points += 1\n        return self._points", 1)
	dir = proveRepo(t, "account.py", unsafe, strings.Replace(unsafe, "+= 7", "-= 7", 1))
	r = proveResult(t, dir, 0, "--base", "HEAD^", "--trust")
	if r.Compared != 1 {
		t.Fatal(r)
	}
}

func TestProveRecordPythonPropertySequence(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "account.py", pointsAccount)
	write(t, dir, "check.py", `from account import Account
account = Account()
account.credit()
assert account.balance == 47
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "account.py", strings.Replace(pointsAccount, "+= 7", "-= 7", 1))
	git(t, dir, "commit", "-am", "head")

	r := proveResult(t, dir, 1, "--base", "HEAD^", "--record", "check.py", "--sequence", "--trust")
	if r.Compared != 2 || len(r.Changes) != 1 || len(r.Skipped) != 0 {
		t.Fatal(r)
	}
	c := r.Changes[0]
	if c.Function != "Account().balance" || len(c.Input.Setup) != 1 || c.Input.Setup[0].Function != "Account().credit" || c.Before.Value != float64(47) || c.After.Value != float64(33) {
		t.Fatal(c)
	}
	replay := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
	if replay.Compared != 1 || len(replay.Changes) != 1 || replay.Changes[0].Replay != c.Replay {
		t.Fatal(replay)
	}
}
