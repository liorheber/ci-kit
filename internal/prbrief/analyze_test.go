package prbrief

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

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

func TestExtractIssuesFiltering(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []int
	}{
		{
			name: "ignores html comments, code blocks, inline code, hex colors, and cross-repo refs",
			text: strings.Join([]string{
				"<!-- Fixes #123 -->",
				"<!--",
				"Closes #124",
				"-->",
				"CSS hex colors: #000, #000000, #123abc, color:#333, color: #333, background-color: #112233, fill: #444",
				"Inline code: `#101`, `Fixes #102`, ``#103``",
				"Cross-repo: owner/repo#42 and Fixes org/other-repo#99",
				"URL fragment: https://example.com/page#55",
				"```css",
				".btn { color: #555; }",
				"/* Fixes #456 */",
				"```",
				"~~~",
				"Closes #789",
				"~~~",
			}, "\n"),
			want: []int{},
		},
		{
			name: "extracts valid local references alongside ignored tokens",
			text: strings.Join([]string{
				"<!-- Template: Fixes #999 -->",
				"Updated `#000` color handling (see owner/repo#88).",
				"Fixes #42 and closes #7, #8.",
				"Also related to (#15) and [#21].",
				"#3 at start of line.",
			}, "\n"),
			want: []int{3, 7, 8, 15, 21, 42},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := extractIssues(tc.text)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("extractIssues() = %v, want %v", got, tc.want)
			}
		})
	}

	brief := Analyze(Input{
		Title: "feat: style button",
		Body:  "<!-- Fixes #123 -->\nChanged border color: #000 and `#333`.\nSee owner/repo#77.\nFixes #42.",
	})
	if !reflect.DeepEqual(brief.Issues, []int{42}) {
		t.Fatalf("Analyze().Issues = %v, want [42]", brief.Issues)
	}
}

func TestFindImportersBoundariesAndGenericStems(t *testing.T) {
	t.Run("requires slash boundary for package imports", func(t *testing.T) {
		root := t.TempDir()
		mustWrite(t, filepath.Join(root, "auth/session.go"), "package auth\nfunc Session() {}\n")
		mustWrite(t, filepath.Join(root, "api/auth_caller.go"), "package api\nimport \"example.com/repo/auth\"\nfunc A() { auth.Session() }\n")
		mustWrite(t, filepath.Join(root, "api/oauth_caller.go"), "package api\nimport \"example.com/repo/oauth\"\nfunc B() {}\n")

		importers := findImporters(root, map[string]struct{}{
			"auth/session.go": {},
		})
		want := []string{"api/auth_caller.go"}
		if !reflect.DeepEqual(importers, want) {
			t.Fatalf("findImporters() = %v, want %v", importers, want)
		}
	})

	t.Run("excludes generic stem collisions and avoids false high blast radius", func(t *testing.T) {
		root := t.TempDir()
		mustWrite(t, filepath.Join(root, "internal/runner/run.go"), "package runner\nfunc Run() {}\n")
		mustWrite(t, filepath.Join(root, "internal/app/config.go"), "package app\nfunc Config() {}\n")
		mustWrite(t, filepath.Join(root, "web/index.ts"), "export const x = 1\n")
		mustWrite(t, filepath.Join(root, "README.md"), "# ci-kit\n")

		for i := 0; i < 10; i++ {
			name := filepath.Join(root, "pkg", "unrelated_"+itoa(i)+".go")
			src := "package pkg\n// mentions \"run\", 'config', /index, \"README\", .Run, .Config, <Index, Run(\nfunc f" + itoa(i) + "() { _ = \"run/config/index/README\" }\n"
			mustWrite(t, name, src)
		}

		brief := Analyze(Input{
			Title: "chore: update generic files",
			Files: []gitx.ChangedFile{
				{Path: "internal/runner/run.go", Status: gitx.StatusModified},
				{Path: "internal/app/config.go", Status: gitx.StatusModified},
				{Path: "web/index.ts", Status: gitx.StatusModified},
				{Path: "README.md", Status: gitx.StatusModified},
			},
			Root: root,
		})
		if brief.BlastRadius.ImporterCount != 0 {
			t.Fatalf("expected 0 importers, got %d (%v)", brief.BlastRadius.ImporterCount, brief.BlastRadius.Importers)
		}
		for _, risk := range brief.Risks {
			if strings.Contains(risk, "High blast radius") {
				t.Fatalf("unexpected High blast radius risk: %v", brief.Risks)
			}
		}
	})

	t.Run("ignores non-code changed files for package imports", func(t *testing.T) {
		root := t.TempDir()
		mustWrite(t, filepath.Join(root, "src/auth/README.md"), "# Auth\n")
		mustWrite(t, filepath.Join(root, "src/api/handler.go"), "package api\nimport \"example/src/auth\"\n")

		importers := findImporters(root, map[string]struct{}{
			"src/auth/README.md": {},
		})
		if len(importers) != 0 {
			t.Fatalf("expected 0 importers for README.md, got %v", importers)
		}
	})
}

