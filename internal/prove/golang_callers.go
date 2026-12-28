package prove

import (
	"go/ast"
	"go/token"
	"strings"
)

// Use spare indirect slots for public callers behind otherwise opaque
// receivers. The ordinary search includes candidate selector matches.
// Follow only statically bound calls here, starting at the actual edits.
func (p *goPackage) deeperGoCallers(edited []*goDecl, existing []Target, spare int) []*goDecl {
	const maxDepth, maxVisited, maxExtra = 8, 128, 4
	limit := min(spare, maxExtra)
	if limit <= 0 {
		return nil
	}
	scheduled := map[string]bool{}
	for _, t := range existing {
		scheduled[t.Name] = true
	}
	visited := map[*goDecl]bool{}
	var work []*goDecl
	for _, d := range edited {
		if d.fn == nil || goName(d.fn) == "" {
			continue
		}
		if _, state := p.stateReceiver(d.fn); state {
			continue
		}
		work = append(work, d)
		visited[d] = true
		if len(work) == maxVisited {
			return nil
		}
	}
	if len(work) == 0 {
		return nil
	}

	// A package-scoped factory can already exercise the private receiver.
	// Avoid spending the extra budget following those call chains.
	blocked := map[string]bool{}
	canFollow := func(name string) bool {
		if _, seen := blocked[name]; !seen {
			blocked[name] = p.unconfiguredGoReceiver(name)
		}
		return blocked[name]
	}
	var extra []*goDecl
	// Cache statically resolved calls so a wide fan-in or shared method
	// name cannot make us inspect a large function body repeatedly.
	calls := map[*goDecl]map[string]bool{}
	for depth := 1; depth <= maxDepth && len(work) > 0; depth++ {
		var next []*goDecl
		for _, d := range work {
			for _, caller := range p.callers[d.names[0]] {
				if visited[caller] || caller.fn == nil || goName(caller.fn) == "" {
					continue
				}
				fn := caller.fn
				if len(visited) >= maxVisited {
					return extra
				}
				if calls[caller] == nil {
					if len(calls) >= maxVisited {
						return extra
					}
					calls[caller] = p.goBoundCalls(fn)
				}
				if !calls[caller][goName(d.fn)] {
					continue
				}
				visited[caller] = true
				if _, state := p.stateReceiver(fn); state {
					continue
				}
				name := goName(fn)
				recv, _, method := strings.Cut(name, ".")
				if method && len(p.tests[name]) == 0 && canFollow(recv) {
					next = append(next, caller)
					continue
				}
				if depth > 3 && !scheduled[name] && fn.Name.IsExported() && (!method || ast.IsExported(recv)) {
					extra = append(extra, caller)
					if len(extra) == limit {
						return extra
					}
				}
			}
		}
		work = next
	}
	return extra
}

func (p *goPackage) unconfiguredGoReceiver(name string) bool {
	st, ok := p.types[name].(*ast.StructType)
	if !ok || len(p.writers[name]) != 0 || len(p.streams[name]) != 0 {
		return false
	}
	hidden := len(st.Fields.List) == 0
	for _, field := range st.Fields.List {
		for _, id := range field.Names {
			if !id.IsExported() && id.Name != "_" {
				hidden = true
			}
		}
	}
	if !hidden {
		return false
	}
	for _, d := range p.decls {
		if d.fn == nil || d.fn.Recv != nil {
			continue
		}
		key := d.fn.Name.Name
		if (strings.HasPrefix(key, "New") || strings.HasPrefix(key, "new") && ast.IsExported(key[3:])) && p.goConstructorParams(d.fn, name) != nil {
			return false
		}
	}
	return true
}

// A later caller may bind a concrete receiver under a local name even
// though invoking that receiver directly with JSON would leave state nil.
func (p *goPackage) goBoundCalls(fn *ast.FuncDecl) map[string]bool {
	bound := map[string]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if _, nested := n.(*ast.FuncLit); nested {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var name string
		switch f := ast.Unparen(call.Fun).(type) {
		case *ast.Ident:
			if f.Obj == nil || p.objects[f.Obj] {
				name = f.Name
			}
		case *ast.SelectorExpr:
			if id, ok := ast.Unparen(f.X).(*ast.Ident); ok {
				if recv := p.declaredGoReceiver(id); recv != "" {
					name = recv + "." + f.Sel.Name
				}
			}
		}
		if p.funcs[name] != nil {
			bound[name] = true
		}
		return true
	})
	return bound
}

// Only use explicit concrete types or a literal introducing a single local.
// Short declarations that reuse an earlier variable, arbitrary factory
// results and interface dispatch do not establish a receiver type here.
func (p *goPackage) declaredGoReceiver(id *ast.Ident) string {
	if id.Obj == nil || id.Obj.Kind != ast.Var {
		return ""
	}
	var typ, init ast.Expr
	switch d := id.Obj.Decl.(type) {
	case *ast.Field:
		typ = d.Type
	case *ast.ValueSpec:
		typ = d.Type
		if typ == nil && len(d.Values) == 1 && len(d.Names) == 1 {
			init = d.Values[0]
		}
	case *ast.AssignStmt:
		if d.Tok == token.DEFINE && len(d.Lhs) == 1 && len(d.Rhs) == 1 {
			init = d.Rhs[0]
		}
	}
	if init != nil {
		x := ast.Unparen(init)
		if addr, ok := x.(*ast.UnaryExpr); ok && addr.Op == token.AND {
			x = ast.Unparen(addr.X)
		}
		if lit, ok := x.(*ast.CompositeLit); ok {
			typ = lit.Type
		}
	}
	if typ == nil {
		return ""
	}
	typ = ast.Unparen(typ)
	if ptr, ok := typ.(*ast.StarExpr); ok {
		typ = ast.Unparen(ptr.X)
	}
	name, ok := typ.(*ast.Ident)
	if !ok || (name.Obj != nil && !p.objects[name.Obj]) {
		return ""
	}
	return name.Name
}
