package testcheck

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func isGoTest(name string) bool {
	for _, prefix := range []string{"Test", "Fuzz", "Example"} {
		if rest, ok := strings.CutPrefix(name, prefix); ok && name != "TestMain" {
			r, _ := utf8.DecodeRuneInString(rest)
			return rest == "" || !unicode.IsLower(r)
		}
	}
	return false
}

// goSuites links testify suite types to the tests that run them. Both can sit
// in different files of a package.
type goSuites struct {
	entries map[string][]string // suite type to test functions
	embeds  map[string][]string // suite type to the types it embeds
}

func newGoSuites() *goSuites {
	return &goSuites{map[string][]string{}, map[string][]string{}}
}

func (g *goSuites) add(file *ast.File) {
	for _, d := range file.Decls {
		if decl, ok := d.(*ast.GenDecl); ok {
			for _, spec := range decl.Specs {
				t, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if s, ok := t.Type.(*ast.StructType); ok {
					for _, field := range s.Fields.List {
						if name := typeName(field.Type); len(field.Names) == 0 && name != "" {
							g.embeds[t.Name.Name] = append(g.embeds[t.Name.Name], name)
						}
					}
				}
			}
		}
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !isGoTest(fn.Name.Name) || fn.Body == nil {
			continue
		}
		// s := &StoreSuite{} names the type before suite.Run(t, s) does.
		locals := map[string][]string{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, left := range n.Lhs {
					if id, ok := left.(*ast.Ident); ok && i < len(n.Rhs) {
						locals[id.Name] = append(locals[id.Name], identifiers(n.Rhs[i])...)
					}
				}
			case *ast.ValueSpec:
				for i, id := range n.Names {
					if n.Type != nil {
						locals[id.Name] = append(locals[id.Name], identifiers(n.Type)...)
					}
					if i < len(n.Values) {
						locals[id.Name] = append(locals[id.Name], identifiers(n.Values[i])...)
					}
				}
			case *ast.CallExpr:
				sel, ok := n.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Run" || len(n.Args) != 2 {
					return true
				}
				if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "suite" {
					return true
				}
				for _, name := range identifiers(n.Args[1]) {
					for _, t := range append([]string{name}, locals[name]...) {
						if !slices.Contains(g.entries[t], fn.Name.Name) {
							g.entries[t] = append(g.entries[t], fn.Name.Name)
						}
					}
				}
			}
			return true
		})
	}
}

// parents lists the tests that run a suite type, also through embedding.
func (g *goSuites) parents(name string) []string {
	list, seen := []string{}, map[string]bool{}
	var visit func(string)
	visit = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		for _, entry := range g.entries[name] {
			if !slices.Contains(list, entry) {
				list = append(list, entry)
			}
		}
		for outer, inner := range g.embeds {
			if slices.Contains(inner, name) {
				visit(outer)
			}
		}
	}
	visit(name)
	slices.Sort(list)
	return list
}

func typeName(e ast.Expr) string {
	if star, ok := e.(*ast.StarExpr); ok {
		e = star.X
	}
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func identifiers(e ast.Expr) []string {
	names := []string{}
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name != "new" {
			names = append(names, id.Name)
		}
		return true
	})
	return names
}

var goOutput = regexp.MustCompile(`(?mi)^\s*//\s*(unordered )?output:`)

// goPlatform explains why this machine leaves a file out of its build, or "".
func goPlatform(name, src string) string {
	build := build.Default
	for i := range 60 {
		build.ReleaseTags = append(build.ReleaseTags, fmt.Sprintf("go1.%d", i))
	}
	for _, flag := range strings.Fields(os.Getenv("GOFLAGS")) {
		if tags, ok := strings.CutPrefix(strings.TrimPrefix(flag, "-"), "-tags="); ok || strings.HasPrefix(flag, "-tags=") {
			if !ok {
				tags = strings.TrimPrefix(flag, "-tags=")
			}
			build.BuildTags = append(build.BuildTags, strings.Split(tags, ",")...)
		}
	}
	build.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(src)), nil }
	if ok, err := build.MatchFile("/", name); ok || err != nil {
		return ""
	}
	return "This file is for another platform or build tag. Set GOFLAGS=-tags=... to include it."
}

// goHelpers is what a test file gives the rest of its package.
func goHelpers(src string) string {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return src
	}
	parts := []string{}
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && isGoTest(fn.Name.Name) {
			continue
		}
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
			continue
		}
		parts = append(parts, bare(src[fset.Position(d.Pos()).Offset:fset.Position(d.End()).Offset], false))
	}
	slices.Sort(parts)
	return strings.Join(parts, "\n")
}

// A method such as func (s *Suite) TestTotal() runs through a suite.
var goMethod = regexp.MustCompile(`(?m)^func \([^)]*\) Test`)

