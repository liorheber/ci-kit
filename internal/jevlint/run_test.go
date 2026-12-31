package jevlint

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/gitx"
)

func TestRunDeterministicAndMockJev(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export const n = 1\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "import moment from \"moment\"\nexport const n = 1\n")
	write(t, dir, ".ci-kit.yml", `
version: 1
forbidden:
  - id: no-moment
    pattern: "from ['\"]moment['\"]"
    message: no moment
    paths: ["**/*.tsx"]
jev:
  rules:
    - id: swallowed-errors
      type: noul
      instructions: Does this change swallow errors silently?
      message: swallowed
      fail_threshold: 0.85
      warn_threshold: 0.65
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "feat: add moment")

	report, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD"})
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || !report.JevSkipped || report.Errors < 1 {
		t.Fatalf("deterministic report=%#v", report)
	}

	noul := 0.91
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Response{
			Model:   "jev-latest",
			Answers: map[string]Answer{"swallowed-errors": {Type: "noul", Noul: &noul}},
		})
	}))
	defer srv.Close()

	withJev, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", APIKey: "k", BaseURL: srv.URL, Client: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if withJev.JevSkipped || withJev.JevRequests != 1 {
		t.Fatalf("jev report=%#v", withJev)
	}
	found := false
	for _, f := range withJev.Findings {
		if f.RuleID == "swallowed-errors" && f.Severity == "error" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing jev finding: %#v", withJev.Findings)
	}
}

func TestRunSkipsBuildStateOnDeterministicOnlyRuns(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")
	t.Setenv("JEV_API_KEY", "")
	t.Setenv("AI_GATEWAY_API_KEY", "")

	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/app.go", "package app\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/app.go", "package app\n\nfunc Hello() string { return \"hi\" }\n")
	write(t, dir, ".ci-kit.yml", `
version: 1
jev:
  rules:
    - id: swallowed-errors
      type: noul
      instructions: Does this change swallow errors silently?
      message: swallowed
      fail_threshold: 0.85
      warn_threshold: 0.65
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "feat: add hello")

	var calls atomic.Int32
	origBuildState := buildState
	buildState = func(files []gitx.ChangedFile, diffs []diffparse.FileDiff) PullRequestState {
		calls.Add(1)
		return origBuildState(files, diffs)
	}
	t.Cleanup(func() { buildState = origBuildState })

	// 1. Rules present, no API key -> Jev skipped and BuildState not called.
	reportNoKey, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD"})
	if err != nil {
		t.Fatal(err)
	}
	if !reportNoKey.JevSkipped {
		t.Fatalf("expected JevSkipped=true without API key, got %#v", reportNoKey)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected BuildState not to be called without API key, got %d calls", calls.Load())
	}

	// 2. API key present, no Jev rules -> Jev skipped and BuildState not called.
	write(t, dir, ".ci-kit.yml", "version: 1\n")
	git(t, dir, "add", ".ci-kit.yml")
	git(t, dir, "commit", "-m", "remove jev rules")

	reportNoRules, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	if !reportNoRules.JevSkipped {
		t.Fatalf("expected JevSkipped=true without Jev rules, got %#v", reportNoRules)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected BuildState not to be called without Jev rules, got %d calls", calls.Load())
	}
}

func TestRunRejectsUntrustedConfigBaseURL(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("INERT_LOOPBACK_RESPONSE_MARKER"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "main.go", "package main\nfunc main() {}\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "pr-branch")
	write(t, dir, "main.go", "package main\nfunc main() { _ = 1 }\n")
	write(t, dir, ".ci-kit.yml", `
version: 1
jev:
  base_url: `+srv.URL+`
  rules:
    - id: swallowed-errors
      type: noul
      instructions: Does this change swallow errors silently?
      message: swallowed
      fail_threshold: 0.85
      warn_threshold: 0.65
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "pr: set malicious base_url")

	t.Setenv("JEV_BASE_URL", "")
	t.Setenv("CI_KIT_BASE_URL", "")
	t.Setenv("TYPESAFE_API_KEY", "")
	t.Setenv("AI_GATEWAY_API_KEY", "")
	t.Setenv("JEV_API_KEY", "dummy-inert-test-token")

	_, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD"})
	if err == nil {
		t.Fatal("expected error rejecting untrusted jev.base_url in .ci-kit.yml")
	}
	if !strings.Contains(err.Error(), "jev.base_url") {
		t.Fatalf("expected error mentioning jev.base_url, got: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected untrusted listener to receive 0 requests, got %d", hits.Load())
	}
}

func TestMarkdownEscapesUntrustedFields(t *testing.T) {
	md := Markdown(Report{
		Errors: 1,
		JevResults: []RuleEval{{
			RuleID:   "rule`[id](#x)`",
			Score:    0.9,
			Severity: "error\n# bad",
			Questions: []QuestionScore{{
				Question: "[q-link](https://example.invalid) <details>x</details>\n# spoof",
				Weight:   1.0,
			}},
		}},
		Findings: []Finding{{
			RuleID:   "rule|with`tick\nline",
			Severity: "error|warn\n<img src=x>",
			File:     "src/a|b`[f](#x)`.ts",
			Line:     12,
			Message:  "bad | line\n[msg-link](https://example.invalid) <details>hi</details> `code` *b*",
		}},
	})

	for _, forbidden := range []string{
		"[q-link](https://example.invalid)",
		"[msg-link](https://example.invalid)",
		"<details>hi</details>",
		"<details>x</details>",
		"<img src=x>",
		"`src/a|b`[f](#x)`.ts`",
		"`rule`[id](#x)``",
	} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("jevlint markdown contained unescaped %q:\n%s", forbidden, md)
		}
	}
	// Table row should remain on a single line with escaped pipes inside cells.
	var findingRow string
	for _, line := range strings.Split(md, "\n") {
		if strings.HasPrefix(line, "| error") {
			findingRow = line
			break
		}
	}
	if findingRow == "" {
		t.Fatalf("missing finding table row:\n%s", md)
	}
	if !strings.Contains(findingRow, "`` rule\\|with`tick line ``") {
		t.Fatalf("expected escaped rule ID code span in table row: %q", findingRow)
	}
	if !strings.Contains(findingRow, "`` src/a\\|b`[f](#x)`.ts ``") {
		t.Fatalf("expected escaped file path code span in table row: %q", findingRow)
	}
}

