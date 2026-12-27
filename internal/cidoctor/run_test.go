package cidoctor

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTarget(t *testing.T) {
	t.Setenv("GITHUB_REPOSITORY", "org/project")
	for _, tc := range []struct {
		repo, run string
		valid     bool
	}{
		{"", "42", true}, {"", "https://github.com/org/project/actions/runs/42/job/900#step:1:1", true},
		{"org/project", "https://github.com/org/other/actions/runs/42", false}, {"../app", "42", false},
		{"org/..", "42", false}, {"org/project", "https://example.org/org/project/actions/runs/42", false},
		{"org/project", "0", false}, {"org/project", "", false},
	} {
		repo, id, err := target(tc.repo, tc.run)
		if (err == nil) != tc.valid || tc.valid && (repo != "org/project" || id != 42) {
			t.Errorf("target(%+v) got %s %d %v", tc, repo, id, err)
		}
	}
}

func TestInvestigate(t *testing.T) {
	const sha = "1234567890abcdef1234567890abcdef12345678"
	const runPath = "/actions/runs/42"
	for _, tc := range []struct {
		name, decision, action string
		apply                  bool
		fixBranch              string
		wantErr                string
	}{
		{"preview", "rerun", "none", false, "", ""},
		{"rerun", "rerun", "rerun_requested", true, "", ""},
		{"retry-limit", "review", "none", true, "", ""},
		{"cancelled", "review", "none", true, "", ""},
		{"in-progress", "review", "none", true, "", ""},
		{"successful", "none", "none", true, "", ""},
		{"mixed", "review", "none", true, "", ""},
		{"no jobs", "review", "none", true, "", ""},
		{"multiple steps", "review", "none", true, "", ""},
		{"expired", "review", "none", true, "", ""},
		{"fallback", "rerun", "none", false, "", ""},
		{"deploy", "review", "none", true, "", ""},
		{"timeout", "review", "none", true, "", ""},
		{"fork", "review", "none", true, "", ""},
		{"failed check", "fix", "none", true, "", ""},
		{"prepared fix", "fix", "fix_pr", true, "patch", ""},
		{"branch disables retries", "rerun", "none", true, "patch", ""},
		{"new attempt", "", "", true, "", "workflow changed"},
		{"moved", "", "", true, "", "branch moved"},
		{"denied", "", "", true, "", "HTTP 403"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := workflowRun{ID: 42, Attempt: 1, Name: "CI", Status: "completed", Conclusion: "failure", Branch: "feature", SHA: sha, Event: "pull_request"}
			run.HeadRepo.FullName = "org/project"
			switch tc.name {
			case "successful":
				run.Conclusion = "success"
			case "cancelled":
				run.Conclusion = "cancelled"
			case "in-progress":
				run.Status = "in_progress"
				run.Conclusion = ""
			case "retry-limit":
				run.Attempt = 2
			case "fork":
				run.HeadRepo.FullName = "fork/project"
			}
			var reads, writes int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") != "Bearer fixture-token" {
					t.Error("missing auth")
				}
				if req.Method != "GET" {
					writes++
				}
				switch req.Method + " " + req.URL.Path {
				case "GET " + runPath:
					reads++
					if tc.name == "new attempt" && reads > 1 {
						run.Attempt++
					}
					json.NewEncoder(w).Encode(run)
				case fmt.Sprintf("GET %s/attempts/%d/jobs", runPath, run.Attempt):
					if req.URL.Query().Get("page") == "2" {
						fmt.Fprint(w, `{"total_count":3,"jobs":[{"id":91,"name":"Unit tests","conclusion":"failure"}]}`)
						return
					}
					j := job{ID: 90, Name: "Install", Conclusion: "failure", Steps: []step{{Name: "checkout", Number: 1, Conclusion: "success"}, {Name: "fetch", Number: 2, Conclusion: "failure"}}}
					if tc.name == "multiple steps" {
						j.Steps = append(j.Steps, step{Name: "test", Number: 3, Conclusion: "failure"})
					}
					if tc.name == "deploy" {
						j.Name = "Deploy production"
					}
					if tc.name == "timeout" {
						j.Conclusion = "timed_out"
					}
					jobs := []job{j, {ID: 89, Conclusion: "success"}}
					if tc.name == "no jobs" {
						jobs = nil
					}
					total := len(jobs)
					if tc.name == "mixed" {
						total++
					}
					json.NewEncoder(w).Encode(map[string]any{"total_count": total, "jobs": jobs})
				case "GET /actions/jobs/90/steps/2/logs":
					switch tc.name {
					case "expired", "fallback":
						http.NotFound(w, req)
					case "denied":
						http.Error(w, "private response", 403)
					case "failed check", "prepared fix":
						fmt.Fprint(w, "--- FAIL: TestCart")
					default:
						fmt.Fprint(w, "##[error]HTTP 503 Service Unavailable fixture-token")
					}
				case "GET /actions/jobs/90/logs":
					if tc.name == "expired" {
						w.WriteHeader(410)
						return
					}
					fmt.Fprint(w, "connection reset by peer")
				case "GET /actions/jobs/91/logs", "GET /actions/jobs/90/steps/3/logs":
					fmt.Fprint(w, "--- FAIL: TestCart")
				case "GET /git/ref/heads/feature":
					if tc.name == "moved" {
						fmt.Fprint(w, `{"object":{"sha":"changed"}}`)
						return
					}
					fmt.Fprintf(w, `{"object":{"sha":%q}}`, sha)
				case "GET /git/ref/heads/patch":
					fmt.Fprint(w, `{"object":{"sha":"patched"}}`)
				case "GET /compare/" + sha + "...patched":
					fmt.Fprint(w, `{"status":"ahead"}`)
				case "GET /pulls":
					fmt.Fprint(w, "[]")
				case "POST /pulls":
					fmt.Fprint(w, `{"html_url":"https://github.com/org/project/pull/2"}`)
				case "POST " + runPath + "/rerun-failed-jobs":
					w.WriteHeader(201)
				default:
					t.Errorf("unexpected %s %s", req.Method, req.URL)
					http.NotFound(w, req)
				}
			}))
			c := &client{base: srv.URL, token: "fixture-token", http: srv.Client()}
			r, err := c.investigate("org/project", 42, Options{Apply: tc.apply, FixBranch: tc.fixBranch})
			srv.Close()
			expected := 0
			if tc.action == "rerun_requested" || tc.action == "fix_pr" {
				expected = 1
			}
			if writes != expected {
				t.Fatalf("expected %d writes, got %d", expected, writes)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "private response") {
					t.Fatalf("error: %v", err)
				}
				return
			}
			if err != nil || r.Decision != tc.decision || r.Action != tc.action || r.OK != (tc.name == "successful") {
				t.Fatalf("got %+v, %v", r, err)
			}
			if tc.name == "preview" {
				if len(r.Findings) != 1 || !strings.Contains(r.Next, "--apply") || !strings.Contains(r.Findings[0].URL, "#step:2:1") || strings.Contains(r.Render(true), "fixture-token") {
					t.Fatal(r)
				}
			}
			if tc.name == "mixed" && len(r.Findings) != 2 {
				t.Fatal(r)
			}
			if tc.name == "prepared fix" && r.PRURL == "" {
				t.Fatal(r)
			}
		})
	}
}

