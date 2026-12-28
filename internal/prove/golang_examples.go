package prove

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Use literal arguments in sibling tests as examples. Don't run
// the tests, inspect assertions, or try to evaluate arbitrary expressions.
func (p *goPackage) goTestInputs(dir, importPath string) map[string][]Input {
	pkg := p.name
	samples := make(map[string][]Input)
	files, _ := os.ReadDir(dir)
	budget := int64(2 << 20)
	count := 0
	seen := map[string]bool{}
	factories := map[string]goExampleFactory{}
	for _, file := range files {
		if count >= 64 || budget <= 0 {
			break
		}
		if !file.Type().IsRegular() || !strings.HasSuffix(file.Name(), "_test.go") {
			continue
		}
		info, err := file.Info()
		if err != nil || info.Size() > budget {
			continue
		}
		count++
		budget -= info.Size()
		tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, file.Name()), nil, 0)
		if err != nil || (tree.Name.Name != pkg && tree.Name.Name != pkg+"_test") {
			continue
		}
		qualifier := ""
		if tree.Name.Name != pkg {
			qualifier = goExampleQualifier(tree, pkg, importPath)
			if qualifier == "" {
				continue
			}
		}
		// Include a local scalar bound once before use. Avoid stale values
		// after reassignment, address-taking or mutation.
		bindings := map[*ast.Object]ast.Expr{}
		invalid := map[*ast.Object]bool{}
		ranges := map[*ast.Object]ast.Expr{}
		ast.Inspect(tree, func(node ast.Node) bool {
			mark := func(x ast.Expr) {
				switch v := x.(type) {
				case *ast.SelectorExpr:
					x = v.X
				case *ast.IndexExpr:
					x = v.X
				}
				if id, ok := x.(*ast.Ident); ok {
					invalid[id.Obj] = true
				}
			}
			switch n := node.(type) {
			case *ast.AssignStmt:
				for i, x := range n.Lhs {
					if id, ok := x.(*ast.Ident); ok && id.Obj != nil && id.Obj.Decl == n && n.Tok == token.DEFINE && len(n.Lhs) == len(n.Rhs) {
						bindings[id.Obj] = n.Rhs[i]
					} else {
						mark(x)
					}
				}
			case *ast.ValueSpec:
				if len(n.Names) == len(n.Values) {
					for i, id := range n.Names {
						if id.Obj != nil {
							bindings[id.Obj] = n.Values[i]
						}
					}
				}
			case *ast.IncDecStmt:
				mark(n.X)
			case *ast.UnaryExpr:
				if n.Op == token.AND {
					mark(n.X)
				}
			case *ast.RangeStmt:
				mark(n.Key)
				if id, ok := n.Value.(*ast.Ident); ok && id.Obj != nil && n.Tok == token.DEFINE {
					ranges[id.Obj] = n.X
				} else {
					mark(n.Value)
				}
			}
			return true
		})
		ast.Inspect(tree, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || call.Ellipsis.IsValid() || call.End()-call.Pos() > 8192 {
				return true
			}
			name := goExampleFunction(call.Fun, qualifier)
			args := call.Args
			var ctor *ast.CallExpr
			var factory string
			if sel, ok := call.Fun.(*ast.SelectorExpr); name == "" && ok {
				if qualifier != "" && !sel.Sel.IsExported() {
					return true
				}
				if recv, literal := goReceiverLiteral(sel.X, qualifier); recv != "" {
					name = recv + "." + sel.Sel.Name
					args = append([]ast.Expr{literal}, args...)
				} else if setup, ok := ast.Unparen(sel.X).(*ast.CallExpr); ok && !setup.Ellipsis.IsValid() {
					factory = goExampleFunction(setup.Fun, qualifier)
					binding, found := factories[factory]
					if !found {
						binding = p.goExampleFactory(factory)
						factories[factory] = binding
					}
					name = binding.method(p, sel.Sel.Name, len(setup.Args), len(args))
					if name == "" {
						return true
					}
					setupArgs, valid := p.goOptionArguments(factory, qualifier, setup.Args)
					if !valid {
						return true
					}
					ctor = setup
					// Resolve one combined row. Constructor and method arguments
					// from a table must come from the same iteration.
					args = append(setupArgs, args...)
				}
			}
			if name == "" || len(samples[name]) >= 24 {
				return true
			}
			lookup := func(expr ast.Expr) ast.Expr {
				if id, ok := expr.(*ast.Ident); ok && id.Obj != nil && !invalid[id.Obj] {
					if init := bindings[id.Obj]; init != nil && init.End() < call.Pos() {
						return init
					}
				}
				return expr
			}
			for _, args := range goExampleRows(args, lookup, ranges, invalid) {
				in := Input{Args: args, Source: "test"}
				if ctor != nil {
					n := len(ctor.Args)
					in.Args = append([]any{args[:n:n]}, args[n:]...)
					in.Kwargs = map[string]any{"$new": factory}
				}
				key := name + encode(in)
				if !seen[key] && len(samples[name]) < 24 {
					samples[name] = append(samples[name], in)
					seen[key] = true
				}
			}
			return true
		})
	}
	return samples
}

// Only immediate receivers have no intervening mutations to reconstruct.
func goReceiverLiteral(expr ast.Expr, qualifier string) (string, *ast.CompositeLit) {
	expr = ast.Unparen(expr)
	if addr, ok := expr.(*ast.UnaryExpr); ok && addr.Op == token.AND {
		expr = ast.Unparen(addr.X)
	}
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return "", nil
	}
	switch typ := lit.Type.(type) {
	case *ast.Ident:
		if qualifier == "" && typ.Obj == nil {
			return typ.Name, lit
		}
	case *ast.SelectorExpr:
		if id, ok := typ.X.(*ast.Ident); ok && id.Name == qualifier && id.Obj == nil && typ.Sel.IsExported() {
			return typ.Sel.Name, lit
		}
	}
	return "", nil
}

