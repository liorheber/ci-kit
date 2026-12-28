package githubx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

	type reqRecord struct {
		method      string
		path        string
		rawQuery    string
		auth        string
		accept      string
		apiVersion  string
		userAgent   string
		contentType string
		body        string
	}
	var (
		mu       sync.Mutex
		mode     = "post"
		requests []reqRecord
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		curMode := mode
		rec := reqRecord{
			method:      r.Method,
			path:        r.URL.Path,
			rawQuery:    r.URL.RawQuery,
			auth:        r.Header.Get("Authorization"),
			accept:      r.Header.Get("Accept"),
			apiVersion:  r.Header.Get("X-GitHub-Api-Version"),
			userAgent:   r.Header.Get("User-Agent"),
			contentType: r.Header.Get("Content-Type"),
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			var payload struct {
				Body string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			rec.body = payload.Body
		}
		requests = append(requests, rec)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/liorheber/ci-kit/issues/12/comments":
			switch curMode {
			case "post":
				_, _ = w.Write([]byte(`[]`))
			case "update":
				_, _ = w.Write([]byte(`[{"id": 55, "user": {"login": "github-actions[bot]", "type": "Bot"}, "body": "<!-- ci-kit:jev-lint -->\nold"}]`))
			case "forbidden":
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message": "forbidden"}`))
			case "error":
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message": "boom"}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message": "Resource not accessible by integration"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/liorheber/ci-kit/issues/12/comments":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id": 55}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/liorheber/ci-kit/issues/comments/55":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id": 55}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Include a trailing slash to verify GITHUB_API_URL normalization.
	t.Setenv("GITHUB_API_URL", srv.URL+"/")

	stickyBody := WrapSticky("jev-lint", "body")

	// 1. Posted (no existing sticky comment)
	if got := MaybeComment("jev-lint", stickyBody, ""); got != "posted" {
		t.Fatalf("MaybeComment(post) = %q, want %q", got, "posted")
	}
	mu.Lock()
	if len(requests) != 2 {
		t.Fatalf("post requests = %d, want 2", len(requests))
	}
	if requests[0].method != http.MethodGet || requests[0].path != "/repos/liorheber/ci-kit/issues/12/comments" || requests[0].rawQuery != "per_page=100" {
		t.Fatalf("unexpected list request: %+v", requests[0])
	}
	if requests[1].method != http.MethodPost || requests[1].path != "/repos/liorheber/ci-kit/issues/12/comments" || requests[1].body != stickyBody {
		t.Fatalf("unexpected post request: %+v", requests[1])
	}
	for i, req := range requests {
		if req.auth != "Bearer tok" || req.accept != "application/vnd.github+json" || req.apiVersion != "2022-11-28" || req.userAgent != "ci-kit" {
			t.Fatalf("request %d missing expected headers: %+v", i, req)
		}
	}
	if requests[1].contentType != "application/json" {
		t.Fatalf("post content-type = %q, want application/json", requests[1].contentType)
	}

	// 2. Updated (existing bot sticky comment)
	requests = nil
	mode = "update"
	mu.Unlock()

	if got := MaybeComment("jev-lint", stickyBody, ""); got != "updated" {
		t.Fatalf("MaybeComment(update) = %q, want %q", got, "updated")
	}
	mu.Lock()
	if len(requests) != 3 {
		t.Fatalf("update requests = %d, want 3", len(requests))
	}
	if requests[1].method != http.MethodGet || requests[1].path != "/user" {
		t.Fatalf("expected GET /user, got %+v", requests[1])
	}
	if requests[2].method != http.MethodPatch || requests[2].path != "/repos/liorheber/ci-kit/issues/comments/55" || requests[2].contentType != "application/json" || requests[2].body != stickyBody {
		t.Fatalf("unexpected patch request: %+v", requests[2])
	}

	// 3. Skipped on 403
	requests = nil
	mode = "forbidden"
	mu.Unlock()

	if got := MaybeComment("jev-lint", stickyBody, ""); got != "skipped (HTTP 403)" {
		t.Fatalf("MaybeComment(forbidden) = %q, want %q", got, "skipped (HTTP 403)")
	}

	// 4. Error on 500
	mu.Lock()
	requests = nil
	mode = "error"
	mu.Unlock()

	if got := MaybeComment("jev-lint", stickyBody, ""); !strings.HasPrefix(got, "error: list comments: HTTP 500:") {
		t.Fatalf("MaybeComment(error) = %q, want HTTP 500 error prefix", got)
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
