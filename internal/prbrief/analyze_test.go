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

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClassifyChange(t *testing.T) {
	tests := []struct {
		name string
		in   Input
		want string
	}{
		{
			name: "conventional feat",
			in:   Input{Title: "feat(auth): add oauth"},
			want: "feature",
		},
		{
			name: "conventional breaking feat",
			in:   Input{Title: "feat!: drop v1"},
			want: "feature",
		},
		{
			name: "conventional fix",
			in:   Input{Title: "fix: handle nil pointer"},
			want: "bugfix",
		},
		{
			name: "conventional bug",
			in:   Input{Title: "bug(ui): align button"},
			want: "bugfix",
		},
		{
			name: "conventional refactor",
			in:   Input{Title: "refactor: simplify parser"},
			want: "refactor",
		},
		{
			name: "conventional docs",
			in:   Input{Title: "docs: update README"},
			want: "docs",
		},
		{
			name: "conventional ci",
			in:   Input{Title: "ci: bump go version"},
			want: "infra",
		},
		{
			name: "conventional chore",
			in:   Input{Title: "chore(deps): update yaml"},
			want: "infra",
		},
		{
			name: "conventional build",
			in:   Input{Title: "build: cross-compile arm64"},
			want: "infra",
		},
		{
			name: "conventional fallthrough perf with keyword",
			in:   Input{Title: "perf: refactor hot loop"},
			want: "refactor",
		},
		{
			name: "keyword migration in label",
			in:   Input{Title: "Update users table", Labels: []string{"migration"}},
			want: "migration",
		},
		{
			name: "keyword fix in commit subject",
			in:   Input{Title: "Session handling", Commits: []Commit{{Subject: "fix race condition"}}},
			want: "bugfix",
		},
		{
			name: "keyword bug in title",
			in:   Input{Title: "Address login bug"},
			want: "bugfix",
		},
		{
			name: "keyword refactor in title",
			in:   Input{Title: "Refactor config loader"},
			want: "refactor",
		},
		{
			name: "keyword doc in label",
			in:   Input{Title: "Clarify guide", Labels: []string{"documentation"}},
			want: "docs",
		},
		{
			name: "files migration fallback",
			in:   Input{Title: "Add users column", Files: []gitx.ChangedFile{{Path: "db/migrations/002_users.sql"}}},
			want: "migration",
		},
		{
			name: "files schema fallback",
			in:   Input{Title: "Add index", Files: []gitx.ChangedFile{{Path: "prisma/schema.prisma"}}},
			want: "migration",
		},
		{
			name: "files ci only fallback",
			in:   Input{Title: "Adjust workflow", Files: []gitx.ChangedFile{{Path: ".github/workflows/ci.yml"}}},
			want: "infra",
		},
		{
			name: "files ci with code falls through to feature",
			in: Input{
				Title: "Adjust workflow and handler",
				Files: []gitx.ChangedFile{
					{Path: ".github/workflows/ci.yml"},
					{Path: "internal/app/server.go"},
				},
			},
			want: "feature",
		},
		{
			name: "files docs only fallback",
			in:   Input{Title: "Update notes", Files: []gitx.ChangedFile{{Path: "README.md"}}},
			want: "docs",
		},
		{
			name: "files tests only fallback",
			in:   Input{Title: "Strengthen assertions", Files: []gitx.ChangedFile{{Path: "internal/app/server_test.go"}}},
			want: "refactor",
		},
		{
			name: "default feature fallback",
			in:   Input{Title: "Add dark mode", Files: []gitx.ChangedFile{{Path: "src/ui/Theme.tsx"}}},
			want: "feature",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyChange(tc.in); got != tc.want {
				t.Fatalf("classifyChange(%+v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestReferencesSymbol(t *testing.T) {
	tests := []struct {
		name string
		src  string
		stem string
		want bool
	}{
		{
			name: "double quoted",
			src:  `import "example/session"`,
			stem: "session",
			want: true,
		},
		{
			name: "single quoted",
			src:  `const mod = require('session')`,
			stem: "session",
			want: true,
		},
		{
			name: "path segment",
			src:  `import x from "./auth/session"`,
			stem: "session",
			want: true,
		},
		{
			name: "exported member access",
			src:  `func handle() { auth.Session() }`,
			stem: "session",
			want: true,
		},
		{
			name: "jsx component tag",
			src:  `export const Page = () => <Button primary />;`,
			stem: "button",
			want: true,
		},
		{
			name: "exported function call",
			src:  `result := Render(brief)`,
			stem: "render",
			want: true,
		},
		{
			name: "empty stem does not match unrelated",
			src:  `package main`,
			stem: "",
			want: false,
		},
		{
			name: "unrelated source",
			src:  `package main; func helper() {}`,
			stem: "session",
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := referencesSymbol(tc.src, tc.stem); got != tc.want {
				t.Fatalf("referencesSymbol(%q, %q) = %v, want %v", tc.src, tc.stem, got, tc.want)
			}
		})
	}
}
