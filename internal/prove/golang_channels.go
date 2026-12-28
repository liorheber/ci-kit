package prove

import "go/ast"

// Only generate observations of a sole receive-capable result. Keep supplied
// calls intact. A method's constructor or writer setup must survive replay.
func (s *goSeeds) channelInputs(fn *ast.FuncDecl, inputs []Input) []Input {
	if fn.Type.Results.NumFields() != 1 {
		return inputs
	}
	ch, ok := s.callbackType(fn.Type.Results.List[0].Type).(*ast.ChanType)
	if !ok || ch.Dir&ast.RECV == 0 {
		return inputs
	}
	out := inputs[:0]
	const maxDrains = 12
	drains := 0
	for _, in := range inputs {
		if in.Source != "generated" {
			out = append(out, in)
			continue
		}
		if drains >= maxDrains {
			continue
		}
		setup := map[string]any{"$drain": true}
		for k, v := range in.Kwargs {
			setup[k] = v
		}
		in.Typed, in.Kwargs = true, setup
		out = append(out, in)
		drains++
	}
	return out
}

// A producer or its String method may block forever. Each independent drain
// runs in its own probe process. Only a closed, completely captured stream
// counts as a result. Never close a channel owned by the target.
const goProbeChannels = `
func ciKitDrain(v ciReflect.Value) (interface{}, string) {
	if v.IsNil() {
		return nil, "go_stream_pending"
	}
	type observation struct {
		items []ciJSON.RawMessage
		reason string
	}
	done := make(chan observation, 1)
	timer := ciTime.NewTimer(100 * ciTime.Millisecond)
	defer timer.Stop()
	go func() {
		result := observation{items: []ciJSON.RawMessage{}, reason: "go_stream_unsupported"}
		defer func() {
			if recover() != nil {
				result.reason = "go_stream_unsupported"
			}
			done <- result
		}()
		size := 0
		for {
			item, open := v.Recv()
			if !open {
				result.reason = ""
				return
			}
			if len(result.items) >= 64 {
				result.reason = "go_stream_limit"
				return
			}
			raw, err := ciKitStreamItem(item)
			if err != nil {
				return
			}
			if len(raw) > 16384-size {
				result.reason = "go_stream_limit"
				return
			}
			size += len(raw)
			result.items = append(result.items, raw)
		}
	}()
	select {
	case result := <-done:
		if result.reason != "" {
			return nil, result.reason
		}
		return map[string]interface{}{"closed":true, "items":result.items}, ""
	case <-timer.C:
		return nil, "go_stream_timeout"
	}
}

// Preserve concrete types and reject opaque data. A struct with hidden
// fields may expose a public String method. Compare only that projection
// and its visible fields. Never use a default formatter for private data.
func ciKitStreamItem(v ciReflect.Value) ([]byte,error) {
	for v.Kind() == ciReflect.Interface && !v.IsNil() {
		v = v.Elem()
	}
	obj := v
	if obj.Kind() == ciReflect.Ptr && !obj.IsNil() {
		obj = obj.Elem()
	}
	if obj.Kind() == ciReflect.Struct {
		if obj.NumField() > 4096 {
			return nil, ciKitOpaque
		}
		hidden := false
		fields := map[string]interface{}{}
		for i:=0; i<obj.NumField(); i++ {
			f := obj.Type().Field(i)
			if f.PkgPath != "" || f.Tag.Get("json") == "-" {
				hidden = true
				continue
			}
			fields[f.Name] = ciKitReflected{obj.Field(i)}
		}
		if hidden {
			stringer, ok := v.Interface().(ciFmt.Stringer)
			if !ok {
				return nil, ciKitOpaque
			}
			s := stringer.String()
			if !ciUTF8.ValidString(s) {
				return nil, ciKitOpaque
			}
			return ciJSON.Marshal(map[string]interface{}{"$string":s, "fields":fields})
		}
	}
	return ciJSON.Marshal(ciKitReflected{v})
}
`
