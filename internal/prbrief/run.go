package prbrief

import (
	"fmt"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
)

type Options struct {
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
	OK      bool   `json:"ok"`
	Command string `json:"command"`
	Base    string `json:"base"`
	Head    string `json:"head"`
	Brief   Brief  `json:"brief"`
	Comment string `json:"comment,omitempty"`
	Error   string `json:"error,omitempty"`
}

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
	report := Report{Command: "pr-brief", OK: true}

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
		title = commits[len(commits)-1].Subject
	}

	brief := Analyze(Input{
		Title:   title,
		Body:    body,
		Labels:  labels,
		Author:  author,
		BaseRef: baseRef,
		HeadRef: headRef,
		Commits: commits,
		Files:   files,
		Root:    opt.Cwd,
	})
	report.Brief = brief
	if opt.Comment {
		md := githubx.WrapSticky("pr-brief", brief.Markdown)
		report.Comment = githubx.MaybeComment("pr-brief", md, opt.Token)
	}
	return report, nil
}