func scanGo(src string, suites *goSuites) ([]found, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	line := func(p token.Pos) int { return fset.Position(p).Line }
	if suites == nil {
		suites = newGoSuites()
		suites.add(file)
	}
	// Cases often sit in a package variable next to the test.
	tables := map[string]span{}
	for _, d := range file.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.VAR {
			for _, spec := range g.Specs {
				v := spec.(*ast.ValueSpec)
				for i, value := range v.Values {
					if literal, ok := value.(*ast.CompositeLit); ok && i < len(v.Names) {
						switch literal.Type.(type) {
						case *ast.ArrayType, *ast.MapType, *ast.Ident:
							if len(literal.Elts) > 0 {
								if _, named := literal.Type.(*ast.Ident); named {
									if _, field := literal.Elts[0].(*ast.KeyValueExpr); field {
										continue // one struct
									}
								}
							}
							tables[v.Names[i].Name] = span{start: line(literal.Pos()), end: line(literal.End())}
						}
					}
				}
			}
		}
	}
	list := []found{}
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || !isGoTest(fn.Name.Name) {
			continue
		}
		f := found{name: fn.Name.Name, start: line(fn.Pos()), end: line(fn.End())}
		ast.Inspect(fn, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if table, ok := tables[id.Name]; ok && !slices.Contains(f.data, table) {
					f.data = append(f.data, table)
				}
			}
			return true
		})
		if strings.HasPrefix(f.name, "Example") && fn.Body != nil &&
			!goOutput.MatchString(src[fset.Position(fn.Body.Pos()).Offset:fset.Position(fn.End()).Offset]) {
			continue // Go only compiles an example without expected output
		}
		if fn.Recv != nil {
			parents := suites.parents(typeName(fn.Recv.List[0].Type))
			if len(parents) == 0 {
				f.lost = true
				list = append(list, f)
			}
			for _, parent := range parents {
				one := f
				one.parent, one.name = parent, parent+"/"+f.name
				list = append(list, one)
			}
			continue
		}
		list = append(list, f)
	}
	return finish(src, list, false), nil
}

// Build errors name the test file that needs something the old code lacks. A
// missing package is sometimes named without the file that imports it.
var (
	goBlame  = regexp.MustCompile(`(?m)^\s*(?:vet: )?(?:\./)?(([^\s/:]+_test\.go):\d+(?::\d+)?: .+)$`)
	goImport = regexp.MustCompile(`(?m)\bimports (\S+): `)
)

type goRunner struct{ program string }

func (goRunner) label() string { return "go test" }

