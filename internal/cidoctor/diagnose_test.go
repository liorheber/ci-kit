package cidoctor

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestDiagnoseFailures(t *testing.T) {
	for _, tt := range []struct {
		log, category, decision string
	}{
		{"##[error]Failed to fetch package: 503 Service Unavailable", "transient", "rerun"},
		{"Error: read ECONNRESET", "transient", "rerun"},
		{"--- FAIL: TestUnauthorized (0.01s)", "test", "fix"},
		{"+ echo HTTP 503", "unknown", "review"},
		{"npm ERR! code EAI_AGAIN\nnpm ERR! syscall getaddrinfo", "transient", "rerun"},
		{"##[error]The runner has lost communication with the server.", "transient", "rerun"},
		{"##[error]Resource not accessible by integration", "access", "review"},
		{"Error: missing required secret DEPLOY_TOKEN", "access", "review"},
		{"No space left on device", "resources", "review"},
		{"##[error]Process completed with exit code 137.", "resources", "review"},
		{"error: deployment api exceeded its progress deadline", "deployment", "review"},
		{"npm ci can only install packages when your package.json and package-lock.json are in sync", "dependencies", "fix"},
		{"./cmd/main.go:5:9: undefined: serve", "build", "fix"},
		{"src/app.ts(42,3): error TS2322: Type 'string' is not assignable to type 'number'.", "build", "fix"},
		{"[warn] Code style issues found in 2 files. Run Prettier with --write to fix.", "lint", "fix"},
		{"FAILED tests/test_status.py::test_ok - AssertionError: 503 Service Unavailable", "test", "fix"},
		{"Error: read ECONNRESET\n--- FAIL: TestRetry", "test", "fix"},
		{"##[warning]HTTP 503\n##[error]Process completed with exit code 1.", "unknown", "review"},
		{"##[group]Run echo HTTP 503\n##[endgroup]\nProcess completed with exit code 1.", "unknown", "review"},
		{"fetch failed with HTTP 503\n##[group]Run deploy\n##[endgroup]\nexit 1", "unknown", "review"},
		{"fetch failed with HTTP 503\n##[error]invalid deployment target", "unknown", "review"},
		{"retrying after ECONNRESET\n##[error]Process completed with exit code 1.", "unknown", "review"},
	} {
		t.Run(tt.log, func(t *testing.T) {
			f := diagnose(tt.log)
			if f.Category != tt.category || f.Decision != tt.decision || f.Advice == "" || (tt.category != "unknown" && f.Evidence == "") {
				t.Errorf("diagnose(%q) = %+v", tt.log, f)
			}
		})
	}
	if f := diagnose("unmatched job output\nsensitive data"); f.Evidence != "" {
		t.Fatalf("unexpected excerpt: %q", f.Evidence)
	}
}

func TestDiagnoseRegistry(t *testing.T) {
	f := diagnose("2026-12-10T10:04:30Z npm error code E503\n" +
		"2026-12-10T10:04:30Z npm error 503 Service Unavailable - GET https://registry.npmjs.org/esbuild\n" +
		"2026-12-10T10:04:30Z ##[error]Process completed with exit code 1.")
	if f.Decision != "rerun" || !strings.Contains(f.Evidence, "registry.npmjs.org") || !strings.Contains(f.Advice, "server error") {
		t.Errorf("unexpected registry diagnosis %+v", f)
	}
}

func TestDiagnoseTestDetail(t *testing.T) {
	const ts = "2026-12-26T21:20:19.1234567Z "
	f := diagnose(ts + "\x1b[31m--- FAIL: TestInvoice (0.02s)\x1b[0m\r\n" +
		ts + "    invoice_test.go:42: got 13, want 12\n" +
		ts + "##[error]Process completed with exit code 1.")
	if !strings.Contains(f.Advice, "go test ./... -run '^TestInvoice$'") {
		t.Fatal(f)
	}
	if f.Evidence != "--- FAIL: TestInvoice (0.02s)  invoice_test.go:42: got 13, want 12" {
		t.Errorf("unexpected evidence %q", f.Evidence)
	}
}

func TestDiagnoseFallback(t *testing.T) {
	const code = "Process completed with exit code 1."
	if f := diagnose("##[error]" + code); f.Decision != "review" || f.Evidence != code {
		t.Fatal(f)
	}
	if f := diagnose("##[error]Invalid resource type\n##[error]" + code); f.Evidence != "Invalid resource type" {
		t.Fatal(f)
	}
	if f := diagnose("--- FAIL: TestInvoice';echo"); strings.Contains(f.Advice, "go test") {
		t.Fatal(f)
	}
}

func TestDiagnoseGofmt(t *testing.T) {
	log := "##[group]Run gofmt -l .\n##[endgroup]\n./a.go\na.go\n./pkg/b.go\n##[error]Process completed with exit code 1."
	f := diagnose(log)
	if f.Category != "gofmt" || f.Decision != "fix" || !slices.Equal(f.Files, []string{"a.go", "pkg/b.go"}) {
		t.Fatal(f)
	}
	const diagnostic = ":1:1: File is not properly formatted (gofmt)"
	if f := diagnose("##[error]./pkg/a.go" + diagnostic); !slices.Equal(f.Files, []string{"pkg/a.go"}) {
		t.Fatal(f)
	}
	for _, path := range []string{"../a.go", "/a.go", "pkg/../a.go", ".github/a.go", "vendor/a.go", "main.sh", "echo a.go", "a.go; b.go"} {
		if f := diagnose(path + diagnostic); len(f.Files) != 0 {
			t.Errorf("accepted %q", path)
		}
	}
	if f := diagnose("a.go" + diagnostic + "\n./b.go:3:10: undefined: price"); f.Category != "build" || len(f.Files) > 0 {
		t.Fatal(f)
	}
}

func TestDiagnoseGofmtLimit(t *testing.T) {
	var log strings.Builder
	for i := 0; i <= maxFormatFiles; i++ {
		fmt.Fprintf(&log, "pkg/foo%d.go: needs gofmt\n", i)
	}
	f := diagnose(log.String())
	if f.Category == "gofmt" || len(f.Files) > 0 || f.Decision != "fix" {
		t.Fatal(f)
	}
}

func TestCleanEvidence(t *testing.T) {
	for _, secret := range []string{
		"Authorization: Bearer abc", "https://user:pass@example.org", "TOKEN=abc", "password: abc", "SECRET_KEY=abc",
		"ghp_" + "example", "github_pat_" + "example", "https://example.org?sig=abc",
	} {
		if f := diagnose("##[error]access denied " + secret); f.Evidence != "[redacted]" {
			t.Errorf("leaked evidence: %q", f.Evidence)
		}
	}
	got := clean(" \x1b[1m:::warning::hello\n##[error]\x00\u202e" + strings.Repeat("ø", 300))
	if strings.ContainsAny(got, "\x1b\n\x00\u202e") || strings.Contains(got, "::") || strings.Contains(got, "##[") || len([]rune(got)) > 200 {
		t.Errorf("unsafe metadata %q", got)
	}
}

func TestScriptAssertionBeforeExit(t *testing.T) {
	const assertion = "test-install: installer invoked go without pinned version: build ./cmd/example"
	f := diagnose("##[group]Run ./scripts/test-install.sh\n##[endgroup]\n" + assertion + "\n##[error]Process completed with exit code 1.")
	if f.Evidence != assertion || f.Decision != "fix" || !strings.Contains(f.Advice, "version") {
		t.Fatal(f)
	}
}
