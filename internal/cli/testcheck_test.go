package cli

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/testcheck"
)

func testCheckCommand(t *testing.T, dir string, code int, args ...string) (string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	if got := Run(append([]string{"--cwd", dir, "test-check"}, args...), &out, &stderr); got != code {
		t.Fatalf("code %d, want %d, args %v, stdout %s stderr %s", got, code, args, &out, &stderr)
	}
	if HasANSI(out.String()) {
		t.Fatal(out.String())
	}
	return out.String(), stderr.String()
}

func TestTestCheckCLI(t *testing.T) {
	dir := t.TempDir()
	reports := t.TempDir()
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("GITHUB_EVENT_PATH", "")
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(reports, "summary"))
	t.Setenv("GITHUB_OUTPUT", filepath.Join(reports, "outputs"))
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=CI", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	write(t, dir, "go.mod", "module example.org/shop\n\ngo 1.22\n")
	write(t, dir, "price.go", "package shop\n\nfunc Price(n int) int { return n }\n")
	git("add", ".")
	git("commit", "-qm", "base")
	write(t, dir, "price.go", "package shop\n\nfunc Price(n int) int {\n\tif n >= 20 {\n\t\treturn n - 2\n\t}\n\treturn n\n}\n")
	write(t, dir, "price_test.go", `package shop

import "testing"

func TestLargeOrder(t *testing.T) {
	if got := Price(20); got != 18 {
		t.Fatalf("got %d, want 18", got)
	}
}

func TestSmallOrder(t *testing.T) {
	if Price(5) != 5 {
		t.Fatal("changed a small order")
	}
}
`)
	git("add", ".")
	git("commit", "-qm", "Discount large orders")

	parse := func(raw string) (r testcheck.Report) {
		t.Helper()
		if err := json.Unmarshal([]byte(raw), &r); err != nil || r.Command != "test-check" {
			t.Fatal(err, raw)
		}
		return r
	}
	raw, stderr := testCheckCommand(t, dir, 0, "--base", "HEAD~1", "--dry-run", "--json")
	if r := parse(raw); r.Status != "preview" || len(r.Tests) != 2 || len(r.Runs) == 0 || stderr != "" {
		t.Fatal(raw, stderr)
	}

	raw, stderr = testCheckCommand(t, dir, 0, "--base", "HEAD~1", "--repeat", "1", "--json", "--summary", "--report-dir", reports)
	r := parse(raw)
	if !r.OK || r.Status != "review" || r.Summary.FailsBefore != 1 || r.Summary.PassesBefore != 1 || stderr != "" {
		t.Fatal(raw, stderr)
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(reports, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, line := range []string{"status=review", "tests=2", "fails-before=1", "passes-before=1", "not-run=0"} {
		if !strings.Contains(read("outputs"), line+"\n") {
			t.Fatal(line, read("outputs"))
		}
	}
	if !strings.Contains(read("summary"), "TestSmallOrder") || !strings.Contains(read("test-check.md"), "test-check.dark.svg") {
		t.Fatal(read("summary"), read("test-check.md"))
	}
	for _, theme := range []string{"dark", "light"} {
		if svg := read("test-check." + theme + ".svg"); !strings.Contains(svg, "TestSmallOrder") || xml.Unmarshal([]byte(svg), new(any)) != nil {
			t.Fatal("invalid SVG report")
		}
	}

	// A finding blocks only when asked, by flag or by policy.
	var weak string
	for _, test := range r.Tests {
		if test.Verdict == testcheck.PassesBefore {
			weak = test.ID
		}
	}
	raw, _ = testCheckCommand(t, dir, 1, "--base", "HEAD~1", "--repeat", "1", "--strict", "--test", weak, "--json")
	if r := parse(raw); r.OK || len(r.Tests) != 1 || r.Tests[0].Verdict != testcheck.PassesBefore {
		t.Fatal(raw)
	}
	write(t, dir, ".ci-kit.yml", "test_check:\n  strict: true\n  repeat: 1\n")
	out, stderr := testCheckCommand(t, dir, 1, "--base", "HEAD~1")
	if !strings.HasPrefix(out, "Test check · 1 test already passed before this change") || stderr == "" {
		t.Fatal(out, stderr)
	}

	for _, args := range [][]string{
		{"--base", "missing"}, {"--base", "HEAD~1", "--repeat", "21"}, {"--base", "HEAD~1", "--test", "nope"},
		{"--markdown"}, {"--base", "HEAD~1", "--command", "true"},
	} {
		out, stderr := testCheckCommand(t, dir, 2, append(args, "--json")...)
		var envelope struct {
			OK             bool
			Command, Error string
		}
		if out != "" || json.Unmarshal([]byte(stderr), &envelope) != nil || envelope.OK || envelope.Command != "test-check" || envelope.Error == "" {
			t.Fatal("bad JSON error", args, out, stderr)
		}
	}
}
