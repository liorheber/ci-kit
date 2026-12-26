package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/globx"
	"github.com/liorheber/ci-kit/internal/initcmd"
	"github.com/liorheber/ci-kit/internal/jevlint"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/prbrief"
	"github.com/liorheber/ci-kit/internal/schema"
	"github.com/liorheber/ci-kit/internal/term"
	"github.com/liorheber/ci-kit/internal/version"
	"github.com/liorheber/ci-kit/internal/visualdiff"
)

type globalFlags struct {
	jsonOut bool
	jsonSet bool
	cwd     string
}

func Run(args []string, stdout, stderr io.Writer) int {
	global, rest, err := parseGlobalFlags(args)
	if err != nil {
		return fail(stderr, wantsJSON(global.jsonOut, args), "ci-kit", err)
	}
	if len(rest) == 0 {
		if global.jsonOut {
			return fail(stderr, true, "ci-kit", fmt.Errorf("missing command"))
		}
		fmt.Fprint(stderr, usage())
		return exitcode.Error
	}
	cmd := rest[0]
	cmdArgs := rest[1:]
	switch cmd {
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usage())
		return exitcode.OK
	case "version", "--version", "-v":
		return runVersion(cmdArgs, global, stdout, stderr)
	case "schema":
		return runSchema(cmdArgs, global, stdout, stderr)
	case "init":
		return runInit(cmdArgs, global, stdout, stderr)
	case "visual-diff":
		return runVisualDiff(cmdArgs, global, stdout, stderr)
	case "jev-lint":
		return runJevLint(cmdArgs, global, stdout, stderr)
	case "ci-doctor":
		return runCIDoctor(cmdArgs, global, stdout, stderr)
	case "pr-brief":
		return runPRBrief(cmdArgs, global, stdout, stderr)
	default:
		if wantsJSON(global.jsonOut, rest) {
			return fail(stderr, true, "ci-kit", fmt.Errorf("unknown command %q", cmd))
		}
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", cmd, usage())
		return exitcode.Error
	}
}

func parseGlobalFlags(args []string) (globalFlags, []string, error) {
	global := globalFlags{cwd: "."}
	i := 0
	for i < len(args) {
		arg := args[i]
		switch {
		case arg == "--json" || arg == "-json":
			global.jsonOut = true
			global.jsonSet = true
			i++
		case strings.HasPrefix(arg, "--json=") || strings.HasPrefix(arg, "-json="):
			val := arg[strings.IndexByte(arg, '=')+1:]
			b, err := strconv.ParseBool(val)
			if err != nil {
				return global, nil, fmt.Errorf("invalid boolean value %q for -json: %w", val, err)
			}
			global.jsonOut = b
			global.jsonSet = true
			i++
		case arg == "--cwd" || arg == "-cwd":
			if i+1 >= len(args) {
				return global, nil, fmt.Errorf("flag needs an argument: %s", arg)
			}
			global.cwd = args[i+1]
			i += 2
		case strings.HasPrefix(arg, "--cwd=") || strings.HasPrefix(arg, "-cwd="):
			global.cwd = arg[strings.IndexByte(arg, '=')+1:]
			i++
		default:
			return global, args[i:], nil
		}
	}
	return global, nil, nil
}

func parseFlags(fs *flag.FlagSet, args []string, stdout, stderr io.Writer, jsonOut *bool) (int, bool) {
	fs.SetOutput(io.Discard)
	err := fs.Parse(args)
	if err == nil {
		return exitcode.OK, true
	}
	if errors.Is(err, flag.ErrHelp) {
		fs.SetOutput(stdout)
		fs.Usage()
		return exitcode.OK, false
	}
	wantJSON := false
	if jsonOut != nil {
		wantJSON = *jsonOut
	}
	wantJSON = wantsJSON(wantJSON, args)
	return fail(stderr, wantJSON, fs.Name(), err), false
}

func wantsJSON(defaultJSON bool, args []string) bool {
	want := defaultJSON
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" || arg == "-json" {
			want = true
			continue
		}
		if strings.HasPrefix(arg, "--json=") || strings.HasPrefix(arg, "-json=") {
			val := arg[strings.IndexByte(arg, '=')+1:]
			if b, err := strconv.ParseBool(val); err == nil {
				want = b
			}
		}
	}
	return want
}

func usage() string {
	return `ci-kit — CI tools for visual diffs, Jev lint, PR briefs, and GitHub Actions diagnosis

Usage:
  ci-kit <command> [flags]

Commands:
  visual-diff   PR-scoped visual regression (story scoping + pixel diff)
  jev-lint      Deterministic changed-line rules, then optional System One
  pr-brief      Deterministic Why / How pull request brief
  ci-doctor     Diagnose failed GitHub Actions jobs and propose a rerun or fix
  init          Scaffold .ci-kit.yml and a GitHub Actions workflow
  schema        Print the JSON output schema for a command
  version       Print version

Global:
  --json        Machine-readable JSON, no ANSI
  --cwd DIR     Run as if started in DIR

Exit codes:
  0  pass
  1  findings or visual diff exceeded threshold
  2  invalid config or runtime error

Run ci-kit <command> --help for command flags.
`
}

func runVersion(args []string, global globalFlags, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	if code, ok := parseFlags(fs, args, stdout, stderr, jsonOut); !ok {
		return code
	}
	info := version.Current()
	if *jsonOut {
		_ = jsonout.Write(stdout, info)
		return exitcode.OK
	}
	fmt.Fprintf(stdout, "ci-kit %s (%s)\n", info.Version, info.Commit)
	return exitcode.OK
}

