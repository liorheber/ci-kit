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
	ciMath "math"
	ciOS "os"
	ciReflect "reflect"
	ciSort "sort"
	ciStrconv "strconv"
	ciStrings "strings"
	ciTesting "testing"
	ciUTF8 "unicode/utf8"
)

var ciKitFunctions = map[string]interface{}{
%s}

func TestCIKitProbe(t *ciTesting.T) {
	var request struct {
		Name   string
		Inputs []struct {
			Step   string
			Typed  bool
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
		results[i] = ciKitUnsupported("go_argument")
		name, call := request.Name, fn
		if input.Step != "" {
			name = input.Step
			call = ciReflect.ValueOf(ciKitFunctions[name])
			if !call.IsValid() {
				continue
			}
		}
		results[i] = ciKitInvoke(call, name, input.Args, input.Kwargs, input.Typed)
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

// Use native numbers in reflect.ValueOf, including inside []interface{}
// and map[string]interface{}. Never round integer tokens through float64.
func ciKitReflectInput(x interface{}) (interface{}, error) {
	switch v := x.(type) {
	case ciJSON.Number:
		if ciStrings.ContainsAny(string(v), ".eE") {
			return v.Float64()
		}
		if n, err := v.Int64(); err == nil {
			if int64(int(n)) == n {
				return int(n), nil
			}
			return n, nil
		}
		return ciStrconv.ParseUint(string(v), 10, 64)
	case []interface{}:
		for i, item := range v {
			n, err := ciKitReflectInput(item)
			if err != nil {
				return nil, err
			}
			v[i] = n
		}
	case map[string]interface{}:
		for k, item := range v {
			n, err := ciKitReflectInput(item)
			if err != nil {
				return nil, err
			}
			v[k] = n
		}
	}
	return x, nil
}

// StructOf caches its types. Limit descriptors to small, flat structs and
// give fields a stable order for Field(i) and type-sensitive snapshots.
func ciKitReflectStruct(raw interface{}) (interface{}, bool) {
	fields, ok := raw.(map[string]interface{})
	if !ok || len(fields) > 8 {
		return nil, false
	}
	var names []string
	for name, value := range fields {
		if len(name) == 0 || len(name) > 32 || name[0] < 'A' || name[0] > 'Z' {
			return nil, false
		}
		for _, c := range name[1:] {
			if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
				return nil, false
			}
		}
		switch value.(type) {
		case bool, string, int, int64, uint64, float64:
		default:
			return nil, false
		}
		names = append(names, name)
	}
	ciSort.Strings(names)
	decl := make([]ciReflect.StructField, len(names))
	for i, name := range names {
		decl[i] = ciReflect.StructField{Name: name, Type: ciReflect.TypeOf(fields[name])}
	}
	v := ciReflect.New(ciReflect.StructOf(decl)).Elem()
	for i, name := range names {
		v.Field(i).Set(ciReflect.ValueOf(fields[name]))
	}
	return v.Interface(), true
}

// A keyed Go literal uses exported Go names even when a struct has
// wire tags. Translate only unambiguous direct fields. Keep the original
// JSON contract for custom codecs, embedded fields and unknown keys.
func ciKitStructInput(typ ciReflect.Type, data []byte) []byte {
	if len(data) == 0 || data[0] != '{' {
		return data
	}
	if typ.Kind() == ciReflect.Ptr {
		typ = typ.Elem()
	}
	if typ.Kind() != ciReflect.Struct || ciReflect.PointerTo(typ).Implements(ciReflect.TypeOf((*ciJSON.Unmarshaler)(nil)).Elem()) {
		return data
	}
	var fields map[string]ciJSON.RawMessage
	if ciJSON.Unmarshal(data, &fields) != nil {
		return data
	}
	aliases := map[string]string{}
	wire := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Anonymous {
			return data
		}
		if f.PkgPath != "" {
			continue
		}
		tag, _, _ := ciStrings.Cut(f.Tag.Get("json"), ",")
		if tag == "-" {
			continue
		}
		if tag == "" {
			tag = f.Name
		}
		key := ciStrings.ToLower(tag)
		if wire[key] {
			return data
		}
		wire[key] = true
		aliases[f.Name] = tag
	}
	changed := false
	for k, v := range fields {
		dest, ok := aliases[k]
		if !ok || wire[ciStrings.ToLower(k)] {
			continue
		}
		for other := range fields {
			if ciStrings.EqualFold(dest, other) {
				return data
			}
		}
		delete(fields, k)
		fields[dest] = v
		changed = true
	}
	if !changed {
		return data
	}
	b, _ := ciJSON.Marshal(fields)
	return b
}

// reflect.Value itself marshals as {}. Capture the concrete type at each
// level, even across an interface, without invoking user-defined codecs.
// Reject opaque or cyclic data instead of comparing incomplete snapshots.
type ciKitReflected struct{ v ciReflect.Value }

var ciKitOpaque = ciErrors.New("unsupported reflected value")

func (r ciKitReflected) MarshalJSON() ([]byte, error) {
	budget := 4096
	data, err := ciKitReflectData(r.v, 0, &budget)
	if err != nil {
		return nil, err
	}
	return ciJSON.Marshal(data)
}

func ciKitReflectData(v ciReflect.Value, depth int, budget *int) (interface{}, error) {
	if !v.IsValid() {
		return map[string]interface{}{"$reflect": nil}, nil
	}
	if !v.CanInterface() || depth > 32 || *budget <= 0 {
		return nil, ciKitOpaque
	}
	(*budget)--
	t := v.Type()
	name := t.String()
	if t.PkgPath() != "" {
		name = t.PkgPath() + "." + t.Name()
	}
	result := map[string]interface{}{"$reflect": name, "value": nil}
	if v.CanSet() {
		result["settable"] = true
	}
	switch v.Kind() {
	case ciReflect.Bool:
		result["value"] = v.Bool()
	case ciReflect.String:
		if !ciUTF8.ValidString(v.String()) {
			return nil, ciKitOpaque
		}
		result["value"] = v.String()
	case ciReflect.Int, ciReflect.Int8, ciReflect.Int16, ciReflect.Int32, ciReflect.Int64:
		result["value"] = v.Int()
	case ciReflect.Uint, ciReflect.Uint8, ciReflect.Uint16, ciReflect.Uint32, ciReflect.Uint64, ciReflect.Uintptr:
		result["value"] = v.Uint()
	case ciReflect.Float32, ciReflect.Float64:
		result["value"] = ciKitFloat(v.Float())
	case ciReflect.Complex64, ciReflect.Complex128:
		c := v.Complex()
		result["value"] = []interface{}{ciKitFloat(real(c)), ciKitFloat(imag(c))}
	case ciReflect.Interface, ciReflect.Ptr:
		if !v.IsNil() {
			child, err := ciKitReflectData(v.Elem(), depth+1, budget)
			if err != nil {
				return nil, err
			}
			result["value"] = child
		}
	case ciReflect.Slice, ciReflect.Array:
		if v.Kind() == ciReflect.Slice && v.IsNil() {
			break
		}
		if v.Len() > *budget {
			return nil, ciKitOpaque
		}
		items := make([]interface{}, v.Len())
		for i := range items {
			child, err := ciKitReflectData(v.Index(i), depth+1, budget)
			if err != nil {
				return nil, err
			}
			items[i] = child
		}
		result["value"] = items
	case ciReflect.Map:
		if v.IsNil() {
			break
		}
		if t.Key().Kind() != ciReflect.String || v.Len() > *budget {
			return nil, ciKitOpaque
		}
		items := map[string]interface{}{}
		iter := v.MapRange()
		for iter.Next() {
			key := iter.Key().String()
			if !ciUTF8.ValidString(key) {
				return nil, ciKitOpaque
			}
			child, err := ciKitReflectData(iter.Value(), depth+1, budget)
			if err != nil {
				return nil, err
			}
			items[key] = child
		}
		result["value"] = items
	case ciReflect.Struct:
		items := map[string]interface{}{}
		for i := 0; i < v.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" || f.Tag.Get("json") == "-" {
				return nil, ciKitOpaque
			}
			child, err := ciKitReflectData(v.Field(i), depth+1, budget)
			if err != nil {
				return nil, err
			}
			items[f.Name] = child
		}
		result["value"] = items
	default:
		return nil, ciKitOpaque
	}
	return result, nil
}

