package prove

import (
	"context"
	"os/exec"
	"testing"
)

func TestTypeScriptLocalEnumDependency(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript || !require('node:module').registerHooks)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript hooks")
	}
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"package.json": `{"type":"module"}`,
		"prices.ts":    "import {Unit} from './types';\nexport function total(qty:number) { return qty * Unit.Box }",
		"types.ts":     "export enum Unit { Each=1, Box=12 }",
	})
	ts, err := jsTargets(ctx, root, "prices.ts", []int{2})
	if err != nil || len(ts) != 1 || ts[0].Name != "total" {
		t.Fatal(err, ts)
	}
	out, err := jsRun(ctx, root, ts[0], []Input{{Args: []any{4}}})
	if err != nil || len(out) != 1 || encode(out[0].Value) != "48" {
		t.Fatal(err, out)
	}
}
