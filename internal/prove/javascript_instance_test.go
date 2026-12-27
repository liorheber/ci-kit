package prove

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJSAdjacentInstanceReplay(t *testing.T) {
	const body = `export class Label {
  constructor(meta) { this.meta = meta }
  render(options) {
    return this.meta.name + options.parts.join('-')
  }
}`
	const example = `import {Label as Tag} from './label.mjs'
import fs from 'node:fs'
fs.writeFileSync(%q, 'executed')
const item = new Tag({name:'blue)'})
// A literal assertion, never a test command.
assert.equal(item.render({parts: [37, 51]}), 'blue)37-51')
`
	marker := filepath.Join(t.TempDir(), "test-ran")
	root := nodeFixture(t, map[string]string{"label.mjs": body, "label.test.mjs": fmt.Sprintf(example, marker)})
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Tests", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
	git("init", "-q")
	git("add", "label.mjs", "label.test.mjs")
	git("commit", "-qm", "base")
	for file, src := range map[string]string{
		"label.mjs":      strings.Replace(body, "join('-')", "join('.')", 1),
		"label.test.mjs": strings.Replace(fmt.Sprintf(example, marker), "blue", "head", 1),
	} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("commit", "-qam", "head")
	options := Options{Cwd: root, Base: "HEAD^", Head: "HEAD", Trust: true, Timeout: 20 * time.Second, MaxInputs: 1}
	report, err := Run(options)
	if err != nil || report.Sources["test"] != 1 || len(report.Changes) != 1 {
		t.Fatal(err, encode(report))
	}
	c := report.Changes[0]
	if c.Function != "Label.prototype.render" || encode(c.Input.Args) != `[[{"name":"blue)"}],{"parts":[37,51]}]` || c.Before.Value != "blue)37-51" || c.After.Value != "blue)37.51" {
		t.Fatal(encode(c))
	}
	prefix := "ci-kit prove --trust --base " + report.Base + " --head " + report.Head + " --replay "
	if !strings.HasPrefix(c.Replay, prefix) {
		t.Fatal(c.Replay)
	}
	git("rm", "-q", "label.test.mjs")
	git("commit", "-qm", "move HEAD")
	options.Base, options.Head, options.Replay = report.Base, report.Head, strings.TrimPrefix(c.Replay, prefix)
	again, err := Run(options)
	if err != nil || again.Compared != 1 || len(again.Changes) != 1 || again.Changes[0].Replay != c.Replay || encode(again.Changes[0].Before) != encode(c.Before) || encode(again.Changes[0].After) != encode(c.After) {
		t.Fatal(err, encode(again))
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("test executed: %v", err)
	}
}

func TestJSAdjacentBindings(t *testing.T) {
	for _, tc := range []struct{ name, file, src, example, want string }{
		{"CommonJS", "library.cjs", "module.exports = class {read(n){return n}}", `const Book = require('./library.cjs'); const shelf = new Book(); shelf.read(881)`, "[881]"},
		{"ES namespace", "library.mjs", "export class Book {constructor(n){this.n=n} read(v){return v}}", `import * as library from './library.mjs'
test('library', () => { const book = new library.Book(872); expect(book.read('left')).toBe(true) })`, `[[872],"left"]`},
		{"TypeScript alias", "library.ts", "export class Book {constructor(n:number){} read(v:number){return v}}", `import {Book as B} from './library.js'
const item: B = new B(981); await item!.read(883)`, "[[981],883]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.HasSuffix(tc.file, ".ts") && exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run() != nil {
				t.Skip("requires Node TS support")
			}
			root := nodeFixture(t, map[string]string{tc.file: tc.src, "test/call" + filepath.Ext(tc.file): strings.ReplaceAll(tc.example, "'./", "'../")})
			ts, err := jsTargets(context.Background(), root, tc.file, []int{1})
			if err != nil || len(ts) != 1 || len(ts[0].Inputs) == 0 || ts[0].Inputs[0].Source != "test" || encode(ts[0].Inputs[0].Args) != tc.want {
				t.Fatal(err, encode(ts))
			}
		})
	}
}

func TestJSAdjacentRejectsUnprovenBindings(t *testing.T) {
	const header = "import {Box} from './box.mjs';\n"
	files := map[string]string{"box.mjs": "export class Box {constructor(v){this.v=v} read(n){return n}}"}
	for i, example := range []string{
		"const b = new Box(11); b.clear(); b.read(22)",
		"const b = new Box(11); mutate(b); b.read(22)",
		"const b = new Box(11); b.v=1; b.read(22)",
		"const b = new Box(11); const alias = b; alias.read(22)",
		"const b = new Box(11); other.read(22)",
		"const b = new Box(11); b2.read(22)",
		"let b = new Box(11); b.read(22)",
		"const b = new Box(seed); b.read(22)",
		"const b = new Box(11); b.read(dynamic)",
		"const b = new Box([seed]); b.read(22)",
		"const b = new Box(11); b.read(1+2)",
		"const b = new Box(11); assert.equal(another(), b.read(22))",
		"const b = new Box(11); expect(update(b)).toEqual(b.read(22))",
		"function sample(Box){ const b = new Box(11); b.read(22) }",
		"const C = Box; const b = new C(11); b.read(22)",
		"const b = new Box(11); other.b.read(22)",
		"// const b = new Box(11); b.read(22)",
		"const text = 'const b = new Box(11); b.read(22)'",
	} {
		files[fmt.Sprintf("bad%d.test.mjs", i)] = header + example
	}
	files["other.test.mjs"] = "import {Box} from './different.mjs'; const b = new Box(11); b.read(22)"
	files["property.test.cjs"] = "const {Box} = require('./box.mjs').nested; const b = new Box(11); b.read(22)"
	files["scope.test.cjs"] = "function setup(){ const {Box} = require('./box.mjs'); } const b = new Box(11); b.read(22)"
	files["mutable.test.cjs"] = "let {Box} = require('./box.mjs'); const b = new Box(11); b.read(22)"
	files["alias.test.mjs"] = "import {Box as B} from './box.mjs'; const b = new Box(11); b.read(22)"
	root := nodeFixture(t, files)
	ts, err := jsTargets(context.Background(), root, "box.mjs", []int{1})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, encode(ts))
	}
	for _, in := range ts[0].Inputs {
		if in.Source == "test" {
			t.Fatalf("unverified example: %s", encode(in))
		}
	}
}

func TestJSAdjacentPrefersActualEmittedFile(t *testing.T) {
	if exec.Command("node", "-e", "if(!process.features.typescript)process.exit(1)").Run() != nil {
		t.Skip("requires Node TS support")
	}
	root := nodeFixture(t, map[string]string{
		"library.ts":      "export class Box {constructor(n:number){} read(v:number){return v}}",
		"library.js":      "export class Box {constructor(n){} read(v){return v}}",
		"library.test.ts": "import {Box} from './library.js'; const b: Box = new Box(731); b.read(123)",
	})
	ts, err := jsTargets(context.Background(), root, "library.ts", []int{1})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, encode(ts))
	}
	for _, in := range ts[0].Inputs {
		if in.Source == "test" {
			t.Fatalf("call belongs to library.js: %s", encode(in))
		}
	}
}
