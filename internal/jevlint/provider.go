package jevlint

import (
	"fmt"
	"os"
	"strings"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/llm"
)

const (
	ProviderOpenAI    = "openai"
	ProviderAnthropic = "anthropic"
	WireStructured    = "structured"
	ProviderTypeSafe  = "typesafe"
	ProviderVercel    = "vercel"
	ProviderCustom    = "custom"

	WireSystemOne = "systemone"
	WireEvaluate  = "evaluate"

	DefaultTypeSafeURL   = "https://api.typesafe.ai"
	DefaultTypeSafeModel = "jev-latest"
	DefaultVercelURL     = "https://ai-gateway.vercel.sh"
	DefaultVercelModel   = "typesafe-ai/jev-1.16.0"
	VercelTypeSafePath   = "/typesafe"
)

type ResolveInput struct {
	Provider          string
	BaseURL           string
	Model             string
	APIKey            string
	APIKeyEnv         string
	ZeroDataRetention bool
	Config            config.JevConfig
}

type Endpoint struct {
	Provider          string `json:"provider"`
	Wire              string `json:"wire"`
	BaseURL           string `json:"base_url"`
	URL               string `json:"url"`
	Model             string `json:"model"`
	APIKey            string `json:"-"`
	APIKeyEnv         string `json:"api_key_env,omitempty"`
	ZeroDataRetention bool   `json:"zero_data_retention,omitempty"`
}

func ResolveEndpoint(in ResolveInput) (Endpoint, error) {
	provider := firstNonEmpty(in.Provider, in.Config.Provider, os.Getenv("CI_KIT_PROVIDER"), os.Getenv("JEV_PROVIDER"))
	if provider == "" {
		provider = detectProvider()
	}
	provider = strings.ToLower(strings.TrimSpace(provider))
	switch provider {
	case ProviderTypeSafe, ProviderVercel, ProviderCustom, ProviderOpenAI, ProviderAnthropic:
	default:
		return Endpoint{}, fmt.Errorf("unknown provider %q; use typesafe, vercel, openai, anthropic, or custom", provider)
	}

	// Repository config must not select arbitrary secrets from the runner.
	apiKeyEnv := strings.TrimSpace(in.APIKeyEnv)
	apiKey := strings.TrimSpace(in.APIKey)
	if apiKeyEnv != "" && strings.TrimSpace(in.Provider) == "" {
		return Endpoint{}, fmt.Errorf("--api-key-env requires an explicit --provider to bind the credential to its destination")
	}
	if apiKey != "" && strings.TrimSpace(in.Provider) == "" && in.Config.Provider != "" && provider != ProviderTypeSafe {
		return Endpoint{}, fmt.Errorf("supply --provider when using --api-key with a configured provider")
	}
	if apiKey == "" && apiKeyEnv != "" {
		apiKey = strings.TrimSpace(os.Getenv(apiKeyEnv))
	}
	if apiKey == "" && apiKeyEnv == "" {
		apiKey = keyForProvider(provider)
	}

	configured := in.Config.Model
	if in.Config.Provider != "" && !strings.EqualFold(provider, in.Config.Provider) {
		configured = ""
	}
	if provider == ProviderOpenAI || provider == ProviderAnthropic {
		// Existing Jev environment overrides are not LLM credentials or endpoints.
		if in.BaseURL != "" {
			return Endpoint{}, fmt.Errorf("--base-url is not supported for %s", provider)
		}
		if in.ZeroDataRetention || in.Config.ZeroDataRetention || truthy(os.Getenv("CI_KIT_ZERO_DATA_RETENTION")) {
			return Endpoint{}, fmt.Errorf("gateway zero data retention is not available for %s", provider)
		}
		defaults := map[string]string{ProviderOpenAI: llm.OpenAIModel, ProviderAnthropic: llm.AnthropicModel}
		if configured == DefaultTypeSafeModel || configured == DefaultVercelModel {
			configured = ""
		}
		return Endpoint{Provider: provider, Wire: WireStructured, Model: firstNonEmpty(in.Model, os.Getenv("CI_KIT_MODEL"), configured, defaults[provider]), APIKey: apiKey, APIKeyEnv: apiKeyEnv, URL: llm.Endpoint(provider)}, nil
	}

	baseURL := firstNonEmpty(in.BaseURL, os.Getenv("JEV_BASE_URL"), os.Getenv("CI_KIT_BASE_URL"))
	if baseURL == "" {
		if provider == ProviderCustom {
			return Endpoint{}, fmt.Errorf("custom provider requires --base-url, JEV_BASE_URL, or CI_KIT_BASE_URL")
		}
		baseURL = defaultURL(provider)
	}
	if err := validateEndpointURL(baseURL, true); err != nil {
		return Endpoint{}, err
	}

	model := firstNonEmpty(in.Model, os.Getenv("JEV_MODEL"), os.Getenv("CI_KIT_MODEL"), configured)
	if model == "" || (provider == ProviderVercel && model == DefaultTypeSafeModel && in.Model == "" && in.Config.Model == "") {
		model = defaultModel(provider)
	}
	if provider == ProviderVercel && model == DefaultTypeSafeModel && in.Model == "" {
		model = DefaultVercelModel
	}

	wire := detectWire(provider, baseURL)
	url := endpointURL(baseURL, wire)
	zdr := in.ZeroDataRetention || in.Config.ZeroDataRetention || truthy(os.Getenv("CI_KIT_ZERO_DATA_RETENTION"))

	return Endpoint{
		Provider:          provider,
		Wire:              wire,
		BaseURL:           strings.TrimRight(baseURL, "/"),
		URL:               url,
		Model:             model,
		APIKey:            apiKey,
		APIKeyEnv:         apiKeyEnv,
		ZeroDataRetention: zdr && (provider == ProviderVercel || wire == WireEvaluate),
	}, nil
}

