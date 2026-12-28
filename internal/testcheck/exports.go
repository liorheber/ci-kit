package testcheck

import (
	"bytes"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Reading a name the old code does not have gives undefined in JavaScript, so a
// test for a new constant fails like a real assertion, and expect(fn).toThrow()
// passes. Comparing what both versions export settles it.
var (
	jsExport      = regexp.MustCompile(`(?m)\bexport\s+(?:declare\s+)?(?:async\s+)?(?:function\s*\*?|class|const|let|var|enum|abstract\s+class)\s+([\w$]+)|\bexports\.([\w$]+)\s*=[^=]`)
	jsExportList  = regexp.MustCompile(`\bexport\s*\{([^}]*)\}|\bmodule\.exports\s*=\s*\{([^}]*)\}`)
	jsBinding     = regexp.MustCompile(`\bimport\s+([^;()]*?)\s*\bfrom\b|\b(?:const|let|var)\s+(\{[^}]*\}|[\w$]+)\s*=\s*(?:await\s+)?(?:require|import)\s*\(`)
	jsName        = regexp.MustCompile(`^[A-Za-z_$][\w$]*`)
	pyExport      = regexp.MustCompile(`(?m)^(?:async\s+def|def|class)\s+(\w+)|^(\w+)\s*(?::[^=\n]+)?=[^=]`)
	pyFrom        = regexp.MustCompile(`(?m)^[ \t]*from\s+\S+\s+import\s+(\([^)]*\)|[^\n]+)`)
	pyImport      = regexp.MustCompile(`(?m)^[ \t]*import\s+([^\n]+)`)
	pyLineComment = regexp.MustCompile(`#[^\n]*`)
)

func isPython(name string) bool { return strings.HasSuffix(name, ".py") }

// pairs reads "a, b as c" and "{a, b: c}" into local name and original name.
func pairs(list string) map[string]string {
	names := map[string]string{}
	for _, item := range strings.Split(strings.Trim(strings.TrimSpace(list), "{}()"), ",") {
		words := strings.Fields(strings.NewReplacer(":", " ", " as ", " ", "=", " = ").Replace(strings.TrimPrefix(strings.TrimSpace(item), "type ")))
		if len(words) == 0 {
			continue
		}
		original, local := words[0], words[0]
		if len(words) > 1 && words[1] != "=" {
			local = words[1]
		}
		names[local] = original
	}
	return names
}

// exported lists the names a module offers to its tests.
func exported(name, src string) map[string]bool {
	names := map[string]bool{}
	if isPython(name) {
		for _, m := range pyExport.FindAllStringSubmatch(src, -1) {
			names[m[1]+m[2]] = true
		}
		for _, m := range pyFrom.FindAllStringSubmatch(pyLineComment.ReplaceAllString(src, ""), -1) {
			for local := range pairs(m[1]) {
				names[local] = true
			}
		}
		return names
	}
	code := blank(src)
	for _, m := range jsExport.FindAllStringSubmatch(code, -1) {
		names[m[1]+m[2]] = true
	}
	for _, m := range jsExportList.FindAllStringSubmatch(code, -1) {
		for local := range pairs(m[1]) {
			names[local] = true
		}
		for _, item := range strings.Split(m[2], ",") {
			if key := jsName.FindString(strings.TrimSpace(item)); key != "" {
				names[key] = true
			}
		}
	}
	return names
}

// novelty returns a new name that a test uses, or "". Setup code outside the
// tests counts for all of them.
func novelty(file, src string, tests []found, fresh map[string]bool) func(found) string {
	if len(fresh) == 0 {
		return func(found) string { return "" }
	}
	code := src
	direct, spaces := map[string]string{}, []string{}
	bind := func(list string) {
		for local, original := range pairs(list) {
			if fresh[original] {
				direct[local] = original
			}
			spaces = append(spaces, local)
		}
	}
	hide := func(from, to int) {
		code = code[:from] + regexp.MustCompile(`[^\n]`).ReplaceAllString(code[from:to], " ") + code[to:]
	}
	if isPython(file) {
		code = pyLineComment.ReplaceAllStringFunc(code, func(s string) string { return strings.Repeat(" ", len(s)) })
		for _, pattern := range []*regexp.Regexp{pyFrom, pyImport} {
			for _, m := range pattern.FindAllStringSubmatchIndex(code, -1) {
				bind(code[m[2]:m[3]])
				hide(m[0], m[1])
			}
		}
	} else {
		code = blank(src)
		for _, m := range jsBinding.FindAllStringSubmatchIndex(code, -1) {
			clause := ""
			for _, g := range [][2]int{{m[2], m[3]}, {m[4], m[5]}} {
				if g[0] >= 0 {
					clause = code[g[0]:g[1]]
				}
			}
			outer, braces, _ := strings.Cut(clause, "{")
			bind(braces)
			for _, word := range strings.FieldsFunc(outer, func(r rune) bool { return strings.ContainsRune(" ,*\t\r\n", r) }) {
				if word != "as" && word != "type" {
					spaces = append(spaces, word)
				}
			}
			hide(m[0], m[1])
		}
	}
	uses := func(text string) string {
		for _, local := range sortedKeys(direct) {
			original := direct[local]
			if regexp.MustCompile(`(?:^|[^\w$.])` + regexp.QuoteMeta(local) + `(?:$|[^\w$])`).MatchString(text) {
				return original
			}
		}
		for _, space := range spaces {
			q := regexp.QuoteMeta(space)
			for _, m := range regexp.MustCompile(`(?:^|[^\w$.])`+q+`(?:\?)?\.([\w$]+)|(?:^|[^\w$.])`+q+`\s*,\s*["'](\w+)["']`).FindAllStringSubmatch(text, -1) {
				if fresh[m[1]+m[2]] {
					return m[1] + m[2]
				}
			}
		}
		if isPython(file) {
			for _, m := range regexp.MustCompile(`["'](?:\w+\.)+(\w+)["']`).FindAllStringSubmatch(text, -1) {
				if fresh[m[1]] {
					return m[1]
				}
			}
		}
		return ""
	}
	lines := strings.Split(code, "\n")
	text := func(f found) string { return strings.Join(lines[f.start-1:min(f.end, len(lines))], "\n") }
	outside := append([]string{}, lines...)
	for _, f := range tests {
		for i := f.start - 1; i < f.end && i < len(outside); i++ {
			outside[i] = ""
		}
	}
	shared := uses(strings.Join(outside, "\n"))
	return func(f found) string {
		if name := uses(text(f)); name != "" {
			return name
		}
		return shared
	}
}

// Files that usually hold expectations or input rather than behavior.
var dataFile = regexp.MustCompile(`(?i)\.(json|jsonl|ndjson|txt|csv|tsv|xml|out|bin|dat|png|jpe?g|gif|webp)$`)

func isData(name string) bool {
	base := path.Base(name)
	return dataFile.MatchString(base) && len(base) > 5 && base != "package.json" && base != "package-lock.json" && base != "tsconfig.json"
}

var prose = regexp.MustCompile(`(?i)\.(md|mdx|rst|adoc)$|(^|/)(LICENSE|CHANGELOG|CODEOWNERS|AUTHORS|\.gitignore)$`)

// bare is a test without comments, whitespace, quote style and trailing
// commas. Two versions with the same bare text do the same thing.
func bare(src string, python bool) string {
	b := []byte{}
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case python && c == '#', !python && strings.HasPrefix(src[i:], "//") && (i == 0 || src[i-1] != ':'):
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				end = len(src) - i
			}
			i += end - 1
		case !python && strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return string(b)
			}
			i += end + 3
		case c == '"' || c == '\'' || c == '`':
			quote, multi := string(c), c == '`'
			if python && strings.HasPrefix(src[i:], strings.Repeat(quote, 3)) {
				quote, multi = strings.Repeat(quote, 3), true
			}
			j := i + len(quote)
			for ; j < len(src) && !strings.HasPrefix(src[j:], quote) && (multi || src[j] != '\n'); j++ {
				if src[j] == '\\' {
					j++
				}
			}
			b = append(b, "\x01"+src[min(i+len(quote), len(src)):min(j, len(src))]+"\x01"...)
			i = j + len(quote) - 1
			if j < len(src) && src[j] == '\n' && !multi {
				i = j
			}
		case strings.IndexByte(" \t\r\n", c) >= 0:
		case strings.IndexByte(")]}", c) >= 0:
			b = append(bytes.TrimSuffix(b, []byte(",")), c)
		default:
			b = append(b, c)
		}
	}
	return string(b)
}

func sortedKeys(m map[string]string) []string {
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
