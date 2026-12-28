package prbrief

import (
	"regexp"
	"strings"

	"github.com/liorheber/ci-kit/internal/review"
)

// Surface a small, concrete input/output pair to replay without copying test
// bodies or running PR code. Ignore aliases, strings and computed values.
const literal = `(?:true|false|null|-?[0-9]{1,6}(?:\.[0-9]{1,6})?)`

var (
	nonCode     = regexp.MustCompile(`//[^\n]*|(?s:/\*.*?(?:\*/|$)|"(?:\\.|[^"\\])*(?:"|$)|'(?:\\.|[^'\\])*(?:'|$)|\x60(?:\\.|[^\x60\\])*(?:\x60|$))`)
	namedImport = regexp.MustCompile(`\bimport\s*\{([^}\n]+)\}\s*from\s*['"]([^'"]+)['"]`)
	expectCall  = regexp.MustCompile(`\bexpect\s*\(\s*([a-zA-Z_][a-zA-Z0-9_]{0,47})\s*\(\s*(` + literal + `)\s*\)\s*\)\s*\.to(?:Be|Equal|StrictEqual)\s*\(\s*(` + literal + `)\s*\)`)
)

type assertion struct {
	text string
	line int
}

func assertions(src string) map[string]assertion {
	if !strings.Contains(src, "expect") {
		return nil
	}
	// Keep byte offsets for import specifiers and original assertion lines.
	code := []byte(src)
	for _, span := range nonCode.FindAllStringIndex(src, -1) {
		for j := span[0]; j < span[1]; j++ {
			if code[j] != '\n' {
				code[j] = ' '
			}
		}
	}
	bindings := map[string]string{}
	for _, m := range namedImport.FindAllStringSubmatchIndex(src, -1) {
		if code[m[0]] != 'i' {
			continue
		}
		for _, name := range strings.Split(src[m[2]:m[3]], ",") {
			bindings[strings.TrimSpace(name)] = src[m[4]:m[5]]
		}
	}
	out := map[string]assertion{}
	for j, line := range strings.Split(string(code), "\n") {
		m := expectCall.FindStringSubmatch(line)
		if len(m) == 0 {
			continue
		}
		spec := bindings[m[1]]
		if spec != "" && out[spec].line == 0 && !review.Sensitive(m[1]) {
			out[spec] = assertion{text: m[1] + "(" + m[2] + ") → " + m[3], line: j + 1}
		}
	}
	return out
}
