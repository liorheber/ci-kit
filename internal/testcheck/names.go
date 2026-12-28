package testcheck

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// offer is what a module gives a test that the old code lacks.
type offer struct {
	names map[string]bool
	all   bool // the module itself is new
}

func (o offer) has(name string) bool { return o.all || o.names[name] }

// lookup answers for the module that an import in file names.
type lookup func(file, module string) offer

// binding is one import statement, or one variable set from an import.
type binding struct {
	from, to int
	module   string
	items    [][2]string // local name and the name in the module
	whole    []string    // names bound to the module or its default export
	call     int         // offset of require(...) or import(...), or -1
}

var (
	jsBinding = regexp.MustCompile(`\bimport\s+([^;()'"]*?)\s*\bfrom\b|(?:\b(?:const|let|var)\s+)?(\{[^{}]*\}|[\w$]+)\s*=\s*((?:await\s+)?(?:require|import|(?:vi|jest)\.(?:importActual|requireActual))\s*(?:<[^()]*>)?\()`)
	jsUnpack  = regexp.MustCompile(`\b(?:const|let|var)\s+(\{[^{}]*\})\s*=\s*([\w$]+)\s*[;\n]`)
	pyFrom    = regexp.MustCompile(`(?m)^[ \t]*(from[ \t]+(\S+)[ \t]+import[ \t]+(\([^)]*\)|[^\n;]+))`)
	pyImport  = regexp.MustCompile(`(?m)^[ \t]*(import[ \t]+([^\n;]+))`)
	pyDotted  = regexp.MustCompile(`["']((?:\w+\.)+)(\w+)["']`)
	pyHook    = regexp.MustCompile(`^(setUp|tearDown|asyncSetUp|asyncTearDown|setup|teardown|pytest_)\w*$`)
	pyName    = regexp.MustCompile(`^\s*(?:async\s+)?(?:def|class)\s+(\w+)|^\s*(\w+)\s*(?::[^=]+)?=[^=]`)
	jsDefines = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?(?:(?:function\s*\*?|class|const|let|var)\s+)([\w$]+)`)
)

// pairs reads "a, b as c" and "{a, b: c}" into local and original names.
func pairs(list string) [][2]string {
	names := [][2]string{}
	for _, item := range strings.Split(strings.Trim(strings.TrimSpace(list), "{}()"), ",") {
		item = strings.TrimPrefix(strings.TrimSpace(item), "type ")
		words := strings.Fields(strings.NewReplacer(":", " ", "=", " = ").Replace(item))
		if len(words) == 0 || words[0] == "*" || strings.HasPrefix(words[0], "...") {
			continue
		}
		local := words[0]
		if len(words) > 2 && words[1] == "as" {
			local = words[2]
		} else if len(words) > 1 && words[1] != "=" && words[1] != "as" {
			local = words[1]
		}
		names = append(names, [2]string{local, words[0]})
	}
	return names
}

// bindings reads the imports of a test file or helper, and returns the source
// with comments and strings blanked where that is safe.
func bindings(file, src string) ([]binding, string) {
	list := []binding{}
	if isPython(file) {
		code := pyLineComment.ReplaceAllStringFunc(src, func(s string) string { return strings.Repeat(" ", len(s)) })
		for _, m := range pyFrom.FindAllStringSubmatchIndex(code, -1) {
			list = append(list, binding{from: m[2], to: m[3], module: code[m[4]:m[5]], items: pairs(code[m[6]:m[7]]), call: -1})
		}
		for _, m := range pyImport.FindAllStringSubmatchIndex(code, -1) {
			for _, item := range pairs(code[m[4]:m[5]]) {
				list = append(list, binding{from: m[2], to: m[3], module: item[1], whole: item[:1], call: -1})
			}
		}
		return list, code
	}
	code := blank(src)
	for _, m := range jsBinding.FindAllStringSubmatchIndex(code, -1) {
		b := binding{from: m[0], to: m[1], call: -1}
		at := skipSpace(code, m[1])
		if at >= len(src) || strings.IndexByte("'\"`", src[at]) < 0 {
			continue
		}
		b.module, b.to = literal(src, at)
		clause := ""
		if m[2] >= 0 {
			clause = code[m[2]:m[3]]
		} else {
			clause, b.call = code[m[4]:m[5]], m[6]
			if end := closing(code, m[1]-1); end >= 0 {
				b.to = end + 1
			}
		}
		outer, braces, _ := strings.Cut(clause, "{")
		b.items = pairs(braces)
		if strings.TrimSpace(outer) == "type" {
			continue
		}
		for _, word := range strings.FieldsFunc(outer, func(r rune) bool { return strings.ContainsRune(" ,*\t\r\n", r) }) {
			if word != "as" && word != "type" {
				b.whole = append(b.whole, word)
			}
		}
		list = append(list, b)
	}
	return list, code
}

