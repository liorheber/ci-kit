package jevlint

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/gitx"
)

func TestTargetEveryLocalRule(t *testing.T) {
	cfg, err := config.Parse([]byte(`
ignore: [node_modules, "build/cache", "**/*.gen.policy"]
forbidden:
  - {id: block, paths: ["src/**"], file_types: [.policy], exclude: &skip ["**/sample.*"], pattern: restricted, message: Stop}
tokens:
  - {id: token, file_types: [policy], exclude: *skip, pattern: restricted}
  - {id: build, paths: ["**/Dockerfile", "**/.env"], pattern: restricted}
layers:
  - name: custom
    file_types: [policy]
    exclude: *skip
    import_pattern: '^include (.+)$'
    cannot_import: [restricted]
  - {name: module, paths: ["**/Dockerfile"], cannot_import: [restricted]}
limits:
  - {id: size, file_types: [policy], max_bytes: 3, exclude: *skip}
pairs:
  - {id: docs, file_types: [policy], exclude: *skip, require_changed: ["**/*.md"]}
`))
	if err != nil {
		t.Fatal(err)
	}
	var trace []RuleTrace
	in := Input{Rules: cfg, Trace: &trace,
		ReadFile: func(path string) (string, error) {
			if path != "Dockerfile" {
				t.Fatalf("unexpected read of %s", path)
			}
			return "import 'restricted'\n", nil
		},
		FileSize: func(path string) (int, int, error) {
			if path != "src/a.policy" {
				t.Fatalf("unexpected size check of %s", path)
			}
			return 1, 10, nil
		},
	}
	for _, path := range []string{"src/a.policy", "src/sample.policy", "node_modules/b.policy", "src/node_modules/c.policy", "src/d.gen.policy", "build/cache/e.policy", "node_modules/a.md", "docs/sample.md", "Dockerfile", "sub/.env", "src/unrelated.txt"} {
		in.ChangedFiles = append(in.ChangedFiles, gitx.ChangedFile{Path: path, Status: gitx.StatusAdded})
		in.Diffs = append(in.Diffs, diffparse.FileDiff{Path: path, Hunks: []diffparse.Hunk{{Lines: []diffparse.Line{{Kind: diffparse.KindAdd, Text: "include restricted", NewLine: 1}}}}})
	}
	findings, err := Lint(in)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range findings {
		ids = append(ids, f.RuleID)
	}
	if !slices.Equal(ids, []string{"block", "token", "layer:custom", "size:bytes", "build", "layer:module", "build", "docs"}) {
		t.Fatal(findings)
	}
	for _, tr := range trace {
		if tr.Status != "matched" || tr.Files != 1 && !(tr.RuleID == "build" && tr.Files == 2) {
			t.Errorf("bad coverage: %+v", tr)
		}
	}
	in.ChangedFiles = append(in.ChangedFiles, gitx.ChangedFile{Path: "docs/guide.md", Status: gitx.StatusDeleted})
	trace = nil
	if _, err := Lint(in); err != nil || trace[len(trace)-1].Witness != "docs/guide.md" {
		t.Fatal(err, trace)
	}
}

func TestGlobalTypesAndIgnores(t *testing.T) {
	cfg := config.File{FileTypes: []string{".d.ts", "py"}, Ignore: []string{"node_modules/", "dist/**", "**/*.gen.py", "src/autogen"}}
	var files []gitx.ChangedFile
	for _, path := range []string{"a.d.ts", "a.ts", "node_modules/root.py", "src/node_modules/nested.py", "node_modules_extra/a.py", "dist/b.py", "src/dist/c.py", "src/autogen/a.py", "bad.gen.py"} {
		files = append(files, gitx.ChangedFile{Path: path})
	}
	files = append(files, gitx.ChangedFile{Path: "new.py", OldPath: "node_modules/old.py", Status: gitx.StatusRenamed})
	var paths []string
	for _, f := range selectFiles(cfg, files) {
		paths = append(paths, f.Path)
	}
	if !slices.Equal(paths, []string{"a.d.ts", "node_modules_extra/a.py", "src/dist/c.py"}) {
		t.Fatal(paths)
	}
}

func TestDecisionEvidenceIsolatedByFileSelection(t *testing.T) {
	dir := traceFixture(t)
	write(t, dir, "packages/node_modules/hidden.py", "never-send\n")
	write(t, dir, "tools/x.py", "check()\n")
	write(t, dir, "other.md", strings.Repeat("x", maxStateChars+1))
	git(t, dir, "add", "-f", ".")
	git(t, dir, "commit", "-m", "more files")
	write(t, dir, ".ci-kit.yml", `
ignore: [node_modules]
decision_rules:
  - {id: py, file_types: [py], instructions: Check, require_full_diff: true}
  - {id: tools, paths: ["tools/**"], instructions: Check}
  - {id: tests, paths: ["**/*.ts"], exclude: ["src/**"], instructions: Check}
  - {id: big, when_changed: ["**/*.py"], instructions: Check, require_full_diff: true}
  - {id: ignored, when_changed: ["**/hidden.py"], instructions: Check}
`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		want := "tools/x.py"
		if _, ok := req.Questions["tests"]; ok {
			want = "tests/a.ts"
			if len(req.Questions) != 1 {
				t.Error(req.Questions)
			}
		} else if len(req.Questions) != 2 || req.Questions["py"].Instructions == "" || req.Questions["tools"].Instructions == "" {
			t.Error(req.Questions)
		}
		if len(req.State.Files) != 1 || req.State.Files[0].Path != want || len(req.State.Hunks) != 1 || req.State.Hunks[0].Path != want || req.State.Truncated {
			t.Errorf("unexpected model evidence for %s", want)
		}
		answers := map[string]Answer{}
		n := 0.1
		for key := range req.Questions {
			answers[key] = Answer{Noul: &n}
		}
		_ = json.NewEncoder(w).Encode(Response{Answers: answers})
	}))
	defer server.Close()
	opt := Options{Command: "lint", Cwd: dir, Base: "HEAD~2", Explain: true, Provider: "typesafe", APIKey: "fake", BaseURL: server.URL, Client: server.Client()}
	opt.Offline = true
	preview, err := Run(opt)
	if err != nil || preview.JevRequests != 0 || preview.Trace[0].SelectedFiles != 1 || preview.Trace[3].SelectedFiles != 4 || preview.Trace[4].SelectedFiles != 0 {
		t.Fatal(preview, err)
	}
	opt.Offline = false
	report, err := Run(opt)
	if err != nil || report.ChangedFiles != 5 || report.IgnoredFiles != 1 || report.DecisionRules != 3 || report.JevRequests != 2 || !report.Truncated || !report.OK {
		t.Fatal(report, err)
	}
	if report.Trace[0].Status != "pass" || report.Trace[3].Reason != "partial_diff" || report.Trace[4].Reason != "out_of_scope" {
		t.Fatal(report.Trace)
	}
	write(t, dir, ".ci-kit.yml", "ignore: ['**']\ndecision_rules: [{id: all, instructions: Check}]\n")
	report, err = Run(opt)
	if err != nil || report.JevRequests != 0 || report.SkipReason != "out_of_scope" || report.IgnoredFiles != 5 || !strings.Contains(Markdown(report), "5 ignored") {
		t.Fatal(report, err)
	}
}
