package prbrief

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/review"
)

func fixture(t *testing.T, base, head map[string]string) Options {
	t.Helper()
	t.Setenv("GITHUB_EVENT_PATH", "")
	t.Setenv("GITHUB_REPOSITORY", "octo/check")
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.name", "Demo")
	git(t, dir, "config", "user.email", "demo@example.com")
	for _, tree := range []map[string]string{base, head} {
		for name, data := range tree {
			if data == "" {
				git(t, dir, "rm", name)
			} else {
				write(t, dir, name, data)
			}
		}
		git(t, dir, "add", ".")
		git(t, dir, "commit", "-m", "private subject")
	}
	return Options{Cwd: dir, Base: "HEAD~", Body: "private description"}
}

func TestPinnedReviewPlan(t *testing.T) {
	opt := fixture(t, map[string]string{
		"src/math.ts":       "export function round(n) { return n }\n",
		"src/bill.ts":       "// import './wrong'\nimport {round} from './math'\n",
		"tests/tax.test.ts": "import {round} from '../src/math'\n// expect(round(9)).toBe(7)\nexpect(round(2.5)).toBe(3)\n",
	}, map[string]string{
		"src/math.ts":         "export function round(n) {\n  return n + 1\n}\n",
		"tests/other.spec.ts": "expect(1).toBe(1)",
		"db/schema.sql":       "-- irreversible\nALTER TABLE orders DROP COLUMN total;\n",
	})
	write(t, opt.Cwd, "src/bill.ts", "// dirty worktree\n")
	write(t, opt.Cwd, "src/math.test.ts", "// untracked\n")
	got, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	plan := got.Brief.ReviewPlan
	if got.Analysis != nil || got.Brief.TestGaps != 1 || len(plan) != 2 || plan[0].Reason != "Possible data loss" || plan[0].Line != 2 {
		t.Fatalf("plan=%+v", got)
	}
	math := plan[1]
	if math.Line != 2 || math.Side != "head" || math.URL != "https://github.com/octo/check/blob/"+got.Head+"/src/math.ts#L2" || math.TestStatus != "unchanged" || len(math.Tests) != 1 || len(math.Callers) != 1 || math.Callers[0].Line != 2 {
		t.Fatalf("math=%+v", math)
	}
	if ref := math.Tests[0]; ref.Line != 3 || ref.Assertion != "round(2.5) → 3" || !strings.Contains(got.Brief.Markdown, ref.URL) || !strings.Contains(Human(got), ref.Assertion) {
		t.Fatalf("assertion=%+v", ref)
	}
	raw, _ := json.Marshal(modelEvidence(got.Brief))
	for _, forbidden := range []string{"private", "round", "https", "ALTER TABLE", "bill.ts", "tax.test"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("leaked %s in %s", forbidden, raw)
		}
	}
}

func TestReviewMatchesAndDeletionSides(t *testing.T) {
	opt := fixture(t, map[string]string{
		"auth/session.go":      "package auth\nfunc Login(){}\n",
		"auth/session_test.go": "package auth\n",
		"app.go":               "package app\n\nimport (\n  alias \"example.com/acme/auth\"\n)\n",
		"old.ts":               "export const removed = true\n",
	}, map[string]string{
		"auth/session.go":             "package auth\nfunc Login() bool {return true}\n",
		"auth/session_test.go":        "",
		"old.ts":                      "",
		"src/price.ts":                "export const price=200\n",
		"src/__tests__/price.spec.ts": "// paired test\n",
	})
	got, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	plan := got.Brief.ReviewPlan
	if len(plan) != 3 || plan[0].TestStatus != "removed" || plan[0].Command != "go test ./auth" || plan[2].TestStatus != "changed" || got.Brief.TestGaps != 1 {
		t.Fatalf("plan=%+v", plan)
	}
	if c := plan[0].Callers; len(c) != 1 || c[0].Line != 4 || c[0].Kind != "package" {
		t.Fatalf("callers=%+v", c)
	}
	if !strings.Contains(plan[0].Tests[0].URL, got.Base) || plan[1].Side != "base" || !strings.Contains(plan[1].URL, got.Base+"/old.ts#L1") {
		t.Fatalf("wrong side %+v", plan)
	}
}

func TestReviewGuardrails(t *testing.T) {
	for _, k := range []string{"TYPESAFE_API_KEY", "JEV_API_KEY", "AI_GATEWAY_API_KEY", "OPENAI_API_KEY", "ANTHROPIC_API_KEY"} {
		t.Setenv(k, "")
	}
	opt := fixture(t, map[string]string{"a": "a"}, map[string]string{
		"unsafe $(false)/file (#4).go": "package a\n",
		"large.ts":                     strings.Repeat("x", 513<<10),
	})
	opt.Body = "safe\n::error::\x1b[35m@org"
	opt.Review = review.Options{AI: true}
	got, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	if got.Analysis == nil || got.Analysis.Skipped == "" || !strings.Contains(got.Brief.Markdown, got.Analysis.Skipped) || !got.Brief.ScanLimited || got.Brief.TestGaps != 0 {
		t.Fatalf("scan=%t analysis=%+v", got.Brief.ScanLimited, got.Analysis)
	}
	if strings.Contains(got.Brief.Markdown, "\x1b") || strings.Contains(Human(got), "::error") || strings.Contains(Human(got), "\x1b") || strings.Contains(got.Brief.Markdown, "go test") || !strings.Contains(got.Brief.Markdown, "file%20%28%234%29.go") {
		t.Fatal(got.Brief.Markdown)
	}
	opt.Base = "HEAD"
	got, err = Run(opt)
	if err != nil || got.Analysis != nil || got.Brief.ReviewPlan == nil || len(got.Brief.ReviewPlan) > 0 {
		t.Fatalf("empty diff %+v %v", got, err)
	}
	opt.Repo = "octo/repo](javascript:x)"
	if _, err := Run(opt); err == nil {
		t.Fatal("unsafe repo accepted")
	}
}

func TestAssertionLimits(t *testing.T) {
	prefix := "import {check} from './test'\n"
	for _, data := range []string{"// expect(check(1)).toBe(1)", "expect(check(123456789)).toEqual(2)", "expect(check('private')).toBe(true)", "expect(other(1)).toBe(1)"} {
		if found := assertions(prefix + data); len(found) != 0 {
			t.Fatalf("expected no assertion, got %v", found)
		}
	}
}
