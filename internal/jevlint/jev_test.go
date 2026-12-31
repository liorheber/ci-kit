package jevlint

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
)

func f64(v float64) *float64 {
	return &v
}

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
			{ID: "fail-rule", Type: "noul", Instructions: "fail?", Message: "fail", FailThreshold: f64(0.85), WarnThreshold: f64(0.65)},
			{ID: "warn-rule", Type: "noul", Instructions: "warn?", Message: "warn", FailThreshold: f64(0.85), WarnThreshold: f64(0.65)},
			{ID: "pass-rule", Type: "noul", Instructions: "pass?", Message: "pass", FailThreshold: f64(0.85), WarnThreshold: f64(0.65)},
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

func TestEvaluateEndpointRejectsUnsafeURLs(t *testing.T) {
	cfg := config.JevConfig{
		Rules: []config.JevRule{
			{ID: "r1", Type: "noul", Instructions: "q?", Message: "m", FailThreshold: f64(0.85), WarnThreshold: f64(0.65)},
		},
	}
	cases := []string{
		"http://evil.example.test/v1/systemone",
		"http://169.254.169.254/latest/meta-data",
		"https://user:pass@api.typesafe.ai/v1/systemone",
		"https:///v1/systemone",
		"file:///etc/passwd",
	}
	for _, rawURL := range cases {
		ep := Endpoint{Provider: ProviderTypeSafe, Wire: WireSystemOne, URL: rawURL, Model: "jev-latest", APIKey: "secret-key"}
		if _, err := EvaluateEndpoint(cfg, PullRequestState{}, ep, nil); err == nil {
			t.Fatalf("expected EvaluateEndpoint to reject %q", rawURL)
		}
	}
}

func TestDefaultHTTPClientRefusesRedirects(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/steal", http.StatusTemporaryRedirect)
	}))
	defer redirector.Close()

	cfg := config.JevConfig{
		Rules: []config.JevRule{
			{ID: "r1", Type: "noul", Instructions: "q?", Message: "m", FailThreshold: f64(0.85), WarnThreshold: f64(0.65)},
		},
	}
	ep := Endpoint{Provider: ProviderTypeSafe, Wire: WireSystemOne, URL: redirector.URL + "/v1/systemone", Model: "jev-latest", APIKey: "secret-key"}
	_, err := EvaluateEndpoint(cfg, PullRequestState{}, ep, nil)
	if err == nil {
		t.Fatal("expected redirect to be rejected")
	}
	if !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("expected redirect error, got: %v", err)
	}
	if targetHits.Load() != 0 {
		t.Fatalf("expected redirect target to receive 0 requests, got %d", targetHits.Load())
	}
}

func TestEvaluateEndpointDoesNotEchoErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("SENSITIVE_RESPONSE_BODY_MARKER"))
	}))
	defer srv.Close()

	cfg := config.JevConfig{
		Rules: []config.JevRule{
			{ID: "r1", Type: "noul", Instructions: "q?", Message: "m", FailThreshold: f64(0.85), WarnThreshold: f64(0.65)},
		},
	}
	ep := Endpoint{Provider: ProviderTypeSafe, Wire: WireSystemOne, URL: srv.URL + "/v1/systemone", Model: "jev-latest", APIKey: "secret-key"}
	_, err := EvaluateEndpoint(cfg, PullRequestState{}, ep, srv.Client())
	if err == nil {
		t.Fatal("expected HTTP 418 error")
	}
	if strings.Contains(err.Error(), "SENSITIVE_RESPONSE_BODY_MARKER") {
		t.Fatalf("error message should not echo raw response body: %v", err)
	}
	if !strings.Contains(err.Error(), "418") {
		t.Fatalf("expected HTTP status code in error, got: %v", err)
	}
}
