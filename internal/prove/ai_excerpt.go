package prove

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/liorheber/ci-kit/internal/review"
)

type aiExcerpt struct {
	Path string   `json:"path"`
	Base []string `json:"base"`
	Head []string `json:"head"`
}

var (
	excludedSource   = regexp.MustCompile(`(?i)(^|[/_.-])(tests?|specs?|fixtures?|testdata|conftest|mocks?|vendor|third_party|node_modules|venv|dist|build|bundle|gen|generated|min|minified|pb|pb2|snapshots?)([/_.-]|$)`)
	generatedSource  = regexp.MustCompile(`(?i)@generated|code generated|auto[- ]?generated|(?m:^\s*(?://|#|/\*|\*)\s*[^\n]*generated (by|file))|do not edit`)
	credentialSource = regexp.MustCompile(`(api|access|private)[-_ ]?key|tokens?(\b|_)|\b(pwd|auth|jwt|dsn)\b["']?\s*[:=]`)
	identifierStart  = regexp.MustCompile(`^[a-zA-Z_$]`)
	genericKey       = regexp.MustCompile(`(?i)\bkey\b["']?[ \t]*[:=][ \t]*`)
	// A descriptive snake_case definition can exceed the opaque token
	// threshold. Only exempt its identifier, never a literal or comment.
	longDefinition = regexp.MustCompile(`^[ \t]*(?:async[ \t]+)?def[ \t]+([a-z]{1,16}(?:_[a-z]{1,16}){2,11})[ \t]*\(`)
	opaqueValue    = regexp.MustCompile(`[A-Za-z0-9+/=_-]{32,}|(?:ASIA|AKIA)[0-9A-Z]{16}|glpat-|AIza[\w-]{20}|eyJ[\w-]+\.`)
	// Python uses key for order functions. Mask only unambiguous neutral
	// defaults or forwarding, leaving literal and multiline assignments blocked.
	orderingKey    = regexp.MustCompile(`[(,][ \t]*key[ \t]*=[ \t]*(?:None|key)[ \t]*([,)])`)
	controlLine    = regexp.MustCompile(`^\s*(if|elif|else|switch|case|for|while|match|return|raise|throw|continue|break)\b`)
	functionHeader = regexp.MustCompile(`^\s*(export\s+)?(default\s+)?(async\s+)?(def |func |function\b|(const|let|var)\s+.*=>)`)
)

// Fast substring checks handle common markers. Only scan for assignments
// when a possible field name occurs in this file.
func excerptCredential(s string) bool {
	s = strings.ToLower(s)
	for _, marker := range []string{"password", "passwd", "passphrase", "secret", "credential", "bearer", "authorization", "cookie", "ssh-rsa", "ssh-ed25519"} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	for _, field := range []string{"key", "pwd", "auth", "jwt", "dsn", "token"} {
		if strings.Contains(s, field) {
			return credentialSource.MatchString(s)
		}
	}
	return false
}

// Call only on the fresh, private snapshots before running repository code.
// Group once and bound attempts as well as results, including on rejected files.
func aiExcerpts(ctx context.Context, roots [2]string, edits []Edit) []aiExcerpt {
	var paths []string
	groups := map[string][]Edit{}
	for _, e := range edits[:min(len(edits), 50000)] {
		if ctx.Err() != nil {
			return nil
		}
		if len(e.Path) > 240 || e.BaseCount == 0 && e.HeadCount == 0 {
			continue
		}
		if _, seen := groups[e.Path]; !seen {
			if len(paths) >= 32 {
				continue
			}
			paths = append(paths, e.Path)
		}
		if len(groups[e.Path]) < 4 {
			groups[e.Path] = append(groups[e.Path], e)
		}
	}
	var out []aiExcerpt
	for _, path := range paths {
		if ctx.Err() != nil {
			return nil
		}
		if _, ok := language(path); !ok || !goPrefix.MatchString(path) || !filepath.IsLocal(path) ||
			excludedSource.MatchString(path) || excerptCredential(path) ||
			opaqueValue.MatchString(strings.ReplaceAll(path, "/", ".")) || review.Sensitive(path) {
			continue
		}
		a, ok := excerptSide(roots[0], path, groups[path], false)
		if !ok {
			continue
		}
		b, ok := excerptSide(roots[1], path, groups[path], true)
		if !ok || len(a)+len(b) == 0 {
			continue
		}
		out = append(out, aiExcerpt{path, a, b})
		if len(out) == 8 {
			break
		}
	}
	return out
}

