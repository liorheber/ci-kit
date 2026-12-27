package prove

import (
	"go/ast"
	"go/token"
	"reflect"
	"strconv"
	"strings"
)

// Expand only local option structs. The ordinary seed generator can then
// spend its depth budget on fields rather than following type aliases.
func (p *goPackage) goOptions(t ast.Expr) ast.Expr {
	ptr, pointer := t.(*ast.StarExpr)
	if pointer {
		t = ptr.X
	}
	name, ok := t.(*ast.Ident)
	if !ok {
		return nil
	}
	if _, ok := p.types[name.Name].(*ast.StructType); !ok {
		return nil
	}
	budget := 24
	fields := p.goOptionFields(name, 0, &budget)
	if fields == nil {
		return nil
	}
	if pointer {
		return &ast.StarExpr{X: fields}
	}
	return fields
}

func (p *goPackage) goOptionFields(name *ast.Ident, depth int, budget *int) ast.Expr {
	for i := 0; i < 5; i++ {
		for _, method := range []string{"MarshalJSON", "UnmarshalJSON", "MarshalText", "UnmarshalText"} {
			if p.funcs[name.Name+"."+method] != nil {
				return nil
			}
		}
		switch base := p.types[name.Name].(type) {
		case nil:
			if p.constructorInput(name, 0, false) {
				return name
			}
			return nil
		case *ast.Ident:
			name = base
		case *ast.StructType:
			n := base.Fields.NumFields()
			if depth >= 3 || n == 0 || n > 12 || n > *budget {
				return nil
			}
			*budget -= n
			fields := &ast.FieldList{}
			seen := map[string]bool{}
			for _, f := range base.Fields.List {
				id, ok := f.Type.(*ast.Ident)
				if !ok || len(f.Names) == 0 {
					return nil
				}
				var tag string
				if f.Tag != nil {
					raw, err := strconv.Unquote(f.Tag.Value)
					if err != nil {
						return nil
					}
					tag = reflect.StructTag(raw).Get("json")
				}
				key, flags, _ := strings.Cut(tag, ",")
				if key == "-" || flags != "" && flags != "omitempty" && flags != "omitzero" {
					return nil
				}
				for _, field := range f.Names {
					if !field.IsExported() || seen[field.Name] || key != "" && seen[key] {
						return nil
					}
					seen[field.Name] = true
					if key != "" {
						seen[key] = true
					}
					child := p.goOptionFields(id, depth+1, budget)
					if child == nil {
						return nil
					}
					fields.List = append(fields.List, &ast.Field{Names: []*ast.Ident{field}, Type: child, Tag: f.Tag})
				}
			}
			return &ast.StructType{Fields: fields}
		default:
			return nil
		}
	}
	return nil
}

// An address expression is reproducible only for an immediate local
// literal of the pointer parameter's exact type. Never dereference a
// variable or evaluate an expression from a test.
func (p *goPackage) goOptionArguments(factory, qualifier string, args []ast.Expr) ([]ast.Expr, bool) {
	values := append([]ast.Expr(nil), args...)
	i := 0
	for _, field := range p.funcs[factory].fn.Type.Params.List {
		t := field.Type
		ptr, pointer := t.(*ast.StarExpr)
		if pointer {
			t = ptr.X
		}
		id, local := t.(*ast.Ident)
		if !local {
			i += max(1, len(field.Names))
			continue
		}
		if _, options := p.types[id.Name].(*ast.StructType); !options {
			i += max(1, len(field.Names))
			continue
		}
		for k := 0; k < max(1, len(field.Names)) && i < len(values); k++ {
			arg := ast.Unparen(values[i])
			i++
			if pointer {
				if ident, ok := arg.(*ast.Ident); ok && ident.Obj == nil && ident.Name == "nil" {
					continue
				}
				addr, ok := arg.(*ast.UnaryExpr)
				if !ok || addr.Op != token.AND {
					return nil, false
				}
				arg = ast.Unparen(addr.X)
			}
			name, lit := goReceiverLiteral(arg, qualifier)
			if id.Name != name || arg != lit {
				return nil, false
			}
			values[i-1] = lit
		}
	}
	return values, true
}
