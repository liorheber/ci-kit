package jevlint

import (
	"fmt"
	"strings"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
)

type Options struct {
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
	OK            bool       `json:"ok"`
	Command       string     `json:"command"`
	Config        string     `json:"config,omitempty"`
	Base          string     `json:"base"`
	Head          string     `json:"head"`
	Findings      []Finding  `json:"findings"`
	Errors        int        `json:"errors"`
	Warnings      int        `json:"warnings"`
	JevSkipped    bool       `json:"jev_skipped"`
	JevSkipReason string     `json:"jev_skip_reason,omitempty"`
	JevTruncated  bool       `json:"jev_truncated,omitempty"`
	JevRequests   int        `json:"jev_requests"`
	JevProvider   string     `json:"jev_provider,omitempty"`
	JevWire       string     `json:"jev_wire,omitempty"`
	JevModel      string     `json:"jev_model,omitempty"`
	JevResults    []RuleEval `json:"jev_results,omitempty"`
	Comment       string     `json:"comment,omitempty"`
	Error         string     `json:"error,omitempty"`
}

var buildState = BuildState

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
	report := Report{Command: "jev-lint"}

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
	diffs, err := diffparse.Load(opt.Cwd, baseSHA, headSHA)
	if err != nil {
		return report, err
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

	findings, err := Lint(Input{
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

	ep, err := ResolveEndpoint(ResolveInput{
		Provider:          opt.Provider,
		BaseURL:           opt.BaseURL,
		Model:             opt.Model,
		APIKey:            opt.APIKey,
		APIKeyEnv:         opt.APIKeyEnv,
		ZeroDataRetention: opt.ZeroDataRetention,
		Config:            cfg.Jev,
	})
	if err != nil {
		return report, err
	}
	report.JevProvider = ep.Provider
	report.JevWire = ep.Wire
	report.JevModel = ep.Model

	switch {
	case len(cfg.Jev.Rules) == 0:
		report.JevSkipped = true
		report.JevSkipReason = "no Jev rules configured"
	case strings.TrimSpace(ep.APIKey) == "":
		report.JevSkipped = true
		report.JevSkipReason = "no API key configured"
	default:
		jev, err := EvaluateEndpoint(cfg.Jev, buildState(changed, diffs), ep, opt.Client)
		if err != nil {
			return report, err
		}
		report.JevSkipped = jev.Skipped
		report.JevSkipReason = jev.SkipReason
		report.JevTruncated = jev.Truncated
		report.JevRequests = jev.Requests
		report.JevResults = jev.Results
		if jev.Model != "" {
			report.JevModel = jev.Model
		}
		findings = append(findings, jev.Findings...)
	}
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
	report.Errors = errors
	report.Warnings = warnings
	report.OK = errors == 0 && !(opt.FailOnWarning && warnings > 0)

	if opt.Comment {
		md := githubx.WrapSticky("jev-lint", Markdown(report))
		report.Comment = githubx.MaybeComment("jev-lint", md, opt.Token)
	}
	return report, nil
}

func Markdown(report Report) string {
	var b strings.Builder
	b.WriteString("## Jev lint\n\n")
	if report.Errors == 0 && report.Warnings == 0 {
		b.WriteString("No rule violations in changed files.\n")
	} else {
		fmt.Fprintf(&b, "%d error(s), %d warning(s) in changed files.\n", report.Errors, report.Warnings)
	}
	if report.JevSkipped {
		reason := report.JevSkipReason
		if reason == "" {
			reason = "no API key configured"
		}
		fmt.Fprintf(&b, "\nJev decision-model rules were skipped (%s). Deterministic rules still ran.\n", githubx.EscapeMarkdownInline(reason))
	}
	if report.JevTruncated {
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
