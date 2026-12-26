package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultAndExplicit(t *testing.T) {
	dir := t.TempDir()
	cfg, path, err := Load(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if path != "" || cfg.Version != 1 {
		t.Fatalf("default load path=%q cfg=%#v", path, cfg)
	}
	if DefaultYAML() == "" || Default().Jev.Model == "" {
		t.Fatal("defaults empty")
	}
	file := filepath.Join(dir, ".ci-kit.yml")
	if err := os.WriteFile(file, []byte("version: 1\nforbidden:\n  - id: x\n    pattern: foo\n    message: bar\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, path, err = Load(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if path != ".ci-kit.yml" || len(cfg.Forbidden) != 1 {
		t.Fatalf("loaded path=%s cfg=%#v", path, cfg)
	}
	_, _, err = MustLoad(dir, "missing.yml")
	if err == nil {
		t.Fatal("expected missing config error")
	}
}