func detectProvider() string {
	if strings.TrimSpace(os.Getenv("AI_GATEWAY_API_KEY")) != "" {
		return ProviderVercel
	}
	return ProviderTypeSafe
}

func keyForProvider(provider string) string {
	switch provider {
	case ProviderOpenAI:
		return strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
	case ProviderAnthropic:
		return strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY"))
	case ProviderVercel:
		return strings.TrimSpace(os.Getenv("AI_GATEWAY_API_KEY"))
	case ProviderCustom:
		return ""
	default:
		return firstNonEmpty(os.Getenv("TYPESAFE_API_KEY"), os.Getenv("JEV_API_KEY"))
	}
}

func defaultURL(provider string) string {
	switch provider {
	case ProviderVercel:
		return DefaultVercelURL
	default:
		return DefaultTypeSafeURL
	}
}

func defaultModel(provider string) string {
	if provider == ProviderVercel {
		return DefaultVercelModel
	}
	return DefaultTypeSafeModel
}

func detectWire(provider, baseURL string) string {
	trimmed := strings.ToLower(strings.TrimRight(baseURL, "/"))
	if strings.Contains(trimmed, "/typesafe") || strings.HasSuffix(trimmed, "/v1/systemone") {
		return WireSystemOne
	}
	if strings.HasSuffix(trimmed, "/v1/evaluate") || strings.Contains(trimmed, "/v1/evaluate") {
		return WireEvaluate
	}
	if provider == ProviderVercel {
		return WireEvaluate
	}
	return WireSystemOne
}

func endpointURL(baseURL, wire string) string {
	trimmed := strings.TrimRight(baseURL, "/")
	if wire == WireEvaluate {
		if strings.HasSuffix(trimmed, "/v1/evaluate") {
			return trimmed
		}
		if strings.HasSuffix(trimmed, "/v1") {
			return trimmed + "/evaluate"
		}
		return trimmed + "/v1/evaluate"
	}
	return SystemOneURL(trimmed)
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
