package globx

import (
	"errors"
	"path"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	maxPatternLen   = 4096
	maxBraceDepth   = 8
	maxCacheEntries = 1024
)

var (
	errPatternTooLong   = errors.New("glob pattern exceeds maximum length")
	errBraceDepthExceed = errors.New("glob brace nesting exceeds maximum depth")
)

type regexCache struct {
	mu      sync.RWMutex
	entries map[string]*regexp.Regexp
}

func (c *regexCache) get(pattern string) (*regexp.Regexp, bool) {
	c.mu.RLock()
	re, ok := c.entries[pattern]
	c.mu.RUnlock()
	return re, ok
}

func (c *regexCache) set(pattern string, re *regexp.Regexp) {
	c.mu.Lock()
	if c.entries == nil || len(c.entries) >= maxCacheEntries {
		c.entries = make(map[string]*regexp.Regexp)
	}
	c.entries[pattern] = re
	c.mu.Unlock()
}

func (c *regexCache) len() int {
	c.mu.RLock()
	n := len(c.entries)
	c.mu.RUnlock()
	return n
}

var cache regexCache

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
	re := compiled(pattern)
	if re == nil {
		return false
	}
	return re.MatchString(Normalize(filePath))
}

// Valid reports whether a nonempty pattern can be compiled by Match.
func Valid(pattern string) bool {
	return strings.TrimSpace(pattern) != "" && compiled(pattern) != nil
}

func compiled(pattern string) *regexp.Regexp {
	if len(pattern) > maxPatternLen {
		return nil
	}
	if re, ok := cache.get(pattern); ok {
		return re
	}
	expr, err := globToRegex(Normalize(pattern))
	if err != nil {
		return nil
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil
	}
	cache.set(pattern, re)
	return re
}

func globToRegex(pattern string) (string, error) {
	if len(pattern) > maxPatternLen {
		return "", errPatternTooLong
	}
	matches := findMatchingBraces(pattern)
	var b strings.Builder
	b.Grow(len(pattern) + 16)
	b.WriteByte('^')
	if err := writeGlobRegex(&b, pattern, 0, len(pattern), matches, 0); err != nil {
		return "", err
	}
	b.WriteByte('$')
	return b.String(), nil
}

func findMatchingBraces(pattern string) []int {
	matches := make([]int, len(pattern))
	for i := range matches {
		matches[i] = -1
	}
	var stack []int
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '{':
			stack = append(stack, i)
		case '}':
			if len(stack) > 0 {
				openIdx := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				matches[openIdx] = i
			}
		}
	}
	return matches
}

func writeGlobRegex(b *strings.Builder, pattern string, start, end int, matches []int, depth int) error {
	if depth > maxBraceDepth {
		return errBraceDepthExceed
	}
	i := start
	for i < end {
		switch pattern[i] {
		case '*':
			if i+1 < end && pattern[i+1] == '*' {
				if i+2 < end && pattern[i+2] == '/' {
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
		case '{':
			closeIdx := matches[i]
			if closeIdx > i && closeIdx < end {
				commas := findTopLevelCommas(pattern, i+1, closeIdx, matches)
				if len(commas) > 0 {
					if depth+1 > maxBraceDepth {
						return errBraceDepthExceed
					}
					b.WriteString("(?:")
					segStart := i + 1
					for idx, commaIdx := range commas {
						if idx > 0 {
							b.WriteByte('|')
						}
						aStart, aEnd := trimSpaceBounds(pattern, segStart, commaIdx)
						if err := writeGlobRegex(b, pattern, aStart, aEnd, matches, depth+1); err != nil {
							return err
						}
						segStart = commaIdx + 1
					}
					b.WriteByte('|')
					aStart, aEnd := trimSpaceBounds(pattern, segStart, closeIdx)
					if err := writeGlobRegex(b, pattern, aStart, aEnd, matches, depth+1); err != nil {
						return err
					}
					b.WriteByte(')')
					i = closeIdx + 1
					continue
				}
			}
			b.WriteString(`\{`)
			i++
		case '.', '+', '(', ')', '|', '^', '$', '}', '[', ']', '\\':
			b.WriteByte('\\')
			b.WriteByte(pattern[i])
			i++
		default:
			b.WriteByte(pattern[i])
			i++
		}
	}
	return nil
}

func findTopLevelCommas(pattern string, start, end int, matches []int) []int {
	var commas []int
	for i := start; i < end; i++ {
		if pattern[i] == '{' && matches[i] > i && matches[i] < end {
			i = matches[i]
			continue
		}
		if pattern[i] == ',' {
			commas = append(commas, i)
		}
	}
	return commas
}

func trimSpaceBounds(s string, start, end int) (int, int) {
	for start < end {
		r, size := utf8.DecodeRuneInString(s[start:end])
		if !unicode.IsSpace(r) {
			break
		}
		start += size
	}
	for start < end {
		r, size := utf8.DecodeLastRuneInString(s[start:end])
		if !unicode.IsSpace(r) {
			break
		}
		end -= size
	}
	return start, end
}

// ParseList splits a comma- or newline-separated glob list while keeping
// commas inside {a,b} brace expressions intact.
func ParseList(value string, fallback []string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		out := make([]string, len(fallback))
		copy(out, fallback)
		return out
	}
	var out []string
	depth := 0
	start := 0
	flush := func(end int) {
		field := strings.TrimSpace(value[start:end])
		if field != "" {
			out = append(out, field)
		}
	}
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case '\n':
			flush(i)
			start = i + 1
			depth = 0
		case ',':
			if depth == 0 {
				flush(i)
				start = i + 1
			}
		}
	}
	flush(len(value))
	if len(out) == 0 {
		return ParseList("", fallback)
	}
	return out
}
