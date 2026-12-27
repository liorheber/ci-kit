package prove

import (
	"go/ast"
	"strings"
)

// A zero JSON receiver cannot populate private fields. Try a conventional
// constructor, keeping the constructor arguments in the receiver slot. The
// probe validates the signature independently on both revisions and replay.
func (p *goPackage) constructedInputs(seeds goSeeds, fn *ast.FuncDecl, receiver string, plain []Input) []Input {
	if _, ok := fn.Recv.List[0].Type.(*ast.StarExpr); !ok {
		return plain
	}
	st, ok := p.types[receiver].(*ast.StructType)
	if !ok {
		return plain
	}
	private := false
	for _, field := range st.Fields.List {
		for _, id := range field.Names {
			if !id.IsExported() && id.Name != "_" {
				private = true
			}
		}
	}
	if !private {
		return plain
	}
	for _, key := range []string{"New" + receiver, "New"} {
		d := p.funcs[key]
		if d == nil {
			continue
		}
		params := goConstructorParams(d.fn, receiver)
		if params == nil {
			continue
		}
		kwargs := map[string]any{"$new": key}
		if observer := p.goObserver(fn, receiver); observer != "" {
			kwargs["$observe"] = observer
		} else if fn.Type.Results.NumFields() == 0 {
			// There may be no public way to see what this mutation did.
			return plain
		}

		// Use the ordinary boundary and pair generator for both sets of
		// parameters, including thresholds in the constructor body.
		ast.Inspect(d.fn.Body, seeds.collect)
		method := *fn
		method.Recv = params
		n := method.Recv.NumFields()
		calls := goInputs(seeds, &method, nil)
		for i, in := range calls {
			calls[i].Args = append([]any{in.Args[:n:n]}, in.Args[n:]...)
			calls[i].Kwargs = kwargs
		}
		return goInterleave(plain, calls)
	}
	return plain
}

func goConstructorParams(fn *ast.FuncDecl, receiver string) *ast.FieldList {
	if fn.Recv != nil || fn.Type.Results.NumFields() < 1 || fn.Type.Results.NumFields() > 2 {
		return nil
	}
	ptr, ok := fn.Type.Results.List[0].Type.(*ast.StarExpr)
	if !ok {
		return nil
	}
	id, ok := ptr.X.(*ast.Ident)
	if !ok || id.Name != receiver {
		return nil
	}
	if fn.Type.Results.NumFields() == 2 {
		last, ok := fn.Type.Results.List[len(fn.Type.Results.List)-1].Type.(*ast.Ident)
		if !ok || last.Name != "error" {
			return nil
		}
	}
	// Use the default options for New(opts ...Option); do not invent
	// callbacks, option values or an explicit nil variadic element.
	fixed := *fn.Type.Params
	if n := len(fixed.List); n > 0 {
		if _, ok := fixed.List[n-1].Type.(*ast.Ellipsis); ok {
			fixed.List = fixed.List[:n-1]
		}
	}
	if fixed.NumFields() > 4 {
		return nil
	}
	for _, field := range fixed.List {
		id, ok := field.Type.(*ast.Ident)
		if !ok {
			return nil
		}
		switch id.Name {
		case "bool", "string", "float32", "float64", "int", "int8", "int16", "int32", "int64", "rune", "byte", "uint", "uint8", "uint16", "uint32", "uint64":
		default:
			return nil
		}
	}
	return &fixed
}

// Only generate a follow-up for a simple public getter of a field the
// target touches. Never inspect the private field itself at runtime.
func (p *goPackage) goObserver(fn *ast.FuncDecl, receiver string) string {
	if len(fn.Recv.List[0].Names) == 0 {
		return ""
	}
	obj := fn.Recv.List[0].Names[0].Obj
	fields := map[string]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && !sel.Sel.IsExported() {
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == obj {
				fields[sel.Sel.Name] = true
			}
		}
		return true
	})
	for _, d := range p.decls {
		get := d.fn
		if get == nil || get == fn || !get.Name.IsExported() || !strings.HasPrefix(goName(get), receiver+".") ||
			get.Type.Params.NumFields() != 0 || get.Type.Results.NumFields() != 1 || len(get.Body.List) != 1 || len(get.Recv.List[0].Names) == 0 {
			continue
		}
		stmt, ok := get.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(stmt.Results) != 1 {
			continue
		}
		sel, ok := stmt.Results[0].(*ast.SelectorExpr)
		if !ok || !fields[sel.Sel.Name] {
			continue
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Obj == get.Recv.List[0].Names[0].Obj {
			return get.Name.Name
		}
	}
	return ""
}
