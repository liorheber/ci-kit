package cli

import (
	"bytes"
	"image/color"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/jevlint"
	"github.com/liorheber/ci-kit/internal/pngdiff"
)

func TestHumanOutputsAndHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run(nil, &stdout, &stderr); code != exitcode.Error {
		t.Fatalf("empty args code=%d", code)
	}
	stdout.Reset()
	if code := Run([]string{"version"}, &stdout, &stderr); code != exitcode.OK || !strings.Contains(stdout.String(), "ci-kit") {
		t.Fatalf("version=%s code=%d", stdout.String(), code)
	}
	dir := t.TempDir()
	stdout.Reset()
	if code := Run([]string{"init", "--cwd", dir}, &stdout, &stderr); code != exitcode.OK || !strings.Contains(stdout.String(), "wrote") {
		t.Fatalf("init=%s", stdout.String())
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
	stdout.Reset()
	if code := Run([]string{"visual-diff", "--base-png", base, "--head-png", head, "--output-dir", filepath.Join(dir, "out")}, &stdout, &stderr); code != exitcode.OK {
		t.Fatalf("visual human code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}

	initGitRepo(t, dir)
	write(t, dir, "README.md", "hi\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src.go", "package src\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "feat: add src")
	stdout.Reset()
	if code := Run([]string{"pr-brief", "--cwd", dir, "--base", "main"}, &stdout, &stderr); code != exitcode.OK || !strings.Contains(stdout.String(), "Why this happened") {
		t.Fatalf("brief=%s code=%d err=%s", stdout.String(), code, stderr.String())
	}
	stdout.Reset()
	_ = Run([]string{"jev-lint", "--cwd", dir, "--base", "main"}, &stdout, &stderr)
	if !strings.Contains(stdout.String(), "jev-lint") {
		t.Fatalf("lint human=%s", stdout.String())
	}
	if !HasANSI("\033[31mx") {
		t.Fatal("ansi")
	}
}

func TestPrintJevSkipReasonAndTruncated(t *testing.T) {
	var buf bytes.Buffer
	printJev(&buf, jevlint.Report{
		JevSkipped:    true,
		JevSkipReason: "no Jev rules configured",
	})
	if !strings.Contains(buf.String(), "no Jev rules configured") || strings.Contains(buf.String(), "API key") {
		t.Fatalf("unexpected empty-rules output: %q", buf.String())
	}

	buf.Reset()
	printJev(&buf, jevlint.Report{
		JevProvider:  "typesafe",
		JevWire:      "systemone",
		JevTruncated: true,
	})
	if !strings.Contains(buf.String(), "truncated") {
		t.Fatalf("expected truncation warning in output: %q", buf.String())
	}
}
