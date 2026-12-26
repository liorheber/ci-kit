package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/globx"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/visualdiff"
)

func newVisualDiff(global globalFlags) commandSpec {
	fs := flag.NewFlagSet("visual-diff", flag.ContinueOnError)
	opt := visualdiff.Options{ThresholdSet: true, FailOnDiff: true, FailOnNoTargets: true, WaitMS: 150}
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	cwd := fs.String("cwd", global.cwd, "working directory")
	fs.StringVar(&opt.Base, "base", "origin/main", "base git ref")
	fs.StringVar(&opt.Head, "head", "HEAD", "head git ref")
	fs.BoolVar(&opt.All, "all", false, "capture every story, skip change scoping")
	fs.StringVar(&opt.BaseDir, "base-dir", "", "static base Storybook directory")
	fs.StringVar(&opt.HeadDir, "head-dir", "", "static head Storybook directory")
	fs.StringVar(&opt.BaseURL, "base-url", "", "already running base URL")
	fs.StringVar(&opt.HeadURL, "head-url", "", "already running head URL")
	fs.StringVar(&opt.BasePNG, "base-png", "", "compare this PNG instead of capturing")
	fs.StringVar(&opt.HeadPNG, "head-png", "", "compare this PNG instead of capturing")
	fs.StringVar(&opt.StorybookIndex, "storybook-index", "", "path to Storybook index.json")
	fs.StringVar(&opt.ConfigPath, "config", "", "config path")
	uiGlobs := fs.String("ui-globs", "", "comma-separated UI globs")
	fs.StringVar(&opt.FallbackURL, "fallback-url", "", "URL path when no stories match")
	fs.Float64Var(&opt.Threshold, "threshold", 0.1, "color distance threshold 0..1")
	fs.IntVar(&opt.MaxDiffPixels, "max-diff-pixels", 0, "allowed differing pixels")
	fs.Float64Var(&opt.MaxDiffRatio, "max-diff-ratio", 0, "allowed mismatch ratio")
	fs.BoolVar(&opt.IncludeAA, "include-aa", false, "count anti-aliased pixels as diffs")
	fs.IntVar(&opt.ViewportWidth, "viewport-width", 1280, "screenshot width")
	fs.IntVar(&opt.ViewportHeight, "viewport-height", 720, "screenshot height")
	fs.IntVar(&opt.WaitMS, "wait-ms", 150, "extra wait after navigation")
	fs.IntVar(&opt.MaxStories, "max-stories", 40, "maximum targets to capture")
	fs.StringVar(&opt.OutputDir, "output-dir", ".visual-diff", "artifact directory")
	failOnDiff := fs.Bool("fail-on-diff", true, "exit 1 when a target differs")
	failOnNoTargets := fs.Bool("fail-on-no-targets", true, "exit 1 when UI changed but nothing matched")
	fs.BoolVar(&opt.DryRun, "dry-run", false, "select stories without capturing")
	fs.StringVar(&opt.ChromePath, "chrome-path", "", "Chrome or Chromium executable")
	fs.BoolVar(&opt.Comment, "comment", false, "upsert a sticky GitHub PR comment")
	fs.StringVar(&opt.Token, "github-token", "", "GitHub token for --comment")
	markdown := fs.Bool("markdown", false, "print a Markdown report")
	summary := fs.Bool("summary", false, "append Markdown to GITHUB_STEP_SUMMARY")
	opt.Review.Flags(fs)
	return commandSpec{flags: fs, json: jsonOut, execute: func(stdout, stderr io.Writer) int {
		if *jsonOut && *markdown {
			return fail(stderr, *jsonOut, "visual-diff", errors.New("use named flags and select at most one of --json and --markdown"))
		}
		if *summary && os.Getenv("GITHUB_STEP_SUMMARY") == "" {
			return fail(stderr, *jsonOut, "visual-diff", errors.New("--summary requires GITHUB_STEP_SUMMARY"))
		}
		opt.Cwd = *cwd
		opt.JSON = *jsonOut
		opt.FailOnDiff = *failOnDiff
		opt.FailOnNoTargets = *failOnNoTargets
		opt.UIGlobs = globx.ParseList(*uiGlobs, nil)
		applyPRDefaults(&opt.Base, &opt.Head)

		report, err := visualdiff.Run(opt)
		if err != nil {
			return fail(stderr, *jsonOut, "visual-diff", err)
		}
		if *summary {
			f, err := os.OpenFile(os.Getenv("GITHUB_STEP_SUMMARY"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				return fail(stderr, *jsonOut, "visual-diff", err)
			}
			_, err = io.WriteString(f, visualdiff.Markdown(report))
			if err = errors.Join(err, f.Close()); err != nil {
				return fail(stderr, *jsonOut, "visual-diff", err)
			}
		}
		githubx.WriteOutput("targets", fmt.Sprintf("%d", len(report.Results)))
		githubx.WriteOutput("failures", fmt.Sprintf("%d", report.Failures))
		githubx.WriteOutput("output-dir", report.OutputDir)
		if *jsonOut {
			err = jsonout.Write(stdout, report)
		} else if *markdown {
			_, err = io.WriteString(stdout, visualdiff.Markdown(report))
		} else {
			_, err = io.WriteString(stdout, visualdiff.Human(report))
		}
		if err != nil {
			return fail(stderr, *jsonOut, "visual-diff", err)
		}
		if report.Errors > 0 {
			return exitcode.Error
		}
		if report.Error != "" && len(report.Results) == 0 {
			return exitcode.Findings
		}
		if opt.FailOnDiff && report.Failures > 0 {
			return exitcode.Findings
		}
		return exitcode.OK
	}}
}
