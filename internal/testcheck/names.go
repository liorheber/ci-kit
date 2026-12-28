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
	types map[string]bool     // erased before the test runs
	all   bool                // the module itself is new
	parts map[string][]string // new members of enums and objects that existed
}

func (o offer) has(name string) bool { return (o.all || o.names[name]) && !o.types[name] }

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
	jsInline  = regexp.MustCompile(`\b(?:require|import)\s*\(`)
	jsSpace   = regexp.MustCompile(`^import\b[^'"]*?\*\s*as\s+([\w$]+)`)
	jsMock    = regexp.MustCompile(`\b(?:jest|vi)\.(?:mock|doMock|unmock|dontMock)\s*\(`)
	jsForward = regexp.MustCompile(`\bexport\s*(\{[^{}]*\})\s*from\b`)
	jsDefines = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?(?:(?:function\s*\*?|class|const|let|var)\s+)([\w$]+)`)
)

// pairs reads "a, b as c" and "{a, b: c}" into local and original names.
func pairs(list string) [][2]string {
	names := [][2]string{}
	for _, item := range strings.Split(strings.Trim(strings.TrimSpace(list), "{}()"), ",") {
		item = strings.TrimSpace(item)
		if strings.HasPrefix(item, "type ") {
			continue
		}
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
// with comments and strings blanked.
func bindings(src string) ([]binding, string) {
	list := []binding{}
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

type space struct {
	name string
	offer
}

func word(name string, member bool) *regexp.Regexp {
	before := `(?:^|\.\.\.|[^\w$.])`
	if member {
		before = `(?:^|[^\w$])`
	}
	return regexp.MustCompile(before + regexp.QuoteMeta(name) + `(?:$|[^\w$])`)
}

// declares reports code that has its own variable or parameter of that name.
func declares(code, name string) bool {
	q := regexp.QuoteMeta(name)
	return regexp.MustCompile(`\b(?:const|let|var|function|class)\s+(?:` + q + `(?:$|[^\w$])|[{\[][^=;]*[^\w$]` + q + `\s*[,}\]=][^;]*=)|(?:\(|\([^()]*[^\w$.])` + q + `(?:[^\w$()][^()]*)?\)\s*=>|(?:^|[^\w$.])` + q + `\s*=>`).MatchString(code)
}

// novelty finds names a test uses that the change added. The first result
// answers for one test. The others describe what the file passes on to those
// that import it: its own names that depend on new code, and a name that code
// outside any definition uses.
func novelty(file, src string, tests []found, find lookup) (func(found) string, map[string]string, string) {
	list, code := bindings(src)
	direct, spaces := map[string]string{}, []space{}
	masked := []byte(code)
	parts := [][2]string{} // an expression and the new member it reads
	for _, b := range list {
		o := find(file, b.module)
		for _, item := range b.items {
			if o.has(item[1]) {
				direct[item[0]] = item[1]
				continue
			}
			for _, part := range o.parts[item[1]] {
				parts = append(parts, [2]string{item[0], part})
			}
		}
		for _, name := range b.whole {
			for _, owner := range sortedKeys(o.parts) {
				for _, part := range o.parts[owner] {
					parts = append(parts, [2]string{name + "." + owner, part})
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
	{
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
		local  string // set for an imported name
		reason string // the new name, or "" to take it from the match
		offer  offer
		scope  span
	}
	everywhere := span{start: 1, end: strings.Count(code, "\n") + 1}
	patterns := []pattern{}
	for _, local := range sortedKeys(direct) {
		patterns = append(patterns, pattern{is: word(local, false), local: local, reason: direct[local], scope: everywhere})
	}
	for _, part := range parts {
		is := regexp.MustCompile(`(?:^|\.\.\.|[^\w$.])` + regexp.QuoteMeta(part[0]) + `\s*\??\.\s*` + regexp.QuoteMeta(part[1]) + `(?:$|[^\w$])`)
		patterns = append(patterns, pattern{is: is, reason: part[0] + "." + part[1], scope: everywhere})
	}
	for _, s := range spaces {
		q := regexp.QuoteMeta(s.name)
		patterns = append(patterns, pattern{is: regexp.MustCompile(`(?:^|\.\.\.|[^\w$.])` + q + `(?:\?)?\.([\w$]+)|(?:^|\.\.\.|[^\w$.])` + q + `\s*,\s*["'](\w+)["']`), offer: s.offer, scope: everywhere})
	}
	// (await import('./x')).name and require('./x').name
	inline := map[int]string{}
	for _, m := range jsInline.FindAllStringIndex(code, -1) {
		at, end := skipSpace(code, m[1]), closing(code, m[1]-1)
		if end < 0 || at >= len(src) || strings.IndexByte("'\"`", src[at]) < 0 {
			continue
		}
		module, _ := literal(src, at)
		if name := jsMember.FindStringSubmatch(code[end+1:]); name != nil && find(file, module).has(name[1]) {
			inline[1+strings.Count(code[:m[0]], "\n")] = name[1]
		}
	}
	uses := func(text string, at span) string {
		for line := at.start; line <= at.end && len(inline) > 0; line++ {
			if inline[line] != "" {
				return inline[line]
			}
		}
		text = jsKey.ReplaceAllString(text, "$1 $2")
		for _, p := range patterns {
			if at.end < p.scope.start || p.scope.end < at.start {
				continue
			}
			if p.reason != "" {
				if p.is.MatchString(text) && (p.local == "" || !declares(text, p.local)) {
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
	defines := func(i int) string {
		if m := jsDefines.FindStringSubmatch(lines[i]); m != nil {
			return m[1]
		}
		return ""
	}
	// owner climbs from a line to the definitions around it, by indentation.
	owner := func(i int) ([]string, span) {
		names, always := []string{}, false
		for {
			b := block(i)
			if slices.ContainsFunc(tests, func(f found) bool { return b.start < f.start && f.end <= b.end }) {
				if always {
					names = nil
				}
				return names, b
			}
			name := defines(i)
			// The outermost definition decides. A beforeEach has no name.
			always = name == ""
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
				if m := regexp.MustCompile(`\bexport\s+default\s+(?:async\s+)?(?:function\s*\*?\s*|class\s+)?` + regexp.QuoteMeta(name) + `\b`); m.MatchString(code) {
					passed["default"] = reason
				}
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

var (
	jsMember = regexp.MustCompile(`^\s*\)?\s*\??\.\s*([\w$]+)`)
	jsKey    = regexp.MustCompile(`(?m)((?:^|[{,])\s*)[\w$]+(\s*:)`)
)

// standIn is a value that can be stored and passed on. Using it while the file
// loads gives another one, so the other tests still run. Using it in a test
// throws. Printing it in an assertion shows its name.
func standIn(name, file string) string {
	js := `(function ciKitStandIn(n) { ` +
		// Runners other than Vitest and Jest don't tell, so there it always throws.
		`const w = globalThis.__vitest_worker__, e = globalThis.expect, x = () => { throw new Error('ciKitNew ' + n) }, ` +
		`live = () => w ? !!w.current && w.current.type !== 'suite' : !e || !e.getState || !!e.getState().currentTestName, ` +
		`u = () => live() ? x() : ciKitStandIn(n); ` +
		`return new Proxy(function ciKitNew() {}, { get: (t, k) => k === 'prototype' ? t.prototype : k === 'name' ? 'ciKitNew ' + n : ` +
		`k === Symbol.toPrimitive ? (live() ? x() : () => 'ciKitNew ' + n + ' ') : ` +
		`typeof k === 'symbol' ? ([Symbol.iterator, Symbol.asyncIterator, Symbol.hasInstance].includes(k) ? x() : undefined) : ` +
		`/^(\$\$typeof|asymmetricMatch|toJSON|nodeType|constructor|then|@@.*)$/.test(k) ? undefined : u(), ` +
		`apply: u, construct: u, set: () => !!u(), ownKeys: t => live() ? x() : Reflect.ownKeys(t), has: () => live() ? x() : false }) })('` + name + `')`
	if strings.HasSuffix(file, "ts") || strings.HasSuffix(file, "tsx") {
		js = "(" + js + " as any)"
	}
	return js
}

// widened adds stand-ins to a module object. Everything it has stays as it is.
func widened(module, file string, names map[string]bool) string {
	fields := []string{}
	for _, name := range sortedKeys(names) {
		fields = append(fields, name+": "+standIn(name, file))
	}
	js := "((m, n) => new Proxy(m, { get: (t, k) => !(k in t) && Object.hasOwn(n, k) ? n[k] : t[k] }))(" + module + ", { " + strings.Join(fields, ", ") + " })"
	if strings.HasSuffix(file, "ts") || strings.HasSuffix(file, "tsx") {
		js = "(" + strings.Replace(js, "(m, n)", "(m: any, n: any)", 1) + " as any)"
	}
	return js
}

var jsNew = regexp.MustCompile(`ciKitNew(?: ([\w$]+))?`)

// withoutNew swaps imports that the old code cannot satisfy for stand-ins, so
// the other tests in the file still run. Line numbers stay the same.
func withoutNew(file, src string, find lookup) string {
	list, code := bindings(src)
	type edit struct {
		from, to int
		text     string
	}
	edits := []edit{}
	replace := func(from, to int, text string) {
		edits = append(edits, edit{from, to, text + strings.Repeat("\n", max(0, strings.Count(src[from:to], "\n")-strings.Count(text, "\n")))})
	}
	for _, m := range jsForward.FindAllStringSubmatchIndex(code, -1) {
		at := skipSpace(code, m[1])
		if at >= len(src) || strings.IndexByte("'\"", src[at]) < 0 {
			continue
		}
		module, end := literal(src, at)
		o, keep, gone := find(file, module), []string{}, []string{}
		for _, item := range pairs(code[m[2]:m[3]]) {
			if o.has(item[1]) && item[0] != "default" {
				gone = append(gone, "export const "+item[0]+" = "+standIn(item[1], file))
			} else {
				keep = append(keep, item[1]+" as "+item[0])
			}
		}
		if len(gone) == 0 || o.all && len(keep) > 0 {
			continue
		}
		text := strings.Join(gone, "; ")
		if len(keep) > 0 {
			text = "export { " + strings.Join(keep, ", ") + " } from " + src[at:end] + "; " + text
		}
		replace(m[0], end, text)
	}
	// Mocking a module that does not exist yet fails the whole file.
	for _, m := range jsMock.FindAllStringIndex(code, -1) {
		at, end := skipSpace(code, m[1]), closing(code, m[1]-1)
		if end < 0 || at >= len(src) || strings.IndexByte("'\"`", src[at]) < 0 {
			continue
		}
		if module, _ := literal(src, at); find(file, module).all {
			replace(m[0], end+1, "void 0")
		}
	}
	for _, b := range list {
		o := find(file, b.module)
		keep, gone, fields := []string{}, []string{}, []string{}
		for _, item := range b.items {
			if o.has(item[1]) {
				gone = append(gone, "const "+item[0]+" = "+standIn(item[1], file))
				fields = append(fields, item[1]+": "+standIn(item[1], file))
			} else if o.types[item[1]] {
				continue
			} else if item[0] != item[1] {
				keep = append(keep, item[1]+" as "+item[0])
			} else {
				keep = append(keep, item[0])
			}
		}
		if b.call >= 0 {
			switch {
			case o.all && len(b.items) == 0:
				replace(b.call, b.to, standIn(path.Base(b.module), file))
			case o.all:
				replace(b.call, b.to, "({ "+strings.Join(fields, ", ")+" })")
			case len(fields) > 0:
				replace(b.call, b.to, "({ "+strings.Join(fields, ", ")+", ...("+src[b.call:b.to]+") })")
			case len(b.items) == 0 && len(o.names) > 0:
				// A bare import() gives a promise.
				if call := src[b.call:b.to]; strings.HasPrefix(call, "await") || strings.HasPrefix(call, "require") {
					replace(b.call, b.to, widened(call, file, o.names))
				}
			}
			continue
		}
		statement := src[b.from:b.to]
		if all := jsSpace.FindStringSubmatchIndex(statement); all != nil && !o.all && len(o.names) > 0 && !strings.HasPrefix(statement, "import type") {
			name := statement[all[2]:all[3]]
			replace(b.from, b.to, statement[:all[2]]+"ciKitReal_"+statement[all[2]:]+"; const "+name+" = "+widened("ciKitReal_"+name, file, o.names))
			continue
		}
		if len(gone) == 0 && !o.all {
			continue
		}
		if o.all {
			for _, name := range b.whole {
				gone = append(gone, "const "+name+" = "+standIn(name, file))
			}
			statement = ""
		} else if open, shut := strings.IndexByte(statement, '{'), strings.IndexByte(statement, '}'); open >= 0 && shut > open {
			for _, item := range strings.Split(statement[open+1:shut], ",") {
				if item = strings.TrimSpace(item); strings.HasPrefix(item, "type ") {
					keep = append(keep, item)
				}
			}
			statement = strings.Join(strings.Fields(statement[:open]+"{ "+strings.Join(keep, ", ")+" }"+statement[shut+1:]), " ") + "; "
		}
		replace(b.from, b.to, statement+strings.Join(gone, "; "))
	}
	slices.SortFunc(edits, func(a, b edit) int { return b.from - a.from })
	for _, e := range edits {
		src = src[:e.from] + e.text + src[e.to:]
	}
	return src
}

// modules resolves imports against the files of the new revision.
type modules struct {
	files    []string
	packages map[string]string // workspace package names and their folders
	mains    map[string]string // folders and the main file of their package
	needs    map[string]bool   // dependencies of every package
	old      func(string) (string, bool)
	now      func(string) (string, bool)
	change   map[string]bool // paths outside tests that the change touched
	added    map[string]bool
	moved    map[string]string // new files and the old one that imports found there
	parts    map[string][]string
	helper   map[string]bool // paths copied onto the old code
	seen     map[string]offer
}

var (
	jsStar   = regexp.MustCompile(`\bexport\s*\*\s*from\s*['"]([^'"]+)['"]`)
	jsCommon = regexp.MustCompile(`\bmodule\.exports\s*=\s*`)
	jsSpread = regexp.MustCompile(`^(?:require\s*\(\s*['"]([^'"]+)['"]\s*\)|([\w$]+))\s*(?:$|[;,\n}])`)
	jsType   = regexp.MustCompile(`\bexport\s+(?:declare\s+)?(?:interface|type)\s+([\w$]+)`)
	jsAlias  = regexp.MustCompile(`^(?:[@~#$]\w*/|[@~#])`)
	jsSuffix = regexp.MustCompile(`\.[cm]?[jt]sx?$`)
)

func (m *modules) resolve(file, module string) []string {
	endings := []string{"", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", "/index.ts", "/index.tsx", "/index.js", "/index.jsx", "/index.mjs"}
	matches := func(stem string, anywhere bool) (paths []string) {
		short := jsSuffix.ReplaceAllString(stem, "")
		for _, name := range m.files {
			for i, ending := range endings {
				for _, s := range []string{stem, short} {
					// TypeScript imports name the output, ./price.js for price.ts.
					if s == short && s != stem && i == 0 {
						continue
					}
					if full := strings.TrimPrefix(s+ending, "./"); (name == full || anywhere && strings.HasSuffix(name, "/"+full)) && !slices.Contains(paths, name) {
						paths = append(paths, name)
					}
				}
			}
		}
		return paths
	}
	if strings.HasPrefix(module, ".") {
		at := path.Join(path.Dir(file), module)
		if main := m.mains[at]; main != "" {
			return matches(path.Join(at, main), false)
		}
		return matches(at, false)
	}
	for name, dir := range m.packages {
		if rest, ok := strings.CutPrefix(module, name); ok && (rest == "" || rest[0] == '/') {
			paths := []string{}
			for changed := range m.change {
				if _, ok := inside(dir, changed); (ok || dir == ".") && jsFile.MatchString(changed) {
					paths = append(paths, changed)
				}
			}
			return paths
		}
	}
	stem := jsAlias.ReplaceAllString(module, "")
	if first, _, deep := strings.Cut(module, "/"); stem == module && (!deep || m.needs[first]) {
		return nil // an installed package
	}
	// An alias such as @/utils points at a source root. The one closest to the
	// importing file and to the top is the best guess.
	paths := matches(stem, true)
	best, rank := []string{}, -1<<30
	for _, name := range paths {
		common := 0
		a, b := strings.Split(file, "/"), strings.Split(name, "/")
		for common < min(len(a), len(b))-1 && a[common] == b[common] {
			common++
		}
		root := strings.Count(strings.TrimSuffix(name, path.Ext(name)), "/") - strings.Count(stem, "/")
		score := common*3 - root*2
		switch dir := strings.TrimSuffix(jsSuffix.ReplaceAllString(name, ""), stem); path.Base(dir) {
		case "src", "app", "lib", ".":
			score += 20
		}
		if score > rank {
			best, rank = []string{name}, score
		} else if score == rank {
			best = append(best, name)
		}
	}
	return best
}

func (m *modules) offer(file, module string) offer {
	paths := m.resolve(file, module)
	sum := offer{names: map[string]bool{}, types: map[string]bool{}, all: len(paths) > 0}
	if len(paths) > 0 {
		sum.parts = m.fields()
	}
	for _, name := range paths {
		o := m.of(name)
		sum.all = sum.all && o.all
		for k := range o.names {
			sum.names[k] = true
		}
		for k := range o.types {
			sum.types[k] = true
		}
	}
	return sum
}

// was reads the old version of a file, wherever the change moved it from.
func (m *modules) was(name string) string {
	if m.moved[name] != "" {
		name = m.moved[name]
	}
	src, _ := m.old(name)
	return src
}

// fields finds new members of enums, objects and classes in the changed code.
func (m *modules) fields() map[string][]string {
	if m.parts != nil {
		return m.parts
	}
	m.parts = map[string][]string{}
	for _, name := range sortedKeys(m.change) {
		if !jsFile.MatchString(name) || m.helper[name] {
			continue
		}
		now, _ := m.now(name)
		before := members(name, m.was(name))
		for owner, list := range members(name, now) {
			for _, member := range sortedKeys(list) {
				if before[owner] != nil && !before[owner][member] {
					m.parts[owner] = append(m.parts[owner], member)
				}
			}
		}
	}
	return m.parts
}

// stem is what an import of a file can leave out.
func stem(name string) string {
	return strings.TrimSuffix(jsSuffix.ReplaceAllString(name, ""), "/index")
}

// of compares both versions of one file.
func (m *modules) of(name string) offer {
	if o, ok := m.seen[name]; ok {
		return o
	}
	m.seen[name] = offer{} // files can import each other
	o := offer{names: map[string]bool{}, types: map[string]bool{}}
	src, _ := m.now(name)
	values := exported(name, src)
	for _, t := range jsType.FindAllStringSubmatch(blank(src), -1) {
		if !values[t[1]] {
			o.types[t[1]] = true
		}
	}
	switch {
	case m.helper[name]:
		_, passed, all := novelty(name, src, nil, m.offer)
		for local := range passed {
			o.names[local] = true
		}
		o.all = all != ""
	case m.added[name] && m.moved[name] == "":
		o.all = true
		for local := range values {
			o.names[local] = true
		}
	default:
		if m.change[name] {
			before := exported(name, m.was(name))
			for local := range values {
				if !before[local] {
					o.names[local] = true
				}
			}
		}
		for _, module := range forwarded(src) {
			for local := range m.offer(name, module).names {
				if local != "default" {
					o.names[local] = true
				}
			}
		}
	}
	m.seen[name] = o
	return o
}

// forwarded lists the modules whose names a file passes on as a whole.
func forwarded(src string) []string {
	list := []string{}
	for _, star := range jsStar.FindAllStringSubmatch(src, -1) {
		list = append(list, star[1])
	}
	bound, code := bindings(src)
	add := func(at int) {
		m := jsSpread.FindStringSubmatch(src[at:])
		if m == nil {
			return
		}
		if m[1] != "" {
			list = append(list, m[1])
		}
		for _, b := range bound {
			if m[2] != "" && slices.Contains(b.whole, m[2]) {
				list = append(list, b.module)
			}
		}
	}
	for _, m := range jsCommon.FindAllStringIndex(code, -1) {
		if m[1] >= len(code) || code[m[1]] != '{' {
			add(m[1])
			continue
		}
		end := closing(code, m[1])
		for i := m[1]; i < end; i++ {
			if strings.HasPrefix(code[i:], "...") {
				add(i + 3)
			}
		}
	}
	return list
}
