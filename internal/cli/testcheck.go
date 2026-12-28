package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/rich"
	"github.com/liorheber/ci-kit/internal/testcheck"
)

func newTestCheck(global globalFlags) commandSpec {
	fs := flag.NewFlagSet("test-check", flag.ContinueOnError)
	var o testcheck.Options
	var output rich.Options
	list := func(target *[]string) func(string) error {
		return func(s string) error {
			if s == "" {
				return fmt.Errorf("needs a value")
			}
			*target = append(*target, s)
			return nil
		}
	}
	jsonOut := fs.Bool("json", global.jsonOut, "print one JSON report")
	markdown := fs.Bool("markdown", false, "print a Markdown review")
	fs.StringVar(&o.Cwd, "cwd", global.cwd, "working directory. In a monorepo, only tests below it are selected")
	fs.StringVar(&o.Config, "config", "", "policy file with a test_check section")
	fs.StringVar(&o.Base, "base", "origin/main", "base ref. The old code is where the change branched from it")
	fs.StringVar(&o.Head, "head", "HEAD", "commit with the new tests and code")
	fs.IntVar(&o.Repeat, "repeat", 0, "runs on the new code, 1 to 20 (default 3, or test_check.repeat)")
	fs.DurationVar(&o.Timeout, "timeout", 10*time.Minute, "time limit for all runs together")
	fs.BoolVar(&o.Strict, "strict", false, "exit 1 on tests that passed before, flaky tests, failures and tests that did not run")
	fs.BoolVar(&o.DryRun, "dry-run", false, "list the selected tests and commands without running project code")
	fs.Func("test", "check only this test id from tests[].id (repeatable)", list(&o.Only))
	fs.StringVar(&o.Setup, "setup", "", "shell command that prepares each copy, such as 'npm ci'. Replaces borrowed node_modules")
	fs.StringVar(&o.Command, "command", "", "shell command for another test runner, with {files} and an optional {report} JUnit path")
	fs.Func("tests", "test file glob for --command (repeatable)", list(&o.Tests))
	fs.Func("support", "extra helper or fixture glob to copy with the tests (repeatable)", list(&o.Support))
	annotate := fs.Bool("annotate", os.Getenv("GITHUB_ACTIONS") == "true", "mark findings on the changed lines in GitHub Actions")
	output.Flags(fs, false)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), `Usage of test-check:
Run the tests a change adds or edits on the code from before the change.
They should fail there, then pass every time on the new code.

  ci-kit test-check --dry-run
  ci-kit test-check --base origin/main --json
  ci-kit test-check --base origin/main --strict

Finds Go, Vitest, Jest, node:test and pytest tests. This runs project code
from both commits, with no model and no network calls of its own.
Findings are advisory unless --strict or test_check.strict is set.

Flags:
`)
		fs.PrintDefaults()
	}
	return commandSpec{flags: fs, json: jsonOut, execute: func(stdout, stderr io.Writer) int {
		failure := func(err error) int { return fail(stderr, *jsonOut, fs.Name(), err) }
		if *jsonOut && *markdown {
			return failure(fmt.Errorf("choose either --json or --markdown"))
		}
		if err := output.Validate(false); err != nil {
			return failure(err)
		}
		applyPRDefaults(&o.Base, &o.Head)
		if !*jsonOut && !*markdown {
			o.Progress = func(s string) { fmt.Fprintln(stderr, s) }
		}
		// Stop child processes and delete both copies when a run is cancelled.
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		r, err := testcheck.Run(ctx, o)
		if err != nil {
			return failure(err)
		}
		if ctx.Err() != nil {
			return failure(fmt.Errorf("cancelled"))
		}
		if output.Summary || output.Dir != "" {
			if _, err := output.Write(o.Cwd, "", "", r.View(), r.Render(true)); err != nil {
				return failure(err)
			}
		}
		if *annotate {
			r.Annotate()
		}
		s := r.Summary
		githubx.WriteOutput("status", r.Status)
		for name, count := range map[string]int{"tests": s.Tests, "fails-before": s.FailsBefore, "passes-before": s.PassesBefore, "accepted": s.Accepted,
			"flaky": s.Flaky, "fails-after": s.FailsAfter, "not-comparable": s.NotComparable, "skipped": s.Skipped, "not-run": s.NotRun} {
			githubx.WriteOutput(name, strconv.Itoa(count))
		}
		switch {
		case *jsonOut:
			err = jsonout.Write(stdout, r)
		case *markdown:
			_, err = fmt.Fprint(stdout, rich.Insert(r.Render(true), r.View().Overview()))
		default:
			_, err = fmt.Fprint(stdout, r.Render(false))
		}
		switch {
		case err != nil:
			return failure(fmt.Errorf("write report: %w", err))
		case r.Status == "error":
			return exitcode.Error
		case !r.OK:
			return exitcode.Findings
		}
		return exitcode.OK
	}}
}
