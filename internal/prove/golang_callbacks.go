package prove

import "go/ast"

// Follow local named callbacks and aliases without assuming the method set
// of an imported type. The compiled probe checks the actual signature.
func (s *goSeeds) callbackType(t ast.Expr) ast.Expr {
	for i := 0; i < 8; i++ {
		t = ast.Unparen(t)
		id, ok := t.(*ast.Ident)
		if !ok || s.types[id.Name] == nil {
			break
		}
		t = s.types[id.Name]
	}
	return t
}

func (s *goSeeds) callbackArgs(typ ast.Expr) []any {
	if id, ok := ast.Unparen(typ).(*ast.Ident); ok && len(s.recorders[id.Name]) != 0 {
		return []any{goFixtureArg{"$interface": id.Name}, nil}
	}
	t := s.callbackType(typ)
	if s.http {
		if s.handler(t) {
			return []any{goFixtureArg{"$handler": true}, nil}
		}
		if ptr, ok := t.(*ast.StarExpr); ok && s.webType(ptr.X, "Request") {
			return []any{goFixtureArg{"$request": "/"}, goFixtureArg{"$request": "/a?x=1"}, nil}
		}
		if s.webType(t, "ResponseWriter") {
			return []any{goFixtureArg{"$response": true}, nil}
		}
	}
	if _, ok := t.(*ast.FuncType); ok {
		return []any{goFixtureArg{"$callback": "zero"}}
	}
	return nil
}

func (s *goSeeds) webType(t ast.Expr, name string) bool {
	sel, ok := s.callbackType(t).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && s.httpNames[id.Name]
}

func (s *goSeeds) handler(t ast.Expr) bool {
	if s.webType(t, "Handler") || s.webType(t, "HandlerFunc") {
		return true
	}
	f, ok := s.callbackType(t).(*ast.FuncType)
	if !ok || f.Params.NumFields() != 2 || len(f.Params.List) != 2 || f.Results.NumFields() != 0 {
		return false
	}
	ptr, ok := f.Params.List[1].Type.(*ast.StarExpr)
	return ok && s.webType(f.Params.List[0].Type, "ResponseWriter") && s.webType(ptr.X, "Request")
}

func (s *goSeeds) middleware(t ast.Expr) bool {
	fn, ok := s.callbackType(t).(*ast.FuncType)
	return ok && fn.Params.NumFields() == 1 && fn.Results.NumFields() == 1 &&
		s.handler(fn.Params.List[0].Type) && s.handler(fn.Results.List[0].Type)
}

// An extended interface may return an http.Handler but require extra
// methods from its implementers. Only use the embedded contract for results.
// The probe still checks the actual method set before invoking ServeHTTP.
func (s *goSeeds) returnedHandler(t ast.Expr, depth int) bool {
	if depth > 3 {
		return false
	}
	if s.webType(t, "Handler") {
		return true
	}
	iface, ok := s.callbackType(t).(*ast.InterfaceType)
	if !ok || len(iface.Methods.List) > 12 {
		return false
	}
	for _, f := range iface.Methods.List {
		if len(f.Names) == 0 && s.returnedHandler(f.Type, depth+1) {
			return true
		}
	}
	return false
}

func (s *goSeeds) serveInputs(fn *ast.FuncDecl, inputs []Input) []Input {
	if !s.http || fn.Type.Results.NumFields() != 1 {
		return inputs
	}
	result := fn.Type.Results.List[0].Type
	if !s.handler(result) && !s.middleware(result) && !s.returnedHandler(result, 0) {
		return inputs
	}
	var calls []Input
	for _, in := range inputs {
		if in.Source != "generated" {
			continue
		}
		for _, target := range []string{"/", "/a?x=1"} {
			kwargs := map[string]any{"$serve": target}
			for k, v := range in.Kwargs {
				kwargs[k] = v
			}
			in.Typed, in.Kwargs = true, kwargs
			calls = append(calls, in)
			if len(calls) >= 96 {
				break
			}
		}
		if len(calls) >= 96 {
			break
		}
	}
	// Avoid comparing opaque http.Handler values as empty structs.
	for len(inputs) > 0 && inputs[len(inputs)-1].Source == "generated" {
		inputs = inputs[:len(inputs)-1]
	}
	return goInterleave(inputs, calls)
}

// The trace captures argument values when a callback runs, before the caller
// can mutate them. Never marshal the callback itself or compare its address.
const goProbeCallbacks = `
var ciKitRecorders = map[ciReflect.Type]func(*ciKitCalls) interface{}{}

type ciKitCalls struct {
	mu      ciSync.Mutex
	calls   []ciJSON.RawMessage
	size    int
	invalid bool
}

func (c *ciKitCalls) add(values []interface{}) {
	// Capture outside the lock: a value's own marshaler may call user code.
	var b []byte
	var err error
	defer func() {
		failed := recover() != nil
		c.mu.Lock()
		defer c.mu.Unlock()
		if failed || err != nil || len(c.calls) >= 32 || len(b) > 16384-c.size {
			c.invalid = true
			return
		}
		c.calls = append(c.calls, b)
		c.size += len(b)
	}()
	b, err = ciKitSnapshot(values)
}

func (c *ciKitCalls) MarshalJSON() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.invalid {
		return nil, ciKitOpaque
	}
	return ciJSON.Marshal(map[string]interface{}{"calls": c.calls})
}

func ciKitCallback(t ciReflect.Type, data []byte) (ciReflect.Value, interface{}) {
	var spec map[string]string
	if ciJSON.Unmarshal(data, &spec) != nil || len(spec) != 1 || spec["$callback"] != "zero" {
		return ciReflect.Value{}, nil
	}
	trace := &ciKitCalls{}
	fn := ciReflect.MakeFunc(t, func(args []ciReflect.Value) []ciReflect.Value {
		values := make([]interface{}, len(args))
		for i, v := range args {
			values[i] = v.Interface()
		}
		trace.add(values)
		out := make([]ciReflect.Value, t.NumOut())
		for i := range out {
			out[i] = ciReflect.Zero(t.Out(i))
		}
		return out
	})
	return fn, trace
}
`
