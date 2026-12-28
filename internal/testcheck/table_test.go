package testcheck

import (
	"slices"
	"strings"
	"testing"
)

// line returns the 1-based line of the first line holding text.
func line(t *testing.T, src, text string) int {
	t.Helper()
	for i, l := range strings.Split(src, "\n") {
		if strings.Contains(l, text) {
			return i + 1
		}
	}
	t.Fatalf("%q not found", text)
	return 0
}

func TestCaseTablesSelectTheirTests(t *testing.T) {
	cases := map[string]struct{ lang, src, want string }{
		"loop over a local table": {"javascript", `
describe('join', () => {
  const tests = [
    { in: 'a', out: 'a' },
  ]
  for (const t of tests) { test(t.in, () => { expect(join(t.in)).toBe(t.out) }) }
})
describe('split', () => {
  const tests = [
    { in: 'NEW', out: 'b' },
  ]
  for (const t of tests) {
    test(JSON.stringify(t.in) + '-' + t.out, () => { expect(split(t.in)).toBe(t.out) })
  }
  test('keeps empty input', () => {})
})`, "split > ${JSON.stringify(t.in)}-${t.out}"},
		"each and forEach": {"javascript", `
const rows: [string, number][] = [
  ['NEW', 1],
]
const other = [1, 2]
test.each(rows)('parses %s', (a, b) => {})
rows.forEach(([a]) => { it('reads ' + a, () => {}) })
test.each(other)('counts %i', n => {})
describe.each(rows)('row %s', () => { test('is valid', () => {}) })`, "parses %s,reads ${a},row %s > is valid"},
		"a helper and an object select nothing": {"javascript", `
const options = {
  retry: 'NEW',
}
test('uses options', () => { run(options) })`, ""},
		"go package table": {"go", `package a
import "testing"
var cases = []struct{ in string }{
	{"NEW"},
}
var limits = map[string]int{"a": 1}
func TestCases(t *testing.T) { for _, c := range cases { _ = c } }
func TestLimits(t *testing.T) { _ = limits }
`, "TestCases"},
		"python parametrize table": {"python", `
CASES = [
    ("NEW", 1),
]
OTHER = [1]

@pytest.mark.parametrize("a,b", CASES)
def test_cases(a, b):
    assert a

def test_other():
    assert OTHER
`, "test_cases"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			list, err := scan(c.lang, c.src, nil)
			if err != nil {
				t.Fatal(err)
			}
			at := line(t, c.src, "NEW")
			got := []string{}
			for _, f := range list {
				if f.touched([]span{{start: at, end: at}}) {
					got = append(got, f.name)
				}
				if f.touched([]span{{start: at, end: at + 1, deletion: true}}) {
					t.Errorf("a removed case selected %s", f.name)
				}
			}
			if strings.Join(got, ",") != c.want {
				t.Errorf("selected %q, want %q", got, c.want)
			}
		})
	}
}

func TestComputedTitles(t *testing.T) {
	src := `
function test(name, fn) { it(name, () => fn()) }
describe(Parser, () => {
  it('reads ' + kind + " files", () => {})
  it(fn.name, function () {})
  it('plain', () => {})
})
test(value)
expect(/a/.test(value, () => {}))`
	names := []string{}
	for _, f := range scanJavaScript(src) {
		names = append(names, f.name)
	}
	want := []string{"${name}", "${Parser} > reads ${kind} files", "${Parser} > ${fn.name}", "${Parser} > plain"}
	if !slices.Equal(names, want) {
		t.Fatalf("got %q, want %q", names, want)
	}
	// Tests registered by a shared helper must not land on a computed title.
	c, b := collector{}, batch{results: map[string]outcome{}}
	c.add("a.test.js", []string{"shared suite", "works"}, outcome{state: "fail"})
	c.add("a.test.js", []string{"one"}, outcome{state: "pass"})
	computed := &Test{ID: "x", Path: "a.test.js", Name: "${name}", peers: []string{"${name}"}}
	c.assign(&b, []*Test{computed})
	if got := b.results["x"].state; got != "pass" {
		t.Fatalf("a result from another suite was assigned: %q", got)
	}
}

