package main

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestFrozenRequest(t *testing.T) {
	const request = `{"round":1}`
	const reply = `{"calls":["{}"]}`
	f := fmt.Sprintf(`{"%x":%s}`, sha256.Sum256([]byte(request)), reply)
	got, ok := lookup(strings.NewReader(request), strings.NewReader(f))
	if !ok || string(got) != reply {
		t.Fatal("exact request failed")
	}
	for _, req := range []string{request + " ", `{"round":2}`, strings.Repeat(" ", 65536) + request} {
		if _, ok := lookup(strings.NewReader(req), strings.NewReader(f)); ok {
			t.Fatal("accepted different request")
		}
	}
	for _, bad := range []string{"null", "[]", `{"calls":null}`, `{"calls":[],"extra":[]}`} {
		if _, ok := lookup(strings.NewReader(request), strings.NewReader(strings.Replace(f, reply, bad, 1))); ok {
			t.Fatal("malformed fixture")
		}
	}
}
