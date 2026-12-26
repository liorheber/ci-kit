package cidoctor

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInlineDuringMatrixJob(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check int64
		want  string
	}{
		{"failed step", 41, "fix"}, {"unpublished log", 42, "review"}, {"unknown check", 43, "review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Error("inline write")
				}
				switch r.URL.Path {
				case "/actions/runs/42":
					fmt.Fprint(w, `{"id":42,"status":"in_progress","run_attempt":1,"name":"Build"}`)
				case "/actions/runs/42/attempts/1/jobs":
					fmt.Fprint(w, `{"total_count":2,"jobs":[
 {"id":90,"check_run_url":"https://api.github.com/repos/org/repo/check-runs/41","name":"Web (20)","steps":[{"number":2,"name":"Test","conclusion":"failure"}]},
 {"id":91,"check_run_url":"https://api.github.com/repos/org/repo/check-runs/42","name":"Web (22)","steps":[{"number":2,"name":"Test","conclusion":"failure"}]}]}`)
				case "/actions/jobs/90/steps/2/logs":
					if tc.check != 41 {
						t.Error("wrong job")
					}
					fmt.Fprint(w, "--- FAIL: TestBill")
				case "/actions/jobs/91/steps/2/logs", "/actions/jobs/91/logs":
					if tc.check != 42 {
						t.Error("wrong job")
					}
					http.NotFound(w, r)
				default:
					t.Errorf("unexpected %s", r.URL)
				}
			}))
			defer srv.Close()
			c := &client{base: srv.URL, http: srv.Client()}
			r, err := c.investigate("org/repo", 42, Options{Inline: tc.check})
			if err != nil || !r.Inline || r.Action != "none" || r.Decision != tc.want || r.Next == "" {
				t.Fatal(err, r)
			}
		})
	}
}

func TestInvalidModes(t *testing.T) {
	for _, opt := range []Options{{Inline: 7, Run: "10", Apply: true}, {Inline: 7, Run: "10", Remember: true}, {History: true, Log: "-"}, {History: true, Apply: true}, {Note: "just retry"}, {Remember: true, Note: "TOKEN=private"}, {Remember: true, Note: "unsafe\nline"}} {
		if _, err := Run(opt); err == nil {
			t.Errorf("accepted %+v", opt)
		}
	}
}
