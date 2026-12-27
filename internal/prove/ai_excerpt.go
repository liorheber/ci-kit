package prove

import (
	"context"
	"encoding/json"
	"fmt"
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
	generatedSource  = regexp.MustCompile(`(?i)@generated|code generated|auto[- ]?generated|generated (by|file)|do not edit`)
	credentialSource = regexp.MustCompile(`(api|access|private)[-_ ]?key|tokens?(\b|_)|\b(key|pwd|auth|jwt|dsn)\b["']?\s*[:=]`)
	opaqueValue      = regexp.MustCompile(`[A-Za-z0-9+/=_-]{32,}|(?:ASIA|AKIA)[0-9A-Z]{16}|glpat-|AIza[\w-]{20}|eyJ[\w-]+\.`)
	functionHeader   = regexp.MustCompile(`^\s*(export\s+)?(default\s+)?(async\s+)?(def |func |function\b|(const|let|var)\s+.*=>)`)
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
	return lines, true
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
				add(n, 1)
				break
			}
		}
		for i := 0; i < 4; i++ {
			add(start-i-1, 2+i)
			add(start+count+i, 2+i)
		}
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
		if line == "" || review.Sensitive(line) || opaqueValue.MatchString(line) {
			continue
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
