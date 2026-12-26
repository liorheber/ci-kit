package jsonout

import "testing"

func TestMarshal(t *testing.T) {
	raw, err := Marshal(map[string]int{"n": 1})
	if err != nil || string(raw) != `{"n":1}` {
		t.Fatalf("%s %v", raw, err)
	}
}
