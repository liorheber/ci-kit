package prove

// encoding/json silently turns a struct with no visible fields into {}.
// Comparing two such results would claim evidence that we do not have.
// Check returned values after probe-specific conversions. Never read private
// fields, synthesize a rendering, or invoke a custom codec a second time.
const goProbeVisibility = `
func ciKitVisibleResult(x interface{}) bool {
	budget := 16384
	return ciKitVisibleValue(ciReflect.ValueOf(x), 0, &budget)
}

func ciKitEncoded(t ciReflect.Type) bool {
	return t.Implements(ciReflect.TypeOf((*ciJSON.Marshaler)(nil)).Elem()) ||
		t.Implements(ciReflect.TypeOf((*interface{ MarshalText() ([]byte, error) })(nil)).Elem())
}

func ciKitVisibleValue(v ciReflect.Value, depth int, budget *int) bool {
	if !v.IsValid() {
		return true
	}
	if depth > 64 || *budget <= 0 {
		return false
	}
	*budget--
	t := v.Type()
	// A pointer codec applies only when encoding/json can take the
	// address, e.g. a slice element but not a map value.
	if ciKitEncoded(t) || v.CanAddr() && ciKitEncoded(ciReflect.PointerTo(t)) {
		return true
	}
	switch v.Kind() {
	case ciReflect.Ptr, ciReflect.Interface:
		return v.IsNil() || ciKitVisibleValue(v.Elem(), depth+1, budget)
	case ciReflect.Struct:
		visible, ok := ciKitVisibleFields(v, depth+1, budget)
		return ok && (visible || v.NumField() == 0)
	case ciReflect.Slice, ciReflect.Array:
		if t.Elem().Kind() == ciReflect.Uint8 {
			return true
		}
		for i := 0; i < v.Len(); i++ {
			if !ciKitVisibleValue(v.Index(i), depth+1, budget) {
				return false
			}
		}
	case ciReflect.Map:
		it := v.MapRange()
		for it.Next() {
			if !ciKitVisibleValue(it.Value(), depth+1, budget) {
				return false
			}
		}
	}
	return true
}

// Embedded structs promote their fields into the enclosing object unless
// a JSON tag names them. Count the promoted fields, not the embedding.
func ciKitVisibleFields(v ciReflect.Value, depth int, budget *int) (visible, ok bool) {
	if depth > 64 || v.NumField() > *budget {
		return false, false
	}
	*budget -= v.NumField()
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		base := f.Type
		if base.Kind() == ciReflect.Ptr {
			base = base.Elem()
		}
		embedded := f.Anonymous && base.Kind() == ciReflect.Struct
		if !f.IsExported() && !embedded {
			continue
		}
		field := v.Field(i)
		if embedded && (tag == "" || tag[0] == ',') {
			if field.Kind() == ciReflect.Ptr {
				if field.IsNil() {
					continue
				}
				field = field.Elem()
			}
			has, valid := ciKitVisibleFields(field, depth+1, budget)
			if !valid {
				return false, false
			}
			visible = visible || has
			continue
		}
		if !ciKitVisibleValue(field, depth+1, budget) {
			return false, false
		}
		visible = true
	}
	return visible, true
}
`
