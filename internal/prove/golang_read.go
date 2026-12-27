package prove

import (
	"go/ast"
	"strings"
)

// Some factories return a concrete type whose state cannot be compared
// as JSON. Exercise public read methods instead of inspecting private fields.
// Keep the original calls, including test examples, with their provenance.
func (p *goPackage) resultInputs(s goSeeds, fn *ast.FuncDecl, inputs []Input) []Input {
	n := fn.Type.Results.NumFields()
	if n == 2 && len(fn.Type.Results.List) == 2 {
		errType, ok := fn.Type.Results.List[1].Type.(*ast.Ident)
		if !ok || errType.Name != "error" {
			return inputs
		}
	} else if n != 1 || len(inputs) == 0 {
		return inputs
	}
	t := ast.Unparen(fn.Type.Results.List[0].Type)
	ptr, pointer := t.(*ast.StarExpr)
	if pointer {
		t = ast.Unparen(ptr.X)
	}
	id, ok := t.(*ast.Ident)
	if !ok {
		return inputs
	}
	st, ok := p.types[id.Name].(*ast.StructType)
	if !ok || len(st.Fields.List) == 0 {
		return inputs
	}
	for _, field := range st.Fields.List {
		// Embedded fields may promote public data. Keep the ordinary
		// projection and probe the public getter independently.
		if len(field.Names) == 0 {
			continue
		}
		for _, name := range field.Names {
			if name.IsExported() {
				return inputs
			}
		}
	}
	if p.funcs[id.Name+".MarshalJSON"] != nil || p.funcs[id.Name+".MarshalText"] != nil {
		return inputs
	}
	var probes []map[string]any
	for _, d := range p.decls {
		method := d.fn
		if method == nil || method == fn || !method.Name.IsExported() || !strings.HasPrefix(goName(method), id.Name+".") {
			continue
		}
		if _, needsPointer := method.Recv.List[0].Type.(*ast.StarExpr); needsPointer && !pointer {
			continue
		}
		if n == 1 && s.http && method.Name.Name == "ServeHTTP" && s.handler(method.Type) {
			probes = append(probes, map[string]any{"$serve": "/"}, map[string]any{"$serve": "/a?x=1"})
		} else if simpleResultGetter(method) {
			probes = append(probes, map[string]any{"$read": method.Name.Name})
		}
		if len(probes) >= 4 {
			break
		}
	}
	if len(probes) == 0 {
		return inputs
	}
	var configured []Input
	for _, in := range inputs {
		if in.Source != "generated" && in.Source != "test" {
			continue
		}
		for _, probe := range probes {
			kwargs := map[string]any{}
			for k, v := range in.Kwargs {
				kwargs[k] = v
			}
			for k, v := range probe {
				kwargs[k] = v
			}
			call := in
			call.Typed, call.Kwargs, call.Source = true, kwargs, "generated"
			configured = append(configured, call)
			if len(configured) >= 48 {
				return goInterleave(inputs, configured)
			}
		}
	}
	return goInterleave(inputs, configured)
}

func simpleResultGetter(fn *ast.FuncDecl) bool {
	if fn.Type.Params.NumFields() != 0 || fn.Type.Results.NumFields() != 1 ||
		len(fn.Body.List) != 1 || len(fn.Recv.List[0].Names) != 1 {
		return false
	}
	stmt, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(stmt.Results) != 1 {
		return false
	}
	sel, ok := ast.Unparen(stmt.Results[0]).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	obj, ok := sel.X.(*ast.Ident)
	return ok && obj.Obj != nil && obj.Obj == fn.Recv.List[0].Names[0].Obj
}
