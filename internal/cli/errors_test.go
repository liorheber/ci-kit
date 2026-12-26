package cli

import (
	"bytes"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestInvalidBaseExits2(t *testing.T) {
	dir := t.TempDir()
	initGitRepo(t, dir)
	write(t, dir, "a.txt", "a\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "base")
	var stdout, stderr bytes.Buffer
	code := Run([]string{"pr-brief", "--cwd", dir, "--base", "does-not-exist", "--json"}, &stdout, &stderr)
	if code != exitcode.Error {
		t.Fatalf("code=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}
}

func TestHelpExits0(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"help"}, &stdout, &stderr); code != exitcode.OK {
		t.Fatalf("code=%d", code)
	}
}
