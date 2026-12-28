// Package testcheck runs the tests a change adds or edits against the code
// from before the change. A test that already passed there does not show that
// the change works. It then repeats the same tests on the new code.
//
// Both revisions live in temporary directories. Nothing is remembered between
// runs and the checkout, its index and its refs are never written.
package testcheck

import (
	"context"
	"encoding/json"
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

type outcome struct {
	state, message string
	runs           int    // on the old code, when not 1
	reason         string // replaces the usual explanation
	full           string // everything a Go test printed
	quoted         string // a missing function that an assertion mentions
	cut            bool   // quoted lacks its end
	undefined      bool   // the message mentions undefined
}

type batch struct {
	results  map[string]outcome
	files    map[string]string // why a whole file gave no results
	problem  string            // why the run gave no results
	leak     string            // a checkout file the old revision loaded
	shared   string            // workspace source an installed package links to
	unbuilt  bool
	timedOut bool
	code     int
	seconds  float64

	tests      map[string]string // why one Go test does not build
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
	if b.tests[t.ID] != "" {
		return b.tests[t.ID]
	}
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
	flags   string             // options a replay needs to give the same answer
	sources map[string]string  // test files on the new side
	defs    map[string][]found // the tests in them
	removed []string           // paths the change deleted or renamed away
	names   *modules           // what each import gives a test
	uses    map[string]func(found) string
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

	p := &plan{setup: o.Setup, support: o.Support, flags: flags, sources: map[string]string{}, defs: map[string][]found{}}
	if p.repo, err = openRepository(o.Cwd); err != nil {
		return nil, err
	}
	p.repo.keyEnv = cfg.Jev.APIKeyEnv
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
	suites := map[string]*goSuites{}
	read := func(lang, file, src string) ([]found, error) {
		if lang != "go" || !goMethod.MatchString(src) {
			return scan(lang, src, nil)
		}
		dir := path.Dir(file)
		if suites[dir] == nil {
			suites[dir] = newGoSuites()
			out, _ := gitx.Run(root, "ls-tree", "-z", "--name-only", "--full-tree", r.Head, "--", dir+"/")
			for _, name := range strings.Split(out, "\x00") {
				if !strings.HasSuffix(name, "_test.go") {
					continue
				}
				if text, ok := current(path.Clean(name)); ok {
					if file, err := parser.ParseFile(token.NewFileSet(), "", text, parser.SkipObjectResolution); err == nil {
						suites[dir].add(file)
					}
				}
			}
		}
		return scan(lang, src, suites[dir])
	}
	// Go refuses to run a moved test under its old import path, so another
	// package makes it a different test.
	movedKey := func(lang, file string, f found) string {
		if lang == "go" {
			return path.Dir(file) + "\x00" + f.name + "\x00" + f.body
		}
		return f.name + "\x00" + f.body
	}
	// A package that imports testing exists for tests, whatever its folder.
	helper := func(name string) bool {
		if custom(name) || globx.MatchAny(name, p.support) {
			return true
		}
		if support(name, nil) {
			return !looseSupport(name) || !p.productImports(name)
		}
		if !strings.HasSuffix(name, ".go") {
			return false
		}
		src, ok := current(name)
		if !ok {
			src, ok = old(name)
		}
		return ok && goTestHelper.MatchString(src) || p.onlyTestsImport(name)
	}

	// A definition that only moved to another file is not new evidence.
	moved := map[string]bool{}
	installed := false
	for _, c := range list {
		if c.old != "" && helper(c.old) {
			p.overlay = append(p.overlay, c.old)
		} else if c.old != "" {
			p.removed = append(p.removed, c.old)
		}
		if helper(c.path) || p.testSettings(c, old, current) {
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
						moved[movedKey(lang, previous, f)] = true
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
	installedRunner, relocated, outside := false, 0, []string{}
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
		p.sources[c.path], p.defs[c.path] = src, defs
		spans, err := changedSpans(root, r.Base, r.Head, c, false)
		if err != nil {
			return err
		}
		exact := []span{}
		names := map[string][]string{}
		if existed && !custom(c.path) {
			previous, _ := read(lang, oldPath, before)
			for _, f := range previous {
				names[f.name] = append(names[f.name], f.bare)
			}
			if exact, err = changedSpans(root, r.Base, r.Head, c, true); err != nil {
				return err
			}
		}
		touched := func(f found) bool {
			if slices.Contains(names[f.name], f.bare) {
				f.start, f.end = 0, 0 // only its case table can have changed
				return f.touched(spans)
			}
			return f.touched(spans) || f.touched(exact)
		}
		platform := ""
		if lang == "go" {
			platform = goPlatform(path.Base(c.path), src)
		}
		peers := []string{}
		for _, f := range defs {
			peers = append(peers, f.name)
		}
		selected := 0
		for _, f := range defs {
			t := &Test{ID: c.path + "::" + f.name, Path: c.path, Name: f.name, Line: f.start, Change: "edited", Runner: run.label(), Allowed: f.allow, peers: peers}
			if len(names[f.name]) == 0 && !(custom(c.path) && existed) {
				t.Change = "added"
			}
			if len(o.Only) > 0 {
				if !slices.Contains(o.Only, t.ID) {
					continue
				}
				if c.status == "=" || !touched(f) {
					t.Change = "unchanged"
				}
			} else if !custom(c.path) && !touched(f) {
				continue
			} else if t.Change == "added" && moved[movedKey(lang, c.path, f)] {
				relocated++
				continue
			}
			if f.lost {
				if strings.Contains(src, "/suite\"") {
					r.Skipped = append(r.Skipped, File{c.path, f.name + " belongs to a suite that no test in this package seems to run."})
				}
				continue
			}
			if slices.ContainsFunc(r.Tests, func(other *Test) bool { return other.ID == t.ID }) {
				continue // the same title twice in one file reports together
			}
			t.Replay = "ci-kit test-check --base " + r.Base[:12] + " --head " + r.Head[:12] + p.flags + " --test " + quote(t.ID)
			r.Tests = append(r.Tests, t)
			selected++
			if platform != "" {
				t.Verdict, t.Reason = Skipped, platform
				continue
			}
			i := slices.IndexFunc(p.groups, func(g *group) bool { return g.runner.label() == run.label() && g.dir == dir })
			if i < 0 {
				i = len(p.groups)
				p.groups = append(p.groups, &group{runner: run, dir: dir})
			}
			p.groups[i].tests = append(p.groups[i].tests, t)
		}
		if len(o.Only) == 0 && len(spans) > 0 && !custom(c.path) {
			if len(defs) > 0 {
				if rest := slices.DeleteFunc(slices.Clone(defs), func(f found) bool {
					return slices.ContainsFunc(r.Tests, func(t *Test) bool { return t.ID == c.path+"::"+f.name })
				}); looseChange(src, defs, rest, spans) {
					outside = append(outside, c.path)
				}
			} else if lang == "javascript" || lang == "go" && goMethod.MatchString(src) {
				r.Skipped = append(r.Skipped, File{c.path, "No tests could be read from this file."})
			}
		}
		installedRunner = installedRunner || selected > 0 && lang != "go"
	}
	if len(outside) > 0 {
		names := strings.Join(outside[:min(len(outside), 3)], ", ")
		if len(outside) > 3 {
			names += fmt.Sprintf(" and %d more", len(outside)-3)
		}
		r.Notes = append(r.Notes, "Shared code changed in "+names+". Tests that only use it were not selected.")
	}
	if len(r.Tests) == 0 && len(r.Support) > 0 && len(o.Only) == 0 {
		names := strings.Join(r.Support[:min(len(r.Support), 3)], ", ")
		if len(r.Support) > 3 {
			names += fmt.Sprintf(" and %d more", len(r.Support)-3)
		}
		r.Notes = append(r.Notes, "Test files changed: "+names+". Tests that only read them were not selected. Name one with --test to check it.")
	}
	if relocated > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("Left out tests that only moved to another file: %d.", relocated))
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
		if out, err := gitx.Run(root, "-c", "core.fsmonitor=false", "--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=all"); err == nil {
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
	p.repo.changed = p.changed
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
		run := execute(ctx, dir, environment(s), "sh", "-c", p.setup)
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
	heads, slowest := map[string][]outcome{}, map[*group]float64{}
	headBatch := map[string]batch{}
	for _, g := range p.groups {
		for i := range r.Repeat {
			o.Progress(fmt.Sprintf("New code, run %d of %d · %s in %s", i+1, r.Repeat, g.runner.label(), g.dir))
			b := g.runner.run(ctx, after, g, g.tests)
			b.scrub(after)
			slowest[g] = max(slowest[g], b.seconds)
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
	if !slices.ContainsFunc(append(slices.Clone(p.changed), p.removed...), p.matters) {
		for _, tests := range ready {
			for _, t := range tests {
				t.Verdict, t.Reason = NotComparable, "Only tests changed, so there is no older code to compare with."
			}
		}
		return nil
	}
	// A server left over from the new code must not answer for the old code.
	stopDetached(tmp)
	before, err := open("old", r.Base)
	if err == nil {
		if err = before.take(ctx, r.Head, p.overlay); err != nil {
			err = fmt.Errorf("copy the tests onto the old code: %w", err)
		} else if err = p.dropImports(before); err != nil {
			err = fmt.Errorf("copy the tests onto the old code: %w", err)
		} else if err = before.settle(ctx); err != nil {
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
		// Run what ran on the new side, so tests that share state still do.
		tests := slices.DeleteFunc(slices.Clone(g.tests), func(t *Test) bool { return len(heads[t.ID]) == 0 })
		// Old code that hangs must not use up everyone's time.
		before.fresh = p.additions()
		before.limit = 30*time.Second + time.Duration(4*slowest[g]*float64(time.Second))
		b := batch{problem: "The old code has no " + g.dir + " directory."}
		if info, err := os.Stat(filepath.Join(before.root, filepath.FromSlash(g.dir))); err == nil && info.IsDir() {
			b = g.runner.run(ctx, before, g, tests)
			b.scrub(before)
			r.record("old", g, tests, b)
			if b.unbuilt {
				p.trim(ctx, before, g, tests, &b)
			}
			p.confirm(ctx, before, g, tests, ready[g], &b)
		}
		switch g.runner.(type) {
		case moduleRunner, nodeRunner:
			b.shared = shared
		}
		for _, t := range ready[g] {
			p.explain(t, &b)
			t.settleBefore(b)
		}
	}
	return nil
}

// confirm repeats the old run when something failed. A failure that comes and
// goes on the same code is no proof.
func (p *plan) confirm(ctx context.Context, s snapshot, g *group, tests, ready []*Test, b *batch) {
	failed := func(t *Test) bool { return b.results[t.ID].state == "fail" }
	if b.leak != "" || b.timedOut || !slices.ContainsFunc(ready, failed) {
		return
	}
	rest := slices.DeleteFunc(slices.Clone(tests), func(t *Test) bool { return b.files[t.Path]+b.tests[t.ID] != "" })
	again := g.runner.run(ctx, s, g, rest)
	if ctx.Err() != nil {
		return
	}
	again.scrub(s)
	p.report.record("old", g, rest, again)
	for _, t := range ready {
		o := b.results[t.ID]
		if !failed(t) {
			continue
		}
		o.runs = 2
		if again.results[t.ID].state != "fail" {
			o.state, o.reason = "unclear", "It failed once on the old code and not the second time, so the failure proves nothing."
		}
		b.results[t.ID] = o
	}
}

// explain withdraws a result that has another cause than the changed behavior.
func (p *plan) explain(t *Test, b *batch) {
	o, ok := b.results[t.ID]
	if !ok || o.state != "fail" && o.state != "pass" {
		return
	}
	withdraw := func(reason string) {
		o.state, o.reason = "absent", reason
		b.results[t.ID] = o
	}
	if file := p.missing(o); file != "" {
		withdraw("The old code has no " + file + ". If it only serves tests, copy it with --support.")
		return
	}
	if name := p.fresh(t); name != "" {
		withdraw(notYet(name))
		return
	}
	if name := p.stray(t, o); name != "" {
		withdraw(notYet(name))
		return
	}
	if name := p.calls(t, o); name != "" {
		withdraw(notYet(name))
		return
	}
	if reason := p.fake(t, o); reason != "" {
		withdraw(reason)
		return
	}
	// A test that lists config.json does not hold back the ones beside it.
	for _, text := range p.text(t, p.sources[t.Path]) {
		for _, file := range p.changed {
			if isData(file) && slices.ContainsFunc(strings.Split(text, "\n"), func(line string) bool {
				at := strings.Index(line, path.Base(file))
				return at == 0 || at > 0 && strings.IndexByte("/'\"` ", line[at-1]) >= 0 && !ownFile.MatchString(line)
			}) {
				withdraw(file + " changed too, and the old code kept its old version. If it only serves tests, copy it with --support.")
				return
			}
		}
	}
}

// onlyTestsImport finds helpers such as internal/harness. Nothing outside the
// repository can use an internal package, so it has no other purpose.
func (p *plan) onlyTestsImport(file string) bool {
	dir := path.Dir(file)
	if !hasDir(file, "internal") {
		return false
	}
	out, err := gitx.Run(p.repo.root, "grep", "-lF", dir[strings.LastIndex("/"+dir, "/internal/"):]+"\"", p.report.Head, "--", "*.go")
	if err != nil {
		return false
	}
	users := strings.Fields(out)
	return len(users) > 0 && !slices.ContainsFunc(users, func(name string) bool {
		_, name, _ = strings.Cut(name, ":")
		// Its own external tests are no sign of a helper.
		return !strings.HasSuffix(name, "_test.go") || path.Dir(name) == dir
	})
}

var pytestSection = regexp.MustCompile(`(?ms)^\[(?:tool[.:])?pytest[^\n]*\n.*?(?:^\[|\z)`)

// testSettings reports a project file whose test settings changed. A test that
// needs them must not fail on the old code for lack of them.
func (p *plan) testSettings(c change, old, current func(string) (string, bool)) bool {
	base := path.Base(c.path)
	settings, vite := base == "pyproject.toml" || base == "setup.cfg" || base == "tox.ini", strings.HasPrefix(base, "vite.config.")
	if !settings && !vite && base != "package.json" || c.status == "D" || c.status == "=" {
		return false
	}
	now, _ := current(c.path)
	if vite {
		return strings.Contains(now, "test:")
	}
	was, _ := old(c.path)
	if base == "package.json" {
		// Copy it for its test settings, unless it also changes what the package is.
		same := func(keys ...string) bool {
			var a, b map[string]json.RawMessage
			if json.Unmarshal([]byte(was), &a) != nil || json.Unmarshal([]byte(now), &b) != nil {
				return true
			}
			return !slices.ContainsFunc(keys, func(k string) bool { return string(a[k]) != string(b[k]) })
		}
		return !same("jest", "vitest") && same("type", "main", "module", "exports", "imports", "browser", "bin")
	}
	return strings.Join(pytestSection.FindAllString(was, -1), "") != strings.Join(pytestSection.FindAllString(now, -1), "")
}

// fresh returns a name this test uses that the change added to the code.
func (p *plan) fresh(t *Test) string {
	if !jsFile.MatchString(t.Path) || p.sources[t.Path] == "" {
		return ""
	}
	m := p.modules()
	use := p.uses[t.Path]
	if use == nil {
		use, _, _ = novelty(t.Path, p.sources[t.Path], p.defs[t.Path], m.offer)
		p.uses[t.Path] = use
	}
	for _, f := range p.defs[t.Path] {
		if f.name == t.Name {
			if name := use(f); name != "" {
				return name
			}
		}
	}
	// Runners load a setup file themselves, so no test imports it.
	for _, name := range p.overlay {
		if _, ok := inside(path.Dir(name), t.Path); ok && jsFile.MatchString(name) && language(name) == "" && strings.Contains(strings.ToLower(path.Base(name)), "setup") {
			src, _ := m.now(name)
			if _, _, all := novelty(name, src, nil, m.offer); all != "" {
				return all
			}
		}
	}
	return ""
}

// text splits a test file into one test and the code outside all tests.
func (p *plan) text(t *Test, src string) [2]string {
	inside, outside := []string{}, []string{}
	for i, line := range strings.Split(src, "\n") {
		mine, other := false, false
		for _, f := range p.defs[t.Path] {
			if f.start <= i+1 && i+1 <= f.end {
				mine, other = mine || f.name == t.Name, true
			}
		}
		if mine {
			inside = append(inside, line)
		} else if !other {
			outside = append(outside, line)
		}
	}
	return [2]string{strings.Join(inside, "\n"), strings.Join(outside, "\n")}
}

// count finds a pattern in the changed code, before and after the change.
// Comments and strings don't count.
func (p *plan) count(is *regexp.Regexp, same func(string) bool) (before, after int) {
	m := p.modules()
	for _, file := range append(slices.Clone(p.changed), p.removed...) {
		if !same(file) {
			continue
		}
		was, _ := m.old(file)
		now, _ := m.now(file)
		before += len(is.FindAllString(plain(file, was), -1))
		after += len(is.FindAllString(plain(file, now), -1))
	}
	return before, after
}

// likeTest accepts files in the language of a test.
func likeTest(t *Test) func(string) bool {
	if isPython(t.Path) {
		return isPython
	}
	return jsFile.MatchString
}

// stray finds a new export that reached the test on a path the imports don't
// show, such as a load() helper.
func (p *plan) stray(t *Test, o outcome) string {
	if !jsFile.MatchString(t.Path) || p.sources[t.Path] == "" {
		return ""
	}
	m := p.modules()
	list, code := bindings(p.sources[t.Path])
	bound := map[string]bool{} // fresh knows about these
	for _, b := range list {
		for _, item := range b.items {
			bound[item[0]] = true
		}
		for _, name := range b.whole {
			bound[name] = true
		}
	}
	text := p.text(t, code)
	body, outside := jsKey.ReplaceAllString(text[0], "$1 $2"), text[1]
	for _, file := range p.changed {
		if !jsFile.MatchString(file) || m.helper[file] {
			continue
		}
		for _, name := range sortedKeys(m.of(file).names) {
			if name == "default" {
				continue
			}
			if !bound[name] && word(name, false).MatchString(body) && !jsTaken(body, name) && !jsTaken(outside, name) || o.undefined && regexp.MustCompile(`\.`+regexp.QuoteMeta(name)+`(?:$|[^\w$])`).MatchString(body) {
				return name
			}
		}
	}
	return ""
}

// jsTaken reports a name that a test sets without taking it from an object.
func jsTaken(code, name string) bool {
	q := regexp.QuoteMeta(name)
	unpacked := regexp.MustCompile(`\b(?:const|let|var)\s+\{[^=;]*[^\w$]` + q + `\s*[,}=]`).MatchString(code)
	return declares(code, name) && !unpacked
}

var (
	// Assertions about errors, which a missing method can satisfy or upset.
	throwing = regexp.MustCompile(`(?i)\b(to|not|should) throw|tothrow|unwanted exception|instance of|reject|did not raise|not raised|regex pattern|does not match`)
	callName = regexp.MustCompile(`\.\s*([\w$]+)\s*(?:\?\.)?\(`)
	abstract = regexp.MustCompile(`Can't instantiate abstract class '?(\w+)`)
	keyword  = regexp.MustCompile(`([\w<>]+)\(\) got an unexpected keyword argument '(\w+)'`)
	lacks    = regexp.MustCompile(`^AttributeError: '[\w.]+' object has no attribute '(\w+)'|([\w$]+) is not a function`)
	member   = regexp.MustCompile(`\bdef\s+(\w+)|([\w$]+)\s*(?::|=|\([^()]*\)\s*\{)`)
)

// method matches the definition of a method, not a call.
func method(name string, python bool) *regexp.Regexp {
	q := regexp.QuoteMeta(name)
	if python {
		return regexp.MustCompile(`\bdef\s+` + q + `\s*\(`)
	}
	return regexp.MustCompile(`(?m)^\s*(?:(?:public|private|protected|static|async|override|get|set)\s+)*\*?\s*` + q + `\s*(?:<[^>\n]*>)?\([^)]*\)\s*(?::[^{;\n]+)?\{|\b` +
		q + `\s*[:=]\s*(?:async\s*)?(?:function\b|\([^()]*\)\s*(?::[^=\n]+)?=>|[\w$]+\s*=>)`)
}

// calls finds a method that the test calls and the old code lacks. An assertion
// about errors, such as toThrow(), takes the crash for the expected error or
// only quotes it.
func (p *plan) calls(t *Test, o outcome) string {
	if p.sources[t.Path] == "" || !isPython(t.Path) && !jsFile.MatchString(t.Path) {
		return ""
	}
	body := p.text(t, plain(t.Path, p.sources[t.Path]))[0]
	if o.state == "pass" || throwing.MatchString(o.message) {
		for _, m := range callName.FindAllStringSubmatch(body, -1) {
			before, after := p.count(method(m[1], isPython(t.Path)), likeTest(t))
			if before == 0 && after > 0 || after > before && throws.MatchString(body) {
				return m[1]
			}
		}
	}
	if o.quoted == "" {
		return ""
	}
	callee := strings.TrimPrefix(o.quoted, "(intermediate value)")
	name := callee[strings.LastIndex(callee, ".")+1:]
	pattern := regexp.QuoteMeta(callee)
	if callee[0] != '.' {
		pattern = `(?:^|[^\w$.])` + pattern
	}
	if o.cut {
		pattern += `[\w$]*`
	}
	if regexp.MustCompile(pattern + `\s*(?:\?\.)?\(`).MatchString(body) {
		return name
	}
	if before, after := p.count(word(name, true), jsFile.MatchString); after > 0 && before == 0 {
		return name
	}
	return ""
}

var throws = regexp.MustCompile(`\b(toThrow\w*|throws|doesNotThrow|rejects|raises|assertRaises\w*)\b`)

// fake finds a call that fails only because the test's own object follows the
// new code. Renaming repo.save to repo.upsert fixes nothing.
func (p *plan) fake(t *Test, o outcome) string {
	if o.state != "fail" || p.sources[t.Path] == "" {
		return ""
	}
	same := likeTest(t)
	own := plain(t.Path, p.sources[t.Path])
	for _, file := range p.overlay {
		if same(file) && file != t.Path {
			src, _ := p.modules().now(file)
			own += "\n" + plain(file, src)
		}
	}
	if m := abstract.FindStringSubmatch(o.message); m != nil {
		if regexp.MustCompile(`\bclass\s+` + m[1] + `\b`).MatchString(own) {
			return "The old code requires other methods on " + m[1] + ", a class in your tests."
		}
		return ""
	}
	const reason = "The old code uses %s, which your test's own object no longer accepts."
	if m := keyword.FindStringSubmatch(o.message); m != nil {
		before, after := p.count(regexp.MustCompile(`\b`+m[2]+`\s*=`), same)
		if before > after && (strings.Contains(m[1], "<lambda>") || method(m[1][strings.LastIndex(m[1], ">")+1:], true).MatchString(own)) {
			return fmt.Sprintf(reason, m[2])
		}
		return ""
	}
	m := lacks.FindStringSubmatch(o.message)
	if m == nil {
		return ""
	}
	reads := func(name string) *regexp.Regexp {
		return regexp.MustCompile(`\.\s*` + regexp.QuoteMeta(name) + `\b`)
	}
	if before, after := p.count(reads(m[1]+m[2]), same); before <= after {
		return ""
	}
	// The change must use something else that the test's object does have.
	for _, d := range member.FindAllStringSubmatch(own, -1) {
		if before, after := p.count(reads(d[1]+d[2]), same); after > before {
			return fmt.Sprintf(reason, m[1]+m[2])
		}
	}
	return ""
}

// additions lists what the pytest plugin has to stand in for.
func (p *plan) additions() *additions {
	a := &additions{}
	m := p.modules()
	a.names, a.members = map[string][]string{}, map[string]map[string][]string{}
	for _, file := range p.changed {
		if !isPython(file) {
			continue
		}
		if m.added[file] {
			a.added = append(a.added, file)
		}
		before, _ := m.old(file)
		after, _ := m.now(file)
		was := exported(file, before)
		for name := range exported(file, after) {
			if !was[name] {
				a.names[file] = append(a.names[file], name)
			}
		}
		had := members(file, before)
		for owner, list := range members(file, after) {
			for name := range list {
				if had[owner] == nil || had[owner][name] {
					continue
				}
				if a.members[file] == nil {
					a.members[file] = map[string][]string{}
				}
				a.members[file][owner] = append(a.members[file][owner], name)
			}
		}
	}
	for _, file := range p.overlay {
		if isPython(file) {
			a.tests = append(a.tests, file)
		}
	}
	return a
}

func (p *plan) modules() *modules {
	if p.names != nil {
		return p.names
	}
	at := func(sha string) func(string) (string, bool) {
		return func(name string) (string, bool) {
			src, err := gitx.ShowFile(p.repo.root, sha, name)
			return src, err == nil
		}
	}
	m := &modules{old: at(p.report.Base), now: at(p.report.Head), change: map[string]bool{}, added: map[string]bool{}, helper: map[string]bool{}, moved: map[string]string{}, packages: map[string]string{}, mains: map[string]string{}, needs: map[string]bool{}, seen: map[string]offer{}}
	p.names, p.uses = m, map[string]func(found) string{}
	if out, err := gitx.Run(p.repo.root, "ls-tree", "-r", "-z", "--name-only", "--full-tree", p.report.Head); err == nil {
		for _, name := range strings.Split(out, "\x00") {
			if jsFile.MatchString(name) {
				m.files = append(m.files, name)
			}
			if path.Base(name) == "package.json" && len(m.packages) < 500 {
				var info struct {
					Name, Main                                      string
					Dependencies, DevDependencies, PeerDependencies map[string]any
				}
				if text, ok := m.now(name); ok && json.Unmarshal([]byte(text), &info) == nil {
					if info.Name != "" {
						m.packages[info.Name] = path.Dir(name)
					}
					m.mains[path.Dir(name)] = info.Main
					for _, list := range []map[string]any{info.Dependencies, info.DevDependencies, info.PeerDependencies} {
						for dep := range list {
							m.needs[dep] = true
						}
					}
				}
			}
		}
	}
	for _, name := range p.overlay {
		m.helper[name] = true
	}
	for _, name := range p.added {
		m.added[name] = true
	}
	for _, name := range append(slices.Clone(p.changed), p.removed...) {
		m.change[name] = true
	}
	// An import of ./cart finds cart.js, cart.ts and cart/index.ts alike.
	for old := range m.change {
		for name := range m.added {
			if jsFile.MatchString(name) && jsFile.MatchString(old) && !slices.Contains(m.files, old) && stem(name) == stem(old) {
				m.moved[name] = old
			}
		}
	}
	return m
}

// dropImports lets a file's other tests run when one of them is for new code.
func (p *plan) dropImports(s snapshot) error {
	for _, name := range p.overlay {
		if !jsFile.MatchString(name) {
			continue
		}
		file := filepath.Join(s.root, filepath.FromSlash(name))
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		m := p.modules()
		text := withoutNew(name, string(raw), func(from, module string) offer {
			// A copied helper exists on the old side with all of its names.
			paths := m.resolve(from, module)
			if len(paths) == 0 || slices.ContainsFunc(paths, func(name string) bool { return m.helper[name] }) {
				return offer{}
			}
			return m.offer(from, module)
		})
		if text != string(raw) {
			if err := os.WriteFile(file, []byte(text), info.Mode().Perm()); err != nil {
				return err
			}
		}
	}
	return nil
}

var (
	goTestHelper = regexp.MustCompile(`\btesting\.(T|TB|B|F|M)\b`)
	// A test that writes config.json somewhere does not read the project's own.
	ownFile = regexp.MustCompile(`(?i)te?mp|write`)
	// Files that use product code without being part of it.
	sideFile = regexp.MustCompile(`(?i)\.(stories|story|bench|cy)\.|(^|/)(scripts|examples?|docs|e2e|benchmarks?|\.storybook)/`)
)

// matters reports a changed file that can change what the code does.
func (p *plan) matters(name string) bool {
	if !prose.MatchString(name) {
		return true
	}
	for _, src := range p.sources {
		if strings.Contains(src, path.Base(name)) {
			return true
		}
	}
	return false
}

// productImports reports whether code outside tests imports this file.
func (p *plan) productImports(file string) bool {
	stem := strings.TrimSuffix(path.Base(file), path.Ext(file))
	if stem == "index" || stem == "__init__" {
		stem = path.Base(path.Dir(file))
	}
	pattern, glob := `['"/]`+regexp.QuoteMeta(stem)+`(\.[cm]?[jt]sx?)?['"]`, []string{"*.js", "*.jsx", "*.ts", "*.tsx", "*.mjs", "*.cjs", "*.mts", "*.cts", "*.vue", "*.svelte"}
	switch {
	case strings.HasSuffix(file, ".go"):
		if path.Dir(file) == "." {
			return false
		}
		pattern, glob = `/`+regexp.QuoteMeta(path.Dir(file))+`"`, []string{"*.go"}
	case isPython(file):
		pattern, glob = `(import|from)[^#]*[^A-Za-z0-9_]`+regexp.QuoteMeta(stem)+`([^A-Za-z0-9_]|$)`, []string{"*.py"}
	}
	out, err := gitx.Run(p.repo.root, append([]string{"grep", "-lE", "-e", pattern, p.report.Head, "--"}, glob...)...)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(strings.Fields(out), func(name string) bool {
		_, name, _ = strings.Cut(name, ":")
		return name != file && !support(name, p.support) && !sideFile.MatchString(name)
	})
}

var noFile = regexp.MustCompile(`(?i)no such file or directory|ENOENT|FileNotFoundError|cannot find the (file|path)`)

// missing names a file the change added that a failed test could not open.
func (p *plan) missing(o outcome) string {
	text := o.message + "\n" + o.full
	if o.state == "fail" && noFile.MatchString(text) {
		for _, file := range p.added {
			if strings.Contains(filepath.ToSlash(text), path.Base(file)) {
				return file
			}
		}
	}
	return ""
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
	for id, o := range b.results {
		o.message, o.full = fix(o.message), fix(o.full)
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
			t.Reason = o.reason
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
		if t.Reason == "" {
			t.Reason = "The test skips itself here."
		}
	case len(runs) < repeat:
		s.Result, t.Verdict = "partial", NotRun
		if t.Reason = missing.why(t); t.Reason == "" {
			t.Reason = fmt.Sprintf("Only %d of %d runs gave a result.", len(runs), repeat)
		}
	default:
		s.Result, t.Reason = "pass", ""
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
		s.Runs = max(o.runs, 1)
	}
	t.Before, t.Verdict = s, NotComparable
	switch {
	case b.leak != "":
		t.Reason = "The old run loaded " + b.leak + " from your checkout or an installed copy, so it did not test the old code."
	case !ok:
		s.Message = b.why(t)
		t.Reason = "The old code did not run this test."
		if b.tests[t.ID] != "" {
			t.Reason = "The old code can't build this test."
		}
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
		s.Result, s.Failed = "fail", s.Runs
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
	if ok && o.reason != "" {
		t.Reason = o.reason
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

// looseChange reports a change to code that tests share, such as a helper.
// Imports, comments and formatting don't count.
func looseChange(src string, defs, rest []found, spans []span) bool {
	lines := strings.Split(src, "\n")
	// A new helper that only the selected tests use needs no note.
	unused := func(n int) bool {
		for n > 1 && (strings.TrimSpace(lines[n-1]) == "" || strings.ContainsAny(lines[n-1][:1], " \t)]}")) {
			n--
		}
		m := definition.FindStringSubmatch(lines[n-1])
		if m == nil {
			return false
		}
		name := word(m[1], false)
		for i, line := range lines {
			if i != n-1 && name.MatchString(line) && !slices.ContainsFunc(defs, func(f found) bool { return f.start <= i+1 && i+1 <= f.end }) {
				return false
			}
		}
		return !slices.ContainsFunc(rest, func(f found) bool { return name.MatchString(f.body) })
	}
	for _, s := range spans {
		if s.deletion {
			continue
		}
		for n := s.start; n <= s.end && n <= len(lines); n++ {
			line := span{start: n, end: n}
			text := strings.TrimSpace(lines[n-1])
			if len(text) < 4 || importLine.MatchString(text) || slices.ContainsFunc(defs, func(f found) bool { return f.touched([]span{line}) }) || len(rest) == 0 || unused(n) {
				continue
			}
			return true
		}
	}
	return false
}

var definition = regexp.MustCompile(`^(?:export\s+)?(?:async\s+)?(?:func|function|def|class|const|let|var|type)\s+([\w$]+)`)

var importLine = regexp.MustCompile(`^(import|from|package|//|/?\*|#|"[^"]*"$|\w+ "[^"]*"$|[\w$]+,?$|\} from|describe|suite|context|class |@)|\brequire\(`)