func goLiteral(expr ast.Expr) (any, bool) {
	if expr.End()-expr.Pos() > 8192 {
		return nil, false
	}
	switch v := expr.(type) {
	case *ast.CompositeLit:
		switch v.Type.(type) {
		case *ast.Ident, *ast.SelectorExpr, *ast.MapType:
			if len(v.Elts) > 32 {
				return nil, false
			}
			fields := map[string]any{}
			for _, e := range v.Elts {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					return nil, false
				}
				var key string
				if _, isMap := v.Type.(*ast.MapType); isMap {
					raw, ok := goLiteral(kv.Key)
					if !ok {
						return nil, false
					}
					key, ok = raw.(string)
					if !ok {
						return nil, false
					}
				} else {
					id, ok := kv.Key.(*ast.Ident)
					if !ok || !id.IsExported() {
						return nil, false
					}
					key = id.Name
				}
				value, ok := goLiteral(kv.Value)
				if !ok {
					return nil, false
				}
				fields[key] = value
			}
			return fields, true
		}
		if _, ok := v.Type.(*ast.ArrayType); !ok || len(v.Elts) > 128 {
			return nil, false
		}
		values := make([]any, 0, len(v.Elts))
		for _, x := range v.Elts {
			item, ok := goLiteral(x)
			if !ok {
				return nil, false
			}
			values = append(values, item)
		}
		return values, true
	case *ast.CallExpr:
		if typ, ok := v.Fun.(*ast.ArrayType); ok && typ.Len == nil && len(v.Args) == 1 {
			if id, ok := typ.Elt.(*ast.Ident); ok && id.Name == "byte" {
				val, ok := goLiteral(v.Args[0])
				if str, isString := val.(string); ok && isString {
					return []byte(str), true
				}
			}
		}
	}

	if ident, ok := expr.(*ast.Ident); ok && ident.Obj == nil {
		switch ident.Name {
		case "true", "false":
			return ident.Name == "true", true
		case "nil":
			return nil, true
		}
	}
	sign := ""
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.SUB {
		expr = unary.X
		sign = "-"
	}
	if lit, ok := expr.(*ast.BasicLit); ok {
		switch lit.Kind {
		case token.STRING:
			s, err := strconv.Unquote(lit.Value)
			return s, err == nil && sign == ""
		case token.CHAR:
			r, _, _, err := strconv.UnquoteChar(strings.TrimPrefix(lit.Value, "'"), '\'')
			return int64(r), err == nil && sign == ""
		case token.INT:
			i, err := strconv.ParseInt(sign+lit.Value, 0, 64)
			return i, err == nil
		case token.FLOAT:
			f, err := strconv.ParseFloat(sign+lit.Value, 64)
			return f, err == nil
		}
	}
	return nil, false
}

// Resolve direct literal calls or calls using one table's range variable.
// Project only the fields passed to the call. Other columns, including
// expected outputs, never become example arguments.
func goExampleRows(expressions []ast.Expr, lookup func(ast.Expr) ast.Expr, ranges map[*ast.Object]ast.Expr, invalid map[*ast.Object]bool) [][]any {
	args := make([]any, len(expressions))
	var table *ast.CompositeLit
	var row *ast.Object
	columns := map[int]string{}
	for i, expr := range expressions {
		expr = lookup(expr)
		if v, ok := goLiteral(expr); ok {
			args[i] = v
			continue
		}
		col := ""
		if sel, ok := expr.(*ast.SelectorExpr); ok {
			expr = sel.X
			col = sel.Sel.Name
		}
		id, ok := expr.(*ast.Ident)
		if !ok || id.Obj == nil || invalid[id.Obj] || ranges[id.Obj] == nil || row != nil && row != id.Obj {
			return nil
		}
		row = id.Obj
		table, ok = lookup(ranges[row]).(*ast.CompositeLit)
		if !ok || table.End()-table.Pos() > 65536 {
			return nil
		}
		columns[i] = col
	}
	if table == nil {
		return [][]any{args}
	}
	array, ok := table.Type.(*ast.ArrayType)
	if !ok {
		return nil
	}
	indexes := map[string]int{}
	if st, ok := array.Elt.(*ast.StructType); ok {
		i := 0
		for _, field := range st.Fields.List {
			for _, name := range field.Names {
				indexes[name.Name] = i
				i++
			}
		}
	}
	var result [][]any
rows:
	for _, entry := range table.Elts[:min(len(table.Elts), 24)] {
		values := append([]any{}, args...)
		for i, col := range columns {
			expr := entry
			if col != "" {
				literal, ok := entry.(*ast.CompositeLit)
				if !ok || len(literal.Elts) == 0 {
					continue rows
				}
				if _, keyed := literal.Elts[0].(*ast.KeyValueExpr); keyed {
					expr = nil
					for _, field := range literal.Elts {
						if kv, ok := field.(*ast.KeyValueExpr); ok {
							if key, ok := kv.Key.(*ast.Ident); ok && key.Name == col {
								expr = kv.Value
								break
							}
						}
					}
					if expr == nil {
						continue rows
					}
				} else {
					j, ok := indexes[col]
					if !ok || j >= len(literal.Elts) {
						continue rows
					}
					expr = literal.Elts[j]
				}
			}
			v, ok := goLiteral(expr)
			if !ok {
				continue rows
			}
			values[i] = v
		}
		result = append(result, values)
	}
	return result
}
