package testcheck

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Go builds a package as a whole, so one test for a new function would keep
// every test beside it from running on the old code.
var (
	goBlame  = regexp.MustCompile(`(?m)^\s*(?:vet: )?(?:\./)?([^\s:]+\.go):(\d+)(?::\d+)?: (.+)$`)
	goImport = regexp.MustCompile(`(?m)\bimports (\S+): |^\S+\.go:\d+:\d+: (?:no required module provides package|cannot find module providing package|package) ([^\s;:]+)|^(\S+): no non-test Go files`)
)

// trim removes the declarations that do not build from the old copy's test
// files until the rest does. A test that used a removed helper stops building
// too and goes the same way, so nothing runs with a different helper.
func (p *plan) trim(ctx context.Context, s snapshot, g *group, tests []*Test, b *batch) {
	run, ok := g.runner.(goRunner)
	if !ok {
		return
	}
	b.tests = map[string]string{}
	if b.files == nil {
		b.files = map[string]string{}
	}
	dir := filepath.Join(s.root, filepath.FromSlash(g.dir))
	blame := func(file, name, why string) {
		for _, t := range tests {
			if t.Path == g.absolute(file) && b.tests[t.ID] == "" && (t.Name == name || strings.HasSuffix(t.Name, "/"+name)) {
				b.tests[t.ID] = file + ":" + why
			}
		}
	}
	special := false
	for range 12 {
		// -e lists every error instead of the first ten.
		r := s.run(ctx, dir, environment(s), run.program, "test", "-count=1", "-vet=off", "-gcflags=-e", "-run", "^$", ".")
		text := string(r.stderr) + string(r.stdout)
		if r.code == 0 || r.timedOut || r.err != nil {
			break
		}
		progress := false
		for _, m := range goImport.FindAllStringSubmatch(text, -1) {
			changed, matters := dropImport(dir, m[1]+m[2]+m[3])
			progress, special = progress || changed, special || matters
		}
		byFile := map[string]map[int]string{}
		for _, m := range goBlame.FindAllStringSubmatch(text, -1) {
			// Helpers in other packages were copied too, and can need new code.
			if !strings.HasSuffix(m[1], "_test.go") && !slices.Contains(p.overlay, g.absolute(filepath.ToSlash(m[1]))) {
				continue
			}
			if byFile[m[1]] == nil {
				byFile[m[1]] = map[int]string{}
			}
			n, _ := strconv.Atoi(m[2])
			if byFile[m[1]][n] == "" {
				byFile[m[1]][n] = m[2] + ": " + m[3]
			}
		}
		for file, errors := range byFile {
			path := filepath.Join(dir, file)
			raw, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			src, removed, parsed := withoutBroken(string(raw), errors)
			if !parsed {
				for _, why := range errors {
					b.files[g.absolute(file)] = file + ":" + why
				}
				progress = os.Remove(path) == nil || progress
				continue
			}
			for name, why := range removed {
				blame(file, name, why)
				special = special || name == "init" || name == "TestMain" || strings.HasPrefix(name, ".")
			}
			if src != string(raw) {
				progress = os.WriteFile(path, []byte(src), 0o600) == nil || progress
			}
		}
		if !progress {
			break
		}
	}
	rest := slices.DeleteFunc(slices.Clone(tests), func(t *Test) bool { return b.files[t.Path]+b.tests[t.ID] != "" })
	if len(rest) == 0 || ctx.Err() != nil {
		return
	}
	last := run.run(ctx, s, g, rest)
	last.scrub(s)
	p.report.record("old", g, rest, last)
	b.results, b.problem, b.timedOut = last.results, last.problem, last.timedOut
	if special {
		for id, o := range b.results {
			o.state, o.reason = "unclear", "The package's test setup needs new code, so this ran without it."
			b.results[id] = o
		}
	}
}

// withoutBroken blanks the declarations that errors point at, by line. Line
// numbers stay the same. It returns the names of removed functions.
func withoutBroken(src string, errors map[int]string) (string, map[string]string, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return src, nil, false
	}
	out, removed := []byte(src), map[string]string{}
	hit := func(n ast.Node) string {
		from, to := fset.Position(n.Pos()).Line, fset.Position(n.End()).Line
		first, why := 0, ""
		for line, text := range errors {
			if from <= line && line <= to && (first == 0 || line < first) {
				first, why = line, text
			}
		}
		return why
	}
	wipe := func(n ast.Node) {
		for i := fset.Position(n.Pos()).Offset; i < fset.Position(n.End()).Offset; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if why := hit(d); why != "" {
				wipe(d)
				removed[d.Name.Name] = why
				// A type that loses a method can still build and act differently.
				if d.Recv != nil && !strings.HasPrefix(d.Name.Name, "Test") {
					removed["."+d.Name.Name] = why
				}
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				why := hit(spec)
				if why == "" {
					continue
				}
				switch s := spec.(type) {
				case *ast.ImportSpec:
					if s.Name != nil && s.Name.Name == "_" {
						removed["._"] = why
					}
				case *ast.ValueSpec:
					if s.Names[0].Name == "_" && s.Type == nil {
						removed["._"] = why
					}
				}
				if !d.Lparen.IsValid() {
					wipe(d)
				} else {
					wipe(spec)
				}
			}
		}
	}
	return string(out), removed, true
}

// dropImport removes a package the old code lacks from every test file here.
// Whatever used it stops building next and is removed in turn.
func dropImport(dir, name string) (changed, special bool) {
	files, _ := filepath.Glob(filepath.Join(dir, "*_test.go"))
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(raw), strconv.Quote(name)) {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "", raw, parser.ImportsOnly)
		if err != nil {
			continue
		}
		errors := map[int]string{}
		for _, spec := range file.Imports {
			if spec.Path.Value == strconv.Quote(name) {
				errors[fset.Position(spec.Pos()).Line] = "missing"
			}
		}
		if src, removed, ok := withoutBroken(string(raw), errors); ok && src != string(raw) {
			changed = os.WriteFile(path, []byte(src), 0o600) == nil || changed
			special = special || removed["._"] != ""
		}
	}
	return changed, special
}
