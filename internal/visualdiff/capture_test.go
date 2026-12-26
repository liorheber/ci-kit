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

func TestCaptureMultipleTargetsConcurrent(t *testing.T) {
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
	basePage := []byte(`<html><body style="margin:0;background:#123"><div id="s"></div><script>document.getElementById('s').textContent=location.search</script></body></html>`)
	headPage := []byte(`<html><body style="margin:0;background:#123"><div id="s"></div><script>if(location.search.indexOf('comp-c--default')>=0){document.body.style.background='#c33';}document.getElementById('s').textContent=location.search</script></body></html>`)
	if err := os.WriteFile(filepath.Join(base, "iframe.html"), basePage, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(head, "iframe.html"), headPage, 0o644); err != nil {
		t.Fatal(err)
	}

	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, "src/ui/CompA.tsx", "export const a = 1\n")
	write(t, dir, "index.json", `{
  "entries": {
    "comp-a--default": {"type":"story","id":"comp-a--default","title":"CompA","name":"Default","importPath":"./src/ui/CompA.tsx"},
    "comp-b--default": {"type":"story","id":"comp-b--default","title":"CompB","name":"Default","importPath":"./src/ui/CompB.tsx"},
    "comp-c--default": {"type":"story","id":"comp-c--default","title":"CompC","name":"Default","importPath":"./src/ui/CompC.tsx"},
    "comp-d--default": {"type":"story","id":"comp-d--default","title":"CompD","name":"Default","importPath":"./src/ui/CompD.tsx"}
  }
}`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/CompA.tsx", "export const a = 2\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change")

	report, err := Run(Options{
		Cwd: dir, Base: "main", Head: "HEAD", All: true,
		BaseDir: base, HeadDir: head, StorybookIndex: "index.json",
		OutputDir: filepath.Join(dir, "out"), WaitMS: 20,
		ViewportWidth: 320, ViewportHeight: 200,
		FailOnNoTargets: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Results) != 4 {
		t.Fatalf("expected 4 results, got %d: %#v", len(report.Results), report.Results)
	}
	for i, sel := range report.Selected {
		if report.Results[i].ID != sel.ID {
			t.Fatalf("result[%d].ID = %q, want %q", i, report.Results[i].ID, sel.ID)
		}
		wantStatus := "pass"
		if sel.ID == "comp-c--default" {
			wantStatus = "fail"
		}
		if report.Results[i].Status != wantStatus {
			t.Fatalf("result[%d] (%s) status = %q, want %q (msg=%q)", i, sel.ID, report.Results[i].Status, wantStatus, report.Results[i].Message)
		}
	}
	if report.Failures != 1 || report.OK {
		t.Fatalf("unexpected summary: failures=%d ok=%v", report.Failures, report.OK)
	}
}
