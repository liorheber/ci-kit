package jevlint

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/gitx"
)

func TestChangedPathsChooseDecisionRules(t *testing.T) {
	cfg, err := config.Parse([]byte(`
presets: [go, typescript, migrations, ci-workflows, security]
decision_rules:
  - id: python
    when_changed: ["**/*.py"]
    instructions: Check Python
`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		files []gitx.ChangedFile
		want  []string
	}{
		{[]gitx.ChangedFile{{Path: "api.go"}}, []string{"go-swallowed-errors", "go-unsafe-concurrency", "sec-authz-bypass"}},
		{[]gitx.ChangedFile{{Path: "scripts/test.mjs"}}, []string{"ts-untyped-escape", "sec-authz-bypass"}},
		{[]gitx.ChangedFile{{Path: "src/lib.go"}, {Path: "site/view.tsx"}}, []string{"go-swallowed-errors", "go-unsafe-concurrency", "ts-untyped-escape", "sec-authz-bypass"}},
		{[]gitx.ChangedFile{{Path: "pkg/a.py", OldPath: "pkg/a.ts", Status: gitx.StatusRenamed}}, []string{"ts-untyped-escape", "sec-authz-bypass", "python"}},
		{[]gitx.ChangedFile{{Path: "db/migrations/drop.sql", Status: gitx.StatusDeleted}, {Path: ".github/workflows/test.yaml"}}, []string{"risky-migration", "ci-untrusted-write", "sec-authz-bypass"}},
		{[]gitx.ChangedFile{{Path: "README.md"}}, []string{"sec-authz-bypass"}},
	} {
		_, matches := selectDecisions(cfg.Jev.Rules, tc.files)
		var ids []string
		for _, r := range cfg.Jev.Rules {
			if matches[r.ID] != nil {
				ids = append(ids, r.ID)
			}
		}
		if !slices.Equal(tc.want, ids) {
			t.Errorf("%v selected %v, want %v", tc.files, ids, tc.want)
		}
	}
}

func TestOnlyMatchingQuestionsReachModel(t *testing.T) {
	dir := traceFixture(t) // two TypeScript files
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if _, ok := req.Questions["ts-untyped-escape"]; !ok || len(req.Questions) != 1 {
			t.Errorf("unexpected questions: %v", req.Questions)
		}
		_, _ = w.Write([]byte(`{"answers":{"ts-untyped-escape":{"noul":0.1}}}`))
	}))
	defer server.Close()
	opt := Options{Command: "lint", Cwd: dir, Base: "HEAD^", Provider: "typesafe", APIKey: "fake", BaseURL: server.URL, Client: server.Client(), Explain: true}
	write(t, dir, ".ci-kit.yml", "presets: [go, typescript]\n")
	r, err := Run(opt)
	if err != nil || r.DecisionRules != 1 || r.JevRequests != 1 || r.Errors != 1 {
		t.Fatal(r, err)
	}
	trace := map[string]RuleTrace{}
	for _, tr := range r.Trace {
		trace[tr.RuleID] = tr
	}
	if trace["go-swallowed-errors"].Reason != "out_of_scope" || trace["ts-untyped-escape"].Files != 2 || trace["ts-no-debugger"].Status != "matched" {
		t.Fatal(trace)
	}
	write(t, dir, ".ci-kit.yml", "presets: [go]\n")
	r, err = Run(opt)
	if err != nil || r.JevRequests != 0 || !r.JevSkipped || r.SkipReason != "out_of_scope" {
		t.Fatal(r, err)
	}
}
