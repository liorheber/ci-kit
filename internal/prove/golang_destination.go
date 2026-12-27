package prove

import "go/ast"

// A common decoding signature is a byte or text source plus an untyped
// destination and an error result. JSON arguments alone never supply a
// writable pointer. Keep the original choices and reserve a few calls for
// paired source/destination types. Check the compiled signature at runtime.
func (s *goSeeds) destinations(fn *ast.FuncDecl, base []any, add func([]any)) {
	p := fn.Type
	if len(p.Params.List) != 2 || p.Params.NumFields() != 2 || namedGoResult(p) != "error" || s.types["error"] != nil {
		return
	}
	for i, field := range p.Params.List {
		switch t := s.callbackType(field.Type).(type) {
		case *ast.InterfaceType:
			if t.Methods.NumFields() != 0 {
				continue
			}
		case *ast.Ident:
			if t.Name != "any" || s.types["any"] != nil {
				continue
			}
		default:
			continue
		}
		bytes := false
		switch t := s.callbackType(p.Params.List[1-i].Type).(type) {
		case *ast.ArrayType:
			elt, ok := s.callbackType(t.Elt).(*ast.Ident)
			if !ok || t.Len != nil || (elt.Name != "byte" && elt.Name != "uint8") {
				continue
			}
			bytes = true
		case *ast.Ident:
			if t.Name != "string" {
				continue
			}
		case *ast.SelectorExpr:
			if t.Sel.Name != "Reader" {
				continue
			}
		default:
			continue
		}
		emit := func(text, kind string) {
			args := append([]any(nil), base...)
			args[len(args)-2+i] = goFixtureArg{"$out": kind}
			var src any = text
			if bytes {
				src = []byte(text)
			}
			args[len(args)-1-i] = src
			add(args)
		}
		for _, text := range []string{`{"a":1}`, "0", "[1]", "a", "a: 1\n", "a=1\n", "<a>1</a>"} {
			emit(text, "any")
		}
		emit("1", "int")
		emit("true", "bool")
		emit(`"a"`, "string")
		emit(`{"a":1}`, "object")
		emit("[1]", "array")
		for _, text := range s.editedStrings[:min(4, len(s.editedStrings))] {
			emit(text, "any")
		}
		return
	}
}

// Use only fixed built-in types. The same type-preserving reflection
// snapshot used for reflect.Value rejects opaque or cyclic output.
const goProbeDestination = `
func ciKitDestination(kind string) ciReflect.Value {
	var ptr interface{}
	switch kind {
	case "any": ptr = new(interface{})
	case "int": ptr = new(int)
	case "bool": ptr = new(bool)
	case "string": ptr = new(string)
	case "object": ptr = new(map[string]interface{})
	case "array": ptr = new([]interface{})
	}
	return ciReflect.ValueOf(ptr)
}
`
