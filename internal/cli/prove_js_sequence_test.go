package cli

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func jsSequenceFixture(t *testing.T, ext, source, workload string) string {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "cart"+ext, source)
	write(t, dir, "run"+ext, workload)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "cart"+ext, strings.Replace(source, "* 2", "* 3", 1))
	write(t, dir, "run"+ext, "throw Error('head workload must not run')")
	git(t, dir, "commit", "-am", "head")
	return dir
}

func TestProveRecordJSMethodSequence(t *testing.T) {
	for _, ext := range []string{".cjs", ".mjs", ".mts"} {
		t.Run(ext, func(t *testing.T) {
			body := `class Cart {
  constructor(prices) { this.prices = prices; prices.push(1) }
  add(price) { this.prices.push(price) }
  total() { return this.prices.reduce((a,b) => a+b, 0) * 2 }
}`
			prefix, load := "exports.Cart = ", "const {Cart} = require('./cart.cjs')"
			if ext != ".cjs" {
				if exec.Command("node", "-e", "if(!require('node:module').registerHooks)process.exit(1)").Run() != nil {
					t.Skip("requires synchronous Node hooks")
				}
				prefix, load = "export ", "import {Cart} from './cart"+ext+"'"
			}
			if ext == ".mts" {
				if exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run() != nil {
					t.Skip("requires Node type stripping")
				}
				body = strings.Replace(body, "constructor(prices)", "constructor(prices: number[])", 1)
			}
			dir := jsSequenceFixture(t, ext, prefix+body, load+`
const cart = new Cart([2])
cart.add(5)
cart.add(5)
if (cart.total() !== 26) throw Error('base workload failed')
`)
			r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--record", "run"+ext, "--sequence")
			if r.Compared != 3 || r.Sources["recorded"] != 3 || len(r.Changes) != 1 || len(r.Skipped) != 0 {
				t.Fatal(r)
			}
			c := r.Changes[0]
			if c.Function != "Cart.prototype.total" || len(c.Input.Setup) != 2 || c.Before.Value != 26.0 || c.After.Value != 39.0 ||
				!reflect.DeepEqual(c.Input.Args, []any{[]any{[]any{2.0}}}) {
				t.Fatal(c)
			}
			for _, step := range c.Input.Setup {
				if step.Function != "Cart.prototype.add" || !reflect.DeepEqual(step.Args, []any{[]any{[]any{2.0}}, 5.0}) {
					t.Fatal(step)
				}
			}
			again := proveResult(t, dir, exitcode.Findings, strings.Fields(c.Replay)[2:]...)
			if again.Compared != 1 || len(again.Changes) != 1 || !reflect.DeepEqual(again.Changes[0].Input.Setup, c.Input.Setup) ||
				!reflect.DeepEqual(again.Changes[0].Before, c.Before) || !reflect.DeepEqual(again.Changes[0].After, c.After) {
				t.Fatal(again)
			}
		})
	}
}

func TestProveRecordJSNoArgClassSequence(t *testing.T) {
	dir := jsSequenceFixture(t, ".cjs", `module.exports = class {
  #count = 0
  static add(n) { return n }
  add(n) { this.increase(n) }
  increase(n) { this.#count += n }
  total() { return this.#count * 2 }
}`, `const Counter = require('./cart.cjs')
const counter = new Counter()
counter.add(7)
if (counter.total() !== 14) throw Error('wrong receiver')`)
	r := proveResult(t, dir, exitcode.Findings, "--base", "HEAD^", "--trust", "--record", "run.cjs", "--sequence")
	if r.Compared != 2 || len(r.Skipped) != 0 || len(r.Changes) != 1 {
		t.Fatal(r)
	}
	c := r.Changes[0]
	if c.Function != "default.total" || c.Before.Value != 14.0 || c.After.Value != 21.0 ||
		len(c.Input.Setup) != 1 || c.Input.Setup[0].Function != "default.prototype.add" {
		t.Fatal(c)
	}
}

func TestProveRejectsAmbiguousJSMethodSequences(t *testing.T) {
	const source = `exports.Cart = class {
  constructor(prices) { this.prices = prices }
  add(item) { this.prices.push(item) }
  async load() { this.add(1) }
  total() { return this.prices.length * 2 }
}
exports.ping = () => 1
exports.Default = class { constructor(n=2) { this.n=n } total(){return this.n} }`
	for name, script := range map[string]string{
		"two receivers":               "new Cart([]).add(3); new Cart([]).total()",
		"replaced prototype":          "Cart.prototype.total = () => 7; new Cart([]).total()",
		"equivalent field assignment": "const c = new Cart([]); c.prices = []; c.total()",
		"external mutation":           "const c = new Cart([]); c.add(2); c.prices.push(7); c.total()",
		"custom binding":              "const c = new Cart([]); c.add.call({prices:[]}, 1); c.total()",
		"shared identity":             "const c = new Cart([]); c.add(c.prices); c.total()",
		"subclass":                    "class Sub extends Cart {} new Sub([]).total()",
		"pending constructor":         "const c = new Cart([]); ping(); c.total()",
		"ignored constructor":         "ping(); new Cart([])",
		"optional constructor":        "new Default(7).total()",
		"async method":                "const c = new Cart([]); c.load(); c.total()",
		"unsupported argument":        "const c = new Cart([]); c.add(undefined); c.total()",
	} {
		t.Run(name, func(t *testing.T) {
			dir := jsSequenceFixture(t, ".cjs", source, "const {Cart, Default, ping} = require('./cart.cjs'); "+script)
			var out, stderr strings.Builder
			code := Run([]string{"prove", "--cwd", dir, "--json", "--base", "HEAD^", "--trust", "--sequence", "--record", "run.cjs"}, &out, &stderr)
			if code != exitcode.Error || out.Len() != 0 || !strings.Contains(stderr.String(), "incomplete recording") {
				t.Fatalf("code %d stdout %s stderr %s", code, out.String(), stderr.String())
			}
		})
	}
}
