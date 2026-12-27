package githubx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
)

// GitHub can store the review even when the runner loses the response.
// A retry must discover both existing threads before deciding what to post.
func TestPostReviewRetriesAfterLostResponse(t *testing.T) {
	pr := &PullRequest{Owner: "team", Repo: "repo", Number: 5, HeadSHA: "current"}
	lines := []ReviewLine{
		{Path: "a.go", Line: 7, Side: "RIGHT", Body: Marker("lint-line") + "\nFirst"},
		{Path: "b.go", Line: 9, Side: "RIGHT", Body: Marker("lint-line") + "\nSecond"},
	}
	type thread struct {
		ReviewLine
		User commentUser `json:"user"`
	}
	var mu sync.Mutex
	var stored []thread
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/repos/team/repo/pulls/5/comments":
			json.NewEncoder(w).Encode(stored)
		case "/repos/team/repo/pulls/5":
			fmt.Fprint(w, `{"head":{"sha":"current"}}`)
		case "/user":
			w.WriteHeader(http.StatusForbidden)
		case "/repos/team/repo/pulls/5/reviews":
			var submission struct{ Comments []ReviewLine }
			if err := json.NewDecoder(r.Body).Decode(&submission); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			posts++
			for _, line := range submission.Comments {
				stored = append(stored, thread{line, commentUser{Login: defaultActionsBotLogin, Type: "Bot"}})
			}
			// Close the connection before sending a response.
			panic(http.ErrAbortHandler)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	send := func() error { return postReview(server.Client(), server.URL, pr, "token", lines) }
	if err := send(); err == nil {
		t.Fatal("expected a lost response")
	}
	if err := send(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if posts != 1 || len(stored) != 2 || stored[0].ReviewLine != lines[0] || stored[1].ReviewLine != lines[1] {
		t.Fatalf("posts %d, stored %+v", posts, stored)
	}
}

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
