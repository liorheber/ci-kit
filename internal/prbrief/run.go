package prbrief

import (
	"fmt"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/review"
	"github.com/liorheber/ci-kit/internal/rich"
)

type Options struct {
	Output  rich.Options
	Review  review.Options
	Repo    string
	Cwd     string
	Base    string
	Head    string
	Title   string
	Body    string
	Comment bool
	Token   string
	JSON    bool
}

type Report struct {
	Analysis *review.Analysis `json:"analysis,omitempty"`
	OK       bool             `json:"ok"`
	Command  string           `json:"command"`
	Base     string           `json:"base"`
	Head     string           `json:"head"`
	Brief    Brief            `json:"brief"`
	Comment  string           `json:"comment,omitempty"`
	Error    string           `json:"error,omitempty"`
}

func Run(opt Options) (Report, error) {
	if err := opt.Review.Validate(); err != nil {
		return Report{}, err
	}
	if opt.Cwd == "" {
		opt.Cwd = "."
	}
	if opt.Base == "" {
		opt.Base = "origin/main"
	}
	if opt.Head == "" {
		opt.Head = "HEAD"
	}
	report := Report{Command: "pr-brief", OK: true}

	repo, err := githubx.Repository(opt.Cwd, opt.Repo)
	if err != nil {
		return report, err
	}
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

	files, err := gitx.ListChangedFiles(opt.Cwd, baseSHA, headSHA)
	if err != nil {
		return report, err
	}
	commits, err := gitx.ListCommits(opt.Cwd, baseSHA, headSHA)
	if err != nil {
		return report, err
	}

	pr := githubx.ReadPullRequest()
	title, body, author, baseRef, headRef := opt.Title, opt.Body, "", opt.Base, opt.Head
	var labels []string
	if pr != nil {
		if title == "" {
			title = pr.Title
		}
		if body == "" {
			body = pr.Body
		}
		author = pr.Author
		if pr.BaseRef != "" {
			baseRef = pr.BaseRef
		}
		if pr.HeadRef != "" {
			headRef = pr.HeadRef
		}
		labels = pr.Labels
	}
	if title == "" && len(commits) > 0 {
		title = commits[0].Subject
	}

	index, err := impact(opt.Cwd, headSHA, files)
	if err != nil {
		return report, err
	}
	brief := analyze(Input{
		Title:   title,
		Body:    body,
		Labels:  labels,
		Author:  author,
		BaseRef: baseRef,
		HeadRef: headRef,
		Commits: commits,
		Files:   files,
		Root:    opt.Cwd,
	}, index)
	if err := buildPlan(opt.Cwd, repo, baseSHA, headSHA, files, index, &brief); err != nil {
		return report, err
	}
	if opt.Review.AI && len(brief.ReviewPlan) != 0 {
		report.Analysis = review.Analyze(opt.Review, "pr-brief", modelEvidence(brief))
		validateTarget(report.Analysis, len(brief.ReviewPlan))
	}
	brief.Markdown = render(brief, report.Analysis)
	report.Brief = brief
	if opt.Comment || opt.Output.Summary || opt.Output.Dir != "" {
		body := reviewTargets(brief, report.Analysis)
		block, err := opt.Output.Write(opt.Cwd, opt.Token, report.Head, report.View(), body)
		if err != nil {
			return report, err
		}
		if !opt.Comment {
			return report, nil
		}
		md := rich.Insert(CommentMarkdown(brief, report.Analysis), block)
		report.Comment = githubx.CommentWithReport("pr-brief", md, opt.Token, githubx.ReportArtifact{
			Head: report.Head, Name: "ci-kit-pr-brief", Label: "Browse review targets",
			Render: func() string { return body },
		})
	}
	return report, nil
}

const maxModelTargets = 10

// Resolve the choice against the same ordered list sent to the provider.
// Never use a generated path, line number or link for navigation.
func validateTarget(a *review.Analysis, count int) {
	if a.Advice == nil {
		return
	}
	n := a.Advice.Target
	if n == 0 {
		a.Skipped = "No specific review focus suggested."
	} else if n < 0 || n > min(count, maxModelTargets) {
		a.LLM.Error = "unknown review target"
	} else {
		return
	}
	a.Advice = nil
}

// Whitelist only facts needed to prioritize a review. Never serialize Brief,
// which also contains user text, commit bodies and generated links.
func modelEvidence(b Brief) any {
	var focus []map[string]any
	for i, item := range b.ReviewPlan[:min(maxModelTargets, len(b.ReviewPlan))] {
		facts := map[string]any{
			"target": i + 1, "lines_added": item.Added, "lines_removed": item.Removed,
			"kind": item.Reason, "line": item.Line, "side": item.Side, "status": item.Status,
			"test_status": item.TestStatus, "tests": len(item.Tests),
		}
		if item.method != "" {
			facts["http_method_argument"] = item.method
		}
		if item.example != nil && !item.indirect {
			facts["changed_test_file_calls_function"] = true
		}
		if item.NearbyTest != nil {
			facts["other_go_test_changed_in_directory"] = true
		}
		// Imports establish a dependency, not a call to a changed symbol.
		packages := 0
		for _, ref := range item.Callers {
			if ref.Kind == "package" {
				packages++
				if ref.Status != "unchanged" {
					facts["package_importer_changed"] = true
				}
			} else if ref.Status != "unchanged" {
				facts["module_importer_changed"] = true
			}
		}
		if packages > 0 {
			facts["package_importers"] = packages
		}
		if n := len(item.Callers) - packages; n > 0 {
			facts["module_importers"] = n
		}
		if len(item.Path) <= 180 && safePath.MatchString(item.Path) && !review.Sensitive(item.Path) {
			facts["path"] = item.Path
		}
		focus = append(focus, facts)
	}
	return map[string]any{"files": b.BlastRadius.FileCount, "scan_limited": b.ScanLimited, "test_gaps": b.TestGaps, "focus": focus}
}
