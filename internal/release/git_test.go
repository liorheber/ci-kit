package release

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type history struct {
	t   *testing.T
	cwd string
}

func newHistory(t *testing.T) history {
	t.Helper()
	h := history{t, t.TempDir()}
	h.git("init", "-q", "-b", "main")
	h.git("config", "user.name", "Test")
	h.git("config", "user.email", "test@example.org")
	h.git("config", "commit.gpgsign", "false")
	h.git("config", "core.autocrlf", "false")
	return h
}

func (h history) git(args ...string) string {
	h.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = h.cwd
	b, e := cmd.CombinedOutput()
	if e != nil {
		h.t.Fatalf("git %v: %s (%v)", args, b, e)
	}
	return strings.TrimSpace(string(b))
}

func (h history) commit(title string, files map[string]string) string {
	h.t.Helper()
	for file, body := range files {
		p := filepath.Join(h.cwd, file)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			h.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			h.t.Fatal(err)
		}
	}
	h.git("add", "-A")
	h.git("commit", "-q", "--allow-empty", "-m", title)
	return h.git("rev-parse", "HEAD")
}

func (h history) collect(since string) (Scope, []Change) {
	h.t.Helper()
	s, c, err := collect(Options{Cwd: h.cwd, Since: since}, "", "")
	if err != nil {
		h.t.Fatal(err)
	}
	return s, c
}

