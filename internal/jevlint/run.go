package jevlint

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/rich"
)

type Options struct {
	Output            rich.Options
	Command           string
	Offline           bool
	Explain           bool
	Cwd               string
	Base              string
	Head              string
	ConfigPath        string
	APIKey            string
	APIKeyEnv         string
	BaseURL           string
	Model             string
	Provider          string
	ZeroDataRetention bool
	FailOnWarning     bool
	Comment           bool
	Token             string
	JSON              bool
	Annotate          bool
	Client            HTTPDoer
}

type Report struct {
	OK                 bool        `json:"ok"`
	Command            string      `json:"command"`
	Config             string      `json:"config,omitempty"`
	Base               string      `json:"base"`
	Head               string      `json:"head"`
	Findings           []Finding   `json:"findings"`
	Errors             int         `json:"errors"`
	Warnings           int         `json:"warnings"`
	JevSkipped         bool        `json:"-"`
	JevSkipReason      string      `json:"-"`
	JevTruncated       bool        `json:"-"`
	JevRequests        int         `json:"-"`
	JevProvider        string      `json:"-"`
	JevWire            string      `json:"-"`
	JevModel           string      `json:"-"`
	JevResults         []RuleEval  `json:"-"`
	SkipReason         string      `json:"-"`
	Truncated          bool        `json:"-"`
	DecisionRules      int         `json:"-"`
	DeterministicRules int         `json:"-"`
	ChangedFiles       int         `json:"-"`
	IgnoredFiles       int         `json:"-"`
	Trace              []RuleTrace `json:"trace,omitempty"`
	Comment            string      `json:"comment,omitempty"`
	Error              string      `json:"error,omitempty"`
}

type Decision struct {
	Rules      int        `json:"rules"`
	Provider   string     `json:"provider,omitempty"`
	Wire       string     `json:"wire,omitempty"`
	Model      string     `json:"model,omitempty"`
	Skipped    bool       `json:"skipped"`
	SkipReason string     `json:"skip_reason,omitempty"`
	Requests   int        `json:"requests"`
	Truncated  bool       `json:"truncated"`
	Results    []RuleEval `json:"results,omitempty"`
}

// Preserve the original wire contract only when called via jev-lint.
func (r Report) MarshalJSON() ([]byte, error) {
	type common Report
	if r.Command != "lint" {
		return json.Marshal(struct {
			common
			JevSkipped    bool       `json:"jev_skipped"`
			JevSkipReason string     `json:"jev_skip_reason,omitempty"`
			JevTruncated  bool       `json:"jev_truncated,omitempty"`
			JevRequests   int        `json:"jev_requests"`
			JevProvider   string     `json:"jev_provider,omitempty"`
			JevWire       string     `json:"jev_wire,omitempty"`
			JevModel      string     `json:"jev_model,omitempty"`
			JevResults    []RuleEval `json:"jev_results,omitempty"`
		}{common(r), r.JevSkipped, r.JevSkipReason, r.JevTruncated || r.Truncated, r.JevRequests, r.JevProvider, r.JevWire, r.JevModel, r.JevResults})
	}
	return json.Marshal(struct {
		common
		ChangedFiles       int      `json:"changed_files"`
		IgnoredFiles       int      `json:"ignored_files"`
		DeterministicRules int      `json:"deterministic_rules"`
		Decision           Decision `json:"decision"`
	}{common(r), r.ChangedFiles, r.IgnoredFiles, r.DeterministicRules, Decision{
		Rules: r.DecisionRules, Provider: r.JevProvider, Wire: r.JevWire, Model: r.JevModel,
		Skipped: r.JevSkipped, SkipReason: r.SkipReason, Requests: r.JevRequests, Truncated: r.Truncated || r.JevTruncated, Results: r.JevResults,
	}})
}

var (
	buildState      = BuildState
	maybeComment    = githubx.MaybeComment
	postLintComment = postLint
)

