package prbrief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/gitx"
)

func TestWhyHowAndBlastRadius(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "src/auth/session.go"), "package auth\nfunc Session() {}\n")
	mustWrite(t, filepath.Join(root, "src/api/handler.go"), "package api\nimport \"example/src/auth\"\nfunc Handle() { auth.Session() }\n")
	mustWrite(t, filepath.Join(root, "migrations/001.sql"), "alter table users add column x int;\n")

	brief := Analyze(Input{
		Title:   "fix: expire sessions",
		Body:    "Fixes #42\n\nSessions were not expiring.",
		Author:  "lior",
		BaseRef: "main",
		HeadRef: "fix-sessions",
		Commits: []Commit{{SHA: "abc", Subject: "fix: expire sessions", Body: "Closes #42"}},
		Files: []gitx.ChangedFile{
			{Path: "src/auth/session.go", Status: gitx.StatusModified},
			{Path: "migrations/001.sql", Status: gitx.StatusAdded},
		},
		Root: root,
	})
	if !strings.Contains(brief.Markdown, "Why this happened") || !strings.Contains(brief.Markdown, "How it's happening") {
		t.Fatalf("missing headings:\n%s", brief.Markdown)
	}
	if brief.Classification != "bugfix" {
		t.Fatalf("classification=%s", brief.Classification)
	}
	if len(brief.Issues) != 1 || brief.Issues[0] != 42 {
		t.Fatalf("issues=%v", brief.Issues)
	}
	if brief.BlastRadius.ImporterCount < 1 {
		t.Fatalf("expected importer of session.go, got %#v", brief.BlastRadius)
	}
	joined := strings.Join(brief.Risks, "\n")
	if !strings.Contains(joined, "migration") && !strings.Contains(joined, "Schema") {
		t.Fatalf("expected migration risk, got %v", brief.Risks)
	}
	if !strings.Contains(joined, "Auth") && !strings.Contains(joined, "security") {
		t.Fatalf("expected auth risk, got %v", brief.Risks)
	}
}

func TestRenderEscapesUntrustedFields(t *testing.T) {
	brief := Analyze(Input{
		Title:   "Normal PR title",
		Body:    "[spoofed link](https://example.invalid) <details><summary>marker</summary></details>\n# Spoofed Heading\n/approve\n@org/team",
		Author:  "alice\n# evil @admin",
		BaseRef: "main`[base](#x)`",
		HeadRef: "`feat`",
		Labels:  []string{"bug`[lbl](#x)`", "a\nb"},
		Commits: []Commit{{SHA: "abc", Subject: "[commit-link](https://example.invalid)\n# injected"}},
		Files: []gitx.ChangedFile{
			{
				Path:    "src/a`[file-link](#marker)`b.txt",
				OldPath: "src/old`path`.txt",
				Status:  gitx.StatusRenamed,
			},
			{
				Path:   "dir[group](#x)/file.go",
				Status: gitx.StatusAdded,
			},
		},
	})
	brief.BlastRadius.Importers = []string{"src/caller`[imp](#x)`.go"}
	brief.BlastRadius.ImporterCount = 1
	md := Render(brief)

	for _, forbidden := range []string{
		"[spoofed link](https://example.invalid)",
		"<details><summary>marker</summary></details>",
		"[commit-link](https://example.invalid)",
		"`src/a`[file-link](#marker)`b.txt`",
		"@org/team",
		"@admin",
		"\n# Spoofed Heading",
		"\n/approve",
		"\n# injected",
		"### dir[group](#x)",
	} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("rendered markdown contained unescaped %q:\n%s", forbidden, md)
		}
	}
	if !strings.Contains(md, "`` src/a`[file-link](#marker)`b.txt ``") {
		t.Fatalf("expected multi-backtick code span for file path:\n%s", md)
	}
	if !strings.Contains(md, "`` `feat` ``") {
		t.Fatalf("expected padded multi-backtick code span for head ref:\n%s", md)
	}
}

func TestRenderBoundsLargeFileGroups(t *testing.T) {
	files := make([]gitx.ChangedFile, 0, 500)
	for i := 0; i < 500; i++ {
		files = append(files, gitx.ChangedFile{
			Path:   "src/pkg/file_" + itoa(i) + ".go",
			Status: gitx.StatusModified,
		})
	}
	brief := Analyze(Input{
		Title: "refactor: huge change",
		Files: files,
	})
	md := Render(brief)
	if !strings.Contains(md, "- ... and 470 more file(s)") {
		t.Fatalf("expected overflow summary for 500 files, got:\n%s", md)
	}
	if strings.Contains(md, "src/pkg/file_499.go") {
		t.Fatalf("expected file beyond per-group cap to be omitted:\n%s", md)
	}
	if len(md) >= 65536 {
		t.Fatalf("expected bounded markdown well under 65536 chars, got %d", len(md))
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
