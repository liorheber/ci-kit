package jevlint

import (
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
	"github.com/liorheber/ci-kit/internal/gitx"
)

func TestLineCountGuard(t *testing.T) {
	cfg := config.File{
		Limits: []config.LimitRule{{
			ID: "max-file-lines", MaxLines: 2, Paths: []string{"**/*.go"}, Message: "too big", Severity: "warning",
		}},
	}
	findings, err := Lint(Input{
		Rules:        cfg,
		ChangedFiles: []gitx.ChangedFile{{Path: "big.go", Status: gitx.StatusModified}},
		ReadFile:     func(string) (string, error) { return "a\nb\nc\n", nil },
		FileSize:     func(string) (int, int, error) { return 3, 6, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].RuleID != "max-file-lines" {
		t.Fatalf("findings=%#v", findings)
	}
}

func TestMarkdownMentionsSkip(t *testing.T) {
	md := Markdown(Report{JevSkipped: true, Findings: []Finding{}})
	if !strings.Contains(md, "Jev decision-model rules were skipped") {
		t.Fatalf("md=%s", md)
	}
}
