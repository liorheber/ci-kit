package jevlint

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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