// A nil callback in an otherwise plain options struct makes json.Marshal
// reject the entire value. Preserve its nil state for comparison, but never
// report the same state for a live callback or inspect hidden fields.
func ciKitPlain(x interface{}) interface{} {
	if r, ok := x.(ciReflect.Value); ok {
		return ciKitReflected{r}
	}
	v := ciReflect.ValueOf(x)
	if !v.IsValid() {
		return nil
	}
	if v.Kind() == ciReflect.Ptr {
		if v.IsNil() {
			return x
		}
		v = v.Elem()
	}
	if v.Kind() != ciReflect.Struct {
		return x
	}
	t := v.Type()
	found := false
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" || f.Anonymous || f.Tag.Get("json") != "" {
			return x
		}
		switch f.Type.Kind() {
		case ciReflect.Func, ciReflect.Chan:
			if !v.Field(i).IsNil() {
				return x
			}
			found = true
		}
	}
	if !found || ciReflect.PointerTo(t).Implements(ciReflect.TypeOf((*ciJSON.Marshaler)(nil)).Elem()) ||
		ciReflect.PointerTo(t).Implements(ciReflect.TypeOf((*interface{ MarshalText() ([]byte, error) })(nil)).Elem()) {
		return x
	}
	m := map[string]interface{}{}
	for i := 0; i < t.NumField(); i++ {
		f := v.Field(i)
		k := t.Field(i).Name
		switch f.Kind() {
		case ciReflect.Func, ciReflect.Chan:
			m[k] = nil
		default:
			m[k] = f.Interface()
		}
	}
	return m
}

