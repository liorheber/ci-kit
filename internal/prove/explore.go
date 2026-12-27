package prove

import (
	"encoding/json"
	"math"
	"regexp"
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
			result = append(result, Input{Args: args, Kwargs: in.Kwargs, rawKeywords: in.rawKeywords, Source: "generated"})
			if len(result) >= 12 {
				return result
			}
		}
	}
	if len(in.rawKeywords) > 0 {
		return result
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

var quantity = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[Ee][+-]?[0-9]+)?(?: ?[[:alpha:]%]+)?$`)

// Keep unit suffixes, separators and word boundaries from actual inputs.
func textVariants(s string) []any {
	if len(s) == 0 || len(s) >= 2048 {
		return nil
	}
	var values []any
	if quantity.MatchString(s) {
		magnitude := strings.TrimLeft(s, "+-")
		values = append(values, "-"+magnitude, "+"+magnitude, magnitude)
	}
	upper := strings.ToUpper(s)
	lower := strings.ToLower(s)
	if upper != lower {
		values = append(values, s+"2", upper+"2", s+"2D", upper+"Word")
	}
	values = append(values, strings.TrimSpace(s), s+" ", upper, lower, string([]rune(s)[1:]), "")
	out := values[:0]
	seen := map[any]bool{s: true}
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func perturb(v any) []any {
	switch x := v.(type) {
	case string:
		return textVariants(x)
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
