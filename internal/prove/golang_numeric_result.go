package prove

// encoding/json rejects complex elements and non-finite floats. Convert
// only homogeneous numeric containers, retaining their complete shape.
// Ordinary JSON, including any custom codecs, stays on its original path.
const goProbeNumericResult = `
func ciKitNumericShape(t ciReflect.Type) string {
	shape := ""
	for depth := 0; depth <= 8; depth++ {
		if ciKitEncoded(t) || ciKitEncoded(ciReflect.PointerTo(t)) { return "" }
		switch t.Kind() {
		case ciReflect.Map:
			if t.Key() != ciReflect.TypeOf("") { return "" }
			shape += "map[string]"
		case ciReflect.Slice:
			shape += "[]"
		case ciReflect.Array:
			shape += "[" + ciStrconv.Itoa(t.Len()) + "]"
		case ciReflect.Float32, ciReflect.Float64, ciReflect.Complex64, ciReflect.Complex128:
			if depth > 0 { return shape + t.Kind().String() }
			return ""
		default:
			return ""
		}
		t = t.Elem()
	}
	return ""
}

type ciKitNumbers struct {
	remaining, keyBytes int
	special bool
}

func (n *ciKitNumbers) convert(v ciReflect.Value) (interface{}, bool) {
	if n.remaining <= 0 { return nil, false }
	n.remaining--
	switch v.Kind() {
	case ciReflect.Float32, ciReflect.Float64:
		if !ciMath.IsNaN(v.Float()) && !ciMath.IsInf(v.Float(), 0) {
			return v.Interface(), true
		}
	case ciReflect.Complex64, ciReflect.Complex128:
	default:
		if v.Len() > n.remaining { return nil, false }
		if v.Kind() != ciReflect.Array && v.IsNil() { return nil, true }
		if v.Kind() == ciReflect.Map {
			m := make(map[string]interface{}, v.Len())
			it := v.MapRange()
			for it.Next() {
				k := it.Key().String()
				n.keyBytes -= len(k)
				if n.keyBytes < 0 || !ciUTF8.ValidString(k) { return nil, false }
				item, ok := n.convert(it.Value())
				if !ok { return nil, false }
				m[k] = item
			}
			return m, true
		}
		list := make([]interface{}, v.Len())
		for i := range list {
			item, ok := n.convert(v.Index(i))
			if !ok { return nil, false }
			list[i] = item
		}
		return list, true
	}
	n.special = true
	return ciKitResult(v), true
}

func ciKitReturnValue(v ciReflect.Value, index int, shapes map[int]string) interface{} {
	x := ciKitResult(v)
	if x == nil { return x }
	if shape := ciKitNumericShape(ciReflect.TypeOf(x)); shape != "" {
		n := ciKitNumbers{remaining:4096, keyBytes:16384}
		if converted, ok := n.convert(ciReflect.ValueOf(x)); ok && n.special {
			// Keep metadata outside the user value. An ordinary map can
			// itself contain keys named "$float" or "$complex".
			shapes[index] = shape
			return converted
		}
	}
	return x
}

`
