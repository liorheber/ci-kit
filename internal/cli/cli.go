package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/initcmd"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/schema"
	"github.com/liorheber/ci-kit/internal/version"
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
	case "schema":
		return runSchema(cmdArgs, global, stdout, stderr)
	default:
		if spec := newCommand(cmd, global); spec.flags != nil {
			if code, ok := parseFlags(spec.flags, cmdArgs, stdout, stderr, spec.json); !ok {
				return code
			}
			if spec.flags.NArg() > 0 {
				return fail(stderr, wantsJSON(*spec.json, cmdArgs), spec.flags.Name(), fmt.Errorf("unexpected argument %q", spec.flags.Arg(0)))
			}
			return spec.execute(stdout, stderr)
		}
		if wantsJSON(global.jsonOut, rest) {
			return fail(stderr, true, "ci-kit", fmt.Errorf("unknown command %q", cmd))
		}
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", cmd, usage())
		return exitcode.Error
	}
}

// Register flags separately from execution. Agent discovery and normal
// invocations use the same definitions, with no Git, file or network access.
type commandSpec struct {
	flags   *flag.FlagSet
	json    *bool
	execute func(stdout, stderr io.Writer) int
}

func newCommand(name string, global globalFlags) commandSpec {
	switch name {
	case "version", "--version", "-v":
		return newVersion(global)
	case "init":
		return newInit(global)
	case "license":
		return newLicense(global)
	case "prove":
		return newProve(global)
	case "test-check":
		return newTestCheck(global)
	case "visual-diff":
		return newVisualDiff(global)
	case "lint", "jev-lint":
		return newLint(name, global)
	case "pr-brief":
		return newPRBrief(global)
	case "release":
		return newRelease(global)
	case "ci-doctor":
		return newCIDoctor(global)
	default:
		return commandSpec{}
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
	return `ci-kit — CI tools for new tests, visual diffs, license and policy checks, PR briefs, release notes and CI diagnosis

Usage:
  ci-kit <command> [flags]

Commands:
  prove         Compare trusted revisions on recorded and generated calls
  test-check    Run a change's new tests on the old code, then repeat them
  visual-diff   Locate changed regions in affected stories or a PNG pair
  license       Check Go and npm dependencies against license requirements
  lint          Check changed lines and explain policy decisions (alias jev-lint)
  pr-brief      Prioritize changed lines, affected callers and test gaps
  release       Prepare release notes, check migrations and manage drafts
  ci-doctor     Diagnose failed GitHub Actions jobs and propose a rerun or fix
  init          Set up PR checks or preview with init --dry-run
  schema        Print command schemas or the YAML policy schema (schema config)
  version       Print version

Global:
  --json        Machine-readable JSON, no ANSI
  --cwd DIR     Run as if started in DIR

Review reports:
  --report-dir DIR    Save Markdown and light and dark SVGs
  --summary           Append a GitHub Actions job summary
  --publish-assets    Embed SVGs with --comment on trusted PRs (except ci-doctor)

Exit codes:
  0  pass
  1  findings or visual diff exceeded threshold
  2  invalid config or runtime error

Run ci-kit <command> --help for command flags.
`
}

func newVersion(global globalFlags) commandSpec {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	return commandSpec{flags: fs, json: jsonOut, execute: func(stdout, stderr io.Writer) int {
		info := version.Current()
		if *jsonOut {
			_ = jsonout.Write(stdout, info)
			return exitcode.OK
		}
		fmt.Fprintf(stdout, "ci-kit %s (%s)\n", info.Version, info.Commit)
		return exitcode.OK
	}}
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
	if fs.NArg() > 1 {
		return fail(stderr, *jsonOut, "schema", errors.New("provide one command name"))
	}
	if command == "config" {
		fmt.Fprint(stdout, config.Schema)
		return exitcode.OK
	}
	all := schema.All()
	for name, desc := range all {
		if command != "" && command != name {
			continue
		}
		spec := newCommand(name, globalFlags{cwd: "."})
		if spec.flags != nil {
			desc.DescribeFlags(spec.flags)
		}
		all[name] = desc
	}
	var payload any = all
	if command != "" {
		desc, ok := all[command]
		if !ok {
			return fail(stderr, *jsonOut, "schema", fmt.Errorf("unknown command %q; use %s", command, strings.Join(append(schema.Commands(), "config"), ", ")))
		}
		payload = desc
	}
	fmt.Fprint(stdout, schema.MustJSON(payload))
	return exitcode.OK
}

func newInit(global globalFlags) commandSpec {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	jsonOut := fs.Bool("json", global.jsonOut, "print JSON")
	cwd := fs.String("cwd", global.cwd, "working directory")
	force := fs.Bool("force", false, "overwrite existing files")
	dryRun := fs.Bool("dry-run", false, "preview files and repository suggestions without writing anything")
	offline := fs.Bool("offline", false, "switch an unmodified PR workflow back to offline checks")
	ai := fs.Bool("ai", false, "wire named Actions secrets for trusted PRs (diff and review metadata) or CI Doctor (filtered evidence)")
	days := fs.Int("retention-days", 0, "remove old followed-up CI history records with --ci-doctor --remember")
	doctor := fs.Bool("ci-doctor", false, "scaffold only a GitHub Actions failure watchdog")
	remember := fs.Bool("remember", false, "allow the watchdog to record outcomes on a separate history branch")
	return commandSpec{flags: fs, json: jsonOut, execute: func(stdout, stderr io.Writer) int {
		result, err := initcmd.Run(initcmd.Options{
			Cwd: *cwd, Force: *force, DryRun: *dryRun, AI: *ai, Offline: *offline,
			CIDoctor: *doctor, Remember: *remember, RetentionDays: *days,
		})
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
	}}
}

func applyPRDefaults(base, head *string) {
	// Flags already default to origin/main and HEAD. GitHub Actions can override via env.
	if os.Getenv("GITHUB_BASE_REF") != "" && *base == "origin/main" {
		*base = "origin/" + os.Getenv("GITHUB_BASE_REF")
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
