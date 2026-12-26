package visualdiff

import (
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/liorheber/ci-kit/internal/pngdiff"
)

func TestDryRunScopesStoriesOnGitDiff(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	write(t, dir, "src/ui/Button.stories.tsx", "import { Button } from './Button'\n")
	write(t, dir, "src/ui/Card.tsx", "export function Card() { return null }\n")
	write(t, dir, "src/ui/Card.stories.tsx", "import { Card } from './Card'\n")
	write(t, dir, "storybook-static/index.json", `{
  "entries": {
    "button--primary": {"type":"story","id":"button--primary","title":"Button","name":"Primary","importPath":"./src/ui/Button.stories.tsx"},
    "card--default": {"type":"story","id":"card--default","title":"Card","name":"Default","importPath":"./src/ui/Card.stories.tsx"}
  }
}`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return 1 }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change button")

	report, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: true, FailOnNoTargets: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Selected) != 1 || report.Selected[0].ID != "button--primary" {
		t.Fatalf("selected=%#v", report.Selected)
	}

	all, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: true, All: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Selected) != 2 {
		t.Fatalf("--all selected=%#v", all.Selected)
	}
}

func TestPNGPairIdenticalPasses(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	b := filepath.Join(dir, "b.png")
	bg := color.NRGBA{R: 1, G: 2, B: 3, A: 255}
	if err := pngdiff.WriteSolid(a, 8, 8, bg); err != nil {
		t.Fatal(err)
	}
	if err := pngdiff.WriteSolid(b, 8, 8, bg); err != nil {
		t.Fatal(err)
	}
	report, err := Run(Options{BasePNG: a, HeadPNG: b, OutputDir: filepath.Join(dir, "out"), Threshold: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Failures != 0 || report.Errors != 0 {
		t.Fatalf("report=%#v", report)
	}
}

func TestDryRunWithoutStorybookIndexSucceeds(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return 1 }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change button")

	report, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: true, FailOnNoTargets: true})
	if err != nil {
		t.Fatal(err)
	}
	if !report.OK || report.Error != "" {
		t.Fatalf("expected dry-run OK without storybook index, got %#v", report)
	}
	if len(report.ChangedUIFiles) != 1 || report.ChangedUIFiles[0] != "src/ui/Button.tsx" {
		t.Fatalf("changed_ui_files=%#v", report.ChangedUIFiles)
	}
	if len(report.Selected) != 0 {
		t.Fatalf("expected 0 selected targets, got %#v", report.Selected)
	}

	nonDry, err := Run(Options{Cwd: dir, Base: "main", Head: "HEAD", DryRun: false, FailOnNoTargets: true})
	if err != nil {
		t.Fatal(err)
	}
	if nonDry.OK || nonDry.Error == "" {
		t.Fatalf("expected non-dry-run FailOnNoTargets error, got %#v", nonDry)
	}
}

func TestTargetRuntimeErrorTrackedSeparately(t *testing.T) {
	falseBin, err := exec.LookPath("false")
	if err != nil {
		t.Skip("false binary not found")
	}
	dir := t.TempDir()
	baseDir := filepath.Join(dir, "base")
	headDir := filepath.Join(dir, "head")
	write(t, baseDir, "iframe.html", "<html><body>base</body></html>")
	write(t, headDir, "iframe.html", "<html><body>head</body></html>")
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/Button.tsx", "export const n = 1\n")
	write(t, dir, "index.json", `{"entries":{"button--primary":{"type":"story","id":"button--primary","title":"Button","importPath":"./src/ui/Button.tsx"}}}`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export const n = 2\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change")

	report, err := Run(Options{
		Cwd: dir, Base: "main", Head: "HEAD",
		BaseDir: baseDir, HeadDir: headDir, StorybookIndex: "index.json",
		OutputDir: filepath.Join(dir, "out"), ChromePath: falseBin,
		FailOnNoTargets: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.OK {
		t.Fatalf("expected report.OK=false, got %#v", report)
	}
	if report.Errors != 1 || report.Failures != 1 {
		t.Fatalf("expected errors=1 failures=1, got errors=%d failures=%d", report.Errors, report.Failures)
	}
	if len(report.Results) != 1 || report.Results[0].Status != "error" {
		t.Fatalf("results=%#v", report.Results)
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
