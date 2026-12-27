package cli

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestProveESMRecording(t *testing.T) {
	if err := exec.Command("node", "-e", "if (!require('node:module').registerHooks || !process.features.typescript) process.exit(1)").Run(); err != nil {
		t.Skip("requires Node with synchronous hooks and TS support")
	}
	for _, ext := range []string{".mjs", ".mts", ".js", ".ts"} {
		t.Run(ext, func(t *testing.T) {
			dir := t.TempDir()
			initGitRepo(t, dir)
			file, workload := "fees"+ext, "examples/run"+ext
			write(t, dir, "package.json", `{"type":"module"}`)
			arg := "xs"
			if strings.HasSuffix(ext, "ts") {
				arg = "xs: number[]"
			}
			src := `if (globalThis.loaded) throw Error("evaluated twice")
globalThis.loaded = true;
export const amount = (` + arg + `) => xs.pop();
export default function fee(n) { return n + 3 }
`
			write(t, dir, file, src)
			write(t, dir, workload, `import fee, { amount as price } from '../`+file+`';
import * as ns from '../`+file+`';
if (fee(price([37])) !== 40 || ns.amount([8]) !== 8) throw Error();
`)
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-m", "base")
			write(t, dir, file, strings.Replace(src, "+ 3", "+ 4", 1))
			write(t, dir, workload, `throw Error("head workload must not run")`)
			git(t, dir, "commit", "-am", "head")
			preview := proveResult(t, dir, 0, "--base", "HEAD^", "--dry-run")
			if !reflect.DeepEqual(preview.BaseProject.Workloads, []string{workload}) {
				t.Fatal(preview.BaseProject)
			}
			report := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--record", workload, "--sequence")
			if report.Compared != 3 || report.Sources["recorded"] != 3 || len(report.Changes) != 1 {
				t.Fatal(report)
			}
			c := report.Changes[0]
			if c.Function != "default" || c.Before.Value != 40.0 || c.After.Value != 41.0 ||
				len(c.Input.Setup) != 1 || c.Input.Setup[0].Function != "amount" ||
				!reflect.DeepEqual(c.Input.Setup[0].Args, []any{[]any{37.0}}) {
				t.Fatal(c)
			}
			replay := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
			if replay.Compared != 1 || !reflect.DeepEqual(replay.Changes[0].Input.Setup, c.Input.Setup) {
				t.Fatal(replay)
			}
		})
	}
}
