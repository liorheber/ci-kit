package prove

import (
	"encoding/json"
	"go/ast"
	"go/token"
	"reflect"
	"strconv"
	"strings"
)

// Prefer literals used in the function and their immediate neighbors. The
// same input is always supplied to both revisions, including method receivers.
func goInputs(file *ast.File, fn *ast.FuncDecl, tests []Input) []Input {
	seeds := goSeeds{types: map[string]ast.Expr{}}
	for _, decl := range file.Decls {
		if group, ok := decl.(*ast.GenDecl); ok && group.Tok == token.TYPE {
			for _, spec := range group.Specs {
				typ := spec.(*ast.TypeSpec)
				seeds.types[typ.Name.Name] = typ.Type
			}
		}
	}
	ast.Inspect(fn.Body, seeds.collect)
	var choices [][]any
	variadic := false
	for _, params := range []*ast.FieldList{fn.Recv, fn.Type.Params} {
		if params == nil {
			continue
		}
		for _, field := range params.List {
			typ := field.Type
			if ellipsis, ok := typ.(*ast.Ellipsis); ok {
				variadic = true
				typ = ellipsis.Elt
			}
			values := seeds.values(typ, 0)
			for i := 0; i < max(1, len(field.Names)); i++ {
				choices = append(choices, values)
			}
		}
	}
	seen := map[string]bool{}
	inputs := tests
	for _, test := range tests {
		seen[encode(test.Args)] = true
	}
	add := func(args []any) {
		data, err := json.Marshal(args)
		if err != nil || len(data) > 8192 || seen[string(data)] || len(inputs) >= 96 {
			return
		}
		seen[string(data)] = true
		inputs = append(inputs, Input{Args: args, Source: "generated"})
	}
	base := make([]any, len(choices))
	width := 0
	for i, vs := range choices {
		width = max(width, len(vs))
		base[i] = vs[0]
	}
	add(base)
	if variadic {
		add(base[:len(base)-1])
		add(append(base[:len(base):len(base)], base[len(base)-1]))
	}
	// Equal arguments exercise tie conditions. Vary each parameter alone as
	// well, then fill the remaining budget with pairs.
	for j := 1; j < width && len(inputs) < 96; j++ {
		row := make([]any, len(base))
		for i, vs := range choices {
			row[i] = vs[j%len(vs)]
			if j < len(vs) {
				args := append([]any{}, base...)
				args[i] = vs[j]
				add(args)
			}
		}
		add(row)
	}
	for i, left := range choices {
		for j := i + 1; j < len(choices) && len(inputs) < 96; j++ {
			for _, v := range left[1:] {
				for _, w := range choices[j][1:] {
					args := append([]any{}, base...)
					args[i], args[j] = v, w
					add(args)
					if len(inputs) >= 96 {
						return inputs
					}
				}
			}
		}
	}
	return inputs
}

type goSeeds struct {
	types   map[string]ast.Expr
	numbers []int
	strings []string
	floats  []float64
}

func (s *goSeeds) collect(node ast.Node) bool {
	sign := 1
	if unary, ok := node.(*ast.UnaryExpr); ok && unary.Op == token.SUB {
		if _, ok := unary.X.(*ast.BasicLit); ok {
			sign = -1
			node = unary.X
		}
	}
	lit, ok := node.(*ast.BasicLit)
	if !ok || len(lit.Value) > 256 {
		return true
	}
	switch lit.Kind {
	case token.INT:
		if i, err := strconv.ParseInt(lit.Value, 0, 32); err == nil && i <= 65536 && len(s.numbers) < 48 {
			v := sign * int(i)
			s.numbers = append(s.numbers, v, v-1, v+1)
		}
	case token.FLOAT:
		if x, err := strconv.ParseFloat(lit.Value, 64); err == nil && len(s.floats) < 16 {
			s.floats = append(s.floats, float64(sign)*x)
		}
	case token.STRING, token.CHAR:
		if v, err := strconv.Unquote(lit.Value); err == nil && len(s.strings) < 16 {
			s.strings = append(s.strings, v, v+"a", "a"+v)
			if lit.Kind == token.CHAR && len(s.numbers) < 48 {
				s.numbers = append(s.numbers, int([]rune(v)[0]))
			}
		}
	}
	return false
}

func (s *goSeeds) values(typ ast.Expr, depth int) []any {
	if depth > 4 {
		return []any{nil}
	}
	switch t := typ.(type) {
	case *ast.StarExpr:
		return append(s.values(t.X, depth+1), nil)
	case *ast.Ident:
		if decl := s.types[t.Name]; decl != nil {
			return s.values(decl, depth+1)
		}
		switch t.Name {
		case "bool":
			return []any{true, false}
		case "string":
			values := []any{"a", "", " ", "0", "abc", "é", "\n", "a/b", " A ", "a\x00b"}
			for _, v := range s.strings {
				values = append(values, v)
			}
			for _, n := range s.numbers {
				if n >= 2 && n <= 256 {
					values = append(values, strings.Repeat("a", n))
				}
			}
			return values
		case "float32", "float64", "int", "int8", "int16", "int32", "int64", "rune", "byte", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr":
			values := []any{1, 0}
			unsigned := strings.HasPrefix(t.Name, "u") || t.Name == "byte"
			if !unsigned {
				values = append(values, -1)
			}
			if strings.HasPrefix(t.Name, "float") {
				values = append(values, 0.5, -0.5)
				for _, x := range s.floats {
					values = append(values, x)
				}
			}
			for _, n := range s.numbers {
				if !unsigned || n >= 0 {
					values = append(values, n)
				}
			}
			return append(values, 2, 3, 10, 100, 127, 255, 256, 1024)
		}
	case *ast.ArrayType:
		items := s.values(t.Elt, depth+1)
		v := items[0]
		w := items[len(items)-1]
		if len(items) > 1 {
			w = items[1]
		}
		values := []any{[]any{v}, []any{}, []any{v, w}, []any{w, v}, []any{v, v}, []any{v, w, v}, nil}
		for _, item := range items[1:min(len(items), 12)] {
			values = append(values, []any{item})
		}
		for _, n := range s.numbers {
			if n >= 4 && n <= 32 {
				row := make([]any, n)
				for i := range row {
					row[i] = v
				}
				values = append(values, row)
			}
		}
		if id, ok := t.Elt.(*ast.Ident); ok && (id.Name == "byte" || id.Name == "uint8") {
			for _, str := range s.strings {
				values = append(values, []byte(str))
			}
		}
		return values
	case *ast.MapType:
		val := s.values(t.Value, depth+1)[0]
		values := []any{map[string]any{}, map[string]any{"a": val}, map[string]any{"1": val}, nil}
		for _, k := range s.strings {
			values = append(values, map[string]any{k: val})
		}
		return values
	case *ast.StructType:
		obj := map[string]any{}
		for _, field := range t.Fields.List {
			for _, name := range field.Names {
				if !name.IsExported() || len(obj) >= 12 {
					continue
				}
				key := name.Name
				if field.Tag != nil {
					tag, _ := strconv.Unquote(field.Tag.Value)
					if val := reflect.StructTag(tag).Get("json"); val != "" {
						if keyPart, _, _ := strings.Cut(val, ","); keyPart != "" {
							key = keyPart
						}
					}
				}
				if key != "-" {
					obj[key] = s.values(field.Type, depth+1)[0]
				}
			}
		}
		return []any{obj, map[string]any{}}
	}
	// Cross-file aliases and interface{} have no local type information.
	return []any{map[string]any{}, 1, 0, "a", "", false, []any{}, nil}
}
