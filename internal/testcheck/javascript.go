package testcheck

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/liorheber/ci-kit/internal/term"
)

//go:embed node-reporter.mjs
var nodeReporter []byte

var (
	jsCall    = regexp.MustCompile(`^([A-Za-z_$][\w$]*)((?:\.[a-zA-Z]+)*)\s*`)
	jsNext    = regexp.MustCompile(`(?m)^[ \t]*(?:describe|suite|context|test|it)\b[.(<\x60]`)
	jsRename  = regexp.MustCompile(`\b(test|it|describe|suite)\s+as\s+([\w$]+)|\b(?:const|let|var)\s+([\w$]+)\s*=\s*([^\n;]*)`)
	jsKeyword = regexp.MustCompile(`(?:^|[^\w$.])(?:return|typeof|case|in|of|delete|void|throw|new|else|do|await|yield)$`)
	jsLetter  = regexp.MustCompile(`[A-Za-z0-9]$`)
	jsWord    = regexp.MustCompile(`[\w$.]$`)
	jsVar     = regexp.MustCompile(`\$\{[^}]*\}|%[a-zA-Z%#$]|\$#|\$[a-zA-Z_][\w.]*`)
	jsURL     = regexp.MustCompile(`[a-z]:///?[\w[]$`) // a link in JSX text
	jsImport  = regexp.MustCompile(`(?:from\s*|require\(\s*|import\s*\(?\s*)['"]([^'"]+)['"]`)
)

// blank replaces strings, comments, templates and regular expressions with
// spaces. Offsets and newlines stay the same, so brackets can be matched on the
// result and titles read from the original.
func blank(src string) string {
	out := []byte(src)
	wipe := func(from, to int) {
		for i := from; i < to && i < len(out); i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	// The closing backtick stays visible so a test.each table can be skipped.
	segment := func(from, to int) {
		if to > from && src[to-1] == '`' {
			to--
		}
		wipe(from, to)
	}
	templates := []int{} // brace depth at each open ${
	depth := 0
	last, lastAt := byte('('), -1
	template := func(i int) int { // returns the index after the text segment
		for ; i < len(src); i++ {
			switch {
			case src[i] == '\\':
				i++
			case src[i] == '`':
				return i + 1
			case src[i] == '$' && i+1 < len(src) && src[i+1] == '{':
				templates = append(templates, depth)
				depth++
				return i + 2
			}
		}
		return i
	}
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case strings.HasPrefix(src[i:], "//") && !jsURL.MatchString(src[max(0, i-6):min(len(src), i+3)]):
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				end = len(src) - i
			}
			wipe(i, i+end)
			i += end
			continue
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				end = len(src) - i - 4
			}
			wipe(i, i+end+4)
			i += end + 4
			continue
		case c == '\'' && i > 0 && jsLetter.MatchString(src[i-1:i]):
			// "Don't" in JSX text is not the start of a string.
		case c == '\'' || c == '"':
			j := i + 1
			for j < len(src) && src[j] != c && src[j] != '\n' {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			wipe(i+1, j)
			i, last, lastAt = min(j+1, len(src)), c, -1
			continue
		case c == '`':
			j := template(i + 1)
			segment(i+1, j)
			i, last, lastAt = j, '`', -1
			continue
		case c == '/' && !strings.HasPrefix(src[i:], "/>") && (strings.IndexByte("(,=:[!&|?{};>\n", last) >= 0 ||
			lastAt >= 0 && jsKeyword.MatchString(src[max(0, lastAt-10):lastAt+1])):
			j, class := i+1, false
			for j < len(src) && src[j] != '\n' && (src[j] != '/' || class) {
				switch src[j] {
				case '\\':
					j++
				case '[':
					class = true
				case ']':
					class = false
				}
				j++
			}
			if j < len(src) && src[j] == '/' {
				wipe(i, j+1)
				i, last, lastAt = j+1, '/', -1
				continue
			}
		case c == '{':
			depth++
		case c == '}':
			depth--
			if n := len(templates); n > 0 && templates[n-1] == depth {
				templates = templates[:n-1]
				j := template(i + 1)
				segment(i, j)
				i, last, lastAt = j, '`', -1
				continue
			}
		}
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			last, lastAt = c, i
		}
		i++
	}
	return string(out)
}

