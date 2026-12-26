package cidoctor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func historyFixture() (Report, workflowRun) {
	run := workflowRun{ID: 10, Number: 5, WorkflowID: 4, Attempt: 1, Name: "CI", Status: "completed", Conclusion: "failure", Branch: "topic", SHA: strings.Repeat("a", 40), Event: "push", Updated: "2026-01-02T08:00:00Z"}
	run.HeadRepo.FullName = "org/repo"
	r := Report{Repo: "org/repo", Workflow: "CI", Decision: "rerun", Action: "rerun_requested", Findings: []Finding{
		{JobID: 99, Job: "Web", Step: "Install", Category: "transient", Evidence: "private log"},
	}}
	return r, run
}

func TestHistoryOutcomes(t *testing.T) {
	r, run := historyFixture()
	entries := updateHistory(nil, r, run)
	if entries[0].Outcome != "unresolved" {
		t.Fatal(entries)
	}
	if got := updateHistory(slices.Clone(entries), r, run); !slices.Equal(got, entries) {
		t.Fatal(got)
	}
	for _, tc := range []struct{ name, outcome string }{
		{"pass", "retry_passed"}, {"fail", "retry_failed"}, {"new commit", "later_commit_passed"},
		{"different branch", "unresolved"}, {"different workflow", "unresolved"}, {"different trigger", "unresolved"}, {"older", "unresolved"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := run
			next.Attempt = 2
			next.Conclusion = "success"
			if tc.name == "fail" {
				next.Conclusion = "failure"
			}
			if tc.name != "pass" && tc.name != "fail" {
				next.Number++
				next.ID++
				next.SHA = strings.Repeat("b", 40)
			}
			switch tc.name {
			case "different branch":
				next.Branch = "somewhere"
			case "different trigger":
				next.Event = "pull_request"
			case "different workflow":
				next.WorkflowID++
			case "older":
				next.Number = 1
			}
			updated := updateHistory(slices.Clone(entries), Report{}, next)
			if updated[0].Outcome != tc.outcome {
				t.Fatal(updated)
			}
			if tc.name == "new commit" && !strings.Contains(renderIncidents(r.Repo, updated, true, true), "/compare/"+run.SHA+"..."+next.SHA) {
				t.Fatal(updated)
			}
		})
	}
}

func TestHistoryScopeAndBound(t *testing.T) {
	r, run := historyFixture()
	var entries []Incident
	for n := 1; n <= 110; n++ {
		run.Number, run.ID = int64(n), int64(n)
		run.Updated = fmt.Sprintf("%04d-01-01T00:00:00Z", 1900+n)
		entries = updateHistory(entries, r, run)
	}
	if len(entries) != 100 || entries[0].Run != 110 || entries[99].Run != 11 {
		t.Fatal("wrong retention")
	}
	if entries[0].similar(r, run) || !entries[1].similar(r, run) {
		t.Error("included current run or missed prior incident")
	}
	r.Findings[0].Step = "Other"
	if entries[1].similar(r, run) {
		t.Error("mixed unrelated steps")
	}
}

