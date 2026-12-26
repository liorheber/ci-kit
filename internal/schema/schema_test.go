package schema

import "testing"

func TestForKnownAndUnknown(t *testing.T) {
	got, err := For("jev-lint")
	if err != nil {
		t.Fatal(err)
	}
	schema := got.(CommandSchema)
	if schema.Command != "jev-lint" || len(schema.Fields) == 0 {
		t.Fatalf("%#v", schema)
	}
	if _, err := For("no-such-command"); err == nil {
		t.Fatal("expected unknown command error")
	}
	all, err := For("")
	if err != nil {
		t.Fatal(err)
	}
	if len(all.(map[string]CommandSchema)) < 5 {
		t.Fatal("expected all command schemas")
	}
}
