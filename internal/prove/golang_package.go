package prove

import (
	"context"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Index one package per snapshot. Discovery and probe compilation must use
// the same source set, including build constraints and excluding TestMain.
type goPackage struct {
	usesRegexp bool
	httpNames  map[string]bool
	name       string
	fs         *token.FileSet
	files      []string
	testFiles  []string
	decls      []*goDecl
	funcs      map[string]*goDecl
	types      map[string]ast.Expr
	formats    map[ast.Expr]string
	constants  map[string]ast.Expr
	objects    map[*ast.Object]bool
	callers    map[string][]*goDecl
	tests      map[string][]Input
	writers    map[string][]string
	streams    map[string]map[string]string
	sinks      map[string]map[string]string
	recorders  goRecorders
}

type goDecl struct {
	path  string
	node  ast.Node
	names []string
	fn    *ast.FuncDecl
}

func readGoPackage(ctx context.Context, dir string) (*goPackage, error) {
	c, _ := ctx.Value(goCacheKey{}).(*goCache)
	if c != nil {
		c.mu.Lock()
		p := c.packages[dir]
		c.mu.Unlock()
		if p != nil {
			return p, nil
		}
	}
	platform := build.Default
	if _, ok := ctx.Value(sandboxKey{}).(containers); ok {
		platform.GOOS = "linux"
		platform.CgoEnabled = false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	p := &goPackage{
		fs:        token.NewFileSet(),
		funcs:     map[string]*goDecl{},
		types:     map[string]ast.Expr{},
		formats:   map[ast.Expr]string{},
		constants: map[string]ast.Expr{},
		objects:   map[*ast.Object]bool{},
		callers:   map[string][]*goDecl{},
		writers:   map[string][]string{},
		streams:   map[string]map[string]string{},
		sinks:     map[string]map[string]string{},
	}
	globals := map[string]*ast.Object{}
	imports := map[string]map[string]string{}
	budget := int64(16 << 20)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := entry.Name()
		if strings.HasSuffix(name, "_test.go") {
			p.testFiles = append(p.testFiles, name)
			continue
		}
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".go") {
			continue
		}
		ok, err := platform.MatchFile(dir, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		budget -= info.Size()
		if budget < 0 {
			return nil, fmt.Errorf("go: package too large for discovery")
		}
		tree, err := parser.ParseFile(p.fs, filepath.Join(dir, name), nil, 0)
		if err != nil {
			return nil, err
		}
		if !platform.CgoEnabled && importsC(tree) {
			continue
		}
		if p.name != "" && tree.Name.Name != p.name {
			return nil, fmt.Errorf("go: mixed packages")
		}
		p.name = tree.Name.Name
		imports[name] = map[string]string{}
		for _, imp := range tree.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == "regexp" {
				p.usesRegexp = true
			}
			if path != "io" && path != "strings" && path != "bytes" && path != "net/http" && path != "time" && path != "net" && path != "reflect" {
				continue
			}
			key := strings.TrimPrefix(path, "net/")
			if imp.Name != nil {
				key = imp.Name.Name
			}
			imports[name][key] = path
			if path == "net/http" {
				if p.httpNames == nil {
					p.httpNames = map[string]bool{}
				}
				p.httpNames[key] = true
			}
		}
		for name, obj := range tree.Scope.Objects {
			globals[name] = obj
			p.objects[obj] = true
		}
		p.files = append(p.files, "./"+name)
		for _, decl := range tree.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				n := goName(d)
				key := d.Name.Name
				if d.Recv != nil {
					key = "." + key
				}
				entry := &goDecl{name, d, []string{key}, d}
				p.decls = append(p.decls, entry)
				if n != "" {
					p.funcs[n] = entry
					if receiver := goWriterConstructor(tree, d); receiver != "" {
						p.writers[receiver] = append(p.writers[receiver], n)
					}
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					var names []string
					switch s := spec.(type) {
					case *ast.ValueSpec:
						for i, id := range s.Names {
							if d.Tok == token.CONST && i < len(s.Values) {
								p.constants[id.Name] = s.Values[i]
							}
							names = append(names, id.Name)
						}
					case *ast.TypeSpec:
						p.types[s.Name.Name] = s.Type
						if fields := goStreamFields(imports[name], s); len(fields) > 0 {
							p.streams[s.Name.Name] = fields
						}
						names = []string{s.Name.Name}
					default:
						continue
					}
					p.decls = append(p.decls, &goDecl{name, spec, names, nil})
				}
			}
		}
	}
	p.recorders = p.interfaceRecorders(imports, globals)
	seeds := goSeeds{types: p.types}
	for _, d := range p.decls {
		if spec, ok := d.node.(*ast.TypeSpec); ok && len(p.streams[spec.Name.Name]) == 0 {
			if fields := seeds.goDiagnosticFields(spec); len(fields) > 0 {
				p.sinks[spec.Name.Name] = fields
			}
		}
		p.indexUses(d, imports[d.path])
		if d.fn != nil {
			d.names = append(d.names, goPackageWrites(d.fn, globals)...)
		}
	}
	if c != nil {
		c.mu.Lock()
		c.packages[dir] = p
		c.mu.Unlock()
	}
	return p, nil
}

