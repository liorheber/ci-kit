package jevlint

import (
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
