package initcmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitWritesScaffold(t *testing.T) {
	dir := t.TempDir()
	result, err := Run(Options{Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Fatalf("first run: %+v", result)
	}
	if len(result.Wrote) != 2 {
		t.Fatalf("wrote=%v", result.Wrote)
	}
	if _, err := os.Stat(filepath.Join(dir, ".ci-kit.yml")); err != nil {
		t.Fatal(err)
	}
	again, err := Run(Options{Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Skipped) != 2 {
		t.Fatalf("skipped=%v", again.Skipped)
	}
	if !again.OK || len(again.Wrote) != 0 {
		t.Fatalf("expected successful no-op, got %+v", again)
	}
	forced, err := Run(Options{Cwd: dir, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if !forced.OK || len(forced.Wrote) != 2 {
		t.Fatalf("expected forced run to succeed, got %#v", forced)
	}
}

func TestInitDetectsStackPresets(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".storybook"), 0o755); err != nil {
		t.Fatal(err)
	}
	result, err := Run(Options{Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"go": true, "typescript": true, "migrations": true, "ci-workflows": true, "security": true}
	for _, name := range result.Presets {
		delete(want, name)
	}
	if len(want) != 0 {
		t.Fatalf("presets=%v missing=%v", result.Presets, want)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".ci-kit.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"presets:", "- go", "- typescript", "- migrations", "- ci-workflows", "- security"} {
		if !strings.Contains(string(raw), part) {
			t.Fatalf("scaffold missing %q:\n%s", part, raw)
		}
	}
}

func TestHumanOutput(t *testing.T) {
	okOut := Human(Result{
		OK:      true,
		Command: "init",
		Presets: []string{"go", "security"},
		Files: []File{
			{Path: ".ci-kit.yml", Action: "create"},
			{Path: ".github/workflows/ci-kit.yml", Action: "replace"},
		},
		Wrote: []string{".ci-kit.yml", ".github/workflows/ci-kit.yml"},
		LocalProviders: map[string]string{
			"lint":    "openai",
			"advice":  "",
			"scoring": "anthropic",
		},
		Suggestions: []Suggestion{
			{Tool: "init", Reason: "Review workflow settings.", Command: "ci-kit init --dry-run --json"},
		},
	})
	for _, want := range []string{
		"ci-kit init\n",
		"  suggested presets go, security\n",
		"  wrote .ci-kit.yml\n",
		"  replaced .github/workflows/ci-kit.yml\n",
		"  local lint: openai\n",
		"  local advice: no key\n",
		"  local scoring: anthropic\n",
		"  init  Review workflow settings.\n",
		"    ci-kit init --dry-run --json\n",
		"Review and commit the generated files, then open a pull request.\n",
	} {
		if !strings.Contains(okOut, want) {
			t.Fatalf("Human(ok) missing %q:\n%s", want, okOut)
		}
	}

	dryOut := Human(Result{
		OK:       true,
		Command:  "init",
		DryRun:   true,
		Detected: []string{"CI", "Release"},
		Files: []File{
			{Path: doctorFile, Action: "keep"},
		},
		Skipped: []string{doctorFile},
	})
	for _, want := range []string{
		"ci-kit init (preview only)\n",
		"  watch CI, Release\n",
		"  keep " + doctorFile + "\n",
		"No changes planned. Existing files will be kept.\n",
	} {
		if !strings.Contains(dryOut, want) {
			t.Fatalf("Human(dry) missing %q:\n%s", want, dryOut)
		}
	}

	dryChangeOut := Human(Result{
		OK:      true,
		Command: "init",
		DryRun:  true,
		Presets: []string{"go"},
		Files:   []File{{Path: ".ci-kit.yml", Action: "create"}},
	})
	if !strings.Contains(dryChangeOut, "No files changed. Omit --dry-run to apply.\n") {
		t.Fatalf("Human(dry change) unexpected:\n%s", dryChangeOut)
	}

	noopOut := Human(Result{
		OK:      true,
		Command: "init",
		Presets: []string{"go"},
		Files:   []File{{Path: ".ci-kit.yml", Action: "keep"}},
		Skipped: []string{".ci-kit.yml"},
	})
	for _, want := range []string{
		"  kept .ci-kit.yml\n",
		"No files changed. Existing settings were preserved.\n",
	} {
		if !strings.Contains(noopOut, want) {
			t.Fatalf("Human(noop) missing %q:\n%s", want, noopOut)
		}
	}

	doctorOut := Human(Result{
		OK:       true,
		Command:  "init",
		Detected: []string{"CI\x07"},
		Files:    []File{{Path: doctorFile, Action: "create"}},
		Wrote:    []string{doctorFile},
	})
	if !strings.Contains(doctorOut, "Review the workflow names and permissions, then commit on the default branch.\n") {
		t.Fatalf("Human(doctor) missing doctor footer:\n%s", doctorOut)
	}
	if strings.Contains(doctorOut, "\x07") {
		t.Fatalf("Human(doctor) did not strip control characters:\n%q", doctorOut)
	}
}
