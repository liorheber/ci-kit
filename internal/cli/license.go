package cli

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/license"
	"github.com/liorheber/ci-kit/internal/rich"
)

type requirements []string

func (q *requirements) Set(value string) error { *q = append(*q, value); return nil }
func (q *requirements) String() string         { return strings.Join(*q, ", ") }
func (q *requirements) Get() any               { return q.String() }

func newLicense(global globalFlags) commandSpec {
	fs := flag.NewFlagSet("license", flag.ContinueOnError)
	var o license.Options
	var output rich.Options
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON with every dependency and decision")
	markdown := fs.Bool("markdown", false, "print a Markdown review")
	fs.StringVar(&o.Cwd, "cwd", global.cwd, "working directory")
	fs.StringVar(&o.Base, "base", "", "only dependencies added or changed since this Git ref (default: full working tree)")
	fs.StringVar(&o.Config, "config", "", "policy YAML path (defaults to .ci-kit.yml or legacy paths)")
	fs.StringVar(&o.Context, "context", "", "override the policy's usage and distribution context")
	fs.Var((*requirements)(&o.Require), "require", "add a plain-language requirement, including for preapproved licenses (repeatable)")
	fs.BoolVar(&o.Strict, "strict", false, "fail on unresolved reviews and coverage gaps too")
	fs.BoolVar(&o.Offline, "offline", false, "enforce offline operation (already the default without --ai)")
	fs.BoolVar(&o.AI, "ai", false, "share local license text, context and criteria with Jev")
	fs.StringVar(&o.Provider, "provider", "auto", "Jev provider for --ai: auto, typesafe or vercel")
	fs.IntVar(&o.MaxRequests, "max-requests", 50, "limit Jev requests per scan (1–500)")
	fs.StringVar(&o.Notices, "notices", "", "create a draft notices file from local evidence (full scan, no overwrite)")
	output.Flags(fs, false)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), `Usage of license:
Check Go and npm dependencies against your license policy.

  ci-kit license --offline
  ci-kit license --base origin/main --strict --json
  ci-kit license --ai --require "Commercial use must be permitted."

Review items are advisory unless --strict or license.unknown is fail.
Use --ai only when license text, context and criteria may be shared.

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
		r, err := license.Run(o)
		if err != nil {
			return failure(err)
		}
		if output.Summary || output.Dir != "" {
			if _, err := output.Write(o.Cwd, "", "", r.View(), r.Render(true)); err != nil {
				return failure(err)
			}
		}
		githubx.WriteOutput("status", r.Status)
		githubx.WriteOutput("checked", strconv.Itoa(r.Summary.Checked))
		githubx.WriteOutput("allowed", strconv.Itoa(r.Summary.Allowed))
		githubx.WriteOutput("blocked", strconv.Itoa(r.Summary.Blocked))
		githubx.WriteOutput("review", strconv.Itoa(r.Summary.Review))
		githubx.WriteOutput("warnings", strconv.Itoa(r.Summary.Warnings))
		githubx.WriteOutput("decision-requests", strconv.Itoa(r.Decision.Requests))
		switch {
		case *jsonOut:
			err = jsonout.Write(stdout, r)
		case *markdown:
			_, err = fmt.Fprint(stdout, rich.Insert(r.Render(true), r.View().Overview()))
		default:
			_, err = fmt.Fprint(stdout, r.Render(false))
		}
		if err != nil {
			return failure(fmt.Errorf("write report: %w", err))
		}
		if !r.OK {
			return exitcode.Findings
		}
		return exitcode.OK
	}}
}
