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

func TestLimitRuleLinesAndBytesEmitDistinctDefaultMessages(t *testing.T) {
	cfg := config.File{
		Limits: []config.LimitRule{{
			ID: "file-size", MaxLines: 10, MaxBytes: 100, Paths: []string{"**/*.go"}, Severity: "warning",
		}},
	}
	findings, err := Lint(Input{
		Rules:        cfg,
		ChangedFiles: []gitx.ChangedFile{{Path: "big.go", Status: gitx.StatusModified}},
		ReadFile:     func(string) (string, error) { return "", nil },
		FileSize:     func(string) (int, int, error) { return 25, 250, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 {
		t.Fatalf("expected 2 findings, got %#v", findings)
	}
	if findings[0].RuleID != "file-size" || findings[0].Message != "file has 25 lines (max 10)" {
		t.Fatalf("line finding=%#v", findings[0])
	}
	if findings[1].RuleID != "file-size:bytes" || findings[1].Message != "file has 250 bytes (max 100)" {
		t.Fatalf("byte finding=%#v", findings[1])
	}
}

func TestMarkdownMentionsSkip(t *testing.T) {
	md := Markdown(Report{JevSkipped: true, Findings: []Finding{}})
	if !strings.Contains(md, "Jev decision-model rules were skipped") {
		t.Fatalf("md=%s", md)
	}
}
