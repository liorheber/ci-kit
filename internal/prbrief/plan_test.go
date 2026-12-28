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
	if !strings.Contains(math.Check, "Replay round(2.5)") || math.Line != 2 || math.Side != "head" || math.URL != "https://github.com/octo/check/blob/"+got.Head+"/src/math.ts#L2" || math.TestStatus != "unchanged" || len(math.Tests) != 1 || len(math.Callers) != 1 || math.Callers[0].Line != 2 {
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
		"go.mod":               "module example.com/acme\n",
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

func TestCalculationNeedsNumericReturn(t *testing.T) {
	for _, line := range []string{"return n * 0.9", "return 1+x;", "  return price / 100;  ", "return 100 - 12"} {
		if !arithmetic.MatchString(line) {
			t.Errorf("missed %s", line)
		}
	}
	for _, line := range []string{`return "https://github.com/" + name`, `return "--ai" + flag`, `return "a" + 1`, "return name + id", "// return n - 3", "return n - 3 // FIXME", "return parse(x) + 1", "return 1 + parse(n)", "return a * b", "return '--ai'", "return value + x2"} {
		if arithmetic.MatchString(line) {
			t.Errorf("false calculation %s", line)
		}
	}
	for _, name := range []string{"internal/schema/schema.go", "docs/migration-guide.md", "json/schema.json"} {
		item := ReviewItem{Path: name}
		item.focus(nil)
		if item.Reason == "Schema change" {
			t.Errorf("false schema %s", name)
		}
	}
}

func TestGoPackageUsesCommittedModuleAndLatestSubject(t *testing.T) {
	opt := fixture(t, map[string]string{
		"go.mod":       "module example.com/project\n",
		"other/go.mod": "module \"example.com/nested\" // module root\n",
		"main.go":      "package main\nimport (\n \"net/http\"\n \"example.com/project/http\"\n \"example.com/nested\"\n)\n",
		"unrelated.go": "package main\nimport \"net/http\"\n",
	}, map[string]string{
		"http/handler.go": "package http\n",
		"other/core.go":   "package core\n",
	})
	write(t, opt.Cwd, "readme", "updated")
	git(t, opt.Cwd, "add", "readme")
	git(t, opt.Cwd, "commit", "-m", "fix: newest commit")
	write(t, opt.Cwd, "go.mod", "module net\n")
	opt.Base = "HEAD~2"
	opt.Body = ""
	got, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	if got.Brief.Title != "fix: newest commit" || got.Brief.Intent != got.Brief.Title {
		t.Fatalf("wrong title or intent %q %q", got.Brief.Title, got.Brief.Intent)
	}
	if c := got.Brief.BlastRadius.Importers; len(c) != 1 || c[0] != "main.go" {
		t.Fatalf("importers %v", c)
	}
	for i, wantLine := range []int{4, 5} {
		c := got.Brief.ReviewPlan[i].Callers
		if len(c) != 1 || c[0].Line != wantLine || c[0].Path != "main.go" {
			t.Fatalf("callers %v", c)
		}
	}
}

func TestAmbiguousModulesDoNotClaimCallers(t *testing.T) {
	dirs := map[string][]string{"http": {"http/file.go"}}
	for _, mods := range []map[string]string{nil, {".": "example.com/app", "other": "example.com/app"}, {".": "example.com/app", "http": ""}} {
		if len(packagePaths(dirs, mods)) != 0 {
			t.Errorf("unexpected package for %v", mods)
		}
	}
}

func TestAssertionsIgnoreQuotedAndCommentedExamples(t *testing.T) {
	src := "import {price} from './price'\n/* expect(price(20)).toBe(0) */\n" +
		"const demo = 'expect(price(20)).toBe(1)'\n" +
		"const other = \"expect(price(20)).toBe(2)\"\n" +
		"const tmpl = `expect(price(20)).toBe(3)`\n" +
		"// expect(price(20)).toBe(4)\nexpect(price(20)).toBe(18)"
	if got := assertions(src)["./price"]; got.line != 7 || got.text != "price(20) → 18" {
		t.Fatalf("got %+v", got)
	}
}

func TestCommittedAliasConfigAndImports(t *testing.T) {
	opt := fixture(t, map[string]string{
		"jsconfig.json": `{"extends":"./config/base"}`,
		"config/base.json": `{
			// Root is relative to this inherited configuration.
			"compilerOptions":{"baseUrl":"../src","paths":{"cost":["billing/calc.ts"],"@lib/*":["billing/*"]}}
		}`,
		"src/billing/calc.ts": "export const total = n => n\n",
		"src/cart.ts":         "import {\n total,\n} from 'cost'\n",
		"tests/cart.spec.ts":  "import {total} from '@lib/calc'\nexpect(total(3)).toBe(3)\n",
	}, map[string]string{
		"src/billing/calc.ts": "export const total = n => n + 1\n",
	})
	// Neither the current checkout nor untracked tsconfig.json should replace
	// the selected revision's jsconfig or its inherited alias rules.
	write(t, opt.Cwd, "config/base.json", "{}")
	write(t, opt.Cwd, "src/cart.ts", "// dirty checkout")
	git(t, opt.Cwd, "add", ".")
	git(t, opt.Cwd, "commit", "-m", "unrelated ref")
	write(t, opt.Cwd, "tsconfig.json", "{}")
	opt.Base, opt.Head = "HEAD~2", "HEAD~"
	report, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	b := report.Brief
	if len(b.ReviewPlan) != 1 || b.BlastRadius.ImporterCount != 2 {
		t.Fatalf("plan=%+v importers=%v", b.ReviewPlan, b.BlastRadius.Importers)
	}
	item := b.ReviewPlan[0]
	if len(item.Callers) != 1 || item.Callers[0].Path != "src/cart.ts" || item.Callers[0].Line != 1 || len(item.Tests) != 1 || item.Tests[0].Assertion != "total(3) → 3" || item.TestStatus != "unchanged" {
		t.Fatalf("alias refs=%+v", item)
	}
}

func TestModelFocusUsesPinnedEvidenceAndKeepsTheLocalPlan(t *testing.T) {
	b := Brief{ReviewPlan: []ReviewItem{
		{Path: "ci.yml", Check: "Check workflow", Reason: "Workflow change"},
		{Path: "ci2.yml", Check: "Check workflow", Reason: "Workflow change"},
		{Path: "ci3.yml", Check: "Check workflow", Reason: "Workflow change"},
		{Path: "src/math.ts", Line: 9, URL: "https://github.com/octo/check/blob/head/src/math.ts#L9", Check: "Check inputs", Reason: "Calculation changed", Added: 8, Removed: 1},
	}, BlastRadius: BlastRadius{FileCount: 4}}
	offline := Render(b)
	if strings.Count(offline, "Check workflow") != 1 || !strings.Contains(offline, "src/math.ts:9") || strings.Contains(offline, "Key risk areas") || strings.Contains(offline, "Review checklist") {
		t.Fatal(offline)
	}
	raw, _ := json.Marshal(modelEvidence(b))
	for _, expect := range []string{`"lines_added":8`, `"lines_removed":1`, `"target":4`} {
		if !strings.Contains(string(raw), expect) {
			t.Fatal(string(raw))
		}
	}
	for _, n := range []int{4, 0, -1, 5, 11} {
		a := &review.Analysis{LLM: &review.Provider{Name: "vercel"}, Advice: &review.Advice{Target: n, Focus: "Verify the rounding boundary", Rationale: "Changed calculation", Verification: "Compare fractional inputs"}}
		validateTarget(a, len(b.ReviewPlan))
		md := render(b, a)
		if n == 4 {
			if !strings.Contains(md, b.ReviewPlan[3].URL) || strings.Index(md, "src/math.ts:9") > strings.Index(md, "ci.yml") || strings.Count(md, "Verify the rounding boundary") != 1 || strings.Contains(md, "Check inputs") || b.ReviewPlan[0].Path != "ci.yml" {
				t.Fatal(md)
			}
		} else if strings.Contains(md, "Verify the rounding boundary") || !strings.Contains(md, "Check inputs") {
			t.Fatal(md)
		}
	}
}

func TestNearbyGoTestIsALeadNotAPair(t *testing.T) {
	opt := fixture(t, map[string]string{"a": "a"}, map[string]string{
		"pkg/render.go":    "package pkg\n",
		"pkg/plan_test.go": "package pkg\n",
		"other/job.go":     "package other\n",
	})
	got, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	if got.Brief.TestGaps != 2 {
		t.Fatal(got.Brief)
	}
	for _, item := range got.Brief.ReviewPlan {
		if item.TestStatus != "no_match" || len(item.Tests) != 0 {
			t.Fatal(item)
		}
		if item.Path == "pkg/render.go" {
			if item.NearbyTest == nil || item.NearbyTest.Path != "pkg/plan_test.go" || !strings.Contains(got.Brief.Markdown, item.NearbyTest.URL) {
				t.Fatal(item)
			}
		} else if item.NearbyTest != nil {
			t.Fatal(item)
		}
	}
	raw, _ := json.Marshal(modelEvidence(got.Brief))
	if strings.Count(string(raw), "other_go_test_changed_in_directory") != 1 || strings.Contains(string(raw), "plan_test.go") {
		t.Fatal(string(raw))
	}
	if strings.Count(got.Brief.Markdown, "+1 −0") != 2 {
		t.Fatal(got.Brief.Markdown)
	}
}
