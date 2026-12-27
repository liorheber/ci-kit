package prove

import (
	"encoding/json"
	"go/ast"
	"go/token"
	"reflect"
	"strconv"
	"strings"
)

// Only generated direct fixtures opt in to typed decoding.
// An ordinary map with the same keys must remain an ordinary map.
type goFixtureArg map[string]any

// Keep the original method target and literal test calls. Interleave
// constructed and plain receivers so either can run under a small budget.
func goWriterInputs(seeds goSeeds, fn *ast.FuncDecl, constructors []string, plain []Input) []Input {
	method := *fn
	method.Recv = nil
	calls := goInputs(seeds, &method, nil)
	var configured []Input
	for i := 0; i < len(calls)*len(constructors) && i < 96; i++ {
		in := calls[i/len(constructors)]
		in.Kwargs = map[string]any{"$writer": constructors[i%len(constructors)]}
		configured = append(configured, in)
	}
	return goInterleave(plain, configured)
}

func goInterleave(plain, configured []Input) []Input {
	var inputs []Input
	for len(plain) > 0 && plain[0].Source == "test" {
		inputs = append(inputs, plain[0])
		plain = plain[1:]
	}
	for i := 0; len(inputs) < 96 && (i < len(configured) || i < len(plain)); i++ {
		if i < len(configured) {
			inputs = append(inputs, configured[i])
		}
		if i < len(plain) && len(inputs) < 96 {
			inputs = append(inputs, plain[i])
		}
	}
	return inputs
}

// Prefer literals used in the function and their immediate neighbors. The
// same input is always supplied to both revisions, including method receivers.
func goInputs(seeds goSeeds, fn *ast.FuncDecl, tests []Input) []Input {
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
			if records := seeds.pointerRecords(typ); len(records) > 0 {
				values = append(append(values[:1:1], records...), values[1:]...)
			}
			if fixtures := seeds.callbackArgs(typ); fixtures != nil {
				values = fixtures
			} else if seeds.diagnostics(typ) {
				// The probe checks the full method set on both revisions.
				// A custom interface cannot bind ordinary JSON data.
				values = []any{goFixtureArg{"$diagnostics": true}, nil}
			}
			for i := 0; i < max(1, len(field.Names)); i++ {
				choices = append(choices, values)
			}
		}
	}
	seen := map[string]bool{}
	inputs := append([]Input(nil), tests...)
	for _, test := range tests {
		if len(test.Kwargs) == 0 {
			seen[encode(test.Args)] = true
		}
	}
	add := func(args []any) {
		data, err := json.Marshal(args)
		typed := false
		for _, arg := range args {
			if _, ok := arg.(goFixtureArg); ok {
				typed = true
				break
			}
		}
		key := string(data)
		if typed {
			key = "typed:" + key
		}
		if err != nil || len(data) > 8192 || seen[key] || len(inputs) >= 96 {
			return
		}
		seen[key] = true
		inputs = append(inputs, Input{Args: args, Source: "generated", Typed: typed})
	}
	base := make([]any, len(choices))
	width := 0
	for i, vs := range choices {
		width = max(width, len(vs))
		base[i] = vs[0]
	}
	add(base)
	seeds.destinations(fn, base, add)
	seeds.dynamicInputs(fn, base, add)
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
	if len(inputs) < 96 && seeds.textExtra != nil {
		// Set aside optional text probes until the ordinary constructor
		// and writer calls have claimed their slots.
		n := len(inputs)
		seeds.textInputs(fn, base, add)
		*seeds.textExtra = inputs[n:]
		inputs = inputs[:n:n]
	}
	return inputs
}

type goSeeds struct {
	textExtra     *[]Input
	patterns      []string
	lexical       bool
	hasLoop       bool
	hasSwitch     bool
	http          bool
	httpNames     map[string]bool
	structFields  bool
	settable      bool
	indirect      bool
	editedStrings []string
	types         map[string]ast.Expr
	formats       map[ast.Expr]string
	ipText        bool
	durationText  bool
	recorders     goRecorders
	constants     map[string]ast.Expr
	numbers       []int
	strings       []string
	floats        []float64
}

