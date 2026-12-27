package cli

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProveGoCallerWithPrivateState(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	const src = `package store
type cache struct{ current *int }
func (c *cache) read() int {return *c.current + 1}
func Lookup(k int) int { c:=cache{current:&k}; return c.read() }
`
	for _, change := range []string{"+ 2", "+ 0 + 1"} {
		dir := proveRepo(t, "store/cache.go", src, strings.Replace(src, "+ 1", change, 1))
		code := exitcode.Findings
		if change != "+ 2" {
			code = exitcode.Error
		}
		r := proveResult(t, dir, code, "--base", "HEAD^", "--trust", "--max-inputs", "2")
		if r.Exercised != 1 || len(r.Coverage) != 2 {
			t.Fatalf("expected one direct comparison target: %+v", r)
		}
		c := r.Coverage[0]
		if c.Function != "cache.read" || c.Compared != 0 || c.EnteredVia == nil || c.EnteredVia.Function != "Lookup" || c.Rejections["nil_pointer"] == 0 {
			t.Fatalf("missing indirect evidence %+v", c)
		}
		if change != "+ 2" {
			if r.Status != "partial" || len(r.Changes) != 0 {
				t.Fatalf("caller entry was treated as a pass %+v", r)
			}
			continue
		}
		if len(r.Changes) == 0 || r.Changes[0].Function != "Lookup" {
			t.Fatalf("missing caller change %+v", r)
		}
		replay := proveResult(t, dir, exitcode.Findings, strings.Fields(r.Changes[0].Replay)[2:]...)
		if replay.Exercised != 1 || len(replay.Changes) != 1 || replay.Changes[0].Replay != r.Changes[0].Replay {
			t.Fatal("caller did not replay independently")
		}
	}
}

func TestProveGoNestedPointerReplay(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip(err)
	}
	const src = `package store
type Stats struct { Count *int ` + "`json:\"count\"`" + ` }
type Detail struct { Flags *Stats ` + "`json:\"flags\"`" + ` }
type Request struct{ *Stats; Meta *Detail; Next *Request; hidden *int }
func (r *Request) Total() int {return *r.Count + *r.Meta.Flags.Count + 1}
`
	dir := proveRepo(t, "store/amount.go", src, strings.Replace(src, "+ 1}", "+ 2}", 1))
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--max-inputs", "2")
	if len(r.Changes) != 1 || r.Changes[0].Function != "Request.Total" {
		t.Fatalf("missing comparison %+v", r)
	}
	change := r.Changes[0]
	data, _ := json.Marshal(change.Input.Args)
	if string(data) != `[{"Meta":{"flags":{"count":1}},"count":1}]` {
		t.Fatalf("unexpected arguments %s", data)
	}
	replay := proveResult(t, dir, exitcode.Findings, strings.Fields(change.Replay)[2:]...)
	if replay.Compared != 1 || len(replay.Changes) != 1 || replay.Changes[0].Replay != change.Replay {
		t.Fatal("nested values did not replay")
	}
}
