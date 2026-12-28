package testcheck

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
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

// goSuites maps each testify suite type to the test that runs it.
func goSuites(file *ast.File) map[string]string {
	suites := map[string]string{}
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && isGoTest(fn.Name.Name) && fn.Body != nil {
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" && len(call.Args) == 2 {
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "suite" {
						ast.Inspect(call.Args[1], func(n ast.Node) bool {
							if id, ok := n.(*ast.Ident); ok && id.Name != "new" {
								suites[id.Name] = fn.Name.Name
							}
							return true
						})
					}
				}
				return true
			})
		}
	}
	return suites
}

// A method such as func (s *Suite) TestTotal() runs through a suite.
var goMethod = regexp.MustCompile(`(?m)^func \([^)]*\) Test`)

func scanGo(src string, others map[string]string) ([]found, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	line := func(p token.Pos) int { return fset.Position(p).Line }
	suites := goSuites(file)
	for name, entry := range others {
		if suites[name] == "" {
			suites[name] = entry
		}
	}
	list := []found{}
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || !isGoTest(fn.Name.Name) {
			continue
		}
		f := found{name: fn.Name.Name, start: line(fn.Pos()), end: line(fn.End())}
		if fn.Recv != nil {
			t := fn.Recv.List[0].Type
			if star, ok := t.(*ast.StarExpr); ok {
				t = star.X
			}
			id, ok := t.(*ast.Ident)
			if !ok || suites[id.Name] == "" {
				continue
			}
			f.parent = suites[id.Name]
			f.name = f.parent + "/" + f.name
		}
		list = append(list, f)
	}
	return finish(src, list), nil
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

func (r goRunner) run(ctx context.Context, s snapshot, g *group, tests []*Test) batch {
	b := r.once(ctx, s, g, tests)
	if b.code == 0 || b.unbuilt || len(tests) == 1 {
		return b
	}
	// A panic, log.Fatal or os.Exit ends the whole package. Continue without the
	// tests that were running then, and give each of those its own process.
	held := b.unfinished
	left := func(also []string) []*Test {
		return slices.DeleteFunc(slices.Clone(tests), func(t *Test) bool {
			_, done := b.results[t.ID]
			return done || slices.Contains(also, t.ID)
		})
	}
	again := func(list []*Test) batch {
		one := r.once(ctx, s, g, list)
		b.seconds += one.seconds
		for id, o := range one.results {
			b.results[id] = o
		}
		return one
	}
	for rest := left(held); len(rest) > 0 && ctx.Err() == nil; rest = left(held) {
		one := again(rest)
		held = append(held, one.unfinished...)
		if len(one.results)+len(one.unfinished) == 0 {
			break
		}
	}
	for _, t := range left(nil) {
		if slices.Contains(held, t.ID) && ctx.Err() == nil {
			again([]*Test{t})
		}
	}
	return b
}

func (r goRunner) once(ctx context.Context, s snapshot, g *group, tests []*Test) batch {
	return timed(func() batch {
		dir := filepath.Join(s.root, filepath.FromSlash(g.dir))
		p := execute(ctx, dir, environment(s.repo.root, s.root), r.program, "test", "-json", "-count=1", "-run", goSelector(tests), ".")
		return parseGo(p, tests)
	})
}

func parseGo(p processResult, tests []*Test) batch {
	b := batch{results: map[string]outcome{}, code: p.code, problem: p.trouble("go")}
	states, output, started := map[string]string{}, map[string][]string{}, map[string]bool{}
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
			o.message = firstLines(strings.Join(lines, "\n"), 3)
		}
		b.results[t.ID] = o
	}
	if b.problem == "" && len(b.results) < len(tests) {
		text := string(p.stderr) + plain.String()
		b.unbuilt = strings.Contains(text, "[build failed]") || strings.Contains(text, "[setup failed]")
		if m := compileError.FindString(text); m != "" {
			b.problem, b.unbuilt = m, true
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
