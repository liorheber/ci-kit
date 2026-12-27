package jevlint

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
)

func TestReviewEvalTestGap(t *testing.T) {
	cfg, err := config.Parse([]byte(`version: 1
decision_rules:
  - id: gap
    combine: all
    require_full_diff: true
    warn_threshold: 0.55
    fail_threshold: 0.80
    questions:
      - question: Is behavior changing?
      - question: Are regression tests missing?
`))
	if err != nil {
		t.Fatal(err)
	}
	rules := cfg.Jev.Rules
	pending := flattenQuestions(rules, "")
	for _, tc := range []struct {
		name          string
		behavior, gap float64
		want          string
	}{
		{"covered change", .99, .02, ""}, {"docs only", .01, .99, ""}, {"gap", .99, .92, "error"}, {"uncertain", .55, .95, "warning"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, r := scoreRules(rules, pending, map[string]Answer{"gap__q0": {Noul: &tc.behavior}, "gap__q1": {Noul: &tc.gap}})
			if len(r) != 1 || r[0].Score != min(tc.behavior, tc.gap) || r[0].Severity != tc.want || (len(f) != 0) != (tc.want != "") {
				t.Fatalf("%+v %+v", f, r)
			}
		})
	}
	// An absence claim requires all of the diff. Don't send the questions or
	// report them as passing when the provider never received that evidence.
	ep := Endpoint{APIKey: "test", Provider: "typesafe"}
	result, err := EvaluateEndpoint(cfg.Jev, PullRequestState{Truncated: true}, ep, nil)
	if err != nil || !result.Skipped || result.Requests != 0 {
		t.Fatal(result, err)
	}
	cfg.Jev.Rules = append(cfg.Jev.Rules, config.JevRule{ID: "other", Type: "noul", Instructions: "Other?", WarnThreshold: f64(.65), FailThreshold: f64(.8)})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q Request
		if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Questions) != 1 || q.Questions["other"].Instructions != "Other?" {
			t.Errorf("sent %+v", q.Questions)
		}
		p := 0.9
		json.NewEncoder(w).Encode(Response{Answers: map[string]Answer{"other": {Noul: &p, Type: "noul"}}})
	}))
	defer server.Close()
	result, err = Evaluate(cfg.Jev, PullRequestState{Truncated: true}, "test", server.URL, "test", server.Client())
	if err != nil || result.Requests != 1 || len(result.Findings) != 1 || result.Findings[0].RuleID != "other" {
		t.Fatal(result, err)
	}
	report := Report{Truncated: true, JevResults: result.Results}
	report.traceDecisions(cfg.Jev.Rules, map[string]*decisionMatch{"gap": {files: 2, partial: true}, "other": {files: 2}}, result.Findings)
	if report.Trace[0].Status != "skipped" || report.Trace[0].Reason != "partial_diff" || report.Trace[1].Status != "matched" || !strings.Contains(commentMarkdown(report, 0), "skipped 1 rule") {
		t.Fatal(report.Trace)
	}
}

func TestReviewEvalRejectAmbiguousWeights(t *testing.T) {
	for _, spec := range []string{"combine: any\n    instructions: ok", "combine: all\n    instructions: ok", "combine: all\n    questions: [{question: test, weight: 0.4}]"} {
		if _, err := config.Parse([]byte("version: 1\ndecision_rules:\n  - id: mixed\n    " + spec + "\n")); err == nil {
			t.Fatal(spec)
		}
	}
}
