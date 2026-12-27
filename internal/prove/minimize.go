package prove

import (
	"context"
	"encoding/json"
	"path/filepath"
	"time"
)

// A shorter witness supplements the observed call without changing the
// original evidence, comparison counts, model context or saved recordings.
type Reduction struct {
	ChangeIndex int    `json:"change_index"`
	Input       Input  `json:"input"`
	Replay      string `json:"replay"`
}

func smaller(v any) []any {
	switch x := v.(type) {
	case string:
		s := []rune(x)
		if len(s) > 1 {
			return []any{"", string(s[len(s)/2:]), string(s[:len(s)/2])}
		}
		return []any{""}
	case []any:
		if len(x) > 1 {
			return []any{[]any{}, x[len(x)/2:], x[:len(x)/2]}
		}
		return []any{[]any{}}
	case json.Number, float64, int, int64:
		return []any{0, 1, -1}
	case map[string]any:
		return perturb(x)
	}
	return nil
}

func reduceOnce(in Input, accept func(Input) bool) (Input, bool) {
	if len(in.Setup)+len(in.PriorArgs) > 0 {
		x := in
		x.Setup, x.PriorArgs = nil, nil
		if accept(x) {
			return x, true
		}
		for i := 0; i < len(in.Setup)+len(in.PriorArgs); i++ {
			x = in
			if len(in.Setup) > 0 {
				x.Setup = append(in.Setup[:i:i], in.Setup[i+1:]...)
			} else {
				x.PriorArgs = append(in.PriorArgs[:i:i], in.PriorArgs[i+1:]...)
			}
			if accept(x) {
				return x, true
			}
		}
	}
	for i, v := range in.Args {
		for _, w := range smaller(v) {
			if len(encode(w)) >= len(encode(v)) {
				continue
			}
			x := in
			x.Args = append([]any{}, in.Args...)
			x.Args[i] = w
			if accept(x) {
				return x, true
			}
		}
	}
	return in, false
}

func (run *comparison) minimize() {
	end, _ := run.ctx.Deadline()
	budget := min(8*time.Second, time.Until(end)/3)
	if budget < time.Second {
		return
	}
	ctx, cancel := context.WithTimeout(withoutLineTrace(run.ctx), budget)
	defer cancel()
	attempts := 0
	for i, c := range run.Changes {
		if ctx.Err() != nil || attempts >= 24 {
			return
		}
		if c.Input.Typed || len(c.Input.Args) > 32 || !supported(c.Before) || !supported(c.After) || c.Before.opaque || c.After.opaque {
			continue
		}
		t := Target{Path: c.Path, Name: c.Function}
		seen := map[string]bool{}
		accept := func(in Input) bool {
			if attempts >= 24 || ctx.Err() != nil {
				return false
			}
			key := inputKey(in)
			if seen[key] || (Case{c.Path, c.Function, in}).validate() != nil {
				return false
			}
			seen[key] = true
			attempts++
			// Check the initial replay seed and both confirmation seeds.
			checks := 2
			if ext := filepath.Ext(t.Path); ext != ".go" && ext != ".java" {
				checks++
			}
			for n := 0; n < checks; n++ {
				result, reason := pair(pairedContext(ctx, n), run.roots, t, []Input{in})
				if reason != "" || ctx.Err() != nil {
					return false
				}
				for side, expected := range []Outcome{c.Before, c.After} {
					got := result[side][0]
					if got.opaque || encode(got) != encode(expected) {
						return false
					}
				}
			}
			return true
		}
		in := c.Input
		for attempts < 24 && ctx.Err() == nil {
			next, ok := reduceOnce(in, accept)
			if !ok {
				break
			}
			in = next
		}
		if len(inputKey(in)) < len(inputKey(c.Input)) {
			in.Source = "reduced"
			run.Reductions = append(run.Reductions, Reduction{i, in, run.replayCommand(t, in)})
		}
	}
}
