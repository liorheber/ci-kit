package imports

import (
	"path"
	"regexp"
	"strings"
	"unicode"
)

type Ref struct {
	Specifier string
	Line      int
	Kind      string
}

var (
	importFrom = regexp.MustCompile(`\bimport\s+(?:type\s+)?(?:[^'"\n]+?\s+from\s+)?['"]([^'"]+)['"]`)
	exportFrom = regexp.MustCompile(`\bexport\s+(?:type\s+)?(?:\*(?:\s+as\s+\w+)?|\{[^}]*\})\s+from\s*['"]([^'"]+)['"]`)
	requireRe  = regexp.MustCompile(`\brequire\s*\(\s*['"]([^'"]+)['"]\s*\)`)
	dynamicRe  = regexp.MustCompile(`\bimport\s*\(\s*['"]([^'"]+)['"]\s*\)`)
	goImport   = regexp.MustCompile("(?m)^\\s*(?:import\\s+(?:\\w+\\s+)?)?[\"`]([^\"`]+)[\"`]")
)

func Extract(filePath, source string) []Ref {
	cleaned := stripComments(source)
	var found []Ref
	seen := map[string]struct{}{}
	push := func(spec string, index int, kind string) {
		line := lineOf(cleaned, index)
		key := kind + ":" + spec + ":" + itoa(line)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		found = append(found, Ref{Specifier: spec, Line: line, Kind: kind})
	}
	ext := strings.ToLower(path.Ext(filePath))
	if ext == ".go" {
		for _, m := range goImport.FindAllStringSubmatchIndex(cleaned, -1) {
			if len(m) >= 4 {
				push(cleaned[m[2]:m[3]], m[0], "import")
			}
		}
		return found
	}
	for _, m := range importFrom.FindAllStringSubmatchIndex(cleaned, -1) {
		push(cleaned[m[2]:m[3]], m[0], "import")
	}
	for _, m := range exportFrom.FindAllStringSubmatchIndex(cleaned, -1) {
		push(cleaned[m[2]:m[3]], m[0], "export")
	}
	for _, m := range requireRe.FindAllStringSubmatchIndex(cleaned, -1) {
		push(cleaned[m[2]:m[3]], m[0], "require")
	}
	for _, m := range dynamicRe.FindAllStringSubmatchIndex(cleaned, -1) {
		push(cleaned[m[2]:m[3]], m[0], "dynamic")
	}
	return found
}

func Resolve(fromFile, specifier string) string {
	if specifier == "" {
		return ""
	}
	if !strings.HasPrefix(specifier, ".") {
		return specifier
	}
	dir := path.Dir(strings.ReplaceAll(fromFile, "\\", "/"))
	joined := path.Clean(path.Join(dir, specifier))
	return joined
}

func stripComments(source string) string {
	var b strings.Builder
	b.Grow(len(source))
	i := 0
	state := "code"
	for i < len(source) {
		ch := source[i]
		var next byte
		if i+1 < len(source) {
			next = source[i+1]
		}
		switch state {
		case "code":
			if ch == '/' && next == '/' {
				state = "line"
				b.WriteString("  ")
				i += 2
				continue
			}
			if ch == '/' && next == '*' {
				state = "block"
				b.WriteString("  ")
				i += 2
				continue
			}
			if ch == '\'' {
				state = "single"
			} else if ch == '"' {
				state = "double"
			} else if ch == '`' {
				state = "template"
			}
			b.WriteByte(ch)
			i++
		case "line":
			if ch == '\n' {
				state = "code"
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
			i++
		case "block":
			if ch == '*' && next == '/' {
				state = "code"
				b.WriteString("  ")
				i += 2
				continue
			}
			if ch == '\n' {
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
			i++
		default:
			b.WriteByte(ch)
			if ch == '\\' && i+1 < len(source) {
				b.WriteByte(source[i+1])
				i += 2
				continue
			}
			if (state == "single" && ch == '\'') || (state == "double" && ch == '"') || (state == "template" && ch == '`') {
				state = "code"
			}
			i++
		}
	}
	return b.String()
}

func lineOf(source string, index int) int {
	line := 1
	if index > len(source) {
		index = len(source)
	}
	for i := 0; i < index; i++ {
		if source[i] == '\n' {
			line++
		}
	}
	return line
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func IsCodeFile(filePath string) bool {
	ext := strings.ToLower(path.Ext(filePath))
	switch ext {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte":
		return true
	default:
		return false
	}
}

func IsStoryFile(filePath string) bool {
	base := strings.ToLower(path.Base(filePath))
	return strings.Contains(base, ".stories.") || strings.Contains(base, ".story.")
}

func Identifiers(source string) []string {
	var out []string
	seen := map[string]struct{}{}
	var cur strings.Builder
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		id := cur.String()
		cur.Reset()
		if len(id) < 3 {
			return
		}
		if unicode.IsUpper(rune(id[0])) || strings.Contains(id, "_") {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				out = append(out, id)
			}
		}
	}
	for _, r := range source {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			cur.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return out
}
