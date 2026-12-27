package prove

import (
	"fmt"
	"go/ast"
	"sort"
	"strings"
)

// A wrapper's zero value may have no destination. Recognize standard streams
// by their actual import in this file. Neither a selector's spelling alone nor
// a method named Write is sufficient evidence for a usable fixture.
func goStreamFields(imports map[string]string, spec *ast.TypeSpec) map[string]string {
	st, ok := spec.Type.(*ast.StructType)
	if !ok || spec.TypeParams != nil || spec.Assign.IsValid() || spec.Name.Name == "_" {
		return nil
	}
	fields := map[string]string{}
	for _, f := range st.Fields.List {
		typ := ast.Unparen(f.Type)
		prefix := ""
		if ptr, ok := typ.(*ast.StarExpr); ok {
			typ, prefix = ast.Unparen(ptr.X), "*"
		}
		sel, ok := typ.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			continue
		}
		name := prefix + imports[pkg.Name] + "." + sel.Sel.Name
		switch name {
		case "io.Writer", "io.Reader", "io.ReadWriter", "*bytes.Buffer", "*bytes.Reader", "*strings.Reader",
			"net/http.ResponseWriter", "*net/http.Request":
		default:
			continue
		}
		names := f.Names
		if len(names) == 0 {
			names = []*ast.Ident{sel.Sel}
		}
		for _, id := range names {
			if id.Name != "_" {
				fields[id.Name] = name
				if len(fields) > 8 {
					return nil
				}
			}
		}
	}
	return fields
}

// A wrapper may delegate variadic messages to a package-local interface.
// Treat it as a possible sink only. The compiled probe checks the whole
// method set and will not bind lifecycle methods such as FailNow.
func (s *goSeeds) goDiagnosticFields(spec *ast.TypeSpec) map[string]string {
	st, ok := spec.Type.(*ast.StructType)
	if !ok || spec.TypeParams != nil || spec.Assign.IsValid() || spec.Name.Name == "_" {
		return nil
	}
	var fields map[string]string
	for _, f := range st.Fields.List {
		id, ok := ast.Unparen(f.Type).(*ast.Ident)
		if !ok || !s.diagnostics(id) {
			continue
		}
		names := f.Names
		if len(names) == 0 {
			names = []*ast.Ident{id}
		}
		for _, name := range names {
			if name.Name == "_" {
				continue
			}
			if fields == nil {
				fields = map[string]string{}
			}
			fields[name.Name] = id.Name
			if len(fields) > 8 {
				return nil
			}
		}
	}
	return fields
}

// Preserve standard stream bindings and the deeper-caller search. A
// diagnostic sink never displaces a previously usable receiver setup.
func (p *goPackage) goReceiverFields(name string) map[string]string {
	if fields := p.streams[name]; len(fields) > 0 {
		return fields
	}
	return p.sinks[name]
}

// Only an exact replay of the same field names and declared types can bind.
// Use direct Go addresses in the package-local probe, never unsafe access,
// and never splice user-supplied input into generated source.
func (p *goPackage) streamProbe() string {
	var out strings.Builder
	for _, d := range p.decls {
		spec, ok := d.node.(*ast.TypeSpec)
		if !ok {
			continue
		}
		t := spec.Name.Name
		fields := p.goReceiverFields(t)
		if len(fields) == 0 {
			continue
		}
		fmt.Fprintf(&out, `func init() {
	type ciKitWrapper = %s
	t := ciReflect.TypeOf((*ciKitWrapper)(nil)).Elem()
	ciKitStreamFactories[t] = func(spec map[string]string) (ciReflect.Value, ciKitStreamSet) {
		var v ciKitWrapper
		streams := ciKitStreamSet{}
		if len(spec) != %d`, t, len(fields))
		var names []string
		for name := range fields {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(&out, " || spec[%q]!=%q || !streams.bind(%q,&v.%s)", name, fields[name], name, name)
		}
		out.WriteString(` {
			return ciReflect.Value{}, nil
		}
		return ciReflect.ValueOf(&v), streams
	}
}
`)
	}
	return out.String()
}

func goStreamInputs(seeds goSeeds, fn *ast.FuncDecl, fields map[string]string, plain []Input) []Input {
	// Give an explicit constructor priority over inferred initialization.
	for _, in := range plain {
		if in.Kwargs["$new"] != nil {
			return plain
		}
	}
	method := *fn
	method.Recv = nil
	calls := goInputs(seeds, &method, nil)
	for i := range calls {
		calls[i].Typed = true
		calls[i].Kwargs = map[string]any{"$streams": fields}
	}
	return goInterleave(plain, calls)
}

const goProbeStreams = `
type ciKitStreamSet map[string]func() interface{}
var ciKitStreamFactories = map[ciReflect.Type]func(map[string]string) (ciReflect.Value, ciKitStreamSet){}

func (s ciKitStreamSet) bind(name string, ptr interface{}) bool {
	dest := ciReflect.ValueOf(ptr).Elem()
	t := dest.Type()
	if t.Kind() == ciReflect.Interface {
		if _, ok := t.MethodByName("Errorf"); ok {
			d := &ciKitDiagnostics{}
			if !ciReflect.TypeOf(d).Implements(t) {return false}
			dest.Set(ciReflect.ValueOf(d))
			s[name]=func() interface{} {return ciKitDiagnosticsSnapshot{d}}
			return true
		}
	}
	var v ciReflect.Value
	var snapshot func() interface{}
	if ciKitWebArg != nil {
		v, snapshot = ciKitWebArg(t, []byte("{\"$response\":true}"))
		if snapshot == nil {
			v, snapshot = ciKitWebArg(t, []byte("{\"$request\":\"/\"}"))
		}
	}
	if snapshot == nil {
		seed := ""
		if t == ciReflect.TypeOf((*ciIO.Reader)(nil)).Elem() || t == ciReflect.TypeOf((*ciBytes.Reader)(nil)) || t == ciReflect.TypeOf((*ciStrings.Reader)(nil)) {
			seed = "a"
		}
		var x interface{}
		x, snapshot = ciKitStandard(t, seed)
		v = ciReflect.ValueOf(x)
	}
	if snapshot == nil || !v.IsValid() || !v.Type().AssignableTo(t) {
		return false
	}
	dest.Set(v)
	s[name] = snapshot
	return true
}

// Snapshot the supplied streams, never net/http recorder internals.
// Preserve changes to exported fields on the same receiver as well.
func (s ciKitStreamSet) snapshot(v ciReflect.Value) interface{} {
	state := map[string]interface{}{}
	for field, read := range s {
		state[field] = read()
	}
	if v.Kind() == ciReflect.Ptr {
		v = v.Elem()
	}
	visible := map[string]interface{}{}
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		if f.PkgPath == "" && s[f.Name] == nil && f.Tag.Get("json") != "-" {
			visible[f.Name] = ciKitPlain(v.Field(i).Interface())
		}
	}
	out := map[string]interface{}{"streams": state}
	if len(visible) != 0 {
		out["fields"] = visible
	}
	return out
}
`
