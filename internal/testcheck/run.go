// Package testcheck runs the tests a change adds or edits against the code
// from before the change. A test that already passed there does not show that
// the change works. It then repeats the same tests on the new code.
//
// Both revisions live in temporary directories. Nothing is remembered between
// runs and the checkout, its index and its refs are never written.
package testcheck

import (
	"context"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/globx"
)

type Options struct {
	Cwd, Config, Base, Head, Setup, Command string
	Tests, Support, Only                    []string
	Repeat                                  int
	Timeout                                 time.Duration
	Strict, DryRun                          bool
	Progress                                func(string)
}

// Verdicts for one test, from most to least urgent.
const (
	FailsAfter    = "fails_after"    // fails on the new code every time
	Flaky         = "flaky"          // passes and fails on the same new code
	PassesBefore  = "passes_before"  // already passed on the old code
	NotRun        = "not_run"        // no result on the new code
	NotComparable = "not_comparable" // the old code cannot run it
	Accepted      = "accepted"       // passed before, with a reason in the test
	Skipped       = "skipped"        // the test skips itself
	FailsBefore   = "fails_before"   // failed before, passes now
)

type Report struct {
	Command string      `json:"command"`
	OK      bool        `json:"ok"`
	Status  string      `json:"status"`
	Config  string      `json:"config,omitempty"`
	Base    string      `json:"base"`
	Head    string      `json:"head"`
	Strict  bool        `json:"strict"`
	Repeat  int         `json:"repeat"`
	Summary Summary     `json:"summary"`
	Tests   []*Test     `json:"tests"`
	Skipped []File      `json:"skipped_files"`
	Support []string    `json:"support_files"`
	Runs    []Execution `json:"runs"`
	Notes   []string    `json:"notes"`
}

type Summary struct {
	Tests         int `json:"tests"`
	FailsBefore   int `json:"fails_before"`
	PassesBefore  int `json:"passes_before"`
	Accepted      int `json:"accepted"`
	Flaky         int `json:"flaky"`
	FailsAfter    int `json:"fails_after"`
	NotComparable int `json:"not_comparable"`
	Skipped       int `json:"skipped"`
	NotRun        int `json:"not_run"`
}

