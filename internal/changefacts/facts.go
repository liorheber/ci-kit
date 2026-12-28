// Package changefacts extracts reviewable declarations from committed changes.
// A fact describes a declaration in a file, never the author's intent.
package changefacts

import (
	"path"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/review"
)

type Fact struct {
	Related []string `json:"related,omitempty"`
	Kind    string   `json:"kind"`
	Change  string   `json:"change"`
	Name    string   `json:"name"`
	Before  string   `json:"before,omitempty"`
	After   string   `json:"after,omitempty"`
	Path    string   `json:"path"`
	SHA     string   `json:"sha"`
	URL     string   `json:"url,omitempty"`
	Line    int      `json:"line"`
	Purpose string   `json:"purpose,omitempty"`
	Check   string   `json:"check"`
}

func (f Fact) Summary() string {
	s := f.Name
	if len(f.Related) > 0 {
		label := "Exports"
		if f.Kind == "json" {
			label = "JSON fields"
		}
		return label + " " + s + ", " + strings.Join(f.Related, ", ")
	}
	switch f.Kind {
	case "input":
		action := path.Base(path.Dir(f.Path))
		if action == "." {
			action = "Action"
		}
		s = action + " input " + s
	case "option":
		s = "CLI option " + s
	case "export":
		s = "Export " + s
	case "json":
		s = "JSON field " + s
	case "permission":
		s += " permission"
	}
	switch {
	case f.Before != "" && f.After != "":
		s += " · " + f.Before + " → " + f.After
	case f.Kind == "permission":
		s = f.Name + ": " + f.After
	case f.Kind == "json":
		if typ := f.Before + f.After; typ != "" {
			s += " · " + typ
		}
	case f.Kind == "dependency":
		s += " " + f.Before + f.After
	case f.Kind == "export" || f.Kind == "setting":
		if f.After != "" {
			s += " = " + f.After
		}
	case f.After != "":
		s += " · default " + f.After
	}
	return strings.TrimSpace(s)
}

type declaration struct {
	kind, scope, name, value string
	line                     int
}

