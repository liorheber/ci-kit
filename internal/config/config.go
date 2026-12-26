package config

import (
	"fmt"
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
	ID       string   `yaml:"id" json:"id"`
	Pattern  string   `yaml:"pattern" json:"pattern"`
	Flags    string   `yaml:"flags" json:"flags,omitempty"`
	Message  string   `yaml:"message" json:"message"`
	Paths    []string `yaml:"paths" json:"paths,omitempty"`
	Exclude  []string `yaml:"exclude" json:"exclude,omitempty"`
	Severity Severity `yaml:"severity" json:"severity,omitempty"`
}

type LayerRule struct {
	Name         string   `yaml:"name" json:"name"`
	Paths        []string `yaml:"paths" json:"paths"`
	CannotImport []string `yaml:"cannot_import" json:"cannot_import"`
	Message      string   `yaml:"message" json:"message,omitempty"`
	Severity     Severity `yaml:"severity" json:"severity,omitempty"`
}

type TokenRule struct {
	ID          string   `yaml:"id" json:"id"`
	Pattern     string   `yaml:"pattern" json:"pattern"`
	Flags       string   `yaml:"flags" json:"flags,omitempty"`
	Replacement string   `yaml:"replacement" json:"replacement,omitempty"`
	Message     string   `yaml:"message" json:"message,omitempty"`
	Paths       []string `yaml:"paths" json:"paths,omitempty"`
	Severity    Severity `yaml:"severity" json:"severity,omitempty"`
}

type PairRule struct {
	ID             string   `yaml:"id" json:"id"`
	WhenChanged    []string `yaml:"when_changed" json:"when_changed"`
	RequireChanged []string `yaml:"require_changed" json:"require_changed"`
	Message        string   `yaml:"message" json:"message"`
	Severity       Severity `yaml:"severity" json:"severity,omitempty"`
}

type LimitRule struct {
	ID       string   `yaml:"id" json:"id"`
	Paths    []string `yaml:"paths" json:"paths,omitempty"`
	MaxLines int      `yaml:"max_lines" json:"max_lines,omitempty"`
	MaxBytes int      `yaml:"max_bytes" json:"max_bytes,omitempty"`
	Message  string   `yaml:"message" json:"message,omitempty"`
	Severity Severity `yaml:"severity" json:"severity,omitempty"`
}

type JevRule struct {
	ID            string      `yaml:"id" json:"id"`
	Type          string      `yaml:"type" json:"type"`
	Instructions  string      `yaml:"instructions" json:"instructions"`
	Message       string      `yaml:"message" json:"message"`
	FailThreshold float64     `yaml:"fail_threshold" json:"fail_threshold"`
	WarnThreshold float64     `yaml:"warn_threshold" json:"warn_threshold"`
	Criteria      interface{} `yaml:"criteria" json:"criteria,omitempty"`
	FailChoices   []string    `yaml:"fail_choices" json:"fail_choices,omitempty"`
	FailScore     *float64    `yaml:"fail_score" json:"fail_score,omitempty"`
}

type JevConfig struct {
	BaseURL string    `yaml:"base_url" json:"base_url"`
	Model   string    `yaml:"model" json:"model"`
	Rules   []JevRule `yaml:"rules" json:"rules"`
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
	Forbidden []ForbiddenRule `yaml:"forbidden" json:"forbidden,omitempty"`
	Layers    []LayerRule     `yaml:"layers" json:"layers,omitempty"`
	Tokens    []TokenRule     `yaml:"tokens" json:"tokens,omitempty"`
	Pairs     []PairRule      `yaml:"pairs" json:"pairs,omitempty"`
	Limits    []LimitRule     `yaml:"limits" json:"limits,omitempty"`
	Jev       JevConfig       `yaml:"jev" json:"jev"`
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
	var cfg File
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return File{}, fmt.Errorf("invalid YAML: %w", err)
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if cfg.Version != 1 {
		return File{}, fmt.Errorf("unsupported config version %d", cfg.Version)
	}
	if cfg.Jev.BaseURL == "" {
		cfg.Jev.BaseURL = "https://api.typesafe.ai"
	}
	if cfg.Jev.Model == "" {
		cfg.Jev.Model = "jev-latest"
	}
	for i := range cfg.Jev.Rules {
		rule := &cfg.Jev.Rules[i]
		if rule.Type == "" {
			rule.Type = "noul"
		}
		if rule.Type != "noul" && rule.Type != "choice" && rule.Type != "score" {
			return File{}, fmt.Errorf("jev.rules[%d].type must be noul, choice, or score", i)
		}
		if rule.ID == "" {
			return File{}, fmt.Errorf("jev.rules[%d].id is required", i)
		}
		if rule.Instructions == "" {
			return File{}, fmt.Errorf("jev.rules[%d].instructions is required", i)
		}
		if rule.Message == "" {
			rule.Message = rule.Instructions
		}
		if rule.FailThreshold == 0 {
			rule.FailThreshold = 0.85
		}
		if rule.WarnThreshold == 0 {
			rule.WarnThreshold = 0.65
		}
		if rule.WarnThreshold > rule.FailThreshold {
			return File{}, fmt.Errorf("jev.rules[%d].warn_threshold cannot exceed fail_threshold", i)
		}
		if rule.Type == "choice" && len(rule.FailChoices) == 0 {
			return File{}, fmt.Errorf("jev.rules[%d] choice rules need fail_choices", i)
		}
		if rule.Type == "score" && rule.FailScore == nil {
			return File{}, fmt.Errorf("jev.rules[%d] score rules need fail_score", i)
		}
	}
	for i, rule := range cfg.Forbidden {
		if rule.Pattern == "" || rule.Message == "" {
			return File{}, fmt.Errorf("forbidden[%d] needs pattern and message", i)
		}
	}
	return cfg, nil
}

func Default() File {
	return File{
		Version: 1,
		Jev: JevConfig{
			BaseURL: "https://api.typesafe.ai",
			Model:   "jev-latest",
		},
	}
}

func DefaultYAML() string {
	return strings.TrimSpace(`
version: 1

# Deterministic rules run first. They cost nothing and only inspect changed lines.
forbidden:
  - id: no-moment
    pattern: "from ['\"]moment['\"]"
    message: Use a maintained date library instead of moment.
    paths: ["**/*.{ts,tsx,js,jsx}"]

layers:
  - name: ui
    paths: ["src/ui/**", "ui/**"]
    cannot_import: ["src/db/**", "db/**"]
    message: UI modules cannot import the database layer.

pairs:
  - id: schema-docs
    when_changed: ["**/*.sql", "**/schema.*", "**/openapi.*"]
    require_changed: ["**/*_test.go", "**/*.test.*", "docs/**", "**/*.md"]
    message: Schema or API changes should include tests or docs.

limits:
  - id: max-file-lines
    max_lines: 800
    paths: ["**/*.{go,ts,tsx,js,jsx}"]
    severity: warning
    message: Changed file exceeds the line-count guard.

# Optional System One decision-model rules. Skipped cleanly when no API key is set.
jev:
  base_url: https://api.typesafe.ai
  model: jev-latest
  rules:
    - id: swallowed-errors
      type: noul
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
`) + "\n"
}
