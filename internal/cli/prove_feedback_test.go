package cli

import (
	"os/exec"
	"strings"
	"testing"
)

func TestProveFeedback(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const base = `def apply(code: str, key: str):
    if code[::-1] == "xyz":
        return 0 if key[::-1] == "abc" else 0
    return 0
`
	dir := proveRepo(t, "app.py", base, strings.Replace(base, "return 0 if", "return 1 if", 1))
	write(t, dir, "calls.jsonl", `{"path":"app.py","function":"apply","args":["zyx","other"]}
{"path":"app.py","function":"apply","args":["more","cba"]}
`)
	args := []string{"--base", "HEAD^", "--inputs", "calls.jsonl", "--trust"}
	plain := proveResult(t, dir, 0, args...)
	if plain.Exploration != nil || plain.Compared == 0 {
		t.Fatal(plain)
	}
	r := proveResult(t, dir, 1, append(args, "--explore")...)
	if r.Exploration == nil || r.Exploration.Changes != 1 || r.Exploration.Attempts > 24 || r.Exploration.Compared == 0 || len(r.Changes) != 1 {
		t.Fatal(r)
	}
	x := r.Changes[0]
	replay := proveResult(t, dir, 1, strings.Fields(x.Replay)[2:]...)
	if replay.Changes[0].Replay != x.Replay {
		t.Fatal(replay)
	}
}

func TestProveMinimize(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const base = "def score(text: str):\n    return 0\n"
	dir := proveRepo(t, "app.py", base, strings.Replace(base, "return 0", "return 1 if text.endswith('!') else 2", 1))
	write(t, dir, "calls.jsonl", `{"path":"app.py","function":"score","args":["long message!"]}`)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--inputs", "calls.jsonl", "--trust", "--minimize", "--max-inputs", "1")
	if len(r.Changes) != 1 || r.Compared != 1 || len(r.Reductions) != 1 || r.Changes[0].Input.Args[0] != "long message!" {
		t.Fatal(r)
	}
	short := r.Reductions[0]
	if short.ChangeIndex != 0 || short.Input.Args[0] != "!" {
		t.Fatal(short)
	}
	replay := proveResult(t, dir, 1, strings.Fields(short.Replay)[2:]...)
	if replay.Changes[0].After.Value != float64(1) || replay.Changes[0].Replay != short.Replay {
		t.Fatal(replay)
	}
}
