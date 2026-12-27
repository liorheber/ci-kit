package config

import (
	"fmt"
	"strings"
)

type Preset struct {
	Name      string
	Forbidden []ForbiddenRule
	Layers    []LayerRule
	Tokens    []TokenRule
	Pairs     []PairRule
	Limits    []LimitRule
	Jev       []JevRule
}

func KnownPresets() []string {
	return []string{"go", "typescript", "security", "migrations", "ci-workflows"}
}

func LookupPreset(name string) (Preset, bool) {
	p, ok := builtinPresets[strings.ToLower(strings.TrimSpace(name))]
	return p, ok
}

func applyPresets(cfg *File) error {
	if len(cfg.Presets) == 0 {
		return nil
	}
	userForbidden := indexForbidden(cfg.Forbidden)
	userLayers := indexLayers(cfg.Layers)
	userTokens := indexTokens(cfg.Tokens)
	userPairs := indexPairs(cfg.Pairs)
	userLimits := indexLimits(cfg.Limits)
	userJev := indexJev(cfg.Jev.Rules)

	var forbidden []ForbiddenRule
	var layers []LayerRule
	var tokens []TokenRule
	var pairs []PairRule
	var limits []LimitRule
	var jev []JevRule
	seen := map[string]struct{}{}

	for _, raw := range cfg.Presets {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		preset, ok := LookupPreset(name)
		if !ok {
			return fmt.Errorf("unknown preset %q; use go, typescript, security, migrations, or ci-workflows", raw)
		}
		for _, rule := range preset.Forbidden {
			if _, override := userForbidden[rule.ID]; override {
				continue
			}
			forbidden = append(forbidden, rule)
		}
		for _, rule := range preset.Layers {
			if _, override := userLayers[rule.Name]; override {
				continue
			}
			layers = append(layers, rule)
		}
		for _, rule := range preset.Tokens {
			if _, override := userTokens[rule.ID]; override {
				continue
			}
			tokens = append(tokens, rule)
		}
		for _, rule := range preset.Pairs {
			if _, override := userPairs[rule.ID]; override {
				continue
			}
			pairs = append(pairs, rule)
		}
		for _, rule := range preset.Limits {
			if _, override := userLimits[rule.ID]; override {
				continue
			}
			limits = append(limits, rule)
		}
		for _, rule := range preset.Jev {
			if _, override := userJev[rule.ID]; override {
				continue
			}
			jev = append(jev, rule)
		}
	}

	cfg.Forbidden = append(forbidden, cfg.Forbidden...)
	cfg.Layers = append(layers, cfg.Layers...)
	cfg.Tokens = append(tokens, cfg.Tokens...)
	cfg.Pairs = append(pairs, cfg.Pairs...)
	cfg.Limits = append(limits, cfg.Limits...)
	cfg.Jev.Rules = append(jev, cfg.Jev.Rules...)
	return nil
}

func indexForbidden(rules []ForbiddenRule) map[string]struct{} {
	out := map[string]struct{}{}
	for _, rule := range rules {
		if rule.ID != "" {
			out[rule.ID] = struct{}{}
		}
	}
	return out
}

func indexLayers(rules []LayerRule) map[string]struct{} {
	out := map[string]struct{}{}
	for _, rule := range rules {
		if rule.Name != "" {
			out[rule.Name] = struct{}{}
		}
	}
	return out
}

func indexTokens(rules []TokenRule) map[string]struct{} {
	out := map[string]struct{}{}
	for _, rule := range rules {
		if rule.ID != "" {
			out[rule.ID] = struct{}{}
		}
	}
	return out
}

func indexPairs(rules []PairRule) map[string]struct{} {
	out := map[string]struct{}{}
	for _, rule := range rules {
		if rule.ID != "" {
			out[rule.ID] = struct{}{}
		}
	}
	return out
}

func indexLimits(rules []LimitRule) map[string]struct{} {
	out := map[string]struct{}{}
	for _, rule := range rules {
		if rule.ID != "" {
			out[rule.ID] = struct{}{}
		}
	}
	return out
}

