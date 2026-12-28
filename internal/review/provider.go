package review

import (
	"errors"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/liorheber/ci-kit/internal/jevlint"
	"github.com/liorheber/ci-kit/internal/llm"
)

type Provider struct {
	Name  string `json:"provider"`
	Model string `json:"model"`
	Error string `json:"error,omitempty"`
}

var modelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9./:_-]{0,127}$`)

func (opt Options) Validate() error {
	if !opt.AI {
		if opt.LLM+opt.DecisionProvider+opt.Model+opt.DecisionModel != "" {
			return errors.New("provider and model flags require --ai")
		}
		return nil
	}
	switch opt.LLM {
	case "", "auto", "off", "openai", "anthropic", "vercel":
	default:
		return errors.New("--llm must be auto, openai, anthropic, vercel or off")
	}
	switch opt.DecisionProvider {
	case "", "auto", "off", "typesafe", "vercel":
	default:
		return errors.New("--decision-provider must be auto, typesafe, vercel or off")
	}
	if opt.LLM == "off" && opt.DecisionProvider == "off" {
		return errors.New("--ai needs at least one enabled provider")
	}
	for _, pair := range [][2]string{{opt.LLM, opt.Model}, {opt.DecisionProvider, opt.DecisionModel}} {
		if pair[1] != "" && (pair[0] == "off" || !modelID.MatchString(pair[1]) || Sensitive(pair[1]) || strings.Contains(pair[1], "::")) {
			return errors.New("invalid model name or disabled provider")
		}
	}
	return nil
}

func Key(name string) string {
	env := map[string]string{"openai": "OPENAI_API_KEY", "anthropic": "ANTHROPIC_API_KEY", "typesafe": "TYPESAFE_API_KEY", "vercel": "AI_GATEWAY_API_KEY"}
	key := strings.TrimSpace(os.Getenv(env[name]))
	if name == "typesafe" && key == "" {
		key = strings.TrimSpace(os.Getenv("JEV_API_KEY"))
	}
	return key
}

func Select(name, model string, jev bool) *Provider {
	if name == "off" {
		return nil
	}
	order := []string{"openai", "anthropic", "vercel"}
	defaults := map[string]string{"openai": llm.OpenAIModel, "anthropic": llm.AnthropicModel, "vercel": "openai/" + llm.OpenAIModel}
	if jev {
		order = []string{"typesafe", "vercel"}
		defaults = map[string]string{"typesafe": jevlint.DefaultTypeSafeModel, "vercel": jevlint.DefaultVercelModel}
	}
	if name == "" || name == "auto" {
		name = "auto"
		for _, candidate := range order {
			if Key(candidate) != "" {
				name = candidate
				break
			}
		}
		if name == "auto" && model == "" {
			return nil
		}
	}
	if model == "" {
		model = defaults[name]
	}
	p := &Provider{Name: name, Model: model}
	if Key(name) == "" {
		p.Error = "missing API key"
	}
	return p
}

// Credentials must stay on the selected host, including on a 307 redirect.
func Client(transport http.RoundTripper) *http.Client {
	return &http.Client{Transport: transport, Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (p Provider) Score(client *http.Client, state any, prompts map[string]string) (jevlint.Response, error) {
	base, typ := jevlint.DefaultTypeSafeURL, "noul"
	if p.Name == "vercel" {
		base, typ = jevlint.DefaultVercelURL, "boolean"
	}
	ep, err := jevlint.ResolveEndpoint(jevlint.ResolveInput{Provider: p.Name, APIKey: Key(p.Name), BaseURL: base, Model: p.Model})
	if err != nil {
		return jevlint.Response{}, err
	}
	questions := map[string]jevlint.Question{}
	for id, prompt := range prompts {
		questions[id] = jevlint.Question{Type: typ, Instructions: prompt}
	}
	result, err := jevlint.Ask(ep, state, questions, client)
	if err != nil {
		return jevlint.Response{}, err
	}
	for id := range prompts {
		score := result.Answers[id].Noul
		if score == nil || *score < 0 || *score > 1 {
			return jevlint.Response{}, errors.New("missing or invalid score")
		}
	}
	return result, nil
}

var secretPattern = regexp.MustCompile(`(?i)gh[pousr]_|github_pat_|sk-[a-z0-9_-]{12}|xox[baprs]-|AKIA[A-Z0-9]{16}|BEGIN .*PRIVATE KEY|(?:token|password|secret|api[_-]?key)\s*[:=]|bearer\s+\S+|://`)

func Sensitive(s string) bool {
	if secretPattern.MatchString(s) {
		return true
	}
	for _, name := range []string{"OPENAI_API_KEY", "ANTHROPIC_API_KEY", "TYPESAFE_API_KEY", "JEV_API_KEY", "AI_GATEWAY_API_KEY", "GH_TOKEN", "GITHUB_TOKEN", "INPUT_GITHUB_TOKEN"} {
		if k := strings.TrimSpace(os.Getenv(name)); k != "" && strings.Contains(s, k) {
			return true
		}
	}
	return false
}

func Sanitize(s string) string {
	if len(s) > 4096 || Sensitive(s) {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
	s = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), "##[", "# ["), "::", ": :")
	if r := []rune(s); len(r) > 200 {
		return string(r[:199]) + "…"
	}
	return s
}