// closing returns the offset of the bracket that ends the call opened at i.
// Text in JSX can hold a lone parenthesis, so only a brace closes past one.
func closing(code string, i int) int {
	open := []byte{}
	for ; i < len(code); i++ {
		c := code[i]
		switch c {
		case '(', '[', '{':
			open = append(open, c)
		case ')', ']', '}':
			want := map[byte]byte{')': '(', ']': '[', '}': '{'}[c]
			for j := len(open) - 1; j >= 0; j-- {
				if open[j] == want {
					open = open[:j]
					break
				}
				if open[j] == '{' {
					break
				}
			}
			if len(open) == 0 {
				return i
			}
		}
	}
	return -1
}

// generic returns the offset after type arguments such as <[number, () => void]>.
func generic(code string, i int) int {
	if i >= len(code) || code[i] != '<' {
		return i
	}
	depth := 0
	for j := i; j < len(code); j++ {
		switch {
		case code[j] == '<':
			depth++
		case code[j] == '>' && code[j-1] != '=':
			if depth--; depth == 0 {
				for j++; j < len(code) && strings.IndexByte(" \t\r\n", code[j]) >= 0; j++ {
				}
				return j
			}
		}
	}
	return i
}

// testFunctions maps the names a file uses for test and describe. Vitest
// projects often add their own with test.extend.
func testFunctions(code string) map[string]string {
	kinds := map[string]string{"describe": "describe", "suite": "describe", "context": "describe", "test": "test", "it": "test"}
	for _, m := range jsRename.FindAllStringSubmatch(code, -1) {
		if m[1] != "" {
			kinds[m[2]] = kinds[m[1]]
			continue
		}
		for name, kind := range kinds {
			if regexp.MustCompile(`(?:^|[^\w$.])` + regexp.QuoteMeta(name) + `\.(?:extend|skip|only|skipIf|runIf|concurrent|sequential)\b`).MatchString(m[4]) {
				kinds[m[3]] = kind
				break
			}
		}
	}
	return kinds
}

// title reads the first argument when it is a plain string or template.
func title(src string, i int) string {
	for i < len(src) && strings.IndexByte(" \t\r\n", src[i]) >= 0 {
		i++
	}
	if i >= len(src) || strings.IndexByte("'\"`", src[i]) < 0 {
		return ""
	}
	var b strings.Builder
	for quote, j := src[i], i+1; j < len(src) && src[j] != quote; j++ {
		if src[j] == '\\' && j+1 < len(src) {
			j++
			switch src[j] {
			case 'n':
				b.WriteByte('\n')
				continue
			case 't':
				b.WriteByte('\t')
				continue
			case '\n':
				continue
			}
		}
		b.WriteByte(src[j])
	}
	return b.String()
}

func scanJavaScript(src string) []found {
	code := blank(src)
	type block struct {
		names []string
		end   int
	}
	kinds := testFunctions(code)
	stack, list := []block{}, []found{}
	for i := 0; i < len(code); i++ {
		if i > 0 && jsWord.MatchString(code[i-1:i]) {
			continue
		}
		m := jsCall.FindStringSubmatch(code[i:min(len(code), i+400)])
		if m == nil {
			continue
		}
		kind, members := kinds[m[1]], m[2]
		if kind == "" {
			i += len(m[1]) - 1
			continue
		}
		open := generic(code, i+len(m[0]))
		if open >= len(code) || code[open] != '(' && code[open] != '`' {
			continue
		}
		if strings.Contains(members, ".each") || strings.Contains(members, ".for") || strings.HasSuffix(members, "If") {
			// test.each(table)(title, fn), test.each`table`(title, fn) or test.skipIf(x)(title, fn)
			end := -1
			if code[open] == '(' {
				end = closing(code, open)
			} else if j := strings.IndexByte(code[open+1:], '`'); j >= 0 {
				end = open + 1 + j
			}
			if end < 0 {
				continue
			}
			next := strings.IndexByte(code[end+1:], '(')
			if next < 0 || strings.TrimSpace(code[end+1:end+1+next]) != "" {
				continue
			}
			open = end + 1 + next
		} else if code[open] != '(' {
			continue
		}
		name := title(src, open+1)
		if name == "" {
			continue
		}
		end := closing(code, open)
		closed := end >= 0
		if !closed {
			// Brackets the scanner cannot pair must not hide the tests that follow.
			end = len(code) - 1
			if next := jsNext.FindStringIndex(code[open:]); next != nil {
				end = open + next[0] - 1
			}
		}
		for len(stack) > 0 && stack[len(stack)-1].end < i {
			stack = stack[:len(stack)-1]
		}
		names := []string{}
		if len(stack) > 0 {
			names = append(names, stack[len(stack)-1].names...)
		}
		names = append(names, name)
		if kind != "test" {
			if !closed {
				end = len(code) - 1
			}
			stack = append(stack, block{names, end})
			i = open
			continue
		}
		list = append(list, found{name: strings.Join(names, " > "),
			start: 1 + strings.Count(src[:i], "\n"), end: 1 + strings.Count(src[:end], "\n")})
		// node:test allows subtests. The outer test already reports for them.
		i = end
	}
	return finish(src, list)
}