var (
	goExportIdent = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]*$`)
	goTypeIdent   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)?$`)
	jsonNameRe    = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]{0,79}$`)
	helpText      = regexp.MustCompile(`,\s*"([a-zA-Z][a-zA-Z0-9 .,:_()-]{3,105})"\s*\)\s*$`)
	goFlag        = regexp.MustCompile(`^(?:[\w.]+\s*:?=\s*)?[\w.]+\.(?:Bool|String|Int|Uint|Float64|Duration)(?:Var\([^,]+,|\()\s*"([a-zA-Z0-9_-]{2,64})"\s*,\s*([^,]+),`)
	export        = regexp.MustCompile(`^export\s+(?:default\s+)?(?:async\s+)?(?:function|const|class|let|type|interface|enum)\s+([a-zA-Z_][\w]{0,80})\b`)
	goExport      = regexp.MustCompile(`^(?:func|type|const|var)\s+([A-Z][\w]{0,80})\b`)
	scalar        = regexp.MustCompile(`^(?:true|false|[0-9]{1,9})$`)
	setting       = regexp.MustCompile(`^(?:(?:export|const|var|let|static|final)\s+)*([a-zA-Z_][\w]{0,64})\s*(?:=|:=|:)\s*(true|false|[0-9]{1,9})[,;]?$`)
	settingName   = regexp.MustCompile(`(?i)default|timeout|limit|retries|ttl|sessiondays|maxage`)
	permission    = regexp.MustCompile(`^(contents|pull-requests|issues|actions|packages|deployments|id-token|checks|statuses|security-events):\s+(read|write|none)\s*(?:#.*)?$`)
)

func validGoType(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '*' {
		return validGoType(s[1:])
	}
	if strings.HasPrefix(s, "[]") {
		return validGoType(s[2:])
	}
	if s[0] == '[' {
		end := strings.IndexByte(s, ']')
		if end <= 1 {
			return false
		}
		for i := 1; i < end; i++ {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
		}
		return validGoType(s[end+1:])
	}
	if strings.HasPrefix(s, "map[") {
		depth := 1
		end := -1
		for i := 4; i < len(s); i++ {
			switch s[i] {
			case '[':
				depth++
			case ']':
				depth--
				if depth == 0 {
					end = i
				}
			}
			if end >= 0 {
				break
			}
		}
		if end <= 4 {
			return false
		}
		return validGoType(s[4:end]) && validGoType(s[end+1:])
	}
	return s == "interface{}" || goTypeIdent.MatchString(s)
}

func parseGoJSONField(line string) (string, string, bool) {
	first := strings.IndexByte(line, '`')
	if first < 0 {
		return "", "", false
	}
	rest := line[first+1:]
	end := strings.IndexByte(rest, '`')
	if end < 0 {
		return "", "", false
	}
	tail := strings.TrimSpace(rest[end+1:])
	if tail != "" && !strings.HasPrefix(tail, "//") {
		return "", "", false
	}
	head := strings.TrimSpace(line[:first])
	sep := strings.IndexAny(head, " \t")
	if sep <= 0 {
		return "", "", false
	}
	fieldName := head[:sep]
	fieldType := strings.TrimSpace(head[sep+1:])
	if !goExportIdent.MatchString(fieldName) || !validGoType(fieldType) {
		return "", "", false
	}
	tag, ok := reflect.StructTag(rest[:end]).Lookup("json")
	if !ok || tag == "-" {
		return "", "", false
	}
	jsonName, _, _ := strings.Cut(tag, ",")
	if !jsonNameRe.MatchString(jsonName) {
		return "", "", false
	}
	return jsonName, fieldType, true
}

// Keep literal strings and arbitrary config values out of the report.
func match(p, text string) (string, string, string) {
	line := strings.TrimSpace(text)
	switch path.Ext(p) {
	case ".go":
		if name, typ, ok := parseGoJSONField(line); ok {
			// A tag is declaration evidence only. Custom marshalers may
			// change the wire format, so ask for a real payload check.
			return "json", name, typ
		}
		if m := goFlag.FindStringSubmatch(line); m != nil {
			value := strings.TrimSpace(m[2])
			if !scalar.MatchString(value) {
				value = ""
			}
			return "option", "--" + m[1], value
		}
		if m := goExport.FindStringSubmatch(text); m != nil {
			return "export", m[1], ""
		}
	case ".ts", ".tsx", ".js", ".jsx", ".mjs":
		if m := export.FindStringSubmatch(text); m != nil {
			return "export", m[1], ""
		}
	case ".yaml", ".yml":
		if strings.HasPrefix(p, ".github/workflows/") {
			if m := permission.FindStringSubmatch(line); m != nil {
				return "permission", m[1], m[2]
			}
		}
		return "", "", ""
	default:
		return "", "", ""
	}
	return "", "", ""
}

func Diff(p, base, head string, hunks []diffparse.Hunk) []Fact {
	var old, next []declaration
	help := map[int]string{}
	for _, h := range hunks {
		for _, l := range h.Lines {
			if l.Kind == diffparse.KindContext || len(l.Text) > 1024 {
				continue
			}
			kind, name, value := match(p, l.Text)
			if kind == "option" && l.Kind == diffparse.KindAdd {
				if m := helpText.FindStringSubmatch(l.Text); m != nil && review.Sanitize(m[1]) == m[1] {
					help[l.NewLine] = m[1]
				}
			}
			if kind == "" && path.Ext(p) != ".go" {
				continue
			}
			if m := setting.FindStringSubmatch(strings.TrimSpace(l.Text)); m != nil {
				if settingName.MatchString(m[1]) && (kind == "export" || path.Ext(p) == ".go" && strings.HasPrefix(l.Text, "const ")) {
					kind, name, value = "setting", m[1], m[2]
				} else if kind == "export" {
					value = m[2]
				}
			}
			if name == "" || review.Sensitive(name+"=") {
				continue
			}
			if l.Kind == diffparse.KindDel {
				old = append(old, declaration{kind: kind, name: name, value: value, line: l.OldLine})
			} else {
				next = append(next, declaration{kind: kind, name: name, value: value, line: l.NewLine})
			}
		}
	}
	facts := compare(p, base, head, old, next)
	for i, f := range facts {
		if f.Kind == "option" && f.Change != "removed" {
			facts[i].Purpose = help[f.Line]
		}
	}
	return facts
}

func compare(p, base, head string, old, next []declaration) []Fact {
	type pair struct{ old, next []declaration }
	all := map[string]*pair{}
	var keys []string
	add := func(d declaration, removed bool) {
		key := d.kind + "\x00" + d.scope + "\x00" + d.name
		if all[key] == nil {
			keys = append(keys, key)
			all[key] = &pair{}
		}
		if removed {
			all[key].old = append(all[key].old, d)
		} else {
			all[key].next = append(all[key].next, d)
		}
	}
	for _, d := range old {
		add(d, true)
	}
	for _, d := range next {
		add(d, false)
	}
	var result []Fact
	for _, key := range keys {
		a, b := all[key].old, all[key].next
		if len(a) > 1 || len(b) > 1 {
			continue
		}
		f := Fact{Path: p, SHA: head, Change: "added"}
		var d declaration
		if len(a) > 0 {
			f.Before = a[0].value
		}
		if len(b) == 0 {
			f.Change, f.SHA, d = "removed", base, a[0]
		} else {
			d = b[0]
			f.After = d.value
			if len(a) > 0 {
				if d.kind != "export" && (f.Before == f.After || f.Before == "" || f.After == "") {
					continue
				}
				if d.kind == "export" && (f.Before == "" || f.After == "" || f.Before == f.After) {
					f.Before, f.After = "", ""
				}
				f.Change = "changed"
			}
		}
		f.Line, f.Kind, f.Name = d.line, d.kind, d.name
		if review.Sanitize(d.name) != d.name || review.Sanitize(p) != p || d.line == 0 {
			continue
		}
		switch d.kind {
		case "json":
			f.Check = "Decode a new payload with the previous client and check unknown-field handling."
			if strings.HasPrefix(f.After, "[]") {
				f.Check = "Test readers with " + f.Name + " absent, empty and populated."
			}
			if f.Change != "added" {
				f.Check = "Replay saved payloads and check readers that depend on " + f.Name + "."
			}
		case "permission":
			if f.After != "write" {
				continue
			}
			f.Check = "Confirm fork runs cannot reach the write job or its token."
		case "dependency":
			f.Check = "Install from a clean checkout and test consumers of " + d.name + "."
		case "export":
			f.Check = "Build a consumer that imports " + d.name + " from this module."
			if f.Change == "removed" {
				f.Check = "Find remaining imports of " + d.name + " and verify the replacement."
			}
		case "setting", "option", "input":
			f.Check = "Compare behavior with " + d.name + " omitted and explicitly set."
			if f.Change == "removed" {
				f.Check = "Check existing callers for " + d.name + " and document the replacement."
			}
			if f.Change == "changed" {
				f.Check = "Verify callers that omit " + d.name + " can use the new default."
			}
		}
		result = append(result, f)
	}
	return result
}

// Rank removals and changed defaults ahead of additions. Retain distinct
// flags even when the same input is exposed by several actions.
func Rank(facts []Fact) {
	priority := func(f Fact) int {
		if f.Kind == "permission" {
			return 0
		}
		if f.Change == "removed" || f.Change == "changed" {
			return 1
		}
		if f.Kind == "json" && f.Change == "added" {
			if strings.HasPrefix(f.After, "[]") {
				return 6
			}
			return 7
		}
		if f.Kind == "export" {
			return 8
		}
		if f.Kind == "dependency" {
			return 2
		}
		if f.Kind == "option" && f.After == "false" {
			return 3
		}
		if f.Kind == "option" {
			return 4
		}
		return 5
	}
	sort.SliceStable(facts, func(i, j int) bool { return priority(facts[i]) < priority(facts[j]) })
}

// An option can move from several command files into one shared flag set.
// With both additions and removals we cannot infer a change in availability.
func Reconcile(facts []Fact) []Fact {
	seen := map[string]string{}
	for _, f := range facts {
		if (f.Kind == "option" || f.Kind == "export") && f.Change != "changed" {
			key := f.Kind + f.Name
			if seen[key] != "" && seen[key] != f.Change {
				seen[key] = "ambiguous"
			} else {
				seen[key] = f.Change
			}
		}
	}
	out := facts[:0]
	for _, f := range facts {
		if seen[f.Kind+f.Name] != "ambiguous" {
			out = append(out, f)
		}
	}
	Rank(out)
	return out
}

// A repeated declaration in several manifests should not crowd out the
// controls a user actually needs to adopt a feature.
func Select(facts []Fact, limit int) []Fact {
	var selected []Fact
	seen := map[string]int{}
	for _, f := range facts {
		key := f.Change + strings.TrimPrefix(f.Name, "--")
		if f.Kind == "dependency" {
			key = f.Kind + "\x00" + f.Change + "\x00" + f.Name
		}
		group := (f.Kind == "export" || f.Kind == "json") && f.Change == "added"
		if group {
			key = f.Kind + f.Change + f.Path
		}
		if i, ok := seen[key]; ok {
			if group && len(selected[i].Related) < 3 {
				selected[i].Related = append(selected[i].Related, f.Name)
			}
			continue
		}
		if len(selected) < limit {
			seen[key] = len(selected)
			selected = append(selected, f)
		}
	}
	return selected
}
