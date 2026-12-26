package globx

import (
	"path"
	"regexp"
	"strings"
	"sync"
)

var cache sync.Map

// Normalize converts a path to slash-separated form without a leading "./".
func Normalize(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	return path.Clean(p)
}

// MatchAny reports whether filePath matches any of the glob patterns.
// Patterns support *, **, ?, and {a,b} brace expansion.
func MatchAny(filePath string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	posix := Normalize(filePath)
	for _, pattern := range patterns {
		if Match(posix, pattern) {
			return true
		}
	}
	return false
}

// Match reports whether filePath matches a single glob pattern.
func Match(filePath, pattern string) bool {
	posix := Normalize(filePath)
	for _, expanded := range expandBraces(pattern) {
		re := compiled(expanded)
		if re.MatchString(posix) {
			return true
		}
	}
	return false
}

func compiled(pattern string) *regexp.Regexp {
	if v, ok := cache.Load(pattern); ok {
		return v.(*regexp.Regexp)
	}
	re := regexp.MustCompile(globToRegex(Normalize(pattern)))
	cache.Store(pattern, re)
	return re
}

func globToRegex(pattern string) string {
	var b strings.Builder
	b.WriteByte('^')
	i := 0
	for i < len(pattern) {
		switch pattern[i] {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				if i+2 < len(pattern) && pattern[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 3
					continue
				}
				b.WriteString(".*")
				i += 2
				continue
			}
			b.WriteString("[^/]*")
			i++
		case '?':
			b.WriteString("[^/]")
			i++
		case '.', '+', '(', ')', '|', '^', '$', '{', '}', '[', ']', '\\':
			b.WriteByte('\\')
			b.WriteByte(pattern[i])
			i++
		default:
			b.WriteByte(pattern[i])
			i++
		}
	}
	b.WriteByte('$')
	return b.String()
}

func expandBraces(pattern string) []string {
	start := strings.IndexByte(pattern, '{')
	if start < 0 {
		return []string{pattern}
	}
	end := strings.IndexByte(pattern[start:], '}')
	if end < 0 {
		return []string{pattern}
	}
	end += start
	inner := pattern[start+1 : end]
	if !strings.Contains(inner, ",") {
		return []string{pattern}
	}
	prefix := pattern[:start]
	suffix := pattern[end+1:]
	var out []string
	for _, part := range strings.Split(inner, ",") {
		out = append(out, expandBraces(prefix+strings.TrimSpace(part)+suffix)...)
	}
	return out
}

// ParseList splits a comma- or newline-separated glob list.
func ParseList(value string, fallback []string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		out := make([]string, len(fallback))
		copy(out, fallback)
		return out
	}
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field != "" {
			out = append(out, field)
		}
	}
	if len(out) == 0 {
		return ParseList("", fallback)
	}
	return out
}
