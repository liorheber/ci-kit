package gitx

import "testing"

func TestGitError(t *testing.T) {
	_, err := Run(t.TempDir(), "rev-parse", "HEAD")
	if err == nil {
		t.Fatal("expected error outside a git repo")
	}
	if err.Error() == "" {
		t.Fatal("empty error")
	}
}
