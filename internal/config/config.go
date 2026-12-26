package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	DefaultFailThreshold = 0.85
	DefaultWarnThreshold = 0.65
)

type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

type ForbiddenRule struct {
	ID       string   `yaml:"id" json:"id"`
	Pattern  string   `yaml:"pattern" json:"pattern"`
	Flags    string   `yaml:"flags" json:"flags,omitempty"`
	Message  string   `yaml:"message" json:"message"`
	Paths    []string `yaml:"paths" json:"paths,omitempty"`
	Exclude  []string `yaml:"exclude" json:"exclude,omitempty"`
	Severity Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type LayerRule struct {
	Name         string   `yaml:"name" json:"name"`
	Paths        []string `yaml:"paths" json:"paths"`
	CannotImport []string `yaml:"cannot_import" json:"cannot_import"`
	Message      string   `yaml:"message" json:"message,omitempty"`
	Severity     Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled     bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type TokenRule struct {
	ID          string   `yaml:"id" json:"id"`
	Pattern     string   `yaml:"pattern" json:"pattern"`
	Flags       string   `yaml:"flags" json:"flags,omitempty"`
	Replacement string   `yaml:"replacement" json:"replacement,omitempty"`
	Message     string   `yaml:"message" json:"message,omitempty"`
	Paths       []string `yaml:"paths" json:"paths,omitempty"`
	Severity    Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled    bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type PairRule struct {
	ID             string   `yaml:"id" json:"id"`
	WhenChanged    []string `yaml:"when_changed" json:"when_changed"`
	RequireChanged []string `yaml:"require_changed" json:"require_changed"`
	Message        string   `yaml:"message" json:"message"`
	Severity       Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled       bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type LimitRule struct {
	ID       string   `yaml:"id" json:"id"`
	Paths    []string `yaml:"paths" json:"paths,omitempty"`
	MaxLines int      `yaml:"max_lines" json:"max_lines,omitempty"`
	MaxBytes int      `yaml:"max_bytes" json:"max_bytes,omitempty"`
	Message  string   `yaml:"message" json:"message,omitempty"`
	Severity Severity `yaml:"severity" json:"severity,omitempty"`
	Disabled bool     `yaml:"disabled" json:"disabled,omitempty"`
}

type JevQuestion struct {
	Question string  `yaml:"question" json:"question"`
	Weight   float64 `yaml:"weight" json:"weight"`
	Invert   bool    `yaml:"invert" json:"invert,omitempty"`
}

type JevRule struct {
	ID            string        `yaml:"id" json:"id"`
	Type          string        `yaml:"type" json:"type,omitempty"`
	Instructions  string        `yaml:"instructions" json:"instructions,omitempty"`
	Description   string        `yaml:"description" json:"description,omitempty"`
	Message       string        `yaml:"message" json:"message"`
	FailThreshold *float64      `yaml:"fail_threshold" json:"fail_threshold"`
	WarnThreshold *float64      `yaml:"warn_threshold" json:"warn_threshold"`
	Criteria      interface{}   `yaml:"criteria" json:"criteria,omitempty"`
	FailChoices   []string      `yaml:"fail_choices" json:"fail_choices,omitempty"`
	FailScore     *float64      `yaml:"fail_score" json:"fail_score,omitempty"`
	Questions     []JevQuestion `yaml:"questions" json:"questions,omitempty"`
	Disabled      bool          `yaml:"disabled" json:"disabled,omitempty"`
}

func (r JevRule) MultiQuestion() bool {
	return len(r.Questions) > 0
}

func (r JevRule) EffectiveFailThreshold() float64 {
	if r.FailThreshold == nil {
		return DefaultFailThreshold
	}
	return *r.FailThreshold
}

func (r JevRule) EffectiveWarnThreshold() float64 {
	if r.WarnThreshold == nil {
		return DefaultWarnThreshold
	}
	return *r.WarnThreshold
}

func floatPtr(v float64) *float64 {
	return &v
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
	Version   int             `yaml:"version" json:"version"`
	Presets   []string        `yaml:"presets" json:"presets,omitempty"`
	Disable   []string        `yaml:"disable" json:"disable,omitempty"`
	Forbidden []ForbiddenRule `yaml:"forbidden" json:"forbidden,omitempty"`
	Layers    []LayerRule     `yaml:"layers" json:"layers,omitempty"`
	Tokens    []TokenRule     `yaml:"tokens" json:"tokens,omitempty"`
	Pairs     []PairRule      `yaml:"pairs" json:"pairs,omitempty"`
	Limits    []LimitRule     `yaml:"limits" json:"limits,omitempty"`
	Jev       JevConfig       `yaml:"jev" json:"jev"`
	JevRules  []JevRule       `yaml:"jev_rules" json:"jev_rules,omitempty"`
	Visual    VisualConfig    `yaml:"visual_diff" json:"visual_diff"`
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
	if explicit != "" {
		path := explicit
		if !filepath.IsAbs(path) {
			path = filepath.Join(cwd, explicit)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return File{}, "", fmt.Errorf("config not found: %s", explicit)
		}
		cfg, err := Parse(raw)
		return cfg, explicit, err
	}
	for _, candidate := range DefaultPaths {
		path := filepath.Join(cwd, candidate)
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		cfg, err := Parse(raw)
		return cfg, candidate, err
	}
	return Default(), "", nil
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
		Decision      *JevConfig `yaml:"decision"`
		DecisionRules []JevRule  `yaml:"decision_rules"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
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
	if err := validateDeterministicIDsAndSeverities(cfg); err != nil {
		return File{}, err
	}
	disabled := disableSet(cfg.Disable)
	cfg.Jev.Rules = dropDisabledJev(cfg.Jev.Rules, disabled)
	cfg.Forbidden = dropDisabledForbidden(cfg.Forbidden, disabled)
	cfg.Layers = dropDisabledLayers(cfg.Layers, disabled)
	cfg.Tokens = dropDisabledTokens(cfg.Tokens, disabled)
	cfg.Pairs = dropDisabledPairs(cfg.Pairs, disabled)
	cfg.Limits = dropDisabledLimits(cfg.Limits, disabled)
	if err := validateDeterministicRules(cfg); err != nil {
		return File{}, err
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

// CompileRegex validates RE2 flags (i, m, s, U) and compiles pattern.
func CompileRegex(pattern, flags string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, fmt.Errorf("regex pattern is required")
	}
	var b strings.Builder
	seen := map[rune]bool{}
	for _, r := range flags {
		switch r {
		case 'i', 'm', 's', 'U':
			if !seen[r] {
				seen[r] = true
				b.WriteRune(r)
			}
		default:
			return nil, fmt.Errorf("unsupported regex flag %q in %q (supported: i, m, s, U)", string(r), flags)
		}
	}
	expr := pattern
	if b.Len() > 0 {
		expr = "(?" + b.String() + ")" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("invalid regular expression /%s/: %w", pattern, err)
	}
	return re, nil
}

func validateSeverity(sev Severity) error {
	switch sev {
	case "", SeverityError, SeverityWarning:
		return nil
	default:
		return fmt.Errorf("invalid severity %q (must be %q or %q)", sev, SeverityError, SeverityWarning)
	}
}

func validateNonEmptyList(items []string, field string) error {
	if len(items) == 0 {
		return fmt.Errorf("%s is required", field)
	}
	for i, item := range items {
		if strings.TrimSpace(item) == "" {
			return fmt.Errorf("%s[%d] must be non-empty", field, i)
		}
	}
	return nil
}

func validateDeterministicIDsAndSeverities(cfg File) error {
	seenForbidden := map[string]int{}
	for i, rule := range cfg.Forbidden {
		if err := validateSeverity(rule.Severity); err != nil {
			return fmt.Errorf("forbidden[%d]: %w", i, err)
		}
		if rule.ID != "" {
			if prev, ok := seenForbidden[rule.ID]; ok {
				return fmt.Errorf("duplicate forbidden rule id %q (indexes %d and %d)", rule.ID, prev, i)
			}
			seenForbidden[rule.ID] = i
		}
	}
	seenLayers := map[string]int{}
	for i, rule := range cfg.Layers {
		if err := validateSeverity(rule.Severity); err != nil {
			return fmt.Errorf("layers[%d]: %w", i, err)
		}
		if strings.TrimSpace(rule.Name) == "" {
			return fmt.Errorf("layers[%d].name is required", i)
		}
		if prev, ok := seenLayers[rule.Name]; ok {
			return fmt.Errorf("duplicate layer rule name %q (indexes %d and %d)", rule.Name, prev, i)
		}
		seenLayers[rule.Name] = i
	}
	seenTokens := map[string]int{}
	for i, rule := range cfg.Tokens {
		if err := validateSeverity(rule.Severity); err != nil {
			return fmt.Errorf("tokens[%d]: %w", i, err)
		}
		if rule.ID != "" {
			if prev, ok := seenTokens[rule.ID]; ok {
				return fmt.Errorf("duplicate token rule id %q (indexes %d and %d)", rule.ID, prev, i)
			}
			seenTokens[rule.ID] = i
		}
	}
	seenPairs := map[string]int{}
	for i, rule := range cfg.Pairs {
		if err := validateSeverity(rule.Severity); err != nil {
			return fmt.Errorf("pairs[%d]: %w", i, err)
		}
		if rule.ID != "" {
			if prev, ok := seenPairs[rule.ID]; ok {
				return fmt.Errorf("duplicate pair rule id %q (indexes %d and %d)", rule.ID, prev, i)
			}
			seenPairs[rule.ID] = i
		}
	}
	seenLimits := map[string]int{}
	for i, rule := range cfg.Limits {
		if err := validateSeverity(rule.Severity); err != nil {
			return fmt.Errorf("limits[%d]: %w", i, err)
		}
		if rule.ID != "" {
			if prev, ok := seenLimits[rule.ID]; ok {
				return fmt.Errorf("duplicate limit rule id %q (indexes %d and %d)", rule.ID, prev, i)
			}
			seenLimits[rule.ID] = i
		}
	}
	return nil
}

func validateDeterministicRules(cfg File) error {
	for i, rule := range cfg.Forbidden {
		if rule.Pattern == "" || rule.Message == "" {
			return fmt.Errorf("forbidden[%d] needs pattern and message", i)
		}
		if _, err := CompileRegex(rule.Pattern, rule.Flags); err != nil {
			return fmt.Errorf("forbidden[%d]: %w", i, err)
		}
	}
	for i, rule := range cfg.Layers {
		if strings.TrimSpace(rule.Name) == "" {
			return fmt.Errorf("layers[%d].name is required", i)
		}
		if err := validateNonEmptyList(rule.Paths, fmt.Sprintf("layers[%d].paths", i)); err != nil {
			return err
		}
		if err := validateNonEmptyList(rule.CannotImport, fmt.Sprintf("layers[%d].cannot_import", i)); err != nil {
			return err
		}
	}
	for i, rule := range cfg.Tokens {
		if rule.Pattern == "" {
			return fmt.Errorf("tokens[%d].pattern is required", i)
		}
		if _, err := CompileRegex(rule.Pattern, rule.Flags); err != nil {
			return fmt.Errorf("tokens[%d]: %w", i, err)
		}
	}
	for i, rule := range cfg.Pairs {
		if err := validateNonEmptyList(rule.WhenChanged, fmt.Sprintf("pairs[%d].when_changed", i)); err != nil {
			return err
		}
		if err := validateNonEmptyList(rule.RequireChanged, fmt.Sprintf("pairs[%d].require_changed", i)); err != nil {
			return err
		}
		if strings.TrimSpace(rule.Message) == "" {
			return fmt.Errorf("pairs[%d].message is required", i)
		}
	}
	for i, rule := range cfg.Limits {
		if rule.MaxLines < 0 {
			return fmt.Errorf("limits[%d].max_lines must be >= 0", i)
		}
		if rule.MaxBytes < 0 {
			return fmt.Errorf("limits[%d].max_bytes must be >= 0", i)
		}
		if rule.MaxLines == 0 && rule.MaxBytes == 0 {
			return fmt.Errorf("limits[%d] needs max_lines or max_bytes > 0", i)
		}
	}
	return nil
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
		if rule.FailThreshold == nil {
			rule.FailThreshold = floatPtr(DefaultFailThreshold)
		}
		if rule.WarnThreshold == nil {
			rule.WarnThreshold = floatPtr(DefaultWarnThreshold)
		}
		failT := *rule.FailThreshold
		warnT := *rule.WarnThreshold
		if math.IsNaN(failT) || math.IsInf(failT, 0) || failT < 0 || failT > 1 {
			return fmt.Errorf("%s.rules[%d].fail_threshold must be between 0 and 1", section, i)
		}
		if math.IsNaN(warnT) || math.IsInf(warnT, 0) || warnT < 0 || warnT > 1 {
			return fmt.Errorf("%s.rules[%d].warn_threshold must be between 0 and 1", section, i)
		}
		if warnT > failT {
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
	b.WriteString("version: 1\n\n")
	b.WriteString("# Built-in presets combine local checks with optional decision rules.\n")
	b.WriteString("# Override a preset rule by repeating its id, or drop it with disable: [id] / disabled: true.\n")
	b.WriteString("presets:\n")
	for _, name := range presets {
		b.WriteString("  - ")
		b.WriteString(name)
		b.WriteString("\n")
	}
	b.WriteString(`
# Run ci-kit lint --offline --explain to inspect coverage without sending a diff.
# With a matching key, decision rules send changed lines to the selected provider.
# provider: typesafe | vercel | openai | anthropic | custom
decision:
  # provider: vercel
  # zero_data_retention: true
  rules:
    - id: swallowed-errors
      type: boolean
      instructions: Does this change swallow errors silently?
      message: This change appears to swallow errors silently.
      fail_threshold: 0.85
      warn_threshold: 0.65

visual_diff:
  ui_globs:
    - "**/*.tsx"
    - "**/*.jsx"
    - "**/*.vue"
    - "**/*.svelte"
    - "**/*.css"
    - "**/*.scss"
`)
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
