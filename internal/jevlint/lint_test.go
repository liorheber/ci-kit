package jevlint

import (
	"fmt"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/gitx"
)

func TestForbiddenPatternOnChangedLine(t *testing.T) {
	cfg := config.File{
		Forbidden: []config.ForbiddenRule{{
			ID: "no-moment", Pattern: `from ['"]moment['"]`, Message: "no moment",
			Paths: []string{"**/*.{ts,tsx}"},
		}},
	}
	diffs := diffparse.ParseUnified(`diff --git a/src/ui/Button.tsx b/src/ui/Button.tsx
--- a/src/ui/Button.tsx
+++ b/src/ui/Button.tsx
@@ -1,1 +1,2 @@
 export const x = 1;
+import moment from "moment";
`)
	findings, err := Lint(Input{
		Rules:        cfg,
		Diffs:        diffs,
		ChangedFiles: []gitx.ChangedFile{{Path: "src/ui/Button.tsx", Status: gitx.StatusModified}},
		ReadFile:     func(string) (string, error) { return "import moment from \"moment\";\n", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].RuleID != "no-moment" || findings[0].Line != 2 {
		t.Fatalf("findings=%#v", findings)
	}
}

func TestLayerBoundaryOnAddedImport(t *testing.T) {
	cfg := config.File{
		Layers: []config.LayerRule{{
			Name: "ui", Paths: []string{"src/ui/**"}, CannotImport: []string{"src/db/**"},
			Message: "UI cannot import db",
		}},
	}
	src := "import { db } from '../db/client'\n"
	diffs := diffparse.ParseUnified(`diff --git a/src/ui/Button.tsx b/src/ui/Button.tsx
--- a/src/ui/Button.tsx
+++ b/src/ui/Button.tsx
@@ -0,0 +1,1 @@
+import { db } from '../db/client'
`)
	findings, err := Lint(Input{
		Rules:        cfg,
		Diffs:        diffs,
		ChangedFiles: []gitx.ChangedFile{{Path: "src/ui/Button.tsx", Status: gitx.StatusModified}},
		ReadFile:     func(string) (string, error) { return src, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].RuleID != "layer:ui" {
		t.Fatalf("findings=%#v", findings)
	}
}

func TestLayerBoundaryOnMultiLineTSImport(t *testing.T) {
	cfg := config.File{
		Layers: []config.LayerRule{{
			Name: "ui", Paths: []string{"src/ui/**"}, CannotImport: []string{"src/db/**"},
			Message: "UI cannot import db",
		}},
	}
	src := "import {\n  db,\n  pool,\n} from '../db/client'\n"
	diffs := diffparse.ParseUnified(`diff --git a/src/ui/Button.tsx b/src/ui/Button.tsx
--- a/src/ui/Button.tsx
+++ b/src/ui/Button.tsx
@@ -0,0 +1,4 @@
+import {
+  db,
+  pool,
+} from '../db/client'
`)
	findings, err := Lint(Input{
		Rules:        cfg,
		Diffs:        diffs,
		ChangedFiles: []gitx.ChangedFile{{Path: "src/ui/Button.tsx", Status: gitx.StatusModified}},
		ReadFile:     func(string) (string, error) { return src, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].RuleID != "layer:ui" || findings[0].Line != 1 {
		t.Fatalf("expected multi-line TS layer finding on line 1, got %#v", findings)
	}
}

func TestLayerBoundaryOnAliasedGoImportAndStringLiteral(t *testing.T) {
	cfg := config.File{
		Layers: []config.LayerRule{{
			Name: "ui", Paths: []string{"internal/ui/**"}, CannotImport: []string{"internal/db/**"},
			Message: "UI cannot import db",
		}},
	}
	src := `package ui

import (
	"fmt"
	dbpkg "github.com/acme/repo/internal/db"
)

var docs = []string{
	"github.com/acme/repo/internal/db",
}

func render() { _ = fmt.Sprint(dbpkg.Name, docs) }
`
	diffs := diffparse.ParseUnified(`diff --git a/internal/ui/view.go b/internal/ui/view.go
--- a/internal/ui/view.go
+++ b/internal/ui/view.go
@@ -0,0 +1,12 @@
+package ui
+
+import (
+	"fmt"
+	dbpkg "github.com/acme/repo/internal/db"
+)
+
+var docs = []string{
+	"github.com/acme/repo/internal/db",
+}
+
+func render() { _ = fmt.Sprint(dbpkg.Name, docs) }
`)
	findings, err := Lint(Input{
		Rules:        cfg,
		Diffs:        diffs,
		ChangedFiles: []gitx.ChangedFile{{Path: "internal/ui/view.go", Status: gitx.StatusModified}},
		ReadFile:     func(string) (string, error) { return src, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].RuleID != "layer:ui" || findings[0].Line != 5 {
		t.Fatalf("expected single aliased Go import finding on line 5 (no false match on string slice), got %#v", findings)
	}
}

func TestPairRuleRequiresDocs(t *testing.T) {
	cfg := config.File{
		Pairs: []config.PairRule{{
			ID: "schema-docs", WhenChanged: []string{"**/*.sql"}, RequireChanged: []string{"**/*.md"},
			Message: "schema needs docs",
		}},
	}
	findings, err := Lint(Input{
		Rules:        cfg,
		ChangedFiles: []gitx.ChangedFile{{Path: "db/schema.sql", Status: gitx.StatusModified}},
		ReadFile:     func(string) (string, error) { return "", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].RuleID != "schema-docs" {
		t.Fatalf("findings=%#v", findings)
	}
}

func TestForbiddenRegexFlags(t *testing.T) {
	diffs := diffparse.ParseUnified(`diff --git a/a.txt b/a.txt
--- a/a.txt
+++ b/a.txt
@@ -0,0 +1,1 @@
+SECRET_TOKEN
`)
	cfg := config.File{
		Forbidden: []config.ForbiddenRule{{
			ID: "ci", Pattern: "^secret_token$", Flags: "im", Message: "no secret",
		}},
	}
	findings, err := Lint(Input{
		Rules:        cfg,
		Diffs:        diffs,
		ChangedFiles: []gitx.ChangedFile{{Path: "a.txt", Status: gitx.StatusModified}},
		ReadFile:     func(string) (string, error) { return "SECRET_TOKEN\n", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].RuleID != "ci" {
		t.Fatalf("findings=%#v", findings)
	}

	badCfg := config.File{
		Forbidden: []config.ForbiddenRule{{
			ID: "bad-flag", Pattern: "secret", Flags: "g", Message: "no secret",
		}},
	}
	if _, err := Lint(Input{
		Rules:        badCfg,
		Diffs:        diffs,
		ChangedFiles: []gitx.ChangedFile{{Path: "a.txt", Status: gitx.StatusModified}},
		ReadFile:     func(string) (string, error) { return "SECRET_TOKEN\n", nil },
	}); err == nil {
		t.Fatal("expected error for unsupported regex flag")
	}
}

func TestMultiFileForbiddenAndTokensMatching(t *testing.T) {
	cfg := config.File{
		Forbidden: []config.ForbiddenRule{
			{
				ID:      "no-console",
				Pattern: `console\.log\(`,
				Flags:   "i",
				Message: "no console.log",
				Paths:   []string{"**/*.{ts,tsx}"},
				Exclude: []string{"**/*.test.tsx"},
			},
			{
				ID:       "no-todo",
				Pattern:  `FIXME:`,
				Message:  "resolve FIXME",
				Severity: config.SeverityWarning,
			},
		},
		Tokens: []config.TokenRule{
			{
				ID:          "old-color",
				Pattern:     `#ff00ff`,
				Flags:       "i",
				Replacement: "var(--color-accent)",
			},
			{
				ID:       "old-spacing",
				Pattern:  `spacing-old`,
				Message:  "Legacy spacing token.",
				Paths:    []string{"**/*.css"},
				Severity: config.SeverityError,
			},
		},
	}

	rawDiff := strings.Join([]string{
		"diff --git a/src/ui/A.tsx b/src/ui/A.tsx",
		"--- a/src/ui/A.tsx",
		"+++ b/src/ui/A.tsx",
		"@@ -1,1 +1,3 @@",
		" export const a = 1;",
		"+CONSOLE.LOG('a');",
		"+const color = '#FF00FF';",
		"diff --git a/src/ui/B.tsx b/src/ui/B.tsx",
		"--- a/src/ui/B.tsx",
		"+++ b/src/ui/B.tsx",
		"@@ -1,1 +1,3 @@",
		" export const b = 1;",
		"+console.log('b'); // FIXME: remove",
		"+const bg = '#ff00ff';",
		"diff --git a/src/ui/B.test.tsx b/src/ui/B.test.tsx",
		"--- a/src/ui/B.test.tsx",
		"+++ b/src/ui/B.test.tsx",
		"@@ -1,1 +1,2 @@",
		" export const t = 1;",
		"+console.log('allowed in test');",
		"diff --git a/src/styles/theme.css b/src/styles/theme.css",
		"--- a/src/styles/theme.css",
		"+++ b/src/styles/theme.css",
		"@@ -1,1 +1,3 @@",
		" .root {}",
		"+.a { color: #Ff00fF; }",
		"+.b { margin: var(--spacing-old); }",
		"",
	}, "\n")

	diffs := diffparse.ParseUnified(rawDiff)
	findings, err := Lint(Input{
		Rules: cfg,
		Diffs: diffs,
		ChangedFiles: []gitx.ChangedFile{
			{Path: "src/ui/A.tsx", Status: gitx.StatusModified},
			{Path: "src/ui/B.tsx", Status: gitx.StatusModified},
			{Path: "src/ui/B.test.tsx", Status: gitx.StatusModified},
			{Path: "src/styles/theme.css", Status: gitx.StatusModified},
		},
		ReadFile: func(string) (string, error) { return "", nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []Finding{
		{RuleID: "no-console", Severity: "error", File: "src/ui/A.tsx", Line: 2, Message: "no console.log"},
		{RuleID: "old-color", Severity: "warning", File: "src/ui/A.tsx", Line: 3, Message: "Deprecated token or pattern matched /#ff00ff/. Use var(--color-accent) instead."},
		{RuleID: "no-console", Severity: "error", File: "src/ui/B.tsx", Line: 2, Message: "no console.log"},
		{RuleID: "no-todo", Severity: "warning", File: "src/ui/B.tsx", Line: 2, Message: "resolve FIXME"},
		{RuleID: "old-color", Severity: "warning", File: "src/ui/B.tsx", Line: 3, Message: "Deprecated token or pattern matched /#ff00ff/. Use var(--color-accent) instead."},
		{RuleID: "old-color", Severity: "warning", File: "src/styles/theme.css", Line: 2, Message: "Deprecated token or pattern matched /#ff00ff/. Use var(--color-accent) instead."},
		{RuleID: "old-spacing", Severity: "error", File: "src/styles/theme.css", Line: 3, Message: "Legacy spacing token."},
	}

	if len(findings) != len(want) {
		t.Fatalf("got %d findings, want %d:\ngot:  %#v\nwant: %#v", len(findings), len(want), findings, want)
	}
	for i := range want {
		if findings[i] != want[i] {
			t.Fatalf("finding[%d] = %#v, want %#v", i, findings[i], want[i])
		}
	}
}

func TestInvalidRegexOnInScopeFile(t *testing.T) {
	diffs := diffparse.ParseUnified(`diff --git a/src/ui/Button.tsx b/src/ui/Button.tsx
--- a/src/ui/Button.tsx
+++ b/src/ui/Button.tsx
@@ -1,1 +1,2 @@
 export const x = 1;
+export const y = 2;
`)
	changed := []gitx.ChangedFile{{Path: "src/ui/Button.tsx", Status: gitx.StatusModified}}

	t.Run("forbidden rule", func(t *testing.T) {
		_, err := Lint(Input{
			Rules: config.File{
				Forbidden: []config.ForbiddenRule{{
					ID: "bad-forbidden", Pattern: "[unclosed", Message: "bad",
					Paths: []string{"**/*.tsx"},
				}},
			},
			Diffs:        diffs,
			ChangedFiles: changed,
			ReadFile:     func(string) (string, error) { return "", nil },
		})
		if err == nil || !strings.Contains(err.Error(), "invalid regular expression /[unclosed/") {
			t.Fatalf("expected invalid regex error, got %v", err)
		}
	})

	t.Run("tokens rule", func(t *testing.T) {
		_, err := Lint(Input{
			Rules: config.File{
				Tokens: []config.TokenRule{{
					ID: "bad-token", Pattern: "(unclosed",
				}},
			},
			Diffs:        diffs,
			ChangedFiles: changed,
			ReadFile:     func(string) (string, error) { return "", nil },
		})
		if err == nil || !strings.Contains(err.Error(), "invalid regular expression /(unclosed/") {
			t.Fatalf("expected invalid regex error, got %v", err)
		}
	})

	t.Run("error order preserved", func(t *testing.T) {
		_, err := Lint(Input{
			Rules: config.File{
				Forbidden: []config.ForbiddenRule{
					{ID: "first-bad", Pattern: "[first", Message: "bad", Paths: []string{"**/*.tsx"}},
					{ID: "second-bad", Pattern: "[second", Message: "bad", Paths: []string{"**/*.tsx"}},
				},
			},
			Diffs:        diffs,
			ChangedFiles: changed,
			ReadFile:     func(string) (string, error) { return "", nil },
		})
		if err == nil || !strings.Contains(err.Error(), "invalid regular expression /[first/") {
			t.Fatalf("expected first invalid regex error, got %v", err)
		}
	})
}

func TestInvalidRegexOnOutOfScopeOrNoAddedLines(t *testing.T) {
	mdDiff := diffparse.ParseUnified(`diff --git a/docs/README.md b/docs/README.md
--- a/docs/README.md
+++ b/docs/README.md
@@ -1,1 +1,2 @@
 # Title
+Added line
`)
	deleteOnlyDiff := diffparse.ParseUnified(`diff --git a/src/ui/Button.tsx b/src/ui/Button.tsx
--- a/src/ui/Button.tsx
+++ b/src/ui/Button.tsx
@@ -1,2 +1,1 @@
 export const x = 1;
-export const removed = 2;
`)

	cases := []struct {
		name    string
		rules   config.File
		diffs   []diffparse.FileDiff
		changed []gitx.ChangedFile
	}{
		{
			name: "forbidden out of scope",
			rules: config.File{
				Forbidden: []config.ForbiddenRule{{
					ID: "bad-forbidden", Pattern: "[unclosed", Message: "bad",
					Paths: []string{"**/*.tsx"},
				}},
			},
			diffs:   mdDiff,
			changed: []gitx.ChangedFile{{Path: "docs/README.md", Status: gitx.StatusModified}},
		},
		{
			name: "forbidden excluded",
			rules: config.File{
				Forbidden: []config.ForbiddenRule{{
					ID: "bad-forbidden", Pattern: "[unclosed", Message: "bad",
					Paths:   []string{"**/*.md"},
					Exclude: []string{"docs/**"},
				}},
			},
			diffs:   mdDiff,
			changed: []gitx.ChangedFile{{Path: "docs/README.md", Status: gitx.StatusModified}},
		},
		{
			name: "forbidden zero added lines",
			rules: config.File{
				Forbidden: []config.ForbiddenRule{{
					ID: "bad-forbidden", Pattern: "[unclosed", Message: "bad",
					Paths: []string{"**/*.tsx"},
				}},
			},
			diffs:   deleteOnlyDiff,
			changed: []gitx.ChangedFile{{Path: "src/ui/Button.tsx", Status: gitx.StatusModified}},
		},
		{
			name: "tokens out of scope",
			rules: config.File{
				Tokens: []config.TokenRule{{
					ID: "bad-token", Pattern: "(unclosed",
				}},
			},
			diffs:   mdDiff,
			changed: []gitx.ChangedFile{{Path: "docs/README.md", Status: gitx.StatusModified}},
		},
		{
			name: "tokens zero added lines",
			rules: config.File{
				Tokens: []config.TokenRule{{
					ID: "bad-token", Pattern: "(unclosed",
				}},
			},
			diffs:   deleteOnlyDiff,
			changed: []gitx.ChangedFile{{Path: "src/ui/Button.tsx", Status: gitx.StatusModified}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			findings, err := Lint(Input{
				Rules:        tc.rules,
				Diffs:        tc.diffs,
				ChangedFiles: tc.changed,
				ReadFile:     func(string) (string, error) { return "", nil },
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(findings) != 0 {
				t.Fatalf("expected 0 findings, got %#v", findings)
			}
		})
	}
}

func BenchmarkLintRegexCaching(b *testing.B) {
	const (
		numFiles = 200
		numRules = 10
	)

	cfg := config.File{
		Forbidden: make([]config.ForbiddenRule, numRules),
		Tokens:    make([]config.TokenRule, numRules),
	}
	for i := 0; i < numRules; i++ {
		cfg.Forbidden[i] = config.ForbiddenRule{
			ID:      fmt.Sprintf("forbidden-%d", i),
			Pattern: fmt.Sprintf(`from\s+['"]legacy-pkg-%d(?:/[^'"]+)?['"]`, i),
			Flags:   "i",
			Message: "do not import legacy package",
			Paths:   []string{"**/*.tsx"},
		}
		cfg.Tokens[i] = config.TokenRule{
			ID:          fmt.Sprintf("token-%d", i),
			Pattern:     fmt.Sprintf(`var\(--legacy-token-%d(?:-[a-z0-9]+)?\)`, i),
			Flags:       "i",
			Replacement: "var(--new-token)",
			Paths:       []string{"**/*.tsx"},
		}
	}

	var diffBuilder strings.Builder
	changed := make([]gitx.ChangedFile, numFiles)
	for i := 0; i < numFiles; i++ {
		path := fmt.Sprintf("src/ui/Component%03d.tsx", i)
		changed[i] = gitx.ChangedFile{Path: path, Status: gitx.StatusModified}
		fmt.Fprintf(&diffBuilder, "diff --git a/%s b/%s\n", path, path)
		fmt.Fprintf(&diffBuilder, "--- a/%s\n", path)
		fmt.Fprintf(&diffBuilder, "+++ b/%s\n", path)
		diffBuilder.WriteString("@@ -1,1 +1,4 @@\n")
		diffBuilder.WriteString(" export const ok = true;\n")
		diffBuilder.WriteString("+export const value = 42;\n")
		diffBuilder.WriteString("+const className = 'btn-primary';\n")
		diffBuilder.WriteString("+export function render() { return className; }\n")
	}

	in := Input{
		Rules:        cfg,
		Diffs:        diffparse.ParseUnified(diffBuilder.String()),
		ChangedFiles: changed,
		ReadFile:     func(string) (string, error) { return "", nil },
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Lint(in); err != nil {
			b.Fatal(err)
		}
	}
}
