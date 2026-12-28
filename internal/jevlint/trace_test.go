package jevlint

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func traceFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
	write(t, dir, ".ci-kit.yml", `
forbidden:
  - id: no-debug
    pattern: debugger
    paths: ["src/**"]
    message: Remove the debugger.
  - id: no-console
    pattern: console
    message: Remove console.
  - id: docs-only
    paths: ["docs/**"]
    pattern: TODO
    message: Resolve TODO.
pairs:
  - id: tested
    when_changed: ["src/**"]
    require_changed: ["tests/**"]
    message: Add a test.
  - id: documented
    when_changed: ["src/**"]
    require_changed: ["docs/**"]
    message: Update docs.
limits:
  - id: max
    paths: ["src/**"]
    max_lines: 1
    max_bytes: 10
decision_rules:
  - id: risk
    message: Investigate this change.
    questions:
      - question: Is there risk?
        weight: 3
      - question: Is it mitigated?
        invert: true
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	write(t, dir, "src/a #1.ts", "debugger // never-export-this-line\nreturn\n")
	write(t, dir, "tests/a.ts", "test\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "head")
	return dir
}

func TestNeutralReportAndCoverage(t *testing.T) {
	t.Setenv("GITHUB_REPOSITORY", "octo/app")
	opt := Options{Command: "lint", Cwd: traceFixture(t), Base: "HEAD^", Offline: true, Explain: true, APIKey: "fake", Provider: "custom"}
	r, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	if r.OK || r.Errors != 2 || r.Warnings != 2 || r.DeterministicRules != 6 || r.ChangedFiles != 2 || len(r.Trace) != 7 {
		t.Fatalf("report %+v", r)
	}
	byID := map[string]RuleTrace{}
	for _, tr := range r.Trace {
		byID[tr.RuleID] = tr
	}
	if byID["tested"].Witness != "tests/a.ts" || byID["documented"].Findings != 1 || byID["max"].Findings != 2 || byID["risk"].Reason != "offline" || byID["docs-only"].Reason != "out_of_scope" || byID["no-console"].Status != "pass" || byID["no-debug"].Status != "matched" {
		t.Fatalf("trace %+v", byID)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{`"command":"lint"`, `"decision":{`, `"skip_reason":"offline"`, `"requests":0`, `"remediation":"Remove the debugger."`} {
		if !strings.Contains(string(raw), fragment) {
			t.Errorf("missing %s in %s", fragment, raw)
		}
	}
	for _, out := range []string{string(raw), Human(r), Markdown(r)} {
		if strings.Contains(out, "never-export-this-line") || strings.Contains(out, "jev_") || (out != Human(r) && !strings.Contains(out, "https://github.com/octo/app/blob/"+r.Head+"/src/a%20%231.ts#L1")) {
			t.Errorf("unsafe or incomplete output %s", out)
		}
	}
	opt.Command = "jev-lint"
	opt.Explain = false
	alias, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(alias)
	if err != nil || !strings.Contains(string(raw), `"jev_skipped":true`) || strings.Contains(string(raw), `"decision":`) || strings.Contains(string(raw), `"evidence":`) {
		t.Fatalf("legacy wire format %s, %v", raw, err)
	}
}

func TestDecisionCoverage(t *testing.T) {
	for _, k := range []string{"TYPESAFE_API_KEY", "JEV_API_KEY", "AI_GATEWAY_API_KEY", "JEV_BASE_URL", "CI_KIT_BASE_URL"} {
		t.Setenv(k, "")
	}
	opt := Options{Command: "lint", Cwd: traceFixture(t), Base: "HEAD^", Explain: true, Provider: "typesafe"}
	r, err := Run(opt)
	if err != nil || r.SkipReason != "missing_api_key" {
		t.Fatalf("%#v %v", r, err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte(`{"answers":{"risk__q0":{"noul":0.9},"risk__q1":{"noul":0.1}}}`))
	}))
	defer server.Close()
	opt.APIKey, opt.BaseURL, opt.Client = "fake", server.URL, server.Client()
	r, err = Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	if r.JevRequests != 1 || r.JevSkipped || r.Trace[len(r.Trace)-1].Status != "matched" || !strings.Contains(Markdown(r), "inverted") || !strings.Contains(Human(r), "Score 0.900 · error threshold 0.850") || !strings.Contains(Human(r), "0.675 points") {
		t.Fatal(Human(r))
	}
	write(t, opt.Cwd, ".ci-kit.yml", "version: 1\n")
	r, err = Run(opt)
	if err != nil || r.SkipReason != "no_rules" || r.JevRequests != 0 || !strings.Contains(Human(r), "ci-kit init") {
		t.Fatalf("%#v %v", r, err)
	}
}

func TestNeutralRenderingEscapesRuleData(t *testing.T) {
	r := Report{Command: "lint", DeterministicRules: 1, Errors: 1, SkipReason: "no_rules", Findings: []Finding{{
		RuleID: "a\n::warning::x", File: "file\n##[error]attack", Message: "\033[0m<img> @team [link](https://example.invalid)", Evidence: "hello\n# injected",
	}}}
	for _, out := range []string{Human(r), Markdown(r)} {
		for _, bad := range []string{"\n::warning", "##[error]", "\n# injected", "\033[0m<img>"} {
			if strings.Contains(out, bad) {
				t.Fatalf("unsafe %s", out)
			}
		}
	}
	if md := Markdown(r); strings.Contains(md, "@team") || strings.Contains(md, "[link](") || strings.Contains(md, "<img>") {
		t.Fatal(md)
	}
}

func TestAutomaticProviderSkips(t *testing.T) {
	clearProviderKeys(t)
	t.Setenv("OPENAI_API_KEY", "   ")
	opt := Options{Command: "lint", Cwd: traceFixture(t), Base: "HEAD^", Explain: true, Provider: "auto"}
	opt.Client = decisionClient(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent a request while skipping model rules")
		return nil, nil
	})
	for _, reason := range []string{"missing_api_key", "offline"} {
		if reason == "offline" {
			t.Setenv("OPENAI_API_KEY", "fixture")
			opt.Offline = true
		}
		r, err := Run(opt)
		if err != nil || r.SkipReason != reason || !r.JevSkipped || r.JevProvider != "" || r.JevRequests != 0 || r.Errors != 2 || r.Trace[len(r.Trace)-1].Reason != reason {
			t.Fatalf("expected deterministic findings and skip %q, got %+v %v", reason, r, err)
		}
		if reason == "missing_api_key" && !strings.Contains(Markdown(r), "no supported API key detected") {
			t.Fatal(Markdown(r))
		}
	}
}

func TestAutomaticProviderNeverRetriesAnotherKey(t *testing.T) {
	clearProviderKeys(t)
	t.Setenv("OPENAI_API_KEY", "openai-fixture")
	t.Setenv("ANTHROPIC_API_KEY", "anthropic-fixture")
	calls := 0
	opt := Options{Command: "lint", Cwd: traceFixture(t), Base: "HEAD^", Provider: "auto"}
	opt.Client = decisionClient(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "api.openai.com" || req.Header.Get("Authorization") != "Bearer openai-fixture" {
			t.Fatal("request routed to wrong provider")
		}
		return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}, nil
	})
	r, err := Run(opt)
	if err != nil || r.OK || r.Error == "" || calls != 1 || strings.Contains(r.Error, "fixture") || r.Errors != 2 {
		t.Fatalf("unexpected provider error or retry, calls=%d err=%v report=%+v", calls, err, r)
	}
}
