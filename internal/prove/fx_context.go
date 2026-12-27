package prove

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/review"
)

// Call before running project code. No model-supplied path or line number
// can cause another read. These are possible callers, not coverage evidence.
func fxContext(ctx context.Context, roots [2]string, excerpts []aiExcerpt) map[string]aiExcerpt {
	return fxContextWithMembers(ctx, roots, excerpts, nil)
}

func fxContextWithMembers(ctx context.Context, roots [2]string, excerpts []aiExcerpt, members map[string][]fxMember) map[string]aiExcerpt {
	out := make(map[string]aiExcerpt)
	for _, e := range excerpts[:min(len(excerpts), 8)] {
		if ctx.Err() != nil {
			return nil
		}
		path := e.Path
		if _, ok := language(path); !ok || len(path) > 240 || !goPrefix.MatchString(path) || !filepath.IsLocal(path) ||
			excludedSource.MatchString(path) || excerptCredential(path) || opaqueValue.MatchString(strings.ReplaceAll(path, "/", ".")) || review.Sensitive(path) {
			continue
		}
		left, ok := excerptSource(roots[0], path)
		if !ok {
			continue
		}
		right, ok := excerptSource(roots[1], path)
		if !ok {
			continue
		}
		var before, after []fxMember
		base, ok := fxContextSide(ctx, path, left, e.Base, &before)
		if !ok {
			continue
		}
		head, ok := fxContextSide(ctx, path, right, e.Head, &after)
		if ok && len(base)+len(head) > 0 {
			out[path] = aiExcerpt{path, base, head}
			for _, m := range before {
				if members != nil && slices.Contains(after, m) {
					members[path] = append(members[path], m)
				}
			}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	return out
}

var (
	fxClass       = regexp.MustCompile(`^\s*(?:(?:export|default|public|final|abstract)\s+)*class\s+([\w$]+)`)
	fxFunction    = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?(?:def|function\s*\*?|func)\s+(?:\(\s*(?:\w+\s+)?\*?(\w+)\s*\)\s*)?([\w$]+)\s*\(`)
	fxArrow       = regexp.MustCompile(`^\s*(?:export\s+)?(?:var|const|let)\s+([\w$]+)\s*=\s*(?:async\s+)?(?:function\b|.*=>)`)
	fxMethod      = regexp.MustCompile(`^\s*(?:(?:static|async|public|private|protected|final|synchronized)\s+)*(?:[\w.$<>\[\]]+\s+)?([\w$]+)\s*\([^;{}]*\)\s*(?::[^;{]+)?\{`)
	fxCallPattern = regexp.MustCompile(`[\w$]+\s*\(`)
	fxPythonEnd   = regexp.MustCompile(`\)\s*(?:->[^:;]+)?:`)
	fxTest        = regexp.MustCompile(`^\s*(?:(?:async\s+)?def\s+test_|func\s+(?:Test|Benchmark|Fuzz)[A-Z]|class\s+Test|@(?:Test|ParameterizedTest)\b|(?:describe|it|test|expect|assert)\s*\()`)
)

type fxLine struct {
	code, mask  string
	name, owner string
	body        int // one-based line of enclosing function, zero for module scope
}

func fxContextSide(ctx context.Context, path string, lines, excerpt []string, members *[]fxMember) ([]string, bool) {
	// Only use edits that survived the original model source filters.
	edited := map[int]bool{}
	for _, text := range excerpt {
		num, line, ok := strings.Cut(text, "*: ")
		n, err := strconv.Atoi(num)
		if ok && err == nil && n > 0 && n <= len(lines) && strings.TrimRight(lines[n-1], "\r\t ") == line {
			edited[n] = true
		}
	}
	if len(edited) == 0 {
		return nil, true
	}
	py := strings.HasSuffix(path, ".py")
	goFile := strings.HasSuffix(path, ".go")
	source := make([]fxLine, len(lines)+1)
	targets, owners := map[string]bool{}, map[string]bool{}
	var end, class string
	var classLevel, functionLevel, depth, current int
	for i, raw := range lines {
		if i%128 == 0 && ctx.Err() != nil {
			return nil, false
		}
		n := i + 1
		l := &source[n]
		l.code, l.mask, end = fxMaskLine(raw, end, py)
		if strings.TrimSpace(l.mask) == "" {
			continue
		}
		// Mixed test and production files are not suitable for lookup.
		if fxTest.MatchString(l.mask) {
			return nil, false
		}
		level := depth
		if py {
			level = len(raw) - len(strings.TrimLeft(raw, " \t"))
		} else {
			depth += strings.Count(l.mask, "{") - strings.Count(l.mask, "}")
		}
		if level <= classLevel {
			class = ""
		}
		if level <= functionLevel {
			current = 0
		}
		if m := fxClass.FindStringSubmatch(l.mask); m != nil {
			class, classLevel = m[1], level
		} else if m := fxFunction.FindStringSubmatch(l.mask); m != nil {
			if py && current != 0 {
				continue
			}
			l.name, l.owner = m[2], class
			if goFile {
				l.owner = m[1]
			}
		} else if !py && !goFile {
			if m := fxArrow.FindStringSubmatch(l.mask); m != nil {
				l.name = m[1]
			} else if class != "" && level == classLevel+1 && !controlLine.MatchString(l.mask) {
				if m := fxMethod.FindStringSubmatch(l.mask); m != nil {
					l.name, l.owner = m[1], class
				}
			}
		}
		if l.name != "" {
			current, functionLevel = n, level
		}
		l.body = current
		if edited[n] && l.code != "" && current > 0 {
			d := source[current]
			targets[d.name] = true
			if d.owner != "" {
				owners[d.owner] = true
			}
		}
	}
	if len(targets) == 0 {
		return nil, true
	}

	// Prefer actual call expressions and their signatures over setup
	// suggestions. Never include an entire method just for its signature.
	selected := map[int]string{}
	budget := 1880 - 2
	add := func(n int, signature bool) {
		if n == 0 || selected[n] != "" || len(selected) >= 48 {
			return
		}
		l := source[n]
		if l.code == "" || review.Sensitive(lines[n-1]) || opaqueValue.MatchString(lines[n-1]) {
			return
		}
		code := l.code
		if signature {
			if py {
				border := fxPythonEnd.FindStringIndex(l.mask)
				if border == nil {
					return
				}
				code = code[:border[1]]
			} else if i := strings.IndexByte(l.mask, '{'); i >= 0 {
				code = code[:i+1]
			} else {
				return
			}
		}
		s := fmt.Sprintf("%d: %s", n, strings.TrimRight(code, " \t\r"))
		cost := len(encode(s)) + 1
		if cost <= budget {
			selected[n] = s
			budget -= cost
		}
	}
	sites := 0
	for n, l := range source {
		if n%128 == 0 && ctx.Err() != nil {
			return nil, false
		}
		if sites >= 12 {
			break
		}
		if l.code == "" || l.body == 0 || targets[source[l.body].name] || !strings.Contains(l.mask, "(") {
			continue
		}
		for _, call := range fxCallPattern.FindAllString(l.mask, 32) {
			if !targets[strings.TrimSpace(strings.TrimSuffix(call, "("))] {
				continue
			}
			sites++
			add(n, false)
			// Include short calls wrapped over several lines. Ignore
			// parentheses inside strings and comments.
			open := strings.Count(l.mask, "(") - strings.Count(l.mask, ")")
			for j := n + 1; open > 0 && j < len(source) && j <= n+3 && source[j].body == l.body; j++ {
				add(j, false)
				open += strings.Count(source[j].mask, "(") - strings.Count(source[j].mask, ")")
			}
			add(l.body, true)
			for j := n - 1; j > l.body && j >= n-4; j-- {
				if controlLine.MatchString(source[j].mask) {
					add(j, false)
				}
			}
			break
		}
	}
	for n, l := range source {
		if n%128 == 0 && ctx.Err() != nil {
			return nil, false
		}
		if len(selected) >= 48 || budget < 8 {
			break
		}
		if l.name == "" || targets[l.name] {
			continue
		}
		if goFile {
			kind, constructor := strings.CutPrefix(l.name, "New")
			public := l.name[0] >= 'A' && l.name[0] <= 'Z'
			if public && owners[l.owner] || constructor && owners[kind] && l.owner == "" {
				add(n, true)
			}
		} else if owners[l.owner] && (l.name == "__init__" || !strings.HasPrefix(l.name, "_")) && !strings.Contains(l.mask, "private ") && !strings.Contains(l.mask, "protected ") {
			add(n, true)
			// A setup guard is useful when an earlier call throws. Include
			// only a standalone condition, never its error body.
			if _, ok := fxMemberAt(path, source, n); ok && selected[n] != "" {
				for j := n + 1; j < len(source) && j <= n+5 && source[j].body == n; j++ {
					line := strings.TrimSpace(source[j].mask)
					if (strings.HasPrefix(line, "if ") || strings.HasPrefix(line, "if(")) && (strings.HasSuffix(line, ":") || strings.HasSuffix(line, "{")) {
						add(j, false)
						break
					}
				}
			}
		}
	}
	var nums []int
	for n := range selected {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	result := []string{}
	for _, n := range nums {
		result = append(result, selected[n])
		if m, ok := fxMemberAt(path, source, n); ok && (owners[m.owner] || goFile) {
			*members = append(*members, m)
		}
	}
	return result, true
}

// Keep byte offsets aligned while locating declarations and calls. Omit
// multiline literal and block comment lines entirely. Never interpret names
// in strings, comments or Python docstrings as calls.
func fxMaskLine(raw, end string, py bool) (string, string, string) {
	mask := []byte(raw)
	code := raw
	multi := end != ""
	for i := 0; i < len(raw); {
		s := raw[i:]
		if end != "" {
			if strings.HasPrefix(s, end) {
				clear(mask[i : i+len(end)])
				i += len(end)
				end = ""
			} else {
				mask[i] = ' '
				if raw[i] == '\\' && end != "*/" && i+1 < len(raw) {
					i++
					mask[i] = ' '
				}
				i++
			}
			continue
		}
		if py && s[0] == '#' || !py && strings.HasPrefix(s, "//") {
			mask = mask[:i]
			code = raw[:i]
			break
		}
		switch {
		case !py && strings.HasPrefix(s, "/*"):
			end = "*/"
			multi = true
		case py && (strings.HasPrefix(s, "\"\"\"") || strings.HasPrefix(s, "'''")):
			end = s[:3]
			multi = true
		case s[0] == '\'' || s[0] == '"' || s[0] == '`':
			end = s[:1]
		default:
			i++
			continue
		}
		clear(mask[i : i+len(end)])
		i += len(end)
	}
	if multi || end != "" {
		code = ""
	}
	return code, string(mask), end
}
