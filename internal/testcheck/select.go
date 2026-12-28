package testcheck

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/globx"
)

// span is an inclusive range of lines on the new side of a diff. A deletion
// covers the two lines around it, and both must belong to a test to count.
type span struct {
	start, end int
	deletion   bool
	decorator  bool // the deletion took only decorators
}

type change struct {
	path, old, status string
	spans             []span
}

// found is a test definition located in source, before anything runs.
type found struct {
	name       string // the runner's own name, with " > " between nested titles
	start, end int
	allow      string // the reason given in a "test-check: allow" comment
	body       string
	bare       string // without comments and formatting
	parent     string // Go suite entry point
	lost       bool   // a suite method whose entry point was not found
	data       []span // case tables this test reads
}

func (f found) touched(spans []span) bool {
	return slices.ContainsFunc(spans, func(s span) bool {
		if s.deletion {
			// Removing a skip above a Python test edits that test.
			return f.start <= s.start && s.end <= f.end || s.decorator && s.end == f.start
		}
		return f.start <= s.end && s.start <= f.end ||
			slices.ContainsFunc(f.data, func(d span) bool { return d.start <= s.end && s.start <= d.end })
	})
}

var (
	pyDecorator = regexp.MustCompile(`(?m)^-\s*@`)
	pyBlock     = regexp.MustCompile(`(?m)^-\s*(async\s+def|def|class)\b`)
)