func importsC(f *ast.File) bool {
	for _, spec := range f.Imports {
		if spec.Path.Value == `"C"` {
			return true
		}
	}
	return false
}

// Recognize only New…(io.Writer) *T in the method's own package. Resolve
// the io qualifier in this file so an unrelated Writer cannot opt in.
func goWriterConstructor(file *ast.File, fn *ast.FuncDecl) string {
	if fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "New") ||
		fn.Type.Params.NumFields() != 1 || fn.Type.Results.NumFields() != 1 {
		return ""
	}
	ptr, ok := fn.Type.Results.List[0].Type.(*ast.StarExpr)
	if !ok {
		return ""
	}
	receiver, ok := ptr.X.(*ast.Ident)
	if !ok {
		return ""
	}
	arg, ok := fn.Type.Params.List[0].Type.(*ast.SelectorExpr)
	if !ok || arg.Sel.Name != "Writer" {
		return ""
	}
	q, ok := arg.X.(*ast.Ident)
	if !ok {
		return ""
	}
	for _, imp := range file.Imports {
		if path, _ := strconv.Unquote(imp.Path.Value); path == "io" &&
			(imp.Name == nil && q.Name == "io" || imp.Name != nil && imp.Name.Name == q.Name) {
			return receiver.Name
		}
	}
	return ""
}

// Only follow same-package names. Local variables shadow package declarations.
// A selector call is a candidate method edge, not proof of its receiver type.
func (p *goPackage) indexUses(d *goDecl, imports map[string]string) {
	seen := map[string]bool{}
	add := func(name string) {
		if !seen[name] && name != "_" {
			p.callers[name] = append(p.callers[name], d)
			seen[name] = true
		}
	}
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			// A discarded function literal cannot invoke its body. Keep
			// immediate calls and closures that escape through other names.
			if len(x.Lhs) == 1 && len(x.Rhs) == 1 {
				id, _ := x.Lhs[0].(*ast.Ident)
				_, literal := ast.Unparen(x.Rhs[0]).(*ast.FuncLit)
				if id != nil && id.Name == "_" && literal {
					return false
				}
			}
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok {
				if id.Obj != nil {
					add("." + x.Sel.Name)
				} else if path := imports[id.Name]; path == "net" || path == "time" || path == "reflect" {
					// Imported aliases are file-local. A shadowed variable or
					// a look-alike selector cannot authorize a fixture.
					switch key := path + "." + x.Sel.Name; key {
					case "net.IP", "net.ParseIP", "time.Duration", "time.ParseDuration", "reflect.Value", "reflect.Type":
						p.formats[x] = key
					}
				}
			}
			// cfg.limit depends on cfg. Visiting the whole selector would
			// also falsely connect an unrelated package-level limit.
			ast.Inspect(x.X, visit)
			return false
		case *ast.Ident:
			if x.Obj == nil || p.objects[x.Obj] {
				add(x.Name)
			}
		}
		return true
	}
	ast.Inspect(d.node, visit)
}

