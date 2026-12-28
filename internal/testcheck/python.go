package testcheck

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

//go:embed ci_kit_report.py
var pytestReporter []byte

var (
	pyDefinition = regexp.MustCompile(`^(\s*)(?:async\s+)?(def|class)\s+(\w+)`)
	pyFixture    = regexp.MustCompile(`^@(?:\w+\.)*fixture\b`)
	pyTable      = regexp.MustCompile(`^(\w+)\s*(?::[^=]+)?=\s*[\[(]`)
	pyCloser     = regexp.MustCompile(`^\s*[)\]}]`)
)

// scanPython follows indentation. Lines inside a triple-quoted string never
// start or end a definition.
func scanPython(src string) []found {
	type open struct {
		name                string
		indent, start, line int
		test                bool
	}
	lines := strings.Split(src, "\n")
	stack, list := []open{}, []found{}
	last, decorator, quote, fixture := 0, 0, "", false
	closeTo := func(indent int) {
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			o := stack[len(stack)-1]
			if o.test {
				names, data := []string{}, []span{}
				for _, s := range stack {
					names = append(names, s.name)
					if !s.test && s.start < s.line {
						// Cases can be given to a whole class.
						data = append(data, span{start: s.start, end: s.line - 1})
					}
				}
				list = append(list, found{name: strings.Join(names, "::"), start: o.start, end: last, data: data})
			}
			stack = stack[:len(stack)-1]
		}
	}
	for i, line := range lines {
		text := strings.TrimSpace(line)
		inString := quote != ""
		quote = tripleQuote(line, quote)
		if inString || text == "" || strings.HasPrefix(text, "#") {
			if inString {
				last = i + 1
			}
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if !pyCloser.MatchString(line) {
			closeTo(indent)
		}
		last = i + 1
		if strings.HasPrefix(text, "@") && decorator == 0 {
			decorator = i + 1
		}
		fixture = fixture || pyFixture.MatchString(text)
		m := pyDefinition.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		start := i + 1
		if decorator > 0 {
			start, decorator = decorator, 0
		}
		nested := slices.ContainsFunc(stack, func(o open) bool { return o.test })
		stack = append(stack, open{name: m[3], indent: indent, start: start, line: i + 1, test: m[2] == "def" && strings.HasPrefix(m[3], "test") && !nested && !fixture})
		fixture = false
	}
	closeTo(0)
	slices.SortFunc(list, func(a, b found) int { return a.start - b.start })
	// Cases for parametrize often sit in a module list above the test.
	for i, line := range lines {
		m := pyTable.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		end := i + 1
		for j := i + 1; j < len(lines) && (strings.TrimSpace(lines[j]) == "" || strings.HasPrefix(lines[j], " ") || strings.HasPrefix(lines[j], "\t") || pyCloser.MatchString(lines[j])); j++ {
			if strings.TrimSpace(lines[j]) != "" {
				end = j + 1
			}
		}
		name := regexp.MustCompile(`\b` + m[1] + `\b`)
		for k := range list {
			if f := &list[k]; f.start > end && name.MatchString(strings.Join(lines[f.start-1:f.end], "\n")) {
				f.data = append(f.data, span{start: i + 1, end: end})
			}
		}
	}
	return finish(src, list, true)
}

func tripleQuote(line, open string) string {
	for i := 0; i < len(line); i++ {
		if open != "" {
			if line[i] == '\\' {
				i++
			} else if strings.HasPrefix(line[i:], open) {
				open, i = "", i+2
			}
			continue
		}
		switch line[i] {
		case '#':
			return ""
		case '"', '\'':
			if q := strings.Repeat(line[i:i+1], 3); strings.HasPrefix(line[i:], q) {
				open, i = q, i+2
				continue
			}
			for q := line[i]; i+1 < len(line) && line[i+1] != q; i++ {
				if line[i+1] == '\\' {
					i++
				}
			}
			i++
		}
	}
	return open
}

func pythonRunner(checkout string, read func(string) (string, bool), file string) (pytestRunner, string) {
	dir := "."
	for d := path.Dir(file); ; d = path.Dir(d) {
		if slices.ContainsFunc([]string{"pytest.ini", "pyproject.toml", "setup.cfg", "setup.py", "tox.ini"}, func(n string) bool { _, ok := read(path.Join(d, n)); return ok }) {
			dir = d
			break
		}
		if d == "." || d == "/" {
			break
		}
	}
	bin := "bin/python"
	if runtime.GOOS == "windows" {
		bin = "Scripts/python.exe"
	}
	roots := []string{os.Getenv("VIRTUAL_ENV")}
	for _, base := range []string{dir, "."} {
		for _, name := range []string{".venv", "venv"} {
			roots = append(roots, filepath.Join(checkout, filepath.FromSlash(base), name))
		}
	}
	for _, root := range roots {
		if p := filepath.Join(root, filepath.FromSlash(bin)); root != "" {
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return pytestRunner{program: p}, dir
			}
		}
	}
	if _, err := exec.LookPath("python3"); err == nil {
		return pytestRunner{program: "python3"}, dir
	}
	return pytestRunner{program: "python"}, dir
}