// matcher turns a title with placeholders into a pattern for generated names.
func matcher(name string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("(?s)^")
	last := 0
	for _, m := range jsVar.FindAllStringIndex(name, -1) {
		b.WriteString(regexp.QuoteMeta(name[last:m[0]]) + ".*")
		last = m[1]
	}
	b.WriteString(regexp.QuoteMeta(name[last:]) + "$")
	return regexp.MustCompile(b.String())
}

type packageFile struct {
	Scripts                                             map[string]string
	Dependencies, DevDependencies, OptionalDependencies map[string]string
}

func (p packageFile) has(name string) bool {
	return p.Dependencies[name] != "" || p.DevDependencies[name] != "" || p.OptionalDependencies[name] != ""
}

// javascriptRunner picks the runner a file was written for. Imports decide
// first, then the closest package.json that names one.
func javascriptRunner(read func(string) (string, bool), file, src string) (r runner, dir, reason string) {
	imports := map[string]bool{}
	for _, m := range jsImport.FindAllStringSubmatch(src, -1) {
		imports[m[1]] = true
	}
	closest := ""
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		raw, ok := read(path.Join(dir, "package.json"))
		if ok {
			var pkg packageFile
			_ = json.Unmarshal([]byte(raw), &pkg)
			if closest == "" {
				closest = dir
			}
			switch {
			case imports["node:test"]:
				return nodeRunner{flags: nodeFlags(pkg.Scripts["test"])}, dir, ""
			case imports["@playwright/test"]:
				return nil, dir, "Playwright tests need a running app. Set test_check.command to run them."
			case imports["bun:test"]:
				return nil, dir, "Bun tests need test_check.command."
			case imports["vitest"], !imports["@jest/globals"] && pkg.has("vitest"):
				if pkg.has("vitest") {
					return moduleRunner{name: "vitest"}, dir, ""
				}
			case imports["@jest/globals"], pkg.has("jest"):
				if pkg.has("jest") {
					return moduleRunner{name: "jest"}, dir, ""
				}
			}
		}
		if dir == "." || dir == "/" {
			break
		}
	}
	switch {
	case imports["node:test"]:
		return nodeRunner{}, ".", ""
	case closest == "":
		return nil, ".", "No package.json found for this test."
	}
	return nil, closest, "No Vitest, Jest or node:test setup found. Set test_check.command for this runner."
}

// moduleRunner starts Vitest or Jest from the project's installed packages.
type moduleRunner struct{ name string }

func (r moduleRunner) label() string { return r.name }

func (r moduleRunner) command(g *group, tests []*Test) string {
	files := shellFiles(relativeFiles(g, tests))
	if r.name == "jest" {
		return "npx jest --ci --runTestsByPath " + files
	}
	return "npx vitest run --retry=0 " + files
}

// entry finds the script behind a package's command in the closest node_modules.
func (r moduleRunner) entry(s snapshot, dir string) string {
	for {
		root := filepath.Join(s.root, filepath.FromSlash(dir), "node_modules", r.name)
		if raw, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
			var pkg struct{ Bin any }
			_ = json.Unmarshal(raw, &pkg)
			bin, _ := pkg.Bin.(string)
			if m, ok := pkg.Bin.(map[string]any); ok {
				bin, _ = m[r.name].(string)
			}
			if bin != "" {
				return filepath.Join(root, filepath.FromSlash(bin))
			}
		}
		if dir == "." || dir == "/" {
			return ""
		}
		dir = path.Dir(dir)
	}
}

