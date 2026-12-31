package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
	"github.com/liorheber/ci-kit/internal/pngdiff"
	"image/color"
)

func TestVersionJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"version", "--json"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "\033[") {
		t.Fatal("json contained ANSI")
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["name"] != "ci-kit" {
		t.Fatalf("payload=%v", payload)
	}
}

func TestSchemaVisualDiff(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"schema", "visual-diff"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"command": "visual-diff"`) {
		t.Fatalf("schema=%s", stdout.String())
	}
}

func TestInitAndJevLintAndPRBriefOnFixtureRepo(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	write(t, dir, "src/api/handler.go", "package api\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feature")
	write(t, dir, "src/ui/Button.tsx", "import moment from \"moment\"\nexport function Button() { return null }\n")
	write(t, dir, ".ci-kit.yml", `
version: 1
forbidden:
  - id: no-moment
    pattern: "from ['\"]moment['\"]"
    message: Use a maintained date library instead of moment.
    paths: ["**/*.{ts,tsx,js,jsx}"]
`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "fix: stop using moment\n\nFixes #7")

	var stdout, stderr bytes.Buffer
	if code := Run([]string{"init", "--cwd", dir, "--json"}, &stdout, &stderr); code != exitcode.OK {
		t.Fatalf("init code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code := Run([]string{"jev-lint", "--cwd", dir, "--base", "main", "--head", "HEAD", "--json"}, &stdout, &stderr)
	if code != exitcode.Findings {
		t.Fatalf("jev-lint code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	if strings.Contains(stdout.String(), "\033[") {
		t.Fatal("jev-lint json contained ANSI")
	}
	var lint map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &lint); err != nil {
		t.Fatal(err)
	}
	if lint["ok"] != false {
		t.Fatalf("expected lint failure: %v", lint)
	}

	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"pr-brief", "--cwd", dir, "--base", "main", "--head", "HEAD", "--json", "--title", "fix: stop using moment", "--body", "Fixes #7"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("pr-brief code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "Why this happened") {
		t.Fatalf("brief=%s", stdout.String())
	}
}

func TestVisualDiffPNGPair(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.png")
	head := filepath.Join(dir, "head.png")
	bg := color.NRGBA{R: 10, G: 20, B: 30, A: 255}
	fg := color.NRGBA{R: 250, G: 10, B: 10, A: 255}
	if err := pngdiff.WriteSolid(base, 12, 12, bg); err != nil {
		t.Fatal(err)
	}
	if err := pngdiff.WritePixel(head, 12, 12, bg, fg, 2, 2); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run([]string{"visual-diff", "--base-png", base, "--head-png", head, "--output-dir", filepath.Join(dir, "out"), "--json", "--include-aa"}, &stdout, &stderr)
	if code != exitcode.Findings {
		t.Fatalf("code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["failures"].(float64) < 1 {
		t.Fatalf("payload=%v", payload)
	}
}

func TestUnknownCommandExit2(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"no-such-command"}, &stdout, &stderr); code != exitcode.Error {
		t.Fatalf("code=%d", code)
	}
}

func TestSubcommandHelpExitsZero(t *testing.T) {
	commands := []string{"version", "schema", "init", "visual-diff", "lint", "jev-lint", "pr-brief", "prove", "license", "test-check"}
	for _, cmd := range commands {
		for _, flagName := range []string{"--help", "-h"} {
			t.Run(cmd+" "+flagName, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := Run([]string{cmd, flagName}, &stdout, &stderr)
				if code != exitcode.OK {
					t.Fatalf("%s %s: code=%d stdout=%q stderr=%q", cmd, flagName, code, stdout.String(), stderr.String())
				}
				if !strings.Contains(stdout.String(), "Usage of "+cmd) {
					t.Fatalf("%s %s: expected help on stdout, got %q", cmd, flagName, stdout.String())
				}
				if stderr.Len() != 0 {
					t.Fatalf("%s %s: expected empty stderr, got %q", cmd, flagName, stderr.String())
				}
			})
		}
	}
}

func TestLeadingGlobalFlags(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return 1 }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "feat: update button")

	cases := []struct {
		name string
		args []string
	}{
		{"json version", []string{"--json", "version"}},
		{"cwd version", []string{"--cwd", dir, "version"}},
		{"json schema", []string{"--json", "schema", "visual-diff"}},
		{"cwd schema", []string{"--cwd", dir, "schema", "visual-diff"}},
		{"json cwd init", []string{"--json", "--cwd", dir, "init"}},
		{"cwd json visual-diff", []string{"--cwd", dir, "--json", "visual-diff", "--dry-run", "--base", "main", "--head", "HEAD"}},
		{"cwd json jev-lint", []string{"--cwd", dir, "--json", "jev-lint", "--base", "main", "--head", "HEAD"}},
		{"cwd json pr-brief", []string{"--cwd", dir, "--json", "pr-brief", "--base", "main", "--head", "HEAD"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(tc.args, &stdout, &stderr)
			if code != exitcode.OK {
				t.Fatalf("args=%v code=%d stdout=%s stderr=%s", tc.args, code, stdout.String(), stderr.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("args=%v unexpected stderr=%q", tc.args, stderr.String())
			}
		})
	}
}

func TestJSONFlagAndSchemaErrors(t *testing.T) {
	commands := []string{"version", "schema", "init", "visual-diff", "lint", "jev-lint", "pr-brief", "prove", "license", "test-check"}
	for _, cmd := range commands {
		variants := [][]string{
			{cmd, "--json", "--unknown-flag"},
			{cmd, "--unknown-flag", "--json"},
			{"--json", cmd, "--unknown-flag"},
		}
		for _, args := range variants {
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				code := Run(args, &stdout, &stderr)
				if code != exitcode.Error {
					t.Fatalf("args=%v code=%d stderr=%q", args, code, stderr.String())
				}
				if stdout.Len() != 0 {
					t.Fatalf("args=%v expected empty stdout, got %q", args, stdout.String())
				}
				if HasANSI(stderr.String()) {
					t.Fatalf("args=%v stderr contained ANSI: %q", args, stderr.String())
				}
				var env struct {
					OK      bool   `json:"ok"`
					Command string `json:"command"`
					Error   string `json:"error"`
				}
				if err := json.Unmarshal(stderr.Bytes(), &env); err != nil {
					t.Fatalf("args=%v invalid JSON stderr=%q: %v", args, stderr.String(), err)
				}
				if env.OK || env.Command != cmd || env.Error == "" {
					t.Fatalf("args=%v unexpected envelope=%+v", args, env)
				}
			})
		}
	}

	for _, args := range [][]string{{"schema", "--json", "nope"}, {"--json", "schema", "nope"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(args, &stdout, &stderr)
			if code != exitcode.Error {
				t.Fatalf("args=%v code=%d stderr=%q", args, code, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("args=%v expected empty stdout, got %q", args, stdout.String())
			}
			var env struct {
				OK      bool   `json:"ok"`
				Command string `json:"command"`
				Error   string `json:"error"`
			}
			if err := json.Unmarshal(stderr.Bytes(), &env); err != nil {
				t.Fatalf("args=%v invalid JSON stderr=%q: %v", args, stderr.String(), err)
			}
			if env.OK || env.Command != "schema" || env.Error == "" {
				t.Fatalf("args=%v unexpected envelope=%+v", args, env)
			}
		})
	}
}

func TestInitTwicePreservesFiles(t *testing.T) {
	dir := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := Run([]string{"init", "--cwd", dir, "--json"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("first init code=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"init", "--cwd", dir, "--json"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("second init expected exit 0, got %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var payload struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("second init invalid JSON stdout=%q: %v", stdout.String(), err)
	}
	if !payload.OK || payload.Error != "" {
		t.Fatalf("second init expected successful no-op, got %+v", payload)
	}

	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"init", "--cwd", dir, "--json", "--force"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("forced init expected exit 0, got %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}

func TestVisualDiffDryRunWithoutStorybookIndexExitsZero(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return 1 }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change button")

	var stdout, stderr bytes.Buffer
	code := Run([]string{"visual-diff", "--cwd", dir, "--json", "--dry-run", "--base", "main", "--head", "HEAD"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("expected exit 0, got %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var payload struct {
		OK             bool     `json:"ok"`
		ChangedUIFiles []string `json:"changed_ui_files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON stdout=%q: %v", stdout.String(), err)
	}
	if !payload.OK || len(payload.ChangedUIFiles) != 1 {
		t.Fatalf("unexpected payload=%+v", payload)
	}
}

