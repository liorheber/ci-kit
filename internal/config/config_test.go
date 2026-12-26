package config

import "testing"

func TestParseDefaultThresholds(t *testing.T) {
	cfg, err := Parse([]byte(`
version: 1
jev:
  rules:
    - id: swallowed-errors
      type: noul
      instructions: Does this change swallow errors silently?
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Jev.Rules) != 1 {
		t.Fatalf("rules=%d", len(cfg.Jev.Rules))
	}
	if cfg.Jev.Rules[0].FailThreshold != 0.85 || cfg.Jev.Rules[0].WarnThreshold != 0.65 {
		t.Fatalf("thresholds=%v %v", cfg.Jev.Rules[0].FailThreshold, cfg.Jev.Rules[0].WarnThreshold)
	}
}

func TestRejectsUnknownVersion(t *testing.T) {
	if _, err := Parse([]byte("version: 9\n")); err == nil {
		t.Fatal("expected error")
	}
}
