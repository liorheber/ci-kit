package cli

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProvePythonNestedDictionaryReplay(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	const source = `def admit(request):
    settings = request["account"]["settings"]
    if settings.get("tier") != "team":
        return False
    quota = settings["limits"]
    if quota["unit"] != "minutes":
        return False
    remaining = quota["remaining"]
    return remaining >= 37
`
	dir := proveRepo(t, "admission.py", source, strings.Replace(source, ">=", ">", 1))
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--max-inputs", "8")
	if len(r.Changes) != 1 || r.Compared > 8 {
		t.Fatalf("expected one boundary change: %+v", r)
	}
	c := r.Changes[0]
	args, err := json.Marshal(c.Input.Args)
	if err != nil || string(args) != `[{"account":{"settings":{"limits":{"remaining":37,"unit":"minutes"},"tier":"team"}}}]` ||
		c.Function != "admit" || c.Input.Source != "generated" || c.Before.Value != true || c.After.Value != false ||
		!strings.HasPrefix(c.Replay, "ci-kit prove --trust --base "+r.Base+" --head "+r.Head+" --replay ") {
		t.Fatalf("unexpected call: %+v", c)
	}
	write(t, dir, "admission.py", "raise RuntimeError('moved head')\n")
	git(t, dir, "commit", "-am", "move HEAD")
	again := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
	if again.Compared != 1 || len(again.Changes) != 1 || again.Changes[0].Replay != c.Replay ||
		!reflect.DeepEqual(again.Changes[0].Input.Args, c.Input.Args) ||
		!reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) {
		t.Fatalf("replay mismatch: %+v", again)
	}
}