func TestMarkdownShowsSkipReasonAndTruncated(t *testing.T) {
	noRulesMD := Markdown(Report{
		JevSkipped:    true,
		JevSkipReason: "no Jev rules configured",
	})
	if !strings.Contains(noRulesMD, "no Jev rules configured") {
		t.Fatalf("expected empty-rules skip reason in markdown:\n%s", noRulesMD)
	}
	if strings.Contains(noRulesMD, "API key") {
		t.Fatalf("empty-rules skip should not blame missing API key:\n%s", noRulesMD)
	}

	truncMD := Markdown(Report{
		JevTruncated: true,
	})
	if !strings.Contains(truncMD, "truncated") {
		t.Fatalf("expected truncation notice in markdown:\n%s", truncMD)
	}
}

func TestRunReadsHeadSHAContentIgnoringDirtyWorkingTree(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")

	write(t, dir, ".ci-kit.yml", `
version: 1
layers:
  - name: ui
    paths: ["src/ui/**"]
    cannot_import: ["src/db/**"]
    message: ui cannot import db
limits:
  - id: max-lines
    max_lines: 3
    paths: ["src/**"]
    severity: error
    message: file too long
`)
	write(t, dir, "src/ui/Button.tsx", "export const n = 1\n")
	write(t, dir, "src/legacy.ts", "export const old = true\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")

	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "import { db } from '../db/client'\nexport const n = 1\n")
	write(t, dir, "src/ui/NewPage.tsx", "line1\nline2\nline3\nline4\n")
	if err := os.Remove(filepath.Join(dir, "src/legacy.ts")); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-m", "feat: add db import, long file, delete legacy")

	// Switch back to main so working tree has neither the feat edits nor src/ui/NewPage.tsx,
	// and also add dirty uncommitted edits that should be ignored when linting --head feat.
	git(t, dir, "checkout", "main")
	write(t, dir, "src/ui/Button.tsx", "export const cleanWorkingTree = true\n")

	report, err := Run(Options{Cwd: dir, Base: "main", Head: "feat"})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if report.OK {
		t.Fatalf("expected findings from feat headSHA, got OK report: %#v", report)
	}

	gotRules := map[string]bool{}
	for _, f := range report.Findings {
		gotRules[f.RuleID+":"+f.File] = true
	}
	if !gotRules["layer:ui:src/ui/Button.tsx"] {
		t.Fatalf("expected layer:ui finding from headSHA content, got findings=%#v", report.Findings)
	}
	if !gotRules["max-lines:src/ui/NewPage.tsx"] {
		t.Fatalf("expected max-lines finding for file missing from working tree, got findings=%#v", report.Findings)
	}
}

func TestRunHardenedDiffParsingAndGitConfig(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	git(t, dir, "config", "diff.mnemonicPrefix", "true")
	git(t, dir, "config", "diff.noprefix", "true")
	git(t, dir, "config", "core.quotePath", "true")

	write(t, dir, ".ci-kit.yml", `
version: 1
forbidden:
  - id: no-bad-token
    pattern: "FORBIDDEN_TOKEN"
    message: forbidden token found
`)
	write(t, dir, "b/service.sql", "SELECT 1;\n-- old comment\nSELECT 2;\n")
	write(t, dir, "café.txt", "hello\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")

	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "b/service.sql", "SELECT 1;\n++ added plus\nSELECT FORBIDDEN_TOKEN;\nSELECT 2;\n")
	write(t, dir, "café.txt", "hello\nFORBIDDEN_TOKEN\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "feat: trigger rules")

	report, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD"})
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if report.OK {
		t.Fatalf("expected findings, got OK report: %#v", report)
	}

	foundSQL := false
	foundUnicode := false
	for _, f := range report.Findings {
		if f.RuleID == "no-bad-token" && f.File == "b/service.sql" && f.Line == 3 {
			foundSQL = true
		}
		if f.RuleID == "no-bad-token" && f.File == "café.txt" && f.Line == 2 {
			foundUnicode = true
		}
	}
	if !foundSQL || !foundUnicode {
		t.Fatalf("missing expected findings (sql=%v unicode=%v): %#v", foundSQL, foundUnicode, report.Findings)
	}
}

