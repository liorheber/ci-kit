package jsonout

import (
	"encoding/json"
	"io"
)

// ErrorEnvelope is the JSON error payload written to stderr when --json is set.
type ErrorEnvelope struct {
	OK      bool   `json:"ok"`
	Command string `json:"command"`
	Error   string `json:"error"`
}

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
