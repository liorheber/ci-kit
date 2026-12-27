package prove

// Validate the entire graph independently in each compiled revision,
// including omitted fields. Avoid implicit conversions, private fields,
// custom codecs and unknown keys that encoding/json might otherwise ignore.
const goProbeOptions = `
func ciKitOption(t ciReflect.Type, raw []byte, pkg string, depth int, budget *int) ciReflect.Value {
	var invalid ciReflect.Value
	if len(raw) > 8192 || t.Size() > 16384 || ciBytes.Equal(raw, []byte("null")) || (t.PkgPath() != "" && t.PkgPath() != pkg) {
		return invalid
	}
	ptr := ciReflect.PointerTo(t)
	if ciKitEncoded(ptr) || ptr.Implements(ciReflect.TypeOf((*ciJSON.Unmarshaler)(nil)).Elem()) ||
		ptr.Implements(ciReflect.TypeOf((*interface{ UnmarshalText([]byte) error })(nil)).Elem()) {
		return invalid
	}
	if t.Kind() != ciReflect.Struct {
		k := t.Kind()
		if k != ciReflect.String && !(k >= ciReflect.Bool && k <= ciReflect.Float64 && k != ciReflect.Uintptr) {
			return invalid
		}
		p := ciReflect.New(t)
		if raw != nil && ciJSON.Unmarshal(raw, p.Interface()) != nil {
			return invalid
		}
		return p.Elem()
	}
	if depth >= 3 || t.Name() == "" || t.PkgPath() != pkg || t.NumField() == 0 ||
		t.NumField() > 12 || t.NumField() > *budget {
		return invalid
	}
	*budget -= t.NumField()
	var fields map[string]ciJSON.RawMessage
	if raw != nil && (ciJSON.Unmarshal(raw, &fields) != nil || fields == nil) {
		return invalid
	}
	seen := map[string]bool{}
	v := ciReflect.New(t).Elem()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag, flags, _ := ciStrings.Cut(f.Tag.Get("json"), ",")
		if f.PkgPath != "" || f.Anonymous || tag == "-" || seen[f.Name] || (tag != "" && seen[tag]) ||
			(flags != "" && flags != "omitempty" && flags != "omitzero") {
			return invalid
		}
		seen[f.Name] = true
		data := fields[f.Name]
		delete(fields, f.Name)
		if tag != "" && tag != f.Name {
			seen[tag] = true
			if b := fields[tag]; b != nil {
				if data != nil { return invalid }
				data = b
				delete(fields, tag)
			}
		}
		child := ciKitOption(f.Type, data, pkg, depth+1, budget)
		if !child.IsValid() { return invalid }
		v.Field(i).Set(child)
	}
	if len(fields) != 0 { return invalid }
	return v
}

func ciKitConstructorArg(t ciReflect.Type, raw []byte, pkg string) ciReflect.Value {
	var invalid ciReflect.Value
	elem := t
	if t.Kind() == ciReflect.Ptr {
		elem = t.Elem()
	}
	if elem.Kind() == ciReflect.Struct {
		if t.Kind() == ciReflect.Ptr && t.Name() != "" { return invalid }
		budget := 24
		nilPtr := t.Kind() == ciReflect.Ptr && ciBytes.Equal(raw, []byte("null"))
		if nilPtr { raw = nil }
		v := ciKitOption(elem, raw, pkg, 0, &budget)
		if !v.IsValid() || t == elem { return v }
		if nilPtr { return ciReflect.Zero(t) }
		return v.Addr()
	}
	if elem.Kind() == ciReflect.Slice {
		elem = elem.Elem()
	}
	k := elem.Kind()
	scalar := k == ciReflect.String || (k >= ciReflect.Bool && k <= ciReflect.Float64)
	ip := elem.PkgPath() == "net" && elem.Name() == "IP"
	if (!scalar && !ip) || (t == elem && ciBytes.Equal(raw, []byte("null"))) {
		return invalid
	}
	p := ciReflect.New(t)
	if ciJSON.Unmarshal(raw, p.Interface()) != nil { return invalid }
	return p.Elem()
}

func ciKitOnlyOptions(storage map[int]ciKitReflected) bool {
	for _, x := range storage {
		if x.v.Kind() != ciReflect.Ptr || x.v.Type().Elem().Kind() != ciReflect.Struct {
			return false
		}
	}
	return len(storage) != 0
}
`
