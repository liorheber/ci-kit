package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/jevlint"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/rich"
	"github.com/liorheber/ci-kit/internal/term"
)

func newLint(command string, global globalFlags) commandSpec {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	opt := jevlint.Options{Command: command}
	validateConfig := fs.Bool("validate-config", false, "validate the YAML policy against the embedded schema and exit without Git or network access")
	markdown := fs.Bool("markdown", false, "print the GitHub report without requiring a token")
	fs.BoolVar(&opt.Offline, "offline", false, "skip decision models, even if credentials are available")
	fs.BoolVar(&opt.Explain, "explain", false, "trace rule coverage, skips, companion files and decision thresholds")
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	cwd := fs.String("cwd", global.cwd, "working directory")
	fs.StringVar(&opt.Base, "base", "origin/main", "base git ref")
	fs.StringVar(&opt.Head, "head", "HEAD", "head git ref")
	fs.StringVar(&opt.ConfigPath, "config", "", "rules YAML path")
	fs.StringVar(&opt.APIKey, "api-key", "", "decision-model API key")
	fs.StringVar(&opt.APIKeyEnv, "api-key-env", "", "environment variable that holds the API key")
	fs.StringVar(&opt.BaseURL, "base-url", "", "provider base URL")
	fs.StringVar(&opt.Model, "model", "", "decision model id")
	fs.StringVar(&opt.Provider, "provider", "", "auto (detect Gateway, TypeSafe, OpenAI or Anthropic keys), typesafe, vercel, openai, anthropic or custom")
	fs.BoolVar(&opt.ZeroDataRetention, "zero-data-retention", false, "request Vercel AI Gateway zero data retention")
	fs.BoolVar(&opt.FailOnWarning, "fail-on-warning", false, "treat warnings as failures")
	commentHelp := "post inline lint findings and update the PR status comment"
	if command == "jev-lint" {
		commentHelp = "upsert a sticky GitHub PR comment"
	}
	fs.BoolVar(&opt.Comment, "comment", false, commentHelp)
	fs.StringVar(&opt.Token, "github-token", "", "GitHub token for --comment")
	annotate := fs.Bool("annotate", os.Getenv("GITHUB_ACTIONS") == "true", "emit GitHub Actions annotations")
	if command == "lint" {
		opt.Output.Flags(fs, true)
	}
	return commandSpec{flags: fs, json: jsonOut, execute: func(stdout, stderr io.Writer) int {
		if err := opt.Output.Validate(opt.Comment); err != nil {
			return fail(stderr, *jsonOut, fs.Name(), err)
		}
		if *markdown && *jsonOut {
			return fail(stderr, true, command, fmt.Errorf("choose --markdown or --json"))
		}
		if *validateConfig {
			path, err := config.ValidateFile(*cwd, opt.ConfigPath)
			if err != nil {
				return fail(stderr, *jsonOut, command, err)
			}
			if *jsonOut {
				if err := jsonout.Write(stdout, map[string]any{"ok": true, "command": command, "config": path, "valid": true}); err != nil {
					return fail(stderr, true, command, err)
				}
			} else {
				fmt.Fprintf(stdout, "Valid configuration in %s\n", path)
			}
			return exitcode.OK
		}
		opt.Cwd = *cwd
		opt.JSON = *jsonOut
		if *markdown && command == "lint" {
			opt.Explain = true
		}
		opt.Annotate = *annotate && !*jsonOut
		applyPRDefaults(&opt.Base, &opt.Head)

		report, err := jevlint.Run(opt)
		if err != nil {
			return fail(stderr, *jsonOut, command, err)
		}
		githubx.WriteOutput("errors", fmt.Sprintf("%d", report.Errors))
		githubx.WriteOutput("warnings", fmt.Sprintf("%d", report.Warnings))
		githubx.WriteOutput("findings", fmt.Sprintf("%d", len(report.Findings)))
		githubx.WriteOutput("decision-skipped", fmt.Sprint(report.JevSkipped))
		githubx.WriteOutput("decision-skip-reason", report.SkipReason)
		githubx.WriteOutput("decision-requests", fmt.Sprint(report.JevRequests))
		githubx.WriteOutput("decision-provider", report.JevProvider)
		if command == "jev-lint" {
			githubx.WriteOutput("jev-skipped", fmt.Sprint(report.JevSkipped))
		}
		switch {
		case *jsonOut:
			if err := jsonout.Write(stdout, report); err != nil {
				return fail(stderr, true, command, err)
			}
		case *markdown && command == "jev-lint":
			fmt.Fprint(stdout, jevlint.Markdown(report))
		case *markdown:
			fmt.Fprint(stdout, rich.Insert(jevlint.Markdown(report), report.View().Overview()))
		case command == "jev-lint" && !opt.Explain:
			printJev(stdout, report)
		default:
			fmt.Fprint(stdout, jevlint.Human(report))
		}
		if report.Error != "" {
			return exitcode.Error
		}
		if !report.OK {
			return exitcode.Findings
		}
		return exitcode.OK
	}}
}

func printJev(w io.Writer, report jevlint.Report) {
	fmt.Fprintf(w, "%s\n", term.Bold("jev-lint"))
	if report.JevSkipped {
		reason := report.JevSkipReason
		if reason == "" {
			reason = report.SkipReason
		}
		if reason == "" {
			reason = "no API key configured"
		}
		fmt.Fprintln(w, term.Dim("Decision rules skipped ("+reason+")."))
	} else if report.JevProvider != "" {
		fmt.Fprintf(w, "%s\n", term.Dim("Decision provider "+report.JevProvider+" via "+report.JevWire))
	}
	if report.JevTruncated || report.Truncated {
		fmt.Fprintln(w, term.Yellow("Warning: diff was truncated before Jev evaluation."))
	}
	if report.Error != "" {
		fmt.Fprintf(w, "  %s  %s\n", term.Red("error"), cleanLine(report.Error))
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
	switch {
	case report.Error != "" || !report.OK:
		fmt.Fprintf(w, "%s  %d error(s), %d warning(s)\n", term.Red("fail"), report.Errors, report.Warnings)
	case report.DeterministicRules+report.DecisionRules == 0 && report.SkipReason != "out_of_scope" && len(report.JevResults) == 0:
		fmt.Fprintf(w, "%s\n", term.Yellow("No lint rules configured"))
	default:
		fmt.Fprintf(w, "%s  %d warning(s)\n", term.Green("pass"), report.Warnings)
	}
	if report.Comment != "" {
		fmt.Fprintf(w, "\nPR comment · %s\n", cleanLine(report.Comment))
	}
}

func cleanLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ' '
		}
		return r
	}, s)
	s = strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "##[", "# #[")
	if strings.HasPrefix(s, "::") {
		s = ": " + s[1:]
	}
	return s
}