func TestMemoryRoundTripAndConflict(t *testing.T) {
	r, run := historyFixture()
	var head, pending string
	var stored, staged ledger
	var attempts int
	var conflict bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" {
			attempts++
		}
		encode := func(v any) {
			if err := json.NewEncoder(w).Encode(v); err != nil {
				t.Error(err)
			}
		}
		decode := func(v any) {
			if err := json.NewDecoder(req.Body).Decode(v); err != nil {
				t.Error(err)
			}
		}
		switch req.Method + " " + req.URL.Path {
		case "GET /git/ref/heads/ci-doctor-history":
			if head == "" {
				http.NotFound(w, req)
				return
			}
			fmt.Fprintf(w, `{"object":{"sha":%q}}`, head)
		case "GET /contents/history.json":
			if req.URL.Query().Get("ref") != head {
				t.Error("read is not pinned")
			}
			data, _ := json.Marshal(stored)
			encode(map[string][]byte{"content": data})
		case "GET /git/commits/" + head:
			fmt.Fprint(w, `{"tree":{"sha":"base"}}`)
		case "POST /git/trees":
			var tree struct {
				Base string `json:"base_tree"`
				Tree []struct{ Path, Content string }
			}
			decode(&tree)
			if (head != "" && tree.Base != "base") || len(tree.Tree) != 2 {
				t.Errorf("bad tree %+v", tree)
				return
			}
			if tree.Tree[0].Path != "history.json" || tree.Tree[1].Path != "README.md" {
				t.Error(tree)
			}
			for _, file := range tree.Tree {
				if strings.Contains(file.Content, "private log") {
					t.Error("raw log leaked into history")
				}
			}
			staged = ledger{}
			if err := json.Unmarshal([]byte(tree.Tree[0].Content), &staged); err != nil {
				t.Error(err)
			}
			fmt.Fprint(w, `{"sha":"tree"}`)
		case "POST /git/commits":
			var commit struct{ Parents []string }
			decode(&commit)
			if head == "" && len(commit.Parents) != 0 || head != "" && !slices.Equal(commit.Parents, []string{head}) {
				t.Error(commit)
			}
			pending = fmt.Sprintf("commit-%d", attempts)
			fmt.Fprintf(w, `{"sha":%q}`, pending)
		case "POST /git/refs":
			var ref struct{ Ref, SHA string }
			decode(&ref)
			if ref.Ref != "refs/heads/ci-doctor-history" || ref.SHA != pending || head != "" {
				t.Error(ref)
			}
			head, stored = pending, staged
		case "PATCH /git/refs/heads/ci-doctor-history":
			var ref struct {
				Force bool
				SHA   string
			}
			decode(&ref)
			if ref.Force || ref.SHA != pending {
				t.Error(ref)
			}
			if !conflict {
				conflict = true
				other := stored.Incidents[0]
				other.Run, other.WorkflowID = 77, 8
				stored.Incidents = append(stored.Incidents, other)
				head = "concurrent"
				w.WriteHeader(409)
				return
			}
			head, stored = pending, staged
		default:
			t.Errorf("unexpected request %s %s", req.Method, req.URL)
			http.NotFound(w, req)
		}
	}))
	defer srv.Close()
	c := &client{base: srv.URL, http: srv.Client()}
	write := Options{Remember: true}
	if err := c.memory(&r, run, Options{}); err != nil || attempts != 0 {
		t.Fatal(err, attempts)
	}
	fork := run
	fork.HeadRepo.FullName = "other/repo"
	if err := c.memory(&r, fork, write); err != nil || attempts != 0 {
		t.Fatal(err)
	}
	if err := c.memory(&r, run, write); err != nil || attempts != 3 || !r.Memory.Recorded {
		t.Fatal(err, r.Memory)
	}
	if err := c.memory(&r, run, write); err != nil || attempts != 3 || r.Memory.Recorded {
		t.Fatal(err, r.Memory)
	}
	run.Attempt = 2
	run.Conclusion = "success"
	r.Findings = nil
	r.OK = true
	write.Note = "Retry after registry recovery"
	if err := c.memory(&r, run, write); err != nil || !r.Memory.Recorded || len(r.Memory.Incidents) != 1 {
		t.Fatal(err, r.Memory)
	}
	listed, err := c.historyReport(r.Repo, Options{})
	if err != nil || len(listed.Memory.Incidents) != 2 || !conflict {
		t.Fatal(err, listed)
	}
	for _, md := range []bool{true, false} {
		out := listed.Render(md)
		for _, want := range []string{"1 of 1 observed retries passed", write.Note, "Retry passed", "/runs/10/attempts/2"} {
			if !strings.Contains(out, want) {
				t.Fatal(out)
			}
		}
	}
	// The initial entry has a note. The concurrent entry has no follow-up.
	old := stored.Incidents[0]
	old.Run = 999
	old.Note = ""
	old.Date = "2005-01-01T00:00:00Z"
	stored.Incidents = append(stored.Incidents, old)
	previous := attempts
	cleanup := Options{RetentionDays: 30}
	preview, err := c.historyReport(r.Repo, cleanup)
	if err != nil || attempts != previous || preview.Memory.Pruned != 1 || len(preview.Memory.Expiring) != 1 || preview.Memory.Expiring[0].Run != 999 || preview.Memory.Recorded || len(preview.Memory.Incidents) != 2 || !strings.Contains(preview.Render(true), "Preview only") {
		t.Fatal(err, preview)
	}
	cleanup.Remember = true
	changed, err := c.historyReport(r.Repo, cleanup)
	if err != nil || attempts != previous+3 || changed.Memory.Pruned != 1 || !changed.Memory.Recorded || len(stored.Incidents) != 2 || !strings.Contains(changed.Render(false), "Removed 1") {
		t.Fatal(err, changed)
	}
	again, err := c.historyReport(r.Repo, cleanup)
	if err != nil || attempts != previous+3 || again.Memory.Recorded || again.Memory.Pruned != 0 {
		t.Fatal(err, again)
	}

}

func TestHistoryRefusesUnrecognizedBranch(t *testing.T) {
	r, run := historyFixture()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" {
			t.Errorf("unexpected write %s", req.URL)
		}
		if strings.HasPrefix(req.URL.Path, "/git/ref/") {
			fmt.Fprint(w, `{"object":{"sha":"head"}}`)
			return
		}
		fmt.Fprint(w, `{"content":"e30="}`)
	}))
	defer srv.Close()
	c := &client{base: srv.URL, http: srv.Client()}
	if err := c.memory(&r, run, Options{Remember: true}); err == nil {
		t.Error("expected invalid branch error")
	}
}

func TestHistoryMatchesKnownSignals(t *testing.T) {
	r, run := historyFixture()
	r.Findings[0].Evidence = "HTTP 503 Service Unavailable"
	entry := updateHistory(nil, r, run)[0]
	run.ID++
	run.Number++
	if entry.Signal != "503" || !entry.similar(r, run) {
		t.Fatal(entry)
	}
	r.Findings[0].Evidence = "Error: ECONNRESET"
	if entry.similar(r, run) {
		t.Error("unrelated outages grouped together")
	}
	if got := signalFor(Finding{Category: "test", Evidence: "--- FAIL: TestInvoice (0.02s)"}); got != "TestInvoice" {
		t.Fatal(got)
	}
}

func TestRetentionCutoff(t *testing.T) {
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -31).Format(time.RFC3339)
	entries := []Incident{
		{Outcome: "retry_failed", Date: old},
		{Outcome: "later_commit_passed", Date: old},
		{Outcome: "retry_passed", Date: old},
		{Outcome: "unresolved", Date: old},
		{Outcome: "retry_passed", Date: old, Note: "Pin versions"},
		{Outcome: "later_commit_passed", Date: "malformed"},
		{Outcome: "retry_passed", Date: now.AddDate(0, 0, -30).Format(time.RFC3339)},
	}
	if got := (&Memory{}).prune(slices.Clone(entries), 30, now, false); !slices.Equal(got, entries[3:]) {
		t.Fatal(got)
	}
	if got := (&Memory{}).prune(slices.Clone(entries), 0, now, false); !slices.Equal(got, entries) {
		t.Fatal(got)
	}
}
