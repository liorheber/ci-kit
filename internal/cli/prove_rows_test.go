package cli

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProveRecordShapes(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const base = `from itertools import repeat, chain, starmap
def expand(records):
    for label, count in records:
        yield from repeat(label, count)
`
	const equivalent = `from itertools import repeat, chain, starmap
def expand(records):
    return chain.from_iterable(starmap(repeat, records))
`
	dir := proveRepo(t, "records.py", base, equivalent)
	result := proveResult(t, dir, exitcode.OK, "--base", "HEAD^", "--trust")
	if result.Compared < 6 {
		t.Fatal(result)
	}
	// Supplied malformed rows still leave the two sides unresolved. A
	// generator exceeding the observation limit cannot be declared equal.
	write(t, dir, "calls.jsonl", `{"path":"records.py","function":"expand","args":[[["x"]]]}
`)
	result = proveResult(t, dir, 2, "--base", "HEAD^", "--trust", "--chosen", "calls.jsonl")
	if result.Status != "partial" {
		t.Fatal(result)
	}
	dir = proveRepo(t, "records.py", base, strings.Replace(base, "repeat(label, count)", "repeat(label, count + 1)", 1))
	result = proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust")
	if len(result.Changes) == 0 {
		t.Fatal(result)
	}
}
