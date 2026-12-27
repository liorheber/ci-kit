package prove

import (
	"context"
	"testing"
)

func TestJSDefaultOptionInteractions(t *testing.T) {
	ctx := context.Background()
	root := nodeFixture(t, map[string]string{
		"formats.mjs": `export function decode(text, size, settings = {}) {
  const {separator = ':', unfold: join = false} = settings
  return size === 1 && separator === ':' && join && text.split(/\r?\n/).includes('')
}
export function render(text, properties) {
  const config = { escape: true, pad: false, ...properties }
  if (config.format && typeof config.format !== 'string') throw new TypeError()
  return !config.escape && !config.pad && text.toLowerCase().split('-').length > 2
}
export class Style {
  constructor(width) { this.width = width }
  emit(input, { compact = true, mark = '!' } = {}) {
    return this.width === 1 && mark === '!' && !compact && input.split('_').length > 2
  }
}`})
	ts, err := jsTargets(ctx, root, "formats.mjs", []int{3, 8, 13})
	if err != nil || len(ts) != 3 {
		t.Fatal(err, len(ts))
	}
	want := map[string]string{"decode": `{"unfold":true}`, "render": `{"escape":false}`, "Style.prototype.emit": `{"compact":false}`}
	for _, target := range ts {
		if len(target.Inputs) > 112 {
			t.Fatalf("%s generated %d calls", target.Name, len(target.Inputs))
		}
		var calls []Input
		defaults := map[string]bool{}
		for _, in := range target.Inputs {
			if len(in.Args) < 2 || in.Source != "generated" {
				continue
			}
			value := encode(in.Args[len(in.Args)-1])
			if value == "{}" {
				defaults[encode(in.Args[:len(in.Args)-1])] = true
			}
			if value == want[target.Name] {
				calls = append(calls, in)
			}
		}
		if len(calls) == 0 || len(defaults) == 0 {
			t.Fatal("missing default or one-field probe", target.Name)
		}
		out, err := jsRun(ctx, root, target, calls)
		if err != nil {
			t.Fatal(err)
		}
		for i, r := range out {
			args := calls[i].Args
			if r.Kind == "return" && r.Value == true && defaults[encode(args[:len(args)-1])] {
				delete(want, target.Name)
				break
			}
		}
	}
	if len(want) > 0 {
		t.Fatal("unreached conditions", want)
	}
}

func TestJSOptionHintsRequireMatchingBinding(t *testing.T) {
	root := nodeFixture(t, map[string]string{"api.mjs": `export function unrelated(text, settings) {
  // const { inert = false } = settings
  const fake = "const { inert = true } = settings"
  const { inert = false } = settings.nested || {}
  const result = { inert: false, ...settings.other }
  return text.split('-')
}`})
	ts, err := jsTargets(context.Background(), root, "api.mjs", []int{6})
	if err != nil || len(ts) != 1 {
		t.Fatal(err, len(ts))
	}
	for _, in := range ts[0].Inputs {
		if len(in.Args) != 2 {
			continue
		}
		opts, _ := in.Args[1].(map[string]any)
		if _, ok := opts["inert"]; ok {
			t.Fatal("unrelated default", in)
		}
	}
}