func Run(opt Options) (Report, error) {
	if opt.Cwd == "" {
		opt.Cwd = "."
	}
	if opt.Base == "" {
		opt.Base = "origin/main"
	}
	if opt.Head == "" {
		opt.Head = "HEAD"
	}
	report := Report{Command: firstNonEmpty(opt.Command, "jev-lint")}

	headSHA, err := gitx.ResolveSHA(opt.Cwd, opt.Head)
	if err != nil {
		return report, fmt.Errorf("resolve head %s: %w", opt.Head, err)
	}
	baseSHA, err := gitx.ResolveSHA(opt.Cwd, opt.Base)
	if err != nil {
		return report, fmt.Errorf("resolve base %s: %w", opt.Base, err)
	}
	if mb, err := gitx.MergeBase(opt.Cwd, baseSHA, headSHA); err == nil {
		baseSHA = mb
	}
	report.Base = baseSHA
	report.Head = headSHA

	cfg, cfgPath, err := config.Load(opt.Cwd, opt.ConfigPath)
	if err != nil {
		return report, err
	}
	if cfgPath == "" && opt.ConfigPath != "" {
		return report, fmt.Errorf("rules file not found: %s", opt.ConfigPath)
	}
	report.Config = cfgPath

	changed, err := gitx.ListChangedFiles(opt.Cwd, baseSHA, headSHA)
	if err != nil {
		return report, err
	}
	report.ChangedFiles = len(changed)
	changed = selectFiles(cfg, changed)
	report.IgnoredFiles = report.ChangedFiles - len(changed)
	var diffs []diffparse.FileDiff
	if len(changed) > 0 {
		diffs, err = diffparse.Load(opt.Cwd, baseSHA, headSHA)
		if err != nil {
			return report, err
		}
		if report.IgnoredFiles > 0 {
			diffs = selectedDiffs(changed, diffs)
		}
	}

	type fileReadResult struct {
		content string
		err     error
	}
	fileCache := make(map[string]fileReadResult, len(changed))
	readHeadFile := func(p string) (string, error) {
		if res, ok := fileCache[p]; ok {
			return res.content, res.err
		}
		content, err := gitx.ShowFile(opt.Cwd, headSHA, p)
		fileCache[p] = fileReadResult{content: content, err: err}
		return content, err
	}

	allRules := cfg.Jev.Rules
	batches, matches := selectDecisions(allRules, changed)
	report.DecisionRules = len(matches)
	var trace *[]RuleTrace
	if report.Command == "lint" || opt.Explain {
		trace = &report.Trace
	}
	findings, err := lintSelected(Input{
		Trace:        trace,
		Rules:        cfg,
		Diffs:        diffs,
		ChangedFiles: changed,
		ReadFile:     readHeadFile,
		FileSize: func(p string) (int, int, error) {
			content, err := readHeadFile(p)
			if err != nil {
				return 0, 0, err
			}
			lines, size := contentStats(content)
			return lines, size, nil
		},
	})
	if err != nil {
		return report, err
	}

	report.DeterministicRules = len(cfg.Forbidden) + len(cfg.Tokens) + len(cfg.Layers) + len(cfg.Limits) + len(cfg.Pairs)
	var ep Endpoint
	if !opt.Offline {
		ep, err = ResolveEndpoint(ResolveInput{
			Provider:          opt.Provider,
			BaseURL:           opt.BaseURL,
			Model:             opt.Model,
			APIKey:            opt.APIKey,
			APIKeyEnv:         opt.APIKeyEnv,
			ZeroDataRetention: opt.ZeroDataRetention,
			Config:            cfg.Jev,
		})
		if err != nil {
			report.Error = err.Error()
		}
	}
	report.JevProvider, report.JevWire, report.JevModel = ep.Provider, ep.Wire, ep.Model
	var decisions []Finding
	switch {
	case report.Error != "":
	case len(allRules) == 0:
		report.SkipReason = "no_rules"
		report.JevSkipReason = "no Jev rules configured"
	case report.DecisionRules == 0:
		report.SkipReason = "out_of_scope"
		report.JevSkipReason = "no Jev rules match changed files"
	case opt.Offline:
		report.SkipReason = "offline"
		report.JevSkipReason = "offline mode"
	case strings.TrimSpace(ep.APIKey) == "":
		report.SkipReason = "missing_api_key"
		report.JevSkipReason = "no API key configured"
	default:
		for _, batch := range batches {
			state := buildState(batch.files, selectedDiffs(batch.files, diffs))
			if state.Truncated {
				report.Truncated = true
				report.JevTruncated = true
				for _, rule := range batch.rules {
					if rule.RequireFullDiff {
						matches[rule.ID].partial = true
						report.DecisionRules--
					}
				}
			}
			group := cfg.Jev
			group.Rules = batch.rules
			result, err := EvaluateEndpoint(group, state, ep, opt.Client)
			if err != nil {
				report.Error = err.Error()
				break
			}
			report.JevRequests += result.Requests
			report.JevResults = append(report.JevResults, result.Results...)
			if result.Truncated {
				report.Truncated = true
				report.JevTruncated = true
			}
			if result.Model != "" {
				report.JevModel = result.Model
			}
			decisions = append(decisions, result.Findings...)
		}
		if report.Error == "" && report.DecisionRules == 0 {
			report.SkipReason = "partial_diff"
			report.JevSkipReason = "diff truncated; rules require full diff"
		}
	}
	report.JevSkipped = report.SkipReason != ""
	if trace != nil {
		report.traceDecisions(allRules, matches, decisions)
		report.linkFindings(findings, changed)
	}
	findings = append(findings, decisions...)
	if findings == nil {
		findings = []Finding{}
	}
	report.Findings = findings

	errors, warnings := 0, 0
	for _, f := range findings {
		if f.Severity == "warning" {
			warnings++
		} else {
			errors++
		}
		if opt.Annotate {
			githubx.Annotate(f.Severity, f.File, f.Line, "["+f.RuleID+"] "+f.Message)
		}
	}
	if opt.Annotate && report.Error != "" {
		githubx.Annotate("error", "", 0, clean(report.Error))
	}
	report.Errors = errors
	report.Warnings = warnings
	report.OK = errors == 0 && !(opt.FailOnWarning && warnings > 0) && report.Error == ""

	if opt.Comment && report.Command == "jev-lint" {
		report.Comment = maybeComment("jev-lint", githubx.WrapSticky("jev-lint", Markdown(report)), opt.Token)
	} else if opt.Comment || opt.Output.Dir != "" || opt.Output.Summary {
		body := Markdown(report)
		block, err := opt.Output.Write(opt.Cwd, opt.Token, report.Head, report.View(), body)
		if err != nil {
			return report, err
		}
		if opt.Comment {
			report.Comment = postLintComment(report, diffs, opt.Token, block)
		}
	}
	// Comments use coverage even when CLI output omits the trace.
	if !opt.Explain {
		report.Trace = nil
	}
	return report, nil
}

