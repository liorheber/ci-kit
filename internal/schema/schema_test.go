package schema

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liorheber/ci-kit/internal/changefacts"
	"github.com/liorheber/ci-kit/internal/cidoctor"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/initcmd"
	"github.com/liorheber/ci-kit/internal/jevlint"
	"github.com/liorheber/ci-kit/internal/jsonout"
	"github.com/liorheber/ci-kit/internal/license"
	"github.com/liorheber/ci-kit/internal/pngdiff"
	"github.com/liorheber/ci-kit/internal/prbrief"
	"github.com/liorheber/ci-kit/internal/prove"
	"github.com/liorheber/ci-kit/internal/release"
	"github.com/liorheber/ci-kit/internal/review"
	"github.com/liorheber/ci-kit/internal/testcheck"
	"github.com/liorheber/ci-kit/internal/version"
	"github.com/liorheber/ci-kit/internal/visualdiff"
)

func TestForKnownAndUnknown(t *testing.T) {
	wantCommands := []string{"license", "test-check", "prove", "visual-diff", "lint", "jev-lint", "pr-brief", "release", "ci-doctor", "init", "version", "schema", "error"}
	for _, cmd := range wantCommands {
		got, err := For(cmd)
		if err != nil {
			t.Fatalf("For(%q) unexpected error: %v", cmd, err)
		}
		cs, ok := got.(CommandSchema)
		if !ok {
			t.Fatalf("For(%q) returned %T, want CommandSchema", cmd, got)
		}
		if cs.Command != cmd {
			t.Fatalf("For(%q).Command = %q", cmd, cs.Command)
		}
		if len(cs.ExitCodes) == 0 {
			t.Fatalf("For(%q) has empty exit_codes", cmd)
		}
		if len(cs.Fields) == 0 {
			t.Fatalf("For(%q) has no fields", cmd)
		}
	}

	if _, err := For("no-such-command"); err == nil {
		t.Fatal("expected unknown command error")
	}

	allRaw, err := For("")
	if err != nil {
		t.Fatal(err)
	}
	all := allRaw.(map[string]CommandSchema)
	if len(all) != len(wantCommands) {
		t.Fatalf("len(For(\"\")) = %d, want %d", len(all), len(wantCommands))
	}
}

func TestAllFieldsDocumentedAndNoStaleDocs(t *testing.T) {
	all := All()
	for cmd, cs := range all {
		seen := make(map[string]bool, len(cs.Fields))
		for _, f := range cs.Fields {
			if f.Name == "" {
				t.Errorf("%s: field has empty name", cmd)
			}
			if f.Type == "" {
				t.Errorf("%s: field %q has empty type", cmd, f.Name)
			}
			if strings.TrimSpace(f.Doc) == "" {
				t.Errorf("%s: field %q is missing documentation in fieldDocs", cmd, f.Name)
			}
			if seen[f.Name] {
				t.Errorf("%s: duplicate field %q", cmd, f.Name)
			}
			seen[f.Name] = true
		}
		for docKey := range fieldDocs[cmd] {
			if !seen[docKey] {
				t.Errorf("%s: stale fieldDocs entry %q does not match any reflected struct field", cmd, docKey)
			}
		}
	}
}