func goSelector(tests []*Test) string {
	names := []string{}
	for _, t := range tests {
		name, _, _ := strings.Cut(t.Name, "/")
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return "^(" + strings.Join(names, "|") + ")$"
}

func (goRunner) command(g *group, tests []*Test) string {
	return "go test -count=1 -run '" + goSelector(tests) + "' ."
}

// Package headings and summaries repeat what the report already says.
var goNoise = regexp.MustCompile(`(?m)^(# .*|FAIL\b.*|package \S+ \(test\)|\S+ imports)$`)

var compileError = regexp.MustCompile(`(?m)^\S*\.go:\d+(:\d+)?: .+$`)

var (
	goLocated = regexp.MustCompile(`^\S+\.go:\d+: `)
	goWrong   = regexp.MustCompile(`(?i)want|expect|got|fail|error|no such|cannot|not equal|mismatch|invalid|unexpected|should`)
)

// goMessage finds the failure among a test's log lines. Go prints both alike.
func goMessage(lines []string) string {
	at := -1
	for i, line := range lines {
		if strings.HasPrefix(line, "panic:") {
			at = i
			break
		}
		if goLocated.MatchString(line) && (at < 0 || goWrong.MatchString(line) || !goWrong.MatchString(lines[at])) {
			at = i
		}
	}
	return firstLines(strings.Join(lines[max(at, 0):], "\n"), 3)
}

func (r goRunner) run(ctx context.Context, s snapshot, g *group, tests []*Test) batch {
	b := r.once(ctx, s, g, tests)
	if b.code == 0 || b.unbuilt || len(tests) == 1 && !b.timedOut {
		return b
	}
	// A panic, log.Fatal or os.Exit ends the whole package. Continue without the
	// tests that were running then, and give each of those its own process.
	held, stopped := b.unfinished, 0
	hung := map[string]bool{}
	note := func(one batch) {
		if one.timedOut {
			stopped++
			for _, id := range one.unfinished {
				hung[id] = true
			}
		}
	}
	note(b)
	left := func(also []string) []*Test {
		return slices.DeleteFunc(slices.Clone(tests), func(t *Test) bool {
			_, done := b.results[t.ID]
			return done || slices.Contains(also, t.ID)
		})
	}
	again := func(list []*Test) batch {
		one := r.once(ctx, s, g, list)
		b.seconds += one.seconds
		note(one)
		for id, o := range one.results {
			b.results[id] = o
		}
		return one
	}
	for rest := left(held); len(rest) > 0 && ctx.Err() == nil && stopped < 3; rest = left(held) {
		one := again(rest)
		held = append(held, one.unfinished...)
		if len(one.results)+len(one.unfinished) == 0 {
			break
		}
	}
	if s.limit > 0 && ctx.Err() == nil {
		for id := range hung {
			b.results[id] = outcome{state: "unclear", reason: fmt.Sprintf("It was still running on the old code after %.0f seconds.", s.limit.Seconds())}
		}
	}
	for _, t := range left(nil) {
		if slices.Contains(held, t.ID) && !hung[t.ID] && ctx.Err() == nil && stopped < 3 {
			again([]*Test{t})
		}
	}
	return b
}

func (r goRunner) once(ctx context.Context, s snapshot, g *group, tests []*Test) batch {
	return timed(func() batch {
		dir := filepath.Join(s.root, filepath.FromSlash(g.dir))
		p := s.run(ctx, dir, environment(s), r.program, "test", "-json", "-count=1", "-run", goSelector(tests), ".")
		return parseGo(p, tests)
	})
}

func parseGo(p processResult, tests []*Test) batch {
	b := batch{results: map[string]outcome{}, code: p.code, problem: p.trouble("go"), timedOut: p.timedOut}
	states, output, started, disagree := map[string]string{}, map[string][]string{}, map[string]bool{}, map[string]bool{}
	var plain strings.Builder
	in := bufio.NewScanner(bytes.NewReader(p.stdout))
	in.Buffer(nil, maxOutput)
	for in.Scan() {
		var e struct{ Action, Test, Output string }
		if json.Unmarshal(in.Bytes(), &e) != nil {
			plain.WriteString(in.Text() + "\n")
			continue
		}
		switch e.Action {
		case "run":
			started[e.Test] = true
		case "pass", "fail", "skip":
			if e.Test != "" {
				// Package m and its external package m_test can share a name.
				disagree[e.Test] = disagree[e.Test] || states[e.Test] != "" && states[e.Test] != e.Action
				states[e.Test] = e.Action
			}
		case "output", "build-output":
			if e.Test == "" {
				plain.WriteString(e.Output)
			} else if text := strings.TrimSpace(e.Output); text != "" && !strings.HasPrefix(text, "===") && !strings.HasPrefix(text, "---") {
				output[e.Test] = append(output[e.Test], text)
			}
		}
	}
	for _, t := range tests {
		state, ok := states[t.Name]
		if !ok {
			if started[t.Name] {
				b.unfinished = append(b.unfinished, t.ID)
				if b.problem == "" {
					b.problem = firstLines("The process ended during "+t.Name+".\n"+strings.Join(output[t.Name], "\n"), 3)
				}
			}
			continue
		}
		o := outcome{state: state}
		if state == "pass" {
			subtests, skipped := 0, 0
			for name, s := range states {
				if strings.HasPrefix(name, t.Name+"/") {
					subtests++
					if s == "skip" {
						skipped++
					}
				}
			}
			if subtests > 0 && subtests == skipped {
				o.state = "skip"
			}
		}
		if state == "fail" {
			lines := output[t.Name]
			names := []string{}
			for name := range output {
				if strings.HasPrefix(name, t.Name+"/") && states[name] == "fail" {
					names = append(names, name)
				}
			}
			slices.Sort(names)
			for _, name := range names {
				lines = append(lines, output[name]...)
			}
			o.message, o.full = goMessage(lines), strings.Join(lines, "\n")
		}
		if disagree[t.Name] {
			o.state, o.reason = "unclear", "Two tests in this folder are called "+t.Name+", and their results differ."
		}
		b.results[t.ID] = o
	}
	if b.problem == "" && len(b.results) < len(tests) {
		text := string(p.stderr) + plain.String()
		m := compileError.FindString(text)
		b.unbuilt = strings.Contains(text, "[build failed]") || strings.Contains(text, "[setup failed]") || m != "" && len(started) == 0
		if m != "" && b.unbuilt {
			b.problem = m
		} else if p.code != 0 {
			b.problem = firstLines(goNoise.ReplaceAllString(text, ""), 1)
		}
		if b.unbuilt {
			b.blamed = map[string]string{}
			for _, m := range goBlame.FindAllStringSubmatch(text, -1) {
				if b.blamed[m[2]] == "" {
					b.blamed[m[2]] = m[1]
				}
			}
			for _, m := range goImport.FindAllStringSubmatch(text, -1) {
				b.unimported = append(b.unimported, m[1])
			}
		}
	}
	return b
}
