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
	if !result.OK || result.Error != "" {
		t.Fatalf("first run ok=%v error=%q", result.OK, result.Error)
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
	if again.OK || again.Error == "" {
		t.Fatalf("expected second run ok=false with error, got ok=%v error=%q", again.OK, again.Error)
	}
	forced, err := Run(Options{Cwd: dir, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if !forced.OK || forced.Error != "" || len(forced.Wrote) != 2 {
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
