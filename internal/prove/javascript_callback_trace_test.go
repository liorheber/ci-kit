package prove

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestJSCallbackTraceReplay(t *testing.T) {
	for _, file := range []string{"events.mjs", "events.ts"} {
		t.Run(file, func(t *testing.T) {
			params := "n, emit"
			if file == "events.ts" {
				if exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run() != nil {
					t.Skip("requires Node TypeScript support")
				}
				params = "n: number, emit: (data: object) => void"
			}
			const body = `
    const data = {units:n+3};
    emit(data);
    data.units = 0;
    await Promise.resolve();
    emit(data);
    return 7;
}`
			source := "export async function processItems(" + params + ") {" + body
			roots := [2]string{nodeFixture(t, map[string]string{file: source}), nodeFixture(t, map[string]string{file: strings.Replace(source, "n+3", "n+4", 1)})}
			ctx := context.Background()
			targets, err := jsTargets(ctx, roots[0], file, []int{2})
			if err != nil || len(targets) != 1 {
				t.Fatal(err, encode(targets))
			}
			target := targets[0]
			if len(target.Inputs) == 0 || !target.Inputs[0].Typed || encode(target.Inputs[0].Args) != `[1,{"$callback":"trace"}]` {
				t.Fatal(encode(target.Inputs))
			}
			target.Inputs = target.Inputs[:1]
			report := Report{Sources: map[string]int{}}
			run := comparison{Report: &report, ctx: ctx, roots: roots}
			run.batch(target, &Coverage{Path: target.Path, Function: target.Name})
			if len(report.Changes) != 1 {
				t.Fatal(encode(report))
			}
			c := report.Changes[0]
			if encode(c.Before.Value) != "7" || encode(c.After.Value) != "7" ||
				encode(c.Before.After) != `{"callbacks":[{"args":[{"units":4}],"index":1},{"args":[{"units":0}],"index":1}]}` ||
				encode(c.After.After) != `{"callbacks":[{"args":[{"units":5}],"index":1},{"args":[{"units":0}],"index":1}]}` {
				t.Fatal(encode(c))
			}
			_, token, _ := strings.Cut(c.Replay, "--replay ")
			calls, err := loadCases(Options{Replay: token})
			if err != nil || len(calls) != 1 || !calls[0].Typed {
				t.Fatal(err, encode(calls))
			}
			again, reason := pair(ctx, roots, target, []Input{calls[0].Input})
			if reason != "" || encode(again[0][0]) != encode(c.Before) || encode(again[1][0]) != encode(c.After) {
				t.Fatal(reason, encode(again))
			}
		})
	}
}

func TestJSCallbackTraceBounds(t *testing.T) {
	root := nodeFixture(t, map[string]string{"trace.mjs": `
export function fire(mode, cb, next) {
  switch(mode) {
    case 0: return;
    case 1: cb({get text() { throw Error("not data") }}); break;
    case 2: for(let i=0;i<65;i++) cb(i); break;
    case 3: const a=[]; a.push(a); cb(a); break;
    case 4: next?.(null); cb('done'); break;
    case 5: cb('x'.repeat(9000)); break;
    case 6: return cb;
  }
}
`})
	var inputs []Input
	for i := 0; i < 7; i++ {
		var in Input
		if err := json.Unmarshal([]byte(`{"typed":true,"args":[`+encode(i)+`,{"$callback":"trace"},{"$callback":"trace"}]}`), &in); err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, in)
	}
	inputs[6].Typed = false
	out, err := jsRun(context.Background(), root, Target{Path: "trace.mjs", Name: "fire"}, inputs)
	if err != nil || len(out) != 7 {
		t.Fatal(err, encode(out))
	}
	for _, i := range []int{0, 1, 2, 3, 5} {
		if out[i].Kind != "unsupported" {
			t.Fatal(i, encode(out[i]))
		}
	}
	if encode(out[4].After) != `{"callbacks":[{"args":[null],"index":2},{"args":["done"],"index":1}]}` || encode(out[6].Value) != `{"$callback":"trace"}` {
		t.Fatal(encode(out))
	}
}
