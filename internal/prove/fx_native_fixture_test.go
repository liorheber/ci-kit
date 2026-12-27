package prove

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFXNativeFixtureAllowlist(t *testing.T) {
	allowed := map[string]int{}
	for _, ext := range []string{"go", "mjs", "cjs", "js", "ts", "mts", "cts", "py", "java"} {
		for _, name := range []string{"read", "Box.Read", "Box.prototype.read"} {
			allowed["a."+ext+"\x00"+name] = 0
		}
	}
	wrap := func(ext, fixture string) string {
		return `{"path":"a.` + ext + `","function":"read","typed":true,"args":[` + fixture + `]}`
	}
	const trace = `{"$callback":"trace"}`
	const ptr = `{"$as":"*int64","value":10}`
	var accepted []string
	for _, ext := range []string{"mjs", "cjs", "js", "ts", "mts", "cts"} {
		accepted = append(accepted, wrap(ext, `3,`+trace))
	}
	for _, f := range []string{
		ptr, `{"$settable":0}`, `{"$pointer":true}`, `{"$settable":"go"}`, `{"$pointer":-1.25}`,
		`{"$as":"string","value":"a"}`, `{"$as":"*bool","value":false}`, `{"$as":"int","value":-1}`,
		`{"$as":"byte","value":255}`, `{"$as":"rune","value":-1}`, `{"$as":"uint","value":0}`,
		`{"$as":"uint64","value":18446744073709551615}`, `{"$as":"int64","value":-9223372036854775808}`,
		`{"$as":"float32","value":1.25}`, `{"$as":"*float64","value":1e308}`,
	} {
		accepted = append(accepted, wrap("go", f))
	}
	for _, raw := range accepted {
		if c, ok := fxCall(raw, allowed); !ok || !c.Typed || c.Source != "ai" {
			t.Errorf("rejected %s", raw)
		}
		if _, ok := aiCall(raw); ok {
			t.Errorf("ordinary chooser admitted %s", raw)
		}
	}
	bad := []string{wrap("java", ptr), wrap("py", ptr), wrap("go", trace), wrap("js", ptr), wrap("ts", `{"$callback":"identity"}`),
		wrap("mjs", `{"$callback":"trace","args":[]}`), wrap("ts", `{"$callback":"trace","\u0024callback":"trace"}`),
		wrap("ts", `{"$callback":["trace"]}`), wrap("cjs", `{"$callback":null}`), wrap("js", `{"$date":"2026-12-25"}`),
		wrap("js", strings.Repeat(trace+",", 16)+trace),
	}
	for _, fixture := range []string{
		`{"$settable":null}`, `{"$pointer":[]}`, `{"$settable":{"$struct":{"X":1}}}`, `{"$pointer":{"$pointer":1}}`,
		`{"$settable":1,"other":2}`, `{"$pointer":1e999}`, `{"$pointer":18446744073709551616}`,
		`{"$pointer":-9223372036854775809}`, `{"$as":"int64"}`, `{"$as":"*","value":1}`,
		`{"$as":"**string","value":"x"}`, `{"$as":"reflect","value":1}`, `{"$as":"[]byte","value":"YQ=="}`,
		`{"$as":"bool","value":1}`, `{"$as":"int","value":1.1}`, `{"$as":"*int64","value":"1"}`,
		`{"$as":"uint8","value":-1}`, `{"$as":"int8","value":128}`, `{"$as":"byte","value":256}`,
		`{"$as":"float32","value":1e80}`, `{"$as":"int64","value":null}`, `{"$as":"int64","value":1,"extra":0}`,
		`{"$as":"uint64","value":{"$pointer":1}}`, `{"$as":"int64","Value":1}`, `{"$as":"string","value":"\u0067hp_example"}`,
		`{"$new":"C"}`, `{"$struct":{}}`, `{"$out":"int"}`, `{"$clock":"2020-01-01T00:00:00Z"}`,
	} {
		bad = append(bad, wrap("go", fixture))
	}
	for ext, fixture := range map[string]string{"go": ptr, "js": trace} {
		valid := wrap(ext, fixture)
		for _, name := range []string{"Box.Read", "Box.prototype.read"} {
			bad = append(bad, strings.Replace(valid, "read", name, 1))
		}
		bad = append(bad, wrap(ext, `{"nested":`+fixture+`}`), wrap(ext, `[`+fixture+`]`), wrap(ext, fixture+`,{"nested":{"$invalid":0}}`), wrap(ext, "1"),
			strings.Replace(valid, `"typed":true,`, "", 1),
			strings.Replace(valid, `"typed":true`, `"typed":true,"prior_args":[[1]]`, 1),
			strings.Replace(valid, `"typed":true`, `"typed":true,"setup":[{"function":"read","args":[]}]`, 1))
	}
	for _, raw := range bad {
		if _, ok := fxCall(raw, allowed); ok {
			t.Errorf("admitted %s", raw)
		}
	}
}

