package cli

import (
	"bytes"
	"image/color"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/pngdiff"
)

func TestMissingConfigAndZeroRulesReporting(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "README.md", "hi\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "src.go", "package src\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "add src")

	for _, cmd := range []string{"lint", "jev-lint"} {
		var stdout, stderr bytes.Buffer
		code := Run([]string{cmd, "--cwd", dir, "--base", "HEAD^"}, &stdout, &stderr)
		if code != exitcode.OK {
			t.Fatalf("%s without default config exited %d, want 0 (stderr=%s)", cmd, code, stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "No lint rules configured") {
			t.Fatalf("%s expected 'No lint rules configured', got:\n%s", cmd, out)
		}
		if cmd == "jev-lint" && strings.Contains(out, "pass") {
			t.Fatalf("jev-lint should not print pass when zero rules configured:\n%s", out)
		}

		stdout.Reset()
		stderr.Reset()
		code = Run([]string{cmd, "--cwd", dir, "--base", "HEAD^", "--config", "missing.yml"}, &stdout, &stderr)
		if code != exitcode.Error {
			t.Fatalf("%s with explicit missing config exited %d, want 2", cmd, code)
		}
	}
}

func TestLintProviderErrorOutputsFindingsAndExits2(t *testing.T) {
	t.Setenv("JEV_BASE_URL", "")
	t.Setenv("CI_KIT_BASE_URL", "")

	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "src/app.ts", "export const x = 1\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, ".ci-kit.yml", `
version: 1
forbidden:
  - id: no-debug
    pattern: debugger
    message: Remove debugger
    paths: ["**/*.ts"]
`)
	write(t, dir, "src/app.ts", "export const x = 1\ndebugger\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "add debugger")

	for _, cmd := range []string{"lint", "jev-lint"} {
		var stdout, stderr bytes.Buffer
		code := Run([]string{cmd, "--cwd", dir, "--base", "HEAD^", "--provider", "custom"}, &stdout, &stderr)
		if code != exitcode.Error {
			t.Fatalf("%s provider error exited %d, want 2 (stdout=%s stderr=%s)", cmd, code, stdout.String(), stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "Remove debugger") || !strings.Contains(out, "custom provider requires") {
			t.Fatalf("%s output missing finding or provider error:\n%s", cmd, out)
		}
	}
}

func TestHumanOutputShowsSkippedPRCommentReasons(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("INPUT_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_REPOSITORY", "")
	t.Setenv("GITHUB_EVENT_PATH", "")

	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "a.txt", "base\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "a.txt", "head\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "head")

	for _, cmd := range []string{"lint", "jev-lint"} {
		var stdout, stderr bytes.Buffer
		code := Run([]string{cmd, "--cwd", dir, "--base", "HEAD^", "--offline", "--comment"}, &stdout, &stderr)
		if code != exitcode.OK {
			t.Fatalf("%s --comment exited %d (stderr=%s)", cmd, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "PR comment · skipped (missing token)") {
			t.Fatalf("%s missing PR comment skip reason:\n%s", cmd, stdout.String())
		}

		stdout.Reset()
		stderr.Reset()
		code = Run([]string{cmd, "--cwd", dir, "--base", "HEAD^", "--offline", "--comment", "--github-token", "dummy"}, &stdout, &stderr)
		if code != exitcode.OK {
			t.Fatalf("%s --comment with token exited %d (stderr=%s)", cmd, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "PR comment · skipped (no pull request context)") {
			t.Fatalf("%s missing PR context skip reason:\n%s", cmd, stdout.String())
		}
	}

	base := filepath.Join(dir, "base.png")
	head := filepath.Join(dir, "head.png")
	bg := color.NRGBA{R: 9, G: 9, B: 9, A: 255}
	if err := pngdiff.WriteSolid(base, 6, 6, bg); err != nil {
		t.Fatal(err)
	}
	if err := pngdiff.WriteSolid(head, 6, 6, bg); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run([]string{"visual-diff", "--base-png", base, "--head-png", head, "--output-dir", filepath.Join(dir, "out"), "--comment"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("visual-diff --comment exited %d (stderr=%s)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "PR comment · skipped (missing token)") {
		t.Fatalf("visual-diff missing PR comment skip reason:\n%s", stdout.String())
	}
}
