package prove

import (
	"go/ast"
	"go/token"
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
	var probes []map[string]any
	switch decl := p.types[id.Name].(type) {
	case *ast.StructType:
		if !p.opaqueResult(id.Name) {
			return inputs
		}
		for _, d := range p.decls {
			method := d.fn
			if method == nil || method == fn || !method.Name.IsExported() || !strings.HasPrefix(goName(method), id.Name+".") {
				continue
			}
			if n == 1 && s.http && method.Name.Name == "ServeHTTP" && s.handler(method.Type) {
				if _, needsPointer := method.Recv.List[0].Type.(*ast.StarExpr); !needsPointer || pointer {
					probes = append(probes, map[string]any{"$serve": "/"}, map[string]any{"$serve": "/a?x=1"})
				}
			} else if p.getterField(method, nil) {
				probes = append(probes, map[string]any{"$read": method.Name.Name})
			}
			if len(probes) >= 4 {
				break
			}
		}
	case *ast.InterfaceType:
		if pointer {
			return inputs
		}
		probes = p.interfaceReads(fn, decl)
	}
	if len(probes) == 0 {
		return inputs
	}
	var configured []Input
	for _, in := range inputs {
		if in.Source != "generated" && in.Source != "test" || in.Kwargs["$serve"] != nil {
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

func (p *goPackage) opaqueResult(name string) bool {
	st, ok := p.types[name].(*ast.StructType)
	if !ok || len(st.Fields.List) == 0 {
		return false
	}
	for _, field := range st.Fields.List {
		// Embedded fields may promote public data. Keep the ordinary
		// projection and probe the public getter independently.
		for _, id := range field.Names {
			if id.IsExported() {
				return false
			}
		}
	}
	return p.funcs[name+".MarshalJSON"] == nil && p.funcs[name+".MarshalText"] == nil
}

// Only infer an interface read when every non-nil return is a concrete
// composite literal with the same statically checked getter. Do not call
// an arbitrary implementation merely because its signature matches.
func (p *goPackage) interfaceReads(fn *ast.FuncDecl, iface *ast.InterfaceType) []map[string]any {
	types := p.returnedStructs(fn)
	if len(types) == 0 {
		return nil
	}
	for name := range types {
		if !p.opaqueResult(name) {
			return nil
		}
	}
	var probes []map[string]any
methods:
	for _, m := range iface.Methods.List {
		if len(m.Names) != 1 || !m.Names[0].IsExported() {
			continue
		}
		name := m.Names[0].Name
		for typ := range types {
			d := p.funcs[typ+"."+name]
			if d == nil || d.fn == fn || !p.getterField(d.fn, nil) {
				continue methods
			}
		}
		probes = append(probes, map[string]any{"$read": name})
		if len(probes) == 4 {
			break
		}
	}
	return probes
}

func (p *goPackage) returnedStructs(fn *ast.FuncDecl) map[string]bool {
	types := map[string]bool{}
	known := true
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if len(stmt.Results) == 0 {
				known = false
				return false
			}
			x := ast.Unparen(stmt.Results[0])
			if id, ok := x.(*ast.Ident); ok && id.Name == "nil" && id.Obj == nil {
				return false
			}
			if addr, ok := x.(*ast.UnaryExpr); ok && addr.Op == token.AND {
				x = ast.Unparen(addr.X)
			}
			lit, ok := x.(*ast.CompositeLit)
			if !ok {
				known = false
				return false
			}
			id, ok := lit.Type.(*ast.Ident)
			if !ok || p.types[id.Name] == nil {
				known = false
				return false
			}
			types[id.Name] = true
			return false
		}
		return known
	})
	if !known || len(types) == 0 || len(types) > 8 {
		return nil
	}
	return types
}