func ciKitSnapshot(values []interface{}) ([]byte, error) {
	visible := make([]interface{}, len(values))
	for i, v := range values {
		visible[i] = ciKitPlain(v)
	}
	return ciJSON.Marshal(visible)
}

func ciKitFloat(x float64) interface{} {
	if ciMath.IsInf(x, 0) || ciMath.IsNaN(x) {
		return map[string]string{"$float": ciFmt.Sprint(x)}
	}
	return x
}

// Preserve a named scalar's own encoding when present. Handle IEEE values
// and complex scalars without treating an ordinary string as a number.
func ciKitResult(v ciReflect.Value) interface{} {
	x := v.Interface()
	if _, ok := x.(ciJSON.Marshaler); ok {
		return x
	}
	if _, ok := x.(interface{ MarshalText() ([]byte, error) }); ok {
		return x
	}
	switch v.Kind() {
	case ciReflect.Complex64, ciReflect.Complex128:
		c := v.Complex()
		return map[string]interface{}{"$complex": []interface{}{ciKitFloat(real(c)), ciKitFloat(imag(c))}}
	case ciReflect.Float32, ciReflect.Float64:
		f := v.Float()
		if ciMath.IsInf(f, 0) || ciMath.IsNaN(f) {
			return ciKitFloat(f)
		}
	}
	return ciKitPlain(x)
}

func ciKitUnsupported(stage string) []byte {
	b, _ := ciJSON.Marshal(map[string]string{"kind": "unsupported", "value": stage})
	return b
}

