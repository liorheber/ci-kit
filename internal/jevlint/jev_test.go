package jevlint

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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

func TestEvaluateEndpointRejectsUnsafeURLs(t *testing.T) {
	cfg := config.JevConfig{
		Rules: []config.JevRule{
			{ID: "r1", Type: "noul", Instructions: "q?", Message: "m", FailThreshold: 0.85, WarnThreshold: 0.65},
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
			{ID: "r1", Type: "noul", Instructions: "q?", Message: "m", FailThreshold: 0.85, WarnThreshold: 0.65},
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
			{ID: "r1", Type: "noul", Instructions: "q?", Message: "m", FailThreshold: 0.85, WarnThreshold: 0.65},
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

func TestEvaluateEndpointRetries429And5xxAndPropagatesTruncated(t *testing.T) {
	var (
		hits   atomic.Int32
		mu     sync.Mutex
		sleeps []time.Duration
	)
	noul := 0.20
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("rate limited"))
			return
		}
		if n == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("temporarily unavailable"))
			return
		}
		var req Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("retry POST lost JSON body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(Response{
			Model:   "jev-latest",
			Answers: map[string]Answer{"r1": {Type: "noul", Noul: &noul}},
		})
	}))
	defer srv.Close()

	cfg := config.JevConfig{
		Rules: []config.JevRule{
			{ID: "r1", Type: "noul", Instructions: "q?", Message: "m", FailThreshold: 0.85, WarnThreshold: 0.65},
		},
	}
	ep := Endpoint{Provider: ProviderTypeSafe, Wire: WireSystemOne, URL: srv.URL + "/v1/systemone", Model: "jev-latest", APIKey: "secret-key"}
	retryCfg := retryConfig{
		maxAttempts: 3,
		baseDelay:   50 * time.Millisecond,
		maxDelay:    5 * time.Second,
		sleep: func(d time.Duration) {
			mu.Lock()
			sleeps = append(sleeps, d)
			mu.Unlock()
		},
	}
	res, err := evaluateEndpointWithRetry(cfg, PullRequestState{Kind: "pull_request_diff", Truncated: true}, ep, srv.Client(), retryCfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hits.Load() != 3 || res.Requests != 3 {
		t.Fatalf("hits=%d res.Requests=%d, want 3", hits.Load(), res.Requests)
	}
	if !res.Truncated {
		t.Fatal("expected res.Truncated to be true")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sleeps) != 2 || sleeps[0] != time.Second || sleeps[1] != 100*time.Millisecond {
		t.Fatalf("sleeps=%v, want [1s 100ms]", sleeps)
	}
}

type failingDoer struct{ err error }

func (f failingDoer) Do(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(errReader{err: f.err}),
	}, nil
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestEvaluateEndpointChecksReadAllError(t *testing.T) {
	cfg := config.JevConfig{
		Rules: []config.JevRule{
			{ID: "r1", Type: "noul", Instructions: "q?", Message: "m", FailThreshold: 0.85, WarnThreshold: 0.65},
		},
	}
	ep := Endpoint{Provider: ProviderTypeSafe, Wire: WireSystemOne, URL: "https://api.typesafe.ai/v1/systemone", Model: "jev-latest", APIKey: "secret-key"}
	_, err := evaluateEndpointWithRetry(cfg, PullRequestState{}, ep, failingDoer{err: errors.New("unexpected EOF")}, retryConfig{maxAttempts: 1})
	if err == nil {
		t.Fatal("expected read error")
	}
	if !strings.Contains(err.Error(), "read Jev response") {
		t.Fatalf("expected read Jev response error, got: %v", err)
	}
}

func TestEvaluateEndpointSkipReasons(t *testing.T) {
	epWithKey := Endpoint{Provider: ProviderTypeSafe, Wire: WireSystemOne, URL: "https://api.typesafe.ai/v1/systemone", Model: "jev-latest", APIKey: "secret-key"}
	epNoKey := Endpoint{Provider: ProviderTypeSafe, Wire: WireSystemOne, URL: "https://api.typesafe.ai/v1/systemone", Model: "jev-latest"}

	noRules, err := EvaluateEndpoint(config.JevConfig{}, PullRequestState{}, epWithKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !noRules.Skipped || noRules.SkipReason != "no Jev rules configured" {
		t.Fatalf("noRules=%#v", noRules)
	}

	noRulesNoKey, err := EvaluateEndpoint(config.JevConfig{}, PullRequestState{}, epNoKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !noRulesNoKey.Skipped || noRulesNoKey.SkipReason != "no Jev rules configured" {
		t.Fatalf("noRulesNoKey=%#v", noRulesNoKey)
	}

	cfg := config.JevConfig{
		Rules: []config.JevRule{{ID: "r1", Type: "noul", Instructions: "q?", Message: "m", FailThreshold: 0.85, WarnThreshold: 0.65}},
	}
	missingKey, err := EvaluateEndpoint(cfg, PullRequestState{}, epNoKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !missingKey.Skipped || missingKey.SkipReason != "no API key configured" {
		t.Fatalf("missingKey=%#v", missingKey)
	}
}
