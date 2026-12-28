package changefacts

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/review"
)

func TestMovedFlagsAndPrivateValues(t *testing.T) {
	facts := Reconcile([]Fact{{Kind: "option", Name: "--summary", Change: "removed"}, {Kind: "option", Name: "--summary", Change: "added"}, {Kind: "option", Name: "--out", Change: "added"}})
	if len(facts) != 1 || facts[0].Name != "--out" {
		t.Fatal(facts)
	}
	h := []diffparse.Hunk{{Lines: []diffparse.Line{
		{Kind: diffparse.KindAdd, NewLine: 1, Text: `f.String("out", "private", "password=hide")`},
		{Kind: diffparse.KindAdd, NewLine: 2, Text: `f.Bool("enable", false, "enable draft previews")`},
	}}}
	got := Diff("cmd/a.go", "base", "head", h)
	if len(got) != 2 || got[1].After != "false" || got[1].Purpose != "enable draft previews" {
		t.Fatal(got)
	}
	raw, _ := json.Marshal(got)
	for _, bad := range []string{"private", "hide"} {
		if strings.Contains(string(raw), bad) {
			t.Fatal(string(raw))
		}
	}
	d, ok := parseManifest("package.json", `{"scripts":{"token":"private"},"dependencies":{"util":"https://private@example/repo"}}`)
	if !ok || len(d) != 1 || d[0].value != "" {
		t.Fatal(d)
	}
}

func TestActionInputDefaultChangeAndRemoval(t *testing.T) {
	old, _ := parseManifest("action.yml", "inputs:\n  publish:\n    default: 'true'\n  mode:\n    default: private\n")
	next, _ := parseManifest("action.yml", "inputs:\n  publish:\n    default: 'false'\n")
	got := compare("actions/report/action.yml", "base", "head", old, next)
	if len(got) != 2 || got[0].Summary() != "report input publish · true → false" || got[1].SHA != "base" || got[1].Before != "" {
		t.Fatal(got)
	}
}

func TestJSONShapeAndGroupedExports(t *testing.T) {
	h := []diffparse.Hunk{{Lines: []diffparse.Line{
		{Kind: diffparse.KindDel, OldLine: 6, Text: " Code string `json:\"code\"`"},
		{Kind: diffparse.KindAdd, NewLine: 6, Text: " Code int `json:\"code\"`"},
		{Kind: diffparse.KindAdd, NewLine: 7, Text: " Details []Entry `json:\"details,omitempty\"`"},
		{Kind: diffparse.KindAdd, NewLine: 8, Text: " private string `json:\"secret\"`"},
		{Kind: diffparse.KindAdd, NewLine: 9, Text: "func First() {}"},
		{Kind: diffparse.KindAdd, NewLine: 10, Text: "func Second() {}"},
	}}}
	got := Reconcile(Diff("api.go", "base", "head", h))
	if len(got) != 4 || got[0].Summary() != "JSON field code · string → int" || got[1].Name != "details" || len(Select(got, 5)) != 3 {
		t.Fatal(got)
	}
}

