package testcheck

import (
	"slices"
	"strings"
	"testing"
)

func shopOffer(names ...string) lookup {
	return func(_, module string) offer {
		o := offer{names: map[string]bool{}}
		switch strings.TrimSuffix(strings.TrimLeft(module, "./"), ".js") {
		case "shop":
			for _, name := range names {
				o.names[name] = true
			}
		case "fresh":
			o.all = true
		}
		return o
	}
}

// A new name only holds back the tests that depend on it.
func TestNewNamesReachOnlyTheirTests(t *testing.T) {
	for _, c := range []struct{ file, src, want string }{
		{"a.test.js", "import { fee, price } from './shop'\nconst withFee = n => fee(n)\ntest('a', () => { withFee(1) })\ntest('b', () => { price(1) })", "fee,"},
		{"a.test.js", "import { fee } from './shop'\ndescribe('x', () => {\n  beforeEach(() => {\n    const f = fee(1)\n  })\n  test('a', () => {})\n})\ntest('b', () => {})", "fee,"},
		{"a.test.js", "let mod\nbeforeEach(async () => { mod = await import('./shop.js') })\ntest('a', () => { mod.fee() })\ntest('b', () => { mod.price() })", "fee,"},
		{"a.test.js", "const shop = require('./shop')\nconst { fee } = shop\ntest('a', () => { fee() })\ntest('b', () => { shop.price() })", "fee,"},
		{"a.test.js", "import { cart } from './cart'\ntest('a', () => { cart.fee() })", ""},
		{"a.test.js", "import make from './fresh.js'\ntest('a', () => { make() })\ntest('b', () => {})", "make,"},
		{"test_a.py", "import pytest\nfrom shop import fee\n\n@pytest.fixture\ndef paid():\n    return fee(1)\n\ndef test_a(paid):\n    pass\n\ndef test_b():\n    pass\n", "fee,"},
		{"test_a.py", "import pytest\nfrom shop import fee\n\n@pytest.fixture(autouse=True)\ndef paid():\n    return fee(1)\n\ndef test_a():\n    pass\n", "fee"},
		{"test_a.py", "from shop import fee\n\nclass TestA:\n    def setup_method(self):\n        self.f = fee(1)\n\n    def test_a(self):\n        pass\n\ndef test_b():\n    pass\n", "fee,"},
		{"test_a.py", "from decimal import fee\n\ndef test_a():\n    fee()\n", ""},
		{"test_a.py", "def test_a(monkeypatch):\n    monkeypatch.setattr(\"shop.fee\", 1)\n\ndef test_b(monkeypatch):\n    monkeypatch.setattr(\"other.fee\", 1)\n", "fee,"},
	} {
		lang := "javascript"
		if isPython(c.file) {
			lang = "python"
		}
		defs, _ := scan(lang, c.src, nil)
		use, _, _ := novelty(c.file, c.src, defs, shopOffer("fee"))
		got := []string{}
		for _, f := range defs {
			got = append(got, use(f))
		}
		if strings.Join(got, ",") != c.want {
			t.Errorf("%s\ngot %q, want %q", c.src, got, c.want)
		}
	}
	// A helper hands its own names on.
	_, passed, all := novelty("helpers.py", "from shop import fee\n\ndef paid():\n    return fee(1)\n\ndef plain():\n    return 1\n", nil, shopOffer("fee"))
	if passed["paid"] != "fee" || passed["plain"] != "" || all != "" {
		t.Error(passed, all)
	}
}

func TestImportsOfNewCodeAreRemoved(t *testing.T) {
	for _, c := range []struct{ file, src, want string }{
		{"a.test.js", "import { fee, price as p } from './shop'\nx", "import { price as p } from './shop'; const fee = undefined\nx"},
		{"a.test.js", "import {\n  fee,\n  price,\n} from './shop'\nx", "import { price } from './shop'; const fee = undefined\n\n\n\nx"},
		{"a.test.js", "import make, { a } from './fresh.js'\nx", "const a = undefined; const make = undefined\nx"},
		{"a.test.js", "const { a } = require('./fresh')\nx", "const { a } = ({})\nx"},
		{"a.test.js", "const { fee } = require('./shop')\nx", "const { fee } = require('./shop')\nx"},
		{"a.test.js", "import { price } from './shop'\nx", "import { price } from './shop'\nx"},
		{"test_a.py", "from shop import (\n    fee,  # new\n    price,\n)\nx\n", "from shop import price; fee = None\n\n\n\nx\n"},
		{"test_a.py", "try:\n    from shop import fee as f\nexcept ImportError:\n    pass\n", "try:\n    f = None\nexcept ImportError:\n    pass\n"},
		{"test_a.py", "import fresh\nfrom fresh import a\n", "fresh = None\na = None\n"},
		{"test_a.py", "import os, shop\nfrom os import path\n", "import os, shop\nfrom os import path\n"},
	} {
		if got := withoutNew(c.file, c.src, shopOffer("fee")); got != c.want {
			t.Errorf("%s\ngot  %q\nwant %q", c.src, got, c.want)
		}
	}
}

