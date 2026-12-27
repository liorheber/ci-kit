package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProveBaseRecording(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	src := "from pathlib import Path\ndef compute(value, *, factor):\n    assert not Path('marker').exists()\n    return value * factor"
	write(t, dir, "calc.py", src+"\n")
	write(t, dir, "workload.py", `from calc import compute
print("test output")
for i in [5, 5]:
    assert compute(i**3, factor=i*2) == 1250
open("marker", "w").close()
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "calc.py", src+" + 1\n")
	write(t, dir, "workload.py", "raise Exception('must use the old workload')\n")
	git(t, dir, "commit", "-am", "head")
	flags := []string{"--base", "HEAD^", "--record", "workload.py", "--recorded-only"}
	proveResult(t, dir, 0, append(flags, "--dry-run")...)
	r := proveResult(t, dir, 1, append(flags, "--trust", "--save-inputs", "seen.jsonl")...)
	if r.Compared != 1 || len(r.Changes) != 1 || r.Sources["recorded"] != 1 || r.Changes[0].Before.Value != 1250.0 || r.Changes[0].After.Value != 1251.0 {
		t.Fatal(r)
	}
	if _, err := os.Stat(filepath.Join(dir, "marker")); !os.IsNotExist(err) {
		t.Fatal("recorder wrote to working tree")
	}
	c := r.Changes[0]
	replay := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
	if replay.Compared != 1 || !reflect.DeepEqual(c.Input.Kwargs, replay.Changes[0].Input.Kwargs) {
		t.Fatal(replay)
	}
}

func TestProveMultiFunctionReplay(t *testing.T) {
	for _, tc := range []struct{ path, runtime, body string }{
		{"cart.py", "python3", "items=[]\ndef add(n): items.append(n)\ndef total(): return sum(items) * 2\n"},
		{"cart.mjs", "node", "const items=[]; export function add(n){items.push(n)}; export function total(){return items.reduce((a,b)=>a+b,0) * 2}"},
		{"cart.go", "go", "package demo\nvar n int\nfunc add(i int){n+=i}\nfunc total() int {return n * 2}\n"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			if _, err := exec.LookPath(tc.runtime); err != nil {
				t.Skip(err)
			}
			dir := proveRepo(t, tc.path, tc.body, strings.Replace(tc.body, "* 2", "* 3", 1))
			write(t, dir, "examples", `{"path":"`+tc.path+`","function":"total","args":[],"setup":[{"function":"add","args":[4]},{"function":"add","args":[7]}]}
{"path":"`+tc.path+`","function":"total","args":[]}`)
			r := proveResult(t, dir, 1, "--base", "HEAD^", "--recorded-only", "--trust", "--inputs", "examples")
			if r.Compared != 2 || len(r.Changes) != 1 || r.Changes[0].Before.Value != 22.0 || r.Changes[0].After.Value != 33.0 {
				t.Fatal(r)
			}
			c := r.Changes[0]
			replay := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
			if replay.Compared != 1 || !reflect.DeepEqual(c.Input.Setup, replay.Changes[0].Input.Setup) {
				t.Fatal(replay)
			}
		})
	}
}

func TestProveNodeWorkload(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	src := "exports.sum = xs => xs.pop() + "
	write(t, dir, "calc.cjs", src+"2;")
	write(t, dir, "workload.cjs", `const {sum} = require('./calc.cjs');
console.log('workload');
for(let x of [5, 5]) if(sum([x*x]) !== 27) throw Error();`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "calc.cjs", src+"3;")
	git(t, dir, "commit", "-am", "head")
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--record", "workload.cjs", "--recorded-only", "--trust")
	if r.Compared != 1 || len(r.Changes) != 1 || r.Changes[0].Before.Value != 27.0 || r.Changes[0].After.Value != 28.0 {
		t.Fatal(r)
	}
}

func TestProveRecordingBindings(t *testing.T) {
	for _, tc := range []struct{ file, script, src, head, work, name, runtime string }{
		{"calc.py", "run.py", "def f(x=2): return x\n", "def f(x=3): return x\n", "from calc import f\nassert f()==2\n", "f", "python3"},
		{"calc.cjs", "run.cjs", "const f=x=>x;module.exports={f,g:f}", "const f=x=>x;module.exports={f,g:x=>x+1}", "const {f,g}=require('./calc.cjs');f(20);g(10)", "g", "node"},
		{"calc.go", "calc_test.go", "package calc\nfunc Plus(x int) int {return x+1}", "package calc\nfunc Plus(x int) int {return x+2}", "package calc\nimport \"testing\"\nfunc TestPlus(t *testing.T){ x:=3; if Plus(x*x)!=10 {t.Fail()} }", "Plus", "go"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			if _, err := exec.LookPath(tc.runtime); err != nil {
				t.Skip(err)
			}
			dir := t.TempDir()
			initGitRepo(t, dir)
			write(t, dir, tc.file, tc.src)
			write(t, dir, tc.script, tc.work)
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-m", "base")
			write(t, dir, tc.file, tc.head)
			git(t, dir, "commit", "-am", "head")
			rec := tc.script
			if tc.runtime == "go" {
				rec = "go:."
			}
			r := proveResult(t, dir, 1, "--base", "HEAD^", "--record", rec, "--recorded-only", "--trust")
			if len(r.Changes) != 1 || r.Changes[0].Function != tc.name || r.Exercised != r.Targets || len(r.Coverage) != r.Targets {
				t.Fatal(r)
			}
			if tc.runtime == "python3" && len(r.Changes[0].Input.Args) != 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestProveInsertionUsesBaseTest(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	src := "export function f(n){\n return false\n}\n"
	write(t, dir, "calc.mjs", src)
	write(t, dir, "calc.test.mjs", "import { f } from './calc.mjs'; f(37);")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "calc.mjs", strings.Replace(src, " return false", " if(n*n===1369) return true\n return false", 1))
	write(t, dir, "calc.test.mjs", "import { f } from './calc.mjs'; f(41);")
	git(t, dir, "commit", "-am", "head")
	preview := proveResult(t, dir, 0, "--base", "HEAD^", "--dry-run")
	if len(preview.Edits) != 1 || preview.Edits[0].BaseCount != 0 || preview.Edits[0].HeadStart != 2 || preview.Edits[0].HeadCount != 1 {
		t.Fatal(preview.Edits)
	}
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust")
	if len(r.Changes) != 1 || r.Changes[0].Input.Source != "test" || r.Sources["test"] != 1 {
		t.Fatal(r)
	}
}

func TestProvePackageTestAssignments(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	original := "module.exports = function(value){return value.startsWith('-') ? 'negative' : 'other'}"
	write(t, dir, "index.js", original)
	write(t, dir, "tests.js", "var measure; if(typeof require === 'function'){measure=require('./')} measure('1.5%');")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "index.js", strings.Replace(original, "'negative'", "'other'", 1))
	git(t, dir, "commit", "-am", "head")
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust")
	for _, c := range r.Changes {
		if c.Input.Args[0] == "-1.5%" && r.Sources["test"] == 1 {
			return
		}
	}
	t.Fatal(r)
}

func TestProveIncompleteCoverage(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const src = "from dataclasses import dataclass, field\n@dataclass\nclass R:\n    data: int = field(repr=False)\ndef value(): return R(1)\ndef stable(): return 3\n"
	dir := proveRepo(t, "values.py", src, strings.Replace(src, "R(1)", "R(2)", 1))
	write(t, dir, "calls", `{"path":"values.py","function":"value","args":[]}
{"path":"values.py","function":"stable","args":[]}`)
	r := proveResult(t, dir, 2, "--base", "HEAD^", "--trust", "--inputs", "calls", "--recorded-only")
	if r.Status != "partial" || r.Exercised != 1 || len(r.Coverage) != 2 || r.Coverage[0].Compared != 0 || r.Coverage[1].Compared != 1 {
		t.Fatal(r)
	}
}

func TestProveRecordSequence(t *testing.T) {
	for _, tc := range []struct{ file, script, runtime, src, work string }{
		{"cart.py", "run.py", "python3", "n=0\ndef add(x):\n global n\n n+=x\ndef total(): return n*2\n", "import cart\ncart.add(3)\ncart.add(3)\nassert cart.total()==12\n"},
		{"cart.cjs", "run.cjs", "node", "let n=0;exports.add=x=>{n+=x};exports.total=()=>n*2;", "const c=require('./cart.cjs');c.add(3);c.add(3);if(c.total()!==12)throw Error()"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			if _, err := exec.LookPath(tc.runtime); err != nil {
				t.Skip(err)
			}
			dir := t.TempDir()
			initGitRepo(t, dir)
			write(t, dir, tc.file, tc.src)
			write(t, dir, tc.script, tc.work)
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-m", "base")
			write(t, dir, tc.file, strings.Replace(tc.src, "*2", "*3", 1))
			git(t, dir, "commit", "-am", "head")
			r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--sequence", "--record", tc.script)
			if r.Compared != 3 || len(r.Changes) != 1 || len(r.Changes[0].Input.Setup) != 2 || r.Changes[0].Before.Value != 12.0 || r.Changes[0].After.Value != 18.0 {
				t.Fatal(r)
			}
			replay := proveResult(t, dir, 1, strings.Fields(r.Changes[0].Replay)[2:]...)
			if replay.Compared != 1 || replay.Changes[0].After.Value != 18.0 {
				t.Fatal(replay)
			}
		})
	}
}

func TestProveNumericScale(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const src = "def weight(n: int, base=100):\n    return round(n / base, 1) >= base\n"
	dir := proveRepo(t, "units.py", src, strings.Replace(src, "round(n / base, 1)", "n / base", 1))
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust")
	for _, c := range r.Changes {
		if c.Input.Args[0] == 9999.0 {
			return
		}
	}
	t.Fatal(r)
}

func TestProvePreservesObjectOrder(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const src = "def f(d=None, **kw): return next(iter(d or kw))\n"
	dir := proveRepo(t, "mod.py", src, strings.Replace(src, "next(iter(d or kw))", "min(d or kw)", 1))
	write(t, dir, "calls", `{"path":"mod.py","function":"f","args":[{"z":1,"a":2}]}
{"path":"mod.py","function":"f","args":[{"a":2,"z":1}]}
{"path":"mod.py","function":"f","args":[],"kwargs":{"z":1,"a":2}}`)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--inputs", "calls", "--recorded-only", "--save-inputs", "saved")
	if r.Compared != 3 || len(r.Changes) != 2 {
		t.Fatal(r)
	}
	for _, c := range r.Changes {
		replay := proveResult(t, dir, 1, strings.Fields(c.Replay)[2:]...)
		if replay.Changes[0].Before.Value != "z" || replay.Changes[0].After.Value != "a" {
			t.Fatal(replay)
		}
	}
	again := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--inputs", "saved", "--recorded-only")
	if again.Compared != 3 || len(again.Changes) != 2 {
		t.Fatal(again)
	}
}

func TestProveRejectsIncompleteSequences(t *testing.T) {
	for _, tc := range []struct{ path, script, runtime, source, work string }{
		{"cart.py", "run.py", "python3", "items=[]\ndef add(x): items.append(x)\ndef found(x): return any(x is y for y in items)\n", "import cart\nx=[]\ncart.add(x)\nassert cart.found(x)\n"},
		{"cart.cjs", "run.cjs", "node", "let n=0;exports.cart=Object.freeze({set:x=>{n=x}});exports.result=()=>n*2", "const c=require('./cart.cjs');c.cart.set(5);c.result()"},
		{"cart.cjs", "run.cjs", "node", "exports.get=function(){return this.rate||0}", "const c=require('./cart.cjs');c.get.call({rate:4})"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			if _, err := exec.LookPath(tc.runtime); err != nil {
				t.Skip(err)
			}
			dir := t.TempDir()
			initGitRepo(t, dir)
			write(t, dir, tc.path, tc.source)
			write(t, dir, tc.script, tc.work)
			git(t, dir, "add", ".")
			git(t, dir, "commit", "-m", "base")
			write(t, dir, tc.path, tc.source+"\n")
			git(t, dir, "commit", "-am", "head")
			var stdout, stderr strings.Builder
			code := Run([]string{"prove", "--cwd", dir, "--json", "--base", "HEAD^", "--trust", "--sequence", "--record", tc.script}, &stdout, &stderr)
			if code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "incomplete recording") {
				t.Fatalf("code %d stdout %s stderr %s", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestProveConstructorError(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const src = "class Cart:\n def __init__(self,n:int):\n  self.n=n\n def total(self): return self.n\n"
	dir := proveRepo(t, "cart.py", src, strings.Replace(src, "  self.n=n", "  if n==1: raise ValueError\n  self.n=n", 1))
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust")
	for _, c := range r.Changes {
		if c.Before.Value == 1.0 && c.After.Kind == "throw" && c.After.Value == "ValueError" {
			return
		}
	}
	t.Fatal(r)
}

func TestProveExportFactory(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip(err)
	}
	src := "function create(x){return function fee(n){return n+x}}\nmodule.exports = create(4)\n"
	dir := proveRepo(t, "prices.cjs", src, strings.Replace(src, "create(4)", "create(5)", 1))
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--max-inputs", "3")
	if len(r.Changes) == 0 || r.Changes[0].Function != "default" {
		t.Fatal(r)
	}
	dir = proveRepo(t, "prices.cjs", src, strings.Replace(src, "create(4)", "create(2+2)", 1))
	r = proveResult(t, dir, 2, "--base", "HEAD^", "--trust")
	if r.Status != "partial" || r.Compared == 0 || r.Skipped[0].Reason != "indirect_exports_only" {
		t.Fatal(r)
	}
}

func TestProvePropertyChain(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	const src = "class Summary:\n def total(self,x): return x + 1\nclass Cart:\n @property\n def summary(self): return Summary()\n"
	dir := proveRepo(t, "cart.py", src, strings.Replace(src, "+ 1", "+ 2", 1))
	write(t, dir, "calls", `{"path":"cart.py","function":"Cart().summary.total","args":[{"args":[]},9]}`)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--inputs", "calls", "--recorded-only")
	replay := proveResult(t, dir, 1, strings.Fields(r.Changes[0].Replay)[2:]...)
	if replay.Changes[0].Before.Value != 10.0 || replay.Changes[0].After.Value != 11.0 {
		t.Fatal(replay)
	}
}

func TestProveChosenAndRecorded(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip(err)
	}
	dir := proveRepo(t, "mod.py", "def cost(n): return n*2\n", "def cost(n): return n*3\n")
	const first = `{"path":"mod.py","function":"cost","args":[0]}`
	const second = `{"path":"mod.py","function":"cost","args":[2]}`
	write(t, dir, "old", first)
	write(t, dir, "choices", first+"\n"+second)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--trust", "--inputs", "old", "--chosen", "choices", "--recorded-only")
	if r.Sources["recorded"] != 1 || r.Sources["chosen"] != 1 || r.Compared != 2 || len(r.Changes) != 1 || r.Changes[0].Input.Source != "chosen" {
		t.Fatal(r)
	}
	replay := proveResult(t, dir, 1, strings.Fields(r.Changes[0].Replay)[2:]...)
	if replay.Compared != 1 || replay.Sources["replay"] != 1 {
		t.Fatal(replay)
	}
}

func TestProveLegacyGoWorkspace(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go")
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "units/limit.go", "package units\nconst Limit = 11\n")
	src := `package price
import "example.org/store/units"
func Active(n int) bool{return n >= units.Limit}
`
	write(t, dir, "price/fee.go", src)
	write(t, dir, "price/fee_test.go", `package price
import "testing"
func TestExample(t *testing.T){ if !Active(11){t.Fatal("unexpected threshold")} }
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "price/fee.go", strings.Replace(src, ">=", ">", 1))
	git(t, dir, "commit", "-am", "head")
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--record", "go:price", "--recorded-only", "--go-import", "example.org/store", "--trust")
	if r.Compared != 1 || len(r.Changes) != 1 || r.Changes[0].Before.Value != true || r.Changes[0].After.Value != false || !strings.Contains(r.Changes[0].Replay, "--go-import example.org/store") {
		t.Fatal(r)
	}
	again := proveResult(t, dir, 1, strings.Fields(r.Changes[0].Replay)[2:]...)
	if again.Changes[0].Replay != r.Changes[0].Replay {
		t.Fatal(again)
	}
}

func TestProveJSExtensionReplay(t *testing.T) {
	if err := exec.Command("node", "-e", "if (typeof require('module').register !== 'function') process.exit(1)").Run(); err != nil {
		t.Skip("Node ESM loader unavailable")
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "amount.mjs", "export default 7")
	src := "import amount from './amount'; export function total(){return amount + 1}"
	write(t, dir, "cart.mjs", src)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "before")
	write(t, dir, "cart.mjs", strings.Replace(src, "+ 1", "+ 2", 1))
	git(t, dir, "commit", "-am", "after")
	write(t, dir, "choices.jsonl", `{"path":"cart.mjs","function":"total","args":[]}`)
	r := proveResult(t, dir, 1, "--base", "HEAD^", "--chosen", "choices.jsonl", "--recorded-only", "--trust", "--resolve-js")
	if len(r.Changes) != 1 || r.Changes[0].Before.Value != float64(8) || !strings.HasSuffix(r.Changes[0].Replay, " --resolve-js") {
		t.Fatal(r)
	}
	again := proveResult(t, dir, 1, strings.Fields(r.Changes[0].Replay)[2:]...)
	if again.Changes[0].After.Value != float64(9) {
		t.Fatal(again)
	}
}
