package prove

import "go/ast"

// A JSON number passed to any is a float64. An assertion or a type
// switch in the target tells us which concrete Go types to exercise.
// Only bind the original parameter, never a same-named local variable.
func (s *goSeeds) dynamicInputs(fn *ast.FuncDecl, base []any, add func([]any)) {
	if fn.Type.Params == nil || fn.Type.Params.NumFields() > len(base) {
		return
	}
	params := map[*ast.Object]int{}
	index := len(base) - fn.Type.Params.NumFields()
	for _, field := range fn.Type.Params.List {
		empty := false
		switch t := s.callbackType(field.Type).(type) {
		case *ast.InterfaceType:
			empty = t.Methods.NumFields() == 0
		case *ast.Ident:
			empty = t.Name == "any" && s.types["any"] == nil
		}
		if empty {
			for i, name := range field.Names {
				if name.Obj != nil {
					params[name.Obj] = index + i
				}
			}
		}
		index += max(len(field.Names), 1)
	}
	if len(params) == 0 {
		return
	}
	budget := 20
	seen := map[int]map[string]bool{}
	emit := func(subject ast.Expr, typ ast.Expr) {
		id, ok := ast.Unparen(subject).(*ast.Ident)
		if !ok || budget <= 0 {
			return
		}
		pos, ok := params[id.Obj]
		if !ok {
			return
		}
		key := s.dynamicType(typ)
		if key == "" || seen[pos][key] {
			return
		}
		if seen[pos] == nil {
			seen[pos] = map[string]bool{}
		}
		seen[pos][key] = true
		n := 0
		for _, v := range s.values(typ, 0) {
			if v == nil {
				continue
			}
			args := append([]any(nil), base...)
			args[pos] = goFixtureArg{"$as": key, "value": v}
			add(args)
			budget--
			n++
			if n == 4 || budget == 0 {
				break
			}
		}
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.TypeAssertExpr:
			if node.Type != nil {
				emit(node.X, node.Type)
			}
		case *ast.TypeSwitchStmt:
			var expr ast.Expr
			switch v := node.Assign.(type) {
			case *ast.ExprStmt:
				expr = v.X
			case *ast.AssignStmt:
				if len(v.Rhs) == 1 {
					expr = v.Rhs[0]
				}
			}
			if a, ok := expr.(*ast.TypeAssertExpr); ok {
				for _, clause := range node.Body.List {
					if c, ok := clause.(*ast.CaseClause); ok {
						for _, typ := range c.List {
							emit(a.X, typ)
						}
					}
				}
			}
		}
		return budget > 0
	})
}

// Restrict fixtures to built-in scalar types and one level of pointer
// or slice. The compiled probe resolves the same closed set at replay.
func (s *goSeeds) dynamicType(typ ast.Expr) string {
	prefix := ""
	switch t := ast.Unparen(typ).(type) {
	case *ast.StarExpr:
		prefix, typ = "*", t.X
	case *ast.ArrayType:
		if t.Len != nil {
			return ""
		}
		prefix, typ = "[]", t.Elt
	}
	id, ok := ast.Unparen(typ).(*ast.Ident)
	if !ok || s.types[id.Name] != nil {
		return ""
	}
	switch id.Name {
	case "bool", "string", "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "byte", "rune", "float32", "float64":
		return prefix + id.Name
	}
	return ""
}

const goProbeDynamic = `
// Reject a descriptor on an incompatible parameter before ordinary JSON
// decoding could silently turn it into a map or a zero-value struct.
func ciKitDescriptorFits(t ciReflect.Type, data []byte) bool {
	var fields map[string]ciJSON.RawMessage
	if ciJSON.Unmarshal(data, &fields) != nil {
		return false
	}
	if fields["$as"] != nil && (t.Kind() != ciReflect.Interface || t.NumMethod() != 0) {
		return false
	}
	if fields["$settable"] != nil && t != ciReflect.TypeOf(ciReflect.Value{}) {
		return false
	}
	if fields["$pointer"] != nil && t != ciReflect.TypeOf(ciReflect.Value{}) && t != ciReflect.TypeOf((*ciReflect.Type)(nil)).Elem() {
		return false
	}
	return true
}

func ciKitDynamic(spec map[string]ciJSON.RawMessage) ciReflect.Value {
	var key string
	raw := spec["value"]
	if len(spec) != 2 || ciJSON.Unmarshal(spec["$as"], &key) != nil || len(raw) == 0 || ciBytes.Equal(raw, []byte("null")) {
		return ciReflect.Value{}
	}
	base := ciStrings.TrimPrefix(key, "*")
	if base == key {
		base = ciStrings.TrimPrefix(key, "[]")
	}
	z, ok := map[string]interface{}{
		"bool": false, "string": "", "int": int(0), "uint": uint(0),
		"int8": int8(0), "int16": int16(0), "int32": int32(0), "int64": int64(0),
		"uint8": uint8(0), "uint16": uint16(0), "uint32": uint32(0), "uint64": uint64(0),
		"byte": byte(0), "rune": rune(0), "float32": float32(0), "float64": float64(0),
	}[base]
	if !ok {
		return ciReflect.Value{}
	}
	t := ciReflect.TypeOf(z)
	if ciStrings.HasPrefix(key, "[]") {
		t = ciReflect.SliceOf(t)
	}
	p := ciReflect.New(t)
	if ciJSON.Unmarshal(raw, p.Interface()) != nil {
		return ciReflect.Value{}
	}
	if ciStrings.HasPrefix(key, "*") {
		return p
	}
	return ciReflect.ValueOf(p.Elem().Interface())
}

`
