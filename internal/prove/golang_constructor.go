package prove

import (
	"go/ast"
	"strings"
)

// A zero JSON receiver cannot populate private fields. Try a conventional
// constructor, keeping the constructor arguments in the receiver slot. The
// probe validates the signature independently on both revisions and replay.
func (p *goPackage) constructedInputs(seeds goSeeds, fn *ast.FuncDecl, receiver string, plain []Input) []Input {
	st, ok := p.types[receiver].(*ast.StructType)
	if !ok {
		return plain
	}
	private := false
	for _, field := range st.Fields.List {
		for _, id := range field.Names {
			if !id.IsExported() && id.Name != "_" {
				private = true
			}
		}
	}
	if !private {
		return plain
	}
	// Keep previously supported pointer constructors ahead of broader
	// factories. A newly eligible NewT must not displace a working New.
	keys := []string{"New" + receiver, "New"}
	specific, general := p.funcs[keys[0]], p.funcs[keys[1]]
	if specific != nil && general != nil && !p.basicFactory(specific.fn, receiver) && p.basicFactory(general.fn, receiver) {
		keys[0], keys[1] = keys[1], keys[0]
	}
	for _, d := range p.decls {
		if d.fn == nil || d.fn.Recv != nil {
			continue
		}
		key := d.fn.Name.Name
		if key == keys[0] || key == keys[1] {
			continue
		}
		if strings.HasPrefix(key, "New") || strings.HasPrefix(key, "new") && ast.IsExported(key[3:]) {
			keys = append(keys, key)
		}
	}
	// A compatible factory may reject every generated argument. Preserve
	// the first choice, then try other ways to create the same receiver.
	// Prefer plain factories to those needing codecs or interface checks.
	var basic, extended, indirectKeys []string
	for _, key := range keys {
		d := p.funcs[key]
		if d == nil || d.fn.Type.TypeParams.NumFields() != 0 {
			continue
		}
		switch {
		case p.goConstructorParams(d.fn, receiver) != nil:
			basic = append(basic, key)
		case p.constructorParams(d.fn, receiver, true) != nil:
			extended = append(extended, key)
		case p.interfaceConstructor(d.fn, receiver, fn.Name.Name) != nil:
			indirectKeys = append(indirectKeys, key)
		}
	}
	keys = append(append(basic, extended...), indirectKeys...)
	var batches [][]Input
	for _, key := range keys[:min(4, len(keys))] {
		d := p.funcs[key]
		params := p.constructorParams(d.fn, receiver, true)
		indirect := params == nil
		if indirect {
			params = p.interfaceConstructor(d.fn, receiver, fn.Name.Name)
		}
		if params == nil {
			continue
		}
		kwargs := map[string]any{"$new": key}
		if observer := p.goObserver(fn, receiver); observer != "" && (!indirect || p.interfaceConstructor(d.fn, receiver, observer) != nil) {
			kwargs["$observe"] = observer
		}
		needsSink := fn.Type.Results.NumFields() == 0 && kwargs["$observe"] == nil

		// Use the ordinary boundary and pair generator for both sets of
		// parameters, including thresholds in the constructor body.
		local := seeds
		ast.Inspect(d.fn.Body, local.collect)
		ast.Inspect(params, local.formatHint)
		method := *fn
		method.Recv = params
		n := method.Recv.NumFields()
		calls := goInputs(local, &method, nil)
		configured := calls[:0]
		for _, in := range calls {
			if needsSink && !goRecordedArgument(in.Args[n:]) && !mutableGoInit(params, in.Args[:n]) {
				continue
			}
			in.Args = append([]any{in.Args[:n:n]}, in.Args[n:]...)
			in.Kwargs = kwargs
			configured = append(configured, in)
		}
		if len(configured) > 0 {
			batches = append(batches, configured)
		}
	}
	if len(batches) == 0 {
		return plain
	}
	// Rotate factories inside the same receiver budget. Keep the test
	// examples and plain receivers in their existing positions.
	var calls []Input
	for i := 0; len(calls) < 96; i++ {
		start := len(calls)
		for _, batch := range batches {
			if i < len(batch) && len(calls) < 96 {
				calls = append(calls, batch[i])
			}
		}
		if len(calls) == start {
			break
		}
	}
	return goInterleave(plain, calls)
}

// A factory can retain caller-owned storage. A method that returns
// nothing may still be observable through a pointer or a slice supplied
// during setup. The probe checks the actual argument type on each side.
func mutableGoInit(params *ast.FieldList, args []any) bool {
	for _, field := range params.List {
		for i := 0; i < max(1, len(field.Names)); i++ {
			if args[0] != nil {
				switch ast.Unparen(field.Type).(type) {
				case *ast.StarExpr, *ast.ArrayType:
					return true
				}
			}
			args = args[1:]
		}
	}
	return false
}

// For a method without results or a getter, a recorder can still
// expose its effects. A nil callback or ordinary map is insufficient.
func goRecordedArgument(args []any) bool {
	for _, arg := range args {
		if spec, ok := arg.(goFixtureArg); ok {
			if typ, ok := spec["$as"].(string); ok && (strings.HasPrefix(typ, "*") || strings.HasPrefix(typ, "[]")) {
				return true
			}
			for key := range spec {
				switch key {
				case "$callback", "$interface", "$response", "$handler", "$diagnostics", "$settable", "$pointer":
					return true
				}
			}
		}
	}
	return false
}

