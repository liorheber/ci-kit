package githubx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArtifactCommentFallback(t *testing.T) {
	const ok = `{"number":8,"commit_oid":"head"}`
	const event = `{"pull_request":{"number":4,"user":{"login":"dev"},"head":{"sha":"head","repo":{"full_name":"org/project"}}}}`
	path := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(path, []byte(event), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_REPOSITORY", "org/project")
	t.Setenv("GITHUB_EVENT_PATH", path)
	t.Setenv("GITHUB_EVENT_NAME", "pull_request")
	t.Setenv("GITHUB_ACTOR", "dev")
	t.Setenv("CI_KIT_PR_ARTIFACTS", "auto")
	for _, tc := range []struct {
		name     string
		status   int
		response string
		link     bool
	}{
		{"created", 201, ok, true}, {"updated", 200, ok, true},
		{"forbidden", 403, "", false}, {"missing", 404, "", false},
		{"conflict", 409, "", false}, {"invalid", 422, "", false}, {"unavailable", 503, "", false},
		{"connection lost", -1, "", false}, {"invalid response", 200, "bad json", false},
		{"wrong commit", 201, `{"number":8,"commit_oid":"old"}`, false},
		{"missing number", 200, `{"commit_oid":"head"}`, false},
		{"disabled", 0, "", false}, {"stale", 0, "", false}, {"dependabot", 0, "", false},
		{"fork", 0, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := ReportArtifact{Head: "head", Name: "ci-kit-lint", Label: "Coverage", Render: func() string { return "Report" }}
			switch tc.name {
			case "disabled":
				t.Setenv("CI_KIT_PR_ARTIFACTS", "off")
			case "stale":
				report.Head = "other"
			case "dependabot":
				t.Setenv("GITHUB_ACTOR", "dependabot[bot]")
			case "fork":
				t.Setenv("GITHUB_REPOSITORY", "fork/project")
			}
			want := "Summary"
			if tc.link {
				want += "\n\n[Coverage](https://github.com/org/project/pull/4/artifacts/8)"
			}
			puts, posts := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPut:
					puts++
					var payload map[string]string
					if r.URL.Path != "/repos/org/project/pulls/4/artifacts/ci-kit-lint" ||
						r.Header.Get("X-GitHub-Api-Version") != "2026-03-10" ||
						r.Header.Get("Authorization") != "Bearer token" ||
						json.NewDecoder(r.Body).Decode(&payload) != nil ||
						payload["body"] != "Report" || payload["commit_oid"] != "head" || payload["type"] != "generic" {
						t.Error("unexpected artifact request")
					}
					if tc.status <= 0 {
						panic(http.ErrAbortHandler)
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.response)
				case http.MethodGet:
					if !strings.HasSuffix(r.URL.Path, "/comments") {
						fmt.Fprint(w, `{"state":"open","head":{"sha":"head"}}`)
						return
					}
					fmt.Fprint(w, "[]")
				case http.MethodPost:
					posts++
					var c comment
					if json.NewDecoder(r.Body).Decode(&c) != nil || c.Body != WrapSticky("jev-lint", want) {
						t.Errorf("bad fallback %q", c.Body)
					}
				default:
					t.Error(r.Method)
				}
			}))
			got := commentWithReport(server.Client(), server.URL, "jev-lint", "Summary", "token", report)
			server.Close()
			wantPuts := 1
			if tc.status == 0 {
				wantPuts = 0
			}
			if got != "posted" || posts != 1 || puts != wantPuts {
				t.Fatalf("result=%s posts=%d puts=%d", got, posts, puts)
			}
		})
	}
}

func TestReviewEvalNewerPushDuringUpload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(path, []byte(`{"pull_request":{"number":4,"head":{"sha":"first","repo":{"full_name":"org/project"}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_REPOSITORY", "org/project")
	t.Setenv("GITHUB_EVENT_PATH", path)
	t.Setenv("GITHUB_EVENT_NAME", "pull_request")
	t.Setenv("CI_KIT_PR_ARTIFACTS", "auto")
	t.Setenv("GITHUB_ACTOR", "dev")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "PUT /repos/org/project/pulls/4/artifacts/report":
			fmt.Fprint(w, `{"number":8,"commit_oid":"first"}`)
		case "GET /repos/org/project/pulls/4":
			fmt.Fprint(w, `{"state":"open","head":{"sha":"next"}}`)
		default:
			t.Errorf("stale comment request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	result := commentWithReport(server.Client(), server.URL, "release", "old", "token", ReportArtifact{Head: "first", Name: "report", Render: func() string { return "first" }})
	if result != "skipped (stale head)" {
		t.Fatal(result)
	}
}

func TestCommentWithReportSkipReasons(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("INPUT_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_REPOSITORY", "")
	t.Setenv("GITHUB_EVENT_PATH", "")
	t.Setenv("GITHUB_EVENT_NAME", "")

	if got := commentWithReport(http.DefaultClient, "http://127.0.0.1:0", "jev-lint", "body", "", ReportArtifact{}); got != "skipped (missing token)" {
		t.Fatalf("missing token got %q", got)
	}
	if got := commentWithReport(http.DefaultClient, "http://127.0.0.1:0", "jev-lint", "body", "tok", ReportArtifact{}); got != "skipped (no pull request context)" {
		t.Fatalf("missing PR context got %q", got)
	}

	path := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(path, []byte(`{"pull_request":{"number":4,"head":{"sha":"first","repo":{"full_name":"org/project"}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_REPOSITORY", "org/project")
	t.Setenv("GITHUB_EVENT_PATH", path)
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, `{"message":"denied"}`)
		}))
		got := commentWithReport(srv.Client(), srv.URL, "jev-lint", "body", "tok", ReportArtifact{})
		srv.Close()
		want := fmt.Sprintf("skipped (HTTP %d)", status)
		if got != want {
			t.Fatalf("status %d got %q, want %q", status, got, want)
		}
	}
}
