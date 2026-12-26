package cidoctor

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	historyBranch = "ci-doctor-history"
	historyLimit  = 100
)

type Memory struct {
	Expiring  []Incident `json:"expiring,omitempty"`
	Outcomes  Outcomes   `json:"outcomes"`
	Pruned    int        `json:"pruned,omitempty"`
	URL       string     `json:"url,omitempty"`
	Recorded  bool       `json:"recorded"`
	Incidents []Incident `json:"incidents"`
}

// Outcomes counts each run attempt once, regardless of matrix size.
type Outcomes struct {
	RetryPassed int      `json:"retry_passed"`
	RetryFailed int      `json:"retry_failed"`
	LaterPassed int      `json:"later_commit_passed"`
	Unresolved  int      `json:"unresolved"`
	Notes       []Lesson `json:"notes,omitempty"`
}

type Lesson struct {
	Outcome string `json:"outcome"`
	Note    string `json:"note"`
}

func summarize(entries []Incident) Outcomes {
	var o Outcomes
	seen := map[[2]int64]bool{}
	for _, entry := range entries {
		if entry.Note != "" && len(o.Notes) < 3 {
			lesson := Lesson{entry.Outcome, maskKeys(entry.Note)}
			if !slices.Contains(o.Notes, lesson) {
				o.Notes = append(o.Notes, lesson)
			}
		}
		key := [2]int64{entry.Run, int64(entry.Attempt)}
		if seen[key] {
			continue
		}
		seen[key] = true
		switch entry.Outcome {
		case "retry_passed":
			o.RetryPassed++
		case "retry_failed":
			o.RetryFailed++
		case "later_commit_passed":
			o.LaterPassed++
		default:
			o.Unresolved++
		}
	}
	return o
}

// Retention applies to the active index only. Protect notes, unresolved
// incidents and ambiguous dates. The independent 100-entry cap still applies.
func (m *Memory) prune(entries []Incident, days int, now time.Time, preview bool) []Incident {
	if days == 0 {
		return entries
	}
	cutoff := now.UTC().AddDate(0, 0, -days)
	return slices.DeleteFunc(entries, func(i Incident) bool {
		if i.Note != "" || i.Outcome != "retry_passed" && i.Outcome != "later_commit_passed" && i.Outcome != "retry_failed" {
			return false
		}
		date, err := time.Parse(time.RFC3339, i.Date)
		if err != nil || !date.Before(cutoff) {
			return false
		}
		if preview {
			m.Expiring = append(m.Expiring, i)
		}
		m.Pruned++
		return true
	})
}

// Incident deliberately excludes log text. Only observed outcomes update the
// history. A recommendation, rerun request or draft PR is not evidence of success.
type Incident struct {
	Run             int64  `json:"run_id"`
	Attempt         int    `json:"attempt"`
	Number          int64  `json:"run_number"`
	WorkflowID      int64  `json:"workflow_id"`
	Workflow        string `json:"workflow"`
	Event           string `json:"event"`
	Branch          string `json:"branch"`
	SHA             string `json:"sha"`
	Date            string `json:"date"`
	JobID           int64  `json:"job_id"`
	Job             string `json:"job"`
	Step            string `json:"step,omitempty"`
	Category        string `json:"category"`
	Signal          string `json:"signal,omitempty"`
	Decision        string `json:"decision"`
	Action          string `json:"action"`
	PR              int64  `json:"pr,omitempty"`
	Note            string `json:"note,omitempty"`
	Outcome         string `json:"outcome"`
	Followup        int64  `json:"followup_run,omitempty"`
	FollowupAttempt int    `json:"followup_attempt,omitempty"`
	FollowupSHA     string `json:"followup_sha,omitempty"`
}

// Persist only a short, recognized identifier, never the original log line.
var errorCode = regexp.MustCompile(`(?i)\b(?:TS[0-9]{4,5}|EAI_AGAIN|ECONNRESET|ETIMEDOUT|502|503|504)\b`)

func signalFor(f Finding) string {
	if f.Category == "test" {
		if m := goTestName.FindStringSubmatch(f.Evidence); m != nil && clean(m[1]) == m[1] {
			return m[1]
		}
	}
	if f.Category == "transient" || f.Category == "build" {
		return strings.ToUpper(errorCode.FindString(f.Evidence))
	}
	return ""
}

