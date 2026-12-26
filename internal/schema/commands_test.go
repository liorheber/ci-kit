package schema

import "testing"

func TestCommandsAndJSON(t *testing.T) {
	if len(Commands()) < 5 {
		t.Fatal(Commands())
	}
	if MustJSON(map[string]string{"ok": "yes"}) == "" {
		t.Fatal("json")
	}
}
