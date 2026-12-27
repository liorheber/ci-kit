package prove

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Vary each argument by itself and try equal values for tie conditions.
func javaInputs(m javaMethod) []Input {
	options := make([][]any, len(m.Params))
	base := make([]any, len(m.Params))
	width := 0
	for i, typ := range m.Params {
		options[i] = javaValues(typ, m.Literals)
		if len(options[i]) == 0 {
			return nil
		}
		base[i] = options[i][0]
		width = max(width, len(options[i]))
	}
	var inputs []Input
	seen := make(map[string]bool)
	add := func(args []any) {
		key := encode(args)
		if key != "" && len(key) <= 8192 && len(inputs) < 96 && !seen[key] {
			seen[key] = true
			inputs = append(inputs, Input{Args: args, Source: "generated"})
		}
	}
	add(base)
	for j := 1; j < width && len(inputs) < 96; j++ {
		row := make([]any, len(base))
		for i, values := range options {
			row[i] = values[j%len(values)]
			if j < len(values) {
				args := append([]any{}, base...)
				args[i] = row[i]
				add(args)
			}
		}
		add(row)
	}
	return inputs
}

func javaValues(typ string, literals []any) []any {
	if item, ok := strings.CutSuffix(typ, "[]"); ok {
		if strings.HasSuffix(item, "[]") {
			return nil
		}
		values := javaValues(item, literals)
		if len(values) < 2 {
			return nil
		}
		a, b := values[0], values[1]
		rows := []any{[]any{a}, []any{}, []any{a, b}, []any{b, a}, []any{a, a}, nil}
		for _, v := range values[1:min(len(values), 12)] {
			rows = append(rows, []any{v})
		}
		return rows
	}
	var values []any
	kind := strings.TrimPrefix(typ, "java.lang.")
	switch kind {
	case "boolean", "Boolean":
		values = []any{false, true}
	case "char", "Character", "String":
		text := kind == "String"
		values = []any{"a", " ", "0", "é", "\n", "\x00"}
		if text {
			values = append(values, "", "abc", " Ab ", "a/b")
		}
		for _, v := range literals {
			switch x := v.(type) {
			case string:
				if text {
					values = append(values, x, x+"a", "a"+x)
				} else if len([]rune(x)) == 1 {
					values = append(values, x)
				}
			case json.Number:
				if n, err := x.Int64(); text && err == nil && n >= 2 && n <= 128 {
					values = append(values, strings.Repeat("a", int(n)))
				}
			}
		}
	case "float", "Float", "double", "Double":
		values = []any{0, 1, -1, 0.5, -0.5}
		for _, v := range literals {
			if n, ok := v.(json.Number); ok {
				if x, err := n.Float64(); err == nil {
					next := math.Nextafter
					if kind == "float" || kind == "Float" {
						next = func(x, y float64) float64 {
							return float64(math.Nextafter32(float32(x), float32(y)))
						}
					}
					values = append(values, n, x-1, x+1, next(x, math.Inf(-1)), next(x, math.Inf(1)))
				}
			}
		}
	default:
		bits := map[string]int{
			"byte": 8, "Byte": 8, "short": 16, "Short": 16,
			"int": 32, "Integer": 32, "long": 64, "Long": 64,
		}[kind]
		if bits == 0 {
			return nil
		}
		hi := int64(1)<<(bits-1) - 1
		lo := -hi - 1
		values = []any{0, 1, -1}
		for _, v := range literals {
			if n, ok := v.(json.Number); ok {
				if x, err := strconv.ParseInt(n.String(), 10, bits); err == nil {
					values = append(values, n)
					if x > lo {
						values = append(values, x-1)
					}
					if x < hi {
						values = append(values, x+1)
					}
				}
			}
		}
		values = append(values, 2, 3, 10, 100, lo, hi)
	}
	if strings.HasPrefix(typ, "java.lang.") {
		values = append(values, nil)
	}
	return values
}
