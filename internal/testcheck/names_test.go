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
		{"a.test.js", "import { fee } from './shop'\ntest('a', () => { go({ ...fee }) })\ntest('b', () => { go({ fee: 1 }) })", "fee,"},
		{"a.test.js", "test('a', async () => { (await import('./shop')).fee })\ntest('b', () => { require('./shop').price })", "fee,"},
		{"a.test.js", "import make from './fresh.js'\ntest('a', () => { make() })\ntest('b', () => {})", "make,"},
	} {
		lang := "javascript"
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
	_, passed, all := novelty("helpers.js", "import { fee } from './shop'\nexport const paid = () => fee(1)\nexport const plain = () => 1\nexport default function make() {\n  return paid()\n}", nil, shopOffer("fee"))
	if passed["paid"] != "fee" || passed["default"] != "fee" || passed["plain"] != "" || all != "" {
		t.Error(passed, all)
	}
}

func TestImportsOfNewCodeAreRemoved(t *testing.T) {
	for _, c := range []struct{ file, src, want string }{
		{"a.test.js", "import { fee, price as p } from './shop'\nx", "import { price as p } from './shop'; const fee = <fee>\nx"},
		{"a.test.js", "import {\n  fee,\n  price,\n} from './shop'\nx", "import { price } from './shop'; const fee = <fee>\n\n\n\nx"},
		{"a.test.js", "import make, { a } from './fresh.js'\nx", "const a = <a>; const make = <make>\nx"},
		{"a.test.js", "const { a } = require('./fresh')\nx", "const { a } = ({ a: <a> })\nx"},
		{"a.test.js", "const { fee } = require('./shop')\nx", "const { fee } = ({ fee: <fee>, ...(require('./shop')) })\nx"},
		{"a.js", "export { fee, price } from './shop'\nx", "export { price as price } from './shop'; export const fee = <fee>\nx"},
		{"a.test.js", "import { price } from './shop'\nx", "import { price } from './shop'\nx"},
	} {
		got := withoutNew(c.file, c.src, shopOffer("fee"))
		for _, name := range []string{"fee", "a", "make"} {
			got = strings.ReplaceAll(got, standIn(name, c.file), "<"+name+">")
		}
		if got != c.want {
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
		"AssertionError: expected [Function] to not throw an error but 'TypeError: cart.fee is not a function' was thrown\n    at /r/a.test.js:1:1": "fail",
		"Error: ciKitNew MAX\n    at /r/src/a.js:1:1":                                                                                               "absent",
		"Error: expected [Function ciKitNew MAX] to be 9\n    at /r/a.js:1:1":                                                                       "absent",
	} {
		if got := failure(message, "/r", "a.test.js"); got.state != want {
			t.Errorf("%s: %s", message, got.state)
		}
	}
}

func TestSupportByName(t *testing.T) {
	for name, want := range map[string]bool{"src/test-utils.tsx": true, "src/testUtils.js": true, "mail/fake.go": true, "mail/mock_sender.go": true, "app/factories.py": false, "app/factory.ts": false, "app/test_factories.py": true, "src/tests.js": false, "src/fakery.js": false, "mail/mockingbird.go": false, "src/utils.js": false} {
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

// The old code calls onDone, so a crash on it is the bug. It has no refund.
func TestQuotedNamesOfNewMethods(t *testing.T) {
	t.Parallel()
	needs(t, "node")
	f := newFixture(t)
	f.commit(map[string]string{"package.json": `{"type":"module"}`, "src/cart.js": "export class Cart {\n  save(onDone) { onDone() }\n}\n"})
	f.commit(map[string]string{
		"src/cart.js":      "export const LIMITS = { max: 3 }\nexport class Cart {\n  save(onDone) { onDone?.() }\n  refund() {}\n  limit(o) { return o.max }\n}\n",
		"src/cart.test.js": "import test from 'node:test'\nimport assert from 'node:assert/strict'\nimport { Cart, LIMITS } from './cart.js'\ntest('no callback', () => { assert.doesNotThrow(() => new Cart().save()) })\ntest('refund', () => { assert.doesNotThrow(() => new Cart().refund()) })\ntest('spread', () => { assert.deepEqual({ ...LIMITS }, { max: 3 }) })\n",
	})
	expect(t, f.run(Options{Repeat: 1}), map[string]string{
		"src/cart.test.js::no callback": FailsBefore, "src/cart.test.js::refund": NotComparable, "src/cart.test.js::spread": NotComparable,
	})
}

func TestAliasesFindTheNearestFile(t *testing.T) {
	m := &modules{files: []string{"src/utils.ts", "src/features/cart/utils.ts", "packages/a/src/utils.ts", "lib/index.js", "index.js"}, packages: map[string]string{"@acme/lib": "lib", "app": "."}, change: map[string]bool{"lib/index.js": true}}
	for _, c := range []struct{ file, module, want string }{
		{"src/pages/a.test.ts", "@/utils", "src/utils.ts"},
		{"src/features/cart/a.test.ts", "@/utils", "src/utils.ts"},
		{"packages/a/test/a.test.ts", "@/utils", "packages/a/src/utils.ts"},
		{"src/a.test.ts", "./utils.js", "src/utils.ts"},
		{"test/a.test.js", "..", "index.js"},
		{"test/a.test.js", "@acme/lib", "lib/index.js"},
		{"test/a.test.js", "lodash", ""},
	} {
		if got := strings.Join(m.resolve(c.file, c.module), " "); got != c.want {
			t.Errorf("%s from %s: %q", c.module, c.file, got)
		}
	}
}

func TestPythonNamesInBranches(t *testing.T) {
	src := "try:\n    import fast  # quick\n    FAST = True\nexcept ImportError:\n    FAST = False\nA, B = 1, 2\ncall(\n    depth=1,\n)\ndef f():\n    local = 1\n    if local:\n        inner = 2\nif FAST:\n    def g(): pass\n    if A:\n        DEEP = 1\n"
	got := strings.Join(sortedKeys(exported("a.py", src)), " ")
	if got != "A B DEEP FAST f g" {
		t.Error(got)
	}
}

func TestForwardedModules(t *testing.T) {
	for src, want := range map[string]string{
		"export * from './a'":                                               "./a",
		"module.exports = require('./a')":                                   "./a",
		"module.exports = { ...require('./a'), x: 1 }":                      "./a",
		"const core = require('./a')\nmodule.exports = { x: 1, ...core }\n": "./a",
		"const core = require('./a')\nmodule.exports = core\n":              "./a",
		"module.exports = require('./a').b":                                 "",
		"module.exports = { x: require('./a') }":                            "",
	} {
		if got := strings.Join(forwarded(src), " "); got != want {
			t.Errorf("%s: %q", src, got)
		}
	}
}

func TestOwnVariables(t *testing.T) {
	for code, want := range map[string]bool{
		"const total = 1": true, "const { total } = order()": true, "const [a, total] = use()": true, "items.map((total) => total + 1)": true,
		"items.map(total => 1)": true, "expect(total([1])).toBe(3)": false, "const subtotal = total(1)": false, "run(() => total())": false,
	} {
		if got := declares(code, "total"); got != want {
			t.Errorf("%s: %v", code, got)
		}
	}
}

// New names that reach a test on a path its imports do not show, and errors
// that only look like proof.
func TestHiddenNewNames(t *testing.T) {
	t.Parallel()
	needs(t, "node")
	f := newFixture(t)
	f.commit(map[string]string{
		"package.json": `{"main":"lib/index.js"}`, "lib/index.js": "module.exports = { ...require('./core') }\n",
		"lib/core.js": "exports.clamp = n => n\nexports.place = (repo, o) => { repo.save(o); return o.id }\nexports.make = () => ({})\n",
	})
	f.commit(map[string]string{
		"lib/core.js": "exports.LIMIT = 50\nexports.clamp = n => Math.min(n, 50)\nexports.place = (repo, o) => { repo.upsert(o); return o.id }\nexports.make = () => ({ close() {} })\n",
		"test/core.test.js": `const test = require('node:test')
const assert = require('node:assert/strict')
const { clamp, LIMIT, place, make } = require('..')
const load = () => require('../lib/core')
test('clamps', () => { assert.equal(clamp(99), 50) })
test('limit', () => { assert.equal(LIMIT, 50) })
test('loaded', () => { assert.equal(load().LIMIT, 50) })
test('fake', () => { assert.equal(place({ upsert() {} }, { id: 1 }), 1) })
test('close', () => { const c = make(); assert.doesNotThrow(() => c.close()) })
`,
	})
	expect(t, f.run(Options{Repeat: 1}), map[string]string{
		"test/core.test.js::clamps": FailsBefore, "test/core.test.js::limit": NotComparable, "test/core.test.js::loaded": NotComparable,
		"test/core.test.js::fake": NotComparable, "test/core.test.js::close": NotComparable,
	})
}

func TestNamespaceImportsKeepWhatExists(t *testing.T) {
	names := map[string]bool{"fee": true}
	for src, want := range map[string]string{
		"import * as shop from './shop'\nx":            "import * as ciKitReal_shop from './shop'; const shop = " + widened("ciKitReal_shop", "a.js", names) + "\nx",
		"import *\n  as shop from './shop'\nx":         "import *\n  as ciKitReal_shop from './shop'; const shop = " + widened("ciKitReal_shop", "a.js", names) + "\nx",
		"const shop = require('./shop')\nx":            "const shop = " + widened("require('./shop')", "a.js", names) + "\nx",
		"const shop = await import('./shop')\nx":       "const shop = " + widened("await import('./shop')", "a.js", names) + "\nx",
		"const shop = import('./shop')\nx":             "const shop = import('./shop')\nx",
		"import type * as shop from './shop'\nx":       "import type * as shop from './shop'\nx",
		"jest.mock('./fresh.js')\nvi.mock('./shop')\n": "void 0\nvi.mock('./shop')\n",
	} {
		if got := withoutNew("a.js", src, shopOffer("fee")); got != want {
			t.Errorf("%s\n%s", src, got)
		}
	}
}

func TestMembers(t *testing.T) {
	show := func(name, src string) string {
		list := []string{}
		all := members(name, src)
		for _, owner := range sortedKeys(all) {
			list = append(list, owner+":"+strings.Join(sortedKeys(all[owner]), ","))
		}
		return strings.Join(list, " ")
	}
	js := "export enum Status { Draft = 'a, b', Paid }\nexport const ERRORS: Record<string, string> = Object.freeze({ locked: 'x', nested: { deep: 1 }, paid })\nclass Limits extends Base { static readonly MAX = 1; static of(a: number) { return a }\n  run() {} }\n"
	if got := show("a.ts", js); got != "ERRORS:locked,nested,paid Limits:MAX,of Status:Draft,Paid" {
		t.Error(got)
	}
	py := "class Status(Enum):\n    \"\"\"A = 1\"\"\"\n    DRAFT = \"draft\"  # B = 2\n    count: int = 0\n\n    def go(self):\n        local = 1\n\nMAX = 1\nclass Empty: pass\n"
	if got := show("a.py", py); got != "Empty: Status:DRAFT,count,go()" {
		t.Error(got)
	}
}

func TestMethodDefinitions(t *testing.T) {
	for src, want := range map[string]bool{
		"class A {\n  async refund(a: number): Promise<void> {\n": true, "const a = {\n  refund: (x) => x,\n": true, "  refund = async () => {}": true,
		"  this.refund(1)": false, "return refund(1)": false, "  refund(1)\n": false,
	} {
		if got := method("refund", false).MatchString(src); got != want {
			t.Errorf("%q: %v", src, got)
		}
	}
	if !method("refund", true).MatchString("    async def refund(self):") || method("refund", true).MatchString("a.refund()") {
		t.Error("python")
	}
}

// Errors on the old code that an assertion about errors, or undefined, hides.
func TestNewMembersAreNotProof(t *testing.T) {
	t.Parallel()
	needs(t, "node")
	f := newFixture(t)
	f.commit(map[string]string{
		"package.json":   `{"type":"module"}`,
		"src/account.js": "export const Status = { paid: 1 }\nexport const ships = s => s === Status.paid\nexport class Account {\n  name() { return 'x' }\n}\n",
		"src/save.js":    "// save with save()\nexport class Users {\n  save(repo, u) { repo.save(u); return u }\n}\n",
	})
	f.commit(map[string]string{
		"src/account.js": "export const Status = { paid: 1, refunded: 2 }\nexport const ships = s => s === Status.paid\nexport class Account {\n  name() { return 'y' }\n  refund(n) {\n    if (n < 0) throw new RangeError('n')\n  }\n}\n",
		"src/save.js":    "// save with save()\nexport class Users {\n  save(repo, u) { repo.upsert(u); return u }\n}\n",
		"src/account.test.js": `import test from 'node:test'
import assert from 'node:assert/strict'
import { Account, Status, ships } from './account.js'
import { Users } from './save.js'
const logger = { lines: [] }
test('name', () => { assert.equal(new Account().name(), 'y', logger.lines.join()) })
test('refuses', () => { assert.throws(() => new Account().refund(-1)) })
test('refunded', () => { assert.equal(ships(Status.refunded), false) })
test('saves', () => { assert.equal(new Users().save({ upsert() {} }, 1), 1) })
`,
	})
	expect(t, f.run(Options{Repeat: 1}), map[string]string{
		"src/account.test.js::name": FailsBefore, "src/account.test.js::refuses": NotComparable,
		"src/account.test.js::refunded": NotComparable, "src/account.test.js::saves": NotComparable,
	})
}
