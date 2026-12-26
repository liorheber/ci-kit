package jevlint

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/globx"
	"github.com/liorheber/ci-kit/internal/imports"
)

type Finding struct {
	RuleID   string `json:"rule_id"`
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Message  string `json:"message"`
}

type Input struct {
	Rules        config.File
	Diffs        []diffparse.FileDiff
	ChangedFiles []gitx.ChangedFile
	ReadFile     func(path string) (string, error)
	FileSize     func(path string) (lines int, bytes int, err error)
}

func Lint(in Input) ([]Finding, error) {
	var findings []Finding
	diffByPath := map[string]diffparse.FileDiff{}
	for _, d := range in.Diffs {
		diffByPath[d.Path] = d
	}

	var changedPaths []string
	for _, f := range in.ChangedFiles {
		if f.Status != gitx.StatusDeleted {
			changedPaths = append(changedPaths, f.Path)
		}
	}

	forbiddenRegex := make([]*regexp.Regexp, len(in.Rules.Forbidden))
	tokenRegex := make([]*regexp.Regexp, len(in.Rules.Tokens))

	for _, filePath := range changedPaths {
		diff := diffByPath[filePath]
		added := diffparse.AddedLines(diff)
		contents, _ := in.ReadFile(filePath)

		for i, rule := range in.Rules.Forbidden {
			if !inScope(filePath, rule.Paths, rule.Exclude) {
				continue
			}
			if len(added) == 0 {
				continue
			}
			re := forbiddenRegex[i]
			if re == nil {
				var err error
				re, err = compile(rule.Pattern, rule.Flags)
				if err != nil {
					return nil, err
				}
				forbiddenRegex[i] = re
			}
			sev := string(rule.Severity)
			if sev == "" {
				sev = "error"
			}
			for _, line := range added {
				if re.MatchString(line.Text) {
					findings = append(findings, Finding{
						RuleID: rule.ID, Severity: sev, File: filePath, Line: line.NewLine, Message: rule.Message,
					})
				}
			}
		}

		for i, rule := range in.Rules.Tokens {
			paths := rule.Paths
			if len(paths) == 0 {
				paths = []string{"**/*.css", "**/*.scss", "**/*.less", "**/*.tsx", "**/*.ts", "**/*.jsx", "**/*.js"}
			}
			if !inScope(filePath, paths, nil) || len(added) == 0 {
				continue
			}
			re := tokenRegex[i]
			if re == nil {
				var err error
				re, err = compile(rule.Pattern, rule.Flags)
				if err != nil {
					return nil, err
				}
				tokenRegex[i] = re
			}
			sev := string(rule.Severity)
			if sev == "" {
				sev = "warning"
			}
			msg := rule.Message
			if msg == "" {
				msg = fmt.Sprintf("Deprecated token or pattern matched /%s/.", rule.Pattern)
			}
			if rule.Replacement != "" {
				msg += " Use " + rule.Replacement + " instead."
			}
			for _, line := range added {
				if re.MatchString(line.Text) {
					findings = append(findings, Finding{
						RuleID: rule.ID, Severity: sev, File: filePath, Line: line.NewLine, Message: msg,
					})
				}
			}
		}

		if imports.IsCodeFile(filePath) {
			refs := imports.Extract(filePath, contents)
			addedLines := map[int]struct{}{}
			for _, line := range added {
				if line.NewLine > 0 {
					addedLines[line.NewLine] = struct{}{}
				}
			}
			for _, layer := range in.Rules.Layers {
				if !globx.MatchAny(filePath, layer.Paths) {
					continue
				}
				for _, ref := range refs {
					if _, ok := addedLines[ref.Line]; !ok {
						continue
					}
					resolved := imports.Resolve(filePath, ref.Specifier)
					if layerMatch(resolved, layer.CannotImport) || layerMatch(ref.Specifier, layer.CannotImport) {
						sev := string(layer.Severity)
						if sev == "" {
							sev = "error"
						}
						msg := layer.Message
						if msg == "" {
							msg = layer.Name + " must not import " + ref.Specifier
						}
						findings = append(findings, Finding{
							RuleID: "layer:" + layer.Name, Severity: sev, File: filePath, Line: ref.Line, Message: msg,
						})
					}
				}
			}
		}

		if in.FileSize != nil {
			lines, bytes, err := in.FileSize(filePath)
			if err == nil {
				for _, rule := range in.Rules.Limits {
					if len(rule.Paths) > 0 && !globx.MatchAny(filePath, rule.Paths) {
						continue
					}
					sev := string(rule.Severity)
					if sev == "" {
						sev = "warning"
					}
					msg := rule.Message
					if rule.MaxLines > 0 && lines > rule.MaxLines {
						if msg == "" {
							msg = fmt.Sprintf("file has %d lines (max %d)", lines, rule.MaxLines)
						}
						findings = append(findings, Finding{RuleID: rule.ID, Severity: sev, File: filePath, Message: msg})
					}
					if rule.MaxBytes > 0 && bytes > rule.MaxBytes {
						if msg == "" {
							msg = fmt.Sprintf("file has %d bytes (max %d)", bytes, rule.MaxBytes)
						}
						findings = append(findings, Finding{RuleID: rule.ID + ":bytes", Severity: sev, File: filePath, Message: msg})
					}
				}
			}
		}
	}

	allChanged := make([]string, 0, len(in.ChangedFiles))
	for _, f := range in.ChangedFiles {
		allChanged = append(allChanged, f.Path)
	}
	for _, pair := range in.Rules.Pairs {
		var triggered []string
		for _, filePath := range allChanged {
			if globx.MatchAny(filePath, pair.WhenChanged) {
				triggered = append(triggered, filePath)
			}
		}
		if len(triggered) == 0 {
			continue
		}
		satisfied := false
		for _, filePath := range allChanged {
			if globx.MatchAny(filePath, pair.RequireChanged) {
				satisfied = true
				break
			}
		}
		if !satisfied {
			sev := string(pair.Severity)
			if sev == "" {
				sev = "error"
			}
			findings = append(findings, Finding{RuleID: pair.ID, Severity: sev, File: triggered[0], Message: pair.Message})
		}
	}
	return findings, nil
}

