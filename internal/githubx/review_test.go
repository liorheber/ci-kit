package githubx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestPostReviewBatchesAndReusesOnlyOwnedThreads(t *testing.T) {
	pr := &PullRequest{Owner: "team", Repo: "repo", Number: 5, HeadSHA: "current"}
	line := ReviewLine{Path: "a file.go", Line: 4, Side: "RIGHT", Body: Marker("lint-line") + "\n\nCheck this."}
	other := line
	other.Line = 7
	for _, tc := range []struct {
		name, login string
		reply       int
		want        []ReviewLine
	}{
		{"existing bot thread", defaultActionsBotLogin, 0, []ReviewLine{other}},
		{"copied marker", "alice", 0, []ReviewLine{line, other}},
		{"reply", defaultActionsBotLogin, 1, []ReviewLine{line, other}},
		{"already posted", defaultActionsBotLogin, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []ReviewLine
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer token" {
					t.Error("missing token")
				}
				switch r.Method + " " + r.URL.RequestURI() {
				case "GET /repos/team/repo/pulls/5/comments?per_page=100&page=1":
					json.NewEncoder(w).Encode(make([]any, 100))
				case "GET /repos/team/repo/pulls/5/comments?per_page=100&page=2":
					json.NewEncoder(w).Encode([]any{map[string]any{"path": line.Path, "line": line.Line, "side": "RIGHT", "body": line.Body, "user": map[string]string{"login": tc.login, "type": "Bot"}, "in_reply_to_id": tc.reply}})
				case "GET /user":
					w.WriteHeader(http.StatusForbidden)
				case "GET /repos/team/repo/pulls/5":
					fmt.Fprint(w, `{"head":{"sha":"current"}}`)
				case "POST /repos/team/repo/pulls/5/reviews":
					var review struct {
						Event, Body string
						Head        string `json:"commit_id"`
						Comments    []ReviewLine
					}
					if err := json.NewDecoder(r.Body).Decode(&review); err != nil || review.Head != "current" || review.Event != "COMMENT" || review.Body == "" || len(review.Comments) == 0 {
						t.Errorf("invalid review %+v", review)
					}
					sent = append(sent, review.Comments...)
					w.WriteHeader(http.StatusCreated)
				default:
					t.Errorf("unexpected %s", r.URL)
					w.WriteHeader(400)
				}
			}))
			lines := []ReviewLine{line, line}
			if tc.want != nil {
				lines = append(lines, other)
			}
			err := postReview(server.Client(), server.URL, pr, "token", lines)
			server.Close()
			if err != nil || !reflect.DeepEqual(sent, tc.want) {
				t.Fatalf("%v, got %+v", err, sent)
			}
		})
	}
}

func TestPostReviewRejectsStaleHead(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("posted on a stale head")
		}
		if r.URL.Path == "/repos/team/repo/pulls/5/comments" {
			fmt.Fprint(w, "[]")
			return
		}
		fmt.Fprint(w, `{"head":{"sha":"new"}}`)
	}))
	defer s.Close()
	err := postReview(s.Client(), s.URL, &PullRequest{Owner: "team", Repo: "repo", Number: 5, HeadSHA: "old"}, "token", []ReviewLine{{Path: "a", Line: 1, Side: "RIGHT", Body: Marker("lint-line") + "\nHi"}})
	if err != ErrStaleReview {
		t.Fatal(err)
	}
}
