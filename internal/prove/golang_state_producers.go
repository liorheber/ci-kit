package prove

import (
	"go/ast"
	"go/token"
	"strings"
)

// A state loop invokes method values, so the lexical caller of the edited
// method can be many transitions away from the function returning the
// output channel. Collapse those transitions into one discovery edge. Only
// the producer is scheduled, never credit its states with a comparison.
func (p *goPackage) stateProducers(edited []*goDecl) []*goDecl {
	var queue []string
	receivers := map[string]bool{}
	for _, d := range edited {
		if receiver, ok := p.stateReceiver(d.fn); ok {
			receivers[receiver] = true
			queue = append(queue, goName(d.fn))
		}
	}
	if len(queue) == 0 {
		return nil
	}
	// Follow only bound methods on this receiver, with the exact recursive
	// return type. Bare selector names would conflate unrelated machines.
	parents := map[string][]string{}
	for _, d := range p.decls {
		receiver, ok := p.stateReceiver(d.fn)
		if !ok || !receivers[receiver] {
			continue
		}
		fn := d.fn
		obj := fn.Recv.List[0].Names[0].Obj
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if _, nested := n.(*ast.FuncLit); nested {
				return false
			}
			ret, ok := n.(*ast.ReturnStmt)
			if !ok || len(ret.Results) != 1 {
				return true
			}
			x := ast.Unparen(ret.Results[0])
			if c, ok := x.(*ast.CallExpr); ok && len(c.Args) == 0 {
				x = ast.Unparen(c.Fun)
			}
			key := goBoundSelector(receiver, obj, x)
			if next := p.funcs[key]; next != nil && namedGoResult(next.fn.Type) == namedGoResult(fn.Type) {
				parents[key] = append(parents[key], goName(fn))
			}
			return false
		})
	}
	// Visit each reachable method once, even for cyclic transitions.
	reaches := map[string]bool{}
	for len(queue) > 0 {
		key := queue[0]
		queue = queue[1:]
		if !reaches[key] {
			reaches[key] = true
			queue = append(queue, parents[key]...)
		}
	}
	drivers := map[string]string{}
	for _, d := range p.decls {
		fn := d.fn
		if fn == nil || fn.Recv == nil || fn.Body == nil || fn.Type.Params.NumFields() != 0 || fn.Type.Results.NumFields() != 0 || len(fn.Recv.List[0].Names) != 1 {
			continue
		}
		key := goName(fn)
		receiver, _, _ := strings.Cut(key, ".")
		if receivers[receiver] && goStateLoop(fn, receiver, reaches) {
			if channel := closedGoField(fn); channel != "" {
				drivers[key] = channel
			}
		}
	}
	if len(drivers) == 0 {
		return nil
	}
	var producers []*goDecl
	seeds := goSeeds{types: p.types}
	for _, d := range p.decls {
		fn := d.fn
		if fn == nil || fn.Recv != nil || goName(fn) == "" || fn.Type.Results.NumFields() != 1 {
			continue
		}
		ch, ok := seeds.callbackType(fn.Type.Results.List[0].Type).(*ast.ChanType)
		if ok && ch.Dir&ast.RECV != 0 && p.startsGoDriver(fn, drivers) {
			producers = append(producers, d)
		}
	}
	return producers
}

func namedGoResult(fn *ast.FuncType) string {
	if fn.Results.NumFields() == 1 {
		if n, ok := ast.Unparen(fn.Results.List[0].Type).(*ast.Ident); ok {
			return n.Name
		}
	}
	return ""
}

func (p *goPackage) stateReceiver(fn *ast.FuncDecl) (string, bool) {
	if fn == nil || fn.Body == nil || fn.Recv == nil || fn.Type.Params.NumFields() != 0 || len(fn.Recv.List[0].Names) != 1 {
		return "", false
	}
	name := namedGoResult(fn.Type)
	state, ok := p.types[name].(*ast.FuncType)
	if !ok || state.Params.NumFields() != 0 || namedGoResult(state) != name {
		return "", false
	}
	receiver, _, ok := strings.Cut(goName(fn), ".")
	return receiver, ok
}

