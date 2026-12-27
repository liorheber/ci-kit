package prove

// Only probes for packages that already use net/http pay the dependency and
// compilation cost. NewRequest and NewRecorder do not start a server.
const goProbeHTTPImports = `
	ciHTTP "net/http"
	ciHTTPTest "net/http/httptest"
`
const goProbeHTTP = `
var ciKitHTTPHandler = ciReflect.TypeOf((*ciHTTP.Handler)(nil)).Elem()
var ciKitHTTPFunc = ciReflect.TypeOf(ciHTTP.HandlerFunc(nil))

func ciKitRequestState(r *ciHTTP.Request) interface{} {
	if r == nil {
		return nil
	}
	var url interface{}
	if r.URL != nil {
		url = r.URL.String()
	}
	return map[string]interface{}{"method": r.Method, "url": url, "host": r.Host, "header": r.Header}
}

func ciKitRecorderState(w *ciHTTPTest.ResponseRecorder) map[string]interface{} {
	resp := w.Result()
	var body interface{}
	if ciUTF8.Valid(w.Body.Bytes()) {
		body = w.Body.String()
	} else {
		body = map[string][]byte{"$bytes": w.Body.Bytes()}
	}
	return map[string]interface{}{"status": resp.StatusCode, "header": resp.Header, "body": body}
}

func ciKitHTTPArg(t ciReflect.Type, data []byte) (ciReflect.Value, func() interface{}) {
	var spec map[string]ciJSON.RawMessage
	if ciJSON.Unmarshal(data, &spec) != nil || len(spec) != 1 {
		return ciReflect.Value{}, nil
	}
	switch {
	case t == ciReflect.TypeOf((*ciHTTP.Request)(nil)):
		var target string
		if ciJSON.Unmarshal(spec["$request"], &target) == nil && ciKitPath(target) {
			r := ciHTTPTest.NewRequest("GET", target, nil)
			return ciReflect.ValueOf(r), func() interface{} { return ciKitRequestState(r) }
		}
	case t == ciReflect.TypeOf((*ciHTTP.ResponseWriter)(nil)).Elem():
		if string(spec["$response"]) == "true" {
			w := ciHTTPTest.NewRecorder()
			// Result caches its header snapshot. Never call it on the live
			// recorder before the handler has run.
			first := true
			return ciReflect.ValueOf(w), func() interface{} {
				if first {
					first = false
					return ciKitRecorderState(ciHTTPTest.NewRecorder())
				}
				return ciKitRecorderState(w)
			}
		}
	case t == ciKitHTTPHandler || t.ConvertibleTo(ciKitHTTPFunc):
		if string(spec["$handler"]) == "true" {
			trace := &ciKitCalls{}
			v := ciReflect.ValueOf(ciHTTP.HandlerFunc(func(w ciHTTP.ResponseWriter, r *ciHTTP.Request) {
				trace.add([]interface{}{ciKitRequestState(r)})
				w.WriteHeader(204)
			}))
			if t != ciKitHTTPHandler {
				v = v.Convert(t)
			}
			return v, func() interface{} { return trace }
		}
	}
	return ciReflect.Value{}, nil
}

func ciKitPath(s string) bool {
	return len(s) <= 2048 && ciStrings.HasPrefix(s, "/") && !ciStrings.ContainsAny(s, " \t\r\n")
}

func init() {
	ciKitWebArg = ciKitHTTPArg
	ciKitServeRequest = func(t ciReflect.Type, target string) func(ciReflect.Value) interface{} {
		// Some factories return a middleware function, which in turn
		// wraps a downstream handler. Check both signatures before calling.
		var next ciReflect.Value
		var trace func() interface{}
		if t.Kind() == ciReflect.Func && t.NumIn() == 1 && t.NumOut() == 1 && !t.IsVariadic() {
			if t.In(0) != ciKitHTTPHandler && !t.In(0).ConvertibleTo(ciKitHTTPFunc) {
				return nil
			}
			next, trace = ciKitHTTPArg(t.In(0), []byte("{\"$handler\":true}"))
			t = t.Out(0)
		}
		if !ciKitPath(target) || (!t.Implements(ciKitHTTPHandler) && !t.ConvertibleTo(ciKitHTTPFunc)) {
			return nil
		}
		req := ciHTTPTest.NewRequest("GET", target, nil)
		return func(v ciReflect.Value) interface{} {
			if trace != nil {
				v = v.Call([]ciReflect.Value{next})[0]
				if (v.Kind() == ciReflect.Interface || v.Kind() == ciReflect.Func || v.Kind() == ciReflect.Ptr) && v.IsNil() {
					return nil
				}
			}
			if !v.Type().Implements(ciKitHTTPHandler) {
				v = v.Convert(ciKitHTTPFunc)
			}
			handler := v.Interface().(ciHTTP.Handler)
			w := ciHTTPTest.NewRecorder()
			handler.ServeHTTP(w, req)
			state := ciKitRecorderState(w)
			if trace != nil {
				state["downstream"] = trace()
			}
			return state
		}
	}
}
`