func TestScriptOptions(t *testing.T) {
	for script, want := range map[string]string{
		"jest --config ./scripts/jest.config.js":                                "|jest|--config ./scripts/jest.config.js",
		"eslint . && TZ=UTC NODE_ENV=test jest -c jest.unit.js --coverage":      "TZ=UTC NODE_ENV=test|jest|--config jest.unit.js",
		"cross-env TZ=UTC vitest run --config=vitest.unit.ts --root packages/a": "TZ=UTC|vitest|--config vitest.unit.ts --root packages/a",
		"node --experimental-vm-modules node_modules/jest/bin/jest.js":          "|jest --experimental-vm-modules|",
		"npm run unit":             "TZ=UTC|vitest|--config unit.ts",
		"A=$HOME jest --config $C": "|jest|",
		"mocha":                    "||",
	} {
		scripts := map[string]string{"test": script, "unit": "TZ=UTC vitest --config unit.ts"}
		name := "jest"
		if strings.Contains(script, "vitest") || strings.Contains(script, "unit") && !strings.Contains(script, "jest") {
			name = "vitest"
		}
		r := newModuleRunner(name, scripts)
		used := ""
		if want != "||" {
			used = strings.Join(append([]string{name}, r.node...), " ")
		}
		if got := strings.Join(r.env, " ") + "|" + used + "|" + strings.Join(r.args, " "); got != want {
			t.Errorf("%s: got %q, want %q", script, got, want)
		}
	}
}

func TestCredentialsStayOut(t *testing.T) {
	for _, name := range []string{"INPUT_GITHUB_TOKEN", "TEAM_MODEL_KEY", "GITHUB_TOKEN", "KEEP_ME"} {
		t.Setenv(name, "value")
	}
	env := strings.Join(environment(snapshot{root: "/tmp/new", repo: repository{root: "/repo", keyEnv: "TEAM_MODEL_KEY"}}), "\n")
	for _, name := range []string{"INPUT_GITHUB_TOKEN", "TEAM_MODEL_KEY", "GITHUB_TOKEN"} {
		if strings.Contains(env, name+"=") {
			t.Errorf("%s reached the tests", name)
		}
	}
	if !strings.Contains(env, "KEEP_ME=value") {
		t.Error("an unrelated variable was removed")
	}
}

func TestReportGroupsASharedCause(t *testing.T) {
	r := Report{Status: "inconclusive", Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40), Repeat: 3}
	for _, name := range []string{"one", "two", "three", "four"} {
		r.Tests = append(r.Tests, &Test{Name: name, Path: "a.test.js", Line: 1, Change: "added", Verdict: NotRun, Reason: "Cannot find package 'yaml'"})
	}
	r.Tests = append(r.Tests, &Test{Name: "alone", Path: "b.test.js", Line: 1, Change: "added", Verdict: NotRun, Reason: "Another cause"})
	for _, markdown := range []bool{false, true} {
		out := r.Render(markdown)
		if strings.Count(out, "Cannot find package") != 1 || !strings.Contains(out, "4 tests in a.test.js") || strings.Contains(out, "three") || !strings.Contains(out, "alone") {
			t.Fatal(out)
		}
	}
}

