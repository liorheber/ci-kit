package cidoctor

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/liorheber/ci-kit/internal/term"
)

var (
	timestamp       = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z\s+`)
	credential      = regexp.MustCompile(`(?i)authorization\b|\b(?:bearer|basic)\s+\S+|(?:token|secret(?:[_-]?key)?|password|passwd|credential|private[_-]?key|api[_-]?key|signature|access[_-]?key(?:_id)?)["']?\s*[:=]|://\S+[@?]|gh[pousr]_|github_pat_|xox[baprs]-|sk-(?:(?:ant|proj|svcacct)-)?[a-z0-9_-]{12}|AKIA[A-Z0-9]{16}|eyJ[\w-]+\.[\w-]+\.|BEGIN .*PRIVATE KEY`)
	gofmtList       = regexp.MustCompile(`\bgofmt\s+-l\b`)
	scriptFailure   = regexp.MustCompile(`^(?:test[-_][a-z0-9_.-]+|e2e|smoke[-_]test): .+`)
	goTestName      = regexp.MustCompile(`^--- FAIL: (Test[A-Za-z0-9_]{1,80})(?: |/|$)`)
	goTestDetail    = regexp.MustCompile(`^\s*[^\s:]+_test\.go:\d+:`)
	workflowCommand = regexp.MustCompile(`:{2,}`)
	unknownError    = regexp.MustCompile(`(?i)^(?:error:|fatal:|npm (?:err!|error) code |panic:)`)
)

// clean limits data exposed from untrusted job metadata and log excerpts.
// Suppress the whole line on likely credentials, including signed URLs.
func clean(s string) string {
	if len(s) > 4096 {
		return "[long line omitted]"
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, term.StripANSI(s))
	if credential.MatchString(s) {
		return "[redacted]"
	}
	s = workflowCommand.ReplaceAllString(strings.ReplaceAll(strings.TrimSpace(s), "##[", "# ["), ": :")
	if r := []rune(s); len(r) > 200 {
		return string(r[:199]) + "…"
	}
	return s
}

var (
	accessError = regexp.MustCompile(`(?:secret|credential|token|environment variable).*(?:missing|not (?:set|found|provided)|required)|(?:missing|required) .*(?:secret|credential|token)`)
	testError   = regexp.MustCompile(`--- fail: |^fail\s+.*\.(test|spec)\.|\bfailed .+::|assertionerror|assertion failed|[1-9]\d* tests? failed\b|^tests:\s+[1-9]\d* failed|^panic: test timed out`)
	buildError  = regexp.MustCompile(`error ts\d+|error\[e\d+\]|syntax error|syntaxerror:|modulenotfounderror|fatal error: .*no such file`)
	lintError   = regexp.MustCompile(`\beslint\b.*[1-9]\d* errors?\b|\d+:\d+\s+error\s+|code style issues found|\bprettier\b.*failed|\b(?:lint|linting) failed`)
	remoteError = regexp.MustCompile(`\b(?:502 bad gateway|503 service unavailable|504 gateway time.?out)\b|(?:returned error: |http(?:/\d(?:\.\d)?)? |npm (?:err!|error) code e)50[234]\b`)
)

func has(s string, phrases ...string) bool {
	for _, phrase := range phrases {
		if strings.Contains(s, phrase) {
			return true
		}
	}
	return false
}

// Keep literal checks ahead of the more expensive patterns on noisy logs.
func classify(line string) Finding {
	s := strings.ToLower(line)
	switch {
	case has(s, "chrome screenshot timed out"):
		return Finding{Category: "timeout", Decision: "review", Advice: "Check Chrome startup and runner load. Reproduce with fewer parallel captures before adjusting the timeout."}
	case strings.HasPrefix(s, "error: visual comparison failed for "):
		return Finding{Category: "visual", Decision: "review", Advice: "The comparison did not finish. Check the visual-review report for per-capture errors before reviewing any screenshots."}
	case scriptFailure.MatchString(s):
		advice := "Reproduce the failing script check on this commit and compare its expected and actual behavior."
		if has(s, "without pinned version", "unpinned version", "version is not pinned") {
			advice = "Check the installer’s selected build path and verify the version passed to the tool."
		}
		return Finding{Category: "test", Decision: "fix", Advice: advice}
	case has(s, "fail", "assertion", "panic:") && testError.MatchString(s):
		return Finding{Category: "test", Decision: "fix", Advice: "Reproduce the failing test on this commit. Check its assertions and fixtures before changing the code."}
	case has(s, "permission denied", "access denied", "resource not accessible", "unauthorized", "authentication failed", "forbidden", "invalid credentials", "input required and not supplied") ||
		has(s, "secret", "credential", "token", "environment variable") && accessError.MatchString(s):
		return Finding{Category: "access", Decision: "review", Advice: "Check the job permissions, environment secrets and whether the event can access them."}
	case has(s, "no space left on device", "out of memory", "oomkilled", "heap limit", "exit code 137"):
		return Finding{Category: "resources", Decision: "review", Advice: "Check runner memory and disk usage. Free space or resize the runner before retrying."}
	case has(s, "upgrade failed", "deployment failed", "exceeded its progress deadline", "failed to deploy") || has(s, "rollout") && has(s, "failed"):
		return Finding{Category: "deployment", Decision: "review", Advice: "Check rollout events and the current release state before retrying a deployment."}
	case has(s, "err_pnpm_outdated_lockfile", "lockfile needs to be updated", "lockfile is not up to date", "updates to go.mod needed", "missing go.sum entry", "unable to resolve dependency tree") ||
		has(s, "package-lock.json") && has(s, "in sync"):
		return Finding{Category: "dependencies", Decision: "fix", Advice: "Resolve the dependency mismatch using the CI toolchain and commit the updated manifest and lockfile."}
	case has(s, "cannot find module", "cannot find symbol") || has(s, "error") && buildError.MatchString(s) ||
		has(s, ".go:") && has(s, "undefined:", "cannot ", "not used", "too many arguments", "not enough arguments", "found packages"):
		return Finding{Category: "build", Decision: "fix", Advice: "Run the build at this commit and correct the first compiler or import error."}
	case has(s, "lint", "error", "code style issues found", "prettier") && lintError.MatchString(s):
		return Finding{Category: "lint", Decision: "fix", Advice: "Run the repository lint and formatting checks locally and commit the corrections."}
	case has(s, "retrying", "warning:", "warn ", "expected ", "mock ", "echo ", "retry succeeded"):
		return Finding{}
	case has(s, "runner has lost communication", "lost communication with the runner", "lost communication with runner"):
		return Finding{Category: "transient", Decision: "rerun", Advice: "Check that the runner is online and has capacity before retrying."}
	case has(s, "503") && remoteError.MatchString(s) && has(s, "registry.npmjs.org"):
		return Finding{Category: "transient", Decision: "rerun", Advice: "The npm registry returned a server error (HTTP 503). Wait for recovery."}
	case has(s, "50") && remoteError.MatchString(s):
		return Finding{Category: "transient", Decision: "rerun", Advice: "Wait for the upstream service to recover from the server error."}
	case has(s, "eai_again", "econnreset", "etimedout", "connection reset by peer", "tls handshake timeout", "temporary failure in name resolution"):
		return Finding{Category: "transient", Decision: "rerun", Advice: "Check DNS and network access from the runner before retrying."}
	}
	return Finding{}
}

func logLine(line string) string {
	if strings.Contains(line, "\x1b") {
		line = term.StripANSI(line)
	}
	return strings.TrimSpace(strings.TrimPrefix(line, timestamp.FindString(line)))
}

// A filename is actionable only in a gofmt -l listing or in an explicit
// per-file diagnostic. Never extract paths from arbitrary command text.
func formatPath(line string, listing bool) string {
	path, message, hasMessage := strings.Cut(line, ":")
	path = strings.TrimPrefix(path, "./")
	if !strings.HasSuffix(path, ".go") || len(path) > 512 || !safeGoPath(path) || credential.MatchString(path) {
		return ""
	}
	if listing && !hasMessage || has(message, "(gofmt)", "needs gofmt", "not `gofmt`") {
		return path
	}
	return ""
}

func diagnose(log string) Finding {
	unknown := Finding{Category: "unknown", Decision: "review", Advice: "Inspect the failed step and its annotations. The logs do not identify a reliable cause."}
	var found Finding
	var exitCode string
	var script, listing bool
	for log != "" {
		var line string
		line, log, _ = strings.Cut(log, "\n")
		line = logLine(line)
		// GitHub echoes the script and environment before running a step.
		// Commands are not evidence. A later step invalidates a stale retry.
		if strings.HasPrefix(line, "##[group]Run ") {
			found = Finding{}
			script, listing = true, false
		}
		if script {
			listing = listing || gofmtList.MatchString(line)
			script = line != "##[endgroup]"
			continue
		}
		if line == "" || strings.HasPrefix(line, "##[warning]") || strings.HasPrefix(line, "##[debug]") {
			continue
		}
		annotated := strings.HasPrefix(line, "##[error]")
		line = strings.TrimSpace(strings.TrimPrefix(line, "##[error]"))
		if strings.HasPrefix(line, "Process completed with exit code ") && !strings.Contains(line, "code 137") {
			exitCode = clean(line)
			continue
		}
		if path := formatPath(line, listing); path != "" {
			if found.Category != "gofmt" {
				found = Finding{Category: "gofmt", Decision: "fix", Evidence: clean(line), Advice: "Run gofmt -w on the listed files and commit the formatting changes."}
			}
			if !slices.Contains(found.Files, path) {
				if len(found.Files) == maxFormatFiles {
					found.Category = "lint"
					found.Files = nil
					found.Advice = "Too many files for an automatic fix. Run gofmt locally on the flagged files and commit the changes."
					return found
				}
				found.Files = append(found.Files, strings.Clone(path))
			}
			continue
		}
		f := classify(line)
		switch f.Decision {
		case "":
			if (annotated || unknownError.MatchString(line)) && unknown.Evidence == "" {
				unknown.Evidence = clean(line)
			}
		case "rerun":
			// A concrete failure elsewhere in the job takes precedence.
			if found.Category != "gofmt" {
				found = f
				found.Evidence = clean(line)
			}
		default:
			if m := goTestName.FindStringSubmatch(line); f.Category == "test" && m != nil && !credential.MatchString(m[1]) {
				f.Advice = "Reproduce with `go test ./... -run '^" + m[1] + "$'` on this commit."
				detail, _, _ := strings.Cut(log, "\n")
				if detail = logLine(detail); goTestDetail.MatchString(detail) {
					line += "  " + detail
				}
			}
			f.Evidence = clean(line)
			return f
		}
	}
	if found.Category != "" && unknown.Evidence == "" {
		return found
	}
	if exitCode != "" && unknown.Evidence == "" {
		unknown.Evidence = exitCode
		unknown.Advice = "Check the first error above the exit code and the step annotations."
	}
	return unknown
}