func indexJev(rules []JevRule) map[string]struct{} {
	out := map[string]struct{}{}
	for _, rule := range rules {
		if rule.ID != "" {
			out[rule.ID] = struct{}{}
		}
	}
	return out
}

const jsAndTS = "**/*.{ts,tsx,js,jsx,mts,cts,mjs,cjs}"

var builtinPresets = map[string]Preset{
	"go": {
		Name: "go",
		Forbidden: []ForbiddenRule{
			{
				ID:      "go-no-ioutil",
				Pattern: `"io/ioutil"`,
				Message: "io/ioutil is deprecated; use io or os.",
				Paths:   []string{"**/*.go"},
				Exclude: []string{"**/*_test.go", "internal/config/presets.go"},
			},
			{
				ID:       "go-panic-library",
				Pattern:  `\bpanic\(`,
				Message:  "Library packages should return errors instead of panicking.",
				Paths:    []string{"internal/**/*.go", "pkg/**/*.go"},
				Exclude:  []string{"**/*_test.go"},
				Severity: SeverityWarning,
			},
		},
		Pairs: []PairRule{
			{
				ID:             "go-tests-with-behavior",
				WhenChanged:    []string{"**/*.go"},
				RequireChanged: []string{"**/*_test.go"},
				Message:        "Go behavior changes should include a *_test.go update.",
				Severity:       SeverityWarning,
			},
		},
		Limits: []LimitRule{
			{
				ID:       "go-max-file-lines",
				MaxLines: 800,
				Paths:    []string{"**/*.go"},
				Severity: SeverityWarning,
				Message:  "Changed Go file exceeds the line-count guard.",
			},
		},
		Jev: []JevRule{
			{
				ID:            "go-swallowed-errors",
				WhenChanged:   []string{"**/*.go"},
				Type:          "noul",
				Instructions:  "Does this Go change ignore, swallow, or blank-assign an error that should be handled or returned?",
				Message:       "This Go change appears to swallow errors.",
				FailThreshold: floatPtr(0.85),
				WarnThreshold: floatPtr(0.65),
			},
			{
				ID:            "go-unsafe-concurrency",
				WhenChanged:   []string{"**/*.go"},
				Description:   "Flag concurrent Go changes that share memory without a clear ownership story.",
				FailThreshold: floatPtr(0.80),
				WarnThreshold: floatPtr(0.55),
				Questions: []JevQuestion{
					{Question: "Does this diff start goroutines or share mutable state across goroutines?", Weight: 0.45},
					{Question: "Does this change lack a mutex, channel handoff, or other synchronization for that shared state?", Weight: 0.40},
					{Question: "Does this PR include a race-oriented test or comment explaining why the shared state is safe?", Weight: 0.15, Invert: true},
				},
			},
		},
	},
	"typescript": {
		Name: "typescript",
		Forbidden: []ForbiddenRule{
			{
				ID:      "ts-no-moment",
				Pattern: `from ['"]moment['"]`,
				Message: "Use a maintained date library instead of moment.",
				Paths:   []string{jsAndTS},
			},
			{
				ID:       "ts-no-debugger",
				Pattern:  `\bdebugger\b`,
				Message:  "Remove debugger statements before merging.",
				Paths:    []string{jsAndTS},
				Severity: SeverityError,
			},
		},
		Limits: []LimitRule{
			{
				ID:       "ts-max-file-lines",
				MaxLines: 800,
				Paths:    []string{jsAndTS},
				Severity: SeverityWarning,
				Message:  "Changed TypeScript or JavaScript file exceeds the line-count guard.",
			},
		},
		Jev: []JevRule{
			{
				ID:            "ts-untyped-escape",
				WhenChanged:   []string{jsAndTS},
				Type:          "noul",
				Instructions:  "Does this change introduce an any, ts-ignore, or other type-system escape that hides a real contract?",
				Message:       "This change appears to bypass TypeScript's type checker.",
				FailThreshold: floatPtr(0.85),
				WarnThreshold: floatPtr(0.65),
			},
		},
	},
	"security": {
		Name: "security",
		Forbidden: []ForbiddenRule{
			{
				ID:      "sec-private-key",
				Pattern: `BEGIN (RSA |OPENSSH |EC |DSA )?PRIVATE KEY`,
				Message: "Do not commit private keys.",
				Exclude: []string{"**/*_test.go", "**/testdata/**", "**/*.md"},
			},
			{
				ID:      "sec-aws-access-key",
				Pattern: `AKIA[0-9A-Z]{16}`,
				Message: "Do not commit AWS access key IDs.",
				Exclude: []string{"**/*_test.go", "**/testdata/**", "**/*.md"},
			},
			{
				ID:      "sec-hardcoded-secret",
				Pattern: `(?i)(api[_-]?key|secret|token|password)\s*[:=]\s*['"][A-Za-z0-9_\-]{20,}['"]`,
				Message: "Do not commit hardcoded secrets; load them from the environment or a secret store.",
				Exclude: []string{"**/*_test.go", "**/testdata/**", "**/*.md"},
			},
		},
		Jev: []JevRule{
			{
				ID:            "sec-authz-bypass",
				Type:          "noul",
				Instructions:  "Does this change weaken authentication, authorization, or secret handling?",
				Message:       "This change appears to weaken authentication, authorization, or secret handling.",
				FailThreshold: floatPtr(0.85),
				WarnThreshold: floatPtr(0.65),
			},
		},
	},
	"migrations": {
		Name: "migrations",
		Forbidden: []ForbiddenRule{
			{
				ID:       "mig-drop-without-expand",
				Pattern:  `(?i)\b(DROP TABLE|DROP COLUMN|ALTER TABLE .* DROP)\b`,
				Message:  "Destructive schema changes need an expand/contract plan, default, or backfill.",
				Paths:    []string{"**/*.{sql,ddl}", "**/migrations/**", "**/migrate/**"},
				Severity: SeverityWarning,
			},
		},
		Pairs: []PairRule{
			{
				ID:             "mig-tests-or-docs",
				WhenChanged:    []string{"**/*.sql", "**/migrations/**", "**/migrate/**"},
				RequireChanged: []string{"**/*_test.go", "**/*.test.*", "**/*.md", "docs/**"},
				Message:        "Schema or migration changes should include tests or docs.",
				Severity:       SeverityWarning,
			},
		},
		Jev: []JevRule{
			{
				ID:            "risky-migration",
				WhenChanged:   []string{"**/*.{sql,ddl}", "**/migrations/**", "**/migrate/**"},
				Description:   "Flag unsafe schema changes without a safe rollout path",
				FailThreshold: floatPtr(0.75),
				WarnThreshold: floatPtr(0.50),
				Questions: []JevQuestion{
					{Question: "Does this diff alter or drop an existing database column or table?", Weight: 0.50},
					{Question: "Does this change lack a safe default or backfill for existing rows?", Weight: 0.35},
					{Question: "Is a rollback plan or migration test missing from this PR?", Weight: 0.15},
				},
			},
		},
	},
	"ci-workflows": {
		Name: "ci-workflows",
		Forbidden: []ForbiddenRule{
			{
				ID:      "ci-write-all",
				Pattern: `permissions:\s*write-all`,
				Message: "Avoid permissions: write-all; grant the minimum scopes the job needs.",
				Paths:   []string{".github/workflows/**"},
			},
			{
				ID:       "ci-pull-request-target",
				Pattern:  `pull_request_target`,
				Message:  "pull_request_target can expose write tokens to untrusted code; use pull_request unless you have a reviewed exception.",
				Paths:    []string{".github/workflows/**"},
				Severity: SeverityWarning,
			},
		},
		Jev: []JevRule{
			{
				ID:            "ci-untrusted-write",
				WhenChanged:   []string{".github/workflows/**"},
				Type:          "noul",
				Instructions:  "Does this workflow grant write permissions or secrets to untrusted pull request code?",
				Message:       "This workflow appears to expose write tokens or secrets to untrusted pull request code.",
				FailThreshold: floatPtr(0.85),
				WarnThreshold: floatPtr(0.65),
			},
		},
	},
}