func (i Incident) similar(r Report, run workflowRun) bool {
	if i.WorkflowID != run.WorkflowID || i.Run == run.ID && i.Attempt >= run.Attempt {
		return false
	}
	if i.Run != run.ID && i.Number >= run.Number {
		return false
	}
	for _, f := range r.Findings {
		if i.Job == f.Job && i.Step == f.Step && i.Category == f.Category && i.Signal == signalFor(f) {
			return true
		}
	}
	return false
}

func (i *Incident) observe(run workflowRun) {
	if i.Outcome != "unresolved" || i.WorkflowID != run.WorkflowID || i.Event != run.Event || i.Branch != run.Branch {
		return
	}
	switch {
	case i.Run == run.ID && run.Attempt > i.Attempt && i.SHA == run.SHA:
		i.Outcome = "retry_failed"
		if run.Conclusion == "success" {
			i.Outcome = "retry_passed"
		}
	case run.Number > i.Number && run.Conclusion == "success" && run.SHA != i.SHA:
		i.Outcome = "later_commit_passed"
	default:
		return
	}
	i.Followup, i.FollowupAttempt, i.FollowupSHA = run.ID, run.Attempt, run.SHA
}

func updateHistory(entries []Incident, r Report, run workflowRun) []Incident {
	for n := range entries {
		entries[n].observe(run)
	}
	if run.Conclusion == "success" {
		return entries
	}
	pr, _ := strconv.ParseInt(strings.TrimPrefix(r.PRURL, "https://github.com/"+r.Repo+"/pull/"), 10, 64)
	for _, f := range r.Findings {
		index := slices.IndexFunc(entries, func(i Incident) bool {
			return i.Run == run.ID && i.Attempt == run.Attempt && i.JobID == f.JobID && i.Step == f.Step
		})
		if index >= 0 {
			if r.Action != "none" {
				entries[index].Action, entries[index].PR = r.Action, pr
			}
			continue
		}
		entries = append(entries, Incident{
			Run: run.ID, Attempt: run.Attempt, Number: run.Number, WorkflowID: run.WorkflowID, Workflow: r.Workflow,
			Event: run.Event, Branch: run.Branch, SHA: run.SHA, Date: run.Updated,
			JobID: f.JobID, Job: f.Job, Step: f.Step, Category: f.Category, Signal: signalFor(f),
			Decision: r.Decision, Action: r.Action, PR: pr, Outcome: "unresolved",
		})
	}
	slices.SortStableFunc(entries, func(a, b Incident) int { return strings.Compare(b.Date, a.Date) })
	return entries[:min(len(entries), historyLimit)]
}

type ledger struct {
	Version   int        `json:"version"`
	Repo      string     `json:"repo"`
	Incidents []Incident `json:"incidents"`
}

func (c *client) loadHistory(repo string) (ledger, string, error) {
	var book ledger
	head, err := c.branchSHA(historyBranch)
	var api *apiError
	if errors.As(err, &api) && api.Status == 404 {
		return ledger{Version: 1, Repo: repo, Incidents: []Incident{}}, "", nil
	}
	if err != nil {
		return book, "", err
	}
	var blob struct{ Content []byte }
	if err := c.api("GET", "/contents/history.json?ref="+head, nil, &blob); err != nil {
		return book, "", fmt.Errorf("read %s history.json: %w", historyBranch, err)
	}
	if json.Unmarshal(blob.Content, &book) != nil || book.Version != 1 || !strings.EqualFold(book.Repo, repo) || book.Incidents == nil || len(book.Incidents) > historyLimit {
		return book, "", fmt.Errorf("unrecognized history.json on %s, refusing to replace it", historyBranch)
	}
	for _, entry := range book.Incidents {
		for _, text := range []string{entry.Signal, entry.Note, entry.Job, entry.Step, entry.Workflow, entry.Branch, entry.Date, entry.Action, entry.Event, entry.Decision, entry.Outcome} {
			if clean(text) != text {
				return book, "", errors.New("unsafe text in CI history")
			}
		}
		if !commitSHA.MatchString(entry.SHA) || (entry.FollowupSHA != "" && !commitSHA.MatchString(entry.FollowupSHA)) || categories[entry.Category] == "" {
			return book, "", errors.New("invalid CI history entry")
		}
	}
	return book, head, nil
}

func (c *client) historyReport(repo string, opt Options) (Report, error) {
	r := Report{OK: true, Command: "ci-doctor", Conclusion: "history", Decision: "none", Action: "none", Repo: repo, Findings: []Finding{}}
	err := c.memory(&r, workflowRun{}, opt)
	return r, err
}

