package prove

import (
	"context"
	"os/exec"
	"strconv"
	"testing"
)

func TestJSInteractionBoundaries(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{"util.mjs": `export function normalize(text, options = {}) {
  return Boolean(options.trim) && text.split(/\r?\n/).includes('') && text.includes('\r\n')
}
export function tokens(input) {
  return input.split(/[-_.]/).some(x => /[A-Z]{2}\d/.test(x)) && /[a-z]\d[A-Z]/.test(input)
}
export function scale(amount, precision) {
  return Number.isInteger(precision) && amount !== 0 && Math.abs(amount) < 1e-10
}
export function repeat(count) {
  while (count--) Math.abs(count)
  return 0
}`})
	ts, err := jsTargets(ctx, root, "util.mjs", []int{2, 5, 8, 11})
	if err != nil || len(ts) != 4 {
		t.Fatal(err, len(ts))
	}
	for _, tg := range ts {
		if len(tg.Inputs) == 0 || len(tg.Inputs) > 104 {
			t.Fatal(tg.Name, len(tg.Inputs))
		}
		if tg.Name == "repeat" {
			for _, in := range tg.Inputs {
				if n, err := strconv.Atoi(encode(in.Args[0])); err != nil || n < 0 || n > 1024 {
					t.Fatal("unsafe countdown", in)
				}
			}
			continue
		}
		out, err := jsRun(ctx, root, tg, tg.Inputs)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, got := range out {
			if got.Kind == "return" && got.Value == true {
				found = true
				break
			}
		}
		if !found {
			t.Fatal(tg.Name, "missing boundaries")
		}
	}
}

func TestJSTypedInteractionRestrictions(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run() != nil {
		t.Skip("requires Node TypeScript")
	}
	root := nodeFixture(t, map[string]string{"api.mts": `export function select(text:'abc'|'a', flag:false, weight:0.5|1) {
   return [text.split('\n'),flag,Math.round(weight)]
 }`})
	ts, err := jsTargets(context.Background(), root, "api.mts", []int{2})
	if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 {
		t.Fatal(err, len(ts))
	}
	for _, in := range ts[0].Inputs {
		if (in.Args[0] != "abc" && in.Args[0] != "a") || in.Args[1] != false || (encode(in.Args[2]) != "0.5" && encode(in.Args[2]) != "1") {
			t.Fatal("widened literal domain", in)
		}
	}
}