type pytestRunner struct{ program string }

func (pytestRunner) label() string { return "pytest" }

func (pytestRunner) command(g *group, tests []*Test) string {
	nodes := []string{}
	for _, t := range tests {
		nodes = append(nodes, g.relative(t.Path)+"::"+t.Name)
	}
	return "python -m pytest " + shellFiles(nodes)
}

// editable lists folders in the checkout that this Python searches for modules,
// as an editable install sets up. Child processes need them redirected too.
func (r pytestRunner) editable(ctx context.Context, s snapshot, dir string, env []string) []string {
	p := execute(ctx, dir, env, r.program, "-c", "import json, sys; print(json.dumps([sys.prefix] + sys.path))")
	var paths []string
	if json.Unmarshal(p.stdout, &paths) != nil || len(paths) == 0 {
		return nil
	}
	found := []string{}
	for _, name := range paths[1:] {
		if real, err := filepath.EvalSymlinks(name); err == nil {
			name = real
		}
		_, installed := inside(paths[0], name)
		if rel, ok := inside(s.repo.root, name); ok && !installed && !strings.Contains(name, "site-packages") {
			found = append(found, filepath.Join(s.root, rel))
		}
	}
	return found
}

func (r pytestRunner) run(ctx context.Context, s snapshot, g *group, tests []*Test) batch {
	return timed(func() batch {
		report, done, err := reportFile("jsonl")
		if err != nil {
			return batch{problem: err.Error()}
		}
		defer done()
		plugin := filepath.Dir(report)
		if err := os.WriteFile(filepath.Join(plugin, "ci_kit_report.py"), pytestReporter, 0o600); err != nil {
			return batch{problem: err.Error()}
		}
		wanted := [][2]string{}
		for _, t := range tests {
			wanted = append(wanted, [2]string{filepath.Join(s.root, filepath.FromSlash(t.Path)), t.Name})
		}
		changed := []string{}
		for _, name := range s.repo.changed {
			if isPython(name) {
				changed = append(changed, name)
			}
		}
		config := map[string]any{"tests": wanted, "changed": changed}
		if s.fresh != nil {
			files := []string{}
			for _, name := range s.fresh.tests {
				files = append(files, filepath.Join(s.root, filepath.FromSlash(name)))
			}
			config["old"] = map[string]any{"root": s.root, "names": s.fresh.names, "members": s.fresh.members, "added": s.fresh.added, "tests": files}
		}
		list, _ := json.Marshal(config)
		if err := os.WriteFile(filepath.Join(plugin, "wanted.json"), list, 0o600); err != nil {
			return batch{problem: err.Error()}
		}
		dir := filepath.Join(s.root, filepath.FromSlash(g.dir))
		env := append(environment(s), "PYTHONDONTWRITEBYTECODE=1")
		// Editable installs name the checkout. Paths listed here are searched first.
		search := []string{plugin, dir}
		if info, err := os.Stat(filepath.Join(dir, "src")); err == nil && info.IsDir() {
			// When src is itself a package, its types.py would hide Python's own.
			if _, err := os.Stat(filepath.Join(dir, "src/__init__.py")); err != nil {
				search = append(search, filepath.Join(dir, "src"))
			}
		}
		search = append(search, r.editable(ctx, s, dir, env)...)
		for i := len(env) - 1; i >= 0; i-- {
			if value, ok := strings.CutPrefix(env[i], "PYTHONPATH="); ok {
				search = append(search, value)
				env = slices.Delete(env, i, i+1)
			}
		}
		env = append(env, "PYTHONPATH="+strings.Join(search, string(os.PathListSeparator)),
			"CI_KIT_REPORT="+report, "CI_KIT_WANTED="+filepath.Join(plugin, "wanted.json"), "CI_KIT_CHECKOUT="+s.repo.root)
		args := append([]string{"-m", "pytest", "-q", "-p", "ci_kit_report", "-o", "cache_dir=" + filepath.Join(plugin, "cache"), "--continue-on-collection-errors", "--maxfail=0", "--"}, relativeFiles(g, tests)...)
		p := s.run(ctx, dir, env, r.program, args...)
		raw, _ := os.ReadFile(report)
		b := parsePytest(p, raw, s.root, tests)
		if strings.Contains(b.problem, "No module named pytest") {
			b.problem = "pytest is not installed for " + r.program + ". Activate the project's environment first, or set test_check.setup."
		}
		return b
	})
}