func Markdown(report Report) string {
	if report.Command == "lint" {
		return render(report, true)
	}
	var b strings.Builder
	b.WriteString("## Jev lint\n\n")
	switch {
	case report.Errors > 0 || report.Warnings > 0:
		fmt.Fprintf(&b, "%d error(s), %d warning(s) in changed files.\n", report.Errors, report.Warnings)
	case report.Error != "":
		b.WriteString("Lint run encountered a provider error.\n")
	case report.DeterministicRules+report.DecisionRules == 0 && report.SkipReason != "out_of_scope" && len(report.JevResults) == 0:
		b.WriteString("No lint rules configured.\n")
	default:
		b.WriteString("No rule violations in changed files.\n")
	}
	if report.Error != "" {
		fmt.Fprintf(&b, "\n**Error:** %s\n", githubx.EscapeMarkdownInline(clean(report.Error)))
	}
	if report.JevSkipped {
		reason := report.JevSkipReason
		if reason == "" {
			switch report.SkipReason {
			case "no_rules":
				reason = "no Jev rules configured"
			case "out_of_scope":
				reason = "no Jev rules match changed files"
			case "partial_diff":
				reason = "diff truncated; rules require full diff"
			case "offline":
				reason = "offline mode"
			default:
				reason = "no API key configured"
			}
		}
		fmt.Fprintf(&b, "\nJev decision-model rules were skipped (%s). Deterministic rules still ran.\n", githubx.EscapeMarkdownInline(reason))
	}
	if report.JevTruncated || report.Truncated {
		b.WriteString("\nNote: the pull request diff exceeded the Jev payload size limit and was truncated before evaluation.\n")
	}
	if len(report.JevResults) > 0 {
		b.WriteString("\n### Decision-model scores\n\n")
		for _, result := range report.JevResults {
			fmt.Fprintf(&b, "- %s score %.3f", githubx.EscapeInlineCode(result.RuleID), result.Score)
			if result.Severity != "" {
				fmt.Fprintf(&b, " (%s)", githubx.EscapeMarkdownInline(result.Severity))
			}
			b.WriteString("\n")
			for _, q := range result.Questions {
				invert := ""
				if q.Invert {
					invert = ", invert"
				}
				fmt.Fprintf(&b, "  - %s (weight %.2f%s) → p=%.3f, value=%.3f\n", githubx.EscapeMarkdownInline(q.Question), q.Weight, invert, q.Probability, q.Value)
			}
		}
	}
	if len(report.Findings) > 0 {
		b.WriteString("\n| Severity | Rule | File | Line | Message |\n| --- | --- | --- | --- | --- |\n")
		for _, f := range report.Findings {
			line := ""
			if f.Line > 0 {
				line = fmt.Sprintf("%d", f.Line)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n",
				githubx.EscapeTableCell(f.Severity),
				githubx.EscapeInlineCodeTableCell(f.RuleID),
				githubx.EscapeInlineCodeTableCell(f.File),
				line,
				githubx.EscapeTableCell(f.Message),
			)
		}
	}
	return b.String()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