func submodule(module, name string) string {
	if strings.HasSuffix(module, ".") {
		return module + name
	}
	return module + "." + name
}

type space struct {
	name string
	offer
}

func word(name string, member bool) *regexp.Regexp {
	before := `(?:^|[^\w$.])`
	if member {
		before = `(?:^|[^\w$])`
	}
	return regexp.MustCompile(before + regexp.QuoteMeta(name) + `(?:$|[^\w$])`)
}

// novelty finds names a test uses that the change added. The first result
// answers for one test. The others describe what the file passes on to those
// that import it: its own names that depend on new code, and a name that code
// outside any definition uses.
func novelty(file, src string, tests []found, find lookup) (func(found) string, map[string]string, string) {
	list, code := bindings(file, src)
	direct, spaces := map[string]string{}, []space{}
	masked := []byte(code)
	for _, b := range list {
		o := find(file, b.module)
		for _, item := range b.items {
			if o.has(item[1]) {
				direct[item[0]] = item[1]
			} else if isPython(file) {
				if sub := find(file, submodule(b.module, item[1])); sub.all {
					direct[item[0]] = item[1]
				} else if len(sub.names) > 0 {
					spaces = append(spaces, space{item[0], sub})
				}
			}
		}
		for _, name := range b.whole {
			if o.all || o.names["default"] {
				direct[name] = name
			} else if len(o.names) > 0 {
				spaces = append(spaces, space{name, o})
			}
		}
	}
	hide := func(from, to int) {
		for i := from; i < to; i++ {
			if masked[i] != '\n' {
				masked[i] = ' '
			}
		}
	}
	for _, b := range list {
		hide(b.from, b.to)
	}
	if !isPython(file) {
		for _, m := range jsUnpack.FindAllStringSubmatchIndex(string(masked), -1) {
			for _, s := range spaces {
				if s.name != code[m[4]:m[5]] {
					continue
				}
				for _, item := range pairs(code[m[2]:m[3]]) {
					if s.has(item[1]) {
						direct[item[0]] = item[1]
					}
				}
				hide(m[0], m[1])
			}
		}
	}
	code = string(masked)
	type pattern struct {
		is     *regexp.Regexp
		reason string // the new name, or "" to take it from the match
		offer  offer
		scope  span
	}
	everywhere := span{start: 1, end: strings.Count(code, "\n") + 1}
	patterns := []pattern{}
	for _, local := range sortedKeys(direct) {
		patterns = append(patterns, pattern{is: word(local, false), reason: direct[local], scope: everywhere})
	}
	for _, s := range spaces {
		q := regexp.QuoteMeta(s.name)
		patterns = append(patterns, pattern{is: regexp.MustCompile(`(?:^|[^\w$.])` + q + `(?:\?)?\.([\w$]+)|(?:^|[^\w$.])` + q + `\s*,\s*["'](\w+)["']`), offer: s.offer, scope: everywhere})
	}
	uses := func(text string, at span) string {
		for _, p := range patterns {
			if at.end < p.scope.start || p.scope.end < at.start {
				continue
			}
			if p.reason != "" {
				if p.is.MatchString(text) {
					return p.reason
				}
				continue
			}
			for _, m := range p.is.FindAllStringSubmatch(text, -1) {
				if p.offer.has(m[1] + m[2]) {
					return m[1] + m[2]
				}
			}
		}
		if isPython(file) {
			for _, m := range pyDotted.FindAllStringSubmatch(text, -1) {
				if find(file, strings.TrimSuffix(m[1], ".")).has(m[2]) {
					return m[2]
				}
			}
		}
		return ""
	}
	lines := strings.Split(code, "\n")
	indent := func(i int) int { return len(lines[i]) - len(strings.TrimLeft(lines[i], " \t")) }
	inTest := func(i int) bool {
		return slices.ContainsFunc(tests, func(f found) bool { return f.start <= i+1 && i+1 <= f.end })
	}
	block := func(i int) span {
		end := i
		for j := i + 1; j < len(lines); j++ {
			text := strings.TrimSpace(lines[j])
			if text != "" && indent(j) <= indent(i) && !strings.ContainsAny(text[:1], ")]}") {
				break
			}
			if text != "" {
				end = j
			}
		}
		return span{start: i + 1, end: end + 1}
	}
	defines := func(i int) (string, bool) {
		p := jsDefines
		if isPython(file) {
			p = pyName
		}
		m := p.FindStringSubmatch(lines[i])
		if m == nil {
			return "", false
		}
		name := strings.Join(m[1:], "")
		hook := isPython(file) && pyHook.MatchString(name)
		for j := i - 1; j >= 0 && strings.HasPrefix(strings.TrimSpace(lines[j]), "@"); j-- {
			hook = hook || strings.Contains(lines[j], "autouse=True")
		}
		return name, hook
	}
	// owner climbs from a line to the definitions around it, by indentation.
	owner := func(i int) ([]string, span) {
		for strings.HasPrefix(strings.TrimSpace(lines[i]), "@") && i+1 < len(lines) {
			i++
		}
		names, always := []string{}, false
		for {
			b := block(i)
			if slices.ContainsFunc(tests, func(f found) bool { return b.start < f.start && f.end <= b.end }) {
				if always {
					names = nil
				}
				return names, b
			}
			name, hook := defines(i)
			// The outermost definition decides. A beforeEach has no name.
			always = name == "" || hook
			if name != "" {
				names = append(names, name)
			}
			up := i - 1
			for up >= 0 && (strings.TrimSpace(lines[up]) == "" || indent(up) >= indent(i)) {
				up--
			}
			if up < 0 {
				if always {
					names = nil
				}
				return names, everywhere
			}
			i = up
		}
	}
	type rule struct {
		scope  span
		reason string
	}
	always, passed, done := []rule{}, map[string]string{}, map[int]bool{}
	for changed := true; changed; {
		changed = false
		for i, line := range lines {
			if done[i] || strings.TrimSpace(line) == "" || inTest(i) {
				continue
			}
			reason := uses(line, span{start: i + 1, end: i + 1})
			if reason == "" {
				continue
			}
			done[i], changed = true, true
			names, scope := owner(i)
			if len(names) == 0 {
				always = append(always, rule{scope, reason})
			}
			for _, name := range names {
				patterns = append(patterns, pattern{is: word(name, true), reason: reason, scope: scope})
				passed[name] = reason
			}
		}
	}
	all := ""
	for _, r := range always {
		if r.scope == everywhere && all == "" {
			all = r.reason
		}
	}
	return func(f found) string {
		if name := uses(strings.Join(lines[f.start-1:min(f.end, len(lines))], "\n"), span{start: f.start, end: f.end}); name != "" {
			return name
		}
		for _, r := range always {
			if r.scope.start <= f.start && f.end <= r.scope.end {
				return r.reason
			}
		}
		return ""
	}, passed, all
}

