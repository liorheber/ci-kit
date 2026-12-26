package cli

import (
	"flag"
	"fmt"
	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/jevlint"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/term"
	"io"
	"os"
)

func runJevLint(args []string, global globalFlags, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("jev-lint", flag.ContinueOnError)
	opt := jevlint.Options{}
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	cwd := fs.String("cwd", global.cwd, "working directory")
	fs.StringVar(&opt.Base, "base", "origin/main", "base git ref")
	fs.StringVar(&opt.Head, "head", "HEAD", "head git ref")
	fs.StringVar(&opt.ConfigPath, "config", "", "rules YAML path")
	fs.StringVar(&opt.APIKey, "api-key", "", "decision-model API key")
	fs.StringVar(&opt.APIKeyEnv, "api-key-env", "", "environment variable that holds the API key")
	fs.StringVar(&opt.BaseURL, "base-url", "", "provider base URL")
	fs.StringVar(&opt.Model, "model", "", "decision model id")
	fs.StringVar(&opt.Provider, "provider", "", "typesafe, vercel, or custom")
	fs.BoolVar(&opt.ZeroDataRetention, "zero-data-retention", false, "request Vercel AI Gateway zero data retention")
	fs.BoolVar(&opt.FailOnWarning, "fail-on-warning", false, "treat warnings as failures")
	fs.BoolVar(&opt.Comment, "comment", false, "upsert a sticky GitHub PR comment")
	fs.StringVar(&opt.Token, "github-token", "", "GitHub token for --comment")
	annotate := fs.Bool("annotate", os.Getenv("GITHUB_ACTIONS") == "true", "emit GitHub Actions annotations")
	if code, ok := parseFlags(fs, args, stdout, stderr, jsonOut); !ok {
		return code
	}
	opt.Cwd = *cwd
	opt.JSON = *jsonOut
	opt.Annotate = *annotate
	applyPRDefaults(&opt.Base, &opt.Head)

	report, err := jevlint.Run(opt)
	if err != nil {
		return fail(stderr, *jsonOut, "jev-lint", err)
	}
	githubx.WriteOutput("errors", fmt.Sprintf("%d", report.Errors))
	githubx.WriteOutput("warnings", fmt.Sprintf("%d", report.Warnings))
	githubx.WriteOutput("findings", fmt.Sprintf("%d", len(report.Findings)))
	if report.JevSkipped {
		githubx.WriteOutput("jev-skipped", "true")
	} else {
		githubx.WriteOutput("jev-skipped", "false")
	}
	if *jsonOut {
		_ = jsonout.Write(stdout, report)
	} else {
		printJev(stdout, report)
	}
	if !report.OK {
		return exitcode.Findings
	}
	return exitcode.OK
}

func printJev(w io.Writer, report jevlint.Report) {
	fmt.Fprintf(w, "%s\n", term.Bold("jev-lint"))
	if report.JevSkipped {
		fmt.Fprintln(w, term.Dim("Jev skipped (no API key). Deterministic rules still ran."))
	} else if report.JevProvider != "" {
		fmt.Fprintf(w, "%s\n", term.Dim("Jev provider "+report.JevProvider+" via "+report.JevWire))
	}
	for _, result := range report.JevResults {
		fmt.Fprintf(w, "  score  %s  %.3f", result.RuleID, result.Score)
		if result.Severity != "" {
			fmt.Fprintf(w, "  %s", result.Severity)
		}
		fmt.Fprintln(w)
		for _, q := range result.Questions {
			invert := ""
			if q.Invert {
				invert = " invert"
			}
			fmt.Fprintf(w, "    q  weight %.2f%s  p=%.3f  value=%.3f  %s\n", q.Weight, invert, q.Probability, q.Value, q.Question)
		}
	}
	for _, f := range report.Findings {
		sev := f.Severity
		if f.Severity == "warning" {
			sev = term.Yellow(f.Severity)
		} else {
			sev = term.Red(f.Severity)
		}
		loc := f.File
		if f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		fmt.Fprintf(w, "  %s  %s  %s  %s\n", sev, f.RuleID, loc, f.Message)
	}
	if report.OK {
		fmt.Fprintf(w, "%s  %d warning(s)\n", term.Green("pass"), report.Warnings)
	} else {
		fmt.Fprintf(w, "%s  %d error(s), %d warning(s)\n", term.Red("fail"), report.Errors, report.Warnings)
	}
}
