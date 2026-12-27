package cli

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/prove"
)

func newProve(global globalFlags) commandSpec {
	fs := flag.NewFlagSet("prove", flag.ContinueOnError)
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	var o prove.Options
	fs.StringVar(&o.Cwd, "cwd", global.cwd, "working directory")
	fs.StringVar(&o.Base, "base", "origin/main", "old commit or ref (use the PR base SHA)")
	fs.StringVar(&o.Head, "head", "HEAD", "new commit or ref")
	fs.Var((*gatePath)(&o.Gate), "gate", "require stable calls from a repository-relative JSONL file in the base commit")
	fs.StringVar(&o.Inputs, "inputs", "", "local JSONL calls to prioritize (path, function, args and optional kwargs, setup or prior_args)")
	fs.StringVar(&o.Chosen, "chosen", "", "local JSONL calls selected by a reviewer or coding agent, in the --inputs format")
	fs.StringVar(&o.Proposals, "proposals", "", "local JSONL suggestions to probe offline, skipping calls rejected on the base")
	fs.BoolVar(&o.Minimize, "minimize", false, "try shorter inputs that replay the same two outcomes")
	fs.BoolVar(&o.Explore, "explore", false, "try new combinations of accepted inputs offline, guided by line hits in Python and JavaScript")
	fs.StringVar(&o.Agent, "agent", "", "use fx with --ai for iterative investigation and sandboxed probes")
	fs.BoolVar(&o.AI, "ai", false, "enable authorized model requests and run proposed JSON calls unless --llm off")
	fs.StringVar(&o.LLM, "llm", "", "input provider with --ai (vercel, openai, anthropic, claude-cli, or off for review only)")
	fs.StringVar(&o.Model, "model", "", "override the input model with --ai (default amazon/ergo-1.0 on vercel)")
	fs.IntVar(&o.AIRounds, "ai-rounds", 2, "maximum model batches with --ai (1–3 or 1–6 with --agent fx, up to 12 calls each)")
	fs.StringVar(&o.DecisionProvider, "decision-provider", "", "with --ai, send filtered source and change categories to Jev for advisory ranking (typesafe, vercel, off)")
	fs.StringVar(&o.DecisionModel, "decision-model", "", "override the advisory ranking model")
	fs.BoolVar(&o.SharePRBody, "share-pr-body", false, "also send the --pr-body text to the selected decision provider")
	fs.StringVar(&o.Record, "record", "", "capture calls from a committed Python or Node script, pytest:path or go:directory on the base")
	fs.BoolVar(&o.Sequence, "sequence", false, "replay ordered calls in one module from --inputs or a recorded Python or Node script")
	fs.StringVar(&o.SaveContract, "save-contract", "", "save confirmed changes with base expectations to a new private JSONL file for review")
	fs.StringVar(&o.SaveInputs, "save-inputs", "", "write compared calls to a new private JSONL file (may contain sensitive data)")
	fs.BoolVar(&o.IncludeRejected, "include-rejected", false, "include proposed and generated calls that throw on the base revision")
	fs.BoolVar(&o.ResolveJS, "resolve-js", false, "try extensionless local JavaScript imports and package subpaths using a Node ESM loader")
	fs.StringVar(&o.GoImport, "go-import", "", "build legacy Go repositories under this GOPATH import path, disabling modules")
	fs.BoolVar(&o.NodeModules, "node-modules", false, "let both revisions resolve dependencies from the checkout's trusted node_modules")
	fs.StringVar(&o.Description, "pr-body", "", "local PR description file for possible mention matches")
	fs.StringVar(&o.Replay, "replay", "", "run only the encoded call from a report")
	fs.BoolVar(&o.RecordedOnly, "recorded-only", false, "compare only calls from --inputs, --chosen, --proposals or --record")
	fs.StringVar(&o.Sandbox, "sandbox", "", "isolate each revision in a local Docker runtime image (sha256:...)")
	fs.StringVar(&o.HeadSandbox, "head-sandbox", "", "use a separate local image ID for the head revision (requires --sandbox)")
	fs.BoolVar(&o.Trust, "trust", false, "execute both trusted revisions with local permissions (no sandbox)")
	fs.BoolVar(&o.DryRun, "dry-run", false, "preview candidate files without executing repository code")
	timeout := fs.String("timeout", "110s", "total comparison time budget (e.g. 90s)")
	fs.IntVar(&o.MaxInputs, "max-inputs", 2048, "maximum unique calls per function (1–10000)")
	return commandSpec{flags: fs, json: jsonOut, execute: func(stdout, stderr io.Writer) int {
		applyPRDefaults(&o.Base, &o.Head)
		var err error
		o.Timeout, err = time.ParseDuration(*timeout)
		if err != nil {
			return fail(stderr, *jsonOut, "prove", fmt.Errorf("invalid --timeout: %w", err))
		}
		r, err := prove.Run(o)
		if err != nil {
			return fail(stderr, *jsonOut, "prove", err)
		}
		if *jsonOut {
			if err = jsonout.Write(stdout, r); err != nil {
				return fail(stderr, true, "prove", err)
			}
		} else {
			fmt.Fprint(stdout, prove.Human(r))
		}
		if len(r.Changes) > 0 {
			return exitcode.Findings
		}
		if !r.OK {
			return exitcode.Error
		}
		return exitcode.OK
	}}
}

// Empty CI variables and duplicate flags must not disable a required check.
type gatePath string

func (p *gatePath) Get() any       { return string(*p) }
func (p *gatePath) String() string { return string(*p) }
func (p *gatePath) Set(path string) error {
	if path == "" || *p != "" {
		return fmt.Errorf("provide one nonempty --gate path")
	}
	*p = gatePath(path)
	return nil
}
