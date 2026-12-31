package githubx

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestFormatAnnotation(t *testing.T) {
	got := FormatAnnotation("error", "src/ui/Button.tsx", 1, "[no-moment] Use a maintained date library")
	want := "::error file=src/ui/Button.tsx,line=1::[no-moment] Use a maintained date library"
	if got != want {
		t.Fatalf("got %q", got)
	}
	warn := FormatAnnotation("warning", "README.md", 0, "docs")
	if warn != "::warning file=README.md::docs" {
		t.Fatalf("warn=%q", warn)
	}
}

func TestUpsertStickyCommentAuthorVerification(t *testing.T) {
	tests := []struct {
		name           string
		commentsJSON   string
		userStatus     int
		userBody       string
		wantStatus     string
		wantMethod     string
		wantPath       string
		wantUserCalled bool
	}{
		{
			name:           "skips external contributor comment on Actions token 403 and posts new comment",
			commentsJSON:   `[{"id": 9901, "user": {"login": "external-contributor", "type": "User"}, "body": "<!-- ci-kit:pr-brief -->\nUntrusted contributor placeholder comment"}]`,
			userStatus:     http.StatusForbidden,
			userBody:       `{"message": "Resource not accessible by integration"}`,
			wantStatus:     "posted",
			wantMethod:     http.MethodPost,
			wantPath:       "/repos/acme/demo/issues/42/comments",
			wantUserCalled: true,
		},
		{
			name:           "patches github-actions[bot] comment on Actions token 403",
			commentsJSON:   `[{"id": 9902, "user": {"login": "github-actions[bot]", "type": "Bot"}, "body": "<!-- ci-kit:pr-brief -->\nOld bot comment"}]`,
			userStatus:     http.StatusForbidden,
			userBody:       `{"message": "Resource not accessible by integration"}`,
			wantStatus:     "updated",
			wantMethod:     http.MethodPatch,
			wantPath:       "/repos/acme/demo/issues/comments/9902",
			wantUserCalled: true,
		},
		{
			name: "skips untrusted comment and patches later github-actions[bot] comment",
			commentsJSON: `[
				{"id": 9901, "user": {"login": "external-contributor", "type": "User"}, "body": "<!-- ci-kit:pr-brief -->\nSpoofed"},
				{"id": 9902, "user": {"login": "github-actions[bot]", "type": "Bot"}, "body": "<!-- ci-kit:pr-brief -->\nLegit"}
			]`,
			userStatus:     http.StatusForbidden,
			userBody:       `{"message": "Resource not accessible by integration"}`,
			wantStatus:     "updated",
			wantMethod:     http.MethodPatch,
			wantPath:       "/repos/acme/demo/issues/comments/9902",
			wantUserCalled: true,
		},
		{
			name:           "skips comment with nil user",
			commentsJSON:   `[{"id": 9903, "user": null, "body": "<!-- ci-kit:pr-brief -->\nGhost user"}]`,
			userStatus:     http.StatusForbidden,
			userBody:       `{"message": "Resource not accessible by integration"}`,
			wantStatus:     "posted",
			wantMethod:     http.MethodPost,
			wantPath:       "/repos/acme/demo/issues/42/comments",
			wantUserCalled: false,
		},
		{
			name:           "rejects github-actions[bot] login if type is not Bot on 403 fallback",
			commentsJSON:   `[{"id": 9904, "user": {"login": "github-actions[bot]", "type": "User"}, "body": "<!-- ci-kit:pr-brief -->\nWrong type"}]`,
			userStatus:     http.StatusForbidden,
			userBody:       `{"message": "Resource not accessible by integration"}`,
			wantStatus:     "posted",
			wantMethod:     http.MethodPost,
			wantPath:       "/repos/acme/demo/issues/42/comments",
			wantUserCalled: true,
		},
		{
			name:           "patches authenticated user comment when GET /user succeeds",
			commentsJSON:   `[{"id": 9905, "user": {"login": "ci-maintainer", "type": "User"}, "body": "<!-- ci-kit:pr-brief -->\nOld PAT comment"}]`,
			userStatus:     http.StatusOK,
			userBody:       `{"login": "ci-maintainer", "type": "User"}`,
			wantStatus:     "updated",
			wantMethod:     http.MethodPatch,
			wantPath:       "/repos/acme/demo/issues/comments/9905",
			wantUserCalled: true,
		},
		{
			name:           "skips other user comment when GET /user succeeds",
			commentsJSON:   `[{"id": 9906, "user": {"login": "external-contributor", "type": "User"}, "body": "<!-- ci-kit:pr-brief -->\nNot mine"}]`,
			userStatus:     http.StatusOK,
			userBody:       `{"login": "ci-maintainer", "type": "User"}`,
			wantStatus:     "posted",
			wantMethod:     http.MethodPost,
			wantPath:       "/repos/acme/demo/issues/42/comments",
			wantUserCalled: true,
		},
		{
			name:           "skips comment that only quotes marker in middle of body",
			commentsJSON:   `[{"id": 9907, "user": {"login": "github-actions[bot]", "type": "Bot"}, "body": "Quoting <!-- ci-kit:pr-brief --> in discussion"}]`,
			userStatus:     http.StatusForbidden,
			userBody:       `{"message": "Resource not accessible by integration"}`,
			wantStatus:     "posted",
			wantMethod:     http.MethodPost,
			wantPath:       "/repos/acme/demo/issues/42/comments",
			wantUserCalled: false,
		},
		{
			name:           "posts directly without calling GET /user when no comments exist",
			commentsJSON:   `[]`,
			userStatus:     http.StatusOK,
			userBody:       `{"login": "ci-maintainer", "type": "User"}`,
			wantStatus:     "posted",
			wantMethod:     http.MethodPost,
			wantPath:       "/repos/acme/demo/issues/42/comments",
			wantUserCalled: false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var (
				mu         sync.Mutex
				userCalled bool
				writeMeth  string
				writePath  string
				writeBody  string
			)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/issues/42/comments":
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.commentsJSON))
				case r.Method == http.MethodGet && r.URL.Path == "/user":
					userCalled = true
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.userStatus)
					_, _ = w.Write([]byte(tc.userBody))
				case r.Method == http.MethodPost || r.Method == http.MethodPatch:
					writeMeth = r.Method
					writePath = r.URL.Path
					var payload struct {
						Body string `json:"body"`
					}
					_ = json.NewDecoder(r.Body).Decode(&payload)
					writeBody = payload.Body
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte(`{"id": 10001}`))
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			body := WrapSticky("pr-brief", "updated brief content")
			got, err := upsertStickyComment(srv.Client(), srv.URL, "dummy-token", "acme", "demo", 42, "pr-brief", body)
			if err != nil {
				t.Fatalf("upsertStickyComment returned error: %v", err)
			}
			if got != tc.wantStatus {
				t.Fatalf("status=%q, want %q", got, tc.wantStatus)
			}
			mu.Lock()
			defer mu.Unlock()
			if userCalled != tc.wantUserCalled {
				t.Fatalf("GET /user called=%v, want %v", userCalled, tc.wantUserCalled)
			}
			if writeMeth != tc.wantMethod || writePath != tc.wantPath {
				t.Fatalf("write=%s %s, want %s %s", writeMeth, writePath, tc.wantMethod, tc.wantPath)
			}
			if writeBody != body {
				t.Fatalf("writeBody=%q, want %q", writeBody, body)
			}
		})
	}
}

