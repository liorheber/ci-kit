package cli

import (
	"os/exec"
	"reflect"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestProveOneCallerCoversMultipleIndirectFiles(t *testing.T) {
	if exec.Command("node", "-e", "require('node:inspector')").Run() != nil {
		t.Skip("Node inspector unavailable")
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "api.mjs", `import fees from './fees.mjs'
import taxes from './taxes.mjs'
export function price() { return fees.rate + taxes.rate }
`)
	for _, expression := range []string{"5 + 1", "1 + 5"} {
		for _, file := range []string{"fees.mjs", "taxes.mjs"} {
			write(t, dir, file, `const state = {
  get rate() {
    return `+expression+`
  }
}
export default state
`)
		}
		git(t, dir, "add", "api.mjs", "fees.mjs", "taxes.mjs")
		git(t, dir, "commit", "-m", expression)
	}
	args := []string{"--base", "HEAD^", "--trust", "--max-inputs", "1"}
	for _, mode := range [][]string{args, append(args, "--explore")} {
		r := proveResult(t, dir, exitcode.OK, mode...)
		if r.Status != "unchanged" || r.Compared != 1 || r.Targets != 1 || len(r.Skipped) != 0 || len(r.LineCoverage) != 2 {
			t.Fatalf("expected a single comparison of the shared API: %+v", r)
		}
		for i, path := range []string{"fees.mjs", "taxes.mjs"} {
			f := r.LineCoverage[i]
			if f.Path != path || !reflect.DeepEqual(f.Base, []int{3}) || !reflect.DeepEqual(f.Head, []int{3}) ||
				f.VerifiedCaller == nil || f.VerifiedCaller.Path != "api.mjs" || f.VerifiedCaller.Function != "price" {
				t.Fatalf("missing verified caller for %s: %+v", path, f)
			}
		}
	}
}
