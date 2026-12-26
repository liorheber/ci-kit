package prbrief

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunProducesWhyHow(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "README.md", "hi\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/app.go", "package src\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "feat: add app\n\nFixes #9")

	report, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", Title: "feat: add app", Body: "Fixes #9"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.Brief.Markdown, "Why this happened") || !strings.Contains(report.Brief.Markdown, "How it's happening") {
		t.Fatalf("markdown=%s", report.Brief.Markdown)
	}
	if report.Brief.Classification != "feature" {
		t.Fatalf("class=%s", report.Brief.Classification)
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
