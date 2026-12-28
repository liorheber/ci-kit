package prove

import (
	"context"
	"testing"
)

func TestJSRecordMixedFields(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"formats.mjs": `export class Meter {
  constructor(scale) { this.scale = scale }
  check(request) {
    return request?.flag === true && request?.rows?.[0].unit.trim().toUpperCase() === 'KG' && request.rows[0].score > 71
  }
}
export function qualifies(entry) {
  return entry.ready === true && entry.code === "ready" && entry.total >= 12
}`})
	targets, err := jsTargets(context.Background(), root, "formats.mjs", []int{4, 8})
	if err != nil || len(targets) != 2 {
		t.Fatal(err, targets)
	}
	want := map[string]string{
		"Meter.prototype.check": `[[1],{"flag":true,"rows":[{"score":72,"unit":"KG"}]}]`,
		"qualifies":             `[{"code":"ready","ready":true,"total":12}]`,
	}
	for _, target := range targets {
		for _, in := range target.Inputs[:min(8, len(target.Inputs))] {
			if in.Source == "generated" && encode(in.Args) == want[target.Name] {
				delete(want, target.Name)
				break
			}
		}
	}
	if len(want) > 0 {
		t.Fatalf("missing early inputs: %v; first targets %s, %s", want, targets[0].Name, targets[1].Name)
	}
}

func TestJSRecordRejectsUnsafeOrAmbiguousPaths(t *testing.T) {
	root := nodeFixture(t, map[string]string{
		"validation.mjs": `export function validate(request) {
  // request.data[1].unused.trim() === 'fake'
  const example = "request.data[2].unused.trim() === 'fake'"
  return request.data[999999999].overflow === 7 ||
         request.data[3].length === 11 ||
         request.data[4].__proto__.prop === 2 ||
         request.data[5].constructor.prototype.prop === 2 ||
         request.data[6].field === readDynamicValue() ||
         request.data[7].code.trim() === "enabled"
}
export function conflict(request) {
  return request.data[0].key === 11 && request.data.kind === "mode"
}`})
	targets, err := jsTargets(context.Background(), root, "validation.mjs", []int{9, 12})
	if err != nil || len(targets) != 2 {
		t.Fatal(err, targets)
	}
	found := false
	for _, target := range targets {
		for _, in := range target.Inputs {
			if len(in.Args) == 0 {
				continue
			}
			record, _ := in.Args[0].(map[string]any)
			// The generic object domain also includes [] and ["a"].
			if rows, ok := record["data"].([]any); ok && len(rows) > 0 && encode(rows) != `["a"]` {
				if target.Name != "validate" || len(rows) != 8 || encode(rows) != `[null,null,null,null,null,null,null,{"code":"enabled"}]` {
					t.Fatalf("invalid record on %s: %s", target.Name, encode(in.Args))
				}
				found = true
			}
		}
	}
	if !found {
		t.Fatal("missing valid bounded record")
	}
}