func runSchema(args []string, global globalFlags, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("schema", flag.ContinueOnError)
	defaultJSON := true
	if global.jsonSet {
		defaultJSON = global.jsonOut
	}
	jsonOut := fs.Bool("json", defaultJSON, "print JSON")
	if code, ok := parseFlags(fs, args, stdout, stderr, jsonOut); !ok {
		return code
	}
	command := ""
	if fs.NArg() > 0 {
		command = fs.Arg(0)
	}
	payload, err := schema.For(command)
	if err != nil {
		return fail(stderr, *jsonOut, "schema", err)
	}
	fmt.Fprint(stdout, schema.MustJSON(payload))
	return exitcode.OK
}

func runInit(args []string, global globalFlags, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	cwd := fs.String("cwd", global.cwd, "working directory")
	force := fs.Bool("force", false, "overwrite existing files")
	ai := fs.Bool("ai", false, "wire model secrets into the CI doctor watchdog")
	days := fs.Int("retention-days", 0, "remove old followed-up CI history records with --ci-doctor --remember")
	doctor := fs.Bool("ci-doctor", false, "scaffold only a GitHub Actions failure watchdog")
	remember := fs.Bool("remember", false, "allow the watchdog to record outcomes on a separate history branch")
	if code, ok := parseFlags(fs, args, stdout, stderr, jsonOut); !ok {
		return code
	}
	result, err := initcmd.Run(initcmd.Options{Cwd: *cwd, Force: *force, CIDoctor: *doctor, Remember: *remember, AI: *ai, RetentionDays: *days})
	if err != nil {
		return fail(stderr, *jsonOut, "init", err)
	}
	if *jsonOut {
		_ = jsonout.Write(stdout, result)
	} else {
		fmt.Fprint(stdout, initcmd.Human(result))
	}
	if !result.OK {
		return exitcode.Error
	}
	return exitcode.OK
}

func runVisualDiff(args []string, global globalFlags, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("visual-diff", flag.ContinueOnError)
	opt := visualdiff.Options{FailOnDiff: true, FailOnNoTargets: true, WaitMS: 150}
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
	if code, ok := parseFlags(fs, args, stdout, stderr, jsonOut); !ok {
		return code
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
	githubx.WriteOutput("targets", fmt.Sprintf("%d", len(report.Results)))
	githubx.WriteOutput("failures", fmt.Sprintf("%d", report.Failures))
	githubx.WriteOutput("output-dir", report.OutputDir)
	if *jsonOut {
		_ = jsonout.Write(stdout, report)
	} else {
		printVisual(stdout, report)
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
}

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

func applyPRDefaults(base, head *string) {
	// Flags already default to origin/main and HEAD. GitHub Actions can override via env.
	if os.Getenv("GITHUB_BASE_REF") != "" && *base == "origin/main" {
		*base = "origin/" + os.Getenv("GITHUB_BASE_REF")
	}
}

func printVisual(w io.Writer, report visualdiff.Report) {
	fmt.Fprintf(w, "%s\n", term.Bold("visual-diff"))
	if report.Error != "" {
		fmt.Fprintf(w, "%s\n", term.Red(report.Error))
	}
	if len(report.Selected) > 0 {
		fmt.Fprintf(w, "selected %d target(s)\n", len(report.Selected))
		for _, s := range report.Selected {
			fmt.Fprintf(w, "  %s\n", s.ID)
		}
	}
	for _, r := range report.Results {
		status := r.Status
		switch r.Status {
		case "pass":
			status = term.Green(r.Status)
		case "fail":
			status = term.Red(r.Status)
		default:
			status = term.Yellow(r.Status)
		}
		fmt.Fprintf(w, "  %s  %s  %d px  %.3f%%\n", status, r.ID, r.DiffPixels, r.MismatchRatio*100)
		if r.Message != "" {
			fmt.Fprintf(w, "    %s\n", r.Message)
		}
	}
	if report.Failures == 0 && report.Error == "" {
		fmt.Fprintln(w, term.Green("pass"))
	} else {
		fmt.Fprintf(w, "%s (%d failure(s))\n", term.Red("fail"), report.Failures)
	}
}

func printJev(w io.Writer, report jevlint.Report) {
	fmt.Fprintf(w, "%s\n", term.Bold("jev-lint"))
	if report.JevSkipped {
		reason := report.JevSkipReason
		if reason == "" {
			reason = "no API key configured"
		}
		fmt.Fprintln(w, term.Dim("Jev skipped ("+reason+"). Deterministic rules still ran."))
	} else if report.JevProvider != "" {
		fmt.Fprintf(w, "%s\n", term.Dim("Jev provider "+report.JevProvider+" via "+report.JevWire))
	}
	if report.JevTruncated {
		fmt.Fprintln(w, term.Yellow("Warning: diff was truncated before Jev evaluation."))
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

func fail(stderr io.Writer, jsonOut bool, command string, err error) int {
	if jsonOut {
		_ = jsonout.Write(stderr, struct {
			OK      bool   `json:"ok"`
			Command string `json:"command"`
			Error   string `json:"error"`
		}{OK: false, Command: command, Error: err.Error()})
	} else {
		fmt.Fprintln(stderr, err.Error())
	}
	return exitcode.Error
}

func HasANSI(s string) bool {
	return strings.Contains(s, "\033[")
}
