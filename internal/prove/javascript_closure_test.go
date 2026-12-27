package prove

import (
	"context"
	"encoding/json"
	"os/exec"
	"testing"
)

func TestInvokeValidation(t *testing.T) {
	for _, body := range []string{
		`{"path":"a.go","function":"F","args":[],"then":[{"invoke":[]}]}`,
		`{"path":"a.py","function":"f","args":[],"then":[{"invoke":[]}]}`,
		`{"path":"a.ts","function":"f","args":[],"then":[{"invoke":null}]}`,
		`{"path":"a.js","function":"f","args":[],"then":[{"invoke":[0],"property":"_fn"}]}`,
		`{"path":"a.js","function":"f","args":[],"then":[{"function":"eval","args":[]}]}`,
		`{"path":"a.py","function":"f","typed":true,"receiver":{"$class":"A"},"args":[],"prepare":[{"property":"b"}]}`,
	} {
		var c Case
		if err := json.Unmarshal([]byte(body), &c); err != nil || c.validate() == nil {
			t.Errorf("invalid case %s: %v", body, err)
		}
	}
}

func TestJSClosureMutation(t *testing.T) {
	root := nodeFixture(t, map[string]string{"plan.cjs": `exports.select = x => y => async z => { z.value=x+y; return Object.keys(z) }`})
	var c Case
	raw := `{"path":"plan.cjs","function":"select","args":[1],"then":[{"invoke":[2]},{"invoke":[{"z":1,"a":0}]}]}`
	if err := json.Unmarshal([]byte(raw), &c); err != nil || c.validate() != nil {
		t.Fatal(c, err)
	}
	if _, ok := aiCall(raw); ok {
		t.Fatal("model selected a follow-up")
	}
	inputs := []Input{c.Input, {Args: []any{1}, Then: []Operation{{Invoke: json.RawMessage("[2]")}}}}
	got, err := jsRun(context.Background(), root, Target{Path: c.Path, Name: c.Function}, inputs)
	if err != nil || len(got) != 2 || encode(got[0].Value) != `["z","a","value"]` || encode(got[0].After) != `{"args":[1],"then":[{"invoke":[2]},{"invoke":[{"a":0,"value":3,"z":1}]}]}` || got[1].Kind != "unsupported" {
		t.Fatal(encode(got), err)
	}
}

func TestTypedReturnedFunction(t *testing.T) {
	root := nodeFixture(t, map[string]string{"plan.ts": `export const makeDiscount = (rate: number) => (total: number) => total >= 47 ? rate : 0;`})
	if err := exec.Command("node", "-e", "if (!process.features.typescript) process.exit(1)").Run(); err != nil {
		t.Skip("Node with TS support required")
	}
	targets, err := jsTargets(context.Background(), root, "plan.ts", []int{1})
	if err != nil || len(targets) != 1 {
		t.Fatal(targets, err)
	}
	var hit bool
	for _, in := range targets[0].Inputs {
		if len(in.Then) == 0 {
			continue
		}
		var args []float64
		if err := json.Unmarshal(in.Then[0].Invoke, &args); err != nil || len(args) != 1 {
			t.Fatalf("bad typed invocation %s", encode(in))
		}
		if args[0] == 47 {
			hit = true
		}
	}
	if !hit {
		t.Fatal("missing returned function boundary")
	}
}
