package cli

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProveJSRecordMethodReplay(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node unavailable")
	}
	const source = `export function accept(account, request) {
  if (account.profile.name.trim().toLowerCase() !== 'member') return false
  if (request.rows[1].label.trim() !== 'draft') return false
  return request.rows[1].points >= 51
}`
	dir := proveRepo(t, "admission.mjs", source, strings.Replace(source, ">=", ">", 1))
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--max-inputs", "8")
	if len(r.Changes) != 1 || r.Compared > 8 {
		t.Fatalf("expected one boundary change: %+v", r)
	}
	c := r.Changes[0]
	args, err := json.Marshal(c.Input.Args)
	if err != nil || string(args) != `[{"profile":{"name":"member"}},{"rows":[null,{"label":"draft","points":51}]}]` ||
		c.Function != "accept" || c.Input.Source != "generated" || c.Before.Value != true || c.After.Value != false ||
		!strings.HasPrefix(c.Replay, "ci-kit prove --trust --base "+r.Base+" --head "+r.Head+" --replay ") {
		t.Fatalf("unexpected call: %+v", c)
	}
	write(t, dir, "admission.mjs", "throw new Error('moved head')\n")
	git(t, dir, "commit", "-am", "move HEAD")
	again := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if again.Compared != 1 || len(again.Changes) != 1 || again.Changes[0].Replay != c.Replay ||
		!reflect.DeepEqual(again.Changes[0].Input.Args, c.Input.Args) ||
		!reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) {
		t.Fatalf("replay mismatch: %+v", again)
	}
}

func TestProveJSNestedFieldsOffline(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node unavailable")
	}
	dir := proveRepo(t, "rates.mjs",
		"export function apply(x) {return x?.customer?.account === 'student' && x?.plan?.months === 7}\n",
		"export function apply(x) {return x?.customer?.account === 'student' && x?.plan?.months === 8}\n")
	result := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust")
	for _, c := range result.Changes {
		if c.Input.Source == "generated" && c.Before.Value == true && c.After.Value == false && c.Replay != "" {
			return
		}
	}
	t.Fatal("missing generated boundary change")
}
