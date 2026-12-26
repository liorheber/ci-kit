package jevlint

import (
	"fmt"
	"os"
	"strings"

	"github.com/liorheber/ci-kit/internal/config"
)

const (
	ProviderTypeSafe = "typesafe"
	ProviderVercel   = "vercel"
	ProviderCustom   = "custom"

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
	explicitProvider := provider != ""
	if provider == "" {
		provider = detectProvider()
	}
	provider = strings.ToLower(strings.TrimSpace(provider))
	switch provider {
	case ProviderTypeSafe, ProviderVercel, ProviderCustom:
	default:
		return Endpoint{}, fmt.Errorf("unknown provider %q; use typesafe, vercel, or custom", provider)
	}

	apiKeyEnv := firstNonEmpty(in.APIKeyEnv, in.Config.APIKeyEnv)
	apiKey := strings.TrimSpace(in.APIKey)
	if apiKey == "" && apiKeyEnv != "" {
		apiKey = strings.TrimSpace(os.Getenv(apiKeyEnv))
	}
	if apiKey == "" {
		apiKey = keyForProvider(provider)
	}

	baseURL := firstNonEmpty(in.BaseURL, os.Getenv("JEV_BASE_URL"), os.Getenv("CI_KIT_BASE_URL"), in.Config.BaseURL)
	if baseURL == "" || shouldReplaceDefaultURL(provider, baseURL, in.BaseURL != "" || os.Getenv("JEV_BASE_URL") != "" || os.Getenv("CI_KIT_BASE_URL") != "") {
		if provider == ProviderCustom && baseURL == "" {
			return Endpoint{}, fmt.Errorf("custom provider requires --base-url or jev.base_url")
		}
		if baseURL == "" || (!explicitProvider && provider == ProviderVercel && isTypeSafeDefaultURL(baseURL) && in.BaseURL == "") {
			baseURL = defaultURL(provider, baseURL)
		}
		if provider == ProviderVercel && isTypeSafeDefaultURL(baseURL) && in.Config.BaseURL == "" && in.BaseURL == "" {
			baseURL = DefaultVercelURL
		}
	}
	if provider == ProviderCustom && strings.TrimSpace(baseURL) == "" {
		return Endpoint{}, fmt.Errorf("custom provider requires --base-url or jev.base_url")
	}
	if baseURL == "" {
		baseURL = defaultURL(provider, "")
	}

	model := firstNonEmpty(in.Model, os.Getenv("JEV_MODEL"), os.Getenv("CI_KIT_MODEL"), in.Config.Model)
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
	case ProviderVercel:
		return firstNonEmpty(os.Getenv("AI_GATEWAY_API_KEY"), os.Getenv("JEV_API_KEY"))
	case ProviderCustom:
		return firstNonEmpty(os.Getenv("AI_GATEWAY_API_KEY"), os.Getenv("TYPESAFE_API_KEY"), os.Getenv("JEV_API_KEY"))
	default:
		return firstNonEmpty(os.Getenv("TYPESAFE_API_KEY"), os.Getenv("JEV_API_KEY"))
	}
}

func defaultURL(provider, current string) string {
	switch provider {
	case ProviderVercel:
		return DefaultVercelURL
	case ProviderCustom:
		return current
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

func isTypeSafeDefaultURL(baseURL string) bool {
	trimmed := strings.TrimRight(strings.ToLower(baseURL), "/")
	return trimmed == "" || trimmed == DefaultTypeSafeURL || trimmed == DefaultTypeSafeURL+"/v1" || trimmed == DefaultTypeSafeURL+"/v1/systemone"
}

func shouldReplaceDefaultURL(provider, baseURL string, explicit bool) bool {
	if explicit {
		return false
	}
	return provider == ProviderVercel && isTypeSafeDefaultURL(baseURL)
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