func excerptSource(root, path string) ([]string, bool) {
	const limit = 256 << 10
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return nil, false
	}
	for _, part := range strings.Split(path, "/") {
		root = filepath.Join(root, part)
		info, err = os.Lstat(root)
		if os.IsNotExist(err) {
			// Only a zero anchor can refer to this side of a new/deleted file.
			return nil, true
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil, false
		}
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, false
	}
	f, err := os.Open(root)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit || !utf8.Valid(data) {
		return nil, false
	}
	if len(data) == 0 {
		return nil, true
	}
	// Reject whole files for credential markers, including assignments where
	// the value is on a separate line, well outside the selected context.
	s := string(data)
	if strings.ContainsRune(s, 0) || strings.Count(s, "\n") > 20000 ||
		generatedSource.MatchString(s[:min(len(s), 4096)]) {
		return nil, false
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for _, line := range lines {
		if len(line) > 640 {
			return nil, false
		}
	}

	if excerptCredential(s) {
		return nil, false
	}
	// A bare key can also mean a sort key, index or map field. Omit
	// nonliteral bindings locally. Ambiguous, quoted and continued values
	// still exclude the file. Strong markers above always exclude it.
	if strings.Contains(strings.ToLower(s), "key") {
		for i, line := range lines {
			if strings.HasSuffix(path, ".py") {
				line = orderingKey.ReplaceAllString(line, "ordering$1")
			}
			for _, m := range genericKey.FindAllStringIndex(line, -1) {
				rest := strings.TrimSpace(line[m[1]:])
				// Delimiters may surround the whole example, as in a
				// Markdown code span in a production comment.
				if strings.Count(line, "`")%2 == 0 {
					rest = strings.ReplaceAll(rest, "`", "")
				}
				if !singleLineKeyBinding(rest) {
					return nil, false
				}
				lines[i] = ""
			}
		}
	}
	return lines, true
}

// Accept a computed binding for line removal only if the right-hand
// side starts with an identifier and its subscripts close on this line.
// Quoted text cannot close a delimiter. Reject multiline literals.
func singleLineKeyBinding(s string) bool {
	if !identifierStart.MatchString(s) || strings.HasSuffix(s, "\\") || strings.ContainsAny(s, "{`") || strings.Contains(s, "\"\"\"") || strings.Contains(s, "'''") {
		return false
	}
	var quote rune
	var escaped bool
	var stack []rune
	for _, c := range s {
		if quote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '[':
			stack = append(stack, ']')
		case '(':
			stack = append(stack, ')')
		case ']', ')':
			if len(stack) > 0 {
				if stack[len(stack)-1] != c {
					return false
				}
				stack = stack[:len(stack)-1]
			}
		case '#', '/':
			return len(stack) == 0
		}
	}
	// A trailing single quote can also end prose or a quoted
	// example beginning before the assignment. A quoted RHS,
	// continuation or unclosed subscript was already excluded.
	return len(stack) == 0
}