func goTargets(ctx context.Context, root, path string, lines []int) ([]Target, error) {
	if strings.HasSuffix(path, "_test.go") {
		return nil, nil
	}
	dir := filepath.Dir(filepath.Join(root, path))
	p, err := readGoPackage(ctx, dir)
	if err != nil {
		return nil, err
	}
	// Physical lines ignore //line directives. Start with the direct edits and
	// prefer their nearest callers, even across files.
	var frontier []*goDecl
	seen := map[*goDecl]bool{}
	for _, d := range p.decls {
		if d.path != filepath.Base(path) {
			continue
		}
		start, end := p.fs.PositionFor(d.node.Pos(), false).Line, p.fs.PositionFor(d.node.End(), false).Line
		if i := sort.SearchInts(lines, start); i < len(lines) && lines[i] <= end {
			frontier = append(frontier, d)
			seen[d] = true
		}
	}
	if len(frontier) == 0 {
		return nil, nil
	}
	if p.tests == nil {
		p.tests = p.goTestInputs(dir, goExampleImport(ctx, root, dir))
	}
	var targets []Target
	var seeds goSeeds
	seeds.types = p.types
	seeds.formats = p.formats
	seeds.recorders = p.recorders
	seeds.httpNames = p.httpNames
	seeds.http = len(p.httpNames) > 0
	seeds.constants = p.constants
	for _, d := range frontier {
		// Prioritize changed literals over incidental strings elsewhere in
		// a large initializer. Pass them through to public parser callers.
		ast.Inspect(d.node, func(n ast.Node) bool {
			if len(seeds.editedStrings) >= 8 {
				return false
			}
			lit, ok := n.(*ast.BasicLit)
			if !ok || (lit.Kind != token.STRING && lit.Kind != token.CHAR) || len(lit.Value) > 64 {
				return true
			}
			line := p.fs.PositionFor(lit.Pos(), false).Line
			if i := sort.SearchInts(lines, line); i < len(lines) && lines[i] == line {
				if v, e := strconv.Unquote(lit.Value); e == nil && len(v) > 0 {
					seeds.editedStrings = append(seeds.editedStrings, v)
				}
			}
			return true
		})
		if d.fn == nil {
			ast.Inspect(d.node, seeds.collect)
		}
	}
	if p.usesRegexp {
		seeds.patterns = goPatternSubjects(seeds.editedStrings)
	}
	edited := frontier
	indirect := 0
	for depth := 0; depth <= 3 && len(frontier) > 0; depth++ {
		var next []*goDecl
		// The edit may be in a helper called by a state, including at
		// the last search depth. Try the producer before spending all
		// caller slots on individual transitions. Keep direct edits first.
		var producers []*goDecl
		for _, producer := range p.stateProducers(frontier) {
			if !seen[producer] {
				seen[producer] = true
				producers = append(producers, producer)
			}
		}
		if depth == 0 {
			next = producers
		} else {
			frontier = append(producers, frontier...)
		}
		for _, d := range frontier {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if d.fn != nil && goName(d.fn) != "" {
				targets = append(targets, p.goTarget(seeds, path, d))
				if depth > 0 {
					indirect++
					if indirect == 24 {
						return targets, nil
					}
				}
			}
			for _, name := range d.names {
				for _, caller := range p.callers[name] {
					if !seen[caller] {
						next = append(next, caller)
						seen[caller] = true
					}
				}
			}
		}
		if depth == 0 {
			// Propagate the edited helper's branch boundaries to callers
			// whose parameters flow into that helper.
			for _, d := range frontier {
				if d.fn != nil && d.fn.Body != nil {
					ast.Inspect(d.fn.Body, seeds.collect)
				}
			}
		}
		frontier = next
	}
	for _, d := range p.deeperGoCallers(edited, targets, 24-indirect) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		targets = append(targets, p.goTarget(seeds, path, d))
	}
	return targets, nil
}

func (p *goPackage) goTarget(seeds goSeeds, path string, d *goDecl) Target {
	name := goName(d.fn)
	targetPath := filepath.ToSlash(filepath.Join(filepath.Dir(path), d.path))
	var extra []Input
	plain := seeds
	plain.textExtra = &extra
	inputs := goInputs(plain, d.fn, p.tests[name])
	if receiver, _, method := strings.Cut(name, "."); method {
		if len(p.writers[receiver]) != 0 {
			inputs = goWriterInputs(seeds, d.fn, p.writers[receiver], inputs)
		} else {
			inputs = p.constructedInputs(seeds, d.fn, receiver, inputs)
			if fields := p.goReceiverFields(receiver); len(fields) > 0 {
				inputs = goStreamInputs(seeds, d.fn, fields, inputs)
			}
		}
	}
	inputs = seeds.serveInputs(d.fn, inputs)
	if len(inputs) < 96 && len(extra) > 0 {
		extra = seeds.serveInputs(d.fn, extra)
		inputs = append(inputs, extra[:min(96-len(inputs), len(extra))]...)
	}
	inputs = seeds.channelInputs(d.fn, inputs)
	inputs = p.resultInputs(seeds, d.fn, inputs)
	return Target{Path: targetPath, Name: name, Inputs: inputs}
}

// Package data often reaches readers via caches populated by init or an
// initialization helper. Only track writes to explicitly declared package
// variables. Local shadowing must not create unrelated targets.
func goPackageWrites(fn *ast.FuncDecl, globals map[string]*ast.Object) []string {
	if fn.Body == nil || len(globals) == 0 {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			for _, expr := range stmt.Lhs {
				for {
					switch e := expr.(type) {
					case *ast.IndexExpr:
						expr = e.X
						continue
					case *ast.SelectorExpr:
						expr = e.X
						continue
					case *ast.Ident:
						obj := globals[e.Name]
						if obj != nil && obj.Kind == ast.Var && (e.Obj == obj || e.Obj == nil) && !seen[e.Name] {
							names = append(names, e.Name)
							seen[e.Name] = true
						}
					}
					break
				}
			}
		}
		return true
	})
	return names
}
