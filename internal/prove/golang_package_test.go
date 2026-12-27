package prove

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func goPackageFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.org/cost\n\ngo 1.22\n",
		"config.go": `package cost
const cutoff = 4321
type Entry struct{ Total int ` + "\x60json:\"total\"\x60" + ` }
var ratio = 1
func setRatio(x int) { ratio = x }
`,
		"calc.go": `package cost
func scaled(e Entry) bool { return e.Total*ratio >= cutoff }
func ignored(cutoff int) bool {return cutoff>0}
`,
		"api.go": `package cost
import ("context"; "io")
func Eligible(ctx context.Context, n int) bool {return ctx.Err()==nil && scaled(Entry{n})}
func Copy(w io.Writer,r io.Reader)(int64,error){return io.Copy(w,r)}
`,
	}
	for file, src := range files {
		if err := os.WriteFile(filepath.Join(root, file), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestGoConstantFindsSiblingCallers(t *testing.T) {
	root := goPackageFixture(t)
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	ts, err := goTargets(ctx, root, "config.go", []int{2})
	if err != nil || len(ts) != 2 || ts[0].Name != "scaled" || ts[0].Path != "calc.go" || ts[1].Name != "Eligible" || ts[1].Path != "api.go" {
		t.Fatalf("targets: %v %v", ts, err)
	}
	for i, want := range []string{`[{"total":4321}]`, `["background",4321]`} {
		found := false
		for _, input := range ts[i].Inputs {
			if encode(input.Args) == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s in %s", want, encode(ts[i].Inputs))
		}
	}
}

func TestGoPackageProbe(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go unavailable")
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	root := goPackageFixture(t)
	target := Target{Path: "api.go", Name: "Eligible"}
	args := Input{Args: []any{"background", 3000}}
	out, err := goRun(ctx, root, target, []Input{args, {Step: "setRatio", Args: []any{2}}, args, {Step: "missing", Args: []any{}}})
	if err != nil || out[0].Value != false || out[1].Kind != "return" || out[2].Value != true || out[3].Kind != "unsupported" {
		t.Fatalf("setup: %v %s", err, encode(out))
	}
	target.Name = "Copy"
	out, err = goRun(ctx, root, target, []Input{{Args: []any{"", "abc"}}})
	if err != nil || encode(out[0].Value) != "3" || encode(out[0].After) != `{"args":[{"bytes":"YWJj"},{"bytes":""}]}` {
		t.Fatalf("streams: %v %s", err, encode(out))
	}
	target = Target{Path: "calc.go", Name: "scaled"}
	out, err = goRun(ctx, root, target, []Input{{Args: []any{map[string]int{"total": 3000}}}})
	if err != nil || out[0].Value != false {
		t.Fatalf("sibling package function: %v %s", err, encode(out))
	}
	if n := len(ctx.Value(goCacheKey{}).(*goCache).binaries); n != 1 {
		t.Fatalf("compiled %d probes for one package", n)
	}
	target.Path = "config.go"
	if _, err = goRun(ctx, root, target, []Input{args}); err == nil {
		t.Fatal("accepted wrong source file")
	}
}

func TestGoTestTable(t *testing.T) {
	root := t.TempDir()
	src := `package example_test
import "example.org/example"
func sample(){
 cases:=[]struct{a,b,want string}{
  {"x","y","hidden"},
  {a:"a",b:"b",want:"hidden"},
 }
 for _,v:=range cases{example.Join(v.a,v.b)}
 for _,s:=range []string{"f","g"}{example.Parse(s)}
 example.Bytes([]byte("ok"), []int{2,3})
 for _,v:=range cases{v.a="changed";example.Join(v.a,v.b)}
}
`
	if err := os.WriteFile(filepath.Join(root, "caller_test.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	cases := (&goPackage{name: "example"}).goTestInputs(root, "example.org/example")
	if len(cases["Join"]) != 2 || encode(cases["Join"][0].Args) != `["x","y"]` || encode(cases["Join"][1].Args) != `["a","b"]` || len(cases["Parse"]) != 2 || len(cases["Bytes"]) != 1 || encode(cases["Bytes"][0].Args) != `["b2s=",[2,3]]` {
		t.Fatal(encode(cases))
	}
}

func TestGoUneditedConstantFlowsThroughHelper(t *testing.T) {
	root := goPackageFixture(t)
	ts, err := goTargets(context.Background(), root, "calc.go", []int{2})
	if err != nil || len(ts) != 2 || ts[1].Name != "Eligible" {
		t.Fatalf("targets: %v %v", ts, err)
	}
	for _, input := range ts[1].Inputs {
		if encode(input.Args) == `["background",4321]` {
			return
		}
	}
	t.Errorf("missing boundary in %s", encode(ts[1].Inputs))
}

func TestGoPackageVariableSelector(t *testing.T) {
	roots := [2]string{t.TempDir(), t.TempDir()}
	for i, n := range []string{"12", "13"} {
		for name, body := range map[string]string{
			"cfg.go": "package calc\nvar cfg = struct{ limit int }{" + n + "}\nvar limit = 9\n",
			"check.go": `package calc
func Check(n int)bool {return n >= cfg.limit}
func Ignore(cfg struct{limit int}, n int)bool {return n >= cfg.limit}
`,
		} {
			if err := os.WriteFile(filepath.Join(roots[i], name), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx, cleanup := withGoCache(context.Background())
	defer cleanup()
	unrelated, err := goTargets(ctx, roots[0], "cfg.go", []int{3})
	if err != nil || len(unrelated) != 0 {
		t.Fatalf("selector field indexed as package name: %+v, %v", unrelated, err)
	}
	ts, err := goTargets(ctx, roots[0], "cfg.go", []int{2})
	if err != nil || len(ts) != 1 || ts[0].Name != "Check" || ts[0].Path != "check.go" {
		t.Fatalf("missing caller: %+v, %v", ts, err)
	}
	for _, in := range ts[0].Inputs {
		if in.Source != "generated" || encode(in.Args) != "[12]" {
			continue
		}
		if _, err := exec.LookPath("go"); err != nil {
			t.Skip(err)
		}
		got, why := pair(ctx, roots, ts[0], []Input{in})
		if why != "" || got[0][0].Value != true || got[1][0].Value != false {
			t.Fatalf("expected true to false at cutoff: %+v %s", got, why)
		}
		return
	}
	t.Fatal("missing generated [12]")
}

func TestGoDerivedPackageState(t *testing.T) {
	root := t.TempDir()
	source := `package demo
var inputs = []int{500}
var byID = map[int]int{}
var cached []int
var shadowed = 0
func init(){ build() }
func build(){
    shadowed := 4
    shadowed = inputs[0]
    _ = shadowed
    for _,n:=range inputs {
        byID[n] = n
        cached = append(cached,n)
    }
}
func Find(n int) int {return byID[n]}
func First() int {return cached[0]}
func Unrelated() int {return shadowed}
`
	if err := os.WriteFile(filepath.Join(root, "demo.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	ts, err := goTargets(context.Background(), root, "demo.go", []int{2})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, target := range ts {
		got[target.Name] = true
	}
	if !got["Find"] || !got["First"] || got["Unrelated"] {
		t.Fatal(got)
	}
	plan := prepareAI(aiExcerpts(context.Background(), [2]string{root, root}, []Edit{{"demo.go", 2, 1, 2, 1}}))
	for i, tg := range ts {
		plan.register(tg, i)
	}
	if len(plan.targets) != len(ts) {
		t.Fatal(plan.targets, got)
	}
}