func TestFXNativeFixtureReplay(t *testing.T) {
	check := func(t *testing.T, ctx context.Context, roots [2]string, path, fn, args, expected string) {
		t.Helper()
		raw := `{"path":"` + path + `","function":"` + fn + `","typed":true,"args":` + args + `}`
		call, ok := fxCall(raw, map[string]int{path + "\x00" + fn: 0})
		if !ok {
			t.Fatalf("rejected %s", raw)
		}
		target := Target{Path: path, Name: fn, Inputs: []Input{call.Input}}
		r := Report{Sources: map[string]int{}}
		run := comparison{Report: &r, ctx: ctx, roots: roots}
		run.batch(target, &Coverage{Path: path, Function: fn})
		if len(r.Changes) != 1 || r.Sources["ai"] != 1 {
			t.Fatal(encode(r))
		}
		change := r.Changes[0]
		if encode(change.Before.Value) != "7" || encode(change.After.Value) != "7" || !strings.Contains(encode(change.Before.After), expected) {
			t.Fatal(encode(change))
		}
		_, token, _ := strings.Cut(change.Replay, "--replay ")
		cases, err := loadCases(Options{Replay: token})
		if err != nil || len(cases) != 1 || inputKey(cases[0].Input) != inputKey(call.Input) {
			t.Fatal(err, encode(cases))
		}
		replay, reason := pair(pairedContext(ctx, 1), roots, target, []Input{cases[0].Input})
		if reason != "" || encode(replay[0][0]) != encode(change.Before) || encode(replay[1][0]) != encode(change.After) {
			t.Fatal(reason, encode(replay))
		}
	}
	for _, path := range []string{"a.mjs", "a.ts"} {
		t.Run(path, func(t *testing.T) {
			params := "emit"
			if path == "a.ts" {
				if exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run() != nil {
					t.Skip("requires Node TypeScript support")
				}
				params = "emit: (n: number) => void"
			}
			code := "export function run(" + params + "){emit(3);return 7}"
			roots := [2]string{nodeFixture(t, map[string]string{path: code}), nodeFixture(t, map[string]string{path: strings.Replace(code, "emit(3)", "emit(5)", 1)})}
			check(t, context.Background(), roots, path, "run", `[{"$callback":"trace"}]`, `"args":[3]`)
		})
	}
	t.Run("go", func(t *testing.T) {
		if _, err := exec.LookPath("go"); err != nil {
			t.Skip(err)
		}
		const code = `package fx
import "reflect"
func Set(v reflect.Value)int{v.SetInt(3);return 7}
func Ptr(v reflect.Value)int{v.Elem().SetInt(3);return 7}
func As(v any)int{*v.(*int64)=3;return 7}
func Literal(v map[string]any)any{return v}
func Fields(v map[string]any,w any)any{return v}
`
		roots := [2]string{t.TempDir(), t.TempDir()}
		ctx, cleanup := withGoCache(context.Background())
		defer cleanup()
		for i, source := range []string{code, strings.ReplaceAll(code, "3", "5")} {
			if err := os.WriteFile(filepath.Join(roots[i], "a.go"), []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
		}
		check(t, ctx, roots, "a.go", "Set", `[{"$settable":1}]`, `"value":3`)
		check(t, ctx, roots, "a.go", "Ptr", `[{"$pointer":1}]`, `"value":3`)
		check(t, ctx, roots, "a.go", "As", `[{"$as":"*int64","value":1}]`, `"value":3`)
		var batch []Input
		for _, arg := range []string{`{"$as":"int","value":3}`, `{"$pointer":3}`, `{"$settable":3}`} {
			var in Input
			if err := json.Unmarshal([]byte(`{"args":[`+arg+`]}`), &in); err != nil {
				t.Fatal(err)
			}
			batch = append(batch, in)
			in.Typed = true
			batch = append(batch, in)
		}
		batch = append(batch, Input{Typed: true, Step: "Fields", Args: []any{map[string]any{"$custom": true}, map[string]any{"$out": "int"}}})
		out, err := goRun(ctx, roots[0], Target{Path: "a.go", Name: "Literal"}, batch)
		if err != nil || len(out) != len(batch) {
			t.Fatal(err, encode(out))
		}
		for i, v := range out {
			if i%2 == 0 && (v.Kind != "return" || encode(v.Value) != encode(batch[i].Args[0])) || i%2 == 1 && (v.Kind != "unsupported" || v.Value != "go_argument") {
				t.Fatal(i, encode(v))
			}
		}
	})
}
