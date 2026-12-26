package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestListChangedFilesAndCommits(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init")
	run(t, dir, "config", "user.email", "dev@example.test")
	run(t, dir, "config", "user.name", "Dev")
	write(t, dir, "a.txt", "one\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-m", "base")
	run(t, dir, "branch", "-M", "main")
	run(t, dir, "checkout", "-b", "feat")
	write(t, dir, "a.txt", "two\n")
	write(t, dir, "b.txt", "new\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-m", "feat: change a")

	files, err := ListChangedFiles(dir, "main", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("files=%#v", files)
	}
	commits, err := ListCommits(dir, "main", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 1 || commits[0].Subject != "feat: change a" {
		t.Fatalf("commits=%#v", commits)
	}
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