func TestSignedLogRedirect(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/logs" {
			if r.Header.Get("Authorization") == "" {
				t.Error("missing token")
			}
			http.Redirect(w, r, "/storage?sig=private", http.StatusFound)
			return
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("forwarded token")
		}
		fmt.Fprint(w, "--- FAIL: TestCart")
	}))
	defer srv.Close()
	c := newClient("org/project", "token")
	c.base = srv.URL
	c.http.Transport = srv.Client().Transport
	if _, err := c.request("GET", "/logs", nil, 3); !errors.Is(err, errLimit) || strings.Contains(err.Error(), "sig=") {
		t.Fatal(err)
	}
	data, err := c.request("GET", "/logs", nil, logLimit)
	if err != nil || string(data) != "--- FAIL: TestCart" {
		t.Fatal(err, string(data))
	}
}

func TestReviewEvalFailedAttemptDuringRetry(t *testing.T) {
	for _, tc := range []struct{ name, log, category string }{
		{"old report", "Error: Visual comparison failed for Storybook", "visual"},
		{"capture deadline", "Chrome screenshot timed out after one retry (4 captures).", "timeout"},
		{"temporary", "npm error code E503", "transient"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Errorf("unexpected write %s", r.Method)
				}
				switch r.URL.Path {
				case "/actions/runs/42/attempts/1":
					fmt.Fprint(w, `{"id":42,"run_attempt":1,"status":"completed","conclusion":"failure","name":"Visual review"}`)
				case "/actions/runs/42/attempts/1/jobs":
					fmt.Fprint(w, `{"total_count":1,"jobs":[{"id":17,"name":"screenshots","conclusion":"failure","steps":[{"name":"Capture","number":4,"conclusion":"failure"}]}]}`)
				case "/actions/jobs/17/steps/4/logs":
					fmt.Fprintln(w, tc.log)
				case "/actions/runs/42":
					fmt.Fprint(w, `{"id":42,"run_attempt":2,"status":"queued"}`)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			}))
			defer server.Close()
			client := &client{base: server.URL, http: server.Client()}
			r, err := client.investigate("team/repo", 42, Options{Attempt: 1})
			if err != nil || r.Attempt != 1 || r.Conclusion != "failure" || r.Action != "none" || r.Next != "" || r.Decision != "review" || len(r.Findings) != 1 || r.Findings[0].Category != tc.category || !strings.HasSuffix(r.URL, "/attempts/1") {
				t.Fatalf("%+v %v", r, err)
			}
			latest, err := client.investigate("team/repo", 42, Options{})
			if err != nil || latest.Attempt != 2 || latest.Conclusion != "queued" {
				t.Fatal(latest, err)
			}
		})
	}
}

func TestReviewEvalAttemptReadOnly(t *testing.T) {
	for _, opt := range []Options{{Run: "42", Attempt: 1, Apply: true}, {Run: "42", Attempt: 1, Remember: true}, {Run: "42", Attempt: 1, Inline: 1}, {Attempt: 1}, {Run: "42", Attempt: -1}} {
		if _, err := Run(opt); err == nil || !strings.Contains(err.Error(), "--attempt") {
			t.Fatal(opt, err)
		}
	}
}
