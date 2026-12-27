package prove

import (
	"fmt"
	"go/ast"
	"sort"
	"strings"
)

// An interface used as an event sink can be implemented in the package's
// probe. Only model methods that record a call or open another recorder.
// Never synthesize a predicate, a testing lifecycle or a private contract.
type goRecorderMethod struct {
	name, result string
	args         []string
}

type goRecorders map[string][]goRecorderMethod

func (p *goPackage) recorderMethods(spec *ast.TypeSpec, imports map[string]string) []goRecorderMethod {
	t, ok := spec.Type.(*ast.InterfaceType)
	if !ok || spec.TypeParams != nil || spec.Assign.IsValid() || !spec.Name.IsExported() ||
		len(spec.Name.Name) > 96 || len(t.Methods.List) > 8 {
		return nil
	}
	var methods []goRecorderMethod
	for _, field := range t.Methods.List {
		f, ok := field.Type.(*ast.FuncType)
		if !ok || len(field.Names) != 1 || !field.Names[0].IsExported() ||
			len(field.Names[0].Name) > 96 || f.Params.NumFields() > 8 || f.Results.NumFields() > 1 {
			return nil
		}
		m := goRecorderMethod{name: field.Names[0].Name}
		switch m.name {
		case "Error", "Errorf", "Fail", "FailNow", "Fatal", "Fatalf", "Helper", "Skip", "SkipNow", "Skipf", "Cleanup", "Parallel":
			return nil
		}
		for _, param := range f.Params.List {
			name := p.recorderArg(param.Type, imports)
			if name == "" {
				return nil
			}
			for i := 0; i < max(1, len(param.Names)); i++ {
				m.args = append(m.args, name)
			}
		}
		if f.Results.NumFields() > 0 {
			id, ok := ast.Unparen(f.Results.List[0].Type).(*ast.Ident)
			if !ok || !id.IsExported() {
				return nil
			}
			m.result = id.Name
		}
		methods = append(methods, m)
	}
	return methods
}

func (p *goPackage) recorderArg(t ast.Expr, imports map[string]string) string {
	switch n := ast.Unparen(t).(type) {
	case *ast.Ident:
		if p.types[n.Name] != nil {
			return ""
		}
		switch n.Name {
		case "any":
			return "interface{}"
		case "bool", "string", "byte", "rune", "int", "int8", "int16", "int32", "int64",
			"uint", "uint8", "uint16", "uint32", "uint64", "float32", "float64":
			return n.Name
		}
	case *ast.InterfaceType:
		if len(n.Methods.List) == 0 {
			return "interface{}"
		}
	case *ast.ArrayType:
		if id, ok := n.Elt.(*ast.Ident); ok && n.Len == nil && (id.Name == "byte" || id.Name == "uint8") && p.types[id.Name] == nil {
			return "[]" + id.Name
		}
	case *ast.SelectorExpr:
		if id, ok := n.X.(*ast.Ident); ok && imports[id.Name] == "time" && n.Sel.Name == "Duration" {
			return "ciTime.Duration"
		}
	case *ast.StarExpr:
		if sel, ok := n.X.(*ast.SelectorExpr); ok && sel.Sel.Name == "Request" {
			if id, ok := sel.X.(*ast.Ident); ok && imports[id.Name] == "net/http" {
				return "*ciHTTP.Request"
			}
		}
	}
	return ""
}

// Resolve a single level of factory results. Reject cycles, incomplete
// interfaces and unknown results rather than silently returning nil.
func (p *goPackage) interfaceRecorders(imports map[string]map[string]string, globals map[string]*ast.Object) goRecorders {
	all := goRecorders{}
	leaves := map[string]bool{}
	for _, d := range p.decls {
		spec, ok := d.node.(*ast.TypeSpec)
		if !ok {
			continue
		}
		methods := p.recorderMethods(spec, imports[d.path])
		if len(methods) == 0 {
			continue
		}
		name := spec.Name.Name
		if globals["ciKitRecorder_"+name] != nil {
			continue
		}
		all[name] = methods
		leaves[name] = true
		for _, m := range methods {
			if m.result != "" {
				leaves[name] = false
			}
		}
		if len(all) >= 128 {
			break
		}
	}
	for name, methods := range all {
		for _, m := range methods {
			if m.result != "" && !leaves[m.result] {
				delete(all, name)
				break
			}
		}
	}
	return all
}

// All identifiers come from the package's declarations. Field types are
// spelled with the probe's own imports, never snippets from a replay.
func (r goRecorders) probe() (string, string) {
	var out strings.Builder
	var names []string
	imports := ""
	for name := range r {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&out, `
type ciKitRecorder_%[1]s struct { trace *ciKitCalls }
func init() {
	ciKitRecorders[ciReflect.TypeOf((*%[1]s)(nil)).Elem()] = func(trace *ciKitCalls) interface{} {
		return &ciKitRecorder_%[1]s{trace}
	}
}
`, name)
		for _, m := range r[name] {
			var params, args []string
			args = append(args, fmt.Sprintf("%q", name+"."+m.name))
			for i, t := range m.args {
				arg := fmt.Sprintf("arg%d", i)
				params = append(params, arg+" "+t)
				switch t {
				case "*ciHTTP.Request":
					arg = "ciKitRequestState(" + arg + ")"
				case "interface{}":
					arg = "ciKitReflected{ciReflect.ValueOf(" + arg + ")}"
				case "ciTime.Duration":
					imports = "\tciTime \"time\"\n"
				}
				args = append(args, arg)
			}
			fmt.Fprintf(&out, "func (r *ciKitRecorder_%s) %s(%s) %s {\n", name, m.name, strings.Join(params, ", "), m.result)
			fmt.Fprintf(&out, "r.trace.add([]interface{}{%s})\n", strings.Join(args, ", "))
			if m.result != "" {
				fmt.Fprintf(&out, "return &ciKitRecorder_%s{r.trace}\n", m.result)
			}
			out.WriteString("}\n")
		}
	}
	return imports, out.String()
}
