package jevlint

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
)

type decisionClient func(*http.Request) (*http.Response, error)

func (c decisionClient) Do(req *http.Request) (*http.Response, error) { return c(req) }

func TestStructuredDecisions(t *testing.T) {
	t.Setenv("JEV_BASE_URL", "https://untrusted.invalid")
	t.Setenv("CI_KIT_ZERO_DATA_RETENTION", "")
	t.Setenv("JEV_MODEL", "wrong")
	t.Setenv("CI_KIT_MODEL", "")
	t.Setenv("JEV_API_KEY", "wrong")
	t.Setenv("OPENAI_API_KEY", "openai-key")
	t.Setenv("ANTHROPIC_API_KEY", "anthropic-key")
	t.Setenv("UNRELATED", "ignored")
	for _, p := range []string{"openai", "anthropic"} {
		t.Run(p, func(t *testing.T) {
			ep, err := ResolveEndpoint(ResolveInput{Provider: p, Config: config.JevConfig{APIKeyEnv: "UNRELATED", Model: DefaultTypeSafeModel}})
			if err != nil || ep.APIKey != p+"-key" || ep.Wire != "structured" || ep.Model == "wrong" || ep.Model == DefaultTypeSafeModel {
				t.Fatalf("resolution failed for %s, %v", p, err)
			}
			cfg := config.JevConfig{Rules: []config.JevRule{
				{ID: "risk", Message: "check", FailThreshold: f64(.8), WarnThreshold: f64(.6), Questions: []config.JevQuestion{{Question: "is risky?", Weight: 1}, {Question: "protected?", Weight: 1, Invert: true}}},
				{ID: "alpha", Type: "boolean", Instructions: "does it log?", Message: "logs", FailThreshold: f64(.8), WarnThreshold: f64(.6)},
			}}
			answer := `{"q0":0.1,"q1":0.9,"q2":0.2}`
			calls := 0
			client := decisionClient(func(req *http.Request) (*http.Response, error) {
				calls++
				raw, _ := io.ReadAll(req.Body)
				for _, part := range []string{"wrong", "-key", "UNRELATED", "risk__q", "untrusted.invalid"} {
					if strings.Contains(string(raw), part) {
						t.Fatal("provider leaked metadata")
					}
				}
				if !strings.Contains(string(raw), "protected?") || !strings.Contains(string(raw), "pull_request_diff") {
					t.Fatal("missing evidence")
				}
				var body string
				if p == "openai" {
					if req.URL.String() != "https://api.openai.com/v1/chat/completions" || req.Header.Get("Authorization") != "Bearer openai-key" || req.Header.Get("x-api-key") != "" {
						t.Fatal("OpenAI routing")
					}
					body = fmt.Sprintf(`{"choices":[{"finish_reason":"stop","message":{"content":%q}}]}`, answer)
				} else {
					if req.URL.String() != "https://api.anthropic.com/v1/messages" || req.Header.Get("x-api-key") != "anthropic-key" || req.Header.Get("Authorization") != "" {
						t.Fatal("Anthropic routing")
					}
					body = fmt.Sprintf(`{"content":[{"type":"text","text":%q}],"stop_reason":"end_turn"}`, answer)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			got, err := EvaluateEndpoint(cfg, PullRequestState{Kind: "pull_request_diff"}, ep, client)
			if err != nil || calls != 1 || len(got.Findings) != 1 || got.Findings[0].RuleID != "risk" || got.Results[0].Score < .849 || got.Results[0].Score > .851 {
				t.Fatal(err, got)
			}
			for _, answer = range []string{`{"q0":0,"q1":1,"q2":null}`, `{"q0":0,"q1":-1,"q2":1}`, `{"q0":0}`, `{"q0":0,"q1":1.1,"q2":1}`, "private body"} {
				if _, err := EvaluateEndpoint(cfg, PullRequestState{Kind: "pull_request_diff"}, ep, client); err == nil || strings.Contains(err.Error(), "private body") {
					t.Fatal(err)
				}
			}
			cfg.Rules[1].Type = "choice"
			if _, err := EvaluateEndpoint(cfg, PullRequestState{}, ep, client); err == nil || calls != 6 {
				t.Fatal("unsupported rule must fail before sending", err, calls)
			}
			if _, err := ResolveEndpoint(ResolveInput{Provider: p, BaseURL: "https://example.org"}); err == nil {
				t.Fatal("overrode trusted provider")
			}
			serialized, _ := json.Marshal(ep)
			if strings.Contains(string(serialized), p+"-key") {
				t.Error("key serialized")
			}
		})
	}
}

func TestNoAmbientLLMCalls(t *testing.T) {
	for _, name := range []string{"JEV_API_KEY", "TYPESAFE_API_KEY", "AI_GATEWAY_API_KEY", "JEV_PROVIDER", "CI_KIT_PROVIDER", "CI_KIT_ZERO_DATA_RETENTION"} {
		t.Setenv(name, "")
	}
	t.Setenv("OPENAI_API_KEY", "fixture")
	ep, err := ResolveEndpoint(ResolveInput{Config: config.JevConfig{APIKeyEnv: "OPENAI_API_KEY"}})
	if err != nil || ep.APIKey != "" || ep.Provider != "typesafe" {
		t.Fatal("ambient credentials consumed")
	}
}

func TestExplicitCredentialsDoNotFallBack(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "typesafe-secret")
	t.Setenv("JEV_API_KEY", "jev-secret")
	t.Setenv("AI_GATEWAY_API_KEY", "")
	t.Setenv("MISSING_TEST_KEY", "")
	for _, opt := range []ResolveInput{
		{Provider: "typesafe", APIKeyEnv: "MISSING_TEST_KEY"},
		{Provider: "vercel"},
		{Provider: "custom", BaseURL: "https://example.test"},
	} {
		ep, err := ResolveEndpoint(opt)
		if err != nil || ep.APIKey != "" {
			t.Fatalf("%s used a different credential: %v", opt.Provider, err)
		}
	}
	if _, err := ResolveEndpoint(ResolveInput{APIKeyEnv: "TYPESAFE_API_KEY", Config: config.JevConfig{Provider: "anthropic"}}); err == nil {
		t.Fatal("untrusted provider used with caller's credential")
	}
}
