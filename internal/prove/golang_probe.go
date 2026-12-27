package prove

// The probe runs in the target package, so it can also exercise unexported
// functions. Its JSON round trip freezes results before another call can
// mutate them. It records only mutations relative to the decoded Go values.
const goProbeSource = `package %s

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
)

var ciKitFunctions = map[string]interface{}{
%s}

func TestCIKitProbe(t *testing.T) {
	var request struct {
		Name string
		Inputs []struct {
			Args []json.RawMessage
			Kwargs map[string]json.RawMessage
		}
	}
	if err := json.NewDecoder(os.Stdin).Decode(&request); err != nil {
		t.Fatal("invalid inputs")
	}
	fn := reflect.ValueOf(ciKitFunctions[request.Name])
	if !fn.IsValid() {
		t.Fatal("missing function")
	}
	inputs := request.Inputs
	results := make([]json.RawMessage, len(inputs))
	for i, input := range inputs {
		results[i] = json.RawMessage("{\"kind\":\"unsupported\",\"value\":null}")
		if len(input.Kwargs) == 0 {
			if out := ciKitInvoke(fn, input.Args); out != nil {
				results[i] = out
			}
		}
	}
	fmt.Println()
	fmt.Print("CIKIT-RESULT:")
	if err := json.NewEncoder(os.Stdout).Encode(results); err != nil {
		t.Fatal("encoding results")
	}
}

func ciKitInvoke(fn reflect.Value, raw []json.RawMessage) (result []byte) {
	running := false
	defer func() {
		if p := recover(); p != nil && running {
			result, _ = json.Marshal(map[string]interface{}{"kind":"throw","value":map[string]string{"panic":fmt.Sprint(p)}})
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
	args := make([]reflect.Value, len(raw))
	values := make([]interface{}, len(raw))
	for i, data := range raw {
		var typ reflect.Type
		if i < n {
			typ = ft.In(i)
		} else {
			typ = ft.In(n).Elem()
		}
		if bytes.Equal(data, []byte("null")) {
			switch typ.Kind() {
			case reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
			default:
				return nil
			}
		}
		ptr := reflect.New(typ)
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(ptr.Interface()); err != nil {
			return nil
		}
		args[i] = ptr.Elem()
		values[i] = args[i].Interface()
	}
	before, err := json.Marshal(values)
	if err != nil { return nil }
	running = true
	out := fn.Call(args)
	running = false
	after, err := json.Marshal(values)
	if err != nil { return nil }
	resp := map[string]interface{}{"kind":"return","value":nil}
	if !bytes.Equal(before, after) {
		resp["after"] = map[string]interface{}{"args":json.RawMessage(after)}
	}
	var callErr error
	if l := len(out); l > 0 && ft.Out(l-1) == reflect.TypeOf((*error)(nil)).Elem() {
		callErr, _ = out[l-1].Interface().(error)
		out = out[:l-1]
	}
	switch len(out) {
	case 0:
	case 1:
		resp["value"] = out[0].Interface()
	default:
		list := make([]interface{}, len(out))
		for i, v := range out { list[i] = v.Interface() }
		resp["value"] = list
	}
	if callErr != nil {
		resp["kind"] = "throw"
		resp["value"] = map[string]interface{}{"error":callErr.Error(), "result":resp["value"]}
	}
	result, _ = json.Marshal(resp)
	return result
}
`