func TestReleaseFirstParentAndAnchors(t *testing.T) {
	h := newHistory(t)
	root := h.commit("initial", map[string]string{"session.go": "const SESSION_DAYS = 30\n"})
	scope, changes := h.collect("")
	if scope.Since != "initial" || scope.Base != "" || len(changes) != 1 || len(changes[0].Evidence) != 1 {
		t.Fatalf("initial: %+v %+v", scope, changes)
	}
	h.git("tag", "v1.0.0", "-m", "baseline")
	h.git("checkout", "-qb", "feature")
	side := h.commit("adjust session", map[string]string{"session.go": "const SESSION_DAYS = 7\n"})
	h.git("tag", "v2.0.0")
	h.git("checkout", "-q", "main")
	h.commit("docs: FAQ", map[string]string{"docs/read me.md": "Help\n"})
	h.git("tag", "v2-preview")
	h.git("merge", "--no-ff", "-m", "Merge pull request #19 from example/feature\n\nrefactor: session storage", side)
	sha := h.git("rev-parse", "HEAD")
	scope, changes = h.collect("")
	if scope.Since != "v1.0.0" || scope.Base != root || scope.Head != sha || len(changes) != 2 || changes[1].Kind != "docs" || !changes[1].Documented {
		t.Fatalf("%+v %+v", scope, changes)
	}
	first := changes[0]
	if first.Kind != "change" || !first.Breaking || first.PR != 19 || first.Title != "session storage" || len(first.Evidence) != 1 || first.Evidence[0] != (Evidence{"session.go", 1, sha, "SESSION_DAYS changed from 30 to 7"}) {
		t.Fatalf("merge %+v", first)
	}
	if _, _, err := collect(Options{Cwd: h.cwd, Since: side}, "", ""); err == nil {
		t.Fatal("accepted second-parent-only base")
	}
	if _, _, err := collect(Options{Cwd: h.cwd, Head: "--help"}, "", ""); err == nil {
		t.Fatal("accepted option")
	}
	h.git("tag", "v3.0.0")
	if _, got := h.collect(""); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestReleasePRScope(t *testing.T) {
	h := newHistory(t)
	before := h.commit("base", map[string]string{"flags.go": `fs.Bool("legacy", false, "help")` + "\n"})
	h.git("checkout", "-qb", "topic")
	h.commit("feat: add trial", map[string]string{"trial.ts": "if (isFeatureEnabled('trial')) {}\n", "flags.go": ""})
	head := h.commit("docs", map[string]string{"README.md": "Docs"})
	h.git("checkout", "-q", "main")
	base := h.commit("other", map[string]string{"other": "extra"})
	s, c, err := collect(Options{Cwd: h.cwd, PR: 22, Head: head, Since: base}, "feat(ui): trial (#22)", "Release-Note: Try the new flow.\r\nRelease-Group: Onboarding\r\nMigration: Drop the old option.")
	if err != nil || len(c) != 1 || s.Base != before || s.Head != head {
		t.Fatalf("%+v %+v %v", s, c, err)
	}
	a := c[0]
	if a.SHA != head || a.PR != 22 || a.Title != "trial" || a.Kind != "feature" || a.Flag != "trial" || !a.Breaking || !a.Documented || a.Migration != "Drop the old option." || a.Note != "Try the new flow." || a.Group != "Onboarding" || len(a.Files) != 3 || len(a.Evidence) != 3 || a.Evidence[0] != (Evidence{"flags.go", 1, before, "Removed option --legacy"}) {
		t.Fatalf("incorrect PR: %+v", a)
	}
}

func TestReleaseVerifiedReverts(t *testing.T) {
	h := newHistory(t)
	h.commit("base", map[string]string{"main.go": "original\n"})
	h.git("tag", "v0.1.0")
	a := h.commit("feat: change (#42)", map[string]string{"main.go": "after\n"})
	h.commit("fix: other", map[string]string{"other.go": "change"})
	h.git("revert", "--no-edit", a)
	revert := h.git("rev-parse", "HEAD")
	_, c := h.collect("")
	if c[2].RevertedBy != revert || c[2].PR != 42 || c[0].Excluded != "revert" || c[2].Excluded != "reverted" || c[1].Excluded != "" {
		t.Fatalf("%+v", c)
	}
	h.git("revert", "--no-edit", revert)
	_, c = h.collect("")
	if c[3].Excluded != "" || c[1].Excluded != "reverted" || c[0].Excluded != "revert" {
		t.Fatalf("%+v", c)
	}
	h.commit("bogus\n\nThis reverts commit "+a+".", map[string]string{"main.go": "original\n", "extra.go": "more\n"})
	_, c = h.collect("")
	if c[0].Excluded != "" || c[4].Excluded != "" {
		t.Fatal("excluded a partial inverse with unrelated changes")
	}
}

func TestReleaseEvidenceSafetyAndLimits(t *testing.T) {
	h := newHistory(t)
	start := h.commit("start", nil)
	h.commit("feat: credentials password=unsafe\n\nMigration: sk-abc12345678901", map[string]string{"api.go": "const jwt = \"secret\"\n", "ghp_test_name": "avoid", "vendor/foo.ts": "isFeatureEnabled('trial')\n"})
	_, c := h.collect(start)
	raw, _ := json.Marshal(c)
	if !c[0].Truncated || c[0].Flag != "" || strings.Contains(string(raw), "unsafe") || strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "sk-") {
		t.Fatal(string(raw))
	}
	head := h.commit("large", map[string]string{"big.txt": strings.Repeat("x", 5<<20)})
	_, c = h.collect(start)
	if c[0].SHA != head || !c[0].Truncated || len(c[0].Files) != 1 {
		t.Fatalf("%+v", c[0])
	}
}

func TestNewReleaseActionEvidence(t *testing.T) {
	h := newHistory(t)
	a := h.commit("base", map[string]string{"actions/existing/action.yml": "name: Existing"})
	sha := h.commit("chore: update workflows", map[string]string{
		".ci-kit.yml":                    "version: 1",
		"actions/existing/action.yml":    "name: Renamed",
		"actions/visual-diff/action.yml": "name: Visual diff\n",
		"actions/bad slug/action.yml":    "name: Bad",
		"README.md":                      "Start here",
	})
	_, changes := h.collect(a)
	c := changes[0]
	if c.Kind != "feature" || len(c.Evidence) != 2 || c.Evidence[0] != (Evidence{"actions/visual-diff/action.yml", 1, sha, "New GitHub Action: visual-diff"}) || !c.Documented {
		t.Fatalf("%+v", c)
	}
}