func goBoundSelector(receiver string, obj *ast.Object, x ast.Expr) string {
	if sel, ok := ast.Unparen(x).(*ast.SelectorExpr); ok {
		if id, ok := ast.Unparen(sel.X).(*ast.Ident); ok && obj != nil && id.Obj == obj {
			return receiver + "." + sel.Sel.Name
		}
	}
	return ""
}

// Require the same local variable in the initializer and state = state().
// Both the post clause and a direct loop-body assignment are conventional.
func goStateLoop(fn *ast.FuncDecl, receiver string, reaches map[string]bool) bool {
	obj := fn.Recv.List[0].Names[0].Obj
	for i, stmt := range fn.Body.List {
		loop, ok := stmt.(*ast.ForStmt)
		if !ok {
			continue
		}
		init := loop.Init
		if init == nil && i > 0 {
			init = fn.Body.List[i-1]
		}
		decl, ok := init.(*ast.AssignStmt)
		if !ok || decl.Tok != token.DEFINE || len(decl.Lhs) != 1 || len(decl.Rhs) != 1 ||
			!reaches[goBoundSelector(receiver, obj, decl.Rhs[0])] {
			continue
		}
		state, ok := decl.Lhs[0].(*ast.Ident)
		if !ok || state.Obj == nil {
			continue
		}
		step := func(stmt ast.Stmt) bool {
			a, ok := stmt.(*ast.AssignStmt)
			if !ok || a.Tok != token.ASSIGN || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
				return false
			}
			dest, ok := a.Lhs[0].(*ast.Ident)
			if !ok || dest.Obj != state.Obj {
				return false
			}
			c, ok := a.Rhs[0].(*ast.CallExpr)
			if !ok || len(c.Args) != 0 {
				return false
			}
			callee, ok := c.Fun.(*ast.Ident)
			return ok && callee.Obj == state.Obj
		}
		if step(loop.Post) {
			return true
		}
		for _, inner := range loop.Body.List {
			if step(inner) {
				return true
			}
		}
	}
	return false
}

// Require the driver to close the exact receiver field being returned.
func closedGoField(fn *ast.FuncDecl) string {
	var field string
	for _, stmt := range fn.Body.List {
		var call *ast.CallExpr
		switch x := stmt.(type) {
		case *ast.DeferStmt:
			call = x.Call
		case *ast.ExprStmt:
			call, _ = x.X.(*ast.CallExpr)
		}
		if call == nil || len(call.Args) != 1 {
			continue
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok || id.Obj != nil || id.Name != "close" {
			continue
		}
		key := goBoundSelector("", fn.Recv.List[0].Names[0].Obj, call.Args[0])
		if key != "" {
			if field != "" && field != key {
				return ""
			}
			field = key
		}
	}
	return field
}

// Confirm the goroutine and the returned field reference the same local
// struct instance. Do not infer the concrete type from a factory or interface.
func (p *goPackage) startsGoDriver(fn *ast.FuncDecl, drivers map[string]string) bool {
	var active *ast.Object
	var channel string
	for _, stmt := range fn.Body.List {
		if active != nil {
			r, ok := stmt.(*ast.ReturnStmt)
			return ok && len(r.Results) == 1 && goBoundSelector("", active, r.Results[0]) == channel
		}
		g, ok := stmt.(*ast.GoStmt)
		if !ok || len(g.Call.Args) != 0 {
			continue
		}
		sel, ok := g.Call.Fun.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Obj == nil {
			continue
		}
		decl, ok := id.Obj.Decl.(*ast.AssignStmt)
		if !ok || decl.Tok != token.DEFINE || len(decl.Lhs) != 1 || len(decl.Rhs) != 1 {
			continue
		}
		x := ast.Unparen(decl.Rhs[0])
		if addr, ok := x.(*ast.UnaryExpr); ok && addr.Op == token.AND {
			x = ast.Unparen(addr.X)
		}
		lit, ok := x.(*ast.CompositeLit)
		if !ok {
			continue
		}
		typ, ok := lit.Type.(*ast.Ident)
		if ok && (typ.Obj == nil || p.objects[typ.Obj]) {
			if channel = drivers[typ.Name+"."+sel.Sel.Name]; channel != "" {
				active = id.Obj
			}
		}
	}
	return false
}
