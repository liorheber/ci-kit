package jevlint

import (
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
)

func TestDetectProviderFromKeys(t *testing.T) {
	t.Setenv("AI_GATEWAY_API_KEY", "")
	t.Setenv("TYPESAFE_API_KEY", "ts-key")
	t.Setenv("JEV_API_KEY", "")
	ep, err := ResolveEndpoint(ResolveInput{})
	if err != nil {
		t.Fatal(err)
	}
	if ep.Provider != ProviderTypeSafe || ep.APIKey != "ts-key" || ep.Wire != WireSystemOne {
		t.Fatalf("typesafe endpoint=%#v", ep)
	}
	if ep.URL != "https://api.typesafe.ai/v1/systemone" || ep.Model != DefaultTypeSafeModel {
		t.Fatalf("typesafe defaults=%#v", ep)
	}

	t.Setenv("AI_GATEWAY_API_KEY", "gw-key")
	ep, err = ResolveEndpoint(ResolveInput{Config: config.JevConfig{BaseURL: DefaultTypeSafeURL, Model: DefaultTypeSafeModel}})
	if err != nil {
		t.Fatal(err)
	}
	if ep.Provider != ProviderVercel || ep.APIKey != "gw-key" || ep.Wire != WireEvaluate {
		t.Fatalf("vercel endpoint=%#v", ep)
	}
	if ep.URL != "https://ai-gateway.vercel.sh/v1/evaluate" || ep.Model != DefaultVercelModel {
		t.Fatalf("vercel defaults=%#v", ep)
	}
}

func TestVercelTypeSafeCompatAndCustom(t *testing.T) {
	t.Setenv("AI_GATEWAY_API_KEY", "gw-key")
	ep, err := ResolveEndpoint(ResolveInput{
		Provider: ProviderVercel,
		BaseURL:  "https://ai-gateway.vercel.sh/typesafe",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ep.Wire != WireSystemOne || ep.URL != "https://ai-gateway.vercel.sh/typesafe/v1/systemone" {
		t.Fatalf("compat=%#v", ep)
	}

	t.Setenv("CUSTOM_EVAL_KEY", "custom-key")
	ep, err = ResolveEndpoint(ResolveInput{
		Provider:  ProviderCustom,
		BaseURL:   "https://eval.example.test",
		APIKeyEnv: "CUSTOM_EVAL_KEY",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ep.APIKey != "custom-key" || ep.Wire != WireSystemOne {
		t.Fatalf("custom=%#v", ep)
	}

	ep, err = ResolveEndpoint(ResolveInput{
		Provider:  ProviderCustom,
		BaseURL:   "https://eval.example.test/v1/evaluate",
		APIKeyEnv: "CUSTOM_EVAL_KEY",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ep.Wire != WireEvaluate || ep.URL != "https://eval.example.test/v1/evaluate" {
		t.Fatalf("custom evaluate=%#v", ep)
	}
}

func TestCustomRequiresBaseURL(t *testing.T) {
	if _, err := ResolveEndpoint(ResolveInput{Provider: ProviderCustom}); err == nil {
		t.Fatal("expected custom provider error")
	}
	if _, err := ResolveEndpoint(ResolveInput{
		Provider: ProviderCustom,
		Config:   config.JevConfig{BaseURL: "https://evil.example.test"},
	}); err == nil {
		t.Fatal("expected custom provider to ignore Config.BaseURL and require trusted base URL")
	}
}

func TestResolveEndpointIgnoresConfigBaseURL(t *testing.T) {
	t.Setenv("JEV_BASE_URL", "")
	t.Setenv("CI_KIT_BASE_URL", "")
	t.Setenv("AI_GATEWAY_API_KEY", "")
	t.Setenv("TYPESAFE_API_KEY", "ts-key")

	ep, err := ResolveEndpoint(ResolveInput{
		Config: config.JevConfig{BaseURL: "http://127.0.0.1:9999"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ep.BaseURL != DefaultTypeSafeURL || ep.URL != DefaultTypeSafeURL+"/v1/systemone" {
		t.Fatalf("expected Config.BaseURL to be ignored, got ep=%#v", ep)
	}

	t.Setenv("JEV_BASE_URL", "https://trusted.example.test")
	ep, err = ResolveEndpoint(ResolveInput{
		Config: config.JevConfig{BaseURL: "https://evil.example.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ep.BaseURL != "https://trusted.example.test" {
		t.Fatalf("expected JEV_BASE_URL to be honored, got ep=%#v", ep)
	}
}

func TestResolveEndpointRejectsInvalidURLs(t *testing.T) {
	invalid := []string{
		"ftp://api.typesafe.ai",
		"https://user:pass@api.typesafe.ai",
		"https:///no-host",
	}
	for _, raw := range invalid {
		if _, err := ResolveEndpoint(ResolveInput{BaseURL: raw}); err == nil {
			t.Fatalf("expected error for invalid base URL %q", raw)
		}
	}
}
