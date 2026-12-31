package jevlint

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
)

func TestWeightedScoringInvertAndSingleQuestionCompat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/systemone" {
			t.Errorf("path=%s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		var req Request
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		if _, ok := req.Questions["risky-migration__q0"]; !ok {
			t.Errorf("missing batched key: %#v", req.Questions)
		}
		if _, ok := req.Questions["swallowed-errors"]; !ok {
			t.Errorf("single-question key missing: %#v", req.Questions)
		}
		if len(req.Questions) != 4 {
			t.Errorf("questions=%d", len(req.Questions))
		}
		noul := func(v float64) *float64 { return &v }
		_ = json.NewEncoder(w).Encode(Response{
			Model: "jev-latest",
			Answers: map[string]Answer{
				"risky-migration__q0": {Type: "noul", Noul: noul(0.90)},
				"risky-migration__q1": {Type: "noul", Noul: noul(0.80)},
				"risky-migration__q2": {Type: "noul", Noul: noul(0.20)},
				"swallowed-errors":    {Type: "noul", Noul: noul(0.10)},
			},
		})
	}))
	defer srv.Close()

	cfg := config.JevConfig{Rules: []config.JevRule{
		{
			ID: "risky-migration", Type: "noul", Message: "unsafe migration",
			FailThreshold: f64(0.75), WarnThreshold: f64(0.50),
			Questions: []config.JevQuestion{
				{Question: "Does this diff alter or drop an existing database column or table?", Weight: 0.50},
				{Question: "Does this change lack a safe default or backfill for existing rows?", Weight: 0.35},
				{Question: "Does this PR include a rollback plan or migration test?", Weight: 0.15, Invert: true},
			},
		},
		{
			ID: "swallowed-errors", Type: "noul", Instructions: "Does this change swallow errors silently?",
			Message: "swallowed", FailThreshold: f64(0.85), WarnThreshold: f64(0.65),
		},
	}}
	ep := Endpoint{Provider: ProviderTypeSafe, Wire: WireSystemOne, URL: srv.URL + "/v1/systemone", Model: "jev-latest", APIKey: "k"}
	got, err := EvaluateEndpoint(cfg, PullRequestState{Kind: "pull_request_diff"}, ep, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if got.Requests != 1 {
		t.Fatalf("requests=%d", got.Requests)
	}
	// invert: q2 value = 1-0.20 = 0.80
	// score = (0.50*0.90 + 0.35*0.80 + 0.15*0.80) / 1.00 = 0.45+0.28+0.12 = 0.85
	var weighted RuleEval
	for _, result := range got.Results {
		if result.RuleID == "risky-migration" {
			weighted = result
		}
	}
	if weighted.Score < 0.849 || weighted.Score > 0.851 {
		t.Fatalf("score=%v results=%#v", weighted.Score, got.Results)
	}
	if len(weighted.Questions) != 3 || !weighted.Questions[2].Invert || weighted.Questions[2].Value < 0.799 {
		t.Fatalf("breakdown=%#v", weighted.Questions)
	}
	found := false
	for _, f := range got.Findings {
		if f.RuleID == "risky-migration" && f.Severity == "error" {
			found = true
		}
		if f.RuleID == "swallowed-errors" {
			t.Fatalf("single-question pass should stay quiet: %#v", got.Findings)
		}
	}
	if !found {
		t.Fatalf("missing weighted finding: %#v", got.Findings)
	}
}

func TestWeightedWarnThreshold(t *testing.T) {
	rule := config.JevRule{
		ID: "risky-migration", Message: "unsafe", FailThreshold: f64(0.75), WarnThreshold: f64(0.50),
		Questions: []config.JevQuestion{
			{Question: "a", Weight: 0.5},
			{Question: "b", Weight: 0.5},
		},
	}
	pending := flattenQuestions([]config.JevRule{rule}, WireSystemOne)
	noul := func(v float64) *float64 { return &v }
	_, findings := scoreRules([]config.JevRule{rule}, pending, map[string]Answer{
		"risky-migration__q0": {Type: "noul", Noul: noul(0.60)},
		"risky-migration__q1": {Type: "noul", Noul: noul(0.50)},
	})
	if len(findings) != 1 || findings[0].Severity != "warning" {
		t.Fatalf("findings=%#v", findings)
	}
}