func TestSchemaMatchesMarshaledStructs(t *testing.T) {
	var doctorAnalysis cidoctor.Analysis
	if err := json.Unmarshal([]byte(`{
		"source": "internal/app.go:42",
		"rules": "fix",
		"jev": {"provider": "typesafe", "model": "jev-latest", "error": "timeout"},
		"scores": {"retry": 0.1, "fix": 0.9},
		"llm": {"provider": "openai", "model": "gpt-4o", "error": "rate limited"},
		"diagnosis": {"cause": "nil deref", "recommendation": "fix", "suggested_fix": "check nil", "verification": "go test ./..."},
		"skipped": "none"
	}`), &doctorAnalysis); err != nil {
		t.Fatalf("unmarshal cidoctor.Analysis: %v", err)
	}
	sampleIncident := cidoctor.Incident{
		Run:             101,
		Attempt:         1,
		Number:          12,
		WorkflowID:      55,
		Workflow:        "CI",
		Event:           "pull_request",
		Branch:          "feature",
		SHA:             "abcdef1234567890abcdef1234567890abcdef12",
		Date:            "2026-01-01T00:00:00Z",
		JobID:           202,
		Job:             "test",
		Step:            "Run tests",
		Category:        "test",
		Signal:          "TestFoo",
		Decision:        "fix",
		Action:          "none",
		PR:              28,
		Note:            "flaky timeout",
		Outcome:         "retry_passed",
		Followup:        102,
		FollowupAttempt: 2,
		FollowupSHA:     "1234567890abcdef1234567890abcdef12345678",
	}

	reviewScore := 0.72
	sampleReview := &review.Analysis{
		LLM:      &review.Provider{Name: "openai", Model: "gpt-4o", Error: "rate limited"},
		Decision: &review.Provider{Name: "typesafe", Model: "jev-latest", Error: "timeout"},
		Score:    &reviewScore,
		Advice: &review.Advice{
			Target:       1,
			Focus:        "Inspect checkout CTA alignment",
			Rationale:    "Primary button shifted by 4px",
			Verification: "Compare focus PNG against design tokens",
		},
		Skipped: "none",
	}
	sampleFinding := jevlint.Finding{
		RuleID:      "no-moment",
		Severity:    "error",
		File:        "src/date.ts",
		Line:        3,
		Message:     "avoid moment",
		Kind:        "forbidden",
		Evidence:    `import moment from "moment"`,
		Remediation: "Use date-fns or Temporal instead.",
		URL:         "https://example.test/rules/no-moment",
	}
	sampleTrace := jevlint.RuleTrace{
		RuleID:        "no-moment",
		Kind:          "forbidden",
		Status:        "matched",
		Files:         1,
		SelectedFiles: 1,
		Findings:      1,
		Reason:        "matched",
		Witness:       "src/date.ts:3",
		WarnThreshold: 0.5,
		FailThreshold: 0.8,
	}
	sampleRuleEval := jevlint.RuleEval{
		RuleID:   "risky-migration",
		Score:    0.82,
		Severity: "error",
		Questions: []jevlint.QuestionScore{{
			Key:         "risky-migration__q0",
			Question:    "Does this drop a column?",
			Weight:      0.5,
			Probability: 0.9,
			Invert:      true,
			Value:       0.1,
		}},
	}

	sampleFact := changefacts.Fact{
		Related: []string{"ExpireAll"},
		Kind:    "export",
		Change:  "added",
		Name:    "ExpireSession",
		Before:  "func()",
		After:   "func(context.Context)",
		Path:    "src/auth/session.go",
		SHA:     "def456",
		URL:     "https://github.com/owner/repo/blob/def456/src/auth/session.go#L42",
		Line:    42,
		Purpose: "Expire active user sessions",
		Check:   "Verify callers handle expired sessions",
	}
	sampleDepFact := changefacts.Fact{
		Related: []string{"golang.org/x/sys"},
		Kind:    "dependency",
		Change:  "changed",
		Name:    "golang.org/x/net",
		Before:  "v0.20.0",
		After:   "v0.21.0",
		Path:    "go.mod",
		SHA:     "def456",
		URL:     "https://github.com/owner/repo/blob/def456/go.mod#L12",
		Line:    12,
		Purpose: "Upgrade networking dependency",
		Check:   "Run go test ./... after dependency upgrade",
	}
	namedInNote := true
	mentioned := true
	describedScore := 0.85
	var sampleAIRound prove.AIRound
	if err := json.Unmarshal([]byte(`{
		"issue": "no_comparison",
		"strategy": "boundary",
		"inspected_files": 1,
		"feedback": [{
			"setup_step": 1,
			"rejection": "type",
			"status": "base_rejected",
			"base": [10],
			"head": [12]
		}],
		"configured": 1,
		"proposed": 2,
		"rejected": 1,
		"duplicates": 0,
		"limited": 0,
		"accepted": 1,
		"compared": 1,
		"changes": 1,
		"selection_ms": 15,
		"duration_ms": 25
	}`), &sampleAIRound); err != nil {
		t.Fatalf("unmarshal prove.AIRound: %v", err)
	}
	sampleProveOp := prove.Operation{
		Invoke:   json.RawMessage(`[1]`),
		Property: "total",
		Function: "add",
		Args:     json.RawMessage(`[1]`),
		Kwargs:   json.RawMessage(`{"tax":true}`),
	}
	sampleProveInput := prove.Input{
		Observe:   &sampleProveOp,
		Receiver:  json.RawMessage(`{"$new":"Cart"}`),
		Typed:     true,
		Prepare:   []prove.Operation{sampleProveOp},
		Then:      []prove.Operation{sampleProveOp},
		Setup:     []prove.SetupCall{{Function: "reset", Args: []any{1}, Kwargs: map[string]any{"force": true}}},
		Step:      "call",
		PriorArgs: [][]any{{1}},
		Args:      []any{2},
		Kwargs:    map[string]any{"discount": 0.1},
		Source:    "ai",
	}
	sampleProveOutcome := prove.Outcome{
		Kind:  "return",
		Value: 42,
		After: map[string]any{"total": 42},
	}

	licenseConfidence := 0.91
	populated := map[string]any{
		"license": license.Report{
			Command:          "license",
			OK:               true,
			Status:           "review",
			Config:           ".ci-kit.yml",
			Base:             "abc123",
			PolicyConfigured: true,
			Strict:           false,
			Manifests:        []string{"go.mod"},
			Summary: license.Summary{
				Total:    2,
				Checked:  1,
				Allowed:  0,
				Blocked:  0,
				Review:   1,
				Warnings: 1,
			},
			Dependencies: []license.Result{{
				Dependency: license.Dependency{
					Change: &license.Change{
						Kind:            "version",
						PreviousVersion: "v1.0.0",
						PreviousLicense: "MIT",
					},
					Ecosystem:  "go",
					Name:       "example.com/pkg",
					Version:    "v1.1.0",
					Manifest:   "go.mod",
					Path:       "vendor/example.com/pkg",
					Direct:     true,
					Via:        "example.com/root",
					License:    "Apache-2.0",
					Source:     "vendor/example.com/pkg/LICENSE",
					Issue:      "review needed",
					Unverified: true,
				},
				Status:  "review",
				Reasons: []string{"No matching approval."},
				Checks: []license.Check{{
					Requirement: "Commercial use is permitted",
					Result:      "satisfied",
					Confidence:  &licenseConfidence,
					Evidence:    "Permission is hereby granted",
					Line:        3,
				}},
				Obligations: []string{"include_notice"},
				Warnings:    []string{"Required obligation: include_notice"},
			}},
			Gaps: []string{"go.work: check workspace overrides separately"},
			Decision: license.Decision{
				Planned:    1,
				Provider:   "typesafe",
				Model:      "jev-latest",
				Requests:   1,
				Reused:     0,
				Errors:     0,
				SkipReason: "none",
			},
			Notices: &license.Notices{
				Path:     "THIRD_PARTY_NOTICES.md",
				Included: 1,
				Missing:  0,
			},
		},
		"test-check": testcheck.Report{
			Command: "test-check",
			OK:      true,
			Status:  "confirmed",
			Config:  ".ci-kit.yml",
			Base:    "abc123",
			Head:    "def456",
			Strict:  false,
			Repeat:  3,
			Summary: testcheck.Summary{
				Tests:         1,
				FailsBefore:   1,
				PassesBefore:  0,
				Accepted:      0,
				Flaky:         0,
				FailsAfter:    0,
				NotComparable: 0,
				Skipped:       0,
				NotRun:        0,
			},
			Tests: []*testcheck.Test{{
				ID:      "pkg/math_test.go::TestAdd",
				Path:    "pkg/math_test.go",
				Name:    "TestAdd",
				Line:    10,
				Change:  "added",
				Runner:  "go test",
				Verdict: testcheck.FailsBefore,
				Reason:  "failed on the old code and passed on the new code",
				Allowed: "regression guard",
				Before: &testcheck.Side{
					Result:  "fail",
					Runs:    1,
					Passed:  0,
					Failed:  1,
					Message: "got 3, want 4",
				},
				After: &testcheck.Side{
					Result:  "pass",
					Runs:    3,
					Passed:  3,
					Failed:  0,
					Message: "ok",
				},
				Replay: "ci-kit test-check --base abc123 --head def456 --test pkg/math_test.go::TestAdd",
			}},
			Skipped: []testcheck.File{{
				Path:   "pkg/other.spec.rb",
				Reason: "No supported runner for this file.",
			}},
			Support: []string{"pkg/testdata/fixture.json"},
			Runs: []testcheck.Execution{{
				Side:     "new",
				Runner:   "go test",
				Dir:      "pkg",
				Command:  "go test -run '^TestAdd$' .",
				Tests:    1,
				Seconds:  0.12,
				ExitCode: 0,
				Problem:  "none",
			}},
			Notes: []string{"Dependencies changed."},
		},
		"prove": prove.Report{
			SavedContract: 1,
			Gate: &prove.Gate{
				Path:     ".ci-kit/prove-contract.jsonl",
				Blob:     "1111111111111111111111111111111111111111",
				Scope:    "listed_calls",
				Status:   "passed",
				Required: 1,
				Verified: 1,
				Cases: []prove.GateCase{{
					Replay:   "ci-kit prove --replay '{}'",
					Expected: json.RawMessage(`{"kind":"return","value":42}`),
					Actual:   &sampleProveOutcome,
					Line:     1,
					Path:     "calc.py",
					Function: "total",
					Status:   "unchanged",
					Reason:   "matched",
				}},
			},
			ProposalsLoaded: 1,
			BaseImage:       "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			HeadImage:       "sha256:fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210",
			Reductions: []prove.Reduction{{
				ChangeIndex: 0,
				Input:       sampleProveInput,
				Replay:      "ci-kit prove --replay '{}'",
			}},
			Exploration: &prove.Exploration{Attempts: 3, Compared: 2, Changes: 1},
			Decisions: &prove.Decisions{
				Provider:   "typesafe",
				Model:      "jev-latest",
				Status:     "complete",
				DurationMS: 12,
				Reviews: []prove.Priority{{
					ChangeIndex:  0,
					ReviewScore:  0.8,
					Reachable:    0.9,
					Observable:   0.85,
					ContractRisk: 0.7,
					Described:    &describedScore,
				}},
			},
			BaseProject: &prove.ProjectPlan{
				Manifests:   []string{"pyproject.toml"},
				Lockfiles:   []string{"uv.lock"},
				SourceRoots: []string{"src"},
				Workloads:   []string{"pytest"},
				Truncated:   false,
			},
			HeadProject: &prove.ProjectPlan{
				Manifests:   []string{"pyproject.toml"},
				Lockfiles:   []string{"uv.lock"},
				SourceRoots: []string{"src"},
				Workloads:   []string{"pytest"},
				Truncated:   false,
			},
			AI: &prove.AIReport{
				Agent:      "fx",
				StopReason: "changes_confirmed",
				Eligible:   1,
				Exercised:  1,
				Provider:   "openai",
				Model:      "gpt-4o",
				Status:     "complete",
				Rounds:     []prove.AIRound{sampleAIRound},
			},
			InputChecks: []prove.InputCheck{{
				Path:     "calc.py",
				Function: "total",
				Calls:    1,
				Base:     "found",
				Head:     "found",
			}},
			LineCoverage: []prove.LineCoverage{{
				VerifiedCaller: &prove.CallerEvidence{Path: "app.py", Function: "checkout"},
				Path:           "calc.py",
				Base:           []int{10},
				Head:           []int{12},
			}},
			Edits: []prove.Edit{{
				Path:      "calc.py",
				BaseStart: 10,
				BaseCount: 1,
				HeadStart: 12,
				HeadCount: 2,
			}},
			Coverage: []prove.Coverage{{
				Rejections: map[string]int{"type": 1},
				Obstacles:  map[string]int{"base_rejected": 1},
				EnteredVia: &prove.CallerEvidence{Path: "app.py", Function: "checkout"},
				AICompared: 1,
				Path:       "calc.py",
				Function:   "total",
				Inputs:     2,
				Compared:   1,
				Changes:    1,
			}},
			Exercised: 1,
			Command:   "prove",
			OK:        false,
			Status:    "changed",
			Base:      "abc123",
			Head:      "def456",
			Files:     []string{"calc.py"},
			Targets:   1,
			Compared:  1,
			Sources:   map[string]int{"ai": 1},
			Changes: []prove.Change{{
				Path:      "calc.py",
				Function:  "total",
				Input:     sampleProveInput,
				Before:    sampleProveOutcome,
				After:     sampleProveOutcome,
				Replay:    "ci-kit prove --replay '{}'",
				Mentioned: &mentioned,
				Evidence:  "total(2) changed from 42 to 43",
			}},
			Skipped: []prove.Skip{{
				Path:     "other.py",
				Function: "helper",
				Reason:   "unsupported",
				Count:    1,
			}},
			SavedInputs: 1,
			DurationMS:  42,
		},
		"visual-diff": visualdiff.Report{
			Analysis:       sampleReview,
			MaxDiffPixels:  10,
			MaxDiffRatio:   0.01,
			Threshold:      0.1,
			IncludeAA:      true,
			OmittedTargets: 2,
			OK:             true,
			Command:        "visual-diff",
			Base:           "abc123",
			Head:           "def456",
			ChangedFiles:   []string{"src/ui/Button.tsx"},
			ChangedUIFiles: []string{"src/ui/Button.tsx"},
			Selected: []visualdiff.StoryTarget{{
				ID:         "button--primary",
				Title:      "Button",
				Name:       "Primary",
				ImportPath: "./src/ui/Button.stories.tsx",
				URLPath:    "/iframe.html?id=button--primary&viewMode=story",
			}},
			Results: []visualdiff.TargetResult{{
				Spatial: pngdiff.Spatial{
					SizeChange: &pngdiff.SizeChange{
						BaseWidth:  1280,
						BaseHeight: 720,
						HeadWidth:  1280,
						HeadHeight: 760,
					},
					Width:       1280,
					Height:      760,
					RegionCount: 1,
					Regions: []pngdiff.Region{{
						Shift:      &pngdiff.Shift{DX: 4, DY: -2},
						X:          10,
						Y:          20,
						Width:      100,
						Height:     40,
						DiffPixels: 12,
						Position:   "top left",
					}},
					IgnoredAAPixels: 3,
				},
				FocusPNG:      "out/button.focus.png",
				ID:            "button--primary",
				Title:         "Button",
				Status:        "fail",
				DiffPixels:    12,
				TotalPixels:   100,
				MismatchRatio: 0.12,
				BasePNG:       "out/button.base.png",
				HeadPNG:       "out/button.head.png",
				DiffPNG:       "out/button.diff.png",
				Message:       "mismatch",
			}},
			Failures:  1,
			Errors:    1,
			OutputDir: ".visual-diff",
			Comment:   "updated",
			Error:     "sample error",
		},
		"lint": jevlint.Report{
			OK:                 false,
			Command:            "lint",
			Config:             ".ci-kit.yml",
			Base:               "abc123",
			Head:               "def456",
			Findings:           []jevlint.Finding{sampleFinding},
			Errors:             1,
			Warnings:           2,
			JevSkipped:         false,
			JevRequests:        1,
			JevProvider:        "typesafe",
			JevWire:            "systemone",
			JevModel:           "jev-latest",
			JevResults:         []jevlint.RuleEval{sampleRuleEval},
			SkipReason:         "none",
			Truncated:          true,
			DecisionRules:      1,
			DeterministicRules: 3,
			ChangedFiles:       2,
			IgnoredFiles:       1,
			Trace:              []jevlint.RuleTrace{sampleTrace},
			Comment:            "created",
			Error:              "sample error",
		},
		"jev-lint": jevlint.Report{
			OK:          false,
			Command:     "jev-lint",
			Config:      ".ci-kit.yml",
			Base:        "abc123",
			Head:        "def456",
			Findings:    []jevlint.Finding{sampleFinding},
			Errors:      1,
			Warnings:    2,
			JevSkipped:  false,
			JevRequests: 1,
			JevProvider: "typesafe",
			JevWire:     "systemone",
			JevModel:    "jev-latest",
			JevResults:  []jevlint.RuleEval{sampleRuleEval},
			Trace:       []jevlint.RuleTrace{sampleTrace},
			Comment:     "created",
			Error:       "sample error",
		},
		"pr-brief": prbrief.Report{
			Analysis: sampleReview,
			OK:       true,
			Command:  "pr-brief",
			Base:     "abc123",
			Head:     "def456",
			Brief: prbrief.Brief{
				Changes:        []changefacts.Fact{sampleFact},
				Dependencies:   []changefacts.Fact{sampleDepFact},
				ChangesLimited: true,
				ReviewPlan: []prbrief.ReviewItem{{
					Path:   "src/auth/session.go",
					Status: gitx.StatusModified,
					Line:   42,
					Side:   "head",
					URL:    "https://github.com/owner/repo/blob/def456/src/auth/session.go#L42",
					Reason: "Security-sensitive path with callers",
					Check:  "Verify session expiration edge cases",
					Callers: []prbrief.Reference{{
						Symbol:    "ExpireSession",
						Assertion: "session.Expire(ctx)",
						Path:      "src/api/handler.go",
						Line:      18,
						URL:       "https://github.com/owner/repo/blob/def456/src/api/handler.go#L18",
						Kind:      "import",
						Status:    gitx.StatusModified,
					}},
					Tests: []prbrief.Reference{{
						Symbol:    "ExpireSession",
						Assertion: "if err != nil { t.Fatal(err) }",
						Path:      "src/auth/session_test.go",
						Line:      25,
						URL:       "https://github.com/owner/repo/blob/def456/src/auth/session_test.go#L25",
						Kind:      "test",
						Status:    gitx.StatusModified,
					}},
					TestStatus:  "updated",
					Command:     "go test ./src/auth/...",
					Functions:   []string{"ExpireSession"},
					TestCommand: "go test ./src/auth/... -run '^TestExpireSession$'",
					Added:       12,
					Removed:     3,
					NearbyTest: &prbrief.Reference{
						Symbol:    "ExpireSession",
						Assertion: "t.Fatalf(\"unexpected\")",
						Path:      "src/auth/auth_test.go",
						Line:      10,
						URL:       "https://github.com/owner/repo/blob/def456/src/auth/auth_test.go#L10",
						Kind:      "directory",
						Status:    gitx.StatusModified,
					},
				}},
				TestGaps:       1,
				ScanLimited:    true,
				Title:          "fix: expire sessions",
				Classification: "bugfix",
				Intent:         "Fixes #42",
				Issues:         []int{42},
				Author:         "dev",
				BaseRef:        "main",
				HeadRef:        "feature",
				Labels:         []string{"bug"},
				Commits: []prbrief.Commit{{
					SHA:     "def456",
					Subject: "fix: expire sessions",
					Body:    "Fixes #42",
					Author:  "Dev",
				}},
				BlastRadius: prbrief.BlastRadius{
					FileCount:     1,
					Added:         0,
					Modified:      1,
					Deleted:       0,
					Renamed:       0,
					Groups:        1,
					Tags:          map[string]int{"code": 1},
					ImporterCount: 1,
					Importers:     []string{"src/api/handler.go"},
				},
				Groups: []prbrief.FileGroup{{
					Name: "src/auth",
					Files: []gitx.ChangedFile{{
						Path:    "src/auth/session.go",
						Status:  gitx.StatusRenamed,
						OldPath: "src/auth/old.go",
					}},
				}},
				Risks:     []string{"Auth or security-related paths changed."},
				Checklist: []string{"Does the title and description match the actual diff?"},
				Markdown:  "# PR brief\n",
			},
			Comment: "updated",
			Error:   "sample error",
		},
		"ci-doctor": cidoctor.Report{
			Analysis: &doctorAnalysis,
			Inline:   true,
			Memory: &cidoctor.Memory{
				Expiring: []cidoctor.Incident{sampleIncident},
				Outcomes: cidoctor.Outcomes{
					RetryPassed: 1,
					RetryFailed: 0,
					LaterPassed: 2,
					Unresolved:  1,
					Notes:       []cidoctor.Lesson{{Outcome: "retry_passed", Note: "flaky timeout"}},
				},
				Pruned:    1,
				URL:       "https://github.com/owner/repo/tree/ci-doctor-history",
				Recorded:  true,
				Incidents: []cidoctor.Incident{sampleIncident},
			},
			OK:         false,
			Command:    "ci-doctor",
			Repo:       "owner/repo",
			RunID:      101,
			URL:        "https://github.com/owner/repo/actions/runs/101",
			Workflow:   "CI",
			Attempt:    1,
			Branch:     "feature",
			SHA:        "abcdef1234567890abcdef1234567890abcdef12",
			Conclusion: "failure",
			Decision:   "fix",
			Reason:     "Deterministic test failure detected.",
			Findings: []cidoctor.Finding{{
				JobID:    202,
				Job:      "test",
				Step:     "Run tests",
				URL:      "https://github.com/owner/repo/actions/runs/101/job/202",
				Category: "test",
				Decision: "fix",
				Evidence: "--- FAIL: TestFoo",
				Advice:   "Fix the failing test before retrying.",
				Files:    []string{"internal/app_test.go"},
			}},
			Action: "none",
			Next:   "Fix the test and push a new commit.",
			PRURL:  "https://github.com/owner/repo/pull/29",
		},
		"release": release.Report{
			Review: []release.ReviewStep{{
				SuggestedCopy: "Added `ci-kit release` for evidence-linked release notes.",
				Declaration:   &sampleFact,
				NamedInNote:   &namedInNote,
				Kind:          "declaration",
				SHA:           "def456",
				Impact:        "Export ExpireSession",
				Check:         "Confirm release note mentions ExpireSession",
				Source: &release.Evidence{
					Path:   "internal/release/run.go",
					Line:   49,
					SHA:    "def456",
					Detail: "Added release command entrypoint",
				},
				URL: "https://github.com/owner/repo/blob/def456/internal/release/run.go#L49",
			}},
			Comment: "created",
			Command: "release",
			OK:      true,
			Scope: release.Scope{
				Base:  "abc123",
				Head:  "def456",
				Since: "v0.3.0",
				Repo:  "owner/repo",
				PR:    40,
			},
			Tag:      "v0.4.0",
			Audience: "developers",
			Changes: []release.Change{{
				SHA:   "def456",
				PR:    40,
				Title: "feat: add release command",
				Kind:  "feature",
				Files: []string{"internal/release/run.go"},
				Evidence: []release.Evidence{{
					Path:   "internal/release/run.go",
					Line:   49,
					SHA:    "def456",
					Detail: "Added release command entrypoint",
				}},
				Breaking:   true,
				Migration:  "Pass --check in CI workflows.",
				Flag:       "--check",
				Deprecated: "legacy release script",
				Documented: true,
				RevertedBy: "999999",
				Excluded:   "reverted",
				Group:      "cli",
				Note:       "Added `ci-kit release` to prepare evidence-linked release notes.",
				Source:     "editor",
				Labels:     []string{"feature", "breaking"},
				Truncated:  true,
			}},
			Entries: []release.Entry{{
				Section: "Features",
				Text:    "Added `ci-kit release`.",
				Sources: []string{"def456"},
			}},
			Quality: release.Quality{
				Ready:        true,
				Included:     1,
				Reverted:     0,
				Breaking:     1,
				Documented:   1,
				WithEvidence: 1,
				Blockers: []release.Finding{{
					SHA:    "def456",
					Reason: "Missing migration note",
					Fix:    "Add --migration guidance",
				}},
			},
			Notes: "## Features\n- Added `ci-kit release`.\n",
			Analysis: &release.Analysis{
				LLM:      &review.Provider{Name: "openai", Model: "gpt-4o", Error: "rate limited"},
				Decision: &review.Provider{Name: "typesafe", Model: "jev-latest", Error: "timeout"},
				Results: map[string]release.Assessment{
					"def456": {
						Note:     "Added release notes command.",
						Rejected: "none",
					},
				},
				Skipped:   "none",
				Truncated: true,
				Omitted:   1,
			},
			Memory: &release.Memory{
				Version: 1,
				History: []release.Snapshot{{
					Head:         "def456",
					Base:         "abc123",
					Tag:          "v0.4.0",
					PR:           40,
					Audience:     "developers",
					Entries:      1,
					Blockers:     0,
					Deprecations: []string{"legacy release script"},
				}},
				Corrections: []release.Correction{{
					PR:        40,
					Base:      "abc123",
					Delta:     "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
					SHA:       "def456",
					Audience:  "developers",
					Note:      "Added `ci-kit release`.",
					Migration: "Pass --check in CI workflows.",
				}},
			},
			Actions:  []string{"draft"},
			DraftURL: "https://github.com/owner/repo/releases/tag/v0.4.0",
		},
		"init": initcmd.Result{
			OK:      true,
			Command: "init",
			DryRun:  true,
			Files: []initcmd.File{{
				Path:    ".ci-kit.yml",
				Action:  "create",
				Preview: "version: 1\n",
			}},
			Wrote:    []string{".ci-kit.yml"},
			Skipped:  []string{".github/workflows/ci-kit.yml"},
			Presets:  []string{"go", "security"},
			Detected: []string{"go.mod"},
			Suggestions: []initcmd.Suggestion{{
				Tool:    "release",
				Reason:  "Found CHANGELOG.md.",
				Command: "ci-kit release --check --json",
			}},
			LocalProviders: map[string]string{"advice": "openai", "scoring": "typesafe", "lint": "typesafe"},
		},
		"version": version.Info{
			Name:    "ci-kit",
			Version: "0.2.0",
			Commit:  "abc123",
		},
		"schema": CommandSchema{
			Flags: []Flag{{
				Name:    "--json",
				Type:    "boolean",
				Default: false,
				Doc:     "print JSON",
			}},
			Docs:      "https://github.com/liorheber/ci-kit/blob/main/docs/lint.md",
			Example:   "ci-kit lint --json --offline --explain --base origin/main",
			AliasFor:  "lint",
			Command:   "version",
			ExitCodes: map[string]string{"0": "pass"},
			Fields: []Field{{
				Name: "name",
				Type: "string",
				Doc:  "binary name",
			}},
		},
		"error": jsonout.ErrorEnvelope{
			OK:      false,
			Command: "schema",
			Error:   "unknown command",
		},
	}

	all := All()
	if len(populated) != len(all) {
		t.Fatalf("test covers %d commands, schema.All() has %d", len(populated), len(all))
	}

	for cmd, sample := range populated {
		t.Run(cmd, func(t *testing.T) {
			got, err := For(cmd)
			if err != nil {
				t.Fatalf("For(%q): %v", cmd, err)
			}
			cs := got.(CommandSchema)

			schemaTypes := make(map[string]string, len(cs.Fields))
			hasChildren := make(map[string]bool)
			for _, f := range cs.Fields {
				schemaTypes[f.Name] = f.Type
				if idx := strings.LastIndex(f.Name, "."); idx > 0 {
					parent := strings.TrimSuffix(f.Name[:idx], "[]")
					hasChildren[parent] = true
				}
			}

			raw, err := json.Marshal(sample)
			if err != nil {
				t.Fatalf("marshal %s: %v", cmd, err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("unmarshal %s: %v", cmd, err)
			}

			visited := make(map[string]bool, len(cs.Fields))
			verifyJSONObject(t, cmd, "", decoded, schemaTypes, hasChildren, visited)

			for _, f := range cs.Fields {
				if !visited[f.Name] {
					t.Errorf("%s: schema field %q (%s) was not emitted by populated struct", cmd, f.Name, f.Type)
				}
			}
		})
	}
}

func verifyJSONObject(
	t *testing.T,
	cmd, prefix string,
	obj map[string]any,
	schemaTypes map[string]string,
	hasChildren map[string]bool,
	visited map[string]bool,
) {
	t.Helper()
	for k, v := range obj {
		path := k
		if prefix != "" {
			path = prefix + k
		}
		wantType, ok := schemaTypes[path]
		if !ok {
			t.Errorf("%s: marshaled JSON key %q is missing from schema", cmd, path)
			continue
		}
		visited[path] = true
		verifyJSONValue(t, cmd, path, v, wantType, schemaTypes, hasChildren, visited)
	}
}

func verifyJSONValue(
	t *testing.T,
	cmd, path string,
	v any,
	wantType string,
	schemaTypes map[string]string,
	hasChildren map[string]bool,
	visited map[string]bool,
) {
	t.Helper()
	if v == nil {
		t.Errorf("%s: field %q marshaled as null, want %s", cmd, path, wantType)
		return
	}
	if strings.HasSuffix(wantType, "[]") {
		arr, ok := v.([]any)
		if !ok {
			t.Errorf("%s: field %q has JSON type %T, want array (%s)", cmd, path, v, wantType)
			return
		}
		elemType := strings.TrimSuffix(wantType, "[]")
		for i, elem := range arr {
			if elemType == "object" {
				m, ok := elem.(map[string]any)
				if !ok {
					t.Errorf("%s: %s[%d] has JSON type %T, want object", cmd, path, i, elem)
					continue
				}
				if hasChildren[path] {
					verifyJSONObject(t, cmd, path+"[].", m, schemaTypes, hasChildren, visited)
				}
			} else if strings.HasSuffix(elemType, "[]") {
				verifyJSONValue(t, cmd, path+"[]", elem, elemType, schemaTypes, hasChildren, visited)
			} else {
				verifyJSONScalar(t, cmd, path+"[]", elem, elemType)
			}
		}
		return
	}
	if wantType == "object" {
		m, ok := v.(map[string]any)
		if !ok {
			t.Errorf("%s: field %q has JSON type %T, want object", cmd, path, v)
			return
		}
		if hasChildren[path] {
			verifyJSONObject(t, cmd, path+".", m, schemaTypes, hasChildren, visited)
		}
		return
	}
	verifyJSONScalar(t, cmd, path, v, wantType)
}

func verifyJSONScalar(t *testing.T, cmd, path string, v any, wantType string) {
	t.Helper()
	switch wantType {
	case "boolean":
		if _, ok := v.(bool); !ok {
			t.Errorf("%s: field %q has JSON type %T, want boolean", cmd, path, v)
		}
	case "string":
		if _, ok := v.(string); !ok {
			t.Errorf("%s: field %q has JSON type %T, want string", cmd, path, v)
		}
	case "integer":
		n, ok := v.(float64)
		if !ok || math.Trunc(n) != n {
			t.Errorf("%s: field %q has value %#v (%T), want integer", cmd, path, v, v)
		}
	case "number":
		if _, ok := v.(float64); !ok {
			t.Errorf("%s: field %q has JSON type %T, want number", cmd, path, v)
		}
	case "any":
		// Any non-null JSON value matches.
	default:
		t.Errorf("%s: unexpected schema type %q for field %q", cmd, wantType, path)
	}
}

func TestEmptySlicesMarshalAsEmptyArraysNotNull(t *testing.T) {
	repo := t.TempDir()
	runGit(t, repo, "init")
	runGit(t, repo, "config", "user.email", "dev@example.test")
	runGit(t, repo, "config", "user.name", "Dev")
	writeFile(t, repo, "backend/server.go", "package backend\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-m", "base")
	runGit(t, repo, "branch", "-M", "main")
	runGit(t, repo, "checkout", "-b", "backend-only")
	writeFile(t, repo, "backend/server.go", "package backend\nfunc Serve() {}\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-m", "backend change")

	// 1. visual-diff with backend-only change (0 UI files, 0 selected, 0 results)
	vdBackend, err := visualdiff.Run(visualdiff.Options{
		Cwd:    repo,
		Base:   "main",
		Head:   "HEAD",
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("visualdiff.Run backend-only: %v", err)
	}
	assertNoNullsAndValidArrays(t, "visual-diff", vdBackend)

	// 2. visual-diff with 0 changed files (HEAD..HEAD)
	vdEmpty, err := visualdiff.Run(visualdiff.Options{
		Cwd:    repo,
		Base:   "HEAD",
		Head:   "HEAD",
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("visualdiff.Run empty diff: %v", err)
	}
	assertNoNullsAndValidArrays(t, "visual-diff", vdEmpty)

	// 3. lint & jev-lint with 0 findings
	lintReport, err := jevlint.Run(jevlint.Options{
		Command: "lint",
		Cwd:     repo,
		Base:    "main",
		Head:    "HEAD",
	})
	if err != nil {
		t.Fatalf("jevlint.Run (lint): %v", err)
	}
	assertNoNullsAndValidArrays(t, "lint", lintReport)

	jlReport, err := jevlint.Run(jevlint.Options{
		Cwd:  repo,
		Base: "main",
		Head: "HEAD",
	})
	if err != nil {
		t.Fatalf("jevlint.Run: %v", err)
	}
	assertNoNullsAndValidArrays(t, "jev-lint", jlReport)

	// 4. pr-brief with 0 changed files, 0 commits, 0 issues, 0 labels, 0 importers
	pbReport, err := prbrief.Run(prbrief.Options{
		Cwd:  repo,
		Base: "HEAD",
		Head: "HEAD",
	})
	if err != nil {
		t.Fatalf("prbrief.Run: %v", err)
	}
	assertNoNullsAndValidArrays(t, "pr-brief", pbReport)

	// 5. init (first run: skipped=[], second run: wrote=[])
	initDir := t.TempDir()
	initFirst, err := initcmd.Run(initcmd.Options{Cwd: initDir})
	if err != nil {
		t.Fatalf("initcmd.Run first: %v", err)
	}
	assertNoNullsAndValidArrays(t, "init", initFirst)

	initSecond, err := initcmd.Run(initcmd.Options{Cwd: initDir})
	if err != nil {
		t.Fatalf("initcmd.Run second: %v", err)
	}
	assertNoNullsAndValidArrays(t, "init", initSecond)

	// 6. ci-doctor with a saved log
	logPath := filepath.Join(t.TempDir(), "failure.log")
	if err := os.WriteFile(logPath, []byte("##[error]HTTP 503 Service Unavailable\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doctorReport, err := cidoctor.Run(cidoctor.Options{Log: logPath})
	if err != nil {
		t.Fatalf("cidoctor.Run: %v", err)
	}
	assertNoNullsAndValidArrays(t, "ci-doctor", doctorReport)

	// 7. release with a local range
	releaseReport, err := release.Run(release.Options{
		Cwd:   repo,
		Since: "main",
		Head:  "HEAD",
	})
	if err != nil {
		t.Fatalf("release.Run: %v", err)
	}
	assertNoNullsAndValidArrays(t, "release", releaseReport)

	// 8. prove dry-run with no changed files
	proveReport, err := prove.Run(prove.Options{
		Cwd:       repo,
		Base:      "HEAD",
		Head:      "HEAD",
		DryRun:    true,
		Timeout:   5 * time.Second,
		MaxInputs: 10,
	})
	if err != nil {
		t.Fatalf("prove.Run: %v", err)
	}
	assertNoNullsAndValidArrays(t, "prove", proveReport)

	// 9. license offline with no manifests
	licenseReport, err := license.Run(license.Options{
		Cwd:         repo,
		Offline:     true,
		MaxRequests: 10,
	})
	if err != nil {
		t.Fatalf("license.Run: %v", err)
	}
	assertNoNullsAndValidArrays(t, "license", licenseReport)

	// 10. test-check dry-run with no test changes
	testCheckReport, err := testcheck.Run(context.Background(), testcheck.Options{
		Cwd:     repo,
		Base:    "main",
		Head:    "HEAD",
		DryRun:  true,
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("testcheck.Run: %v", err)
	}
	assertNoNullsAndValidArrays(t, "test-check", testCheckReport)
}

func assertNoNullsAndValidArrays(t *testing.T, cmd string, payload any) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("%s: marshal: %v", cmd, err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("%s: unmarshal: %v", cmd, err)
	}
	assertNoNullRecursive(t, cmd, "", decoded)

	cs := All()[cmd]
	schemaTypes := make(map[string]string, len(cs.Fields))
	for _, f := range cs.Fields {
		schemaTypes[f.Name] = f.Type
	}
	if root, ok := decoded.(map[string]any); ok {
		assertArraysMatchSchema(t, cmd, "", root, schemaTypes)
	}
}

func assertNoNullRecursive(t *testing.T, cmd, path string, v any) {
	t.Helper()
	if v == nil {
		t.Errorf("%s: JSON path %q marshaled as null", cmd, path)
		return
	}
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			next := k
			if path != "" {
				next = path + "." + k
			}
			assertNoNullRecursive(t, cmd, next, val)
		}
	case []any:
		for _, elem := range x {
			assertNoNullRecursive(t, cmd, path+"[]", elem)
		}
	}
}

func assertArraysMatchSchema(t *testing.T, cmd, prefix string, obj map[string]any, schemaTypes map[string]string) {
	t.Helper()
	for k, v := range obj {
		path := k
		if prefix != "" {
			path = prefix + k
		}
		typ := schemaTypes[path]
		if strings.HasSuffix(typ, "[]") {
			arr, ok := v.([]any)
			if !ok {
				t.Errorf("%s: field %q expected JSON array (%s), got %T (%v)", cmd, path, typ, v, v)
				continue
			}
			for _, elem := range arr {
				if m, ok := elem.(map[string]any); ok {
					assertArraysMatchSchema(t, cmd, path+"[].", m, schemaTypes)
				}
			}
		} else if typ == "object" {
			if m, ok := v.(map[string]any); ok {
				assertArraysMatchSchema(t, cmd, path+".", m, schemaTypes)
			}
		}
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func writeFile(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProveInvestigationSchema(t *testing.T) {
	want := map[string]string{
		"ai.status":                         "string",
		"ai.agent":                          "string",
		"ai.stop_reason":                    "string",
		"ai.rounds":                         "object[]",
		"ai.rounds[].configured":            "integer",
		"ai.rounds[].strategy":              "string",
		"ai.rounds[].inspected_files":       "integer",
		"coverage[].rejections":             "object",
		"ai.rounds[].feedback[].setup_step": "integer",
		"ai.rounds[].feedback[].rejection":  "string",
		"ai.rounds[].issue":                 "string",
		"ai.rounds[].feedback":              "object[]",
		"ai.rounds[].feedback[].status":     "string",
		"ai.rounds[].feedback[].base":       "integer[]",
		"ai.rounds[].feedback[].head":       "integer[]",
	}
	for _, field := range All()["prove"].Fields {
		if typ, ok := want[field.Name]; ok {
			if field.Type != typ || field.Doc == "" {
				t.Errorf("expected documented %s, got %#v", typ, field)
			}
			delete(want, field.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing investigation fields %v", want)
	}
}