func TestClassifyChangeConventionalAndWordBoundaries(t *testing.T) {
	allowed := map[string]bool{
		"feature":   true,
		"bugfix":    true,
		"refactor":  true,
		"infra":     true,
		"migration": true,
		"docs":      true,
	}

	tests := []struct {
		name  string
		input Input
		want  string
	}{
		{name: "perf conventional", input: Input{Title: "perf: avoid extra allocations"}, want: "refactor"},
		{name: "perf scoped with prefix word", input: Input{Title: "perf(parser): speed up prefix scan"}, want: "refactor"},
		{name: "test conventional with fixture word", input: Input{Title: "test: add fixture helpers"}, want: "refactor"},
		{name: "revert conventional with document word", input: Input{Title: "revert: undo document parser"}, want: "bugfix"},
		{name: "revert breaking", input: Input{Title: "revert!: rollback session format"}, want: "bugfix"},
		{name: "prefix not bugfix", input: Input{Title: "Add prefix handling"}, want: "feature"},
		{name: "fixture not bugfix", input: Input{Title: "Add test fixture helper"}, want: "feature"},
		{name: "Dockerfile not docs", input: Input{Title: "Update Dockerfile"}, want: "feature"},
		{name: "document not docs", input: Input{Title: "Parse document payload"}, want: "feature"},
		{name: "fallback migration", input: Input{Title: "Migrate user table"}, want: "migration"},
		{name: "fallback bugfix", input: Input{Title: "Fix race condition"}, want: "bugfix"},
		{name: "fallback refactor", input: Input{Title: "Refactor token parser"}, want: "refactor"},
		{name: "fallback docs", input: Input{Title: "Update docs for CLI"}, want: "docs"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyChange(tc.input)
			if !allowed[got] {
				t.Fatalf("classifyChange() = %q is outside documented schema categories", got)
			}
			if got != tc.want {
				t.Fatalf("classifyChange(%q) = %q, want %q", tc.input.Title, got, tc.want)
			}
		})
	}
}

func TestDescribeIntentRuneTruncation(t *testing.T) {
	exact := strings.Repeat("あ", 1200)
	if got := describeIntent(exact); got != exact {
		t.Fatalf("expected 1200-rune UTF-8 string to remain intact, got %d runes", utf8.RuneCountInString(got))
	}

	for _, ch := range []string{"あ", "🚀"} {
		long := strings.Repeat(ch, 1250)
		got := describeIntent(long)
		if !utf8.ValidString(got) {
			t.Fatalf("describeIntent produced invalid UTF-8 for %q", ch)
		}
		if !strings.HasSuffix(got, "...") {
			t.Fatalf("expected ellipsis suffix for %q", ch)
		}
		if count := utf8.RuneCountInString(got); count != 1200 {
			t.Fatalf("expected 1200 runes for %q, got %d", ch, count)
		}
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
