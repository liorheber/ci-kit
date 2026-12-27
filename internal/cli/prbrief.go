package cli

import (
	"flag"
	"fmt"
	"io"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/prbrief"
	"github.com/liorheber/ci-kit/internal/rich"
)

func newPRBrief(global globalFlags) commandSpec {
	fs := flag.NewFlagSet("pr-brief", flag.ContinueOnError)
	opt := prbrief.Options{}
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	markdown := fs.Bool("markdown", false, "print Markdown only")
	cwd := fs.String("cwd", global.cwd, "working directory")
	fs.StringVar(&opt.Base, "base", "origin/main", "base git ref")
	fs.StringVar(&opt.Head, "head", "HEAD", "head git ref")
	opt.Review.Flags(fs)
	fs.StringVar(&opt.Repo, "repo", "", "GitHub OWNER/REPO for source links (defaults to GITHUB_REPOSITORY or GitHub origin)")
	fs.StringVar(&opt.Title, "title", "", "override pull request title")
	fs.StringVar(&opt.Body, "body", "", "override pull request body")
	fs.BoolVar(&opt.Comment, "comment", false, "upsert a sticky GitHub PR comment")
	fs.StringVar(&opt.Token, "github-token", "", "GitHub token for --comment")
	opt.Output.Flags(fs, true)
	return commandSpec{flags: fs, json: jsonOut, execute: func(stdout, stderr io.Writer) int {
		if err := opt.Output.Validate(opt.Comment); err != nil {
			return fail(stderr, *jsonOut, fs.Name(), err)
		}
		if *jsonOut && *markdown {
			return fail(stderr, true, "pr-brief", fmt.Errorf("choose either --json or --markdown"))
		}
		opt.Cwd = *cwd
		opt.JSON = *jsonOut
		applyPRDefaults(&opt.Base, &opt.Head)

		report, err := prbrief.Run(opt)
		if err != nil {
			return fail(stderr, *jsonOut, "pr-brief", err)
		}
		githubx.WriteOutput("test-gaps", fmt.Sprint(report.Brief.TestGaps))
		githubx.WriteOutput("files", fmt.Sprintf("%d", report.Brief.BlastRadius.FileCount))
		if report.Comment != "" {
			githubx.WriteOutput("comment", report.Comment)
		} else {
			githubx.WriteOutput("comment", "skipped")
		}
		if *jsonOut {
			err = jsonout.Write(stdout, report)
		} else if *markdown {
			_, err = fmt.Fprint(stdout, rich.Insert(report.Brief.Markdown, report.View().Overview()))
		} else {
			_, err = fmt.Fprint(stdout, prbrief.Human(report))
		}
		if err != nil {
			return fail(stderr, *jsonOut, "pr-brief", fmt.Errorf("write report: %w", err))
		}
		return exitcode.OK
	}}
}
