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
