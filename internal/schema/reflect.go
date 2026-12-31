package schema

import (
	"encoding/json"
	"reflect"
	"strings"
)

var rawMessageType = reflect.TypeOf(json.RawMessage(nil))

// fieldsFromStruct reflects over an exported Go struct's JSON tags and builds
// Field definitions in declaration order, recursively expanding nested structs
// (as parent.child) and slices of structs (as parent[].child).
func fieldsFromStruct(v any, docs map[string]string) []Field {
	t := derefType(reflect.TypeOf(v))
	if t == nil || t.Kind() != reflect.Struct {
		return []Field{}
	}
	fields := []Field{}
	walkStruct(t, "", docs, map[reflect.Type]bool{t: true}, &fields)
	return fields
}

func walkStruct(t reflect.Type, prefix string, docs map[string]string, seen map[reflect.Type]bool, out *[]Field) {
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		tag := sf.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		ft := derefType(sf.Type)

		// Inline anonymous embedded structs without an explicit JSON name,
		// matching encoding/json behavior.
		if name == "" && sf.Anonymous && ft != nil && ft.Kind() == reflect.Struct {
			if !seen[ft] {
				seen[ft] = true
				walkStruct(ft, prefix, docs, seen, out)
				delete(seen, ft)
			}
			continue
		}
		if name == "" {
			name = sf.Name
		}

		fullName := name
		if prefix != "" {
			fullName = prefix + name
		}

		*out = append(*out, Field{
			Name: fullName,
			Type: jsonTypeName(ft),
			Doc:  docs[fullName],
		})

		if ft == nil {
			continue
		}
		switch ft.Kind() {
		case reflect.Struct:
			if !seen[ft] {
				seen[ft] = true
				walkStruct(ft, fullName+".", docs, seen, out)
				delete(seen, ft)
			}
		case reflect.Slice, reflect.Array:
			elem := derefType(ft.Elem())
			if elem != nil && elem.Kind() == reflect.Struct && !seen[elem] {
				seen[elem] = true
				walkStruct(elem, fullName+"[].", docs, seen, out)
				delete(seen, elem)
			}
		}
	}
}

func derefType(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

func jsonTypeName(t reflect.Type) string {
	if t == nil || t == rawMessageType {
		return "any"
	}
	switch t.Kind() {
	case reflect.Bool:
		return "boolean"
	case reflect.String:
		return "string"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Map, reflect.Struct:
		return "object"
	case reflect.Slice, reflect.Array:
		return jsonTypeName(derefType(t.Elem())) + "[]"
	default:
		return "any"
	}
}
