package prove

import (
	"context"
	"go/ast"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// An external test can import a different package with exactly the same
// name. Resolve only the import path of this snapshot's package.
func goExampleImport(ctx context.Context, root, dir string) string {
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	if layout, ok := ctx.Value(goLayoutKey{}).(goLayout); ok && layout.prefix != "" {
		return filepath.ToSlash(filepath.Join(layout.prefix, rel))
	}
	for base := dir; ; base = filepath.Dir(base) {
		file := filepath.Join(base, "go.mod")
		info, err := os.Lstat(file)
		if os.IsNotExist(err) && base != filepath.Clean(root) && base != filepath.Dir(base) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return ""
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return ""
		}
		for _, line := range strings.Split(string(data), "\n") {
			line, _, _ = strings.Cut(line, "//")
			fields := strings.Fields(line)
			if len(fields) != 2 || fields[0] != "module" {
				continue
			}
			module := fields[1]
			if unquoted, err := strconv.Unquote(module); err == nil {
				module = unquoted
			}
			sub, err := filepath.Rel(base, dir)
			if err != nil || module == "" || validatePrefix(module) != nil {
				return ""
			}
			return filepath.ToSlash(filepath.Join(module, sub))
		}
		return ""
	}
}

func goExampleQualifier(tree *ast.File, pkg, path string) string {
	if path == "" {
		return ""
	}
	for _, imp := range tree.Imports {
		if name, err := strconv.Unquote(imp.Path.Value); err == nil && name == path {
			if imp.Name == nil {
				return pkg
			}
			if imp.Name.Name != "_" && imp.Name.Name != "." {
				return imp.Name.Name
			}
		}
	}
	return ""
}

func goExampleFunction(expr ast.Expr, qualifier string) string {
	switch x := ast.Unparen(expr).(type) {
	case *ast.Ident:
		if qualifier == "" && x.Obj == nil {
			return x.Name
		}
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok && id.Obj == nil && id.Name == qualifier && x.Sel.IsExported() {
			return x.Sel.Name
		}
	}
	return ""
}

// Match the actual constructor and return type, never the method name
// alone. The probe rechecks the constructor signature on both revisions.
type goExampleFactory struct {
	receiver string
	pointer  bool
	arity    int
	methods  map[string]bool
}

func (p *goPackage) goExampleFactory(factory string) goExampleFactory {
	if !strings.HasPrefix(factory, "New") && !(strings.HasPrefix(factory, "new") && ast.IsExported(factory[3:])) {
		return goExampleFactory{}
	}
	d := p.funcs[factory]
	if d == nil || d.fn.Type.Results.NumFields() != 1 {
		return goExampleFactory{}
	}
	result := d.fn.Type.Results.List[0].Type
	ptr, pointer := result.(*ast.StarExpr)
	if pointer {
		result = ptr.X
	}
	id, ok := result.(*ast.Ident)
	if !ok {
		return goExampleFactory{}
	}
	receiver := id.Name
	params := p.constructorParams(d.fn, receiver, true)
	if params == nil {
		return goExampleFactory{}
	}
	binding := goExampleFactory{receiver: receiver, pointer: pointer, arity: params.NumFields()}
	if iface, ok := p.types[receiver].(*ast.InterfaceType); ok {
		// Resolve the implementation once per factory, even for a large
		// table of test calls. The runtime rechecks its actual type.
		types := p.returnedStructs(d.fn)
		if pointer || len(types) != 1 {
			return goExampleFactory{}
		}
		for concrete := range types {
			binding.receiver = concrete
		}
		binding.pointer = true
		binding.methods = map[string]bool{}
		for _, field := range iface.Methods.List {
			if len(field.Names) == 1 && field.Names[0].IsExported() {
				binding.methods[field.Names[0].Name] = true
			}
		}
	}
	return binding
}

func (f goExampleFactory) method(p *goPackage, method string, initArgs, args int) string {
	if f.receiver == "" || f.arity != initArgs || (f.methods != nil && !f.methods[method]) {
		return ""
	}
	name := f.receiver + "." + method
	m := p.funcs[name]
	if m == nil {
		return ""
	}
	if _, needsAddress := m.fn.Recv.List[0].Type.(*ast.StarExpr); needsAddress && !f.pointer {
		return ""
	}
	fields := m.fn.Type.Params
	if n := len(fields.List); n > 0 {
		if _, variadic := fields.List[n-1].Type.(*ast.Ellipsis); variadic && args >= fields.NumFields()-1 {
			return name
		}
	}
	if fields.NumFields() != args {
		return ""
	}
	return name
}
