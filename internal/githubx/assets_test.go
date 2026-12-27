package githubx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublishReport(t *testing.T) {
	head, parent, prev, tree, commit := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40), strings.Repeat("d", 40), strings.Repeat("e", 40)
	pr := PullRequest{Owner: "org", Repo: "repo", HeadRepo: "org/repo", Number: 5, Author: "dev", HeadSHA: head}
	t.Setenv("GITHUB_SERVER_URL", "https://github.com")
	t.Setenv("GITHUB_EVENT_NAME", "pull_request")
	t.Setenv("GITHUB_ACTOR", "dev")
	for _, mode := range []string{"create", "existing", "race", "repeat", "stale", "denied", "malformed", "redirect", "fork", "dependabot", "wrong head", "missing token", "wrong event"} {
		t.Run(mode, func(t *testing.T) {
			token, revision := "private-token", head
			event := pr
			switch mode {
			case "fork":
				event.HeadRepo = "other/repo"
			case "dependabot":
				event.Author = "dependabot[bot]"
			case "wrong head":
				revision = parent
			case "missing token":
				token = ""
			case "wrong event":
				t.Setenv("GITHUB_EVENT_NAME", "push")
			}
			attempt := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer private-token" {
					t.Error("missing authorization")
				}
				create := mode == "create" || mode == "race" && attempt == 0
				switch r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/org/repo/") {
				case "GET pulls/5":
					switch mode {
					case "fork", "dependabot", "wrong head", "missing token", "wrong event":
						t.Error("unexpected request")
					case "stale":
						fmt.Fprint(w, `{"state":"open","head":{"sha":"old"}}`)
						return
					}
					fmt.Fprintf(w, `{"state":"open","head":{"sha":%q}}`, head)
				case "GET git/ref/heads/ci-kit-reports":
					if create {
						w.WriteHeader(404)
						return
					}
					if mode == "denied" {
						w.WriteHeader(403)
						return
					}
					if mode == "malformed" {
						fmt.Fprint(w, `{"object":{"sha":"../../invalid"}}`)
						return
					}
					if mode == "redirect" {
						http.Redirect(w, r, "/bad", 307)
						return
					}
					fmt.Fprintf(w, `{"object":{"sha":%q}}`, parent)
				case "GET git/commits/" + parent:
					fmt.Fprintf(w, `{"tree":{"sha":%q}}`, prev)
				case "POST git/trees":
					var payload struct {
						Base string `json:"base_tree"`
						Tree []struct{ Path, Content string }
					}
					if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload.Tree) != 2 || payload.Tree[0].Path != "pr/5/lint.light.svg" || payload.Tree[0].Content != "light" || payload.Tree[1].Path != "pr/5/lint.dark.svg" || payload.Tree[1].Content != "dark" || !create && payload.Base != prev || create && payload.Base != "" {
						t.Error("bad tree")
					}
					w.WriteHeader(201)
					if mode == "repeat" {
						fmt.Fprintf(w, `{"sha":%q,"tree":[{"path":"pr","type":"tree"}]}`, prev)
						return
					}
					fmt.Fprintf(w, `{"sha":%q,"tree":[{"path":"pr","type":"tree"}]}`, tree)
				case "POST git/commits":
					var payload struct {
						Tree    string
						Parents []string
					}
					if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Tree != tree || create && len(payload.Parents) != 0 || !create && strings.Join(payload.Parents, "") != parent {
						t.Error("bad parents")
					}
					w.WriteHeader(201)
					fmt.Fprintf(w, `{"sha":%q,"tree":{"sha":%q}}`, commit, tree)
				case "POST git/refs":
					var payload struct{ Ref, SHA string }
					if !create || json.NewDecoder(r.Body).Decode(&payload) != nil || payload.SHA != commit || payload.Ref != "refs/heads/ci-kit-reports" {
						t.Error("bad ref")
					}
					attempt++
					if mode == "race" {
						w.WriteHeader(422)
						return
					}
					w.WriteHeader(201)
				case "PATCH git/refs/heads/ci-kit-reports":
					var payload struct {
						Force *bool
						SHA   string
					}
					if create || json.NewDecoder(r.Body).Decode(&payload) != nil || payload.SHA != commit || payload.Force == nil || *payload.Force {
						t.Error("unsafe update")
					}
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
			}))
			defer server.Close()
			client := server.Client()
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			got := publishReport(client, server.URL, token, &event, revision, "lint", "light", "dark")
			want := ""
			switch mode {
			case "create", "existing", "race":
				want = "https://github.com/org/repo/raw/" + commit + "/pr/5/"
			case "repeat":
				want = "https://github.com/org/repo/raw/" + parent + "/pr/5/"
			}
			if got != want {
				t.Fatalf("got %q want %q", got, want)
			}
		})
	}
}