var pyAbsent = regexp.MustCompile(`^(ImportError|ModuleNotFoundError|NameError)\b|^AttributeError: (<|module|type object|Mock object|'[^']*' object has no attribute)|unexpected keyword argument|does not have the attribute|^AttributeError: 'module' object at|takes (from \d+ to )?\d+ positional arguments? but|takes no (keyword )?arguments|missing \d+ required|^fixture '` +
	`|^TypeError: .*(can't be used in 'await' expression|object can't be awaited)|^TypeError: '(int|float|str|bool|list|tuple|dict|set)' object is not callable` +
	// A stand-in for a new exception class.
	`|^TypeError: (catching classes that do not inherit from|exceptions must derive from) BaseException`)

// Python's own types gain no attributes, so the old code returned the wrong type.
var pyBuiltin = regexp.MustCompile(`^AttributeError: '(NoneType|str|bytes|int|float|bool|list|tuple|dict|set)' object`)

// The stand-in for a new name, see ci_kit_report.py.
var pyNew = regexp.MustCompile(`NotInOldCode(?:Error)?(?:: ([\w.]+))?`)

func notYet(name string) string {
	if name == "" {
		return "The old code is missing something this test uses."
	}
	return "The old code has no " + name + " yet."
}

func parsePytest(p processResult, raw []byte, root string, tests []*Test) batch {
	b := batch{results: map[string]outcome{}, code: p.code, problem: p.trouble("python"), files: map[string]string{}}
	ids := map[string]string{}
	for _, t := range tests {
		ids[t.Path+"::"+t.Name] = t.ID
	}
	skipped := map[string]bool{}
	in := bufio.NewScanner(bytes.NewReader(raw))
	in.Buffer(nil, maxOutput)
	for in.Scan() {
		var e struct {
			Path, Name, When, Outcome, Message, Where, Touched string
			Leaks                                              []string
		}
		if json.Unmarshal(in.Bytes(), &e) != nil {
			continue
		}
		if len(e.Leaks) > 0 {
			b.leak = e.Leaks[0]
			continue
		}
		file := e.Path
		if rel, ok := inside(root, e.Path); ok {
			file = filepath.ToSlash(rel)
		}
		if e.When == "collect" {
			if e.Outcome == "skipped" {
				skipped[file] = true
			} else {
				b.files[file] = firstLines(e.Message, 3)
				if m := pyNew.FindStringSubmatch(e.Message); m != nil {
					b.files[file] = notYet(m[1])
				}
			}
			continue
		}
		id := ids[file+"::"+e.Name]
		if id != "" && e.When == "uncollected" {
			b.merge(id, outcome{state: "skip", reason: "pytest does not collect this as a test."})
			continue
		}
		if id == "" {
			continue
		}
		standIn := pyNew.FindStringSubmatch(e.Message)
		if standIn != nil && e.Touched == "" {
			e.Touched = standIn[1]
		}
		switch {
		case e.Touched != "" || standIn != nil:
			// Even when the test swallowed the error and passed.
			b.merge(id, outcome{state: "absent", reason: notYet(e.Touched)})
		case e.Outcome == "rerun":
			b.merge(id, outcome{state: "retry", message: "Passed only after a rerun."})
		case e.Outcome == "failed":
			o := outcome{state: "fail", message: firstLines(e.Message, 3)}
			// The same error raised inside the old product code is a bug it had.
			rel, ok := inside(root, e.Where)
			product := ok && !support(filepath.ToSlash(rel), nil) && !strings.Contains(rel, "site-packages") && !strings.HasPrefix(e.Message, "ImportError") && !strings.HasPrefix(e.Message, "ModuleNotFoundError") ||
				strings.Contains(e.Message, "None in sys.modules") // a test for a missing optional package
			// An assertion can quote the crash that the change fixed.
			quoted := strings.HasPrefix(e.Message, "AssertionError") && strings.Contains(e.Message, "required positional argument") && !strings.Contains(e.Message, "unexpected keyword")
			if pyAbsent.MatchString(e.Message) && !quoted && !product && !pyBuiltin.MatchString(e.Message) {
				o.state = "absent"
			}
			b.merge(id, o)
		case e.Outcome == "skipped":
			b.merge(id, outcome{state: "skip"})
		case e.When == "call":
			b.merge(id, outcome{state: "pass"})
		}
	}
	for _, t := range tests {
		if _, ok := b.results[t.ID]; !ok && skipped[t.Path] {
			b.results[t.ID] = outcome{state: "skip"}
		}
	}
	// 5 means that pytest ran and found none of these tests.
	if len(b.results)+len(b.files) == 0 && b.problem == "" && p.code != 0 && p.code != 5 {
		b.problem = firstLines(string(p.stderr)+string(p.stdout), 3)
	}
	return b
}
