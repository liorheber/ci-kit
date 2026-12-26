package prbrief

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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

func TestClassifyChangePrecedenceAndTagFallbacks(t *testing.T) {
	tests := []struct {
		name string
		in   Input
		want string
	}{
		{
			name: "conventional title beats keywords and tags",
			in: Input{
				Title: "feat(auth): add migration docs",
				Files: []gitx.ChangedFile{{Path: "migrations/001.sql", Status: gitx.StatusAdded}},
			},
			want: "feature",
		},
		{
			name: "conventional ci maps to infra",
			in: Input{
				Title: "ci: update workflow",
				Files: []gitx.ChangedFile{{Path: "src/app.go", Status: gitx.StatusModified}},
			},
			want: "infra",
		},
		{
			name: "keyword in labels beats tag fallback",
			in: Input{
				Title:  "Update things",
				Labels: []string{"bug"},
				Files:  []gitx.ChangedFile{{Path: "docs/guide.md", Status: gitx.StatusModified}},
			},
			want: "bugfix",
		},
		{
			name: "tag fallback migration",
			in: Input{
				Title: "Update database",
				Files: []gitx.ChangedFile{{Path: "db/migrations/002_init.txt", Status: gitx.StatusAdded}},
			},
			want: "migration",
		},
		{
			name: "tag fallback schema",
			in: Input{
				Title: "Update database",
				Files: []gitx.ChangedFile{{Path: "prisma/user.prisma", Status: gitx.StatusModified}},
			},
			want: "migration",
		},
		{
			name: "tag fallback ci only is infra",
			in: Input{
				Title: "Update pipeline",
				Files: []gitx.ChangedFile{{Path: ".github/workflows/ci.yml", Status: gitx.StatusModified}},
			},
			want: "infra",
		},
		{
			name: "tag fallback ci with code is feature",
			in: Input{
				Title: "Update pipeline",
				Files: []gitx.ChangedFile{
					{Path: ".github/workflows/ci.yml", Status: gitx.StatusModified},
					{Path: "src/main.go", Status: gitx.StatusModified},
				},
			},
			want: "feature",
		},
		{
			name: "tag fallback docs only",
			in: Input{
				Title: "Update readme",
				Files: []gitx.ChangedFile{{Path: "docs/overview.md", Status: gitx.StatusModified}},
			},
			want: "docs",
		},
		{
			name: "tag fallback tests only is refactor",
			in: Input{
				Title: "Strengthen suite",
				Files: []gitx.ChangedFile{{Path: "internal/pkg/foo_test.go", Status: gitx.StatusModified}},
			},
			want: "refactor",
		},
		{
			name: "tag fallback tests with ui is feature",
			in: Input{
				Title: "Strengthen suite",
				Files: []gitx.ChangedFile{
					{Path: "src/components/Button.tsx", Status: gitx.StatusModified},
					{Path: "src/components/Button.test.tsx", Status: gitx.StatusModified},
				},
			},
			want: "feature",
		},
		{
			name: "empty files defaults to feature",
			in: Input{
				Title: "Empty change",
			},
			want: "feature",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			brief := Analyze(tc.in)
			if brief.Classification != tc.want {
				t.Fatalf("classification=%q, want %q (tags=%v)", brief.Classification, tc.want, brief.BlastRadius.Tags)
			}
		})
	}

	if got := classifyChange(Input{Title: "No tags"}, nil); got != "feature" {
		t.Fatalf("classifyChange with nil tags = %q, want feature", got)
	}
}

func TestRiskAreasAllMarkersAndEdgeCases(t *testing.T) {
	// Every path-driven marker plus large changeset (>=25) and UI without tests.
	files := []gitx.ChangedFile{
		{Path: "db/schema.sql", Status: gitx.StatusModified},
		{Path: "internal/auth/oauth.go", Status: gitx.StatusModified},
		{Path: "app/config/settings.yaml", Status: gitx.StatusModified},
		{Path: "pkg/client/index.ts", Status: gitx.StatusModified},
		{Path: "go.mod", Status: gitx.StatusModified},
		{Path: ".github/workflows/ci.yml", Status: gitx.StatusModified},
		{Path: "web/Button.tsx", Status: gitx.StatusModified},
	}
	for i := len(files); i < 25; i++ {
		files = append(files, gitx.ChangedFile{
			Path:   fmt.Sprintf("internal/mod/file_%02d.go", i),
			Status: gitx.StatusModified,
		})
	}

	brief := Analyze(Input{Title: "Big change", Files: files})
	wantRisks := []string{
		"Schema or migration files changed. Confirm rollout order and backward compatibility.",
		"Auth or security-related paths changed. Review access control and secret handling.",
		"Config or environment files changed. Confirm defaults and secret handling.",
		"Public API exports changed. Check callers and compatibility.",
		"Dependency manifests or lockfiles changed. Check install reproducibility and licenses.",
		"CI workflow files changed. Confirm permissions, secrets, and required checks.",
		"Large change set. Review module by module rather than as one blob.",
		"UI files changed without test files in the same pull request.",
	}
	if !reflect.DeepEqual(brief.Risks, wantRisks) {
		t.Fatalf("risks mismatch:\ngot:  %#v\nwant: %#v", brief.Risks, wantRisks)
	}

	// High importer count marker and UI with tests (no UI-without-tests risk).
	uiWithTests := riskAreas(
		[]gitx.ChangedFile{{Path: "web/Button.tsx"}, {Path: "web/Button.spec.tsx"}},
		BlastRadius{Tags: map[string]int{"ui": 1, "tests": 1}, ImporterCount: 8},
	)
	wantHighBlast := []string{"High blast radius: many internal callers reference the changed files."}
	if !reflect.DeepEqual(uiWithTests, wantHighBlast) {
		t.Fatalf("uiWithTests risks=%#v, want %#v", uiWithTests, wantHighBlast)
	}

	// Fallback marker with nil tags and empty files.
	fallback := riskAreas(nil, BlastRadius{})
	wantFallback := []string{"No high-signal risk markers detected from paths alone. Still review behavior at the call sites."}
	if !reflect.DeepEqual(fallback, wantFallback) {
		t.Fatalf("fallback risks=%#v, want %#v", fallback, wantFallback)
	}
}

