package githubx

import (
	"os"
	"path/filepath"
	"strings"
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

func parseHeredocOutput(t *testing.T, raw, wantKey string) (delim, value string) {
	t.Helper()
	prefix := wantKey + "<<"
	if !strings.HasPrefix(raw, prefix) {
		t.Fatalf("expected heredoc prefix %q, got %q", prefix, raw)
	}
	firstNL := strings.IndexByte(raw, '\n')
	if firstNL < 0 {
		t.Fatalf("missing header newline in %q", raw)
	}
	delim = raw[len(prefix):firstNL]
	if !strings.HasPrefix(delim, "ci_kit_") || len(delim) != len("ci_kit_")+32 {
		t.Fatalf("unexpected delimiter %q", delim)
	}
	suffix := "\n" + delim + "\n"
	if !strings.HasSuffix(raw, suffix) {
		t.Fatalf("expected closing delimiter %q, got %q", suffix, raw)
	}
	value = raw[firstNL+1 : len(raw)-len(suffix)]
	if strings.Contains(value, delim) {
		t.Fatalf("delimiter %q collided with value %q", delim, value)
	}
	return delim, value
}

func TestWriteOutputSingleLine(t *testing.T) {
	out := filepath.Join(t.TempDir(), "output")
	t.Setenv("GITHUB_OUTPUT", out)

	WriteOutput("errors", "1")
	WriteOutput("output-dir", ".visual-diff")

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := "errors=1\noutput-dir=.visual-diff\n"
	if string(raw) != want {
		t.Fatalf("got %q, want %q", string(raw), want)
	}
}

func TestWriteOutputMultilineHeredoc(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		value string
	}{
		{
			name:  "lf_injection",
			key:   "output-dir",
			value: "dir\ninjected=marker",
		},
		{
			name:  "crlf",
			key:   "comment",
			value: "line1\r\ninjected=marker\r\nline3",
		},
		{
			name:  "bare_cr",
			key:   "comment",
			value: "before\rafter",
		},
		{
			name:  "trailing_newline",
			key:   "output-dir",
			value: "line1\nline2\n",
		},
		{
			name:  "fake_eof_delimiter",
			key:   "comment",
			value: "hello\nEOF\ninjected=1\nEOF",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "output")
			t.Setenv("GITHUB_OUTPUT", out)

			WriteOutput(tc.key, tc.value)

			raw, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			delim, got := parseHeredocOutput(t, string(raw), tc.key)
			if got != tc.value {
				t.Fatalf("parsed value = %q, want %q (delim=%q)", got, tc.value, delim)
			}
			if strings.Contains(string(raw), "\ninjected=marker\n") && !strings.Contains(tc.value, "injected=marker") {
				t.Fatalf("multiline output leaked an unframed assignment: %q", raw)
			}
		})
	}
}

func TestWriteOutputInvalidKeysRejected(t *testing.T) {
	invalidKeys := []string{
		"",
		"bad\nkey",
		"bad\rkey",
		"bad=key",
		"bad<<key",
		"bad\x00key",
		"bad\tkey",
	}

	for _, key := range invalidKeys {
		out := filepath.Join(t.TempDir(), "output")
		t.Setenv("GITHUB_OUTPUT", out)

		WriteOutput(key, "value")

		if raw, err := os.ReadFile(out); err == nil {
			t.Fatalf("expected invalid key %q to be rejected, but wrote %q", key, string(raw))
		}
	}
}

func TestTruncateSanitizesNewlines(t *testing.T) {
	got := truncate("HTTP error:\r\n  injected=1\n\tmore details", 300)
	want := "HTTP error: injected=1 more details"
	if got != want {
		t.Fatalf("truncate = %q, want %q", got, want)
	}
	if strings.ContainsAny(got, "\r\n") {
		t.Fatalf("truncate left CR/LF in %q", got)
	}
	if short := truncate("one\ntwo\nthree", 7); short != "one two" {
		t.Fatalf("truncate(7) = %q, want %q", short, "one two")
	}
}
