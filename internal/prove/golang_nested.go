package prove

import (
	"go/ast"
	"reflect"
	"strconv"
	"strings"
)

// Ordinary field variations can leave a second required pointer nil.
// Generate a small number of complete JSON objects, including promoted
// fields on embedded pointers. Keep name resolution and allocation bounded.
type nestedRecord struct {
	seeds              *goSeeds
	remaining, variant int
	pointer            bool
	visiting           map[ast.Expr]bool
}

func (s *goSeeds) pointerRecords(typ ast.Expr) []any {
	// Avoid constructing candidates for standalone scalar arguments.
	switch x := typ.(type) {
	case *ast.Ident:
		if s.types[x.Name] == nil {
			return nil
		}
	case *ast.StarExpr, *ast.StructType:
	default:
		return nil
	}
	var out []any
	for i := 0; i < 3; i++ {
		rec := nestedRecord{seeds: s, remaining: 48, variant: i, visiting: map[ast.Expr]bool{}}
		v, ok := rec.build(typ, 0)
		obj, record := v.(map[string]any)
		if !ok || !rec.pointer || !record || len(obj) == 0 {
			break
		}
		out = append(out, obj)
	}
	return out
}

func (r *nestedRecord) build(typ ast.Expr, level int) (any, bool) {
	if r.remaining <= 0 || level > 12 || r.visiting[typ] {
		return nil, false
	}
	r.remaining--
	r.visiting[typ] = true
	defer delete(r.visiting, typ)
	switch t := typ.(type) {
	case *ast.StarExpr:
		if level > 0 {
			r.pointer = true
		}
		return r.build(t.X, level+1)
	case *ast.Ident:
		if decl := r.seeds.types[t.Name]; decl != nil {
			return r.build(decl, level+1)
		}
		switch t.Name {
		case "string", "bool", "float32", "float64", "int", "int8", "int16", "int32", "int64", "rune", "byte", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr":
			values := r.seeds.values(t, 0)
			return values[r.variant%len(values)], true
		}
	case *ast.StructType:
		obj := map[string]any{}
		for _, f := range t.Fields.List {
			if r.remaining <= 0 || len(obj) >= 16 {
				break
			}
			names := f.Names
			if len(names) == 0 {
				base := f.Type
				if ptr, ok := base.(*ast.StarExpr); ok {
					base = ptr.X
				}
				id, ok := base.(*ast.Ident)
				if !ok || !id.IsExported() {
					continue
				}
				names = []*ast.Ident{id}
			}
			key := ""
			if f.Tag != nil {
				tag, err := strconv.Unquote(f.Tag.Value)
				if err != nil {
					continue
				}
				var flags string
				key, flags, _ = strings.Cut(reflect.StructTag(tag).Get("json"), ",")
				if key == "-" || strings.Contains(flags, "string") {
					continue
				}
			}
			for _, name := range names {
				if !name.IsExported() {
					continue
				}
				if len(obj) >= 16 || r.remaining <= 0 {
					break
				}
				value, ok := r.build(f.Type, level+1)
				if !ok {
					continue
				}
				if len(f.Names) == 0 && key == "" {
					if fields, ok := value.(map[string]any); ok {
						for k, v := range fields {
							if _, exists := obj[k]; exists {
								return nil, false
							}
							obj[k] = v
						}
						continue
					}
				}
				field := key
				if field == "" {
					field = name.Name
				}
				if _, exists := obj[field]; exists {
					return nil, false
				}
				obj[field] = value
			}
		}
		return obj, len(obj) > 0
	}
	return nil, false
}