func TestExportRanking(t *testing.T) {
	facts := []Fact{
		{Kind: "option", Change: "added", Name: "--flag1", After: "false"},
		{Kind: "option", Change: "added", Name: "--flag2", After: "false"},
		{Kind: "option", Change: "added", Name: "--flag3", After: "true"},
		{Kind: "option", Change: "added", Name: "--flag4", After: "10"},
		{Kind: "option", Change: "added", Name: "--flag5", After: ""},
		{Kind: "export", Change: "added", Name: "NewHelper", Path: "pkg/a.go"},
		{Kind: "export", Change: "removed", Name: "OldAPI", Path: "pkg/a.go"},
		{Kind: "export", Change: "changed", Name: "ChangedAPI", Path: "pkg/a.go"},
	}
	Rank(facts)
	if facts[0].Name != "OldAPI" || facts[1].Name != "ChangedAPI" {
		t.Fatalf("expected removed and changed exports first, got %+v", facts[:3])
	}
	if facts[len(facts)-1].Name != "NewHelper" {
		t.Fatalf("expected added export last, got %+v", facts[len(facts)-1])
	}
	top := Select(facts, 5)
	if len(top) != 5 || top[0].Name != "OldAPI" || top[1].Name != "ChangedAPI" {
		t.Fatalf("expected removed and changed exports in top 5, got %+v", top)
	}

	order := []Fact{
		{Kind: "export", Change: "added", Name: "AddedExport"},
		{Kind: "json", Change: "added", Name: "scalar", After: "string"},
		{Kind: "json", Change: "added", Name: "items", After: "[]string"},
		{Kind: "input", Change: "added", Name: "mode"},
		{Kind: "option", Change: "added", Name: "--timeout", After: "30"},
		{Kind: "option", Change: "added", Name: "--dry-run", After: "false"},
		{Kind: "dependency", Change: "added", Name: "pkg", After: "1.0.0"},
		{Kind: "export", Change: "removed", Name: "RemovedExport"},
		{Kind: "permission", Change: "added", Name: "contents", After: "write"},
	}
	Rank(order)
	want := []string{"contents", "RemovedExport", "pkg", "--dry-run", "--timeout", "mode", "items", "scalar", "AddedExport"}
	for i, name := range want {
		if order[i].Name != name {
			t.Fatalf("rank[%d] = %q, want %q (full order: %+v)", i, order[i].Name, name, order)
		}
	}
}