func TestAPIBaseURL(t *testing.T) {
	t.Setenv("GITHUB_API_URL", "")
	if got := apiBaseURL(); got != defaultAPIBaseURL {
		t.Fatalf("default apiBaseURL = %q, want %q", got, defaultAPIBaseURL)
	}

	t.Setenv("GITHUB_API_URL", "  https://github.example.com/api/v3///  ")
	if got := apiBaseURL(); got != "https://github.example.com/api/v3" {
		t.Fatalf("trimmed apiBaseURL = %q, want %q", got, "https://github.example.com/api/v3")
	}

	t.Setenv("GITHUB_API_URL", "///")
	if got := apiBaseURL(); got != defaultAPIBaseURL {
		t.Fatalf("slashes-only apiBaseURL = %q, want %q", got, defaultAPIBaseURL)
	}
}

func TestDoJSONErrors(t *testing.T) {
	longBody := strings.Repeat("x", 400)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", r.Header.Get("Content-Type"))
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("Authorization = %q, want Bearer tok", r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte("line1\n" + longBody))
	}))
	defer srv.Close()

	err := doJSON(srv.Client(), http.MethodPost, srv.URL+"/repos/a/b/issues/1/comments", "tok", []byte(`{"body":"hi"}`))
	if err == nil {
		t.Fatal("expected HTTP 422 error from doJSON")
	}
	msg := err.Error()
	if !strings.Contains(msg, "HTTP 422:") {
		t.Fatalf("error missing HTTP 422 status: %q", msg)
	}
	if strings.ContainsAny(msg, "\r\n") {
		t.Fatalf("error should be single-line, got %q", msg)
	}
	// Body should be truncated to 300 chars.
	if len(msg) > 450 {
		t.Fatalf("error body was not truncated (len=%d): %q", len(msg), msg)
	}

	// Invalid URL fails http.NewRequest.
	if err := doJSON(srv.Client(), http.MethodPost, "://bad-url", "tok", nil); err == nil {
		t.Fatal("expected error for invalid URL")
	}

	// Closed server fails client.Do.
	srv.Close()
	if err := doJSON(srv.Client(), http.MethodPost, srv.URL+"/closed", "tok", []byte(`{}`)); err == nil {
		t.Fatal("expected transport error against closed server")
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	defer func() {
		os.Stderr = orig
	}()

	fn()

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	return string(out)
}

