package jevlint

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
)

func TestTypeSafeSystemOneWireFormat(t *testing.T) {
	noul := 0.91
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/systemone" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer ts-key" {
			t.Errorf("auth=%s", r.Header.Get("Authorization"))
		}
		raw, _ := io.ReadAll(r.Body)
		var req map[string]any
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		questions := req["questions"].(map[string]any)
		q := questions["swallowed-errors"].(map[string]any)
		if q["type"] != "noul" {
			t.Errorf("type=%v", q["type"])
		}
		if _, ok := req["providerOptions"]; ok {
			t.Errorf("typesafe request should omit providerOptions")
		}
		_ = json.NewEncoder(w).Encode(Response{
			Model:   "jev-latest",
			Answers: map[string]Answer{"swallowed-errors": {Type: "noul", Noul: &noul}},
		})
	}))
	defer srv.Close()

	cfg := config.JevConfig{Rules: []config.JevRule{{
		ID: "swallowed-errors", Type: "noul", Instructions: "Does this change swallow errors silently?",
		Message: "swallowed", FailThreshold: f64(0.85), WarnThreshold: f64(0.65),
	}}}
	ep := Endpoint{Provider: ProviderTypeSafe, Wire: WireSystemOne, URL: srv.URL + "/v1/systemone", Model: "jev-latest", APIKey: "ts-key"}
	got, err := EvaluateEndpoint(cfg, PullRequestState{Kind: "pull_request_diff"}, ep, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if got.Skipped || got.Requests != 1 || len(got.Findings) != 1 || got.Findings[0].Severity != "error" {
		t.Fatalf("result=%#v", got)
	}
}

func TestVercelEvaluateWireFormatAndZDR(t *testing.T) {
	prob := 0.91
	choiceP := 0.93
	score := 2.0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/evaluate" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer gw-key" {
			t.Errorf("auth=%s", r.Header.Get("Authorization"))
		}
		raw, _ := io.ReadAll(r.Body)
		var req Request
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		if req.Model != DefaultVercelModel {
			t.Errorf("model=%s", req.Model)
		}
		if req.Questions["bool-rule"].Type != "boolean" {
			t.Errorf("boolean type=%s", req.Questions["bool-rule"].Type)
		}
		if req.Questions["choice-rule"].Type != "choice" || req.Questions["score-rule"].Type != "score" {
			t.Errorf("questions=%#v", req.Questions)
		}
		if req.ProviderOptions == nil || !req.ProviderOptions.Gateway.ZeroDataRetention {
			t.Errorf("missing zeroDataRetention: %#v", req.ProviderOptions)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": DefaultVercelModel,
			"answers": map[string]any{
				"bool-rule":   map[string]any{"type": "boolean", "probability": prob},
				"choice-rule": map[string]any{"type": "choice", "choice": "unsafe", "probabilities": map[string]float64{"unsafe": choiceP, "safe": 0.07}},
				"score-rule":  map[string]any{"type": "score", "score": score, "probabilities": map[string]float64{"0": 0.05, "1": 0.10, "2": 0.85}},
			},
		})
	}))
	defer srv.Close()

	failScore := 1.5
	cfg := config.JevConfig{Rules: []config.JevRule{
		{ID: "bool-rule", Type: "noul", Instructions: "risky?", Message: "bool", FailThreshold: f64(0.85), WarnThreshold: f64(0.65)},
		{ID: "choice-rule", Type: "choice", Instructions: "which?", Message: "choice", FailThreshold: f64(0.85), WarnThreshold: f64(0.65), FailChoices: []string{"unsafe"}, Criteria: map[string]string{"unsafe": "bad", "safe": "ok"}},
		{ID: "score-rule", Type: "score", Instructions: "how bad?", Message: "score", FailThreshold: f64(0.85), WarnThreshold: f64(0.65), FailScore: &failScore, Criteria: []string{"low", "mid", "high"}},
	}}
	ep := Endpoint{
		Provider: ProviderVercel, Wire: WireEvaluate, URL: srv.URL + "/v1/evaluate",
		Model: DefaultVercelModel, APIKey: "gw-key", ZeroDataRetention: true,
	}
	got, err := EvaluateEndpoint(cfg, PullRequestState{Kind: "pull_request_diff"}, ep, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if got.Requests != 1 || len(got.Findings) != 3 {
		t.Fatalf("result=%#v", got)
	}
}

func TestVercelEvaluateThresholdGating(t *testing.T) {
	warn := 0.70
	pass := 0.20
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": DefaultVercelModel,
			"answers": map[string]any{
				"warn-rule": map[string]any{"type": "boolean", "probability": warn},
				"pass-rule": map[string]any{"type": "boolean", "probability": pass},
			},
		})
	}))
	defer srv.Close()
	cfg := config.JevConfig{Rules: []config.JevRule{
		{ID: "warn-rule", Type: "noul", Instructions: "warn?", Message: "warn", FailThreshold: f64(0.85), WarnThreshold: f64(0.65)},
		{ID: "pass-rule", Type: "noul", Instructions: "pass?", Message: "pass", FailThreshold: f64(0.85), WarnThreshold: f64(0.65)},
	}}
	ep := Endpoint{Provider: ProviderVercel, Wire: WireEvaluate, URL: srv.URL + "/v1/evaluate", Model: DefaultVercelModel, APIKey: "gw-key"}
	got, err := EvaluateEndpoint(cfg, PullRequestState{}, ep, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Findings) != 1 || got.Findings[0].RuleID != "warn-rule" || got.Findings[0].Severity != "warning" {
		t.Fatalf("findings=%#v", got.Findings)
	}
}
