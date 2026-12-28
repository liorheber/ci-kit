package prove

// The probe runs in the target package, so it can also exercise unexported
// functions. Its JSON round trip freezes results before another call can
// mutate them. It records only mutations relative to the decoded Go values.
const goProbeSource = `package %s

import (
%s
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
	ciSync "sync"
	ciTesting "testing"
	ciTime "time"
	ciUTF8 "unicode/utf8"
	ciUnicode "unicode"
)

var ciKitFunctions = map[string]interface{}{
%s}

var ciKitWebArg func(ciReflect.Type, []byte) (ciReflect.Value, func() interface{})
var ciKitServeRequest func(ciReflect.Type, string) func(ciReflect.Value) interface{}
%s
` + goProbeDestination + goProbeCallbacks + goProbeStreams + goProbeChannels + `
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
	%s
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

// Capture the formatted diagnostic at the time of each call. Keep this
// fixture separate from testing.T so a failed assertion cannot terminate
// the probe. Unsupported methods (e.g. FailNow) must fail binding.
type ciKitDiagnostics struct {
	mu ciSync.Mutex
	messages []string
	size int
	invalid bool
}

func (d *ciKitDiagnostics) Helper() {}
func (d *ciKitDiagnostics) Errorf(format string, args ...interface{}) {
	msg := ciFmt.Sprintf(format, args...)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.invalid || len(d.messages) >= 32 || len(msg) > 16384-d.size || !ciUTF8.ValidString(msg) {
		d.invalid = true
		return
	}
	d.messages = append(d.messages, msg)
	d.size += len(msg)
}

// Marshal a snapshot separately. The recorder itself should not implement
// extra exported methods and accidentally satisfy unrelated interfaces.
type ciKitDiagnosticsSnapshot struct { d *ciKitDiagnostics }
func (s ciKitDiagnosticsSnapshot) MarshalJSON() ([]byte, error) {
	s.d.mu.Lock()
	defer s.d.mu.Unlock()
	if s.d.invalid {
		return nil, ciKitOpaque
	}
	return ciJSON.Marshal(map[string][]string{"diagnostics": s.d.messages})
}

// Track Close calls even when no bytes were consumed. Keep seekable
// readers distinct from writable buffers so the method sets are truthful.
type ciKitCloser struct { closes int }
func (c *ciKitCloser) Close() error { c.closes++; return nil }
type ciKitStream struct { *ciBytes.Buffer; ciKitCloser }
type ciKitReader struct { *ciBytes.Reader; ciKitCloser }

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
	// Also support local interfaces embedding standard stream methods.
	// Never replace an ordinary string bound to any, or guess how to
	// implement a custom method. Check the complete method set.
	if typ.Kind() == ciReflect.Interface && typ.NumMethod() != 0 {
		switch typ.Method(0).Name {
		case "Read", "ReadAt", "ReadByte", "ReadRune", "Write", "WriteByte", "WriteString", "ReadFrom", "WriteTo", "Seek", "Close":
			if ciReflect.TypeOf((*ciKitStream)(nil)).Implements(typ) {
				buf := &ciKitStream{Buffer: ciBytes.NewBufferString(s)}
				return buf, func() interface{} {
					return map[string]interface{}{"bytes": buf.Bytes(), "closes": buf.closes}
				}
			}
			if ciReflect.TypeOf((*ciKitReader)(nil)).Implements(typ) {
				r := &ciKitReader{Reader: ciBytes.NewReader([]byte(s))}
				return r, func() interface{} {
					pos, _ := r.Seek(0, ciIO.SeekCurrent)
					return map[string]interface{}{"position": pos, "closes": r.closes}
				}
			}
		}
	}
	return nil, nil
}

` + goProbeReflect + goProbeNumericResult + goProbeOptions + goProbeDynamic + goProbeVisibility + goProbeRead + `// A nil callback in an otherwise plain options struct makes json.Marshal
// reject the entire value. Preserve its nil state for comparison, but never
// report the same state for a live callback or inspect hidden fields.
func ciKitPlain(x interface{}) interface{} {
	if t, ok := x.(ciReflect.Type); ok {
		name := t.String()
		if t.PkgPath() != "" {
			name = t.PkgPath() + "." + t.Name()
		}
		return map[string]string{"$type": name}
	}
	if r, ok := x.(ciReflect.Value); ok {
		return ciKitReflected{r}
	}
	switch x.(type) {
	case []ciReflect.Value, []ciReflect.Type, map[string]ciReflect.Value, map[string]ciReflect.Type:
		return ciKitReflectCollection{ciReflect.ValueOf(x)}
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

// reflect.Call constructs a non-nil empty variadic slice. An ordinary
// Go call omitting the variadic parameter instead supplies a nil slice.
func ciKitCall(fn ciReflect.Value, args []ciReflect.Value) []ciReflect.Value {
	t := fn.Type()
	if t.IsVariadic() && len(args) == t.NumIn()-1 {
		return fn.CallSlice(append(args, ciReflect.Zero(t.In(len(args)))))
	}
	return fn.Call(args)
}

// Recheck constructor shape in the compiled package. A failed setup
// (including a constructor panic) is not a result of the target method.
func ciKitConstruct(typ ciReflect.Type, method string, kwargs map[string]ciJSON.RawMessage, raw ciJSON.RawMessage, storage map[int]ciKitReflected) (ciReflect.Value, ciReflect.Value) {
	var key, getter string
	var data []ciJSON.RawMessage
	var zero, observe ciReflect.Value
	base := typ
	if typ.Kind() == ciReflect.Ptr {
		base = typ.Elem()
	}
	if ciJSON.Unmarshal(kwargs["$new"], &key) != nil ||
		ciStrings.Contains(key, ".") || ciJSON.Unmarshal(raw, &data) != nil || data == nil || len(data) > 4 {
		return zero, zero
	}
	if !ciStrings.HasPrefix(key, "New") {
		tail, found := ciStrings.CutPrefix(key, "new")
		r, _ := ciUTF8.DecodeRuneInString(tail)
		if !found || !ciUnicode.IsUpper(r) {
			return zero, zero
		}
	}
	if len(kwargs) != 1 && (len(kwargs) != 2 || ciJSON.Unmarshal(kwargs["$observe"], &getter) != nil || getter == "") {
		return zero, zero
	}
	fn := ciReflect.ValueOf(ciKitFunctions[key])
	if !fn.IsValid() {
		return zero, zero
	}
	t := fn.Type()
	fixed := t.NumIn()
	if t.IsVariadic() {
		fixed--
	}
	if fixed != len(data) || t.NumOut() < 1 || t.NumOut() > 2 ||
		(t.NumOut() == 2 && t.Out(1) != ciReflect.TypeOf((*error)(nil)).Elem()) {
		return zero, zero
	}
	result := t.Out(0)
	if result.Kind() == ciReflect.Interface {
		m, ok := result.MethodByName(method)
		if !ok || m.PkgPath != "" || !ciReflect.PointerTo(base).Implements(result) {
			return zero, zero
		}
		if getter != "" {
			g, ok := result.MethodByName(getter)
			if !ok || g.PkgPath != "" {
				return zero, zero
			}
		}
	} else if result != base && result != ciReflect.PointerTo(base) {
		return zero, zero
	}
	args := make([]ciReflect.Value, len(data))
	for i, arg := range data {
		argType := t.In(i)
		args[i] = ciKitConstructorArg(argType, arg, base.PkgPath())
		if !args[i].IsValid() { return zero, zero }
		if (argType.Kind() == ciReflect.Ptr || argType.Kind() == ciReflect.Slice) && !args[i].IsNil() {
			storage[i] = ciKitReflected{args[i]}
		}
	}
	out := ciKitCall(fn, args)
	if (out[0].Kind() == ciReflect.Ptr && out[0].IsNil()) || (len(out) == 2 && !out[1].IsNil()) {
		return zero, zero
	}
	instance := out[0]
	if instance.Kind() == ciReflect.Interface {
		instance = instance.Elem()
		if !instance.IsValid() || (instance.Type() != base && instance.Type() != ciReflect.PointerTo(base)) ||
			(instance.Kind() == ciReflect.Ptr && instance.IsNil()) {
			return zero, zero
		}
	}
	if instance.Kind() != ciReflect.Ptr {
		copy := ciReflect.New(base)
		copy.Elem().Set(instance)
		instance = copy
	}
	if getter != "" {
		observe = instance.MethodByName(getter)
		if !observe.IsValid() || observe.Type().NumIn() != 0 || observe.Type().NumOut() != 1 {
			return zero, zero
		}
	}
	if typ == base {
		return instance.Elem(), observe
	}
	return instance, observe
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
	_, drain := kwargs["$drain"]
	if drain {
		if !typed || string(kwargs["$drain"]) != "true" || ft.NumOut() != 1 ||
			ft.Out(0).Kind() != ciReflect.Chan || ft.Out(0).ChanDir() == ciReflect.SendDir {
			return ciKitUnsupported("go_stream_unsupported")
		}
		delete(kwargs, "$drain")
	}
	var read func(ciReflect.Value) ciReflect.Value
	if data, ok := kwargs["$read"]; ok {
		if !typed || drain || kwargs["$serve"] != nil {
			return nil
		}
		read = ciKitReadResult(ft, data)
		if read == nil {
			return nil
		}
		delete(kwargs, "$read")
	}
	var serve func(ciReflect.Value) interface{}
	if data, ok := kwargs["$serve"]; ok {
		var target string
		if !typed || ciKitServeRequest == nil || ft.NumOut() != 1 || ciJSON.Unmarshal(data, &target) != nil {
			return nil
		}
		serve = ciKitServeRequest(ft.Out(0), target)
		if serve == nil {
			return nil
		}
		delete(kwargs, "$serve")
	}
	_, methodName, method := ciStrings.Cut(name, ".")
	offset := 0
	var constructor, receiver, getter ciReflect.Value
	var initArgs ciJSON.RawMessage
	var streams ciKitStreamSet
	if data, ok := kwargs["$streams"]; ok {
		stage = "go_receiver"
		var fields map[string]string
		if !typed || !method || len(kwargs) != 1 || ciJSON.Unmarshal(data, &fields) != nil {
			return nil
		}
		t := ft.In(0)
		if t.Kind() == ciReflect.Ptr {
			t = t.Elem()
		}
		makeStreams := ciKitStreamFactories[t]
		if makeStreams == nil {
			return nil
		}
		receiver, streams = makeStreams(fields)
		if !receiver.IsValid() || len(streams) == 0 {
			return nil
		}
		if ft.In(0) == t {
			receiver = receiver.Elem()
		}
		offset = 1
	} else if _, ok := kwargs["$new"]; ok {
		stage = "go_receiver"
		if !method || len(raw) == 0 {
			return nil
		}
		initArgs, raw, offset = raw[0], raw[1:], 1
	} else if len(kwargs) != 0 {
		// Go has no keyword arguments. Reserve directives outside the
		// receiver JSON contract and recheck the signature on replay.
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
	recorded := false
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
		if typed && len(data) > 0 && data[0] == '{' {
			if !ciKitDescriptorFits(typ, data) {
				return nil
			}
			if typ.Kind() == ciReflect.Interface && typ.NumMethod() == 0 {
				var spec map[string]ciJSON.RawMessage
				if ciJSON.Unmarshal(data, &spec) != nil { return nil }
				if _, present := spec["$as"]; present {
					v := ciKitDynamic(spec)
					if !v.IsValid() { return nil }
					if v.Kind() == ciReflect.Ptr || v.Kind() == ciReflect.Slice { recorded = true }
					args[i], values[i] = v, ciKitReflected{v}
					continue
				}
				if raw, present := spec["$out"]; present {
					var key string
					if len(spec) != 1 || ciJSON.Unmarshal(raw, &key) != nil { return nil }
					dest := ciKitDestination(key)
					if !dest.IsValid() { return nil }
					args[i], values[i] = dest, ciKitReflected{dest.Elem()}
					continue
				}
			}
			if ciKitWebArg != nil {
				if arg, snapshot := ciKitWebArg(typ, data); snapshot != nil {
					args[i], snapshots[i], values[i] = arg, snapshot, snapshot()
					// Requests alone give no record of the response.
					if typ.Kind() != ciReflect.Ptr { recorded = true }
					continue
				}
			}
			if typ.Kind() == ciReflect.Func {
				args[i], values[i] = ciKitCallback(typ, data)
				recorded = true
				if !args[i].IsValid() {
					return nil
				}
				continue
			}
		}
		if typed && typ.Kind() == ciReflect.Interface && typ.NumMethod() > 0 && len(data) > 0 && data[0] == '{' {
			var fields map[string]ciJSON.RawMessage
			if ciJSON.Unmarshal(data, &fields) != nil {
				return nil
			}
			if spec := fields["$interface"]; spec != nil {
				makeRecorder := ciKitRecorders[typ]
				var name string
				if len(fields) != 1 || makeRecorder == nil || ciJSON.Unmarshal(spec, &name) != nil || name != typ.Name() {
					return nil
				}
				trace := &ciKitCalls{}
				arg := ciReflect.ValueOf(makeRecorder(trace))
				if !arg.Type().Implements(typ) {
					return nil
				}
				args[i], values[i] = arg, trace
				recorded = true
				continue
			}
			if fields["$diagnostics"] != nil {
				d := &ciKitDiagnostics{}
				_, hasErrorf := typ.MethodByName("Errorf")
				if !hasErrorf || !ciReflect.TypeOf(d).Implements(typ) || len(fields) != 1 ||
					!ciBytes.Equal(fields["$diagnostics"], []byte("true")) {
					return nil
				}
				args[i] = ciReflect.ValueOf(d)
				values[i] = ciKitDiagnosticsSnapshot{d}
				recorded = true
				continue
			}
		}
		isType := typ == ciReflect.TypeOf((*ciReflect.Type)(nil)).Elem()
		if typ == ciReflect.TypeOf(ciReflect.Value{}) || (isType && !ciBytes.Equal(data, []byte("null"))) {
			value, ok := ciKitReflectArgument(data, typed, isType)
			if !ok {
				return nil
			}
			if isType {
				values[i] = value.Type()
			} else {
				if value.CanSet() || value.Kind() == ciReflect.Ptr { recorded = true }
				values[i] = value
			}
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
	if streams != nil {
		stage = "go_snapshot"
		snapshot := func() interface{} { return streams.snapshot(receiver) }
		args = append([]ciReflect.Value{receiver}, args...)
		values = append([]interface{}{snapshot()}, values...)
		snapshots = append([]func() interface{}{snapshot}, snapshots...)
	}
	// Track only storage supplied to the factory by the caller. Compare
	// against its post-construction state to isolate the target method.
	var storage map[int]ciKitReflected
	var initial []byte
	if initArgs != nil {
		stage = "go_receiver"
		storage = make(map[int]ciKitReflected)
		receiver, getter = ciKitConstruct(ft.In(0), methodName, kwargs, initArgs, storage)
		if !receiver.IsValid() || (!getter.IsValid() && ft.NumOut() == 0 && !recorded && len(storage) == 0) {
			return nil
		}
		if len(storage) != 0 {
			stage = "go_snapshot"
			b, err := ciJSON.Marshal(storage)
			if err != nil || len(b) > 16384 { return nil }
			initial = b
		}
		args = append([]ciReflect.Value{receiver}, args...)
		values = append([]interface{}{receiver.Interface()}, values...)
		snapshots = append([]func() interface{}{nil}, snapshots...)
	}
	stage = "go_snapshot"
	before, err := ciKitSnapshot(values)
	if err != nil {
		return nil
	}
	running = true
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
	out := ciKitCall(fn, args)
	if drain {
		running = false
		stage = "go_stream_unsupported"
		state, reason := ciKitDrain(out[0])
		if reason != "" {
			return ciKitUnsupported(reason)
		}
		out[0] = ciReflect.ValueOf(state)
		running = true
	}
	if serve != nil {
		if (out[0].Kind() == ciReflect.Interface || out[0].Kind() == ciReflect.Func || out[0].Kind() == ciReflect.Ptr) && out[0].IsNil() {
			stage = "go_result"
			return nil
		}
		out[0] = ciReflect.ValueOf(serve(out[0]))
		if !out[0].IsValid() {
			stage = "go_result"
			return nil
		}
	}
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
	if len(storage) != 0 {
		final, err := ciJSON.Marshal(storage)
		if err != nil || len(final) > 16384 { return nil }
		if !ciBytes.Equal(initial, final) {
			changes["constructor_args"] = ciJSON.RawMessage(final)
		} else if !getter.IsValid() && ft.NumOut() == 0 && !recorded &&
			ciBytes.Equal(before, after) && ciKitOnlyOptions(storage) {
			// An options pointer alone does not prove the method affected it.
			return nil
		}
	}
	stage = "go_result"
	if read != nil && (len(out) == 1 || out[1].IsNil()) {
		// A missing receiver or a failed observation is never a result
		// of the target call. Keep running false through the getter.
		out[0] = read(out[0])
		if !out[0].IsValid() {
			return nil
		}
	}
	if getter.IsValid() {
		changes["observed"] = ciKitResult(getter.Call(nil)[0])
		if !ciKitVisibleResult(changes["observed"]) {
			return nil
		}
	}
	resp := map[string]interface{}{"kind": "return", "value": nil}
	if !ciBytes.Equal(before, after) {
		changes["args"] = ciJSON.RawMessage(after)
	}
	observe(resp)
	numeric := map[int]string{}
	var callErr error
	if l := len(out); l > 0 && ft.Out(l-1) == ciReflect.TypeOf((*error)(nil)).Elem() {
		callErr, _ = out[l-1].Interface().(error)
		out = out[:l-1]
	}
	switch len(out) {
	case 0:
	case 1:
		resp["value"] = ciKitReturnValue(out[0], 0, numeric)
	default:
		list := make([]interface{}, len(out))
		for i, v := range out {
			list[i] = ciKitReturnValue(v, i, numeric)
		}
		resp["value"] = list
	}
	if !ciKitVisibleResult(resp["value"]) {
		return nil
	}
	if callErr != nil {
		resp["kind"] = "throw"
		resp["value"] = map[string]interface{}{"error": callErr.Error(), "result": resp["value"]}
	}
	if len(numeric) != 0 {
		changes["numeric_results"] = numeric
		resp["after"] = changes
	}
	result, _ = ciJSON.Marshal(resp)
	if len(numeric) != 0 && len(result) > 16384 { return nil }
	return result
}
`
