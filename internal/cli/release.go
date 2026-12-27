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
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/release"
)

func newRelease(global globalFlags) commandSpec {
	const command = "release"
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	var opt release.Options
	jsonOut := fs.Bool("json", global.jsonOut, "print the full structured report")
	markdown := fs.Bool("markdown", false, "print only the release notes as Markdown")
	report := fs.Bool("report", false, "print the review summary with evidence as Markdown")
	comment := fs.Bool("comment", false, "update the release preview comment for the matching GitHub PR event")
	summary := fs.Bool("summary", false, "append the review to GITHUB_STEP_SUMMARY")
	fs.StringVar(&opt.Cwd, "cwd", global.cwd, "Git working directory")
	fs.StringVar(&opt.Repo, "repo", "", "GitHub OWNER/REPO for PR lookup, links and writes")
	fs.StringVar(&opt.Since, "since", "", "exclusive base ref (default nearest first-parent version tag)")
	fs.StringVar(&opt.Head, "head", "", "inclusive head ref (default HEAD)")
	fs.StringVar(&opt.Tag, "tag", "", "target release version such as v1.2.0")
	fs.IntVar(&opt.PR, "pr", 0, "compare one GitHub pull request using locally available commits")
	fs.StringVar(&opt.Audience, "audience", "developers", "developers, customers or internal")
	fs.BoolVar(&opt.Check, "check", false, "exit 1 on blockers or an empty selection")
	fs.BoolVar(&opt.Draft, "draft", false, "create or update a verified ci-kit GitHub draft when ready (requires --tag)")
	fs.BoolVar(&opt.Labels, "labels", false, "sync managed release labels on --pr")
	fs.BoolVar(&opt.History, "history", false, "read release history and reuse approved edits")
	fs.BoolVar(&opt.Remember, "remember", false, "read and write release snapshots and edits on ci-kit-releases")
	fs.StringVar(&opt.Token, "github-token", "", "GitHub token (prefer GITHUB_TOKEN or GH_TOKEN)")
	// Register string flags for discovery. Collect repeated edits when parsing.
	edits := map[string]*[]string{"edit": &opt.Edits, "migration": &opt.Migrations}
	for key, values := range edits {
		fs.Var(&releaseLines{values}, key, "SHA=text override for this "+key+" (repeatable, persisted only with --remember)")
	}
	opt.Review.Flags(fs)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "Usage: ci-kit release [--since TAG | --pr NUMBER] [--audience developers|customers|internal]\n\nRead-only by default. Use --check for CI, --markdown for release copy or --report for reviewers.\n\n")
		fs.PrintDefaults()
	}
	return commandSpec{flags: fs, json: jsonOut, execute: func(stdout, stderr io.Writer) int {
		if *jsonOut && (*markdown || *report) || *markdown && *report {
			return fail(stderr, *jsonOut, command, errors.New("select one of --json, --markdown or --report"))
		}
		specifiedPR := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "pr" {
				specifiedPR = true
			}
		})
		if specifiedPR && opt.PR <= 0 {
			return fail(stderr, *jsonOut, command, errors.New("--pr requires a positive number"))
		}
		if *summary && os.Getenv("GITHUB_STEP_SUMMARY") == "" {
			return fail(stderr, *jsonOut, command, errors.New("--summary requires GITHUB_STEP_SUMMARY"))
		}
		if *comment {
			event := githubx.ReadPullRequest()
			if event == nil || opt.PR <= 0 || event.Number != opt.PR || (opt.Repo != "" && !strings.EqualFold(opt.Repo, event.Owner+"/"+event.Repo)) {
				return fail(stderr, *jsonOut, command, errors.New("--comment requires --pr matching the GitHub pull request event and repository"))
			}
		}
		r, err := release.Run(opt)
		if err != nil {
			return fail(stderr, *jsonOut, command, err)
		}
		if *summary {
			f, e := os.OpenFile(os.Getenv("GITHUB_STEP_SUMMARY"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if e != nil {
				return fail(stderr, *jsonOut, command, e)
			}
			_, e = io.WriteString(f, r.Summary())
			if e = errors.Join(e, f.Close()); e != nil {
				return fail(stderr, *jsonOut, command, e)
			}
		}
		if *comment {
			r.Comment = githubx.CommentWithReport("release", r.CommentMarkdown(), opt.Token, githubx.ReportArtifact{
				Head: r.Scope.Head, Name: "ci-kit-release", Label: "View release notes and sources",
				Render: r.Summary,
			})
			if r.Comment == "posted" || r.Comment == "updated" {
				r.Actions = append(r.Actions, "comment")
			} else if !*jsonOut {
				fmt.Fprintln(stderr, "Release preview comment unavailable")
			}
		}
		githubx.WriteOutput("ready", strconv.FormatBool(r.Quality.Ready))
		githubx.WriteOutput("blockers", strconv.Itoa(len(r.Quality.Blockers)))
		githubx.WriteOutput("entries", strconv.Itoa(len(r.Entries)))
		githubx.WriteOutput("draft-url", r.DraftURL)
		githubx.WriteOutput("notes", r.Notes)
		if opt.PR > 0 {
			githubx.WriteOutput("labels", strings.Join(r.Changes[0].Labels, ","))
		}
		switch {
		case *jsonOut:
			err = jsonout.Write(stdout, r)
		case *markdown:
			_, err = io.WriteString(stdout, r.Notes)
		case *report:
			_, err = io.WriteString(stdout, r.Summary())
		default:
			_, err = io.WriteString(stdout, r.Human())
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

type releaseLines struct{ dst *[]string }

func (v *releaseLines) String() string         { return "" }
func (v *releaseLines) Get() any               { return "" }
func (v *releaseLines) Set(value string) error { *v.dst = append(*v.dst, value); return nil }
