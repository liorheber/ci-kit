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
	jsExport      = regexp.MustCompile(`(?m)\bexport\s+(?:declare\s+)?(?:async\s+)?(?:function\s*\*?|class|enum|const\s+enum|abstract\s+class)\s+([\w$]+)|\bexports\.([\w$]+)\s*=[^=]`)
	jsExportVar   = regexp.MustCompile(`\bexport\s+(?:declare\s+)?(?:const|let|var)\s+`)
	jsExportList  = regexp.MustCompile(`\bexport\s*\{([^}]*)\}`)
	jsExportAll   = regexp.MustCompile(`\bmodule\.exports\s*=\s*\{`)
	jsDefault     = regexp.MustCompile(`\bexport\s+default\b|\bmodule\.exports\s*=`)
	jsName        = regexp.MustCompile(`^[A-Za-z_$][\w$]*`)
	pyExport      = regexp.MustCompile(`^(?:async\s+def|def|class)\s+(\w+)|^(\w+(?:\s*,\s*\w+)*)\s*(?::[^=]+)?=[^=]`)
	pyBranch      = regexp.MustCompile(`^(?:if|elif|else|try|except|finally|with)\b.*:$`)
	pyLineComment = regexp.MustCompile(`#[^\n]*`)
	pyFrom        = regexp.MustCompile(`(?m)^[ \t]*from[ \t]+(\S+)[ \t]+import[ \t]+(\([^)]*\)|[^\n;]+)`)
)

func isPython(name string) bool { return strings.HasSuffix(name, ".py") }

// exported lists the names a module offers to its tests.
func exported(name, src string) map[string]bool {
	names := map[string]bool{}
	if isPython(name) {
		src = pyLineComment.ReplaceAllString(src, "")
		// Names set inside a top-level if or try belong to the module too.
		open := []int{0} // indents of the branches around a line
		branch := false  // the line before opened one
		for _, line := range strings.Split(src, "\n") {
			text := strings.TrimSpace(line)
			if text == "" {
				continue
			}
			indent := len(line) - len(strings.TrimLeft(line, " \t"))
			if branch && indent > open[len(open)-1] {
				open = append(open, indent)
			}
			branch = false
			for indent < open[len(open)-1] {
				open = open[:len(open)-1]
			}
			if indent != open[len(open)-1] {
				continue
			}
			branch = pyBranch.MatchString(text)
			if m := pyExport.FindStringSubmatch(text); m != nil {
				for _, name := range strings.Split(m[1]+m[2], ",") {
					names[strings.TrimSpace(name)] = true
				}
			}
		}
		for _, m := range pyFrom.FindAllStringSubmatch(src, -1) {
			for _, item := range pairs(m[2]) {
				names[item[0]] = true
			}
		}
		return names
	}
	code := blank(src)
	if jsDefault.MatchString(code) {
		names["default"] = true
	}
	for _, m := range jsExportVar.FindAllStringIndex(code, -1) {
		for _, name := range declared(code, m[1]) {
			names[name] = true
		}
	}
	for _, m := range jsExport.FindAllStringSubmatch(code, -1) {
		names[m[1]+m[2]] = true
	}
	for _, m := range jsExportList.FindAllStringSubmatch(code, -1) {
		for _, item := range pairs(m[1]) {
			names[item[0]] = true
		}
	}
	for _, m := range jsExportAll.FindAllStringIndex(code, -1) {
		for _, key := range keys(code, m[1]) {
			names[key] = true
		}
	}
	return names
}

// keys lists the names at the top level of an object or enum, from just after
// its opening brace.
func keys(code string, i int) []string {
	names := []string{}
	for ; i < len(code) && code[i] != '}'; i++ {
		// A name follows the brace or a comma.
		i = skipSpace(code, i)
		if key := jsName.FindString(strings.TrimPrefix(code[min(i, len(code)):], "async ")); key != "" {
			names = append(names, key)
		}
		for ; i < len(code) && code[i] != ',' && code[i] != '}'; i++ {
			if strings.IndexByte("([{", code[i]) >= 0 {
				if i = closing(code, i); i < 0 {
					return names
				}
			}
		}
		if i < len(code) && code[i] == '}' {
			break
		}
	}
	return names
}

var (
	jsObject = regexp.MustCompile(`\benum\s+([\w$]+)\s*\{|\b(?:const|let|var)\s+([\w$]+)\s*(?::[^=;]+)?=\s*(?:Object\.freeze\s*\(\s*)?\{`)
	jsClass  = regexp.MustCompile(`\bclass\s+([\w$]+)[^{;]*\{`)
	jsStatic = regexp.MustCompile(`\bstatic\s+(?:(?:readonly|async)\s+)*([\w$]+)`)
	pyClass  = regexp.MustCompile(`^class\s+(\w+)`)
	pyTokens = regexp.MustCompile(`(?s)""".*?"""|\'\'\'.*?\'\'\'|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|#[^\n]*`)
)