// withoutNew removes imports that the old code cannot satisfy, so the other
// tests in the file still run. Line numbers stay the same. Tests that use a
// removed name are reported as not comparable, whatever they then do.
func withoutNew(file, src string, find lookup) string {
	list, _ := bindings(file, src)
	slices.SortFunc(list, func(a, b binding) int { return b.from - a.from })
	for i, b := range list {
		if i > 0 && list[i-1].from == b.from {
			continue // import a, b names two modules
		}
		o := find(file, b.module)
		lines := strings.Repeat("\n", strings.Count(src[b.from:b.to], "\n"))
		if isPython(file) {
			keep, gone := []string{}, []string{}
			for _, item := range b.items {
				if o.has(item[1]) || find(file, submodule(b.module, item[1])).all {
					gone = append(gone, item[0]+" = None")
				} else if item[0] != item[1] {
					keep = append(keep, item[1]+" as "+item[0])
				} else {
					keep = append(keep, item[0])
				}
			}
			if len(b.whole) == 1 && o.all && !strings.Contains(b.whole[0], ".") && !strings.Contains(src[b.from:b.to], ",") {
				gone = append(gone, b.whole[0]+" = None")
			}
			if len(gone) == 0 {
				continue
			}
			text := strings.Join(gone, "; ")
			if len(keep) > 0 {
				text = "from " + b.module + " import " + strings.Join(keep, ", ") + "; " + text
			}
			src = src[:b.from] + text + lines + src[b.to:]
			continue
		}
		if b.call >= 0 {
			if o.all {
				src = src[:b.call] + "({})" + strings.Repeat("\n", strings.Count(src[b.call:b.to], "\n")) + src[b.to:]
			}
			continue
		}
		keep, gone := []string{}, []string{}
		for _, item := range b.items {
			if o.has(item[1]) {
				gone = append(gone, "const "+item[0]+" = undefined")
			} else if item[0] != item[1] {
				keep = append(keep, item[1]+" as "+item[0])
			} else {
				keep = append(keep, item[0])
			}
		}
		if len(gone) == 0 && !o.all {
			continue
		}
		statement := src[b.from:b.to]
		if o.all {
			for _, name := range b.whole {
				gone = append(gone, "const "+name+" = undefined")
			}
			statement = ""
		} else if open, shut := strings.IndexByte(statement, '{'), strings.IndexByte(statement, '}'); open >= 0 && shut > open {
			// Type imports lose their marker, so keep them out of a value list.
			if strings.Contains(statement[open:shut], "type ") {
				continue
			}
			statement = strings.Join(strings.Fields(statement[:open]+"{ "+strings.Join(keep, ", ")+" }"+statement[shut+1:]), " ") + "; "
		}
		src = src[:b.from] + statement + strings.Join(gone, "; ") + lines + src[b.to:]
	}
	return src
}