// If a function parses a standard format or its constructor stores
// these types, try a few valid textual values alongside ordinary seeds.
func (s *goSeeds) formatHint(node ast.Node) bool {
	if sel, ok := node.(*ast.SelectorExpr); ok {
		switch s.formats[sel] {
		case "net.ParseIP", "net.IP":
			s.ipText = true
		case "time.ParseDuration", "time.Duration":
			s.durationText = true
		}
	}
	return true
}

func (s *goSeeds) collect(node ast.Node) bool {
	s.formatHint(node)
	switch node.(type) {
	case *ast.ForStmt, *ast.RangeStmt:
		s.hasLoop = true
	case *ast.SwitchStmt:
		s.hasSwitch = true
	}
	if sel, ok := node.(*ast.SelectorExpr); ok {
		switch sel.Sel.Name {
		case "IsDigit", "IsLetter", "IsNumber", "IsSpace", "IsUpper", "IsLower", "IsPunct", "Split", "SplitN", "FieldsFunc", "IndexFunc", "DecodeRuneInString":
			s.lexical = true
		case "Addr", "CanAddr", "CanSet", "Set", "SetBool", "SetBytes", "SetFloat", "SetInt", "SetLen", "SetString", "SetUint", "SetZero":
			s.settable = true
		case "Elem", "Indirect":
			s.indirect = true
		case "NumField", "Field", "FieldByName", "FieldByIndex", "FieldByIndexErr", "FieldByNameFunc", "VisibleFields", "Fields":
			s.structFields = true
		}
	}
	if id, ok := node.(*ast.Ident); ok && (id.Obj == nil || id.Obj.Kind == ast.Con) {
		if v := s.constants[id.Name]; v != nil && v.End()-v.Pos() <= 1024 {
			// Follow at most one constant reference per expression.
			constants := s.constants
			s.constants = nil
			ast.Inspect(v, s.collect)
			s.constants = constants
		}
	}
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

// Resolve local aliases and embedded interfaces. Leave concrete receivers
// and empty interfaces alone, even if they have similarly named helpers.
func (s *goSeeds) diagnostics(typ ast.Expr) bool {
	stack := []ast.Expr{typ}
	seen := map[ast.Expr]bool{}
	for len(stack) > 0 && len(seen) < 64 {
		n := len(stack) - 1
		t := ast.Unparen(stack[n])
		stack = stack[:n]
		if seen[t] {
			continue
		}
		seen[t] = true
		switch t := t.(type) {
		case *ast.Ident:
			if decl := s.types[t.Name]; decl != nil {
				stack = append(stack, decl)
			}
		case *ast.InterfaceType:
			for _, m := range t.Methods.List {
				if len(m.Names) == 1 && m.Names[0].Name == "Errorf" {
					return true
				}
				if len(m.Names) == 0 && len(stack) < 64 {
					stack = append(stack, m.Type)
				}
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
	case *ast.SelectorExpr:
		// Include useful nonzero inputs for types whose zero JSON value
		// cannot exercise the function. The probe checks exact Go types.
		if s.formats[t] == "net.IP" {
			return []any{"192.0.2.1", "2001:db8::1", "0.0.0.0", "::", nil}
		}
		switch t.Sel.Name {
		case "Value", "Type":
			// reflect.ValueOf distinguishes invalid, zero and empty values.
			// Include mutable containers and constants used by the caller.
			values := []any{
				map[string]any{}, 1, 0, "a", "", false, []any{}, nil,
				true, -1, 0.5, []any{1, "a"}, map[string]any{"a": 1}, json.Number("9007199254740993"),
			}
			if depth == 0 && s.structFields {
				values = append([]any{
					goFixtureArg{"$struct": map[string]any{"Name": "abc", "Count": 2}},
					goFixtureArg{"$struct": map[string]any{}},
					goFixtureArg{"$struct": map[string]any{"Name": "abc"}},
					goFixtureArg{"$struct": map[string]any{"Name": ""}},
				}, values...)
			}
			// JSON alone cannot create addressable storage. Keep the original
			// choices, including invalid values, ahead of writable variants.
			if depth == 0 && (s.formats[t] == "reflect.Value" || s.formats[t] == "reflect.Type") {
				for _, mode := range []string{"$settable", "$pointer"} {
					if mode == "$settable" && (!s.settable || s.formats[t] != "reflect.Value") || mode == "$pointer" && !s.indirect {
						continue
					}
					for _, v := range values[:min(len(values), 10)] {
						if v == nil {
							continue
						}
						if fixture, ok := v.(goFixtureArg); ok && fixture["$struct"] == nil {
							continue
						}
						values = append(values, goFixtureArg{mode: v})
					}
				}
			}
			for _, v := range s.editedStrings {
				values = append(values, v)
			}
			for _, v := range s.strings {
				values = append(values, v)
			}
			for _, v := range s.numbers {
				values = append(values, v)
			}
			for _, v := range s.floats {
				values = append(values, v)
			}
			return values
		case "Context":
			return []any{"background", nil}
		case "Reader", "ReadSeeker", "ReadWriter", "Buffer", "ReaderAt", "ReadCloser",
			"ReadSeekCloser", "ReadWriteCloser", "ByteReader", "ByteScanner", "RuneReader", "RuneScanner", "WriterTo":
			return append(s.values(ast.NewIdent("string"), depth+1), nil)
		case "Writer", "StringWriter", "ByteWriter", "ReaderFrom", "WriteCloser", "Closer", "Seeker":
			return []any{"", "a", nil}
		case "Time":
			return []any{"1970-01-01T00:00:00Z", "2000-02-29T23:59:59Z", "2024-01-01T01:00:00+01:00", "0001-01-01T00:00:00Z"}
		case "Duration":
			return []any{0, 1, -1, 1000000, 1000000000}
		case "URL":
			return []any{map[string]any{"Scheme": "https", "Host": "example.org", "Path": "/p", "RawQuery": "x=1"}, map[string]any{"Path": "a/b"}, map[string]any{}}
		case "Int":
			return []any{0, 1, -1, json.Number("18446744073709551616")}
		}
	case *ast.Ident:
		if decl := s.types[t.Name]; decl != nil {
			return s.values(decl, depth+1)
		}
		switch t.Name {
		case "error":
			return []any{nil, "example"}
		case "bool":
			return []any{true, false}
		case "string":
			values := []any{"a", ""}
			if s.ipText {
				values = append(values, "192.0.2.1", "2001:db8::1", "0.0.0.0", "::")
			}
			if s.durationText {
				values = append(values, "1s", "-1ns", "1.5ms", "1h30m")
			}
			values = append(values, " ", "0", "abc", "é", "\n", "a/b", " A ", "a\x00b")
			// Numeric parsers often switch to floating point before a
			// conversion. Exercise integer precision and width boundaries as text.
			values = append(values, "-1", "+1", "0.5", "1e3", "9007199254740991", "9007199254740993", "9223372036854775807", "9223372036854775808", "18446744073709551615", "18446744073709551616")
			for _, v := range s.editedStrings {
				values = append(values, v, "1"+v, "1"+v+"m", "1 "+v, "0.5"+v)
			}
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
		var fields []string
		var choices [][]any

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
					values := s.values(field.Type, depth+1)
					obj[key] = values[0]
					// Vary individual exported fields, including literal
					// thresholds from the changed code. Bound recursive
					// expansion of nested structs.
					if depth <= 2 {
						fields = append(fields, key)
						choices = append(choices, values)
					}
				}
			}
		}
		values := []any{obj, map[string]any{}}
		for i := 0; i < 16; i++ {
			for j, key := range fields {
				if i < len(choices[j]) {
					values = append(values, map[string]any{key: choices[j][i]})
				}
				if len(values) >= 64 {
					return values
				}
			}
		}
		return values
	}
	// Unknown imported types and interface{} have no local type information.
	return []any{map[string]any{}, 1, 0, "a", "", false, []any{}, nil}
}