type Test struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Name    string `json:"name"`
	Line    int    `json:"line"`
	Change  string `json:"change"`
	Runner  string `json:"runner"`
	Verdict string `json:"verdict,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Allowed string `json:"allowed,omitempty"`
	Before  *Side  `json:"before,omitempty"`
	After   *Side  `json:"after,omitempty"`
	Replay  string `json:"replay"`

	peers []string // every test name in the same file
}

type Side struct {
	Result  string `json:"result"`
	Runs    int    `json:"runs"`
	Passed  int    `json:"passed"`
	Failed  int    `json:"failed"`
	Message string `json:"message,omitempty"`
}

type File struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Execution records one process group so a result can be traced to its command.
type Execution struct {
	Side     string  `json:"side"`
	Runner   string  `json:"runner"`
	Dir      string  `json:"dir"`
	Command  string  `json:"command"`
	Tests    int     `json:"tests"`
	Seconds  float64 `json:"seconds"`
	ExitCode int     `json:"exit_code"`
	Problem  string  `json:"problem,omitempty"`
}

type outcome struct{ state, message string }

type batch struct {
	results map[string]outcome
	files   map[string]string // why a whole file gave no results
	problem string            // why the run gave no results
	leak    string            // a checkout file the old revision loaded
	shared  string            // workspace source an installed package links to
	unbuilt bool
	code    int
	seconds float64

	blamed     map[string]string // Go test files that do not build, with the first error
	unimported []string          // Go packages that are missing or empty
	unfinished []string          // Go tests that were running when the process ended
}

// merge combines generated cases of one test within a single run.
func (b *batch) merge(id string, o outcome) {
	rank := map[string]int{"skip": 1, "pass": 2, "exit": 3, "retry": 4, "absent": 5, "fail": 6, "unclear": 7}
	if rank[o.state] > rank[b.results[id].state] {
		b.results[id] = o
	}
}

func (b batch) why(t *Test) string {
	if b.files[t.Path] != "" {
		return b.files[t.Path]
	}
	return b.problem
}

type runner interface {
	label() string
	command(g *group, tests []*Test) string
	run(ctx context.Context, s snapshot, g *group, tests []*Test) batch
}

type group struct {
	runner runner
	dir    string
	tests  []*Test
}

func (g *group) relative(p string) string {
	if g.dir == "." {
		return p
	}
	return strings.TrimPrefix(p, g.dir+"/")
}

func (g *group) absolute(p string) string { return path.Join(g.dir, p) }

func relativeFiles(g *group, tests []*Test) []string {
	files := []string{}
	for _, t := range tests {
		if f := g.relative(t.Path); !slices.Contains(files, f) {
			files = append(files, f)
		}
	}
	return files
}

func timed(f func() batch) batch {
	start := time.Now()
	b := f()
	b.seconds = time.Since(start).Round(10 * time.Millisecond).Seconds()
	return b
}

func (p processResult) trouble(program string) string {
	if p.timedOut {
		return "The run was stopped at the time limit."
	}
	if p.err != nil {
		return "Could not start " + program + ": " + p.err.Error()
	}
	return ""
}

func reportFile(ext string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "ci-kit-report-")
	if err != nil {
		return "", nil, err
	}
	return filepath.Join(dir, "report."+ext), func() { os.RemoveAll(dir) }, nil
}

func firstLines(s string, n int) string {
	lines := []string{}
	for _, line := range strings.Split(s, "\n") {
		if line = clean(line); line != "" {
			if r := []rune(line); len(r) > 240 {
				line = string(r[:239]) + "…"
			}
			if lines = append(lines, line); len(lines) == n {
				break
			}
		}
	}
	return strings.Join(lines, "\n")
}

type plan struct {
	report  Report
	repo    repository
	groups  []*group
	overlay []string // every support path that differs, old names included
	changed []string // every other path that differs
	added   []string // the ones among them that the old code does not have
	setup   string
	support []string
	flags   string // options a replay needs to give the same answer
}

func Run(ctx context.Context, o Options) (Report, error) {
	p, err := prepare(o)
	if err != nil {
		return Report{}, err
	}
	r := &p.report
	if o.DryRun || len(r.Tests) == 0 {
		r.Status = "preview"
		if len(r.Tests) == 0 {
			r.Status = "no_tests"
			if len(r.Skipped) > 0 {
				r.Status = "inconclusive"
			}
		}
		for _, g := range p.groups {
			r.Runs = append(r.Runs, Execution{Side: "planned", Runner: g.runner.label(), Dir: g.dir, Command: g.runner.command(g, g.tests), Tests: len(g.tests)})
		}
		r.OK = r.Status != "inconclusive" || !r.Strict
		return *r, nil
	}
	if o.Progress == nil {
		o.Progress = func(string) {}
	}
	if err := p.compare(ctx, o); err != nil {
		return Report{}, err
	}
	p.report.settle()
	return p.report, nil
}

func prepare(o Options) (*plan, error) {
	cfg, configPath, err := config.Load(o.Cwd, o.Config)
	if err != nil {
		return nil, err
	}
	tc := cfg.TestCheck
	flags := replayFlags(o)
	if o.Repeat == 0 {
		o.Repeat = tc.Repeat
	}
	if o.Repeat == 0 {
		o.Repeat = 3
	}
	if o.Repeat < 1 || o.Repeat > 20 {
		return nil, errors.New("--repeat must be between 1 and 20")
	}
	if o.Timeout <= 0 {
		return nil, errors.New("--timeout must be a positive duration")
	}
	if o.Setup == "" {
		o.Setup = tc.Setup
	}
	if o.Command == "" {
		o.Command = tc.Command
	}
	if len(o.Tests) == 0 {
		o.Tests = tc.Tests
	}
	o.Support = append(slices.Clone(tc.Support), o.Support...)
	if (o.Command == "") != (len(o.Tests) == 0) {
		return nil, errors.New("a custom command needs both --command and --tests, or test_check.command and test_check.tests")
	}
	if o.Command != "" && !strings.Contains(o.Command, "{files}") {
		return nil, errors.New("the custom command needs {files} where the test files go")
	}

	p := &plan{setup: o.Setup, support: o.Support, flags: flags}
	if p.repo, err = openRepository(o.Cwd); err != nil {
		return nil, err
	}
	root := p.repo.root
	base, err := gitx.ResolveSHA(root, o.Base)
	if err != nil {
		return nil, fmt.Errorf("%w. Fetch the base branch with full history first", err)
	}
	head, err := gitx.ResolveSHA(root, o.Head)
	if err != nil {
		return nil, err
	}
	if base, err = gitx.MergeBase(root, base, head); err != nil {
		return nil, fmt.Errorf("find where the change started: %w. Fetch the full history (fetch-depth: 0 in GitHub Actions)", err)
	}
	p.report = Report{Command: "test-check", Config: configPath, Base: base, Head: head, Strict: o.Strict || tc.Strict, Repeat: o.Repeat,
		Tests: []*Test{}, Skipped: []File{}, Support: []string{}, Runs: []Execution{}, Notes: []string{}}
	return p, p.selectTests(o)
}

// replayFlags repeats the options given on the command line. The policy file
// supplies the others again.
func replayFlags(o Options) string {
	flags := ""
	add := func(name string, values ...string) {
		for _, v := range values {
			if v != "" {
				flags += " --" + name + " " + quote(v)
			}
		}
	}
	if here, err := filepath.Abs("."); err == nil {
		if there, err := filepath.Abs(o.Cwd); err == nil && here != there {
			add("cwd", o.Cwd)
		}
	}
	add("config", o.Config)
	add("setup", o.Setup)
	add("command", o.Command)
	add("tests", o.Tests...)
	add("support", o.Support...)
	if o.Repeat != 0 {
		add("repeat", strconv.Itoa(o.Repeat))
	}
	return flags
}

func (p *plan) selectTests(o Options) error {
	r, root := &p.report, p.repo.root
	list, err := changes(root, r.Base, r.Head)
	if err != nil {
		return err
	}
	reader := func(sha string) func(string) (string, bool) {
		cache := map[string]*string{}
		return func(name string) (string, bool) {
			v, ok := cache[name]
			if !ok {
				if text, err := gitx.ShowFile(root, sha, name); err == nil {
					v = &text
				}
				cache[name] = v
			}
			if v == nil {
				return "", false
			}
			return *v, true
		}
	}
	old, current := reader(r.Base), reader(r.Head)
	custom := func(name string) bool { return o.Command != "" && globx.MatchAny(name, o.Tests) }

	for _, id := range o.Only {
		file, _, _ := strings.Cut(id, "::")
		if !slices.ContainsFunc(list, func(c change) bool { return c.path == file }) {
			list = append(list, change{path: file, status: "="})
		}
	}
	suites := map[string]map[string]string{}
	read := func(lang, file, src string) ([]found, error) {
		if lang != "go" || !goMethod.MatchString(src) {
			return scan(lang, src, nil)
		}
		dir := path.Dir(file)
		if suites[dir] == nil {
			suites[dir] = map[string]string{}
			out, _ := gitx.Run(root, "ls-tree", "-z", "--name-only", "--full-tree", r.Head, "--", dir+"/")
			for _, name := range strings.Split(out, "\x00") {
				text, ok := "", false
				if strings.HasSuffix(name, "_test.go") {
					text, ok = current(path.Clean(name))
				}
				if !ok || !strings.Contains(text, "suite.Run(") {
					continue
				}
				if file, err := parser.ParseFile(token.NewFileSet(), "", text, parser.SkipObjectResolution); err == nil {
					for suite, entry := range goSuites(file) {
						suites[dir][suite] = entry
					}
				}
			}
		}
		return scan(lang, src, suites[dir])
	}

	// A definition that only moved to another file is not new evidence.
	moved := map[string]bool{}
	installed := false
	for _, c := range list {
		if c.old != "" && (support(c.old, p.support) || custom(c.old)) {
			p.overlay = append(p.overlay, c.old)
		}
		if support(c.path, p.support) || custom(c.path) {
			if c.status != "=" {
				p.overlay = append(p.overlay, c.path)
			}
			if lang := language(c.path); lang != "" && c.status != "A" && c.status != "=" {
				previous := c.path
				if c.old != "" {
					previous = c.old
				}
				was, _ := old(previous)
				now := ""
				if c.status != "D" {
					now, _ = current(c.path)
				}
				before, _ := read(lang, previous, was)
				after, _ := read(lang, c.path, now)
				for _, f := range before {
					if !slices.ContainsFunc(after, func(g found) bool { return g.name == f.name }) {
						moved[f.name+"\x00"+f.body] = true
					}
				}
			}
			if language(c.path) == "" && c.status != "D" && c.status != "=" {
				r.Support = append(r.Support, c.path)
			}
		} else if c.status != "=" {
			p.changed = append(p.changed, c.path)
			if c.status != "M" && c.status != "D" {
				p.added = append(p.added, c.path)
			}
		}
		switch path.Base(c.path) {
		case "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "uv.lock", "poetry.lock", "requirements.txt", "Pipfile.lock":
			installed = true
		}
	}
	installedRunner := false
	for _, c := range list {
		if c.status == "D" || !strings.HasPrefix(c.path, p.repo.prefix) {
			continue
		}
		lang := language(c.path)
		if !custom(c.path) && lang == "" {
			continue
		}
		src, ok := current(c.path)
		if !ok {
			if c.status == "=" {
				return fmt.Errorf("no test file %q in %s", c.path, r.Head[:12])
			}
			continue
		}
		run, dir, reason := p.pick(custom(c.path), o.Command, lang, c.path, src, current)
		if run == nil {
			if reason != "" {
				r.Skipped = append(r.Skipped, File{c.path, reason})
			}
			continue
		}
		var defs []found
		oldPath := c.path
		if c.old != "" {
			oldPath = c.old
		}
		before, existed := old(oldPath)
		if custom(c.path) {
			defs = []found{{name: path.Base(c.path), start: 1, end: 1, allow: allowed(strings.Split(src, "\n"), 1, strings.Count(src, "\n")+1)}}
		} else if defs, err = read(lang, c.path, src); err != nil {
			r.Skipped = append(r.Skipped, File{c.path, "Could not read this test file: " + firstLines(err.Error(), 1)})
			continue
		}
		spans, err := changedSpans(root, r.Base, r.Head, c, false)
		if err != nil {
			return err
		}
		exact := []span{}
		names, quoted := map[string]bool{}, map[string]string{}
		if existed && !custom(c.path) {
			previous, _ := read(lang, oldPath, before)
			for _, f := range previous {
				names[f.name], quoted[f.name] = true, f.quoted
			}
			if exact, err = changedSpans(root, r.Base, r.Head, c, true); err != nil {
				return err
			}
		}
		touched := func(f found) bool {
			return f.touched(spans) || names[f.name] && f.quoted != quoted[f.name] && f.touched(exact)
		}
		peers := []string{}
		for _, f := range defs {
			peers = append(peers, f.name)
		}
		selected := 0
		for _, f := range defs {
			t := &Test{ID: c.path + "::" + f.name, Path: c.path, Name: f.name, Line: f.start, Change: "edited", Runner: run.label(), Allowed: f.allow, peers: peers}
			if !names[f.name] && !(custom(c.path) && existed) {
				t.Change = "added"
			}
			if len(o.Only) > 0 {
				if !slices.Contains(o.Only, t.ID) {
					continue
				}
				if c.status == "=" || !touched(f) {
					t.Change = "unchanged"
				}
			} else if !custom(c.path) && !touched(f) || t.Change == "added" && moved[f.name+"\x00"+f.body] {
				continue
			}
			if slices.ContainsFunc(r.Tests, func(other *Test) bool { return other.ID == t.ID }) {
				continue // the same title twice in one file reports together
			}
			t.Replay = "ci-kit test-check --base " + r.Base[:12] + " --head " + r.Head[:12] + p.flags + " --test " + quote(t.ID)
			r.Tests = append(r.Tests, t)
			selected++
			i := slices.IndexFunc(p.groups, func(g *group) bool { return g.runner.label() == run.label() && g.dir == dir })
			if i < 0 {
				i = len(p.groups)
				p.groups = append(p.groups, &group{runner: run, dir: dir})
			}
			p.groups[i].tests = append(p.groups[i].tests, t)
		}
		if selected == 0 && len(o.Only) == 0 && len(spans) > 0 {
			if len(defs) > 0 {
				r.Notes = append(r.Notes, c.path+" changed outside its test functions, so none were selected.")
			} else if lang == "javascript" || lang == "go" && goMethod.MatchString(src) {
				r.Notes = append(r.Notes, "No tests could be read from "+c.path+", so it was not checked.")
			}
		}
		installedRunner = installedRunner || selected > 0 && lang != "go"
	}
	for _, id := range o.Only {
		if !slices.ContainsFunc(r.Tests, func(t *Test) bool { return t.ID == id }) {
			return fmt.Errorf("no test %q in %s. Copy an id from tests[].id", id, r.Head[:12])
		}
	}
	if installed && installedRunner && p.setup == "" {
		r.Notes = append(r.Notes, "Dependencies changed. The old code runs with the packages installed now, not the ones it was locked to.")
	}
	if head, err := gitx.ResolveSHA(root, "HEAD"); err == nil && head == r.Head {
		if out, err := gitx.Run(root, "--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all"); err == nil {
			for _, entry := range strings.Split(out, "\x00") {
				if len(entry) > 3 && language(entry[3:]) != "" {
					r.Notes = append(r.Notes, "Uncommitted test changes are not included. Commit them first, for example "+entry[3:]+".")
					break
				}
			}
		}
	}
	slices.Sort(p.overlay)
	p.overlay = slices.Compact(p.overlay)
	r.Summary.Tests = len(r.Tests)
	return nil
}

func (p *plan) pick(custom bool, command, lang, file, src string, read func(string) (string, bool)) (runner, string, string) {
	if custom {
		dir := strings.TrimSuffix(p.repo.prefix, "/")
		if dir == "" {
			dir = "."
		}
		return commandRunner{command}, dir, ""
	}
	switch lang {
	case "go":
		return goRunner{"go"}, path.Dir(file), ""
	case "python":
		run, dir := pythonRunner(p.repo.root, read, file)
		return run, dir, ""
	}
	if lang == "javascript?" && (hasDir(file, "__mocks__", "__fixtures__", "fixtures") || len(scanJavaScript(src)) == 0) {
		return nil, "", ""
	}
	return javascriptRunner(read, file, src)
}

func (p *plan) compare(ctx context.Context, o Options) error {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	tmp, err := os.MkdirTemp("", "ci-kit-test-check-")
	if err != nil {
		return err
	}
	// macOS temporary paths are links, and tools compare resolved ones.
	if tmp, err = filepath.EvalSymlinks(tmp); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	defer func() {
		stopDetached(tmp)
		removeAll(tmp)
	}()
	r := &p.report
	open := func(name, sha string) (snapshot, error) {
		s, err := newSnapshot(ctx, p.repo, sha, filepath.Join(tmp, name))
		if err != nil {
			return s, fmt.Errorf("prepare the %s code: %w", name, err)
		}
		if p.setup == "" {
			return s, s.linkModules()
		}
		o.Progress("Setting up the " + name + " code")
		dir := filepath.Join(s.root, filepath.FromSlash(p.repo.prefix))
		run := execute(ctx, dir, environment(p.repo.root, s.root), "sh", "-c", p.setup)
		if text := run.trouble("sh"); text != "" {
			return s, fmt.Errorf("set up the %s code: %s", name, text)
		}
		if run.code != 0 {
			return s, fmt.Errorf("set up the %s code: exit %d\n%s", name, run.code, tail(string(run.stdout)+string(run.stderr), 8))
		}
		return s, nil
	}
	after, err := open("new", r.Head)
	if err != nil && ctx.Err() != nil {
		return errors.New("the time limit was reached while preparing the new code. Raise --timeout")
	}
	if err != nil {
		return err
	}
	heads := map[string][]outcome{}
	headBatch := map[string]batch{}
	for _, g := range p.groups {
		for i := range r.Repeat {
			o.Progress(fmt.Sprintf("New code, run %d of %d · %s in %s", i+1, r.Repeat, g.runner.label(), g.dir))
			b := g.runner.run(ctx, after, g, g.tests)
			b.scrub(after)
			r.record("new", g, g.tests, b)
			for _, t := range g.tests {
				if res, ok := b.results[t.ID]; ok {
					heads[t.ID] = append(heads[t.ID], res)
				} else if _, ok := headBatch[t.ID]; !ok {
					headBatch[t.ID] = b
				}
			}
			if len(b.results) == 0 {
				break // the same setup problem would only repeat
			}
		}
	}
	// Only tests that hold on the new code say anything about the old one.
	ready := map[*group][]*Test{}
	count := 0
	for _, g := range p.groups {
		for _, t := range g.tests {
			if t.settleAfter(heads[t.ID], headBatch[t.ID], r.Repeat) {
				ready[g] = append(ready[g], t)
				count++
			}
		}
	}
	if count == 0 {
		return nil
	}
	// A server left over from the new code must not answer for the old code.
	stopDetached(tmp)
	before, err := open("old", r.Base)
	if err == nil {
		if err = before.take(ctx, r.Head, p.overlay); err != nil {
			err = fmt.Errorf("copy the tests onto the old code: %w", err)
		}
	}
	if err != nil && ctx.Err() != nil {
		// Keep what the new code showed.
		for _, tests := range ready {
			for _, t := range tests {
				t.settleBefore(batch{problem: "The time limit was reached before the old code could run. Raise --timeout."})
			}
		}
		return nil
	}
	if err != nil {
		return err
	}
	shared := ""
	if p.setup == "" {
		shared = before.storeLink(p.changed)
	}
	for _, g := range p.groups {
		if len(ready[g]) == 0 {
			continue
		}
		o.Progress(fmt.Sprintf("Old code · %s in %s", g.runner.label(), g.dir))
		b := batch{problem: "The old code has no " + g.dir + " directory."}
		if info, err := os.Stat(filepath.Join(before.root, filepath.FromSlash(g.dir))); err == nil && info.IsDir() {
			b = g.runner.run(ctx, before, g, ready[g])
			b.scrub(before)
			r.record("old", g, ready[g], b)
			if b.unbuilt {
				if err := p.isolate(ctx, before, g, ready[g], &b); err != nil {
					return err
				}
			}
		}
		switch g.runner.(type) {
		case moduleRunner, nodeRunner:
			b.shared = shared
		}
		for _, t := range ready[g] {
			file := p.missing(b.results[t.ID])
			if file != "" {
				b.results[t.ID] = outcome{state: "absent", message: b.results[t.ID].message}
			}
			t.settleBefore(b)
			if file != "" {
				t.Reason = "The old code has no " + file + ". If it only serves tests, copy it with --support."
			}
		}
	}
	return nil
}

var noFile = regexp.MustCompile(`(?i)no such file or directory|ENOENT|FileNotFoundError|cannot find the (file|path)`)

// missing names a file the change added that a failed test could not open.
func (p *plan) missing(o outcome) string {
	if o.state == "fail" && noFile.MatchString(o.message) {
		for _, file := range p.added {
			if strings.Contains(filepath.ToSlash(o.message), path.Base(file)) {
				return file
			}
		}
	}
	return ""
}

// isolate drops the Go test files that do not build on the old code until the
// rest of the package does. One new test that needs a new function would
// otherwise stop every other test beside it, and shared helpers must stay.
func (p *plan) isolate(ctx context.Context, s snapshot, g *group, tests []*Test, b *batch) error {
	if b.files == nil {
		b.files = map[string]string{}
	}
	dropped := map[string]int{}
	for last := *b; last.unbuilt && ctx.Err() == nil; {
		blamed := last.blamed
		if len(blamed) == 0 {
			blamed = importers(filepath.Join(s.root, filepath.FromSlash(g.dir)), last.unimported)
		}
		progress := false
		for name, why := range blamed {
			file := g.absolute(name)
			if b.files[file] == "" {
				b.files[file] = why
			}
			dropped[file]++
			if dropped[file] > 2 {
				continue
			}
			progress = true
			// The old version may still hold helpers that other files use.
			if dropped[file] == 1 && slices.Contains(p.overlay, file) {
				if err := s.take(ctx, p.report.Base, []string{file}); err != nil {
					return err
				}
			} else if err := os.Remove(filepath.Join(s.root, filepath.FromSlash(file))); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		rest := slices.DeleteFunc(slices.Clone(tests), func(t *Test) bool { return b.files[t.Path] != "" })
		if !progress || len(rest) == 0 {
			break
		}
		last = g.runner.run(ctx, s, g, rest)
		last.scrub(s)
		p.report.record("old", g, rest, last)
		for id, o := range last.results {
			b.results[id] = o
		}
		b.problem = last.problem
	}
	return nil
}

// importers finds the test files that import a package the old code lacks.
func importers(dir string, packages []string) map[string]string {
	blamed := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(dir, "*_test.go"))
	for _, name := range files {
		raw, _ := os.ReadFile(name)
		for _, p := range packages {
			if strings.Contains(string(raw), strconv.Quote(p)) {
				blamed[filepath.Base(name)] = "The old code has no package " + p + "."
			}
		}
	}
	return blamed
}

// scrub removes the temporary location, which means nothing to a reader.
func (b *batch) scrub(s snapshot) {
	fix := func(text string) string {
		return strings.ReplaceAll(strings.ReplaceAll(text, s.root+string(filepath.Separator), ""), s.root, ".")
	}
	b.problem = fix(b.problem)
	for name, text := range b.files {
		b.files[name] = fix(text)
	}
	for name, text := range b.blamed {
		b.blamed[name] = fix(text)
	}
	for id, o := range b.results {
		o.message = fix(o.message)
		b.results[id] = o
	}
}

func (r *Report) record(side string, g *group, tests []*Test, b batch) {
	problem := b.problem
	if b.leak != "" {
		problem = "Loaded " + b.leak + " from the checkout."
	}
	r.Runs = append(r.Runs, Execution{Side: side, Runner: g.runner.label(), Dir: g.dir, Command: g.runner.command(g, tests),
		Tests: len(tests), Seconds: b.seconds, ExitCode: b.code, Problem: problem})
}

// settleAfter reports whether the test passed every run on the new code.
func (t *Test) settleAfter(runs []outcome, missing batch, repeat int) bool {
	s := &Side{Runs: len(runs)}
	skips, retries := 0, 0
	for _, o := range runs {
		switch o.state {
		case "pass":
			s.Passed++
		case "skip":
			skips++
		case "retry":
			s.Passed++
			s.Failed++
			retries++
			s.Message = o.message
		default:
			s.Failed++
			if s.Message == "" {
				s.Message = o.message
			}
		}
	}
	t.After = s
	switch {
	case len(runs) == 0:
		s.Result, t.Verdict = "none", NotRun
		if t.Reason = missing.why(t); t.Reason == "" {
			t.Reason = "The runner reported no result for this test. A build tag, filter or generated title can hide it."
		}
	case s.Failed > 0 && s.Passed > 0:
		s.Result, t.Verdict = "mixed", Flaky
		t.Reason = fmt.Sprintf("Failed %d of %d runs on the same code.", s.Failed, s.Runs)
		if retries == s.Failed {
			t.Reason = fmt.Sprintf("Needed a retry to pass in %d of %d runs.", retries, s.Runs)
		}
	case s.Failed > 0:
		s.Result, t.Verdict = "fail", FailsAfter
		t.Reason = "Fails on the new code in a clean copy."
	case s.Passed == 0:
		s.Result, t.Verdict = "skip", Skipped
		t.Reason = "The test skips itself here."
	case len(runs) < repeat:
		s.Result, t.Verdict = "partial", NotRun
		if t.Reason = missing.why(t); t.Reason == "" {
			t.Reason = fmt.Sprintf("Only %d of %d runs gave a result.", len(runs), repeat)
		}
	default:
		s.Result = "pass"
		return true
	}
	if (t.Verdict == NotRun || t.Verdict == FailsAfter) && noFile.MatchString(t.Reason+s.Message) {
		t.Reason = strings.TrimSuffix(t.Reason, ".") + ". Build output is not in a clean copy. Use --setup to create it."
	}
	return false
}

func (t *Test) settleBefore(b batch) {
	o, ok := b.results[t.ID]
	s := &Side{Result: "none", Message: o.message}
	if ok {
		s.Runs = 1
	}
	t.Before, t.Verdict = s, NotComparable
	switch {
	case b.leak != "":
		t.Reason = "The old run loaded " + b.leak + " from your checkout, so it did not test the old code."
	case !ok:
		s.Message = b.why(t)
		t.Reason = "The old code did not run this test."
		if s.Message == "" {
			t.Reason = "The runner reported no result on the old code."
		}
	case o.state == "absent":
		s.Result = "error"
		t.Reason = "The old code is missing something this test uses."
	case o.state == "unclear":
		s.Result = "mixed"
		t.Reason = "More than one test here can have this title, so its result is not certain."
	case o.state == "exit":
		s.Result = "error"
		t.Reason = "The command failed on the old code. Add {report} to tell a failed check from a broken build."
	case o.state == "skip":
		s.Result = "skip"
		t.Reason = "The test skips itself on the old code."
	case o.state == "fail":
		s.Result, s.Failed = "fail", 1
		t.Verdict, t.Reason = FailsBefore, "Fails on the old code and passes on the new code."
	case b.shared != "":
		s.Result, s.Passed = "pass", 1
		t.Reason = "An installed package links to " + b.shared + " in your checkout, so the old run may have used the new code. Use --setup to install packages in each copy."
	default:
		s.Result, s.Passed = "pass", 1
		t.Verdict, t.Reason = PassesBefore, "Already passes on the old code, so it does not show that this change works."
		if t.Allowed != "" {
			t.Verdict, t.Reason = Accepted, "Passes on the old code, as its comment explains."
		}
	}
}

func (r *Report) settle() {
	s := &r.Summary
	for _, t := range r.Tests {
		switch t.Verdict {
		case FailsBefore:
			s.FailsBefore++
		case PassesBefore:
			s.PassesBefore++
		case Accepted:
			s.Accepted++
		case Flaky:
			s.Flaky++
		case FailsAfter:
			s.FailsAfter++
		case NotComparable:
			s.NotComparable++
		case Skipped:
			s.Skipped++
		default:
			s.NotRun++
		}
	}
	switch {
	case s.NotRun == s.Tests:
		r.Status = "error"
	case s.PassesBefore+s.Flaky+s.FailsAfter > 0:
		r.Status = "review"
	case s.NotComparable+s.Skipped+s.NotRun+len(r.Skipped) > 0:
		r.Status = "inconclusive"
	default:
		r.Status = "confirmed"
	}
	r.OK = r.Status != "error" && !(r.Strict && (r.Status == "review" || s.NotRun+len(r.Skipped) > 0))
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return firstLines(strings.Join(lines[max(0, len(lines)-n):], "\n"), n)
}

// Go marks its module cache read-only, and a test can create one in a snapshot.
func removeAll(root string) {
	if os.RemoveAll(root) == nil {
		return
	}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(root)
}
