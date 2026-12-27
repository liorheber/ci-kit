package prove

import (
	"context"
	"strings"
	"testing"
)

func TestJSSearchStepBoundaries(t *testing.T) {
	const source = `export function pieces(text, token) {
  const step = token.length;
  let n = 0, pos;
  while ((pos = text.indexOf(token)) !== -1) {
    text = text.slice(pos + step);
    ++n;
  }
  return [n,text]
}
export function guarded(text, token) {
  const step = token.length;
  if (!step) return "empty";
  let pos;
  while ((pos = text.indexOf(token)) !== -1) text = text.slice(pos + step);
  return text;
}
export function modified(text, token) {
  let step = token.length;
  step = Math.max(1,step);
  let pos;
  while ((pos = text.indexOf(token)) !== -1) text = text.slice(pos + step);
  return text;
}`
	ctx := context.Background()
	roots := [2]string{
		nodeFixture(t, map[string]string{"words.mjs": source, "words.test.mjs": `import {pieces} from './words.mjs'; pieces('x','')`}),
		nodeFixture(t, map[string]string{"words.mjs": strings.Replace(source, "pos + step", "pos + step + 1", 1)}),
	}
	targets, err := jsTargets(ctx, roots[0], "words.mjs", []int{5, 14, 21})
	if err != nil || len(targets) != 3 {
		t.Fatal(err, encode(targets))
	}
	for _, tt := range targets {
		empty := ""
		var probe *Input
		for i, in := range tt.Inputs {
			if in.Args[1] == "" {
				empty = in.Source
			}
			if tt.Name == "pieces" && in.Source == "generated" {
				if n, ok := in.Args[1].(string); !ok || n == "" {
					t.Fatal("generated non-progressing search", encode(in))
				}
				if encode(in.Args) == `["baac","a"]` {
					probe = &tt.Inputs[i]
				}
			}
		}
		if tt.Name != "pieces" {
			if empty != "generated" {
				t.Fatal("lost guarded empty token", tt.Name)
			}
			continue
		}
		if empty != "test" || probe == nil {
			t.Fatal("missing explicit call or generated boundary", encode(tt))
		}
		out, reason := pair(ctx, roots, tt, []Input{*probe})
		if reason != "" || encode(out[0][0].Value) != `[2,"c"]` || encode(out[1][0].Value) != `[1,"c"]` {
			t.Fatal(reason, encode(out))
		}
	}
}
