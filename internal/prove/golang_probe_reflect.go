package prove

// Reflection helpers compiled into the target probe alongside goProbeSource.
const goProbeReflect = `// Use native numbers in reflect.ValueOf, including inside []interface{}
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

// A reflect.Value argument must remain bound to the same storage while
// the target runs, so the after-snapshot sees mutations through Set and Elem.
func ciKitReflectArgument(data []byte, typed, isType bool) (ciReflect.Value, bool) {
	var x interface{}
	dec := ciJSON.NewDecoder(ciBytes.NewReader(data))
	dec.UseNumber()
	if dec.Decode(&x) != nil {
		return ciReflect.Value{}, false
	}
	x, err := ciKitReflectInput(x)
	if err != nil {
		return ciReflect.Value{}, false
	}
	mode := ""
	if obj, ok := x.(map[string]interface{}); typed && ok {
		for _, k := range []string{"$settable", "$pointer"} {
			if inner, present := obj[k]; present {
				if len(obj) != 1 || inner == nil || (k == "$settable" && isType) {
					return ciReflect.Value{}, false
				}
				mode, x = k, inner
				break
			}
		}
		if inner, ok := x.(map[string]interface{}); ok {
			if _, nested := inner["$pointer"]; nested {
				return ciReflect.Value{}, false
			}
			if _, nested := inner["$settable"]; nested {
				return ciReflect.Value{}, false
			}
			if fields, present := inner["$struct"]; present {
				if len(inner) != 1 {
					return ciReflect.Value{}, false
				}
				x, ok = ciKitReflectStruct(fields)
				if !ok {
					return ciReflect.Value{}, false
				}
			}
		}
	}
	v := ciReflect.ValueOf(x)
	if mode == "" {
		return v, true
	}
	ptr := ciReflect.New(v.Type())
	ptr.Elem().Set(v)
	if mode == "$pointer" {
		return ptr, true
	}
	return ptr.Elem(), true
}

// encoding/json collapses collections of reflect.Value to empty objects.
// Preserve concrete type, contents and nilness under one collection budget.
type ciKitReflectCollection struct{ v ciReflect.Value }

func (r ciKitReflectCollection) MarshalJSON() ([]byte, error) {
	v := r.v
	if v.IsNil() {
		return []byte("null"), nil
	}
	budget := 4096
	if v.Len() > budget {
		return nil, ciKitOpaque
	}
	item := func(val ciReflect.Value) (interface{}, error) {
		if x, ok := val.Interface().(ciReflect.Value); ok {
			return ciKitReflectData(x, 0, &budget)
		}
		return ciKitPlain(val.Interface()), nil
	}
	if v.Kind() == ciReflect.Map {
		res := map[string]interface{}{}
		it := v.MapRange()
		for it.Next() {
			key := it.Key().String()
			data, err := item(it.Value())
			if err != nil || !ciUTF8.ValidString(key) {
				return nil, ciKitOpaque
			}
			res[key] = data
		}
		return ciJSON.Marshal(res)
	}
	res := make([]interface{}, v.Len())
	for i := range res {
		data, err := item(v.Index(i))
		if err != nil {
			return nil, err
		}
		res[i] = data
	}
	return ciJSON.Marshal(res)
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

`
