package visualdiff

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/liorheber/ci-kit/internal/chrome"
)

func TestCaptureStaticDirs(t *testing.T) {
	if _, err := chrome.Find(""); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	head := filepath.Join(dir, "head")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(head, 0o755); err != nil {
		t.Fatal(err)
	}
	page := []byte("<html><body style='background:#123'>x</body></html>")
	if err := os.WriteFile(filepath.Join(base, "iframe.html"), page, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(head, "iframe.html"), page, 0o644); err != nil {
		t.Fatal(err)
	}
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
		BaseDir: base, HeadDir: head, StorybookIndex: "index.json",
		OutputDir: filepath.Join(dir, "out"), WaitMS: 20,
		ViewportWidth: 320, ViewportHeight: 200,
		FailOnNoTargets: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Results) != 1 || report.Results[0].Status != "pass" {
		t.Fatalf("%#v", report)
	}
}
