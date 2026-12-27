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

// Use literal calls in existing same-package tests as examples. Don't run
// the tests, inspect assertions, or try to evaluate arbitrary expressions.
func goTestInputs(dir, pkg string) map[string][]Input {
	samples := make(map[string][]Input)
	files, _ := os.ReadDir(dir)
	budget := int64(2 << 20)
	count := 0
	seen := map[string]bool{}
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
		if err != nil || tree.Name.Name != pkg {
			continue
		}
		// Include a local scalar bound once before use. Avoid stale values
		// after reassignment, address-taking or mutation.
		bindings := map[*ast.Object]ast.Expr{}
		invalid := map[*ast.Object]bool{}
		ast.Inspect(tree, func(node ast.Node) bool {
			mark := func(x ast.Expr) {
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
				mark(n.Value)
			}
			return true
		})
		ast.Inspect(tree, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || call.Ellipsis.IsValid() || call.End()-call.Pos() > 8192 {
				return true
			}
			fn, ok := call.Fun.(*ast.Ident)
			if !ok || fn.Obj != nil || len(samples[fn.Name]) >= 24 {
				return true
			}
			args := make([]any, len(call.Args))
			for i, expr := range call.Args {
				if id, ok := expr.(*ast.Ident); ok && id.Obj != nil && !invalid[id.Obj] {
					if init := bindings[id.Obj]; init != nil && init.End() < call.Pos() && init.End()-init.Pos() <= 8192 {
						expr = init
					}
				}
				arg, ok := goLiteral(expr)
				if !ok {
					return true
				}
				args[i] = arg
			}
			key := fn.Name + encode(args)
			if !seen[key] {
				samples[fn.Name] = append(samples[fn.Name], Input{Args: args, Source: "test"})
				seen[key] = true
			}
			return true
		})
	}
	return samples
}

func goLiteral(expr ast.Expr) (any, bool) {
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
