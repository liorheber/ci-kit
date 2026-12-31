package jsonout

import (
	"bytes"
	"testing"
)

func TestMarshal(t *testing.T) {
	raw, err := Marshal(map[string]int{"n": 1})
	if err != nil || string(raw) != `{"n":1}` {
		t.Fatalf("%s %v", raw, err)
	}
}

func TestWrite(t *testing.T) {
	type payload struct {
		OK   bool   `json:"ok"`
		HTML string `json:"html"`
	}
	var buf bytes.Buffer
	if err := Write(&buf, payload{OK: true, HTML: "<b>a & b</b>"}); err != nil {
		t.Fatalf("Write returned error: %v", err)
	}
	want := "{\"ok\":true,\"html\":\"<b>a & b</b>\"}\n"
	if buf.String() != want {
		t.Fatalf("Write = %q, want %q", buf.String(), want)
	}

	if err := Write(&buf, make(chan int)); err == nil {
		t.Fatal("expected Write error for unsupported type")
	}
}
