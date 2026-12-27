package prove

import (
	"encoding/json"
	"testing"
)

func TestSmallNumericChange(t *testing.T) {
	n := json.Number("1.0")
	near := json.Number("1.0000000000001")
	row := func(v any, unit string) any { return map[string]any{"items": []any{nil, true, v}, "unit": unit} }
	for _, tc := range []struct {
		a, b  any
		small bool
	}{
		{n, near, true},
		{row(n, "m"), row(near, "m"), true},
		{row(n, "m"), row(near, "cm"), false},
		{row(n, "m"), row(n, "m"), false},
		{row(n, "m"), row("1.0000000000001", "m"), false},
		{row(n, "m"), []any{near}, false},
		{map[string]any{"a": n, "b": nil}, map[string]any{"a": near, "c": nil}, false},
		{json.Number("1e-24"), json.Number("1e-16"), false},
		{json.Number("0"), json.Number("-0.0"), false},
		{json.Number("0"), json.Number("1e-23"), false},
		{json.Number("9007199254740992.0"), json.Number("9007199254740993.0"), false},
		{json.Number("10000000000000"), json.Number("10000000000001"), false},
	} {
		c := Change{Before: Outcome{Kind: "return", Value: tc.a}, After: Outcome{Kind: "return", Value: tc.b}}
		if smallNumericChange(c) != tc.small {
			t.Errorf("unexpected priority: %s", encode(c))
		}
		c.Before.After = map[string]any{"changed": true}
		if smallNumericChange(c) {
			t.Fatal("mutation deprioritized")
		}
		c.Before.After = nil
		c.After.Kind = "throw"
		if smallNumericChange(c) {
			t.Fatal("exception deprioritized")
		}
	}
}