// Recognize single-expression reads of receiver fields, including sizes,
// predicates and arithmetic. No arbitrary calls, indexing or channel reads.
// A method observer must depend on a field the changed method touches.
func (p *goPackage) getterField(fn *ast.FuncDecl, fields map[string]bool) bool {
	if fn.Body == nil || fn.Type.Params.NumFields() != 0 || fn.Type.Results.NumFields() != 1 ||
		len(fn.Body.List) != 1 || len(fn.Recv.List[0].Names) != 1 {
		return false
	}
	stmt, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(stmt.Results) != 1 {
		return false
	}
	obj := fn.Recv.List[0].Names[0].Obj
	found := false
	var check func(ast.Expr, int) bool
	check = func(expr ast.Expr, depth int) bool {
		if depth > 8 {
			return false
		}
		switch e := ast.Unparen(expr).(type) {
		case *ast.SelectorExpr:
			id, ok := ast.Unparen(e.X).(*ast.Ident)
			if !ok || id.Obj == nil || id.Obj != obj {
				return false
			}
			found = found || fields == nil || fields[e.Sel.Name]
			return true
		case *ast.BasicLit:
			return true
		case *ast.Ident:
			return e.Obj == nil && (e.Name == "nil" || e.Name == "true" || e.Name == "false")
		case *ast.UnaryExpr:
			switch e.Op {
			case token.ADD, token.SUB, token.NOT, token.XOR:
				return check(e.X, depth+1)
			}
		case *ast.BinaryExpr:
			return check(e.X, depth+1) && check(e.Y, depth+1)
		case *ast.CallExpr:
			id, ok := e.Fun.(*ast.Ident)
			if !ok || id.Obj != nil || len(e.Args) != 1 || (id.Name != "len" && id.Name != "cap") {
				return false
			}
			for global := range p.objects {
				if global.Name == id.Name {
					return false
				}
			}
			return check(e.Args[0], depth+1)
		}
		return false
	}
	return check(stmt.Results[0], 0) && found
}

// Validate against the declared method set before running the factory.
// An interface's dynamic type can have additional methods that the caller
// couldn't reach through the declared result.
const goProbeRead = `
func ciKitReadResult(ft ciReflect.Type, data ciJSON.RawMessage) func(ciReflect.Value) ciReflect.Value {
	var name string
	withError := ft.NumOut() == 2 && ft.Out(1) == ciReflect.TypeOf((*error)(nil)).Elem()
	if ft.NumOut() != 1 && !withError || ciJSON.Unmarshal(data, &name) != nil || name == "" || len(name) > 128 {
		return nil
	}
	t := ft.Out(0)
	if t.Kind() != ciReflect.Struct && t.Kind() != ciReflect.Interface && (t.Kind() != ciReflect.Ptr || t.Elem().Kind() != ciReflect.Struct) {
		return nil
	}
	method, ok := t.MethodByName(name)
	address := !ok && t.Kind() == ciReflect.Struct
	if address {
		method, ok = ciReflect.PointerTo(t).MethodByName(name)
	}
	// An interface method's reflected signature excludes its receiver.
	arity := 1
	if t.Kind() == ciReflect.Interface {
		arity = 0
	}
	if !ok || method.PkgPath != "" || method.Type.NumIn() != arity || method.Type.NumOut() != 1 {
		return nil
	}
	return func(value ciReflect.Value) ciReflect.Value {
		if value.Kind() == ciReflect.Interface {
			if value.IsNil() {
				return ciReflect.Value{}
			}
			value = value.Elem()
		}
		switch value.Kind() {
		case ciReflect.Ptr, ciReflect.Chan, ciReflect.Func, ciReflect.Map, ciReflect.Slice:
			if value.IsNil() {
				return ciReflect.Value{}
			}
		}
		if address {
			// Assign the result to an addressable local, like v := f(); v.Get().
			ptr := ciReflect.New(value.Type())
			ptr.Elem().Set(value)
			value = ptr
		}
		v := ciKitResult(value.MethodByName(name).Call(nil)[0])
		return ciReflect.ValueOf(map[string]interface{}{"method": name, "value": v})
	}
}

`
