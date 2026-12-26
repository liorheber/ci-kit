package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/pngdiff"
	"image/color"
)

func TestVersionJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"version", "--json"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "\033[") {
		t.Fatal("json contained ANSI")
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["name"] != "ci-kit" {
		t.Fatalf("payload=%v", payload)
	}
}

func TestSchemaVisualDiff(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"schema", "visual-diff"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"command": "visual-diff"`) {
		t.Fatalf("schema=%s", stdout.String())
	}
}

func TestInitAndJevLintAndPRBriefOnFixtureRepo(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	write(t, dir, "src/api/handler.go", "package api\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feature")
	write(t, dir, "src/ui/Button.tsx", "import moment from \"moment\"\nexport function Button() { return null }\n")
	write(t, dir, ".ci-kit.yml", `
version: 1
forbidden:
  - id: no-moment
    pattern: "from ['\"]moment['\"]"
    message: Use a maintained date library instead of moment.
    paths: ["**/*.{ts,tsx,js,jsx}"]
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "fix: stop using moment\n\nFixes #7")

	var stdout, stderr bytes.Buffer
	if code := Run([]string{"init", "--cwd", dir, "--json"}, &stdout, &stderr); code != exitcode.OK {
		t.Fatalf("init code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code := Run([]string{"jev-lint", "--cwd", dir, "--base", "main", "--head", "HEAD", "--json"}, &stdout, &stderr)
	if code != exitcode.Findings {
		t.Fatalf("jev-lint code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	if strings.Contains(stdout.String(), "\033[") {
		t.Fatal("jev-lint json contained ANSI")
	}
	var lint map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &lint); err != nil {
		t.Fatal(err)
	}
	if lint["ok"] != false {
		t.Fatalf("expected lint failure: %v", lint)
	}

	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"pr-brief", "--cwd", dir, "--base", "main", "--head", "HEAD", "--json", "--title", "fix: stop using moment", "--body", "Fixes #7"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("pr-brief code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "Why this happened") {
		t.Fatalf("brief=%s", stdout.String())
	}
}

func TestVisualDiffPNGPair(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.png")
	head := filepath.Join(dir, "head.png")
	bg := color.NRGBA{R: 10, G: 20, B: 30, A: 255}
	fg := color.NRGBA{R: 250, G: 10, B: 10, A: 255}
	if err := pngdiff.WriteSolid(base, 12, 12, bg); err != nil {
		t.Fatal(err)
	}
	if err := pngdiff.WritePixel(head, 12, 12, bg, fg, 2, 2); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run([]string{"visual-diff", "--base-png", base, "--head-png", head, "--output-dir", filepath.Join(dir, "out"), "--json", "--include-aa"}, &stdout, &stderr)
	if code != exitcode.Findings {
		t.Fatalf("code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["failures"].(float64) < 1 {
		t.Fatalf("payload=%v", payload)
	}
}

func TestUnknownCommandExit2(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"no-such-command"}, &stdout, &stderr); code != exitcode.Error {
		t.Fatalf("code=%d", code)
	}
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z")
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
