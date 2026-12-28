package config

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

type ForbiddenRule struct {
	ID        string   `yaml:"id" json:"id"`
	Paths     []string `yaml:"paths" json:"paths,omitempty"`
	FileTypes []string `yaml:"file_types" json:"file_types,omitempty"`
	Exclude   []string `yaml:"exclude" json:"exclude,omitempty"`
	Pattern   string   `yaml:"pattern" json:"pattern"`
	Flags     string   `yaml:"flags" json:"flags,omitempty"`
	Message   string   `yaml:"message" json:"message"`
	Severity  Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled  bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type LayerRule struct {
	Name          string   `yaml:"name" json:"name"`
	Paths         []string `yaml:"paths" json:"paths"`
	FileTypes     []string `yaml:"file_types" json:"file_types,omitempty"`
	Exclude       []string `yaml:"exclude" json:"exclude,omitempty"`
	ImportPattern string   `yaml:"import_pattern" json:"import_pattern,omitempty"`
	CannotImport  []string `yaml:"cannot_import" json:"cannot_import"`
	Message       string   `yaml:"message" json:"message,omitempty"`
	Severity      Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled      bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type TokenRule struct {
	ID          string   `yaml:"id" json:"id"`
	Paths       []string `yaml:"paths" json:"paths,omitempty"`
	FileTypes   []string `yaml:"file_types" json:"file_types,omitempty"`
	Exclude     []string `yaml:"exclude" json:"exclude,omitempty"`
	Pattern     string   `yaml:"pattern" json:"pattern"`
	Flags       string   `yaml:"flags" json:"flags,omitempty"`
	Replacement string   `yaml:"replacement" json:"replacement,omitempty"`
	Message     string   `yaml:"message" json:"message,omitempty"`
	Severity    Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled    bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type PairRule struct {
	ID             string   `yaml:"id" json:"id"`
	Paths          []string `yaml:"paths" json:"paths,omitempty"`
	FileTypes      []string `yaml:"file_types" json:"file_types,omitempty"`
	Exclude        []string `yaml:"exclude" json:"exclude,omitempty"`
	WhenChanged    []string `yaml:"when_changed" json:"when_changed"`
	RequireChanged []string `yaml:"require_changed" json:"require_changed"`
	Message        string   `yaml:"message" json:"message"`
	Severity       Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled       bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type LimitRule struct {
	ID        string   `yaml:"id" json:"id"`
	Paths     []string `yaml:"paths" json:"paths,omitempty"`
	FileTypes []string `yaml:"file_types" json:"file_types,omitempty"`
	Exclude   []string `yaml:"exclude" json:"exclude,omitempty"`
	MaxLines  int      `yaml:"max_lines" json:"max_lines,omitempty"`
	MaxBytes  int      `yaml:"max_bytes" json:"max_bytes,omitempty"`
	Message   string   `yaml:"message" json:"message,omitempty"`
	Severity  Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled  bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type JevQuestion struct {
	Question string  `yaml:"question" json:"question"`
	Weight   float64 `yaml:"weight" json:"weight"`
	Invert   bool    `yaml:"invert" json:"invert,omitempty"`
}

type JevRule struct {
	ID              string        `yaml:"id" json:"id"`
	Paths           []string      `yaml:"paths" json:"paths,omitempty"`
	FileTypes       []string      `yaml:"file_types" json:"file_types,omitempty"`
	Exclude         []string      `yaml:"exclude" json:"exclude,omitempty"`
	WhenChanged     []string      `yaml:"when_changed" json:"when_changed,omitempty"`
	Combine         string        `yaml:"combine" json:"combine,omitempty"`
	RequireFullDiff bool          `yaml:"require_full_diff" json:"require_full_diff,omitempty"`
	Type            string        `yaml:"type" json:"type,omitempty"`
	Instructions    string        `yaml:"instructions" json:"instructions,omitempty"`
	Description     string        `yaml:"description" json:"description,omitempty"`
	Message         string        `yaml:"message" json:"message"`
	FailThreshold   float64       `yaml:"fail_threshold" json:"fail_threshold"`
	WarnThreshold   float64       `yaml:"warn_threshold" json:"warn_threshold"`
	Criteria        interface{}   `yaml:"criteria" json:"criteria,omitempty"`
	FailChoices     []string      `yaml:"fail_choices" json:"fail_choices,omitempty"`
	FailScore       *float64      `yaml:"fail_score" json:"fail_score,omitempty"`
	Questions       []JevQuestion `yaml:"questions" json:"questions,omitempty"`
	Disabled        bool          `yaml:"disabled" json:"disabled,omitempty"`
}

func (r JevRule) MultiQuestion() bool {
	return len(r.Questions) > 0
}

type JevConfig struct {
	Provider          string    `yaml:"provider" json:"provider,omitempty"`
	BaseURL           string    `yaml:"base_url" json:"base_url,omitempty"`
	Model             string    `yaml:"model" json:"model,omitempty"`
	APIKeyEnv         string    `yaml:"api_key_env" json:"api_key_env,omitempty"`
	ZeroDataRetention bool      `yaml:"zero_data_retention" json:"zero_data_retention,omitempty"`
	Rules             []JevRule `yaml:"rules" json:"rules"`
}

type VisualMapping struct {
	Files []string `yaml:"files" json:"files"`
	IDs   []string `yaml:"ids" json:"ids,omitempty"`
	Paths []string `yaml:"paths" json:"paths,omitempty"`
}

type VisualConfig struct {
	UIGlobs []string        `yaml:"ui_globs" json:"ui_globs,omitempty"`
	Stories []VisualMapping `yaml:"stories" json:"stories,omitempty"`
}

type File struct {
	License   LicensePolicy   `yaml:"license" json:"license,omitempty"`
	Version   int             `yaml:"version" json:"version"`
	Presets   []string        `yaml:"presets" json:"presets,omitempty"`
	Disable   []string        `yaml:"disable" json:"disable,omitempty"`
	FileTypes []string        `yaml:"file_types" json:"file_types,omitempty"`
	Ignore    []string        `yaml:"ignore" json:"ignore,omitempty"`
	Forbidden []ForbiddenRule `yaml:"forbidden" json:"forbidden,omitempty"`
	Layers    []LayerRule     `yaml:"layers" json:"layers,omitempty"`
	Tokens    []TokenRule     `yaml:"tokens" json:"tokens,omitempty"`
	Pairs     []PairRule      `yaml:"pairs" json:"pairs,omitempty"`
	Limits    []LimitRule     `yaml:"limits" json:"limits,omitempty"`
	Jev       JevConfig       `yaml:"jev" json:"jev"`
	JevRules  []JevRule       `yaml:"jev_rules" json:"jev_rules,omitempty"`
	Visual    VisualConfig    `yaml:"visual_diff" json:"visual_diff"`
	TestCheck TestCheck       `yaml:"test_check" json:"test_check,omitempty"`
}

var DefaultPaths = []string{
	".ci-kit.yml",
	".ci-kit.yaml",
	".github/jev-lint.yml",
	".github/jev-lint.yaml",
	".github/repo-rules.yml",
	".github/repo-rules.yaml",
	"jev-lint.yml",
}

func Load(cwd, explicit string) (File, string, error) {
	raw, path, err := readConfig(cwd, explicit)
	if err != nil {
		return File{}, "", err
	}
	if path == "" {
		return Default(), "", nil
	}
	cfg, err := Parse(raw)
	return cfg, path, err
}

func readConfig(cwd, explicit string) ([]byte, string, error) {
	candidates := DefaultPaths
	if explicit != "" {
		candidates = []string{explicit}
	}
	for _, candidate := range candidates {
		path := candidate
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		raw, err := os.ReadFile(path)
		if err == nil {
			return raw, candidate, nil
		}
		if explicit != "" {
			return nil, "", fmt.Errorf("config not found: %s", explicit)
		}
		if !os.IsNotExist(err) {
			return nil, "", err
		}
	}
	return nil, "", nil
}

func MustLoad(cwd, explicit string) (File, string, error) {
	cfg, path, err := Load(cwd, explicit)
	if err != nil {
		return File{}, "", err
	}
	if path == "" && explicit == "" {
		return cfg, "", nil
	}
	return cfg, path, nil
}

func Parse(raw []byte) (File, error) {
	// Normalize both generations of the config before applying preset overrides.
	var doc struct {
		File          `yaml:",inline"`
		Targets       map[string]lintTarget `yaml:"targets"`
		Decision      *JevConfig            `yaml:"decision"`
		DecisionRules []JevRule             `yaml:"decision_rules"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return File{}, fmt.Errorf("invalid YAML: %w", err)
	}
	cfg := doc.File
	section := "jev"
	if doc.Decision != nil || doc.DecisionRules != nil {
		section = "decision"
	}
	if doc.Decision != nil {
		if cfg.Jev.Provider != "" || cfg.Jev.BaseURL != "" || cfg.Jev.Model != "" || cfg.Jev.APIKeyEnv != "" || cfg.Jev.ZeroDataRetention || cfg.Jev.Rules != nil {
			return File{}, fmt.Errorf("choose one provider block: decision or jev")
		}
		cfg.Jev = *doc.Decision
	}
	cfg.Jev.Rules = append(cfg.Jev.Rules, doc.DecisionRules...)
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if cfg.Version != 1 {
		return File{}, fmt.Errorf("unsupported config version %d", cfg.Version)
	}
	if len(cfg.JevRules) > 0 {
		cfg.Jev.Rules = append(cfg.Jev.Rules, cfg.JevRules...)
		cfg.JevRules = nil
	}
	if err := applyPresets(&cfg); err != nil {
		return File{}, err
	}
	if err := normalizeDecisionRules(section, cfg.Jev.Rules); err != nil {
		return File{}, err
	}
	cfg.Jev.Rules = dropDisabledJev(cfg.Jev.Rules, disableSet(cfg.Disable))
	cfg.Forbidden = dropDisabledForbidden(cfg.Forbidden, disableSet(cfg.Disable))
	cfg.Layers = dropDisabledLayers(cfg.Layers, disableSet(cfg.Disable))
	cfg.Tokens = dropDisabledTokens(cfg.Tokens, disableSet(cfg.Disable))
	cfg.Pairs = dropDisabledPairs(cfg.Pairs, disableSet(cfg.Disable))
	cfg.Limits = dropDisabledLimits(cfg.Limits, disableSet(cfg.Disable))
	if err := configureTargets(&cfg, doc.Targets); err != nil {
		return File{}, err
	}
	for i, rule := range cfg.Forbidden {
		if rule.Pattern == "" || rule.Message == "" {
			return File{}, fmt.Errorf("forbidden[%d] needs pattern and message", i)
		}
	}
	for i, story := range cfg.Visual.Stories {
		for j, p := range story.Paths {
			if err := ValidateRelativeURLPath(p); err != nil {
				return File{}, fmt.Errorf("visual_diff.stories[%d].paths[%d] %q: %w", i, j, p, err)
			}
		}
	}
	if cfg.Jev.Provider != "" {
		switch strings.ToLower(cfg.Jev.Provider) {
		case "typesafe", "vercel", "custom", "openai", "anthropic":
			cfg.Jev.Provider = strings.ToLower(cfg.Jev.Provider)
		default:
			return File{}, fmt.Errorf("%s.provider must be typesafe, vercel, openai, anthropic, or custom", section)
		}
	}
	if trimmed := strings.TrimSpace(cfg.Jev.BaseURL); trimmed != "" {
		canonical := strings.TrimRight(strings.ToLower(trimmed), "/")
		if canonical != "https://api.typesafe.ai" {
			return File{}, fmt.Errorf("%s.base_url is not allowed in repository config; use --base-url or JEV_BASE_URL instead", section)
		}
	}
	return cfg, nil
}

// ValidateRelativeURLPath ensures raw is a non-empty relative URL path without
// a URL scheme, host, scheme-relative prefix, backslashes, or leading/trailing whitespace.
func ValidateRelativeURLPath(raw string) error {
	if raw == "" {
		return fmt.Errorf("must be a non-empty relative URL path")
	}
	if strings.TrimSpace(raw) != raw {
		return fmt.Errorf("must not have leading or trailing whitespace")
	}
	if strings.Contains(raw, "\\") {
		return fmt.Errorf("must not contain backslashes")
	}
	if strings.HasPrefix(raw, "//") {
		return fmt.Errorf("must not start with //")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL path: %w", err)
	}
	if u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.User != nil {
		return fmt.Errorf("must be a relative URL path without a scheme or host")
	}
	return nil
}

func normalizeDecisionRules(section string, rules []JevRule) error {
	seen := map[string]int{}
	for i := range rules {
		rule := &rules[i]
		if rule.ID == "" {
			return fmt.Errorf("%s.rules[%d].id is required", section, i)
		}
		if prev, ok := seen[rule.ID]; ok {
			return fmt.Errorf("duplicate %s rule id %q (indexes %d and %d)", section, rule.ID, prev, i)
		}
		seen[rule.ID] = i
		if rule.Disabled {
			continue
		}
		if rule.Combine != "" && (rule.Combine != "all" || !rule.MultiQuestion()) {
			return fmt.Errorf("%s.rules[%d].combine must be all with a list of questions", section, i)
		}
		if rule.MultiQuestion() {
			if rule.Type != "" && rule.Type != "noul" && rule.Type != "boolean" {
				return fmt.Errorf("%s.rules[%d] multi-question rules must use noul/boolean questions", section, i)
			}
			rule.Type = "noul"
			var total float64
			for qi, q := range rule.Questions {
				if strings.TrimSpace(q.Question) == "" {
					return fmt.Errorf("%s.rules[%d].questions[%d].question is required", section, i, qi)
				}
				if rule.Combine == "all" && q.Weight != 0 && q.Weight != 1 {
					return fmt.Errorf("%s.rules[%d] cannot weight individual questions with combine: all", section, i)
				}
				if q.Weight < 0 || math.IsNaN(q.Weight) || math.IsInf(q.Weight, 0) {
					return fmt.Errorf("%s.rules[%d].questions[%d].weight must be > 0", section, i, qi)
				}
				if q.Weight == 0 {
					rule.Questions[qi].Weight = 1
				}
				total += rule.Questions[qi].Weight
				if math.IsInf(total, 0) {
					return fmt.Errorf("%s.rules[%d] question weights overflow", section, i)
				}
			}
			if rule.Message == "" {
				if rule.Description != "" {
					rule.Message = rule.Description
				} else {
					rule.Message = rule.Questions[0].Question
				}
			}
		} else {
			if rule.Type == "" || rule.Type == "boolean" {
				rule.Type = "noul"
			}
			if rule.Type != "noul" && rule.Type != "choice" && rule.Type != "score" {
				return fmt.Errorf("%s.rules[%d].type must be noul, choice, or score", section, i)
			}
			if strings.TrimSpace(rule.Instructions) == "" {
				return fmt.Errorf("%s.rules[%d].instructions is required", section, i)
			}
			if rule.Message == "" {
				if rule.Description != "" {
					rule.Message = rule.Description
				} else {
					rule.Message = rule.Instructions
				}
			}
			if rule.Type == "choice" && len(rule.FailChoices) == 0 {
				return fmt.Errorf("%s.rules[%d] choice rules need fail_choices", section, i)
			}
			if rule.Type == "score" && rule.FailScore == nil {
				return fmt.Errorf("%s.rules[%d] score rules need fail_score", section, i)
			}
		}
		if rule.FailThreshold == 0 {
			rule.FailThreshold = 0.85
		}
		if rule.WarnThreshold == 0 {
			rule.WarnThreshold = 0.65
		}
		if !(rule.WarnThreshold > 0 && rule.FailThreshold > 0 && rule.WarnThreshold <= 1 && rule.FailThreshold <= 1) {
			return fmt.Errorf("%s.rules[%d] thresholds must be between 0 and 1", section, i)
		}
		if rule.WarnThreshold > rule.FailThreshold {
			return fmt.Errorf("%s.rules[%d].warn_threshold cannot exceed fail_threshold", section, i)
		}
	}
	return nil
}

func Default() File {
	return File{
		Version: 1,
		Jev: JevConfig{
			Model: "jev-latest",
		},
	}
}

func DefaultYAML() string {
	return ScaffoldYAML([]string{"security"})
}

func ScaffoldYAML(presets []string) string {
	if len(presets) == 0 {
		presets = []string{"security"}
	}
	var b strings.Builder
	b.WriteString("# yaml-language-server: $schema=" + SchemaURL + "\n")
	b.WriteString("version: 1\n\n")
	b.WriteString("# Run ci-kit lint --offline --explain to see which rules apply.\n")
	b.WriteString("# Override a rule by id or disable it with disable: [rule-id].\n")
	b.WriteString("# ignore: [node_modules, dist, \"**/*.generated.go\"]\n")
	b.WriteString("presets:\n")
	for _, name := range presets {
		b.WriteString("  - ")
		b.WriteString(name)
		b.WriteString("\n")
	}
	return b.String()
}

func disableSet(ids []string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}

func dropDisabledJev(rules []JevRule, disabled map[string]struct{}) []JevRule {
	var out []JevRule
	for _, rule := range rules {
		if rule.Disabled {
			continue
		}
		if _, ok := disabled[rule.ID]; ok {
			continue
		}
		out = append(out, rule)
	}
	return out
}

func dropDisabledForbidden(rules []ForbiddenRule, disabled map[string]struct{}) []ForbiddenRule {
	var out []ForbiddenRule
	for _, rule := range rules {
		if rule.Disabled {
			continue
		}
		if _, ok := disabled[rule.ID]; ok {
			continue
		}
		out = append(out, rule)
	}
	return out
}

func dropDisabledLayers(rules []LayerRule, disabled map[string]struct{}) []LayerRule {
	var out []LayerRule
	for _, rule := range rules {
		if rule.Disabled {
			continue
		}
		if _, ok := disabled[rule.Name]; ok {
			continue
		}
		out = append(out, rule)
	}
	return out
}

func dropDisabledTokens(rules []TokenRule, disabled map[string]struct{}) []TokenRule {
	var out []TokenRule
	for _, rule := range rules {
		if rule.Disabled {
			continue
		}
		if _, ok := disabled[rule.ID]; ok {
			continue
		}
		out = append(out, rule)
	}
	return out
}

func dropDisabledPairs(rules []PairRule, disabled map[string]struct{}) []PairRule {
	var out []PairRule
	for _, rule := range rules {
		if rule.Disabled {
			continue
		}
		if _, ok := disabled[rule.ID]; ok {
			continue
		}
		out = append(out, rule)
	}
	return out
}

func dropDisabledLimits(rules []LimitRule, disabled map[string]struct{}) []LimitRule {
	var out []LimitRule
	for _, rule := range rules {
		if rule.Disabled {
			continue
		}
		if _, ok := disabled[rule.ID]; ok {
			continue
		}
		out = append(out, rule)
	}
	return out
}
