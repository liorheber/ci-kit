package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/liorheber/ci-kit/internal/cidoctor"
	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/jsonout"
)

func newCIDoctor(global globalFlags) commandSpec {
	const command = "ci-doctor"
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	opt := cidoctor.Options{}
	fs.BoolVar(&opt.Source, "source", false, "include up to nine lines of the implicated file at the failed commit with --ai")
	fs.BoolVar(&opt.AI, "ai", false, "send filtered diagnostics and related outcomes to configured model providers")
	fs.StringVar(&opt.LLM, "llm", "", "diagnosis provider with --ai (auto, openai, anthropic, vercel, off)")
	fs.StringVar(&opt.Jev, "jev", "", "scoring provider with --ai (auto, typesafe, vercel, off)")
	fs.StringVar(&opt.Model, "model", "", "override the diagnosis model")
	fs.StringVar(&opt.JevModel, "jev-model", "", "override the Jev model")
	fs.IntVar(&opt.RetentionDays, "retention-days", 0, "preview cleanup with --history or remove old followed-up records with --remember (0 disables)")
	fs.StringVar(&opt.Run, "run", "", "GitHub Actions run URL or numeric ID")
	fs.IntVar(&opt.Attempt, "attempt", 0, "diagnose a specific workflow run attempt, read-only (default latest)")
	fs.StringVar(&opt.Repo, "repo", "", "OWNER/REPO for a numeric ID (defaults to GITHUB_REPOSITORY)")
	fs.Int64Var(&opt.Inline, "inline", 0, "diagnose only the current job by check run ID (read-only)")
	fs.BoolVar(&opt.History, "history", false, "show repository history or similar failures for --run")
	fs.BoolVar(&opt.Remember, "remember", false, "record this completed run on the ci-doctor-history branch")
	fs.StringVar(&opt.Note, "note", "", "attach a short maintainer note to the failure or its observed recovery with --remember")
	fs.StringVar(&opt.Log, "log", "", "inspect a saved failure log (offline unless --ai), or - for stdin")
	fs.StringVar(&opt.Cwd, "cwd", global.cwd, "working directory for --log")
	fs.StringVar(&opt.Token, "github-token", "", "GitHub token (prefer GITHUB_TOKEN or GH_TOKEN)")
	fs.BoolVar(&opt.Apply, "apply", false, "allow one retry or a draft fix PR for an eligible run")
	fs.StringVar(&opt.FixBranch, "fix-branch", "", "use an existing remote fix branch for a draft PR and disable retries")
	jsonOut := fs.Bool("json", global.jsonOut, "print machine-readable JSON")
	markdown := fs.Bool("markdown", false, "print a Markdown report")
	summary := fs.Bool("summary", false, "append Markdown to GITHUB_STEP_SUMMARY")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: ci-kit ci-doctor (--run URL | --repo OWNER/REPO --run ID | --log FILE | --history --repo OWNER/REPO) [flags]\n\nRead-only unless --apply or --remember is set. A failed run still exits 1 after a request.\n\n")
		fs.PrintDefaults()
	}
	return commandSpec{flags: fs, json: jsonOut, execute: func(stdout, stderr io.Writer) int {
		explicitAttempt := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "attempt" {
				explicitAttempt = true
			}
		})
		if explicitAttempt && opt.Attempt <= 0 {
			return fail(stderr, *jsonOut, command, errors.New("--attempt must be positive"))
		}
		if *jsonOut && *markdown {
			return fail(stderr, *jsonOut, command, errors.New("use named flags and select at most one of --json and --markdown"))
		}
		if *summary && os.Getenv("GITHUB_STEP_SUMMARY") == "" {
			return fail(stderr, *jsonOut, command, errors.New("--summary requires GITHUB_STEP_SUMMARY"))
		}
		r, err := cidoctor.Run(opt)
		if err != nil {
			return fail(stderr, *jsonOut, command, err)
		}
		if *summary {
			f, err := os.OpenFile(os.Getenv("GITHUB_STEP_SUMMARY"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				return fail(stderr, *jsonOut, command, err)
			}
			_, err = io.WriteString(f, r.Render(true))
			closeErr := f.Close()
			if err = errors.Join(err, closeErr); err != nil {
				return fail(stderr, *jsonOut, command, err)
			}
		}
		githubx.WriteOutput("decision", r.Decision)
		githubx.WriteOutput("action", r.Action)
		githubx.WriteOutput("pr-url", r.PRURL)
		if *jsonOut {
			err = jsonout.Write(stdout, r)
		} else {
			_, err = io.WriteString(stdout, r.Render(*markdown))
		}
		if err != nil {
			return fail(stderr, *jsonOut, command, err)
		}
		if !r.OK {
			return exitcode.Findings
		}
		return exitcode.OK
	}}
}