// modules resolves imports against the files of the new revision.
type modules struct {
	files  []string
	old    func(string) (string, bool)
	now    func(string) (string, bool)
	change map[string]bool // paths outside tests that the change touched
	added  map[string]bool
	helper map[string]bool // paths copied onto the old code
	novel  map[string]bool // every new name, for imports that cannot be resolved
	seen   map[string]offer
}

var (
	jsStar   = regexp.MustCompile(`\bexport\s*\*\s*from\b`)
	pyStar   = regexp.MustCompile(`(?m)^\s*from\s+\S+\s+import\s+\*`)
	jsAlias  = regexp.MustCompile(`^(?:[@~#$]\w*/|[@~#])`)
	jsSuffix = regexp.MustCompile(`\.[cm]?[jt]sx?$`)
	jsOutput = regexp.MustCompile(`^(node:.*|vitest(/.*)?|jest|@jest/.*|chai|sinon|@testing-library/.*|react(-dom)?(/.*)?|assert(/strict)?|fs(/promises)?|path|os|util|url|child_process|crypto|events|stream|http|https|buffer|lodash(/.*)?)$`)
)

func (m *modules) resolve(file, module string) (paths []string, outside bool) {
	matches := func(stem string, anywhere bool, endings ...string) {
		for _, name := range m.files {
			for _, ending := range endings {
				if name == strings.TrimPrefix(stem+ending, "/") || anywhere && strings.HasSuffix(name, "/"+stem+ending) {
					paths = append(paths, name)
				}
			}
		}
	}
	if isPython(file) {
		rest := strings.TrimLeft(module, ".")
		if dots := len(module) - len(rest); dots > 0 {
			dir := path.Dir(file)
			for ; dots > 1; dots-- {
				dir = path.Dir(dir)
			}
			matches(path.Join(dir, strings.ReplaceAll(rest, ".", "/")), false, ".py", "/__init__.py")
		} else {
			matches(strings.ReplaceAll(rest, ".", "/"), true, ".py", "/__init__.py")
		}
		return paths, len(paths) == 0
	}
	if jsOutput.MatchString(module) {
		return nil, true
	}
	endings := []string{"", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", "/index.ts", "/index.tsx", "/index.js", "/index.jsx", "/index.mjs"}
	stem, anywhere := path.Join(path.Dir(file), module), false
	if !strings.HasPrefix(module, ".") {
		stem, anywhere = jsAlias.ReplaceAllString(module, ""), true
		if stem == module && !strings.Contains(module, "/") || strings.HasPrefix(module, "@") && !strings.HasPrefix(module, "@/") {
			return nil, false // a package, perhaps from this workspace
		}
	}
	matches(stem, anywhere, endings...)
	if len(paths) == 0 {
		// TypeScript imports name the output, ./price.js for price.ts.
		matches(jsSuffix.ReplaceAllString(stem, ""), anywhere, endings[1:]...)
	}
	return paths, false
}

func (m *modules) offer(file, module string) offer {
	paths, outside := m.resolve(file, module)
	if outside {
		return offer{}
	}
	if len(paths) == 0 {
		return offer{names: m.novel}
	}
	sum := offer{names: map[string]bool{}}
	for _, name := range paths {
		o := m.of(name)
		sum.all = sum.all || o.all
		for k := range o.names {
			sum.names[k] = true
		}
	}
	return sum
}

// of compares both versions of one file.
func (m *modules) of(name string) offer {
	if o, ok := m.seen[name]; ok {
		return o
	}
	m.seen[name] = offer{} // files can import each other
	o := offer{names: map[string]bool{}}
	src, _ := m.now(name)
	switch {
	case m.helper[name]:
		_, passed, all := novelty(name, src, nil, m.offer)
		for local := range passed {
			o.names[local] = true
		}
		o.all = all != ""
	case m.added[name]:
		o.all = true
	default:
		if m.change[name] {
			was, _ := m.old(name)
			before := exported(name, was)
			for local := range exported(name, src) {
				if !before[local] {
					o.names[local] = true
				}
			}
		}
		if !isPython(name) && jsStar.MatchString(src) || isPython(name) && pyStar.MatchString(src) {
			for local := range m.novel {
				o.names[local] = true
			}
		}
	}
	m.seen[name] = o
	return o
}
