package githubx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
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

func TestUpsertStickyCommentPaginationAndAPIBaseURL(t *testing.T) {
	var (
		mu        sync.Mutex
		pagesSeen []string
		patchPath string
		patchBody string
	)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/repos/acme/demo/issues/7/comments":
			page := r.URL.Query().Get("page")
			if page == "" {
				page = "1"
			}
			pagesSeen = append(pagesSeen, page)
			w.Header().Set("Content-Type", "application/json")
			if page == "1" {
				w.Header().Set("Link", fmt.Sprintf(`<%s/api/v3/repos/acme/demo/issues/7/comments?per_page=100&page=2>; rel="next", <%s/api/v3/repos/acme/demo/issues/7/comments?per_page=100&page=2>; rel="last"`, srv.URL, srv.URL))
				_, _ = w.Write([]byte(`[{"id": 101, "user": {"login": "external", "type": "User"}, "body": "<!-- ci-kit:pr-brief -->\nSpoofed on page 1"}]`))
				return
			}
			_, _ = w.Write([]byte(`[{"id": 202, "user": {"login": "github-actions[bot]", "type": "Bot"}, "body": "<!-- ci-kit:pr-brief -->\nOld bot comment on page 2"}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/user":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"Resource not accessible by integration"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v3/repos/acme/demo/issues/comments/202":
			patchPath = r.URL.Path
			var payload struct {
				Body string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			patchBody = payload.Body
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id": 202}`))
		default:
			t.Errorf("unexpected request: %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	t.Setenv("GITHUB_API_URL", srv.URL+"/api/v3/")
	wantBody := WrapSticky("pr-brief", "new brief")
	status, err := UpsertStickyComment("dummy-token", "acme", "demo", 7, "pr-brief", wantBody)
	if err != nil {
		t.Fatalf("UpsertStickyComment error: %v", err)
	}
	if status != "updated" {
		t.Fatalf("status=%q, want updated", status)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(pagesSeen) != 2 || pagesSeen[0] != "1" || pagesSeen[1] != "2" {
		t.Fatalf("pagesSeen=%v, want [1 2]", pagesSeen)
	}
	if patchPath != "/api/v3/repos/acme/demo/issues/comments/202" {
		t.Fatalf("patchPath=%q", patchPath)
	}
	if patchBody != wantBody {
		t.Fatalf("patchBody=%q, want %q", patchBody, wantBody)
	}
}

func TestUpsertStickyCommentTruncatesLargeBody(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost:
			var payload struct {
				Body string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			gotBody = payload.Body
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id": 1}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Include multibyte runes to verify UTF-8 boundary safety.
	huge := WrapSticky("pr-brief", strings.Repeat("aé", 40000))
	status, err := upsertStickyCommentWithRetry(srv.Client(), retryConfig{maxAttempts: 1}, srv.URL, "tok", "acme", "demo", 9, "pr-brief", huge)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if status != "posted" {
		t.Fatalf("status=%q", status)
	}
	if len(gotBody) > maxCommentBodyChars {
		t.Fatalf("body length=%d exceeds %d", len(gotBody), maxCommentBodyChars)
	}
	if !utf8.ValidString(gotBody) {
		t.Fatal("truncated body is not valid UTF-8")
	}
	if !strings.HasPrefix(gotBody, Marker("pr-brief")+"\n") {
		t.Fatalf("truncated body lost sticky marker prefix")
	}
	if !strings.HasSuffix(gotBody, commentTruncatedFooter) {
		t.Fatalf("truncated body missing truncation footer")
	}
}

func TestUpsertStickyCommentRetries429And503(t *testing.T) {
	var (
		listHits atomic.Int32
		postHits atomic.Int32
		mu       sync.Mutex
		sleeps   []time.Duration
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			n := listHits.Add(1)
			if n == 1 {
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"message":"rate limit"}`))
				return
			}
			if n == 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"message":"unavailable"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		case http.MethodPost:
			n := postHits.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`bad gateway`))
				return
			}
			var payload struct {
				Body string `json:"body"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || !strings.Contains(payload.Body, "hello") {
				t.Errorf("retry POST lost body: err=%v body=%q", err, payload.Body)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id": 55}`))
		}
	}))
	defer srv.Close()

	cfg := retryConfig{
		maxAttempts: 3,
		baseDelay:   100 * time.Millisecond,
		maxDelay:    5 * time.Second,
		sleep: func(d time.Duration) {
			mu.Lock()
			sleeps = append(sleeps, d)
			mu.Unlock()
		},
	}
	status, err := upsertStickyCommentWithRetry(srv.Client(), cfg, srv.URL, "secret-gh-token", "acme", "demo", 11, "pr-brief", WrapSticky("pr-brief", "hello"))
	if err != nil {
		t.Fatalf("unexpected error after retries: %v", err)
	}
	if status != "posted" {
		t.Fatalf("status=%q, want posted", status)
	}
	if listHits.Load() != 3 {
		t.Fatalf("listHits=%d, want 3", listHits.Load())
	}
	if postHits.Load() != 2 {
		t.Fatalf("postHits=%d, want 2", postHits.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sleeps) != 3 {
		t.Fatalf("sleeps=%v, want 3 sleep calls", sleeps)
	}
	if sleeps[0] != 2*time.Second {
		t.Fatalf("first sleep=%v, want 2s from Retry-After", sleeps[0])
	}
	if sleeps[1] != 200*time.Millisecond {
		t.Fatalf("second sleep=%v, want 200ms exponential backoff", sleeps[1])
	}
	if sleeps[2] != 100*time.Millisecond {
		t.Fatalf("third sleep=%v, want 100ms base backoff", sleeps[2])
	}
}

type failingBodyTransport struct {
	err error
}

func (f failingBodyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(errReader{err: f.err}),
	}, nil
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestUpsertStickyCommentChecksReadAllErrorAndRedactsToken(t *testing.T) {
	client := &http.Client{Transport: failingBodyTransport{err: errors.New("broken stream with tok-12345")}}
	_, err := upsertStickyCommentWithRetry(client, retryConfig{maxAttempts: 1}, "https://api.github.com", "tok-12345", "acme", "demo", 1, "pr-brief", "hi")
	if err == nil {
		t.Fatal("expected read error")
	}
	if !strings.Contains(err.Error(), "read GitHub response") {
		t.Fatalf("expected read error, got: %v", err)
	}
	if strings.Contains(err.Error(), "tok-12345") {
		t.Fatalf("error leaked bearer token: %v", err)
	}
}

func TestNextPageURLRejectsHostMismatch(t *testing.T) {
	_, err := nextPageURL(`<https://evil.example/comments?page=2>; rel="next"`, "https://api.github.com/repos/a/b/issues/1/comments", "https://api.github.com")
	if err == nil {
		t.Fatal("expected host mismatch error")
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
