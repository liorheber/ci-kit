package prove

import (
	"path/filepath"
	"strings"
)

// A speculative call rejected by the base provides no comparison. Never
// forward the guest's exception text, stack, key names or rejected values.
// These categories are repair hints only, never evidence about the head.
func rejectionKind(path string, before Outcome) string {
	if before.Kind != "throw" {
		return ""
	}
	switch filepath.Ext(path) {
	case ".go":
		v, _ := before.Value.(map[string]any)
		if msg, ok := v["panic"].(string); ok {
			switch {
			case strings.HasPrefix(msg, "runtime error: invalid memory address"):
				return "nil_pointer"
			case strings.HasPrefix(msg, "runtime error: index out of range"), strings.HasPrefix(msg, "runtime error: slice bounds out of range"):
				return "bounds"
			case strings.HasPrefix(msg, "interface conversion:"):
				return "type"
			default:
				return "panic"
			}
		}
		if _, ok := v["error"].(string); ok {
			return "returned_error"
		}
	case ".py", ".js", ".cjs", ".mjs", ".ts", ".cts", ".mts":
		name, _ := before.Value.(string)
		switch name {
		case "TypeError":
			return "type"
		case "ValueError", "RangeError", "OverflowError":
			return "domain"
		case "KeyError":
			return "missing_key"
		case "AttributeError":
			return "attribute"
		case "IndexError":
			return "bounds"
		case "FileNotFoundError":
			return "missing_file"
		case "ZeroDivisionError":
			return "division"
		}
	}
	return "other"
}

func (run *comparison) rejected(c *Coverage, t Target, in Input, before Outcome) {
	if c.Rejections == nil {
		c.Rejections = map[string]int{}
	}
	c.Rejections[rejectionKind(t.Path, before)]++
	c.obstacle("base_rejected")
	run.feedback(t, in, "base_rejected", before, Outcome{})
	run.skip(t, "base_rejected", 1)
}