func TestAnnotate(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "true")
	got := captureStderr(t, func() {
		Annotate("warning", "src/app.go", 42, "check % and\nnewline")
	})
	want := "::warning file=src/app.go,line=42::check %25 and%0Anewline\n"
	if got != want {
		t.Fatalf("Annotate(true) stderr = %q, want %q", got, want)
	}

	t.Setenv("GITHUB_ACTIONS", "")
	got = captureStderr(t, func() {
		Annotate("error", "src/app.go", 10, "should not print")
	})
	if got != "" {
		t.Fatalf("Annotate(unset) stderr = %q, want empty", got)
	}

	t.Setenv("GITHUB_ACTIONS", "false")
	got = captureStderr(t, func() {
		Annotate("error", "src/app.go", 10, "should not print")
	})
	if got != "" {
		t.Fatalf("Annotate(false) stderr = %q, want empty", got)
	}
}

func TestMaybeCommentAndStatusSkipReasons(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("INPUT_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_REPOSITORY", "")
	t.Setenv("GITHUB_EVENT_PATH", "")

	if got := MaybeComment("jev-lint", "body", ""); got != "skipped (missing token)" {
		t.Fatalf("missing token got %q", got)
	}
	if got := MaybeComment("jev-lint", "body", "tok"); got != "skipped (no pull request context)" {
		t.Fatalf("missing PR context got %q", got)
	}
	if got := commentStatus("", &testErr{"list comments: HTTP 401: bad credentials"}); got != "skipped (HTTP 401)" {
		t.Fatalf("401 got %q", got)
	}
	if got := commentStatus("", &testErr{"POST comments: HTTP 403: forbidden"}); got != "skipped (HTTP 403)" {
		t.Fatalf("403 got %q", got)
	}
	if got := commentStatus("", &testErr{"POST comments: HTTP 500: boom\nline2"}); got != "error: POST comments: HTTP 500: boom line2" {
		t.Fatalf("500 got %q", got)
	}
}

type testErr struct{ msg string }

func (e *testErr) Error() string { return e.msg }
