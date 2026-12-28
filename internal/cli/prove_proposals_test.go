package cli

import (
	"os/exec"
	"strings"
	"testing"
)

func TestProveOfflineProposals(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const base = `def fare(*, count):
    if count < 0:
        raise ValueError()
    return 5 if count < 20 else 0
`
	dir := proveRepo(t, "shop.py", base, strings.NewReplacer("ValueError", "TypeError", "count < 20", "count <= 20").Replace(base))
	const invalid = `{"path":"shop.py","function":"fare","args":[],"kwargs":{"count":-1}}`
	const valid = `{"path":"shop.py","function":"fare","args":[],"kwargs":{"count":20}}`
	write(t, dir, "calls", invalid+"\n"+valid)
	write(t, dir, "negative", invalid)
	r := proveResult(t, dir, 0, "--base", "HEAD^", "--proposals", "calls", "--dry-run")
	if r.ProposalsLoaded != 2 || len(r.InputChecks) != 1 || r.InputChecks[0].Calls != 2 || r.Compared != 0 {
		t.Fatal(r)
	}
	flags := []string{"--trust", "--base", "HEAD^", "--recorded-only", "--proposals", "calls"}
	r = proveResult(t, dir, 1, flags...)
	if r.ProposalsLoaded != 2 || r.Compared != 1 || r.Sources["proposed"] != 1 || r.AI != nil || len(r.Changes) != 1 || r.Changes[0].Input.Source != "proposed" || len(r.Skipped) != 1 || r.Skipped[0].Reason != "base_rejected" {
		t.Fatal(r)
	}
	replay := proveResult(t, dir, 1, strings.Fields(r.Changes[0].Replay)[2:]...)
	if replay.Compared != 1 || replay.Sources["replay"] != 1 || replay.Changes[0].Replay != r.Changes[0].Replay {
		t.Fatal(replay)
	}
	r = proveResult(t, dir, 1, append(flags, "--include-rejected")...)
	if r.Compared != 2 || len(r.Changes) != 2 {
		t.Fatal(r)
	}
	r = proveResult(t, dir, 1, append(flags, "--chosen", "negative")...)
	if len(r.Changes) != 2 || r.Sources["chosen"] != 1 || r.Sources["proposed"] != 1 {
		t.Fatal(r)
	}
	r = proveResult(t, dir, 2, "--base", "HEAD^", "--trust", "--recorded-only", "--proposals", "negative")
	if r.Compared != 0 || r.Status != "inconclusive" {
		t.Fatal(r)
	}
}

func TestProveFailedProposalPreservesReviewedCalls(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const base = `import os
def total(amount):
    if amount == -1:
        os._exit(2)
    return amount + 1
`
	dir := proveRepo(t, "shop.py", base, strings.Replace(base, "+ 1", "+ 2", 1))
	write(t, dir, "chosen", `{"path":"shop.py","function":"total","args":[7]}`)
	write(t, dir, "suggestions", `{"path":"shop.py","function":"total","args":[-1]}`)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--recorded-only", "--chosen", "chosen", "--proposals", "suggestions")
	if r.Compared != 1 || len(r.Changes) != 1 || r.Sources["chosen"] != 1 || len(r.Skipped) == 0 {
		t.Fatal(r)
	}
}