func ciKitInvoke(fn ciReflect.Value, name string, raw []ciJSON.RawMessage, kwargs map[string]ciJSON.RawMessage, typed bool) (result []byte) {
	stage := "go_argument"
	running := false
	var writer *ciBytes.Buffer
	changes := map[string]interface{}{}
	observe := func(resp map[string]interface{}) {
		if writer != nil {
			changes["writer"] = writer.Bytes()
		}
		if len(changes) > 0 {
			resp["after"] = changes
		}
	}
	defer func() {
		if p := recover(); p != nil && running {
			resp := map[string]interface{}{"kind": "throw", "value": map[string]string{"panic": ciFmt.Sprint(p)}}
			observe(resp)
			result, _ = ciJSON.Marshal(resp)
		}
		if len(result) == 0 {
			result = ciKitUnsupported(stage)
		}
	}()
	ft := fn.Type()
	_, methodName, method := ciStrings.Cut(name, ".")
	offset := 0
	var constructor ciReflect.Value
	if len(kwargs) != 0 {
		// Go has no keyword arguments. Reserve this single directive outside
		// the receiver JSON contract, and recheck the signature on replay.
		var key string
		if !method || len(kwargs) != 1 || ciJSON.Unmarshal(kwargs["$writer"], &key) != nil {
			return nil
		}
		stage = "go_receiver"
		constructor = ciReflect.ValueOf(ciKitFunctions[key])
		if !ciStrings.HasPrefix(key, "New") || ciStrings.Contains(key, ".") || !constructor.IsValid() {
			return nil
		}
		ct := constructor.Type()
		if ct.NumIn() != 1 || ct.In(0) != ciReflect.TypeOf((*ciIO.Writer)(nil)).Elem() ||
			ct.NumOut() != 1 || ct.Out(0).Kind() != ciReflect.Ptr ||
			(ct.Out(0) != ft.In(0) && ct.Out(0).Elem() != ft.In(0)) {
			return nil
		}
		offset = 1
	}
	stage = "go_argument"
	n := ft.NumIn()
	if ft.IsVariadic() {
		n--
	}
	if len(raw)+offset < n || (!ft.IsVariadic() && len(raw)+offset != n) {
		return nil
	}
	args := make([]ciReflect.Value, len(raw))
	values := make([]interface{}, len(raw))
	snapshots := make([]func() interface{}, len(raw))
	for i, data := range raw {
		stage = "go_argument"
		if method && i+offset == 0 {
			stage = "go_receiver"
		}
		var typ ciReflect.Type
		if i+offset < n {
			typ = ft.In(i+offset)
		} else {
			typ = ft.In(n).Elem()
		}
		if typ == ciReflect.TypeOf(ciReflect.Value{}) {
			var x interface{}
			dec := ciJSON.NewDecoder(ciBytes.NewReader(data))
			dec.UseNumber()
			if dec.Decode(&x) != nil {
				return nil
			}
			x, err := ciKitReflectInput(x)
			if err != nil {
				return nil
			}
			if obj, ok := x.(map[string]interface{}); typed && ok {
				if fields, present := obj["$struct"]; present {
					if len(obj) != 1 {
						return nil
					}
					x, ok = ciKitReflectStruct(fields)
					if !ok {
						return nil
					}
				}
			}
			values[i] = ciReflect.ValueOf(x)
			args[i] = ciReflect.ValueOf(values[i])
			continue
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
		dec := ciJSON.NewDecoder(ciBytes.NewReader(ciKitStructInput(typ, data)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(ptr.Interface()); err != nil {
			return nil
		}
		args[i] = ptr.Elem()
		values[i] = args[i].Interface()
	}
	stage = "go_snapshot"
	before, err := ciKitSnapshot(values)
	if err != nil {
		return nil
	}
	running = true
	var receiver ciReflect.Value
	if constructor.IsValid() {
		stage = "go_receiver"
		writer = ciBytes.NewBuffer([]byte{})
		receiver = constructor.Call([]ciReflect.Value{ciReflect.ValueOf(writer)})[0]
		if receiver.IsNil() {
			return nil
		}
		arg := receiver
		if arg.Type() != ft.In(0) {
			arg = arg.Elem()
		}
		args = append([]ciReflect.Value{arg}, args...)
	}
	out := fn.Call(args)
	if writer != nil && methodName != "Flush" {
		switch f := receiver.Interface().(type) {
		case interface{ Flush() error }:
			if err := f.Flush(); err != nil {
				changes["flush_error"] = err.Error()
			}
		case interface{ Flush() }:
			f.Flush()
		default:
			if receiver.MethodByName("Flush").IsValid() {
				return nil
			}
		}
	}
	running = false
	stage = "go_snapshot"
	for i, snapshot := range snapshots {
		if snapshot != nil {
			values[i] = snapshot()
		}
	}
	after, err := ciKitSnapshot(values)
	if err != nil {
		return nil
	}
	stage = "go_result"
	resp := map[string]interface{}{"kind": "return", "value": nil}
	if !ciBytes.Equal(before, after) {
		changes["args"] = ciJSON.RawMessage(after)
	}
	observe(resp)
	var callErr error
	if l := len(out); l > 0 && ft.Out(l-1) == ciReflect.TypeOf((*error)(nil)).Elem() {
		callErr, _ = out[l-1].Interface().(error)
		out = out[:l-1]
	}
	switch len(out) {
	case 0:
	case 1:
		resp["value"] = ciKitResult(out[0])
	default:
		list := make([]interface{}, len(out))
		for i, v := range out {
			list[i] = ciKitResult(v)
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
