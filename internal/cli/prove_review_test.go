package cli

import (
	"os/exec"
	"testing"
)

func TestProveReviewOnly(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	for _, key := range []string{"JEV_API_KEY", "TYPESAFE_API_KEY", "AI_GATEWAY_API_KEY"} {
		t.Setenv(key, "")
	}
	dir := proveRepo(t, "app.py", "def fee(): return 5\n", "def fee(): return 7\n")
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--ai", "--llm", "off", "--decision-provider", "typesafe")
	if r.AI != nil || r.Decisions == nil || r.Decisions.Status != "missing_credentials" || len(r.Changes) != 1 || r.Sources["ai"] != 0 {
		t.Fatal(r)
	}
}