func (r moduleRunner) run(ctx context.Context, s snapshot, g *group, tests []*Test) batch {
	return timed(func() batch {
		entry := r.entry(s, g.dir)
		if entry == "" {
			return batch{problem: r.name + " is not installed. Install the project's packages first, or set test_check.setup."}
		}
		report, done, err := reportFile("json")
		if err != nil {
			return batch{problem: err.Error()}
		}
		defer done()
		args := []string{entry}
		if r.name == "jest" {
			args = append(args, "--ci", "--json", "--outputFile="+report, "--coverage=false", "--runTestsByPath")
		} else {
			args = append(args, "run", "--reporter=json", "--outputFile="+report, "--coverage.enabled=false", "--retry=0")
		}
		dir := filepath.Join(s.root, filepath.FromSlash(g.dir))
		p := execute(ctx, dir, environment(s.repo.root, s.root, "CI=true", "NO_COLOR=1"), "node", append(args, relativeFiles(g, tests)...)...)
		raw, _ := os.ReadFile(report)
		return parseJest(p, raw, r.name, s.root, tests)
	})
}

func parseJest(p processResult, raw []byte, name, root string, tests []*Test) batch {
	b := batch{results: map[string]outcome{}, code: p.code, problem: p.trouble(name)}
	var report struct {
		TestResults []struct {
			Name, Message    string
			Status           string
			AssertionResults []struct {
				AncestorTitles  []string
				Title, Status   string
				FailureMessages []string
				Invocations     int
			}
		}
	}
	if json.Unmarshal(raw, &report) != nil {
		if b.problem == "" {
			b.problem = firstLines(string(p.stderr)+string(p.stdout), 3)
		}
		return b
	}
	problems := map[string]string{}
	c := collector{}
	for _, file := range report.TestResults {
		rel := file.Name
		if inner, ok := inside(root, file.Name); ok {
			rel = filepath.ToSlash(inner)
		}
		if len(file.AssertionResults) == 0 && file.Message != "" {
			problems[rel] = firstLines(file.Message, 3)
		}
		// Vitest marks tests as skipped when a hook before them fails.
		hook := name == "vitest" && file.Status == "failed"
		for _, a := range file.AssertionResults {
			hook = hook && a.Status != "failed"
		}
		for _, a := range file.AssertionResults {
			o := outcome{state: "skip"}
			switch a.Status {
			case "skipped", "pending":
				if hook {
					o = outcome{state: "absent", message: "A setup hook failed before this test ran."}
					if file.Message != "" {
						o = failure(file.Message, rel)
					}
				}
			case "passed":
				o.state = "pass"
				if a.Invocations > 1 || len(a.FailureMessages) > 0 {
					o = outcome{state: "retry", message: "Passed only after a retry."}
				}
			case "failed":
				o = failure(strings.Join(a.FailureMessages, "\n"), rel)
			}
			c.add(rel, append(a.AncestorTitles, a.Title), o)
		}
	}
	c.assign(&b, tests)
	b.files = problems
	return b
}

type nodeRunner struct{ flags []string }

func (nodeRunner) label() string { return "node --test" }

// nodeFlags keeps loader options from the project's own test script.
func nodeFlags(script string) []string {
	words, flags := strings.Fields(script), []string{}
	if !strings.Contains(script, "--test") {
		return nil
	}
	for i := 0; i < len(words); i++ {
		w := strings.Trim(words[i], `"'`)
		if w == "tsx" {
			flags = append(flags, "--import", "tsx")
		}
		name, _, joined := strings.Cut(w, "=")
		switch name {
		case "--import", "--require", "-r", "--loader", "--experimental-loader", "--conditions", "-C", "--env-file":
			flags = append(flags, w)
			if !joined && i+1 < len(words) {
				i++
				flags = append(flags, strings.Trim(words[i], `"'`))
			}
		default:
			if strings.HasPrefix(name, "--experimental-") && !strings.Contains(name, "coverage") {
				flags = append(flags, w)
			}
		}
	}
	return flags
}

