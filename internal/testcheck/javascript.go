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
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/term"
)

//go:embed node-reporter.mjs
var nodeReporter []byte

var (
	jsCall    = regexp.MustCompile(`^([A-Za-z_$][\w$]*)((?:\s*\.\s*[a-zA-Z]+)*)\s*`)
	jsMembers = regexp.MustCompile(`^(?:\s*\.\s*[a-zA-Z]+)*\s*`)
	jsHook    = regexp.MustCompile(`\.\s*(before|after|extend|step|use|configure|describe|mock|info|override|scoped)`)
	jsTakes   = regexp.MustCompile(`\.\s*(each|for|\w+If)\s*$`)
	jsNext    = regexp.MustCompile(`(?m)^[ \t]*(?:describe|suite|context|test|it)\b[.(<\x60]`)
	jsRename  = regexp.MustCompile(`\b(test|it|describe|suite)\s+as\s+([\w$]+)|\b(?:const|let|var)\s+([\w$]+)\s*=\s*([^\n;]*)`)
	jsKeyword = regexp.MustCompile(`(?:^|[^\w$.])(?:return|typeof|case|in|of|delete|void|throw|new|else|do|await|yield)$`)
	jsEscape  = regexp.MustCompile(`^(?:u\{([0-9a-fA-F]+)\}|u([0-9a-fA-F]{4})|x([0-9a-fA-F]{2}))`)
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
	for _, m := range jsOwn.FindAllStringSubmatch(code, -1) {
		delete(kinds, m[1])
	}
	return kinds
}

// literal reads a plain string or template at i and returns the offset after it.
func literal(src string, i int) (string, int) {
	var b strings.Builder
	quote, j := src[i], i+1
	for ; j < len(src) && src[j] != quote; j++ {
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
			case 'u', 'x':
				if m := jsEscape.FindStringSubmatch(src[j:min(len(src), j+10)]); m != nil {
					if n, err := strconv.ParseInt(m[1]+m[2]+m[3], 16, 32); err == nil {
						b.WriteRune(rune(n))
						j += len(m[0]) - 1
						continue
					}
				}
			}
		}
		b.WriteByte(src[j])
	}
	return b.String(), j + 1
}

func skipSpace(s string, i int) int {
	for i < len(s) && strings.IndexByte(" \t\r\n", s[i]) >= 0 {
		i++
	}
	return i
}

// title reads the first argument of the call opened at open. Parts computed at
// run time become placeholders, as in "reads ${kind} files".
func title(src, code string, open int) string {
	var b strings.Builder
	computed := false
	i := skipSpace(src, open+1)
	for i < len(src) {
		start, text, plain := i, "", false
		if strings.IndexByte("'\"`", src[i]) >= 0 {
			text, i = literal(src, i)
			i = skipSpace(src, i)
			plain = i >= len(src) || strings.IndexByte("+,)", src[i]) >= 0
		}
		if !plain {
			for ; i < len(code) && strings.IndexByte("+,)", code[i]) < 0; i++ {
				if strings.IndexByte("([{", code[i]) >= 0 {
					if i = closing(code, i); i < 0 {
						return ""
					}
				}
			}
			if i >= len(code) {
				return ""
			}
			expression := strings.Join(strings.Fields(strings.NewReplacer("{", "", "}", "").Replace(src[start:i])), " ")
			if expression == "" {
				return ""
			}
			text, computed = "${"+expression[:min(len(expression), 60)]+"}", true
		}
		b.WriteString(text)
		if i >= len(src) || src[i] != '+' {
			break
		}
		i = skipSpace(src, i+1)
	}
	if computed {
		// Any function can be called test. A title and a callback make it one.
		end := closing(code, open)
		if end < i || code[i] != ',' || !jsCallback.MatchString(code[i:end]) {
			return ""
		}
	}
	return b.String()
}

var (
	jsCallback = regexp.MustCompile(`=>|\bfunction\b|^,\s*[A-Za-z_$][\w$.]*\s*,?\s*$`)
	jsOwn      = regexp.MustCompile(`\bfunction\s+(test|it|describe|suite|context)\s*\(`)
	jsTable    = regexp.MustCompile(`\b(?:const|let|var)\s+([\w$]+)\s*(?::[^=\n]+)?=\s*\[`)
	jsFunction = regexp.MustCompile(`\bfunction\s*\*?\s*$`)
)

