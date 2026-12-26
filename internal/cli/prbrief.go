package cli

import (
	"flag"
	"fmt"
	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/prbrief"
	"io"
)

func runPRBrief(args []string, global globalFlags, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pr-brief", flag.ContinueOnError)
	opt := prbrief.Options{}
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	markdown := fs.Bool("markdown", false, "print Markdown only")
	cwd := fs.String("cwd", global.cwd, "working directory")
	fs.StringVar(&opt.Base, "base", "origin/main", "base git ref")
	fs.StringVar(&opt.Head, "head", "HEAD", "head git ref")
	fs.StringVar(&opt.Title, "title", "", "override pull request title")
	fs.StringVar(&opt.Body, "body", "", "override pull request body")
	fs.BoolVar(&opt.Comment, "comment", false, "upsert a sticky GitHub PR comment")
	fs.StringVar(&opt.Token, "github-token", "", "GitHub token for --comment")
	if code, ok := parseFlags(fs, args, stdout, stderr, jsonOut); !ok {
		return code
	}
	opt.Cwd = *cwd
	opt.JSON = *jsonOut
	applyPRDefaults(&opt.Base, &opt.Head)

	report, err := prbrief.Run(opt)
	if err != nil {
		return fail(stderr, *jsonOut, "pr-brief", err)
	}
	githubx.WriteOutput("files", fmt.Sprintf("%d", report.Brief.BlastRadius.FileCount))
	if report.Comment != "" {
		githubx.WriteOutput("comment", report.Comment)
	} else {
		githubx.WriteOutput("comment", "skipped")
	}
	if *jsonOut {
		_ = jsonout.Write(stdout, report)
	} else if *markdown {
		fmt.Fprint(stdout, report.Brief.Markdown)
	} else {
		fmt.Fprint(stdout, report.Brief.Markdown)
	}
	return exitcode.OK
}