func TestDeclaredNames(t *testing.T) {
	for src, want := range map[string]string{
		"export const A = 2, BUILD = f(1, 2)\nexport const next = 1": "A BUILD default next",
		"export const { a: alpha, b } = { a: 5 }":                    "alpha b default",
		"export const go = (a, b) => {\n  return a, b\n}, last = 1;": "default go last",
		"export let one: Map<string> =\n  make(), two":               "default one two",
	} {
		names := exported("a.ts", src+"\nexport default 1")
		got := []string{}
		for name := range names {
			got = append(got, name)
		}
		slices.Sort(got)
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %q", src, got)
		}
	}
}

func TestQuotedCrashesAreFailures(t *testing.T) {
	for message, want := range map[string]string{
		"TypeError: Cannot read properties of undefined (reading 'a')\n    at /r/a.test.js:1:1":                                                     "absent",
		"TypeError: Cannot read properties of undefined (reading 'a')\n    at /r/src/a.js:1:1":                                                      "fail",
		"TypeError: x is not iterable\n    at /r/node_modules/lib/i.js:1:1\n    at /r/src/a.js:1:1":                                                 "fail",
		"Error: expect(received).not.toThrow()\nError message: \"Cannot read properties of undefined (reading 'a')\"\n    at /r/a.test.js:1:1":      "fail",
		"AssertionError: expected [Function] to not throw an error but 'TypeError: cart.fee is not a function' was thrown\n    at /r/a.test.js:1:1": "absent",
	} {
		if got := failure(message, "/r", "a.test.js"); got.state != want {
			t.Errorf("%s: %s", message, got.state)
		}
	}
}

func TestSupportByName(t *testing.T) {
	for name, want := range map[string]bool{"src/test-utils.tsx": true, "src/testUtils.js": true, "mail/fake.go": true, "mail/mock_sender.go": true, "app/factories.py": true, "src/tests.js": false, "src/fakery.js": false, "mail/mockingbird.go": false, "src/utils.js": false} {
		if support(name, nil) != want {
			t.Error(name)
		}
	}
	for name, want := range map[string]bool{"cases/a.json": true, "examples/limits.yaml": true, ".github/workflows/ci.yml": false, "action.yml": false, "package.json": false} {
		if isData(name) != want {
			t.Error(name)
		}
	}
}

// One test of a new function must not hide the regression test beside it.
func TestFixBesideNewFunction(t *testing.T) {
	t.Parallel()
	needs(t, "node")
	f := newFixture(t)
	f.commit(map[string]string{"package.json": `{"type":"module"}`, "src/slug.js": "export const slug = s => s.replace(' ', '-')\n"})
	head := "import test from 'node:test'\nimport assert from 'node:assert/strict'\n"
	f.commit(map[string]string{
		"src/slug.js":       "export const slug = s => s.replaceAll(' ', '-')\nexport const isSlug = s => s === slug(s)\n",
		"src/title.js":      "export default s => s.toUpperCase()\n",
		"src/slug.test.js":  head + "import { isSlug, slug } from './slug.js'\nimport title from './title.js'\ntest('every space', () => { assert.equal(slug('a b c'), 'a-b-c') })\ntest('is slug', () => { assert.equal(isSlug('a'), true) })\ntest('title', () => { assert.equal(title('a'), 'A') })\n",
		"src/test-utils.js": "export const words = 'a b c'\n",
		"src/more.test.js":  head + "import { slug } from './slug.js'\nimport { words } from './test-utils.js'\ntest('helper', () => { assert.equal(slug(words), 'a-b-c') })\n",
	})
	expect(t, f.run(Options{Repeat: 1}), map[string]string{
		"src/slug.test.js::every space": FailsBefore, "src/slug.test.js::is slug": NotComparable, "src/slug.test.js::title": NotComparable, "src/more.test.js::helper": FailsBefore,
	})
}

func TestCasesOfAWholeGroup(t *testing.T) {
	js := scanJavaScript("describe.each([\n  [1],\n])('n %i', (n) => {\n  test('a', () => {})\n})\ntest('b', () => {})")
	py := scanPython("@pytest.mark.parametrize('n', [\n    1,\n])\nclass TestA:\n    def test_a(self, n):\n        pass\n\ndef test_b():\n    pass\n")
	for _, list := range [][]found{js, py} {
		changed := []span{{start: 2, end: 2}}
		if len(list) != 2 || !list[0].touched(changed) || list[1].touched(changed) {
			t.Errorf("%+v", list)
		}
	}
}