func (p *goPackage) basicFactory(fn *ast.FuncDecl, receiver string) bool {
	params := p.goConstructorParams(fn, receiver)
	if params == nil {
		return false
	}
	if _, ok := fn.Type.Results.List[0].Type.(*ast.StarExpr); !ok {
		return false
	}
	for _, field := range params.List {
		id, ok := field.Type.(*ast.Ident)
		if !ok || p.types[id.Name] != nil {
			return false
		}
	}
	return true
}

// Domain-specific factories must not suppress public caller discovery.
func (p *goPackage) goConstructorParams(fn *ast.FuncDecl, receiver string) *ast.FieldList {
	return p.constructorParams(fn, receiver, false)
}

func (p *goPackage) constructorParams(fn *ast.FuncDecl, receiver string, formats bool) *ast.FieldList {
	if fn.Recv != nil || fn.Type.Results.NumFields() < 1 || fn.Type.Results.NumFields() > 2 {
		return nil
	}
	result := fn.Type.Results.List[0].Type
	if ptr, ok := result.(*ast.StarExpr); ok {
		result = ptr.X
	}
	id, ok := result.(*ast.Ident)
	if !ok || id.Name != receiver {
		return nil
	}
	if fn.Type.Results.NumFields() == 2 {
		last, ok := fn.Type.Results.List[len(fn.Type.Results.List)-1].Type.(*ast.Ident)
		if !ok || last.Name != "error" {
			return nil
		}
	}
	// Use the default options for New(opts ...Option); do not invent
	// callbacks, option values or an explicit nil variadic element.
	fixed := *fn.Type.Params
	if n := len(fixed.List); n > 0 {
		if _, ok := fixed.List[n-1].Type.(*ast.Ellipsis); ok {
			fixed.List = fixed.List[:n-1]
		}
	}
	if fixed.NumFields() > 4 {
		return nil
	}
	fixed.List = append([]*ast.Field(nil), fixed.List...)
	for i, field := range fixed.List {
		typ := field.Type
		if formats {
			if expanded := p.goOptions(typ); expanded != nil {
				clone := *field
				clone.Type = expanded
				fixed.List[i] = &clone
				continue
			}
		}
		if ptr, ok := typ.(*ast.StarExpr); ok {
			typ = ptr.X
		}
		if list, ok := typ.(*ast.ArrayType); ok && list.Len == nil {
			typ = list.Elt
		}
		if !p.constructorInput(typ, 0, formats) {
			return nil
		}
	}
	return &fixed
}

func (p *goPackage) constructorInput(typ ast.Expr, depth int, formats bool) bool {
	switch p.formats[typ] {
	case "net.IP", "time.Duration":
		return formats
	}
	id, ok := typ.(*ast.Ident)
	if !ok || depth > 4 {
		return false
	}
	if base := p.types[id.Name]; base != nil {
		return p.constructorInput(base, depth+1, formats)
	}
	switch id.Name {
	case "bool", "string", "float32", "float64", "int", "int8", "int16", "int32", "int64", "rune", "byte", "uint", "uint8", "uint16", "uint32", "uint64":
		return true
	}
	return false
}

// Only generate a follow-up for a simple public getter of a field the
// target touches. Never inspect the private field itself at runtime.
func (p *goPackage) goObserver(fn *ast.FuncDecl, receiver string) string {
	if len(fn.Recv.List[0].Names) == 0 {
		return ""
	}
	obj := fn.Recv.List[0].Names[0].Obj
	fields := map[string]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && !sel.Sel.IsExported() {
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == obj {
				fields[sel.Sel.Name] = true
			}
		}
		return true
	})
	for _, d := range p.decls {
		get := d.fn
		if get == nil || get == fn || !get.Name.IsExported() || !strings.HasPrefix(goName(get), receiver+".") {
			continue
		}
		if p.getterField(get, fields) {
			return get.Name.Name
		}
	}
	return ""
}

// Resolve only factories returning an interface that publicly declares
// the target method and whose non-nil results all construct this receiver.
// The probe checks the actual type on both revisions after construction.
func (p *goPackage) interfaceConstructor(fn *ast.FuncDecl, receiver, method string) *ast.FieldList {
	if fn.Recv != nil || fn.Type.Results.NumFields() == 0 || !ast.IsExported(method) {
		return nil
	}
	id, ok := ast.Unparen(fn.Type.Results.List[0].Type).(*ast.Ident)
	if !ok {
		return nil
	}
	iface, ok := p.types[id.Name].(*ast.InterfaceType)
	if !ok {
		return nil
	}
	for _, entry := range iface.Methods.List {
		if len(entry.Names) == 1 && entry.Names[0].Name == method {
			types := p.returnedStructs(fn)
			if len(types) == 1 && types[receiver] {
				return p.constructorParams(fn, id.Name, true)
			}
			return nil
		}
	}
	return nil
}