func compile(pattern, flags string) (*regexp.Regexp, error) {
	expr := pattern
	if strings.Contains(flags, "i") {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("invalid regular expression /%s/: %w", pattern, err)
	}
	return re, nil
}

func inScope(filePath string, paths, exclude []string) bool {
	if len(exclude) > 0 && globx.MatchAny(filePath, exclude) {
		return false
	}
	if len(paths) == 0 {
		return true
	}
	return globx.MatchAny(filePath, paths)
}

func layerMatch(candidate string, patterns []string) bool {
	if globx.MatchAny(candidate, patterns) {
		return true
	}
	for _, pattern := range patterns {
		stripped := strings.TrimPrefix(pattern, "./")
		stripped = strings.TrimSuffix(stripped, "/**")
		stripped = strings.TrimSuffix(stripped, "/")
		if candidate == stripped || strings.HasPrefix(candidate, stripped+"/") || strings.Contains(candidate, "/"+stripped+"/") || strings.HasSuffix(candidate, "/"+stripped) {
			return true
		}
	}
	return false
}

func ReadWorkspaceFile(cwd, filePath string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(cwd, filePath))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func FileStats(cwd, filePath string) (int, int, error) {
	raw, err := os.ReadFile(filepath.Join(cwd, filePath))
	if err != nil {
		return 0, 0, err
	}
	_ = utf8.RuneCount(raw)
	lines, size := contentStats(string(raw))
	return lines, size, nil
}

func contentStats(raw string) (int, int) {
	if len(raw) == 0 {
		return 0, 0
	}
	lines := 1
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\n' {
			lines++
		}
	}
	if raw[len(raw)-1] == '\n' {
		lines--
	}
	return lines, len(raw)
}
