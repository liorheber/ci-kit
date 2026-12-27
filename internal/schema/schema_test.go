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

func TestProveInvestigationSchema(t *testing.T) {
	want := map[string]string{
		"ai.status":                         "string",
		"ai.agent":                          "string",
		"ai.stop_reason":                    "string",
		"ai.rounds":                         "object[]",
		"ai.rounds[].configured":            "integer",
		"ai.rounds[].strategy":              "string",
		"ai.rounds[].inspected_files":       "integer",
		"coverage[].rejections":             "object",
		"ai.rounds[].feedback[].setup_step": "integer",
		"ai.rounds[].feedback[].rejection":  "string",
		"ai.rounds[].issue":                 "string",
		"ai.rounds[].feedback":              "object[]",
		"ai.rounds[].feedback[].status":     "string",
		"ai.rounds[].feedback[].base":       "integer[]",
		"ai.rounds[].feedback[].head":       "integer[]",
	}
	for _, field := range All()["prove"].Fields {
		if typ, ok := want[field.Name]; ok {
			if field.Type != typ || field.Doc == "" {
				t.Errorf("expected documented %s, got %#v", typ, field)
			}
			delete(want, field.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing investigation fields %v", want)
	}
}
