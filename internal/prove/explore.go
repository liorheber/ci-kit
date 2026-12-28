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
	if c.Input.speculative() {
		rank += 2
	}
	if c.Before.Kind == "return" && c.After.Kind == "throw" {
		rank--
	}
	if smallNumericChange(c) {
		rank += 8
	}
	return rank
}

// Rank small changes in compound results consistently with scalar returns.
// Be conservative about mixed edits, zero crossings and values beyond
// float64 integer precision. Never round the evidence itself.
func smallNumericChange(c Change) bool {
	if c.Before.Kind != "return" || c.After.Kind != "return" || c.Before.After != nil || c.After.After != nil {
		return false
	}
	changed := false
	var visit func(any, any, int) bool
	visit = func(a, b any, depth int) bool {
		if depth > 32 {
			return false
		}
		switch x := a.(type) {
		case []any:
			y, ok := b.([]any)
			if !ok || len(x) != len(y) {
				return false
			}
			for i, v := range x {
				if !visit(v, y[i], depth+1) {
					return false
				}
			}
			return true
		case map[string]any:
			y, ok := b.(map[string]any)
			if !ok || len(x) != len(y) {
				return false
			}
			for k, v := range x {
				w, ok := y[k]
				if !ok || !visit(v, w, depth+1) {
					return false
				}
			}
			return true
		case json.Number:
			y, ok := b.(json.Number)
			if !ok {
				return false
			}
			if x == y {
				return true
			}
			if !strings.ContainsAny(x.String()+y.String(), ".eE") {
				return false
			}
			l, e1 := x.Float64()
			r, e2 := y.Float64()
			scale := max(math.Abs(l), math.Abs(r))
			if e1 != nil || e2 != nil || l == 0 || r == 0 || l == r || scale >= 1<<53 || math.Abs(l-r) > 1e-12*scale {
				return false
			}
			changed = true
			return true
		case nil, bool, string:
			return a == b
		}
		return false
	}
	return visit(c.Before.Value, c.After.Value, 0) && changed
}