func historyURL(repo string) string { return "https://github.com/" + repo + "/tree/" + historyBranch }

func canRecord(run workflowRun, repo string) bool {
	return run.Status == "completed" && (run.Conclusion == "success" || run.Conclusion == "failure" || run.Conclusion == "timed_out") &&
		strings.EqualFold(run.HeadRepo.FullName, repo) && run.Branch != "" && run.Branch != historyBranch &&
		clean(run.Branch) == run.Branch && commitSHA.MatchString(run.SHA) && run.WorkflowID > 0 && run.Number > 0
}

func (book *ledger) annotate(run workflowRun, note string) bool {
	attached := false
	for i := range book.Incidents {
		entry := &book.Incidents[i]
		failure := entry.Run == run.ID && entry.Attempt == run.Attempt
		recovery := run.Conclusion == "success" && entry.Followup == run.ID && entry.FollowupAttempt == run.Attempt
		if failure || recovery {
			entry.Note = note
			attached = true
		}
	}
	return attached
}

func (c *client) memory(r *Report, run workflowRun, opt Options) error {
	// A concurrent workflow can win the ref update. Reload and merge, never force.
	for attempt := 0; attempt < 3; attempt++ {
		book, head, err := c.loadHistory(r.Repo)
		if err != nil {
			return err
		}
		m := &Memory{Incidents: []Incident{}}
		if head != "" {
			m.URL = historyURL(r.Repo)
		}
		r.Memory = m
		before := slices.Clone(book.Incidents)
		book.Incidents = m.prune(book.Incidents, opt.RetentionDays, time.Now(), r.Conclusion == "history" && !opt.Remember)
		if opt.Remember && canRecord(run, r.Repo) {
			book.Incidents = updateHistory(book.Incidents, *r, run)
			if opt.Note != "" && !book.annotate(run, opt.Note) {
				return errors.New("no recorded failure or recovery matches this run for --note")
			}
		} else if opt.Note != "" {
			return errors.New("--note requires a completed run from this repository")
		}
		for _, entry := range book.Incidents {
			if r.Conclusion == "history" || entry.similar(*r, run) || entry.Followup == run.ID && entry.FollowupAttempt == run.Attempt {
				m.Incidents = append(m.Incidents, entry)
			}
		}
		m.Outcomes = summarize(m.Incidents)
		if !opt.Remember || (r.Conclusion != "history" && !canRecord(run, r.Repo)) || slices.Equal(before, book.Incidents) {
			return nil
		}
		err = c.saveHistory(book, head)
		var api *apiError
		if errors.As(err, &api) && (api.Status == 409 || api.Status == 422) && strings.HasPrefix(api.path, "/git/refs") {
			continue
		}
		if err != nil {
			return err
		}
		m.Recorded = true
		m.URL = historyURL(r.Repo)
		return nil
	}
	return errors.New("CI history changed concurrently, retry recording the run")
}

func (c *client) saveHistory(book ledger, head string) error {
	data, err := json.MarshalIndent(book, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > 900<<10 {
		return errors.New("CI history exceeds size limit")
	}
	files := []map[string]string{
		{"path": "history.json", "mode": "100644", "type": "blob", "content": string(data) + "\n"},
		{"path": "README.md", "mode": "100644", "type": "blob", "content": renderIncidents(book.Repo, book.Incidents, true, true)},
	}
	tree := map[string]any{"tree": files}
	commit := map[string]any{"message": "Record CI results [skip ci]"}
	if head != "" {
		var base struct{ Tree struct{ SHA string } }
		if err := c.api("GET", "/git/commits/"+head, nil, &base); err != nil {
			return err
		}
		if base.Tree.SHA == "" {
			return errors.New("missing CI history tree")
		}
		tree["base_tree"] = base.Tree.SHA
		commit["parents"] = []string{head}
	}
	treeSHA, err := c.createObject("/git/trees", tree)
	if err != nil {
		return err
	}
	commit["tree"] = treeSHA
	sha, err := c.createObject("/git/commits", commit)
	if err != nil {
		return err
	}
	if head == "" {
		return c.api("POST", "/git/refs", map[string]string{"ref": "refs/heads/" + historyBranch, "sha": sha}, nil)
	}
	return c.api("PATCH", "/git/refs/heads/"+historyBranch, map[string]any{"sha": sha, "force": false}, nil)
}