func TestTitlesStayInTheirDescribe(t *testing.T) {
	names := []string{"%s", "${Price.name} > discounts"}
	if owners, _ := closest(names, "Price > discounts"); !slices.Equal(owners, names[1:]) {
		t.Fatal(owners)
	}
	if owners, _ := closest(names, "small orders"); !slices.Equal(owners, names[:1]) {
		t.Fatal(owners)
	}
	src := "const label = 'x'\ntest.skipIf(ci).each([1])('if %i', () => {})\ntest\n  .each([1])('line %i', () => {})\ntest(label, check)\ntest('caf\\u00e9', () => {})\ntest.beforeEach(async () => {}, 100)\nit('x', () => {}).timeout(5)"
	got := []string{}
	for _, f := range scanJavaScript(src) {
		got = append(got, f.name)
	}
	if want := []string{"if %i", "line %i", "${label}", "café", "x"}; !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestNewNames(t *testing.T) {
	js := "export const MAX = 1\nexport async function parse() {}\nexport { a as b, c }\nexports.d = 1\nmodule.exports = { e, f: 2 }\nconst hidden = 1"
	for name, want := range map[string]bool{"MAX": true, "parse": true, "b": true, "a": false, "c": true, "d": true, "e": true, "f": true, "hidden": false} {
		if exported("a.ts", js)[name] != want {
			t.Error(name)
		}
	}
	if names := exported("a.py", "RATE: int = 1\ndef fee(): pass\nfrom .x import (\n  y,\n  z as w,\n)\nif a == 1: pass\n"); !names["RATE"] || !names["fee"] || !names["y"] || !names["w"] || names["z"] {
		t.Error(names)
	}
	fresh := map[string]bool{"MAX": true, "RATE": true}
	for _, c := range []struct{ file, src, want string }{
		{"a.test.ts", "import { price, MAX as top } from './shop'\ntest('a', () => { expect(top).toBe(10) })\ntest('b', () => { expect(price(1)).toBe(1) })", "MAX,"},
		{"a.test.js", "const shop = require('./shop')\ntest('a', () => { expect(shop.MAX).toBe(10) })\ntest('b', () => { expect(other.MAX).toBe(1) })", "MAX,"},
		{"a.test.ts", "import * as shop from './shop'\nbeforeEach(() => shop.MAX)\ntest('a', () => {})\ntest('b', () => {})", "MAX,MAX"},
		{"test_a.py", "import shop\n\ndef test_a(monkeypatch):\n    monkeypatch.setattr(shop, \"RATE\", 3)\n\ndef test_b():\n    assert shop.price(1)\n", "RATE,"},
		{"test_a.py", "from shop import (\n    price,\n    RATE,\n)\n\ndef test_a():\n    assert RATE\n\ndef test_b():\n    # RATE\n    assert price(1)\n", "RATE,"},
	} {
		lang := "javascript"
		if isPython(c.file) {
			lang = "python"
		}
		defs, _ := scan(lang, c.src, nil)
		use, _, _ := novelty(c.file, c.src, defs, func(_, module string) offer {
			if strings.Trim(module, "./") != "shop" {
				return offer{}
			}
			return offer{names: fresh}
		})
		got := []string{}
		for _, f := range defs {
			got = append(got, use(f))
		}
		if strings.Join(got, ",") != c.want {
			t.Errorf("%q: got %q", c.src, got)
		}
	}
}

func TestBareIgnoresFormatting(t *testing.T) {
	same := [][2]string{
		{"expect(a(1, 2)).toBe('x') // was y", "expect(\n  a(1, 2,),\n).toBe(\"x\")"},
		{"/* note */ go('https://a.test')", "go( 'https://a.test' )"},
	}
	for _, c := range same {
		if bare(c[0], false) != bare(c[1], false) {
			t.Errorf("%q %q", bare(c[0], false), bare(c[1], false))
		}
	}
	if bare("eq('a b')", false) == bare("eq('ab')", false) || bare("x = `a\n  b`", false) == bare("x = `a\nb`", false) {
		t.Error("text inside quotes matters")
	}
	if bare("assert a  # why", true) != bare("assert a", true) || bare("s = '#a'", true) == bare("s = '#b'", true) {
		t.Error("python comments")
	}
}

func TestSharedCodeNoteNeedsAnUnselectedUser(t *testing.T) {
	src := "import x\n\ndef helper():\n    return 1\n\ndef test_a():\n    helper()\n\ndef test_b():\n    pass\n"
	defs := scanPython(src)
	changed := []span{{start: 3, end: 7}}
	if looseChange(src, defs, defs[1:], changed) {
		t.Error("only the selected test uses the helper")
	}
	if !looseChange(src, defs, defs[:1], []span{{start: 4, end: 4}}) {
		t.Error("an unselected test uses the helper")
	}
}
