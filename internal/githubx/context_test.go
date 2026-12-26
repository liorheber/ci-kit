package githubx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadPullRequestAndHelpers(t *testing.T) {
	dir := t.TempDir()
	event := filepath.Join(dir, "event.json")
	body := `{
  "pull_request": {
    "number": 12,
    "title": "fix: sessions",
    "body": "Fixes #42",
    "user": {"login": "lior"},
    "base": {"sha": "aaa", "ref": "main"},
    "head": {"sha": "bbb", "ref": "fix"},
    "labels": [{"name": "bug"}]
  }
}`
	if err := os.WriteFile(event, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_REPOSITORY", "liorheber/ci-kit")
	t.Setenv("GITHUB_EVENT_PATH", event)
	t.Setenv("GITHUB_TOKEN", "tok")
	if Token("") != "tok" {
		t.Fatal(Token(""))
	}
	repo := ReadRepo()
	if repo == nil || repo.Owner != "liorheber" || repo.Name != "ci-kit" {
		t.Fatalf("repo=%#v", repo)
	}
	pr := ReadPullRequest()
	if pr == nil || pr.Number != 12 || pr.Title != "fix: sessions" || len(pr.Labels) != 1 {
		t.Fatalf("pr=%#v", pr)
	}
	if Marker("jev-lint") == "" || WrapSticky("jev-lint", "hi") == "" {
		t.Fatal("marker")
	}
	out := filepath.Join(dir, "output")
	t.Setenv("GITHUB_OUTPUT", out)
	WriteOutput("errors", "1")
	raw, err := os.ReadFile(out)
	if err != nil || string(raw) != "errors=1\n" {
		t.Fatalf("output=%q err=%v", raw, err)
	}
	if MaybeComment("jev-lint", "body", "") != "skipped" && ReadPullRequest() == nil {
		t.Fatal("unexpected")
	}
}