// enclosing returns the offset of the bracket that i sits in, or -1.
func enclosing(code string, i int, open, shut byte) int {
	for depth := 0; i > 0; {
		i--
		if code[i] == shut {
			depth++
		} else if code[i] == open {
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

// chain returns where a call chain or loop that starts at i ends, including the
// callback or body that follows it.
func chain(code string, i int) int {
	for {
		j := skipSpace(code, i)
		if j < len(code) && code[j] == '.' {
			for j++; j < len(code) && jsWord.MatchString(code[j:j+1]); j++ {
			}
			j = skipSpace(code, j)
		}
		if j >= len(code) || code[j] != '(' && code[j] != '{' {
			return i
		}
		end := closing(code, j)
		if end < 0 {
			return i
		}
		i = end + 1
		if code[j] == '{' {
			return i
		}
	}
}

// javascriptTables links an array of cases to the tests that loop over it or
// name it. offsets holds the start and end of each test.
func javascriptTables(code string, list []found, offsets [][2]int) {
	within := func(i int) bool {
		return slices.ContainsFunc(offsets, func(o [2]int) bool { return o[0] <= i && i <= o[1] })
	}
	for _, m := range jsTable.FindAllStringSubmatchIndex(code, -1) {
		end := closing(code, m[1]-1)
		if end < 0 || within(m[0]) {
			continue
		}
		lines := span{start: 1 + strings.Count(code[:m[0]], "\n"), end: 1 + strings.Count(code[:end], "\n")}
		stop := len(code)
		if block := enclosing(code, m[0], '{', '}'); block >= 0 {
			if e := closing(code, block); e >= 0 {
				stop = e
			}
		}
		if stop < end {
			continue
		}
		name := regexp.MustCompile(`(?:^|[^\w$.])(` + regexp.QuoteMeta(code[m[2]:m[3]]) + `)(?:$|[^\w$])`)
		for _, use := range name.FindAllStringSubmatchIndex(code[end:stop], -1) {
			from, to := end+use[2], chain(code, end+use[3])
			// for (const x of cases) {...} and describe.each(cases)('...', fn)
			if group := enclosing(code, from, '(', ')'); group > end {
				to = max(to, chain(code, group))
			}
			for i, o := range offsets {
				if o[0] <= from && from <= o[1] || from <= o[0] && o[1] <= to {
					list[i].data = append(list[i].data, lines)
				}
			}
		}
	}
}

func scanJavaScript(src string) []found {
	code := blank(src)
	type block struct {
		names []string
		end   int
		data  []span // the cases of a describe.each around it
	}
	kinds := testFunctions(code)
	stack, list, offsets := []block{}, []found{}, [][2]int{}
	for i := 0; i < len(code); i++ {
		if i > 0 && jsWord.MatchString(code[i-1:i]) {
			continue
		}
		m := jsCall.FindStringSubmatch(code[i:min(len(code), i+400)])
		if m == nil {
			continue
		}
		kind, members := kinds[m[1]], m[2]
		if kind == "" || jsFunction.MatchString(code[max(0, i-20):i]) {
			i += len(m[1]) - 1
			continue
		}
		if jsHook.MatchString(members) {
			continue
		}
		// test.each(table)(title, fn), test.each`table`(title, fn) and
		// test.skipIf(x).each(table)(title, fn) take other arguments first.
		open := generic(code, i+len(m[0]))
		for open < len(code) && jsTakes.MatchString(members) {
			end := -1
			if code[open] == '(' {
				end = closing(code, open)
			} else if j := strings.IndexByte(code[open+1:], '`'); code[open] == '`' && j >= 0 {
				end = open + 1 + j
			}
			if end < 0 {
				open = len(code)
				break
			}
			members = jsMembers.FindString(code[end+1:])
			open = generic(code, end+1+len(members))
		}
		if open >= len(code) || code[open] != '(' {
			continue
		}
		name := title(src, code, open)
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
		names, data := []string{}, []span{}
		if len(stack) > 0 {
			names = append(names, stack[len(stack)-1].names...)
			data = append(data, stack[len(stack)-1].data...)
		}
		names = append(names, name)
		if kind != "test" {
			if !closed {
				end = len(code) - 1
			}
			if jsTakes.MatchString(m[2]) {
				data = append(data, span{start: 1 + strings.Count(src[:i], "\n"), end: 1 + strings.Count(src[:open], "\n")})
			}
			stack = append(stack, block{names, end, data})
			i = open
			continue
		}
		list = append(list, found{name: strings.Join(names, " > "), data: data,
			start: 1 + strings.Count(src[:i], "\n"), end: 1 + strings.Count(src[:end], "\n")})
		offsets = append(offsets, [2]int{i, end})
		// node:test allows subtests. The outer test already reports for them.
		i = end
	}
	javascriptTables(code, list, offsets)
	return finish(src, list, false)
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
					return newModuleRunner("vitest", pkg.Scripts), dir, ""
				}
			case imports["@jest/globals"], pkg.has("jest"):
				if pkg.has("jest") {
					return newModuleRunner("jest", pkg.Scripts), dir, ""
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
type moduleRunner struct {
	name            string
	env, node, args []string // taken from the project's test script
}

// Options that decide whether a test can run at all. Filters, reporters and
// coverage stay out.
var (
	settings = map[string][]string{
		"jest":   {"--config", "--rootDir", "--env", "--testEnvironment", "--testTimeout"},
		"vitest": {"--config", "--root", "--environment", "--pool", "--testTimeout"},
	}
	switches = map[string][]string{"jest": {"--runInBand"}, "vitest": {"--globals", "--no-file-parallelism", "--no-isolate"}}
)

var assignment = regexp.MustCompile(`^[A-Za-z_]\w*=[^$]*$`)

// newModuleRunner keeps the variables, Node flags and config file from the
// project's own test script, or from a script that one calls.
func newModuleRunner(name string, scripts map[string]string) moduleRunner {
	r := moduleRunner{name: name}
	queue := []string{"test"}
	for n := 0; n < len(queue) && n < 10; n++ {
		for _, part := range regexp.MustCompile(`&&|\|\||;`).Split(scripts[queue[n]], -1) {
			words := strings.Fields(part)
			for i := range words {
				words[i] = strings.Trim(words[i], `"'`)
			}
			at := slices.IndexFunc(words, func(w string) bool {
				base := path.Base(w)
				return base == name || strings.HasPrefix(base, name+".") && jsFile.MatchString(base) && !strings.Contains(base, "config")
			})
			if at < 0 {
				for _, w := range words {
					if _, ok := scripts[w]; ok && !slices.Contains(queue, w) {
						queue = append(queue, w)
					}
				}
				continue
			}
			afterNode := false
			for _, w := range words[:at] {
				switch {
				case w == "node":
					afterNode = true
				case afterNode && strings.HasPrefix(w, "--") && !strings.Contains(w, "$"):
					r.node = append(r.node, w)
				case !afterNode && assignment.MatchString(w):
					r.env = append(r.env, w)
				}
			}
			for i := at + 1; i < len(words); i++ {
				flag, value, joined := strings.Cut(words[i], "=")
				if long := map[string]string{"-c": "--config", "-r": "--root", "-i": "--runInBand"}[flag]; long != "" {
					flag = long
				}
				if slices.Contains(switches[name], flag) {
					r.args = append(r.args, words[i])
				}
				if !slices.Contains(settings[name], flag) {
					continue
				}
				if !joined && i+1 < len(words) {
					i++
					value = words[i]
				}
				if value != "" && !strings.Contains(value, "$") {
					r.args = append(r.args, flag, value)
				}
			}
			return r
		}
	}
	return r
}

func (r moduleRunner) label() string { return r.name }

func (r moduleRunner) command(g *group, tests []*Test) string {
	files := shellFiles(relativeFiles(g, tests))
	words := append(slices.Clone(r.env), "npx", r.name)
	if len(r.node) > 0 {
		words = append(slices.Clone(r.env), append(append([]string{"node"}, r.node...), "node_modules/.bin/"+r.name)...)
	}
	if r.name == "vitest" {
		words = append(words, "run")
	}
	words = append(words, r.args...)
	if r.name == "jest" {
		return strings.Join(words, " ") + " --ci --runTestsByPath " + files
	}
	return strings.Join(words, " ") + " --retry=0 " + files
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
		args := append(slices.Clone(r.node), entry)
		if r.name == "jest" {
			args = append(append(args, r.args...), "--ci", "--json", "--outputFile="+report, "--coverage=false", "--bail=0", "--forceExit", "--runTestsByPath")
		} else {
			args = append(append(append(args, "run"), r.args...), "--reporter=json", "--outputFile="+report, "--coverage.enabled=false", "--retry=0", "--bail=0")
		}
		dir := filepath.Join(s.root, filepath.FromSlash(g.dir))
		env := environment(s, append([]string{"CI=true", "NO_COLOR=1"}, r.env...)...)
		p := s.run(ctx, dir, env, "node", append(args, relativeFiles(g, tests)...)...)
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
						o = failure(file.Message, root, rel)
					}
				}
			case "passed":
				o.state = "pass"
				if a.Invocations > 1 || len(a.FailureMessages) > 0 {
					o = outcome{state: "retry", message: "Passed only after a retry."}
				}
			case "failed":
				o = failure(strings.Join(a.FailureMessages, "\n"), root, rel)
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
			if strings.HasPrefix(name, "--test-force-exit") || strings.HasPrefix(name, "--test-isolation=") || strings.HasPrefix(name, "--experimental-") && !strings.Contains(name, "coverage") {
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
		p := s.run(ctx, dir, environment(s, "CI=true", "NO_COLOR=1"), "node", append(args, relativeFiles(g, tests)...)...)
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
			o = failure(e.Message+"\n"+e.Stack, root, rel)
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
		if !jsVar.MatchString(name) || !matches(name, title) {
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

// matches compares title by title. A placeholder never reaches into the next
// describe, or a bare "%s" would claim every test in the file.
func matches(name, title string) bool {
	want, got := strings.Split(name, " > "), strings.Split(title, " > ")
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if want[i] != got[i] && !matcher(want[i]).MatchString(got[i]) {
			return false
		}
	}
	return true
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
			if jsVar.ReplaceAllString(title, "") != "" {
				titles = append(titles, title)
			}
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
var absent = regexp.MustCompile(`does not provide an export|No "[^"]+" export is defined on the|Cannot find (module|package)|Failed to (resolve import|load url)|ERR_MODULE_NOT_FOUND` +
	`|does not exist in the provided object|did not finish before its parent|Element type is invalid.*undefined`)

// Vitest cuts long errors in assertions: but got '(0 , module.name) is …'.
var shortened = regexp.MustCompile(`but got '\(0 ?, ?[^']*\) is`)

// Reading a missing export and hitting a bug in the old code look the same. The
// first stack line tells whether the test itself or the code failed.
var missingValue = regexp.MustCompile(`is not a function|is not defined|is not a constructor|is not iterable|Cannot convert undefined|Cannot (read|set) propert(y|ies) .*of undefined|Cannot destructure .*undefined`)

var missingCall = regexp.MustCompile(`((?:\(intermediate value\)\.)?[\w$.]+)(?:\(\.\.\.\))? is not (?:a function|defined|a constructor)|TypeError: ((?:\(intermediate value\)\.)?[\w$.]+)…' was thrown`)

var assertion = regexp.MustCompile(`^\s*(AssertionError|JestAssertionError|Error: (expect|promise)|expect\()`)

var stackLine = regexp.MustCompile(`(?m)^\s*(at |❯ ).*$`)

var thrown = regexp.MustCompile(`(?m)^(?:Uncaught )?(?:\w*Error\b|node: ).*$`)

// Transformed imports appear as (0, module.name) in errors.
var importedCall = regexp.MustCompile(`\(0 ?, ?[\w$]+\.([\w$]+)\)`)

func failure(message, root, file string) outcome {
	raw := term.StripANSI(message)
	text, frame := importedCall.ReplaceAllString(raw, "$1"), ""
	if at := stackLine.FindStringIndex(text); at != nil {
		frame = text[at[0]:at[1]]
		// A crash inside a library belongs to the project code that called it.
		for _, line := range stackLine.FindAllString(text, 10) {
			line = filepath.ToSlash(line)
			if strings.Contains(line, file) || root != "" && strings.Contains(line, filepath.ToSlash(root)+"/") && !strings.Contains(line, "/node_modules/") {
				frame = line
				break
			}
		}
		text = text[:at[0]]
	}
	o := outcome{state: "fail", message: firstLines(text, 3)}
	if m := jsNew.FindStringSubmatch(raw); m != nil {
		return outcome{state: "absent", reason: notYet(m[1])}
	}
	// The same error thrown inside the old product code is a bug it had.
	inTest := frame == "" || strings.Contains(filepath.ToSlash(frame), file)
	if m := framePath.FindString(filepath.ToSlash(frame)); m != "" && !inTest {
		_, rest, ok := strings.Cut(m, strings.TrimSuffix(filepath.ToSlash(root), "/")+"/")
		inTest = !ok || strings.Contains("/"+rest, "/node_modules/") || support(rest, nil)
	}
	// An assertion such as not.toThrow() can quote the crash that was fixed.
	missing := missingValue
	o.undefined = strings.Contains(text, "undefined")
	if assertion.MatchString(text) {
		// It can also quote a method the change added. The caller finds out.
		missing = regexp.MustCompile(`$^`)
		if m := missingCall.FindStringSubmatch(text); m != nil {
			o.quoted, o.cut = m[1]+m[2], m[2] != ""
		}
	}
	if absent.MatchString(text) || shortened.MatchString(raw) || inTest && missing.MatchString(text) {
		o.state = "absent"
	}
	return o
}

var framePath = regexp.MustCompile(`[^\s()]+\.[cm]?[jt]sx?`)
