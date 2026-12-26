package cidoctor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fixFixture() Report {
	return Report{Repo: "org/repo", Branch: "topic/test", SHA: "failed", RunID: 42, URL: "https://github.com/org/repo/actions/runs/42",
		Findings: []Finding{{Category: "gofmt", Files: []string{"pkg/a.go", "pkg/a.go"}, Evidence: "private log"}}}
}

func TestOpenFix(t *testing.T) {
	for _, tc := range []struct {
		name, branch, status string
		existing             bool
	}{
		{"generated", "", "", false},
		{"prepared", "fix/issue", "ahead", false},
		{"existing", "", "", true},
		{"diverged", "fix/issue", "diverged", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := fixFixture()
			branch := tc.branch
			if branch == "" {
				branch = "ci-kit/gofmt-42"
			}
			const pr = "https://github.com/org/repo/pull/21"
			var writes []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != "GET" {
					writes = append(writes, req.URL.Path)
					if tc.existing || tc.status == "diverged" {
						t.Errorf("unexpected write %s", req.URL)
					}
				}
				decode := func(v any) {
					if err := json.NewDecoder(req.Body).Decode(v); err != nil {
						t.Error(err)
					}
				}
				switch req.Method + " " + req.URL.Path {
				case "GET /git/ref/heads/fix/issue":
					fmt.Fprint(w, `{"object":{"sha":"next"}}`)
				case "GET /compare/failed...next":
					fmt.Fprintf(w, `{"status":%q}`, tc.status)
				case "GET /pulls":
					q := req.URL.Query()
					if q.Get("head") != "org:"+branch || q.Get("base") != r.Branch || q.Get("state") != "open" {
						t.Errorf("wrong PR query %s", req.URL)
					}
					if tc.existing {
						fmt.Fprintf(w, `[{"html_url":%q}]`, pr)
					} else {
						fmt.Fprint(w, "[]")
					}
				case "GET /git/commits/failed":
					fmt.Fprint(w, `{"tree":{"sha":"base"}}`)
				case "GET /git/trees/base":
					if req.URL.Query().Get("recursive") != "1" {
						t.Error("missing recursive tree")
					}
					fmt.Fprint(w, `{"tree":[{"path":"pkg/a.go","type":"blob","mode":"100644","sha":"blob","size":25}]}`)
				case "GET /git/blobs/blob":
					json.NewEncoder(w).Encode(map[string][]byte{"content": []byte("package a\nfunc test( ) {}")})
				case "POST /git/trees":
					var body struct {
						Base string `json:"base_tree"`
						Tree []map[string]string
					}
					decode(&body)
					if body.Base != "base" || len(body.Tree) != 1 || body.Tree[0]["path"] != "pkg/a.go" || body.Tree[0]["content"] != "package a\n\nfunc test() {}\n" {
						t.Errorf("wrong patch %+v", body)
					}
					fmt.Fprint(w, `{"sha":"formatted"}`)
				case "POST /git/commits":
					var body struct {
						Tree    string
						Parents []string
					}
					decode(&body)
					if body.Tree != "formatted" || len(body.Parents) != 1 || body.Parents[0] != r.SHA {
						t.Errorf("wrong commit %+v", body)
					}
					fmt.Fprint(w, `{"sha":"commit"}`)
				case "POST /git/refs":
					var body struct{ Ref, SHA string }
					decode(&body)
					if body.Ref != "refs/heads/"+branch || body.SHA != "commit" {
						t.Errorf("wrong ref %+v", body)
					}
					fmt.Fprint(w, "{}")
				case "POST /pulls":
					var body struct {
						Base, Head, Body string
						Draft            bool
					}
					decode(&body)
					if !body.Draft || body.Base != r.Branch || body.Head != branch || !strings.Contains(body.Body, r.URL) || strings.Contains(body.Body, "private log") {
						t.Errorf("wrong PR %+v", body)
					}
					fmt.Fprintf(w, `{"html_url":%q}`, pr)
				default:
					t.Errorf("unexpected %s %s", req.Method, req.URL)
					http.NotFound(w, req)
				}
			}))
			c := &client{base: srv.URL, token: "t", http: srv.Client()}
			got, err := c.openFix(r, tc.branch)
			srv.Close()
			if tc.status == "diverged" {
				if err == nil {
					t.Error("expected diverged branch to be refused")
				}
				return
			}
			if err != nil || got != pr {
				t.Fatalf("got %q, %v", got, err)
			}
			want := "/pulls"
			if tc.existing {
				want = ""
			} else if tc.branch == "" {
				want = "/git/trees /git/commits /git/refs /pulls"
			}
			if strings.Join(writes, " ") != want {
				t.Errorf("writes %v, want %s", writes, want)
			}
		})
	}
}

func TestGofmtFilesRefusesUnsafeTargets(t *testing.T) {
	for _, path := range []string{"/a.go", "../a.go", "a/../b.go", "a.go\nfoo.go", "a.go.bak", "vendor/a.go", ".github/workflows/b.go", "a\\b.go"} {
		if _, err := gofmtFiles([]Finding{{Category: "gofmt", Files: []string{path}}}); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
	f := fixFixture().Findings
	if _, err := gofmtFiles(append(f, Finding{Category: "test"})); err == nil {
		t.Error("accepted mixed failures")
	}
	for i := 0; i < 11; i++ {
		f[0].Files = append(f[0].Files, fmt.Sprintf("file%d.go", i))
	}
	if _, err := gofmtFiles(f); err == nil {
		t.Error("accepted too many files")
	}
}

func TestAutomaticFixFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		size       int
		source     string
	}{
		{"symlink", "120000", 10, ""}, {"large", "100644", 256<<10 + 1, ""},
		{"invalid", "100644", 16, "package a\nfunc ("}, {"snippet", "100644", 6, "x := 1"},
		{"clean", "100644", 10, "package a\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch req.Method + " " + req.URL.Path {
				case "GET /pulls":
					fmt.Fprint(w, "[]")
				case "GET /git/commits/failed":
					fmt.Fprint(w, `{"tree":{"sha":"base"}}`)
				case "GET /git/trees/base":
					fmt.Fprintf(w, `{"tree":[{"path":"pkg/a.go","type":"blob","mode":%q,"sha":"blob","size":%d}]}`, tc.mode, tc.size)
				case "GET /git/blobs/blob":
					if tc.source == "" {
						t.Error("unexpected blob read")
					}
					json.NewEncoder(w).Encode(map[string][]byte{"content": []byte(tc.source)})
				default:
					t.Errorf("unexpected %s %s", req.Method, req.URL)
					http.NotFound(w, req)
				}
			}))
			defer srv.Close()
			c := &client{base: srv.URL, token: "t", http: srv.Client()}
			if _, err := c.openFix(fixFixture(), ""); err == nil {
				t.Fatal("unsafe or empty change accepted")
			}
		})
	}
}
