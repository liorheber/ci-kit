package gitx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveMergeShowAndDiff(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init")
	run(t, dir, "config", "user.email", "dev@example.test")
	run(t, dir, "config", "user.name", "Dev")
	write(t, dir, "a.txt", "one\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-m", "base")
	run(t, dir, "branch", "-M", "main")
	sha, err := ResolveSHA(dir, "HEAD")
	if err != nil || sha == "" {
		t.Fatal(err)
	}
	run(t, dir, "checkout", "-b", "feat")
	write(t, dir, "a.txt", "two\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-m", "change")
	mb, err := MergeBase(dir, "main", "HEAD")
	if err != nil || mb == "" {
		t.Fatal(err)
	}
	text, err := ShowFile(dir, "HEAD", "a.txt")
	if err != nil || text != "two\n" {
		t.Fatalf("show=%q err=%v", text, err)
	}
	diff, err := UnifiedDiff(dir, "main", "HEAD")
	if err != nil || diff == "" {
		t.Fatal(err)
	}
	if CurrentBranch(dir) == "" {
		t.Fatal("branch")
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Fatal(err)
	}
}