func (r nodeRunner) command(g *group, tests []*Test) string {
	return strings.Join(append(append([]string{"node"}, r.flags...), "--test", shellFiles(relativeFiles(g, tests))), " ")
}

func (r nodeRunner) run(ctx context.Context, s snapshot, g *group, tests []*Test) batch {
	return timed(func() batch {
		report, done, err := reportFile("jsonl")
		if err != nil {
			return batch{problem: err.Error()}
		}
		defer done()
		reporter := filepath.Join(filepath.Dir(report), "reporter.mjs")
		if err := os.WriteFile(reporter, nodeReporter, 0o600); err != nil {
			return batch{problem: err.Error()}
		}
		args := append(append([]string{}, r.flags...), "--test", "--test-reporter="+fileURL(reporter), "--test-reporter-destination="+report)
		dir := filepath.Join(s.root, filepath.FromSlash(g.dir))
		p := execute(ctx, dir, environment(s.repo.root, s.root, "CI=true", "NO_COLOR=1"), "node", append(args, relativeFiles(g, tests)...)...)
		raw, _ := os.ReadFile(report)
		return parseNode(p, raw, s.root, tests)
	})
}

func fileURL(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return "file://" + strings.ReplaceAll(strings.ReplaceAll(p, "%", "%25"), " ", "%20")
}

func parseNode(p processResult, raw []byte, root string, tests []*Test) batch {
	b := batch{results: map[string]outcome{}, code: p.code, problem: p.trouble("node"), files: map[string]string{}}
	c, stacks, printed := collector{}, map[string][]string{}, map[string]string{}
	in := bufio.NewScanner(bytes.NewReader(raw))
	in.Buffer(nil, maxOutput)
	for in.Scan() {
		var e struct {
			Event, Name, File, Message, Stack string
			Nesting                           int
			Skip, Suite                       bool
		}
		if json.Unmarshal(in.Bytes(), &e) != nil {
			continue
		}
		rel := e.File
		if inner, ok := inside(root, e.File); ok {
			rel = filepath.ToSlash(inner)
		}
		if e.Event == "stderr" {
			if len(printed[rel]) < 1<<16 {
				printed[rel] += e.Message
			}
			continue
		}
		stack := stacks[rel]
		if e.Event == "start" {
			stacks[rel] = append(stack[:min(e.Nesting, len(stack))], e.Name)
			continue
		}
		if e.Suite {
			continue
		}
		o := outcome{state: "pass"}
		if e.Skip {
			o.state = "skip"
		} else if e.Event == "fail" {
			o = failure(e.Message+"\n"+e.Stack, rel)
			if e.Nesting == 0 && filepath.Base(e.Name) == path.Base(rel) {
				b.files[rel] = firstLines(e.Message, 3)
				if m := thrown.FindString(printed[rel]); m != "" {
					b.files[rel] = firstLines(m, 1)
				}
			}
		}
		c.add(rel, append(append([]string{}, stack[:min(e.Nesting, len(stack))]...), e.Name), o)
	}
	if len(c) == 0 && b.problem == "" {
		b.problem = firstLines(string(p.stderr)+string(p.stdout), 3)
	}
	c.assign(&b, tests)
	return b
}

// collector joins every generated case with the definition it came from.
type collector map[string][]generated

type generated struct {
	name   string
	titles []string
	outcome
}

func (c collector) add(file string, names []string, o outcome) {
	c[file] = append(c[file], generated{strings.Join(names, " > "), names, o})
}

// closest returns the definitions a title can come from. The exact title wins,
// then the pattern with the most fixed text.
func closest(names []string, title string) (owners []string, alsoPattern bool) {
	fixed := -1
	for _, name := range names {
		if name == title {
			continue
		}
		if !jsVar.MatchString(name) || !matcher(name).MatchString(title) {
			continue
		}
		n := len(jsVar.ReplaceAllString(name, ""))
		if n > fixed {
			owners, fixed = nil, n
		}
		if n == fixed {
			owners = append(owners, name)
		}
	}
	if slices.Contains(names, title) {
		return []string{title}, len(owners) > 0
	}
	return owners, false
}