var hunk = regexp.MustCompile(`(?m)^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

func changes(root, base, head string) ([]change, error) {
	out, err := gitx.Run(root, "diff", "--no-ext-diff", "--no-textconv", "-M", "--name-status", "-z", base, head, "--")
	if err != nil {
		return nil, err
	}
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	list := []change{}
	for i := 0; i+1 < len(fields); i += 2 {
		c := change{status: fields[i][:1], path: fields[i+1]}
		if c.status == "R" || c.status == "C" {
			if i+2 >= len(fields) {
				break
			}
			if c.status == "R" {
				c.old = c.path
			}
			c.path = fields[i+2]
			i++
		}
		list = append(list, c)
	}
	return list, nil
}

// Formatting alone cannot change what a test proves, so whitespace is ignored
// unless exact is set.
func changedSpans(root, base, head string, c change, exact bool) ([]span, error) {
	paths := []string{c.path}
	if c.old != "" {
		paths = append(paths, c.old)
	}
	args := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "-M", "-U0", "--inter-hunk-context=0"}
	if !exact {
		args = append(args, "-w", "--ignore-blank-lines")
	}
	out, err := gitx.Run(root, append(append(args, base, head, "--"), paths...)...)
	if err != nil {
		return nil, err
	}
	spans := []span{}
	at := hunk.FindAllStringIndex(out, -1)
	for i, m := range hunk.FindAllStringSubmatch(out, -1) {
		start, _ := strconv.Atoi(m[2])
		count := 1
		if m[3] != "" {
			count, _ = strconv.Atoi(m[3])
		}
		if count == 0 {
			text := out[at[i][1]:]
			if i+1 < len(at) {
				text = out[at[i][1]:at[i+1][0]]
			}
			spans = append(spans, span{start: start, end: start + 1, deletion: true,
				decorator: isPython(c.path) && pyDecorator.MatchString(text) && !pyBlock.MatchString(text)})
		} else {
			spans = append(spans, span{start: start, end: start + count - 1})
		}
	}
	return spans, nil
}

var (
	jsFile     = regexp.MustCompile(`\.[cm]?[jt]sx?$`)
	jsTestFile = regexp.MustCompile(`\.(test|spec)\.[cm]?[jt]sx?$`)
	toolConfig = regexp.MustCompile(`^(vitest|jest|playwright)\.(config|setup|workspace)\..+$|^setupTests\.[jt]sx?$|^conftest\.py$|^pytest\.ini$|\.snap$`)
)

func language(p string) string {
	name := path.Base(p)
	switch {
	case strings.Contains("/"+p, "/node_modules/") || strings.Contains("/"+p, "/vendor/") || strings.Contains("/"+p, "/testdata/"):
		return ""
	case strings.HasSuffix(name, "_test.go"):
		return "go"
	case strings.HasSuffix(name, ".py") && (strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py") || name == "tests.py"):
		return "python"
	case jsTestFile.MatchString(name):
		return "javascript"
	case jsFile.MatchString(name) && !strings.HasSuffix(name, ".d.ts") && hasDir(p, "__tests__", "test", "tests"):
		return "javascript?" // decided by its imports
	}
	return ""
}

func hasDir(p string, names ...string) bool {
	return slices.ContainsFunc(strings.Split(path.Dir(p), "/"), func(s string) bool { return slices.Contains(names, s) })
}

// Helpers named for tests sit next to product code too.
var testSource = regexp.MustCompile(`(?i)^(test[-_.]?(utils?|helpers?|setup|support|fixtures?|factor(y|ies)|data)|(fixtures?|fakes?|mocks?|stubs?)|setup[-_.]?tests?)\.([cm]?[jt]sx?|py)$|^(fake|mock|stub)s?(_\w+)?\.go$|_(fake|mock|stub)s?\.go$`)

// loose support is only a guess from a name. Code that the product imports is
// product code, whatever it is called.
func looseSupport(p string) bool {
	source := strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".py") || jsFile.MatchString(p)
	return source && language(p) == "" && !toolConfig.MatchString(path.Base(p)) &&
		!hasDir(p, "testdata", "__tests__", "__mocks__", "__fixtures__", "__snapshots__", "test", "tests")
}

// support finds helpers, fixtures and snapshots a test needs alongside it.
func support(p string, globs []string) bool {
	if language(p) != "" || testSource.MatchString(path.Base(p)) || toolConfig.MatchString(path.Base(p)) || strings.HasSuffix(p, ".golden") || globx.MatchAny(p, globs) ||
		hasDir(p, "testdata", "golden", "goldens", "testutil", "testutils", "testing", "test-helpers", "test_helpers", "test-utils", "test_utils", "fixtures", "__tests__", "__mocks__", "__fixtures__", "__snapshots__") {
		return true
	}
	// Product code can live here too, such as a parser in internal/spec. Copying
	// it would put the new code on the old side.
	source := strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".py") || jsFile.MatchString(p)
	return hasDir(p, "test", "tests") && !strings.HasSuffix(p, ".go") || hasDir(p, "spec") && !source
}

var allowance = regexp.MustCompile(`test-check:\s*allow\s+(\S.*)`)

// allowed reads the reason from a comment inside a test or directly above it.
func allowed(lines []string, start, end int) string {
	read := func(line string) string {
		i := strings.Index(line, "test-check:")
		if i < 0 || !strings.ContainsAny(line[:i], "/#*") {
			return ""
		}
		if m := allowance.FindStringSubmatch(line); m != nil {
			return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(m[1]), "*/"))
		}
		return ""
	}
	for i := start; i <= min(end, len(lines)); i++ {
		if reason := read(lines[i-1]); reason != "" {
			return reason
		}
	}
	for i := start - 1; i >= 1; i-- {
		line := strings.TrimSpace(lines[i-1])
		if line == "" || !strings.HasPrefix(line, "//") && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "*") && !strings.HasPrefix(line, "/*") {
			break
		}
		if reason := read(line); reason != "" {
			return reason
		}
	}
	return ""
}

func finish(src string, list []found, python bool) []found {
	lines := strings.Split(src, "\n")
	for i := range list {
		f := &list[i]
		f.end = min(max(f.end, f.start), len(lines))
		f.allow = allowed(lines, f.start, f.end)
		text := strings.Join(lines[f.start-1:f.end], "\n")
		f.body = strings.Join(strings.Fields(text), " ")
		f.bare = bare(text, python)
		if strings.HasPrefix(f.name, "Example") {
			f.bare = f.body // its comment holds the expected output
		}
	}
	return list
}

// scan reads the tests in one file. Go suites can start in another file of the
// package, so their entry points are passed in.
func scan(lang, src string, suites *goSuites) ([]found, error) {
	switch strings.TrimSuffix(lang, "?") {
	case "go":
		return scanGo(src, suites)
	case "python":
		return scanPython(src), nil
	case "javascript":
		return scanJavaScript(src), nil
	}
	return nil, nil
}
