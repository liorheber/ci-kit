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
	RuleID      string `json:"rule_id"`
	Severity    string `json:"severity"`
	File        string `json:"file"`
	Line        int    `json:"line,omitempty"`
	Message     string `json:"message"`
	Kind        string `json:"kind,omitempty"`
	Evidence    string `json:"evidence,omitempty"`
	Remediation string `json:"remediation,omitempty"`
	URL         string `json:"url,omitempty"`
}

type Input struct {
	Rules        config.File
	Trace        *[]RuleTrace
	Diffs        []diffparse.FileDiff
	ChangedFiles []gitx.ChangedFile
	ReadFile     func(path string) (string, error)
	FileSize     func(path string) (lines int, bytes int, err error)
}

func Lint(in Input) ([]Finding, error) {
	in.ChangedFiles = selectFiles(in.Rules, in.ChangedFiles)
	return lintSelected(in)
}

func lintSelected(in Input) ([]Finding, error) {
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

	importPatterns := make([]*regexp.Regexp, len(in.Rules.Layers))
	for i, r := range in.Rules.Layers {
		re, err := r.ImportRegexp()
		if err != nil {
			return nil, err
		}
		importPatterns[i] = re
	}
	detail := in.Trace != nil
	forbidden := traces(len(in.Rules.Forbidden), "forbidden", func(i int) string { return in.Rules.Forbidden[i].ID })
	tokens := traces(len(in.Rules.Tokens), "token", func(i int) string { return in.Rules.Tokens[i].ID })
	layers := traces(len(in.Rules.Layers), "layer", func(i int) string { return "layer:" + in.Rules.Layers[i].Name })
	limits := traces(len(in.Rules.Limits), "limit", func(i int) string { return in.Rules.Limits[i].ID })
	pairs := traces(len(in.Rules.Pairs), "pair", func(i int) string { return in.Rules.Pairs[i].ID })
	for _, filePath := range changedPaths {
		diff := diffByPath[filePath]
		added := diffparse.AddedLines(diff)

		for i, rule := range in.Rules.Forbidden {
			if !inScope(filePath, rule.Paths, rule.FileTypes, rule.Exclude) {
				continue
			}
			if len(added) == 0 {
				if forbidden[i].Files == 0 {
					forbidden[i].Reason = "no_added_lines"
				}
				continue
			}
			forbidden[i].check()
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
					findings = append(findings, forbidden[i].finding(Finding{
						RuleID: rule.ID, Severity: sev, File: filePath, Line: line.NewLine, Message: rule.Message,
					}, patternEvidence(re), rule.Message, detail))
				}
			}
		}

		for i, rule := range in.Rules.Tokens {
			paths := rule.Paths
			if len(paths)+len(rule.FileTypes)+len(in.Rules.FileTypes) == 0 {
				paths = []string{"**/*.css", "**/*.scss", "**/*.less", "**/*.tsx", "**/*.ts", "**/*.jsx", "**/*.js"}
			}
			if !inScope(filePath, paths, rule.FileTypes, rule.Exclude) {
				continue
			}
			if len(added) == 0 {
				if tokens[i].Files == 0 {
					tokens[i].Reason = "no_added_lines"
				}
				continue
			}
			tokens[i].check()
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
					findings = append(findings, tokens[i].finding(Finding{
						RuleID: rule.ID, Severity: sev, File: filePath, Line: line.NewLine, Message: msg,
					}, patternEvidence(re), msg, detail))
				}
			}
		}

		var importsForFile []imports.Ref
		importsRead := false
		for i, layer := range in.Rules.Layers {
			if !inScope(filePath, layer.Paths, layer.FileTypes, layer.Exclude) {
				continue
			}
			if len(added) == 0 {
				if layers[i].Files == 0 {
					layers[i].Reason = "no_added_lines"
				}
				continue
			}
			layers[i].check()
			var refs []imports.Ref
			if re := importPatterns[i]; re != nil {
				for _, line := range added {
					for _, match := range re.FindAllStringSubmatch(line.Text, -1) {
						if match[1] != "" {
							refs = append(refs, imports.Ref{Specifier: match[1], Line: line.NewLine})
						}
					}
				}
			} else {
				if !importsRead {
					contents, err := in.ReadFile(filePath)
					if err != nil {
						return nil, fmt.Errorf("read imports in %s: %w", filePath, err)
					}
					importsForFile = addedImports(filePath, contents, added)
					importsRead = true
				}
				refs = importsForFile
			}
			for _, ref := range refs {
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
					findings = append(findings, layers[i].finding(Finding{
						RuleID: "layer:" + layer.Name, Severity: sev, File: filePath, Line: ref.Line, Message: msg,
					}, "Blocked dependency "+resolved, "Route this import through an allowed layer.", detail))
				}
			}
		}

		var lines, bytes int
		measured := false
		for i, rule := range in.Rules.Limits {
			if in.FileSize == nil || !inScope(filePath, rule.Paths, rule.FileTypes, rule.Exclude) {
				continue
			}
			if !measured {
				var err error
				lines, bytes, err = in.FileSize(filePath)
				if err != nil {
					return nil, fmt.Errorf("read size of %s: %w", filePath, err)
				}
				measured = true
			}
			limits[i].check()
			sev := firstNonEmpty(string(rule.Severity), "warning")
			check := func(id, unit string, value, max int) {
				if max <= 0 || value <= max {
					return
				}
				evidence := fmt.Sprintf("file has %d %s (max %d)", value, unit, max)
				msg := firstNonEmpty(rule.Message, evidence)
				fix := fmt.Sprintf("Reduce this file by at least %d %s.", value-max, unit)
				findings = append(findings, limits[i].finding(Finding{RuleID: id, Severity: sev, File: filePath, Message: msg}, evidence, fix, detail))
			}
			check(rule.ID, "lines", lines, rule.MaxLines)
			check(rule.ID+":bytes", "bytes", bytes, rule.MaxBytes)
		}
	}

	allChanged := make([]string, 0, len(in.ChangedFiles))
	for _, f := range in.ChangedFiles {
		allChanged = append(allChanged, f.Path)
	}
	for i, pair := range in.Rules.Pairs {
		if len(pair.Paths)+len(pair.FileTypes)+len(pair.WhenChanged) == 0 {
			continue
		}
		var triggered []string
		for _, filePath := range allChanged {
			if inScope(filePath, pair.Paths, pair.FileTypes, pair.Exclude) && (len(pair.WhenChanged) == 0 || globx.MatchAny(filePath, pair.WhenChanged)) {
				pairs[i].check()
				triggered = append(triggered, filePath)
			}
		}
		if len(triggered) == 0 {
			continue
		}
		satisfied := false
		for _, filePath := range allChanged {
			if !globx.MatchAny(filePath, pair.Exclude) && globx.MatchAny(filePath, pair.RequireChanged) {
				satisfied = true
				pairs[i].Witness = filePath
				break
			}
		}
		if !satisfied {
			sev := string(pair.Severity)
			if sev == "" {
				sev = "error"
			}
			targets := strings.Join(pair.RequireChanged, " or ")
			evidence := "Missing companion change · " + targets
			findings = append(findings, pairs[i].finding(Finding{RuleID: pair.ID, Severity: sev, File: triggered[0], Message: pair.Message}, evidence, firstNonEmpty(pair.Message, "Include a companion change matching "+targets+"."), detail))
		}
	}
	if detail {
		for _, group := range [][]RuleTrace{forbidden, tokens, layers, limits, pairs} {
			*in.Trace = append(*in.Trace, group...)
		}
	}
	return findings, nil
}

// Use the configured expression, never the matching line, as evidence.
func patternEvidence(re *regexp.Regexp) string {
	if literal, complete := re.LiteralPrefix(); complete && literal != "" {
		return fmt.Sprintf("Added line contains %q", literal)
	}
	return "Added line matches /" + re.String() + "/"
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

func addedImports(filePath, contents string, added []diffparse.Line) []imports.Ref {
	addedLines := make(map[int]bool, len(added))
	for _, line := range added {
		addedLines[line.NewLine] = true
	}
	var refs []imports.Ref
	for _, ref := range imports.Extract(filePath, contents) {
		if addedLines[ref.Line] {
			refs = append(refs, ref)
		}
	}
	return refs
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