func TestVisualDiffRuntimeErrorExitsTwoEvenWithFailOnDiffFalse(t *testing.T) {
	falseBin, err := exec.LookPath("false")
	if err != nil {
		t.Skip("false binary not found")
	}
	dir := t.TempDir()
	baseDir := filepath.Join(dir, "base")
	headDir := filepath.Join(dir, "head")
	write(t, baseDir, "iframe.html", "<html><body>base</body></html>")
	write(t, headDir, "iframe.html", "<html><body>head</body></html>")
	initGitRepo(t, dir)
	write(t, dir, "src/ui/Button.tsx", "export const n = 1\n")
	write(t, dir, "index.json", `{"entries":{"button--primary":{"type":"story","id":"button--primary","title":"Button","importPath":"./src/ui/Button.tsx"}}}`)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export const n = 2\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change")

	var stdout, stderr bytes.Buffer
	code := Run([]string{
		"visual-diff", "--cwd", dir, "--base", "main", "--head", "HEAD",
		"--base-dir", baseDir, "--head-dir", headDir, "--storybook-index", "index.json",
		"--output-dir", filepath.Join(dir, "out"), "--chrome-path", falseBin,
		"--fail-on-diff=false", "--json",
	}, &stdout, &stderr)
	if code != exitcode.Error {
		t.Fatalf("expected exit 2 on Chrome runtime error, got %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var payload struct {
		OK     bool `json:"ok"`
		Errors int  `json:"errors"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON stdout=%q: %v", stdout.String(), err)
	}
	if payload.OK || payload.Errors != 1 {
		t.Fatalf("unexpected payload=%+v", payload)
	}

	basePNG := filepath.Join(dir, "base.png")
	headPNG := filepath.Join(dir, "head.png")
	bg := color.NRGBA{R: 10, G: 20, B: 30, A: 255}
	fg := color.NRGBA{R: 250, G: 10, B: 10, A: 255}
	if err := pngdiff.WriteSolid(basePNG, 12, 12, bg); err != nil {
		t.Fatal(err)
	}
	if err := pngdiff.WritePixel(headPNG, 12, 12, bg, fg, 2, 2); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"visual-diff", "--base-png", basePNG, "--head-png", headPNG, "--output-dir", filepath.Join(dir, "out1"), "--json", "--include-aa", "--fail-on-diff=true"}, &stdout, &stderr)
	if code != exitcode.Findings {
		t.Fatalf("expected exit 1 for pixel diff with --fail-on-diff=true, got %d", code)
	}
	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"visual-diff", "--base-png", basePNG, "--head-png", headPNG, "--output-dir", filepath.Join(dir, "out2"), "--json", "--include-aa", "--fail-on-diff=false"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("expected exit 0 for pixel diff with --fail-on-diff=false, got %d", code)
	}
}

func TestVisualDiffCLIBraceUIGlobsAndZeroThreshold(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return null }\n")
	write(t, dir, "src/ui/Card.jsx", "export function Card() { return null }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	git(t, dir, "branch", "-M", "main")
	git(t, dir, "checkout", "-b", "feat")
	write(t, dir, "src/ui/Button.tsx", "export function Button() { return 1 }\n")
	write(t, dir, "src/ui/Card.jsx", "export function Card() { return 1 }\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "change ui")

	var stdout, stderr bytes.Buffer
	code := Run([]string{"visual-diff", "--cwd", dir, "--base", "main", "--head", "HEAD", "--dry-run", "--ui-globs", "**/*.{tsx,jsx}", "--json"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("expected exit 0, got %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var payload struct {
		ChangedUIFiles []string `json:"changed_ui_files"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON stdout=%q: %v", stdout.String(), err)
	}
	if len(payload.ChangedUIFiles) != 2 {
		t.Fatalf("expected 2 changed UI files for **/*.{tsx,jsx}, got %#v", payload.ChangedUIFiles)
	}

	// Verify --threshold 0 detects a 1-unit pixel delta while default 0.1 ignores it.
	basePNG := filepath.Join(dir, "base.png")
	headPNG := filepath.Join(dir, "head.png")
	bg := color.NRGBA{R: 100, G: 100, B: 100, A: 255}
	fg := color.NRGBA{R: 101, G: 100, B: 100, A: 255}
	if err := pngdiff.WriteSolid(basePNG, 8, 8, bg); err != nil {
		t.Fatal(err)
	}
	if err := pngdiff.WritePixel(headPNG, 8, 8, bg, fg, 4, 4); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"visual-diff", "--base-png", basePNG, "--head-png", headPNG, "--output-dir", filepath.Join(dir, "out-def"), "--json", "--include-aa"}, &stdout, &stderr)
	if code != exitcode.OK {
		t.Fatalf("default threshold expected exit 0, got %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run([]string{"visual-diff", "--base-png", basePNG, "--head-png", headPNG, "--output-dir", filepath.Join(dir, "out-zero"), "--threshold", "0", "--json", "--include-aa"}, &stdout, &stderr)
	if code != exitcode.Findings {
		t.Fatalf("--threshold 0 expected exit 1, got %d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "init")
	git(t, dir, "config", "user.email", "dev@example.test")
	git(t, dir, "config", "user.name", "Dev")
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverToolFlagsWithoutRunning(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "fixture-should-never-leak")
	t.Setenv("GITHUB_TOKEN", "fixture-should-never-leak")
	var out, stderr bytes.Buffer
	code := Run([]string{"schema"}, &out, &stderr)
	var commands map[string]struct {
		Flags []struct {
			Name, Type string
			Default    any
		}
		Docs, Example string
		AliasFor      string `json:"alias_for"`
	}
	if code != 0 || json.Unmarshal(out.Bytes(), &commands) != nil || strings.Contains(out.String(), "fixture-should-never-leak") {
		t.Fatal(code, stderr.String())
	}
	if commands["jev-lint"].AliasFor != "lint" {
		t.Fatal("missing migration path")
	}
	for name, flag := range map[string]string{"license": "--strict", "test-check": "--repeat", "lint": "--offline", "pr-brief": "--ai", "visual-diff": "--max-stories", "ci-doctor": "--remember"} {
		c := commands[name]
		found := false
		for _, f := range c.Flags {
			if f.Name == flag && f.Type != "" && f.Default != nil {
				found = true
			}
		}
		if !found || !strings.HasPrefix(c.Example, "ci-kit "+name+" --json") || !strings.HasSuffix(c.Docs, name+".md") {
			t.Error("incomplete command discovery", name)
		}
	}
}

func TestConfigSchemaAndValidationWithoutGit(t *testing.T) {
	dir := t.TempDir()
	var out, stderr bytes.Buffer
	if code := Run([]string{"schema", "config"}, &out, &stderr); code != 0 {
		t.Fatal(stderr.String())
	}
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(out.Bytes(), &schema); err != nil || schema.Properties["ignore"] == nil || schema.Properties["targets"] == nil {
		t.Fatal(err, out.String())
	}
	for _, tc := range []struct {
		raw  string
		code int
		want string
	}{
		{"", 2, "no policy found"},
		{"presets: [security]\nignore: [node_modules]", 0, `"valid":true`},
		{"tokens: [{id: old, pattern: x, excldue: [vendor]}]", 2, "excldue"},
	} {
		out.Reset()
		stderr.Reset()
		if tc.raw != "" {
			if err := os.WriteFile(filepath.Join(dir, ".ci-kit.yml"), []byte(tc.raw), 0600); err != nil {
				t.Fatal(err)
			}
		}
		code := Run([]string{"lint", "--cwd", dir, "--validate-config", "--json"}, &out, &stderr)
		if code != tc.code || !json.Valid(append(out.Bytes(), stderr.Bytes()...)) || !strings.Contains(out.String()+stderr.String(), tc.want) || (code != 0 && out.Len() != 0) || (code == 0 && stderr.Len() != 0) {
			t.Fatal(code, out.String(), stderr.String())
		}
	}
}
