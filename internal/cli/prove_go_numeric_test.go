package cli

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestProveGoNumericContractReplay(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	// The ordinary map and the numeric collection use the same JSON value.
	// A contract must distinguish them and replay both representations.
	write(t, dir, "sample.go", `package sample
import "math"
func Read() interface{} {return []float64{math.NaN()}}
`)
	write(t, dir, "calls.jsonl", `{"path":"sample.go","function":"Read","args":[],"expect":{"kind":"return","value":[{"$float":"NaN"}],"after":{"numeric_results":{"0":"[]float64"}}}}`)
	git(t, dir, "add", "sample.go", "calls.jsonl")
	git(t, dir, "commit", "-m", "numeric")
	write(t, dir, "sample.go", `package sample
func Read() interface{} {return []map[string]string{{"$float":"NaN"}}}
`)
	git(t, dir, "add", "sample.go")
	git(t, dir, "commit", "-m", "literal")
	r := proveResult(t, dir, 1, "--trust", "--gate", "calls.jsonl", "--recorded-only", "--base", "HEAD^")
	if r.Gate == nil || r.Gate.Status != "blocked" || r.Gate.Verified != 1 || len(r.Changes) != 1 {
		t.Fatalf("numeric result escaped the gate: %+v", r)
	}
	c := r.Changes[0]
	if !reflect.DeepEqual(c.Before.Value, c.After.Value) || c.Before.After == nil || c.After.After != nil ||
		!strings.HasPrefix(c.Replay, "ci-kit prove ") {
		t.Fatalf("missing numeric metadata: %+v", c)
	}
	again := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
	if again.Compared != 1 || len(again.Changes) != 1 || again.Changes[0].Replay != c.Replay ||
		!reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) {
		t.Fatalf("numeric comparison changed on replay: %+v", again)
	}
}