func excerptSide(root, path string, edits []Edit, head bool) ([]string, bool) {
	lines, ok := excerptSource(root, path)
	if !ok {
		return nil, false
	}
	priority := map[int]int{}
	add := func(n, rank int) {
		if prev, exists := priority[n]; n > 0 && n <= len(lines) && (!exists || rank < prev) {
			priority[n] = rank
		}
	}
	for _, e := range edits {
		start, count := e.BaseStart, e.BaseCount
		if head {
			start, count = e.HeadStart, e.HeadCount
		}
		if start < 0 || count < 0 || start > len(lines) || count > 0 && (start == 0 || count > len(lines)-start+1) {
			return nil, false
		}
		if count == 0 {
			start++
		}
		for n := start; n < start+min(count, 12); n++ {
			add(n, 0)
		}
		for n := min(start, len(lines)); n >= max(1, start-80); n-- {
			if functionHeader.MatchString(lines[n-1]) {
				if strings.HasSuffix(path, ".py") {
					add(pythonEnclosingClass(lines, n), 1)
				}
				add(n, 1)
				// An early return or outer loop can determine the shape of
				// every valid call. Keep these ahead of filler, even when
				// the guard is far from the edit. All lines pass through
				// the same source filters and per-side byte budget below.
				for j := n + 1; j < start; j++ {
					line := strings.TrimSpace(lines[j-1])
					if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
						continue
					}
					if controlLine.MatchString(line) {
						add(j, 3)
					} else {
						add(j, 6+start-j)
					}
				}
				break
			}
		}
		for i := 0; i < 4; i++ {
			add(start-i-1, 2+i)
			add(start+count+i, 2+i)
		}
	}
	if strings.HasSuffix(path, ".go") {
		goConsumerLines(lines, edits, head, add)
	}
	// Prefer edited lines, then signatures and nearby context. Two 1880-byte
	// arrays plus a 240-byte ASCII path and JSON framing fit in 4 KiB/file.
	var indices []int
	for n := range priority {
		indices = append(indices, n)
	}
	sort.Slice(indices, func(i, j int) bool {
		a, b := indices[i], indices[j]
		return priority[a] < priority[b] || priority[a] == priority[b] && a < b
	})
	budget := 1880 - 2
	selected := map[int]string{}
	for _, n := range indices {
		line := strings.TrimRight(lines[n-1], "\r\t ")
		if line == "" || review.Sensitive(line) {
			continue
		}
		if opaqueValue.MatchString(line) {
			if !strings.HasSuffix(path, ".py") {
				continue
			}
			m := longDefinition.FindStringSubmatchIndex(line)
			if m == nil || m[3]-m[2] < 32 || opaqueValue.MatchString(line[:m[2]]+"f"+line[m[3]:]) {
				continue
			}
		}
		marker := ""
		if priority[n] == 0 {
			marker = "*"
		}
		text := fmt.Sprintf("%d%s: %s", n, marker, line)
		encoded, _ := json.Marshal(text)
		if len(encoded)+1 <= budget {
			selected[n] = text
			budget -= len(encoded) + 1
		}
	}
	sort.Ints(indices)
	out := []string{}
	for _, n := range indices {
		if text, ok := selected[n]; ok {
			out = append(out, text)
		}
	}
	return out, true
}

// Include the signatures of same-file consumers when an edit changes a
// package-level initializer. Use physical locations, ignoring //line directives.
// Follow calls through two additional levels, just as Go discovery does.
func goConsumerLines(lines []string, edits []Edit, head bool, add func(int, int)) {
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, "", strings.Join(lines, "\n"), 0)
	if err != nil {
		return
	}
	line := func(p token.Pos) int { return fs.PositionFor(p, false).Line }
	affected := map[*ast.Object]bool{}
	for _, decl := range file.Decls {
		group, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range group.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, e := range edits {
				start, n := e.BaseStart, e.BaseCount
				if head {
					start, n = e.HeadStart, e.HeadCount
				}
				if n == 0 || start > line(value.End()) || start+n <= line(value.Pos()) {
					continue
				}
				for _, name := range value.Names {
					if name.Obj != nil {
						affected[name.Obj] = true
					}
				}
				add(line(value.Pos()), 1)
			}
		}
	}
	for depth := 0; depth < 3 && len(affected) > 0; depth++ {
		next := map[*ast.Object]bool{}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			found := false
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				if id, ok := node.(*ast.Ident); ok && !found && affected[id.Obj] {
					add(line(fn.Pos()), 1)
					add(line(id.Pos()), 2)
					if fn.Name.Obj != nil {
						next[fn.Name.Obj] = true
					}
					found = true
				}
				return !found
			})
			if found {
				for _, name := range goPackageWrites(fn, file.Scope.Objects) {
					next[file.Scope.Objects[name]] = true
				}
			}
		}
		affected = next
	}
}

// A nearby method signature can omit the class name required for dispatch.
func pythonEnclosingClass(lines []string, n int) int {
	indent := func(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }
	level := indent(lines[n-1])
	for i := n - 1; level > 0 && i >= max(1, n-500); i-- {
		s := lines[i-1]
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || indent(s) >= level {
			continue
		}
		if strings.HasPrefix(trimmed, "class ") {
			return i
		}
		level = indent(s)
	}
	return 0
}
