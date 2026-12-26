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

func TestValidateRef(t *testing.T) {
	valid := []string{
		"HEAD",
		"HEAD~1",
		"main",
		"origin/main",
		"v1.2.3",
		"0123456789abcdef0123456789abcdef01234567",
	}
	for _, ref := range valid {
		if err := validateRef(ref); err != nil {
			t.Errorf("validateRef(%q) unexpected error: %v", ref, err)
		}
	}

	invalid := []string{
		"",
		"-",
		"-n",
		"--output=/tmp/evil",
		"--ext-diff",
		"HEAD main",
		"HEAD\tmain",
		"HEAD\n",
		"HEAD\x00",
		"main\x00extra",
	}
	for _, ref := range invalid {
		if err := validateRef(ref); err == nil {
			t.Errorf("validateRef(%q) expected error, got nil", ref)
		}
	}
}

func TestRejectsOptionLikeRefsAndDoesNotWriteFiles(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init")
	run(t, dir, "config", "user.email", "dev@example.test")
	run(t, dir, "config", "user.name", "Dev")
	write(t, dir, "a.txt", "one\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-m", "base")
	// Leave a dirty working tree change so `git diff HEAD --output=<canary>` would write output if not blocked.
	write(t, dir, "a.txt", "two\n")

	canaryDir := t.TempDir()
	canary := filepath.Join(canaryDir, "canary.txt")
	badRefs := []string{
		"--output=" + canary,
		"-p",
		"--no-index",
		"--",
		"",
		"HEAD\x00",
		"HEAD main",
	}

	assertNoCanary := func(t *testing.T, op, ref string) {
		t.Helper()
		if _, err := os.Stat(canary); !os.IsNotExist(err) {
			t.Fatalf("%s(%q) created canary file %s", op, ref, canary)
		}
	}

	for _, bad := range badRefs {
		if _, err := ResolveSHA(dir, bad); err == nil {
			t.Errorf("ResolveSHA(%q) expected error, got nil", bad)
		}
		assertNoCanary(t, "ResolveSHA", bad)

		if _, err := MergeBase(dir, "HEAD", bad); err == nil {
			t.Errorf("MergeBase(HEAD, %q) expected error, got nil", bad)
		}
		if _, err := MergeBase(dir, bad, "HEAD"); err == nil {
			t.Errorf("MergeBase(%q, HEAD) expected error, got nil", bad)
		}
		assertNoCanary(t, "MergeBase", bad)

		if _, err := ListChangedFiles(dir, "HEAD", bad); err == nil {
			t.Errorf("ListChangedFiles(HEAD, %q) expected error, got nil", bad)
		}
		if _, err := ListChangedFiles(dir, bad, "HEAD"); err == nil {
			t.Errorf("ListChangedFiles(%q, HEAD) expected error, got nil", bad)
		}
		assertNoCanary(t, "ListChangedFiles", bad)

		if _, err := UnifiedDiff(dir, "HEAD", bad); err == nil {
			t.Errorf("UnifiedDiff(HEAD, %q) expected error, got nil", bad)
		}
		if _, err := UnifiedDiff(dir, bad, "HEAD"); err == nil {
			t.Errorf("UnifiedDiff(%q, HEAD) expected error, got nil", bad)
		}
		assertNoCanary(t, "UnifiedDiff", bad)

		if _, err := ShowFile(dir, bad, "a.txt"); err == nil {
			t.Errorf("ShowFile(%q, a.txt) expected error, got nil", bad)
		}
		assertNoCanary(t, "ShowFile", bad)

		if _, err := ListCommits(dir, "HEAD", bad); err == nil {
			t.Errorf("ListCommits(HEAD, %q) expected error, got nil", bad)
		}
		if _, err := ListCommits(dir, bad, "HEAD"); err == nil {
			t.Errorf("ListCommits(%q, HEAD) expected error, got nil", bad)
		}
		assertNoCanary(t, "ListCommits", bad)
	}
}

func TestValidRefsStillResolve(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init")
	run(t, dir, "config", "user.email", "dev@example.test")
	run(t, dir, "config", "user.name", "Dev")
	write(t, dir, "a.txt", "one\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-m", "first")
	run(t, dir, "branch", "-M", "main")
	run(t, dir, "tag", "-a", "v1.0.0", "-m", "release v1.0.0")
	write(t, dir, "a.txt", "two\n")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-m", "second")

	for _, ref := range []string{"HEAD", "HEAD~1", "main", "v1.0.0"} {
		sha, err := ResolveSHA(dir, ref)
		if err != nil {
			t.Fatalf("ResolveSHA(%q) error: %v", ref, err)
		}
		if !isHexSHA(sha) {
			t.Fatalf("ResolveSHA(%q) returned non-hex SHA: %q", ref, sha)
		}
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