func TestGoJSONFieldParsing(t *testing.T) {
	h := []diffparse.Hunk{{Lines: []diffparse.Line{
		// Multi-tag struct fields
		{Kind: diffparse.KindAdd, NewLine: 10, Text: "\tID string `yaml:\"id\" json:\"id\"`"},
		{Kind: diffparse.KindAdd, NewLine: 11, Text: "\tPaths []string `yaml:\"paths\" json:\"paths,omitempty\"`"},
		// map[K]V fields (added and changed)
		{Kind: diffparse.KindAdd, NewLine: 12, Text: "\tExitCodes map[string]string `json:\"exit_codes\"`"},
		{Kind: diffparse.KindDel, OldLine: 13, Text: "\tTags map[string]int `json:\"tags\"`"},
		{Kind: diffparse.KindAdd, NewLine: 13, Text: "\tTags map[string][]string `json:\"tags,omitempty\"`"},
		// interface{} and any fields
		{Kind: diffparse.KindAdd, NewLine: 14, Text: "\tCriteria interface{} `yaml:\"criteria\" json:\"criteria,omitempty\"`"},
		{Kind: diffparse.KindAdd, NewLine: 15, Text: "\tDefault any `json:\"default\"`"},
		// Arrays, pointers, nested slices, package-qualified types, trailing comments
		{Kind: diffparse.KindAdd, NewLine: 16, Text: "\tRanges [][2]int `json:\"ranges\"` // sorted"},
		{Kind: diffparse.KindAdd, NewLine: 17, Text: "\tStatus *gitx.FileStatus `json:\"status,omitempty\"`"},
		// Ignored cases: unexported, json:"-", unnamed tag, sensitive, non-struct backtick
		{Kind: diffparse.KindAdd, NewLine: 18, Text: "\tprivate string `json:\"private\"`"},
		{Kind: diffparse.KindAdd, NewLine: 19, Text: "\tSkipped bool `json:\"-\"`"},
		{Kind: diffparse.KindAdd, NewLine: 20, Text: "\tUnnamed string `json:\",omitempty\"`"},
		{Kind: diffparse.KindAdd, NewLine: 21, Text: "\tToken string `json:\"token\"`"},
		{Kind: diffparse.KindAdd, NewLine: 22, Text: "\tS := `json:\"not_a_field\"`"},
		{Kind: diffparse.KindAdd, NewLine: 23, Text: "\tBroken string `json:\"unclosed\""},
	}}}
	got := Diff("pkg/config.go", "base", "head", h)
	byName := map[string]Fact{}
	for _, f := range got {
		byName[f.Name] = f
	}
	want := map[string]struct {
		change, before, after, summary string
	}{
		"id":         {"added", "", "string", "JSON field id · string"},
		"paths":      {"added", "", "[]string", "JSON field paths · []string"},
		"exit_codes": {"added", "", "map[string]string", "JSON field exit_codes · map[string]string"},
		"tags":       {"changed", "map[string]int", "map[string][]string", "JSON field tags · map[string]int → map[string][]string"},
		"criteria":   {"added", "", "interface{}", "JSON field criteria · interface{}"},
		"default":    {"added", "", "any", "JSON field default · any"},
		"ranges":     {"added", "", "[][2]int", "JSON field ranges · [][2]int"},
		"status":     {"added", "", "*gitx.FileStatus", "JSON field status · *gitx.FileStatus"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d facts (%+v), want %d", len(got), got, len(want))
	}
	for name, w := range want {
		f, ok := byName[name]
		if !ok {
			t.Fatalf("missing JSON field %q in %+v", name, got)
		}
		if f.Kind != "json" || f.Change != w.change || f.Before != w.before || f.After != w.after {
			t.Fatalf("field %q = %+v, want change=%q before=%q after=%q", name, f, w.change, w.before, w.after)
		}
		if f.Summary() != w.summary {
			t.Fatalf("field %q Summary() = %q, want %q", name, f.Summary(), w.summary)
		}
		if f.Check == "" {
			t.Fatalf("field %q missing Check", name)
		}
	}
	if !strings.Contains(byName["paths"].Check, "absent, empty and populated") {
		t.Fatalf("unexpected slice check: %q", byName["paths"].Check)
	}
	if !strings.Contains(byName["tags"].Check, "Replay saved payloads") {
		t.Fatalf("unexpected changed check: %q", byName["tags"].Check)
	}
}

func TestInternalGoJSONFieldAudit(t *testing.T) {
	fset := token.NewFileSet()
	matched, skippedIgnored := 0, 0
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, p, src, 0)
		if err != nil {
			return err
		}
		lines := strings.Split(string(src), "\n")
		ast.Inspect(file, func(n ast.Node) bool {
			st, ok := n.(*ast.StructType)
			if !ok || st.Fields == nil {
				return true
			}
			for _, field := range st.Fields.List {
				if field.Tag == nil || len(field.Names) != 1 {
					continue
				}
				startLine := fset.Position(field.Pos()).Line
				endLine := fset.Position(field.End()).Line
				if startLine != endLine {
					continue
				}
				rawTag, err := strconv.Unquote(field.Tag.Value)
				if err != nil {
					continue
				}
				tag, ok := reflect.StructTag(rawTag).Lookup("json")
				if !ok {
					continue
				}
				line := lines[startLine-1]
				jsonName, _, _ := strings.Cut(tag, ",")
				if !field.Names[0].IsExported() || tag == "-" || jsonName == "" {
					if _, _, gotOK := parseGoJSONField(strings.TrimSpace(line)); gotOK {
						t.Errorf("%s:%d unexpectedly matched ignored/unexported field: %s", p, startLine, line)
					}
					skippedIgnored++
					continue
				}
				// Inline anonymous struct fields (e.g. []struct{ ... }) are out of scope for simple type expressions.
				if _, isStruct := field.Type.(*ast.StructType); isStruct {
					continue
				}
				if arr, ok := field.Type.(*ast.ArrayType); ok {
					if _, isStruct := arr.Elt.(*ast.StructType); isStruct {
						continue
					}
				}
				gotName, gotType, gotOK := parseGoJSONField(strings.TrimSpace(line))
				if !gotOK || gotName != jsonName || gotType == "" {
					t.Errorf("%s:%d failed to parse exported JSON field %q: %s (got ok=%v name=%q type=%q)", p, startLine, jsonName, line, gotOK, gotName, gotType)
					continue
				}
				if !review.Sensitive(gotName + "=") {
					matched++
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if matched < 650 || skippedIgnored == 0 {
		t.Fatalf("unexpected audit counts: matched=%d skippedIgnored=%d", matched, skippedIgnored)
	}
}

func TestMultiSectionPackageJSON(t *testing.T) {
	oldSrc := `{
  "dependencies": {
    "chalk": "^4.1.0"
  },
  "peerDependencies": {
    "react": "^18.0.0"
  },
  "devDependencies": {
    "react": "^18.0.0"
  }
}`
	newSrc := `{
  "peerDependencies": {
    "react": "^19.0.0"
  },
  "devDependencies": {
    "react": "^19.0.0"
  },
  "optionalDependencies": {
    "fsevents": "^2.3.3"
  }
}`
	oldDecls, ok := parseManifest("package.json", oldSrc)
	if !ok {
		t.Fatal("expected valid old package.json")
	}
	newDecls, ok := parseManifest("package.json", newSrc)
	if !ok {
		t.Fatal("expected valid new package.json")
	}
	facts := compare("package.json", "base", "head", oldDecls, newDecls)
	var reactChanged int
	for _, f := range facts {
		if f.Kind == "dependency" && f.Name == "react" && f.Change == "changed" && f.Before == "^18.0.0" && f.After == "^19.0.0" {
			reactChanged++
		}
	}
	if reactChanged != 2 {
		t.Fatalf("expected 2 section-scoped changed facts for react, got %d in %+v", reactChanged, facts)
	}
	Rank(facts)
	selected := Select(facts, 5)
	reactSelected := 0
	for _, f := range selected {
		if f.Kind == "dependency" && f.Name == "react" {
			reactSelected++
		}
	}
	if reactSelected != 1 {
		t.Fatalf("expected Select to deduplicate cross-section react upgrade to 1 slot, got %d in %+v", reactSelected, selected)
	}
	if len(selected) != 3 {
		t.Fatalf("expected 3 unique dependency facts (react, chalk, fsevents), got %+v", selected)
	}
}

func TestGoModParsing(t *testing.T) {
	oldMod := `module example.com/app

go 1.22

require example.com/single v1.0.0

require (
	gopkg.in/yaml.v3 v3.0.1 // indirect
	github.com/old/pkg v0.1.0
)
`
	newMod := `module example.com/app

go 1.22

require example.com/single v1.1.0

require (
	gopkg.in/yaml.v3 v3.0.1 // indirect
	github.com/new/pkg v0.2.0
)
`
	oldDecls, ok := parseManifest("go.mod", oldMod)
	if !ok || len(oldDecls) != 3 {
		t.Fatalf("unexpected old go.mod decls: ok=%v %+v", ok, oldDecls)
	}
	newDecls, ok := parseManifest("go.mod", newMod)
	if !ok || len(newDecls) != 3 {
		t.Fatalf("unexpected new go.mod decls: ok=%v %+v", ok, newDecls)
	}
	facts := compare("go.mod", "base", "head", oldDecls, newDecls)
	if len(facts) != 3 {
		t.Fatalf("expected 3 go.mod facts, got %+v", facts)
	}
	byName := map[string]Fact{}
	for _, f := range facts {
		byName[f.Name] = f
	}
	if f := byName["example.com/single"]; f.Change != "changed" || f.Before != "v1.0.0" || f.After != "v1.1.0" {
		t.Fatalf("unexpected single require fact: %+v", f)
	}
	if f := byName["github.com/old/pkg"]; f.Change != "removed" || f.SHA != "base" {
		t.Fatalf("unexpected removed require fact: %+v", f)
	}
	if f := byName["github.com/new/pkg"]; f.Change != "added" || f.After != "v0.2.0" {
		t.Fatalf("unexpected added require fact: %+v", f)
	}
}

func TestManifestsRead(t *testing.T) {
	dir := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runGit("init")
	writeFile("package.json", `{"peerDependencies":{"react":"^18.0.0"},"devDependencies":{"react":"^18.0.0"}}`)
	writeFile("go.mod", "module example.com/m\n\nrequire example.com/dep v1.0.0\n")
	writeFile("action.yaml", "inputs:\n  dry-run:\n    default: 'true'\n")
	runGit("add", ".")
	runGit("commit", "-m", "base")
	baseSHA := runGit("rev-parse", "HEAD")

	writeFile("package.json", `{"peerDependencies":{"react":"^19.0.0"},"devDependencies":{"react":"^19.0.0"}}`)
	writeFile("go.mod", "module example.com/m\n\nrequire example.com/dep v1.2.0\n")
	writeFile("action.yml", "inputs:\n  verbose:\n    default: 'false'\n")
	if err := os.Remove(filepath.Join(dir, "action.yaml")); err != nil {
		t.Fatal(err)
	}
	runGit("add", "-A")
	runGit("commit", "-m", "head")
	headSHA := runGit("rev-parse", "HEAD")

	var m Manifests
	// Unsupported file should be ignored without consuming manifest budget.
	if got := m.Read(dir, "README.md", baseSHA, headSHA); got != nil || m.Limited {
		t.Fatalf("expected nil for README.md, got %+v limited=%v", got, m.Limited)
	}
	// Modified package.json with multi-section update.
	pkgFacts := m.Read(dir, "package.json", baseSHA, headSHA)
	if len(pkgFacts) != 2 || pkgFacts[0].Change != "changed" || pkgFacts[0].Name != "react" {
		t.Fatalf("unexpected package.json facts: %+v", pkgFacts)
	}
	// Modified go.mod.
	modFacts := m.Read(dir, "go.mod", baseSHA, headSHA)
	if len(modFacts) != 1 || modFacts[0].Summary() != "example.com/dep · v1.0.0 → v1.2.0" {
		t.Fatalf("unexpected go.mod facts: %+v", modFacts)
	}
	// Added action.yml (base == "").
	addedFacts := m.Read(dir, "action.yml", "", headSHA)
	if len(addedFacts) != 1 || addedFacts[0].Change != "added" || addedFacts[0].Summary() != "Action input verbose · default false" {
		t.Fatalf("unexpected added action.yml facts: %+v", addedFacts)
	}
	// Deleted action.yaml (head == "").
	removedFacts := m.Read(dir, "action.yaml", baseSHA, "")
	if len(removedFacts) != 1 || removedFacts[0].Change != "removed" || removedFacts[0].SHA != baseSHA {
		t.Fatalf("unexpected removed action.yaml facts: %+v", removedFacts)
	}
	if m.Limited {
		t.Fatal("expected Limited=false after valid manifest reads")
	}

	// Missing blob should set Limited=true.
	var missing Manifests
	if got := missing.Read(dir, "package.json", "deadbeef", headSHA); got != nil || !missing.Limited {
		t.Fatalf("expected Limited=true on missing base blob, got %+v limited=%v", got, missing.Limited)
	}

	// Reading beyond 12 manifests should set Limited=true.
	var capped Manifests
	for i := 0; i < 12; i++ {
		capped.Read(dir, "go.mod", baseSHA, headSHA)
	}
	if capped.Limited {
		t.Fatal("expected Limited=false at 12 manifests")
	}
	if got := capped.Read(dir, "go.mod", baseSHA, headSHA); got != nil || !capped.Limited {
		t.Fatalf("expected Limited=true on 13th manifest, got %+v limited=%v", got, capped.Limited)
	}
}

func TestFactSummary(t *testing.T) {
	cases := []struct {
		fact Fact
		want string
	}{
		{Fact{Kind: "export", Name: "Foo", Related: []string{"Bar", "Baz"}}, "Exports Foo, Bar, Baz"},
		{Fact{Kind: "json", Name: "id", Related: []string{"name"}}, "JSON fields id, name"},
		{Fact{Kind: "input", Path: "action.yml", Name: "token-mode", After: "read"}, "Action input token-mode · default read"},
		{Fact{Kind: "option", Name: "--json", After: "false"}, "CLI option --json · default false"},
		{Fact{Kind: "export", Name: "DefaultLimit", After: "10"}, "Export DefaultLimit = 10"},
		{Fact{Kind: "export", Name: "Run"}, "Export Run"},
		{Fact{Kind: "json", Name: "tags", After: "map[string]int"}, "JSON field tags · map[string]int"},
		{Fact{Kind: "permission", Name: "contents", After: "write"}, "contents: write"},
		{Fact{Kind: "dependency", Name: "react", After: "^19.0.0"}, "react ^19.0.0"},
		{Fact{Kind: "setting", Name: "MaxRetries", After: "3"}, "MaxRetries = 3"},
	}
	for _, tc := range cases {
		if got := tc.fact.Summary(); got != tc.want {
			t.Errorf("Summary(%+v) = %q, want %q", tc.fact, got, tc.want)
		}
	}
}