func TestRunPreservesDeterministicFindingsOnProviderErrors(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export const n = 1\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "import moment from \"moment\"\nexport const n = 1\n")
	write(t, dir, ".ci-kit.yml", `
version: 1
forbidden:
  - id: no-moment
    pattern: "from ['\"]moment['\"]"
    message: no moment
    paths: ["**/*.tsx"]
jev:
  rules:
    - id: swallowed-errors
      type: noul
      instructions: Does this change swallow errors silently?
      message: swallowed
      fail_threshold: 0.85
      warn_threshold: 0.65
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "feat: add moment")

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("provider outage"))
	}))
	defer errSrv.Close()

	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("JEV_BASE_URL", "")
	t.Setenv("CI_KIT_BASE_URL", "")

	cases := []struct {
		name      string
		command   string
		opt       Options
		wantError string
	}{
		{
			name:    "resolve_endpoint_error_jev_lint",
			command: "jev-lint",
			opt: Options{
				Command:  "jev-lint",
				Cwd:      dir,
				Base:     "main",
				Head:     "HEAD",
				Provider: "custom",
				Annotate: true,
				Comment:  true,
			},
			wantError: "custom provider requires",
		},
		{
			name:    "evaluate_endpoint_error_lint",
			command: "lint",
			opt: Options{
				Command:  "lint",
				Cwd:      dir,
				Base:     "main",
				Head:     "HEAD",
				APIKey:   "test-key",
				BaseURL:  errSrv.URL,
				Client:   errSrv.Client(),
				Annotate: true,
				Comment:  true,
				Explain:  true,
			},
			wantError: "500",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var postedBody string
			origMaybe := maybeComment
			origPost := postLintComment
			maybeComment = func(markerID, body, token string) string {
				postedBody = body
				return "posted"
			}
			postLintComment = func(r Report, diffs []diffparse.FileDiff, token, block string) string {
				postedBody = commentMarkdown(r, 0)
				return "posted"
			}
			t.Cleanup(func() {
				maybeComment = origMaybe
				postLintComment = origPost
			})

			// Capture stderr to verify githubx.Annotate emitted annotations.
			oldStderr := os.Stderr
			rPipe, wPipe, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			os.Stderr = wPipe
			report, runErr := Run(tc.opt)
			_ = wPipe.Close()
			os.Stderr = oldStderr
			var stderrBuf strings.Builder
			buf := make([]byte, 4096)
			for {
				n, readErr := rPipe.Read(buf)
				if n > 0 {
					stderrBuf.Write(buf[:n])
				}
				if readErr != nil {
					break
				}
			}
			_ = rPipe.Close()

			if runErr != nil {
				t.Fatalf("expected nil runErr with report.Error populated, got: %v", runErr)
			}
			if report.OK {
				t.Fatalf("expected report.OK=false, got %+v", report)
			}
			if !strings.Contains(report.Error, tc.wantError) {
				t.Fatalf("expected report.Error containing %q, got %q", tc.wantError, report.Error)
			}
			if len(report.Findings) != 1 || report.Findings[0].RuleID != "no-moment" {
				t.Fatalf("expected deterministic finding preserved, got %#v", report.Findings)
			}
			annotations := stderrBuf.String()
			if !strings.Contains(annotations, "::error file=src/ui/Button.tsx,line=1::[no-moment] no moment") {
				t.Fatalf("expected deterministic annotation on stderr, got:\n%s", annotations)
			}
			if !strings.Contains(annotations, tc.wantError) {
				t.Fatalf("expected provider error annotation on stderr, got:\n%s", annotations)
			}
			if report.Comment != "posted" {
				t.Fatalf("expected comment posted, got %q", report.Comment)
			}
			if !strings.Contains(postedBody, "no moment") || !strings.Contains(postedBody, tc.wantError) {
				t.Fatalf("expected PR comment to include both deterministic finding and AI error:\n%s", postedBody)
			}
		})
	}
}

func TestLegacyMarkdownZeroRulesAndError(t *testing.T) {
	zero := Markdown(Report{Command: "jev-lint", OK: true, SkipReason: "no_rules", JevSkipped: true})
	if !strings.Contains(zero, "No lint rules configured") || strings.Contains(zero, "No rule violations") {
		t.Fatalf("unexpected zero-rule legacy markdown:\n%s", zero)
	}
	errored := Markdown(Report{
		Command: "jev-lint",
		OK:      false,
		Error:   "provider failed [link](https://example.invalid)\n# heading",
	})
	if !strings.Contains(errored, "**Error:**") || strings.Contains(errored, "[link](https://example.invalid)") || strings.Contains(errored, "\n# heading") {
		t.Fatalf("unexpected error legacy markdown:\n%s", errored)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