// plain blanks comments and strings.
func plain(name, src string) string {
	if !isPython(name) {
		return blank(src)
	}
	return pyTokens.ReplaceAllStringFunc(src, func(s string) string {
		if s[0] != '#' {
			return "''" + strings.Repeat("\n", strings.Count(s, "\n"))
		}
		return ""
	})
}

// members lists what enums, constant objects and classes hold, by their name.
// JavaScript gives undefined for a missing one, which can satisfy a test.
func members(name, src string) map[string]map[string]bool {
	list := map[string]map[string]bool{}
	add := func(owner, member string) {
		if list[owner] == nil {
			list[owner] = map[string]bool{}
		}
		if member != "" {
			list[owner][member] = true
		}
	}
	code := plain(name, src)
	if !isPython(name) {
		for _, m := range jsObject.FindAllStringSubmatchIndex(code, -1) {
			owner := ""
			if m[2] >= 0 {
				owner = code[m[2]:m[3]]
			} else {
				owner = code[m[4]:m[5]]
			}
			add(owner, "")
			for _, key := range keys(code, m[1]) {
				add(owner, key)
			}
		}
		for _, m := range jsClass.FindAllStringSubmatchIndex(code, -1) {
			owner, end := code[m[2]:m[3]], closing(code, m[1]-1)
			add(owner, "")
			if end < 0 {
				continue
			}
			for _, s := range jsStatic.FindAllStringSubmatch(code[m[1]:end], -1) {
				add(owner, s[1])
			}
		}
		return list
	}
	owner, inner := "", 0
	for _, line := range strings.Split(code, "\n") {
		text := strings.TrimSpace(line)
		if text == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == 0 {
			owner, inner = "", 0
			if m := pyClass.FindStringSubmatch(text); m != nil {
				owner = m[1]
				add(owner, "")
			}
			continue
		}
		if owner != "" && inner == 0 {
			inner = indent
		}
		if m := pyExport.FindStringSubmatch(text); owner != "" && indent == inner && m != nil && !strings.Contains(m[1]+m[2], ",") {
			member := m[1] + m[2]
			if m[1] != "" {
				member += "()" // instances have it too
			}
			add(owner, member)
		}
	}
	return list
}

// declared reads the names in "a = 1, { b: c } = d" starting at i.
func declared(code string, i int) []string {
	names := []string{}
	for i < len(code) {
		i = skipSpace(code, i)
		if i < len(code) && (code[i] == '{' || code[i] == '[') {
			end := closing(code, i)
			if end < 0 {
				return names
			}
			for _, item := range pairs(strings.Trim(code[i:end+1], "[]")) {
				names = append(names, item[0])
			}
			i = end + 1
		} else if name := jsName.FindString(code[i:]); name != "" {
			names, i = append(names, name), i+len(name)
		} else {
			return names
		}
		// The next name follows a comma outside any bracket.
		for last := byte(0); ; i++ {
			if i >= len(code) || code[i] == ';' || code[i] == '\n' && last != '=' && last != 0 {
				return names
			}
			if code[i] == ',' {
				i++
				break
			}
			if strings.IndexByte("([{", code[i]) >= 0 {
				if i = closing(code, i); i < 0 {
					return names
				}
			}
			if code[i] != ' ' && code[i] != '\t' {
				last = code[i]
			}
		}
	}
	return names
}

// Files that usually hold expectations or input rather than behavior.
var dataFile = regexp.MustCompile(`(?i)\.(json|jsonl|ndjson|txt|csv|tsv|xml|out|bin|dat|png|jpe?g|gif|webp)$`)

// These can be the product itself, such as a workflow, so their folder decides.
var sampleFile = regexp.MustCompile(`(?i)(^|/)(examples?|samples?|cases|data|inputs?|expected)/.*\.(ya?ml|toml|sql|html?|svg|ini|graphql)$`)

func isData(name string) bool {
	base := path.Base(name)
	if sampleFile.MatchString(name) {
		return true
	}
	return dataFile.MatchString(base) && len(base) > 5 && base != "package.json" && base != "package-lock.json" && base != "tsconfig.json"
}

var prose = regexp.MustCompile(`(?i)\.(md|mdx|rst|adoc)$|(^|/)(LICENSE|CHANGELOG|CODEOWNERS|AUTHORS|\.gitignore|\.editorconfig|\.prettierrc[^/]*|\.prettierignore|\.eslintrc[^/]*|eslint\.config\.\w+|\.golangci\.ya?ml|renovate\.json)$|^\.(github|circleci|vscode|idea|husky)/|^\.gitlab-ci\.yml$`)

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
		case strings.IndexByte(" \t\r\n", c) >= 0 || !python && c == ';':
		case strings.IndexByte(")]}", c) >= 0:
			b = append(bytes.TrimSuffix(b, []byte(",")), c)
		default:
			b = append(b, c)
		}
	}
	if !python {
		b = jsLoneArgument.ReplaceAll(b, []byte("$1=>"))
	}
	return string(b)
}

// Prettier writes (x) => y where others write x => y.
var jsLoneArgument = regexp.MustCompile(`\(([\w$]+)\)=>`)

func sortedKeys[V any](m map[string]V) []string {
	keys := []string{}
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
