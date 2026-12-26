package jevlint

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
)

func TestEvaluateThresholdsAndSkip(t *testing.T) {
	noul := func(v float64) *float64 { return &v }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/systemone" {
			t.Errorf("path=%s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("missing auth")
		}
		raw, _ := io.ReadAll(r.Body)
		var req Request
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		if req.State.Kind != "pull_request_diff" {
			t.Errorf("state kind=%s", req.State.Kind)
		}
		if len(req.Questions) != 3 {
			t.Errorf("questions=%d", len(req.Questions))
		}
		_ = json.NewEncoder(w).Encode(Response{
			Model: "jev-latest",
			Answers: map[string]Answer{
				"fail-rule": {Type: "noul", Noul: noul(0.91)},
				"warn-rule": {Type: "noul", Noul: noul(0.70)},
				"pass-rule": {Type: "noul", Noul: noul(0.40)},
			},
		})
	}))
	defer srv.Close()

	cfg := config.JevConfig{
		Rules: []config.JevRule{
			{ID: "fail-rule", Type: "noul", Instructions: "fail?", Message: "fail", FailThreshold: 0.85, WarnThreshold: 0.65},
			{ID: "warn-rule", Type: "noul", Instructions: "warn?", Message: "warn", FailThreshold: 0.85, WarnThreshold: 0.65},
			{ID: "pass-rule", Type: "noul", Instructions: "pass?", Message: "pass", FailThreshold: 0.85, WarnThreshold: 0.65},
		},
	}
	got, err := Evaluate(cfg, PullRequestState{Kind: "pull_request_diff"}, "test-key", srv.URL, "jev-latest", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if got.Skipped || got.Requests != 1 {
		t.Fatalf("result=%#v", got)
	}
	if len(got.Findings) != 2 {
		t.Fatalf("findings=%#v", got.Findings)
	}
	if got.Findings[0].Severity != "error" || got.Findings[1].Severity != "warning" {
		t.Fatalf("severities=%#v", got.Findings)
	}

	skipped, err := Evaluate(cfg, PullRequestState{}, "", srv.URL, "", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if !skipped.Skipped {
		t.Fatal("expected skip without API key")
	}
}

func TestSystemOneURL(t *testing.T) {
	if SystemOneURL("https://api.typesafe.ai") != "https://api.typesafe.ai/v1/systemone" {
		t.Fatal(SystemOneURL("https://api.typesafe.ai"))
	}
	if SystemOneURL("https://example.test/v1") != "https://example.test/v1/systemone" {
		t.Fatal("v1 suffix")
	}
}