func lastTitle(name string) string {
	if i := strings.LastIndex(name, " > "); i >= 0 {
		return name[i+3:]
	}
	return name
}

// assign gives every reported result to one definition in its file. Results
// that could belong to several and disagree are never used as proof.
func (c collector) assign(b *batch, tests []*Test) {
	count := map[string]map[string]int{}
	for _, t := range tests {
		if count[t.Path] == nil {
			count[t.Path] = map[string]int{}
			for _, name := range t.peers {
				count[t.Path][name]++
			}
		}
	}
	for _, t := range tests {
		if count[t.Path][t.Name] == 0 {
			count[t.Path][t.Name] = 1
		}
	}
	for file, defined := range count {
		names := []string{}
		for name := range defined {
			names = append(names, name)
		}
		got, unsure := map[string][]outcome{}, map[string]bool{}
		give := func(owners []string, o outcome, doubt bool) {
			for _, name := range owners {
				got[name] = append(got[name], o)
				unsure[name] = unsure[name] || doubt || len(owners) > 1 || defined[name] > 1
			}
		}
		loose := []generated{}
		for _, r := range c[file] {
			if owners, pattern := closest(names, r.name); len(owners) > 0 {
				give(owners, r.outcome, pattern)
			} else {
				loose = append(loose, r)
			}
		}
		// A describe title built at run time cannot be read from source. The
		// test's own title still identifies it.
		open := map[string][]string{}
		for _, name := range names {
			if len(got[name]) == 0 {
				open[lastTitle(name)] = append(open[lastTitle(name)], name)
			}
		}
		titles := []string{}
		for title := range open {
			titles = append(titles, title)
		}
		for _, r := range loose {
			owners := []string{}
			found, pattern := closest(titles, r.titles[len(r.titles)-1])
			for _, title := range found {
				owners = append(owners, open[title]...)
			}
			give(owners, r.outcome, pattern)
		}
		for _, t := range tests {
			if t.Path != file {
				continue
			}
			list := got[t.Name]
			mixed := slices.ContainsFunc(list, func(o outcome) bool { return o.state != list[0].state })
			for _, o := range list {
				if mixed && unsure[t.Name] {
					o = outcome{state: "unclear", message: "Another test in this file can have the same title."}
				}
				b.merge(t.ID, o)
			}
		}
	}
}

// These mean the old code has no such export yet. They say nothing about
// whether the test's own expectation would have failed. An assertion can quote
// them, as expect(fn).toThrow does.
var absent = regexp.MustCompile(`is not a function|is not defined|is not a constructor|does not provide an export|Cannot find (module|package)|Failed to (resolve import|load url)|ERR_MODULE_NOT_FOUND` +
	`|does not exist in the provided object|did not finish before its parent|Element type is invalid.*undefined`)

// Vitest cuts long errors in assertions: but got '(0 , module.name) is …'.
var shortened = regexp.MustCompile(`but got '\(0 ?, ?[^']*\) is`)

// Reading a missing export and hitting a bug in the old code look the same. The
// first stack line tells whether the test itself or the code failed.
var undefinedValue = regexp.MustCompile(`Cannot (read|set) propert(y|ies) .*of undefined|Cannot destructure .*undefined`)

var stackLine = regexp.MustCompile(`(?m)^\s*(at |❯ ).*$`)

var thrown = regexp.MustCompile(`(?m)^(?:Uncaught )?(?:\w*Error\b|node: ).*$`)

// Transformed imports appear as (0, module.name) in errors.
var importedCall = regexp.MustCompile(`\(0 ?, ?[\w$]+\.([\w$]+)\)`)

func failure(message, file string) outcome {
	raw := term.StripANSI(message)
	text, frame := importedCall.ReplaceAllString(raw, "$1"), ""
	if at := stackLine.FindStringIndex(text); at != nil {
		text, frame = text[:at[0]], text[at[0]:at[1]]
	}
	o := outcome{state: "fail", message: firstLines(text, 3)}
	if absent.MatchString(text) || shortened.MatchString(raw) || undefinedValue.MatchString(text) && (frame == "" || strings.Contains(filepath.ToSlash(frame), file)) {
		o.state = "absent"
	}
	return o
}
