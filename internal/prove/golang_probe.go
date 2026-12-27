package prove

// The probe runs in the target package, so it can also exercise unexported
// functions. Its JSON round trip freezes results before another call can
// mutate them. It records only mutations relative to the decoded Go values.
const goProbeSource = `package %s

import (
	ciBytes "bytes"
	ciContext "context"
	ciJSON "encoding/json"
	ciErrors "errors"
	ciFmt "fmt"
	ciIO "io"
	ciOS "os"
	ciReflect "reflect"
	ciStrings "strings"
	ciTesting "testing"
)

var ciKitFunctions = map[string]interface{}{
%s}

func TestCIKitProbe(t *ciTesting.T) {
	var request struct {
		Name   string
		Inputs []struct {
			Step   string
			Args   []ciJSON.RawMessage
			Kwargs map[string]ciJSON.RawMessage
		}
	}
	if err := ciJSON.NewDecoder(ciOS.Stdin).Decode(&request); err != nil {
		t.Fatal("invalid inputs")
	}
	fn := ciReflect.ValueOf(ciKitFunctions[request.Name])
	if !fn.IsValid() {
		t.Fatal("missing function")
	}
	inputs := request.Inputs
	results := make([]ciJSON.RawMessage, len(inputs))
	for i, input := range inputs {
		results[i] = ciJSON.RawMessage("{\"kind\":\"unsupported\",\"value\":null}")
		if len(input.Kwargs) == 0 {
			call := fn
			if input.Step != "" {
				call = ciReflect.ValueOf(ciKitFunctions[input.Step])
				if !call.IsValid() {
					continue
				}
			}
			if out := ciKitInvoke(call, input.Args); out != nil {
				results[i] = out
			}
		}
	}
	ciFmt.Println()
	ciFmt.Print("CIKIT-RESULT:")
	if err := ciJSON.NewEncoder(ciOS.Stdout).Encode(results); err != nil {
		t.Fatal("encoding results")
	}
}

// These named standard library types have no useful JSON representation.
// A string is the initial stream content. Preserve any unread/written bytes
// so an equal return value cannot hide an observable change in a stream.
func ciKitStandard(typ ciReflect.Type, s string) (interface{}, func() interface{}) {
	switch typ {
	case ciReflect.TypeOf((*ciContext.Context)(nil)).Elem():
		if s == "background" {
			return ciContext.Background(), func() interface{} { return s }
		}
	case ciReflect.TypeOf((*error)(nil)).Elem():
		return ciErrors.New(s), func() interface{} { return s }
	case ciReflect.TypeOf((*ciIO.Reader)(nil)).Elem(), ciReflect.TypeOf((*ciIO.Writer)(nil)).Elem(),
		ciReflect.TypeOf((*ciIO.ReadWriter)(nil)).Elem(), ciReflect.TypeOf((*ciBytes.Buffer)(nil)):
		buf := ciBytes.NewBufferString(s)
		return buf, func() interface{} { return map[string]interface{}{"bytes": buf.Bytes()} }
	case ciReflect.TypeOf((*ciStrings.Reader)(nil)):
		r := ciStrings.NewReader(s)
		return r, func() interface{} {
			pos, _ := r.Seek(0, ciIO.SeekCurrent)
			return map[string]interface{}{"position": pos}
		}
	case ciReflect.TypeOf((*ciBytes.Reader)(nil)), ciReflect.TypeOf((*ciIO.ReadSeeker)(nil)).Elem():
		r := ciBytes.NewReader([]byte(s))
		return r, func() interface{} {
			pos, _ := r.Seek(0, ciIO.SeekCurrent)
			return map[string]interface{}{"position": pos}
		}
	}
	return nil, nil
}

func ciKitInvoke(fn ciReflect.Value, raw []ciJSON.RawMessage) (result []byte) {
	running := false
	defer func() {
		if p := recover(); p != nil && running {
			result, _ = ciJSON.Marshal(map[string]interface{}{"kind": "throw", "value": map[string]string{"panic": ciFmt.Sprint(p)}})
		}
	}()
	ft := fn.Type()
	n := ft.NumIn()
	if ft.IsVariadic() {
		n--
	}
	if len(raw) < n || (!ft.IsVariadic() && len(raw) != n) {
		return nil
	}
	args := make([]ciReflect.Value, len(raw))
	values := make([]interface{}, len(raw))
	snapshots := make([]func() interface{}, len(raw))
	for i, data := range raw {
		var typ ciReflect.Type
		if i < n {
			typ = ft.In(i)
		} else {
			typ = ft.In(n).Elem()
		}
		if ciBytes.Equal(data, []byte("null")) {
			switch typ.Kind() {
			case ciReflect.Interface, ciReflect.Map, ciReflect.Ptr, ciReflect.Slice:
			default:
				return nil
			}
		}
		if len(data) > 0 && data[0] == '"' {
			var s string
			if ciJSON.Unmarshal(data, &s) == nil {
				if arg, snapshot := ciKitStandard(typ, s); snapshot != nil {
					args[i] = ciReflect.ValueOf(arg)
					snapshots[i] = snapshot
					values[i] = snapshot()
					continue
				}
			}
		}
		ptr := ciReflect.New(typ)
		dec := ciJSON.NewDecoder(ciBytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(ptr.Interface()); err != nil {
			return nil
		}
		args[i] = ptr.Elem()
		values[i] = args[i].Interface()
	}
	before, err := ciJSON.Marshal(values)
	if err != nil {
		return nil
	}
	running = true
	out := fn.Call(args)
	running = false
	for i, snapshot := range snapshots {
		if snapshot != nil {
			values[i] = snapshot()
		}
	}
	after, err := ciJSON.Marshal(values)
	if err != nil {
		return nil
	}
	resp := map[string]interface{}{"kind": "return", "value": nil}
	if !ciBytes.Equal(before, after) {
		resp["after"] = map[string]interface{}{"args": ciJSON.RawMessage(after)}
	}
	var callErr error
	if l := len(out); l > 0 && ft.Out(l-1) == ciReflect.TypeOf((*error)(nil)).Elem() {
		callErr, _ = out[l-1].Interface().(error)
		out = out[:l-1]
	}
	switch len(out) {
	case 0:
	case 1:
		resp["value"] = out[0].Interface()
	default:
		list := make([]interface{}, len(out))
		for i, v := range out {
			list[i] = v.Interface()
		}
		resp["value"] = list
	}
	if callErr != nil {
		resp["kind"] = "throw"
		resp["value"] = map[string]interface{}{"error": callErr.Error(), "result": resp["value"]}
	}
	result, _ = ciJSON.Marshal(resp)
	return result
}
`
