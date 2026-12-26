package jsonout

import (
	"encoding/json"
	"io"
)

// Write encodes v as compact JSON with a trailing newline.
// Struct field order is the schema order. Maps are not used in public output.
func Write(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func Marshal(v any) ([]byte, error) {
	return json.Marshal(v)
}
