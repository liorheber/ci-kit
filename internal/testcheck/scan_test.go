package testcheck

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func describe(list []found) string {
	out := []string{}
	for _, f := range list {
		if f.lost {
			continue
		}
		out = append(out, fmt.Sprintf("%s:%d-%d", f.name, f.start, f.end))
	}
	return strings.Join(out, "\n")
}

func TestScan(t *testing.T) {
	for _, tc := range []struct{ name, lang, src, want string }{
		{"go", "go", `package x
import "testing"
func helper() {}
func TestMain(m *testing.M) {}
func Testify() {}
func TestA(t *testing.T) {
	t.Run("sub", func(t *testing.T) {})
}
func ExampleA() {}
func FuzzB(f *testing.F) {}
type S struct{ suite.Suite }
func TestS(t *testing.T) { suite.Run(t, new(S)) }
func (s *S) TestOne() {
}
func (o *Other) TestTwo() {}
`, "TestA:6-8\nFuzzB:10-10\nTestS:12-12\nTestS/TestOne:13-14"},
		{"python", "python", `import pytest

def helper():
    pass

@pytest.mark.parametrize(
    "value",
    [1, 2],
)
def test_values(
    value,
):
    text = """
def test_not_real():
    """
    assert value

    # trailing comment

class TestGroup:
    async def test_inner(self):
        def test_nested():
            pass
        assert True

    def check(self):
        pass

test_result = 1
`, "test_values:6-16\nTestGroup::test_inner:21-24"},
		{"javascript", "javascript", `import { test, describe, it } from 'vitest'
// test('commented', () => {})
const s = "test('quoted', () => {})", re = /test\('x\)/
describe('cart', () => {
  it("keeps the ) total", () => {
    expect(` + "`${total(`a)`)}`" + `).toBe(1)
  })
  describe('nested', () => {
    test.only('deep', async () => {
      render(<p a={1} />, <p>Don't (stop)</p>)
    })
  })
  test.each([
    [1, 2],
    [3, 4],
  ])('adds %i to $b', (a, b) => {
    expect(a).toBe(b)
  })
})
it.each` + "`a | b\n${1} | ${2}`" + `('table $a', () => {})
test.skipIf(process.env.CI)('local', () => {})
other.test('no', () => {})
latest('no', () => {})
test(name, () => {})
test('last', { timeout: 5 }, () => {})
`, "cart > keeps the ) total:5-7\ncart > nested > deep:9-11\ncart > adds %i to $b:13-18\ntable $a:20-21\nlocal:22-22\n${name}:25-25\nlast:26-26"},
		{"javascript text and types", "javascript", `const myTest = test.extend({ db: {} })
test('link', () => {
  const view = (() => { return <b>see http://x.test (now</b>; })()
})
test('regex', () => {
  const quote = s => { return /\(/.test(s) }
})
myTest('fixture', ({ db }) => {})
test.each<[number, () => number]>([[1, () => 1]])('typed %i', () => {})
test('after', () => {})
`, "link:2-4\nregex:5-7\nfixture:8-8\ntyped %i:9-9\nafter:10-10"},
		{"python fixtures", "python", "@pytest.fixture\ndef test_data():\n    return 1\n\n@pytest.fixture(scope='module')\ndef test_more():\n    return 1\n\ndef test_real(test_data):\n    assert test_data\n", "test_real:9-10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			list, err := scan(tc.lang, tc.src, nil)
			if got := describe(list); err != nil || got != tc.want {
				t.Fatalf("%v\n%s", err, got)
			}
		})
	}
	if _, err := scan("go", "package x\nfunc TestA( {", nil); err == nil {
		t.Fatal("accepted broken source")
	}
}

func TestAllowReason(t *testing.T) {
	src := `package x

// TestOld keeps the parser stable.
// test-check: allow The refactor must not change output.
func TestOld(t *testing.T) {}

func TestInside(t *testing.T) {
	/* test-check: allow Covers old behavior. */
}

func TestString(t *testing.T) {
	_ = "test-check: allow no"
}

// test-check: allow
func TestEmpty(t *testing.T) {}
`
	list, err := scan("go", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, f := range list {
		got = append(got, f.allow)
	}
	if !slices.Equal(got, []string{"The refactor must not change output.", "Covers old behavior.", "", ""}) {
		t.Fatalf("%q", got)
	}
}

func TestTitleMatching(t *testing.T) {
	for _, tc := range []struct {
		pattern, name string
		want          bool
	}{
		{"adds %i to $b.value", "adds 1 to 2", true},
		{"${name} works (fast)", "login works (fast)", true},
		{"a.b", "axb", false},
		{"costs $5", "costs $5", true},
		{"plain", "plain text", false},
	} {
		if matcher(tc.pattern).MatchString(tc.name) != tc.want {
			t.Error(tc)
		}
	}
}

func TestFileKinds(t *testing.T) {
	for path, want := range map[string]string{
		"a/b_test.go": "go", "vendor/x/b_test.go": "", "a/testdata/x_test.go": "", "tests/test_a.py": "python", "a_test.py": "python", "conftest.py": "",
		"src/a.test.tsx": "javascript", "a.spec.mjs": "javascript", "test/a.js": "javascript?", "src/a.ts": "", "node_modules/x/a.test.js": "", "test/a.d.ts": "",
	} {
		if got := language(path); got != want {
			t.Errorf("%s: %q", path, got)
		}
	}
	for path, want := range map[string]bool{
		"tests/conftest.py": true, "src/__snapshots__/a.snap": true, "vitest.setup.ts": true, "api/testdata/in.json": true, "src/price.ts": false, "docs/testing.md": false, "seed/users.json": true,
		"internal/spec/spec.go": false, "shop/spec/parser.py": false, "internal/test/run.go": false, "tests/helpers.ts": true, "spec/data.yml": true, "internal/testutil/run.go": true,
	} {
		if got := support(path, []string{"seed/**"}); got != want {
			t.Errorf("%s: %v", path, got)
		}
	}
}
