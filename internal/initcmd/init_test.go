package initcmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInitWritesScaffold(t *testing.T) {
	dir := t.TempDir()
	result, err := Run(Options{Cwd: dir})
	if err != nil {
		t.Fatal(err)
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
}
