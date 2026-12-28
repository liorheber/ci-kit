package testcheck

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/liorheber/ci-kit/internal/githubx"
)

type fixture struct {
	t   *testing.T
	dir string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fixtures use POSIX links and shells")
	}
	f := fixture{t, t.TempDir()}
	f.git("init", "-q", "-b", "main")
	f.git("config", "user.email", "dev@example.test")
	f.git("config", "user.name", "Dev")
	return f
}

func (f fixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

func (f fixture) write(files map[string]string) {
	f.t.Helper()
	for name, data := range files {
		p := filepath.Join(f.dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f fixture) commit(files map[string]string) {
	f.t.Helper()
	f.write(files)
	f.git("add", "-A")
	f.git("commit", "-qm", "change")
}

func (f fixture) run(o Options) Report {
	f.t.Helper()
	r, err := f.try(o)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f fixture) try(o Options) (Report, error) {
	if o.Cwd == "" {
		o.Cwd = f.dir
	}
	if o.Base == "" {
		o.Base = "HEAD~1"
	}
	o.Head = "HEAD"
	if o.Timeout == 0 {
		o.Timeout = 3 * time.Minute
	}
	return Run(context.Background(), o)
}

func expect(t *testing.T, r Report, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	for _, test := range r.Tests {
		got[test.ID] = test.Verdict
	}
	for id, v := range want {
		if got[id] != v {
			t.Errorf("%s: got %q, want %q", id, got[id], v)
		}
	}
	if len(got) != len(want) || t.Failed() {
		for _, test := range r.Tests {
			t.Logf("%s %s %s %+v %+v", test.ID, test.Verdict, test.Reason, test.Before, test.After)
		}
		t.Fatalf("got %d tests, want %d. Runs %+v", len(got), len(want), r.Runs)
	}
}

func needs(t *testing.T, program string) {
	t.Helper()
	if _, err := exec.LookPath(program); err != nil {
		t.Skip(program + " is not installed")
	}
}

func goTest(bodies ...string) string {
	return "package shop\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"path/filepath\"\n\t\"testing\"\n)\n\nvar _, _, _ = os.Args, exec.ErrDot, filepath.Separator\n\n" + strings.Join(bodies, "\n\n") + "\n"
}

const kept = `func TestKept(t *testing.T) {
	if Price(1) != 1 { t.Fatal() }
}`

func TestGoVerdicts(t *testing.T) {
	f := newFixture(t)
	counter := filepath.Join(t.TempDir(), "runs")
	t.Setenv("FIXTURE_COUNTER", counter)
	t.Setenv("GITHUB_TOKEN", "fixture-should-never-leak")
	f.commit(map[string]string{
		"go.mod":        "module shop\n\ngo 1.22\n",
		"price.go":      "package shop\n\nfunc Price(n int) int { return n }\n\nfunc First(s []int) int { return s[0] }\n",
		"price_test.go": goTest(kept, "func TestMoved(t *testing.T) {\n\t_ = Price(1)\n}"),
	})
	f.commit(map[string]string{
		"price.go": "package shop\n\nfunc Price(n int) int {\n\tif n >= 20 {\n\t\treturn n - 2\n\t}\n\treturn n\n}\n\nfunc First(s []int) int {\n\tif len(s) == 0 {\n\t\treturn 0\n\t}\n\treturn s[0]\n}\n\nfunc Fee() int { return 1 }\n",
		"price_test.go": goTest("func TestKept(t *testing.T) {\n\n\tif   Price(1) != 1 { t.Fatal() }\n}",
			`func TestDiscount(t *testing.T) {
	if got := Price(20); got != 18 { t.Fatalf("got %d, want 18", got) }
}`, `func TestSmallOrder(t *testing.T) {
	if Price(5) != 5 { t.Fatal() }
}`, `// test-check: allow Small orders must stay the same.
func TestStable(t *testing.T) {
	if Price(6) != 6 { t.Fatal() }
}`, `func TestEmpty(t *testing.T) {
	if First(nil) != 0 { t.Fatal() }
}`, `func TestAfterPanic(t *testing.T) {
	if Price(7) != 7 { t.Fatal() }
}`, `func TestFlaky(t *testing.T) {
	name := os.Getenv("FIXTURE_COUNTER")
	raw, _ := os.ReadFile(name)
	os.WriteFile(name, append(raw, 'x'), 0o600)
	if len(raw) == 1 { t.Fatal("second run") }
}`, `func TestBroken(t *testing.T) { t.Fatal("always") }`,
			`func TestSkips(t *testing.T) { t.Skip() }`,
			`func TestSecret(t *testing.T) {
	if os.Getenv("GITHUB_TOKEN") != "" || Price(30) != 28 { t.Fatal("token or price") }
}`),
		"moved_test.go": goTest("func TestMoved(t *testing.T) {\n\t_ = Price(1)\n}"),
		"fee_test.go":   goTest("func TestFee(t *testing.T) {\n\tif Fee() != 1 { t.Fatal() }\n}"),
	})
	status, refs := f.git("status", "--porcelain"), f.git("for-each-ref")+f.git("worktree", "list")
	r := f.run(Options{})
	expect(t, r, map[string]string{
		"price_test.go::TestDiscount": FailsBefore, "price_test.go::TestSmallOrder": PassesBefore, "price_test.go::TestStable": Accepted,
		"price_test.go::TestEmpty": FailsBefore, "price_test.go::TestAfterPanic": PassesBefore, "price_test.go::TestFlaky": Flaky,
		"price_test.go::TestBroken": FailsAfter, "price_test.go::TestSkips": Skipped, "price_test.go::TestSecret": FailsBefore,
		"fee_test.go::TestFee": NotComparable,
	})
	if r.Status != "review" || !r.OK {
		t.Fatal(r.Status, r.OK)
	}
	for _, test := range r.Tests {
		switch test.Name {
		case "TestDiscount":
			if test.Before.Message != "price_test.go:18: got 20, want 18" || test.After.Passed != 3 || test.Line != 17 {
				t.Errorf("%+v %+v", test, test.Before)
			}
		case "TestFee":
			if !strings.Contains(test.Before.Message, "undefined: Fee") || strings.Contains(test.Before.Message, "ci-kit-test-check") {
				t.Error(test.Before.Message)
			}
		}
	}
	if f.git("status", "--porcelain") != status || f.git("for-each-ref")+f.git("worktree", "list") != refs {
		t.Fatal("the checkout changed")
	}
	os.Remove(counter)
	// Git hooks export variables that point every child at the checkout.
	t.Setenv("GIT_DIR", filepath.Join(f.dir, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(f.dir, ".git/index"))
	stale := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(f.dir, "price.go"), stale, stale); err != nil {
		t.Fatal(err)
	}
	index, _ := os.ReadFile(filepath.Join(f.dir, ".git/index"))
	defer func() {
		if now, _ := os.ReadFile(filepath.Join(f.dir, ".git/index")); string(now) != string(index) {
			t.Error("the index changed")
		}
	}()
	strict := f.run(Options{Strict: true, Only: []string{"price_test.go::TestSmallOrder"}, Repeat: 1})
	if strict.OK || len(strict.Tests) != 1 || strict.Tests[0].After.Runs != 1 {
		t.Fatalf("%+v", strict)
	}
	// A finished pair of runs is proof, even in strict mode.
	if one := f.run(Options{Strict: true, Only: []string{"price_test.go::TestDiscount"}}); one.Status != "confirmed" || !one.OK {
		t.Fatalf("%+v", one)
	}
	if _, err := f.try(Options{Only: []string{"price_test.go::TestTypo"}}); err == nil {
		t.Fatal("accepted an unknown test")
	}
	// An existing test can be checked on request.
	if one := f.run(Options{Only: []string{"price_test.go::TestKept"}, Repeat: 1}); one.Tests[0].Change != "unchanged" || one.Tests[0].Verdict != PassesBefore {
		t.Fatalf("%+v", one.Tests[0])
	}
}

func TestMovedAndPreview(t *testing.T) {
	f := newFixture(t)
	moved := "func TestMoved(t *testing.T) {\n\t_ = Price(1)\n}"
	f.commit(map[string]string{"go.mod": "module shop\n", "price.go": "package shop\n\nfunc Price(n int) int { return n }\n", "old_test.go": goTest(moved)})
	os.Remove(filepath.Join(f.dir, "old_test.go"))
	f.commit(map[string]string{"new_test.go": goTest(moved, strings.Repeat("// filler so Git sees a new file\n", 40)), "main_test.go": "package shop\n\nimport \"testing\"\n\nfunc helper(t *testing.T) {}\n"})
	r := f.run(Options{})
	if r.Status != "no_tests" || !r.OK || len(r.Tests) != 0 {
		t.Fatalf("%+v", r)
	}
	f.commit(map[string]string{"other_test.go": goTest(`func TestNew(t *testing.T) { os.WriteFile(os.Getenv("FIXTURE_CANARY"), nil, 0o600) }`)})
	canary := filepath.Join(t.TempDir(), "canary")
	t.Setenv("FIXTURE_CANARY", canary)
	f.write(map[string]string{"draft_test.go": "package shop\n"})
	r = f.run(Options{DryRun: true})
	if r.Status != "preview" || !r.OK || len(r.Tests) != 1 || r.Runs[0].Command != "go test -count=1 -run '^(TestNew)$' ." || !strings.Contains(strings.Join(r.Notes, ""), "draft_test.go") {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(canary); err == nil {
		t.Fatal("the preview ran project code")
	}
}

// A workspace package is a link back to the checkout. Following it from the
// old revision would import the new code and report a false pass.
func TestNodeWorkspace(t *testing.T) {
	t.Parallel()
	needs(t, "node")
	f := newFixture(t)
	f.write(map[string]string{".gitignore": "node_modules\n"})
	if err := os.MkdirAll(filepath.Join(f.dir, "node_modules/@shop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../packages/price", filepath.Join(f.dir, "node_modules/@shop/price")); err != nil {
		t.Fatal(err)
	}
	f.write(map[string]string{"node_modules/rate/package.json": `{"name":"rate","type":"module","exports":"./index.js"}`, "node_modules/rate/index.js": "export const rate = 0.1\n"})
	f.commit(map[string]string{
		"package.json":                `{"private":true}`,
		"packages/price/package.json": `{"name":"@shop/price","type":"module","exports":"./index.js"}`,
		"packages/price/index.js":     "import { rate } from 'rate'\nexport const price = n => n\nexport { rate }\n",
		"packages/app/package.json":   `{"name":"app","type":"module","scripts":{"test":"node --test"}}`,
	})
	f.commit(map[string]string{
		"packages/price/index.js": "import { rate } from 'rate'\nexport const price = n => (n >= 20 ? n - n * rate : n)\nexport const fee = () => 1\n",
		"packages/app/test/price.js": `import { test, describe } from 'node:test'
import assert from 'node:assert/strict'
import * as shop from '@shop/price'
describe('orders', () => {
  test('discounts large orders', () => assert.equal(shop.price(20), 18))
  test('keeps small orders', () => assert.equal(shop.price(5), 5))
  test('adds a fee', () => assert.equal(shop.fee(), 1))
})
`,
		"packages/app/fee.test.js": `import { test } from 'node:test'
import { fee } from '@shop/price'
test('imports the fee', () => { fee() })
`,
		"packages/app/ui.spec.ts": "import { test } from '@playwright/test'\ntest('opens', async () => {})\n",
	})
	r := f.run(Options{Repeat: 2})
	expect(t, r, map[string]string{
		"packages/app/test/price.js::orders > discounts large orders": FailsBefore,
		"packages/app/test/price.js::orders > keeps small orders":     PassesBefore,
		"packages/app/test/price.js::orders > adds a fee":             NotComparable,
		"packages/app/fee.test.js::imports the fee":                   NotComparable,
	})
	if len(r.Skipped) != 1 || r.Skipped[0].Path != "packages/app/ui.spec.ts" {
		t.Fatalf("%+v", r.Skipped)
	}
	for _, test := range r.Tests {
		if test.Name == "imports the fee" && test.Reason != notYet("fee") {
			t.Error(test.Reason)
		}
	}
	if scoped := f.run(Options{Cwd: filepath.Join(f.dir, "packages/price"), DryRun: true}); len(scoped.Tests) != 0 {
		t.Fatalf("%+v", scoped.Tests)
	}
}

// An editable install points at the checkout in the same way.
func TestPythonEditableInstall(t *testing.T) {
	needs(t, "python3")
	if exec.Command("python3", "-c", "import pytest").Run() != nil {
		t.Skip("pytest is not installed")
	}
	f := newFixture(t)
	f.commit(map[string]string{"pyproject.toml": "", "src/price.py": "def price(n):\n    return n\n", "lib/tax.py": "RATE = 1\n"})
	f.commit(map[string]string{
		"src/price.py": "def price(n):\n    return n - 2 if n >= 20 else n\n\ndef fee():\n    return 1\n",
		"lib/tax.py":   "RATE = 2\n",
		"tests/test_price.py": `import pytest
import price

@pytest.mark.parametrize("total,want", [(20, 18), (30, 28)])
def test_discount(total, want):
    assert price.price(total) == want

class TestSmall:
    def test_same(self):
        assert price.price(5) == 5

def test_fee():
    assert price.fee() == 1
`,
	})
	t.Setenv("PYTHONPATH", filepath.Join(f.dir, "src"))
	r := f.run(Options{Repeat: 2})
	expect(t, r, map[string]string{
		"tests/test_price.py::test_discount": FailsBefore, "tests/test_price.py::TestSmall::test_same": PassesBefore, "tests/test_price.py::test_fee": NotComparable,
	})
	// A path file ci-kit cannot redirect is detected and never trusted.
	f.commit(map[string]string{"lib/tax.py": "RATE = 3\n", "tests/test_tax.py": fmt.Sprintf("import sys\nsys.path.append(%q)\nimport tax\n\ndef test_rate():\n    assert tax.RATE\n", filepath.Join(f.dir, "lib"))})
	r = f.run(Options{Repeat: 1})
	expect(t, r, map[string]string{"tests/test_tax.py::test_rate": NotComparable})
	if !strings.Contains(r.Tests[0].Reason, "lib/tax.py from your checkout") {
		t.Fatal(r.Tests[0].Reason)
	}
}

func TestCustomCommand(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit(map[string]string{"rate": "old\n", "run.sh": `rate=$(cat rate)
want=$(cat "$1")
printf '<testsuites><testsuite><testcase classname="rate" name="matches">' > "$2"
[ "$rate" = "$want" ] || printf '<failure message="got %s"/>' "$rate" >> "$2"
printf '</testcase></testsuite></testsuites>' >> "$2"
[ "$rate" = "$want" ]
`})
	f.commit(map[string]string{"rate": "new\n", "spec/it's.rate": "new\n", "spec/any.rate": "new\n"})
	o := Options{Command: "sh run.sh {files} {report}", Tests: []string{"spec/*.rate"}, Repeat: 2}
	expect(t, f.run(o), map[string]string{"spec/it's.rate::it's.rate": FailsBefore, "spec/any.rate::any.rate": FailsBefore})
	// An exit code alone cannot tell a failed check from a broken build.
	o.Command = "sh run.sh {files} /dev/null"
	expect(t, f.run(o), map[string]string{"spec/it's.rate::it's.rate": NotComparable, "spec/any.rate::any.rate": NotComparable})
	o.Command = "true {files}"
	expect(t, f.run(o), map[string]string{"spec/it's.rate::it's.rate": PassesBefore, "spec/any.rate::any.rate": PassesBefore})
	o.Setup = "echo no registry; exit 4"
	if _, err := f.try(o); err == nil || !strings.Contains(err.Error(), "exit 4") || !strings.Contains(err.Error(), "no registry") {
		t.Fatal(err)
	}
	for _, bad := range []Options{{Command: "true {files}"}, {Tests: []string{"a"}}, {Command: "true", Tests: []string{"a"}}, {Repeat: 21}, {Timeout: -1}, {Base: "missing"}} {
		if _, err := f.try(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestStopsAtTheTimeLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit(map[string]string{"a": ""})
	f.commit(map[string]string{"spec/a": "x\n"})
	start := time.Now()
	r := f.run(Options{Command: "sleep 60 & sleep 60; true {files}", Tests: []string{"spec/*"}, Timeout: 2 * time.Second})
	if r.Status != "error" || r.OK || !strings.Contains(r.Tests[0].Reason, "time limit") || time.Since(start) > 20*time.Second {
		t.Fatalf("%v %+v", time.Since(start), r.Tests[0])
	}
}

func TestTimeLimitKeepsNewResults(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit(map[string]string{"a": ""})
	f.commit(map[string]string{"spec/a": "x\n", "code": "x\n"})
	// Setup is quick on the new code and hangs on the old code.
	o := Options{Setup: "[ -e spec/a ] || sleep 60", Command: "true {files}", Tests: []string{"spec/*"}, Repeat: 1, Timeout: 4 * time.Second}
	r := f.run(o)
	expect(t, r, map[string]string{"spec/a::a": NotComparable})
	if r.Tests[0].After.Passed != 1 || !strings.Contains(r.Tests[0].Before.Message, "--timeout") {
		t.Fatalf("%+v %+v", r.Tests[0], r.Tests[0].Before)
	}
	o.Setup = "sleep 60"
	if _, err := f.try(o); err == nil || !strings.Contains(err.Error(), "--timeout") {
		t.Fatal(err)
	}
}

func TestShallowHistoryExplainsTheFix(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit(map[string]string{"a": "1"})
	f.commit(map[string]string{"a": "2"})
	f.commit(map[string]string{"a": "3"})
	dir := filepath.Join(t.TempDir(), "clone")
	if out, err := exec.Command("git", "clone", "-q", "--depth=1", "file://"+f.dir, dir).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := f.try(Options{Cwd: dir}); err == nil || !strings.Contains(err.Error(), "full history") {
		t.Fatal(err)
	}
}

func TestRenderKeepsUntrustedTextInert(t *testing.T) {
	name := "x`\n## Owned <img src=x> ::error::no @team \x1b[31m"
	test := &Test{ID: "a_test.go::" + name, Path: "a_test.go", Name: name, Line: 3, Change: "added", Verdict: PassesBefore, Reason: "Passed.",
		Before: &Side{Result: "pass", Runs: 1, Passed: 1}, After: &Side{Result: "pass", Runs: 3, Passed: 3}, Replay: "ci-kit test-check --test " + quote("a::"+name)}
	r := Report{Status: "review", Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40), Repeat: 3, Tests: []*Test{test}, Summary: Summary{Tests: 1, PassesBefore: 1}}
	md := r.Render(true)
	if strings.Contains(md, "\n## Owned") || strings.Contains(md, "\x1b") {
		t.Fatal(md)
	}
	if !strings.Contains(md, githubx.EscapeInlineCode(strings.ReplaceAll(test.Replay, "\x1b", " "))) || !strings.HasPrefix(md, "## Test check · 1 test already passed before this change") {
		t.Fatal(md)
	}
	if text := r.Render(false); strings.Contains(text, "\n## Owned") || strings.Contains(text, "\x1b[31m") {
		t.Fatal(text)
	}
}

// One test file that cannot build must not take helpers or neighbors with it.
func TestGoHelpersSuitesAndExits(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit(map[string]string{
		"go.mod":                "module shop\n\ngo 1.22\n",
		"price.go":              "package shop\n\nimport \"log\"\n\nfunc Price(n int) int { return n }\n\nfunc Load() { log.Fatal(\"no file\") }\n",
		"internal/spec/spec.go": "package spec\n\nfunc Parse(s string) string { return s }\n",
		"suite/suite.go":        "package suite\n\nimport \"testing\"\n\nfunc Run(t *testing.T, s interface{ TestTotal(*testing.T) }) { t.Run(\"TestTotal\", s.TestTotal) }\n",
		"cart/run_test.go":      "package cart\n\nimport (\n\t\"shop/suite\"\n\t\"testing\"\n)\n\ntype Cart struct{}\n\nfunc TestCart(t *testing.T) { suite.Run(t, new(Cart)) }\n",
		"cart/total_test.go":    "package cart\n\nimport \"testing\"\n\nfunc (c *Cart) TestTotal(t *testing.T) {}\n",
	})
	f.commit(map[string]string{
		"price.go":                   "package shop\n\nfunc Price(n int) int { return n - 2 }\n\nfunc Load() {}\n\nfunc Fee() int { return 1 }\n",
		"fee_test.go":                goTest("func TestFee(t *testing.T) { eq(t, Fee(), 1) }"),
		"helpers_test.go":            goTest("func eq(t *testing.T, got, want int) {\n\tt.Helper()\n\tif got != want { t.Fatalf(\"got %d\", got) }\n}"),
		"a_test.go":                  goTest("func TestLoad(t *testing.T) { Load() }"),
		"price_test.go":              goTest("func TestPrice(t *testing.T) { eq(t, Price(20), 18) }", "func TestSame(t *testing.T) { eq(t, len(\"a b\"), 3) }"),
		"internal/spec/spec.go":      "package spec\n\nimport \"strings\"\n\nfunc Parse(s string) string { return strings.TrimSpace(s) }\n",
		"internal/spec/spec_test.go": "package spec\n\nimport \"testing\"\n\nfunc TestParse(t *testing.T) {\n\tif Parse(\" a\") != \"a\" { t.Fatal(\"spaces\") }\n}\n",
		"cart/total_test.go":         "package cart\n\nimport \"testing\"\n\nfunc (c *Cart) TestTotal(t *testing.T) { t.Log(1) }\n",
	})
	r := f.run(Options{Repeat: 1})
	expect(t, r, map[string]string{
		"fee_test.go::TestFee": NotComparable, "a_test.go::TestLoad": NotComparable, "price_test.go::TestPrice": FailsBefore, "price_test.go::TestSame": PassesBefore,
		"internal/spec/spec_test.go::TestParse": FailsBefore, "cart/total_test.go::TestCart/TestTotal": PassesBefore,
	})
	for _, test := range r.Tests {
		if test.Name == "TestLoad" && !strings.Contains(test.Before.Message, "ended during TestLoad") {
			t.Error(test.Before.Message)
		}
	}
	// Spaces inside quotes change what a test checks.
	f.commit(map[string]string{"price_test.go": goTest("func TestPrice(t *testing.T) { eq(t, Price(20),   18) }", "func TestSame(t *testing.T) { eq(t, len(\"ab \"), 3) }")})
	if r := f.run(Options{DryRun: true}); len(r.Tests) != 1 || r.Tests[0].Name != "TestSame" {
		t.Fatalf("%+v", r.Tests)
	}
}

func TestNewFilesAndReplay(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit(map[string]string{"go.mod": "module shop\n\ngo 1.22\n", "price.go": "package shop\n"})
	f.commit(map[string]string{"price.go": "package shop\n\nvar x = 1\n", "data/in.txt": "x\n", "read_test.go": goTest("func TestRead(t *testing.T) {\n\tif _, err := os.ReadFile(\"data/in.txt\"); err != nil { t.Fatal(err) }\n}")})
	r := f.run(Options{Repeat: 1})
	expect(t, r, map[string]string{"read_test.go::TestRead": NotComparable})
	if !strings.Contains(r.Tests[0].Reason, "data/in.txt") {
		t.Fatal(r.Tests[0].Reason)
	}
	r = f.run(Options{Repeat: 1, Support: []string{"data/**"}, Setup: "true"})
	expect(t, r, map[string]string{"read_test.go::TestRead": PassesBefore})
	if !strings.Contains(r.Tests[0].Replay, " --setup true --support 'data/**' --repeat 1 --test read_test.go::TestRead") {
		t.Fatal(r.Tests[0].Replay)
	}
}

func TestMissingBuildOutputSuggestsSetup(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.commit(map[string]string{"go.mod": "module shop\n\ngo 1.22\n", "price.go": "package shop\n", ".gitignore": "dist\n"})
	f.commit(map[string]string{"price.go": "package shop\n\nvar x = 1\n", "dist_test.go": goTest("func TestDist(t *testing.T) {\n\tif _, err := os.ReadFile(\"dist/a\"); err != nil { t.Fatal(err) }\n}")})
	r := f.run(Options{Repeat: 1})
	expect(t, r, map[string]string{"dist_test.go::TestDist": FailsAfter})
	if !strings.Contains(r.Tests[0].Reason, "--setup") {
		t.Fatal(r.Tests[0].Reason)
	}
	expect(t, f.run(Options{Repeat: 1, Setup: "mkdir dist && touch dist/a"}), map[string]string{"dist_test.go::TestDist": PassesBefore})
}

func TestPartialCloneIsRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.git("config", "uploadpack.allowFilter", "true")
	f.commit(map[string]string{"rate": "1\n"})
	f.commit(map[string]string{"rate": "2\n", "spec/a": "x\n"})
	dir := filepath.Join(t.TempDir(), "clone")
	if out, err := exec.Command("git", "clone", "-q", "--filter=blob:none", "file://"+f.dir, dir).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if _, err := f.try(Options{Cwd: dir, Command: "true {files}", Tests: []string{"spec/*"}}); err == nil || !strings.Contains(err.Error(), "full clone") {
		t.Fatal(err)
	}
}

// A server started for the new code must not answer the old code's tests, and
// pnpm's store must not lead back to the checkout.
func TestNodeLeftoversAndStore(t *testing.T) {
	t.Parallel()
	needs(t, "node")
	f := newFixture(t)
	pid := filepath.Join(t.TempDir(), "pid")
	f.commit(map[string]string{".gitignore": "node_modules\n", "package.json": `{"type":"module"}`, "lib/price.js": "export default 20\n"})
	store := filepath.Join(f.dir, "node_modules/.pnpm/wrap@1/node_modules")
	f.write(map[string]string{"node_modules/.pnpm/wrap@1/node_modules/wrap/package.json": `{"name":"wrap"}`})
	if err := os.Symlink("../../../../lib", filepath.Join(store, "lib")); err != nil {
		t.Fatal(err)
	}
	f.commit(map[string]string{"lib/price.js": "export default 18\n", "a.test.js": fmt.Sprintf(`import { test } from 'node:test'
import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { writeFileSync } from 'node:fs'
import price from './lib/price.js'
test('starts a server', () => {
  const child = spawn(process.execPath, ['-e', 'setTimeout(() => {}, 60000)'], { detached: true, stdio: 'ignore' })
  child.unref()
  writeFileSync(%q, String(child.pid))
})
test('discounts', () => assert.equal(price, 18))
`, pid)})
	r := f.run(Options{Repeat: 1})
	expect(t, r, map[string]string{"a.test.js::starts a server": NotComparable, "a.test.js::discounts": FailsBefore})
	if !strings.Contains(r.Tests[0].Reason, "links to lib") {
		t.Fatal(r.Tests[0].Reason)
	}
	raw, err := os.ReadFile(pid)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; exec.Command("kill", "-0", string(raw)).Run() == nil; i++ {
		if i == 50 {
			t.Fatal("a detached server is still running")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPytestCollection(t *testing.T) {
	t.Parallel()
	needs(t, "python3")
	if exec.Command("python3", "-c", "import pytest").Run() != nil {
		t.Skip("pytest is not installed")
	}
	f := newFixture(t)
	f.commit(map[string]string{"pyproject.toml": "[tool.pytest.ini_options]\naddopts = \"-x\"\n", "packages/foo/pyproject.toml": "[project]\nname = \"foo\"\n", "packages/foo/price.py": "def price(n):\n    return n\n"})
	f.commit(map[string]string{
		"packages/foo/price.py": "def price(n):\n    return n - 2 if n >= 20 else n\n",
		"packages/foo/tests/test_price.py": `import pytest
from price import price

@pytest.fixture
def test_total():
    return 20

class Contract:
    def test_shared(self):
        assert price(self.total) == 18

class TestTwenty(Contract):
    total = 20

def test_discount(test_total):
    assert price(test_total) == 18

def test_small():
    assert price(5) == 5
`,
		"packages/foo/tests/test_extra.py": "import pytest\npytest.importorskip('not_installed_anywhere')\n\ndef test_extra():\n    pass\n",
	})
	dir := "packages/foo/tests/"
	expect(t, f.run(Options{Repeat: 1}), map[string]string{
		dir + "test_price.py::Contract::test_shared": NotRun, dir + "test_price.py::test_discount": FailsBefore, dir + "test_price.py::test_small": PassesBefore, dir + "test_extra.py::test_extra": Skipped,
	})
}

const goModule = "module m\n\ngo 1.22\n"

// Each of these failed on the old code for a reason other than the change.
func TestOtherCausesAreNotProof(t *testing.T) {
	t.Parallel()
	needs(t, "go")
	price, fixed := "package m\n\nfunc Price(n int) int { return n }\n", "package m\n\nfunc Price(n int) int { return n - 2 }\n"
	for name, c := range map[string]struct {
		base, head map[string]string
		want       map[string]string
		reason     string
	}{
		"only tests changed": {
			map[string]string{"price.go": price, "golden/names.txt": "old"},
			map[string]string{"golden/names.txt": "new", "README.md": "docs", "a_test.go": goTest(`func TestNames(t *testing.T) { b, _ := os.ReadFile("golden/names.txt"); if string(b) != "new" { t.Fatal(string(b)) } }`)},
			map[string]string{"a_test.go::TestNames": NotComparable}, "Only tests changed",
		},
		"expected data outside a test folder": {
			map[string]string{"price.go": price, "cases/names.txt": "old"},
			map[string]string{"price.go": fixed, "cases/names.txt": "new", "a_test.go": goTest(`func TestNames(t *testing.T) { b, _ := os.ReadFile("cases/names.txt"); if string(b) != "new" { t.Fatal(string(b)) } }`)},
			map[string]string{"a_test.go::TestNames": NotComparable}, "names.txt changed too",
		},
		"log lines before a missing file": {
			map[string]string{"price.go": price},
			map[string]string{"price.go": fixed, "samples/in.txt": "x", "a_test.go": goTest(`func TestRead(t *testing.T) { t.Log("a"); t.Log("b"); t.Log("c"); if _, err := os.Open("samples/in.txt"); err != nil { t.Fatal(err) } }`)},
			map[string]string{"a_test.go::TestRead": NotComparable}, "samples/in.txt",
		},
		"helpers stay beside a test that cannot build": {
			map[string]string{"price.go": price, "a_test.go": goTest(`func limit() int { return 1 }`)},
			map[string]string{"price.go": fixed + "\nfunc Fee() int { return 1 }\n", "a_test.go": goTest(`func limit() int { return 2 }`, `func TestFee(t *testing.T) { _ = Fee() }`, `func TestSame(t *testing.T) { if Price(20) != 18 { t.Fatal("old price") } }`), "b_test.go": goTest(`func TestLimit(t *testing.T) { if limit() != 2 { t.Fatal(limit()) } }`)},
			map[string]string{"a_test.go::TestFee": NotComparable, "a_test.go::TestSame": FailsBefore, "b_test.go::TestLimit": PassesBefore}, "",
		},
		"a new package beside old tests": {
			map[string]string{"price.go": price},
			map[string]string{"price.go": fixed, "fee/fee.go": "package fee\n\nfunc Fee() int { return 1 }\n", "fee/fee_test.go": "package fee\n\nimport \"testing\"\n\nfunc TestFee(t *testing.T) { Fee() }\n",
				"a_test.go": "package m\n\nimport (\n\t\"testing\"\n\n\t\"m/fee\"\n)\n\nfunc TestNew(t *testing.T) { fee.Fee() }\n\nfunc TestPrice(t *testing.T) { if Price(20) != 18 { t.Fatal(1) } }\n"},
			map[string]string{"a_test.go::TestNew": NotComparable, "a_test.go::TestPrice": FailsBefore, "fee/fee_test.go::TestFee": NotComparable}, "",
		},
		"a fake that loses a method": {
			map[string]string{"price.go": price + "\nfunc Done(v any) bool { _, ok := v.(interface{ Close() int }); return ok }\n"},
			map[string]string{"price.go": fixed + "\nfunc Done(v any) bool { _, ok := v.(interface{ Close() int }); return ok }\n\nfunc Fee() int { return 1 }\n",
				"a_test.go": goTest(`type fake struct{}`, `func (fake) Close() int { return Fee() }`, `func TestDone(t *testing.T) { if !Done(fake{}) { t.Fatal("open") } }`)},
			map[string]string{"a_test.go::TestDone": NotComparable}, "ran without it",
		},
		"a clean tree and tags": {
			map[string]string{"price.go": price},
			map[string]string{"price.go": fixed, "a_test.go": goTest(`func TestClean(t *testing.T) { out, err := exec.Command("git", "status", "--porcelain").Output(); if err != nil || len(out) > 0 { t.Fatal(string(out)) } }`)},
			map[string]string{"a_test.go::TestClean": PassesBefore}, "",
		},
		"one name in two packages": {
			map[string]string{"price.go": price},
			map[string]string{"price.go": fixed, "a_test.go": goTest(`func TestP(t *testing.T) {}`), "b_test.go": "package m_test\n\nimport (\n\t\"testing\"\n\t\"m\"\n)\n\nfunc TestP(t *testing.T) { if m.Price(20) != 18 { t.Fatal(1) } }\n"},
			map[string]string{"a_test.go::TestP": NotComparable, "b_test.go::TestP": NotComparable}, "called TestP",
		},
		"another platform and a compiled example": {
			map[string]string{"price.go": price},
			map[string]string{"price.go": fixed, "a_test.go": goTest(`func ExamplePrice() { Price(1) }`, `func TestP(t *testing.T) { if Price(20) != 18 { t.Fatal(1) } }`), "b_plan9_test.go": goTest(`func TestNine(t *testing.T) {}`)},
			map[string]string{"a_test.go::TestP": FailsBefore, "b_plan9_test.go::TestNine": Skipped}, "",
		},
		"a failure that comes and goes": {
			map[string]string{"price.go": price},
			map[string]string{"price.go": fixed, "a_test.go": goTest(`func TestOnce(t *testing.T) { if Price(20) == 18 { return }; name := filepath.Join(os.TempDir(), "seen"); if _, err := os.Stat(name); err != nil { os.WriteFile(name, nil, 0o600); t.Fatal("first") } }`)},
			map[string]string{"a_test.go::TestOnce": NotComparable}, "second time",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			c.base["go.mod"] = goModule
			f.commit(c.base)
			for name, text := range c.head {
				c.head[name] = strings.Replace(text, "package shop", "package m", 1)
			}
			f.commit(c.head)
			r := f.run(Options{Repeat: 1})
			expect(t, r, c.want)
			if !strings.Contains(r.Tests[0].Reason, c.reason) {
				t.Error(r.Tests[0].Reason)
			}
		})
	}
}

func TestSidesDoNotShareState(t *testing.T) {
	needs(t, "go")
	f := newFixture(t)
	f.commit(map[string]string{"go.mod": goModule, "conf.txt": "old", "price.go": "package m\n"})
	f.commit(map[string]string{"conf.txt": "new", "price.go": "package m\n\nvar x = 1\n", "a_test.go": strings.Replace(goTest(
		`func TestConf(t *testing.T) { b, _ := os.ReadFile(filepath.Join(os.Getenv("GITHUB_WORKSPACE"), "conf" + ".txt")); if string(b) != "new" { t.Fatal(string(b)) } }`,
		`func TestCache(t *testing.T) { name := filepath.Join(os.TempDir(), "cache"); if b, _ := os.ReadFile("conf" + ".txt"); string(b) == "new" { os.WriteFile(name, nil, 0o600) }; if _, err := os.Stat(name); err != nil { t.Fatal("no cache") } }`),
		"package shop", "package m", 1)})
	t.Setenv("GITHUB_WORKSPACE", f.dir)
	expect(t, f.run(Options{Repeat: 1}), map[string]string{"a_test.go::TestConf": FailsBefore, "a_test.go::TestCache": FailsBefore})
}

func TestHungOldCodeDoesNotStopTheRest(t *testing.T) {
	s := snapshot{root: t.TempDir(), limit: 200 * time.Millisecond}
	start := time.Now()
	if p := s.run(context.Background(), s.root, os.Environ(), "sleep", "30"); !p.timedOut || time.Since(start) > 10*time.Second {
		t.Fatalf("%+v", p)
	}
	b := parseGo(processResult{code: -1, timedOut: true, stdout: []byte("{\"Action\":\"run\",\"Test\":\"TestA\"}\n{\"Action\":\"pass\",\"Test\":\"TestA\"}\n{\"Action\":\"run\",\"Test\":\"TestB\"}\n")}, cases("a_test.go::TestA", "a_test.go::TestB"))
	if len(b.results) != 1 || len(b.unfinished) != 1 || !b.timedOut {
		t.Fatalf("%+v", b)
	}
}

func TestLongOutputKeepsBothEnds(t *testing.T) {
	var l limited
	chunk := []byte(strings.Repeat("x", 1<<20-1) + "\n")
	_, _ = l.Write([]byte("first\n"))
	for range 80 {
		if n, err := l.Write(chunk); n != len(chunk) || err != nil {
			t.Fatal(n, err)
		}
	}
	_, _ = l.Write([]byte("last\n"))
	out := string(l.bytes())
	if !strings.HasPrefix(out, "first\n") || !strings.HasSuffix(out, "\nlast\n") || len(out) > maxOutput+10 || cap(l.tail) > 2*maxOutput {
		t.Fatal(len(out), cap(l.tail))
	}
}