func TestReviewChecklistBranches(t *testing.T) {
	allTags := BlastRadius{
		Tags: map[string]int{
			"ui":           1,
			"schema":       1,
			"security":     1,
			"public_api":   1,
			"dependencies": 1,
			"ci":           1,
			"tests":        1,
			"docs":         1,
		},
		ImporterCount: 2,
	}
	gotAll := reviewChecklist("feature", allTags)
	wantAll := []string{
		"Does the title and description match the actual diff?",
		"Are linked issues the right ones, and do they describe the user-facing problem?",
		"Do visual or interaction changes match the intended states, including empty and error?",
		"Are schema changes documented and safe to apply on existing data?",
		"Are authz checks still enforced on every changed path?",
		"Do public API changes stay backward compatible, or is the break documented?",
		"Are new packages necessary, maintained, and license-compatible?",
		"Do workflow changes keep least-privilege permissions?",
		"Do the touched tests fail without the production change?",
		"Do docs describe the new behavior rather than the old one?",
		"Have the internal callers of the changed files been considered?",
	}
	if !reflect.DeepEqual(gotAll, wantAll) {
		t.Fatalf("checklist(all) mismatch:\ngot:  %#v\nwant: %#v", gotAll, wantAll)
	}

	// Nil tags / no tests branch.
	gotMinimal := reviewChecklist("feature", BlastRadius{})
	wantMinimal := []string{
		"Does the title and description match the actual diff?",
		"Are linked issues the right ones, and do they describe the user-facing problem?",
		"If behavior changed, where is the regression coverage?",
	}
	if !reflect.DeepEqual(gotMinimal, wantMinimal) {
		t.Fatalf("checklist(minimal) mismatch:\ngot:  %#v\nwant: %#v", gotMinimal, wantMinimal)
	}
}

func TestDescribeIntentCleanup(t *testing.T) {
	body := "<!-- leading\ncomment -->\nFirst line   \t\n\n\n\nSecond line<!-- inline -->  \n\n\nThird line\t\n<!-- trailing -->"
	got := describeIntent(body)
	want := "First line\n\nSecond line\n\nThird line"
	if got != want {
		t.Fatalf("describeIntent=%q, want %q", got, want)
	}

	if got := describeIntent("  <!-- only comment --> \n "); got != "" {
		t.Fatalf("comment-only describeIntent=%q, want empty", got)
	}

	longBody := strings.Repeat("a", 1250)
	truncated := describeIntent(longBody)
	if len(truncated) != 1200 || !strings.HasSuffix(truncated, "...") {
		t.Fatalf("truncated len=%d suffix=%q", len(truncated), truncated[len(truncated)-5:])
	}

	// Verify Analyze intent fallback when body is comment-only.
	brief := Analyze(Input{Title: "", Body: "<!-- template placeholder -->"})
	if brief.Intent != "No pull request description was provided." {
		t.Fatalf("fallback intent=%q", brief.Intent)
	}
}

func BenchmarkAnalyzeScaling(b *testing.B) {
	templates := []string{
		"internal/service/handler_%04d.go",
		"internal/service/handler_%04d_test.go",
		"web/components/Widget%04d.tsx",
		"docs/guide_%04d.md",
		".github/workflows/check_%04d.yml",
		"internal/auth/policy_%04d.go",
		"app/config/settings_%04d.yaml",
		"pkg/api/client_%04d.go",
		"db/migrations/%04d_update.sql",
		"services/pkg_%04d/package.json",
	}
	body := "<!-- PR template comment\nfill out below -->\nSummary of changes   \n\n\n\nFixes #101\t\nMore details."

	for _, n := range []int{10, 50, 200, 500} {
		files := make([]gitx.ChangedFile, n)
		for i := 0; i < n; i++ {
			files[i] = gitx.ChangedFile{
				Path:   fmt.Sprintf(templates[i%len(templates)], i),
				Status: gitx.StatusModified,
			}
		}
		in := Input{
			Title:   "Update modules across services",
			Body:    body,
			Author:  "bench",
			BaseRef: "main",
			HeadRef: "bench-branch",
			Files:   files,
			Root:    "",
		}
		b.Run(fmt.Sprintf("files_%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				_ = Analyze(in)
			}
		})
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
