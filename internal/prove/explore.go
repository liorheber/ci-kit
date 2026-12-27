package prove

import (
	"encoding/json"
	"math"
	"sort"
	"strings"
)

// Move one value across a boundary while retaining the rest of a real call.
func neighbors(in Input) []Input {
	var result []Input
	for i, x := range in.Args {
		for _, v := range perturb(x) {
			args := append([]any{}, in.Args...)
			args[i] = v
			result = append(result, Input{Args: args, Kwargs: in.Kwargs, Source: "generated"})
			if len(result) >= 12 {
				return result
			}
		}
	}
	var keys []string
	for k := range in.Kwargs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, v := range perturb(in.Kwargs[k]) {
			kwargs := map[string]any{}
			for name, value := range in.Kwargs {
				kwargs[name] = value
			}
			kwargs[k] = v
			result = append(result, Input{Args: in.Args, Kwargs: kwargs, Source: "generated"})
			if len(result) >= 12 {
				return result
			}
		}
	}
	return result
}

func perturb(v any) []any {
	switch x := v.(type) {
	case string:
		if len(x) > 0 && len(x) < 2048 {
			return []any{strings.TrimSpace(x), x + " ", strings.ToUpper(x), string([]rune(x)[1:]), ""}
		}
	case bool:
		return []any{!x}
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return perturb(i)
		}
		if f, err := x.Float64(); err == nil {
			return perturb(f)
		}
	case int64:
		if x > math.MinInt64 && x < math.MaxInt64 {
			return []any{x - 1, x + 1, 0, -1}
		}
	case float64:
		if !math.IsInf(x, 0) && !math.IsNaN(x) {
			return []any{x - 0.5, x + 0.5, 0.0}
		}
	case []any:
		if len(x) > 0 {
			return []any{x[:len(x)-1], append(append([]any{}, x...), x[0]), []any{}}
		}
	case map[string]any:
		var keys []string
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var out []any
		for _, key := range keys[:min(3, len(keys))] {
			m := map[string]any{}
			for k, v := range x {
				if k != key {
					m[k] = v
				}
			}
			out = append(out, m)
		}
		return out
	}
	return nil
}

// Sort probable review priorities without hiding differences or deciding intent.
func reviewPriority(c Change) int {
	rank := 0
	if c.Mentioned != nil && *c.Mentioned {
		rank += 4
	}
	if c.Input.Source == "generated" {
		rank += 2
	}
	if c.Before.Kind == "return" && c.After.Kind == "throw" {
		rank--
	}
	a, aok := c.Before.Value.(json.Number)
	b, bok := c.After.Value.(json.Number)
	if aok && bok && strings.ContainsAny(a.String()+b.String(), ".eE") && c.Before.After == nil && c.After.After == nil {
		x, e1 := a.Float64()
		y, e2 := b.Float64()
		if e1 == nil && e2 == nil && math.Abs(x-y) <= 1e-12*max(1, math.Abs(x), math.Abs(y)) {
			rank += 8
		}
	}
	return rank
}
