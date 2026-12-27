// Package cidoctor investigates a single GitHub Actions run or a saved failure log.
package cidoctor

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/githubx"
)

type Options struct {
	Attempt                               int
	Source                                bool
	AI                                    bool
	LLM, Jev, Model, JevModel             string
	RetentionDays                         int
	transport                             http.RoundTripper
	Repo, Run, Log, Cwd, Token, FixBranch string
	Apply, History, Remember              bool
	Inline                                int64
	Note                                  string
}

type Report struct {
	Analysis   *Analysis `json:"analysis,omitempty"`
	Inline     bool      `json:"inline,omitempty"`
	Memory     *Memory   `json:"memory,omitempty"`
	OK         bool      `json:"ok"`
	Command    string    `json:"command"`
	Repo       string    `json:"repo,omitempty"`
	RunID      int64     `json:"run_id,omitempty"`
	URL        string    `json:"url,omitempty"`
	Workflow   string    `json:"workflow,omitempty"`
	Attempt    int       `json:"attempt,omitempty"`
	Branch     string    `json:"branch,omitempty"`
	SHA        string    `json:"sha,omitempty"`
	Conclusion string    `json:"conclusion"`
	Decision   string    `json:"decision"`
	Reason     string    `json:"reason"`
	Findings   []Finding `json:"findings"`
	Action     string    `json:"action"`
	Next       string    `json:"next,omitempty"`
	PRURL      string    `json:"pr_url,omitempty"`
}

type Finding struct {
	details  []string
	JobID    int64    `json:"job_id,omitempty"`
	Job      string   `json:"job,omitempty"`
	Step     string   `json:"step,omitempty"`
	URL      string   `json:"url,omitempty"`
	Category string   `json:"category"`
	Decision string   `json:"decision"`
	Evidence string   `json:"evidence,omitempty"`
	Advice   string   `json:"advice"`
	Files    []string `json:"files,omitempty"`
}

var (
	runURL     = regexp.MustCompile(`^https://github\.com/([^/]+/[^/]+)/actions/runs/([0-9]+)(/job/[0-9]+)?/?([?#].*)?$`)
	repository = regexp.MustCompile(`^[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$`)
	commitSHA  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

const logLimit = 8 << 20

func target(repo, run string) (string, int64, error) {
	if parts := runURL.FindStringSubmatch(run); parts != nil {
		if repo != "" && !strings.EqualFold(repo, parts[1]) {
			return "", 0, errors.New("--repo does not match the run URL")
		}
		repo, run = parts[1], parts[2]
	}
	id, err := strconv.ParseInt(run, 10, 64)
	if err != nil || id <= 0 {
		return "", 0, errors.New("provide --run with a GitHub Actions URL or positive run ID, or use --log FILE")
	}
	repo, err = repoName(repo)
	return repo, id, err
}

func repoName(repo string) (string, error) {
	if repo == "" {
		repo = os.Getenv("GITHUB_REPOSITORY")
	}
	if !repository.MatchString(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") {
		return "", errors.New("provide --repo OWNER/REPO or a full GitHub Actions run URL")
	}
	return repo, nil
}

func Run(opt Options) (Report, error) {
	if opt.Attempt < 0 || opt.Attempt > 0 && (opt.Run == "" || opt.Apply || opt.Remember || opt.Inline != 0 || opt.FixBranch != "") {
		return Report{}, errors.New("--attempt requires a positive attempt number with --run and a read-only diagnosis")
	}
	if err := opt.validateAI(); err != nil {
		return Report{}, err
	}
	if opt.RetentionDays < 0 || opt.RetentionDays > 36500 || opt.RetentionDays > 0 && !(opt.Remember || opt.History && opt.Run == "") {
		return Report{}, errors.New("--retention-days requires --remember or a history listing and must be between 0 and 36500")
	}
	if opt.Note != "" && (opt.Run == "" || maskKeys(opt.Note) != opt.Note || !opt.Remember || clean(opt.Note) != opt.Note || opt.Apply) {
		return Report{}, errors.New("--note requires --remember without --apply and a single non-sensitive line of up to 200 characters")
	}
	if opt.Inline < 0 || opt.Inline != 0 && (opt.Apply || opt.Remember || opt.FixBranch != "" || opt.Run == "") {
		return Report{}, errors.New("--inline requires a positive check ID and --run, and cannot apply changes or record history")
	}
	if opt.Log != "" {
		if opt.Apply || opt.FixBranch != "" || opt.Run != "" || opt.Repo != "" || opt.History || opt.Remember {
			return Report{}, errors.New("--log cannot be combined with --repo, --run, --apply, --fix-branch or history flags")
		}
		return savedLog(opt)
	}
	if opt.History && opt.Run == "" {
		if (opt.Remember && opt.RetentionDays == 0) || opt.Apply || opt.FixBranch != "" {
			return Report{}, errors.New("viewing repository history is read-only")
		}
		repo, err := repoName(opt.Repo)
		if err != nil {
			return Report{}, err
		}
		c := newClient(repo, githubx.Token(opt.Token))
		if opt.Remember && c.token == "" {
			return Report{}, errors.New("set GITHUB_TOKEN or GH_TOKEN for history cleanup")
		}
		return c.historyReport(repo, opt)
	}
	repo, id, err := target(opt.Repo, opt.Run)
	if err != nil {
		return Report{}, err
	}
	c := newClient(repo, githubx.Token(opt.Token))
	if (opt.Apply || opt.Remember) && c.token == "" {
		return Report{}, errors.New("set GITHUB_TOKEN or GH_TOKEN for GitHub writes")
	}
	return c.investigate(repo, id, opt)
}

func savedLog(opt Options) (Report, error) {
	file := os.Stdin
	if opt.Log != "-" {
		path := opt.Log
		if !filepath.IsAbs(path) {
			path = filepath.Join(opt.Cwd, path)
		}
		f, err := os.Open(path)
		if err != nil {
			return Report{}, err
		}
		defer f.Close()
		file = f
	}
	data, err := readBounded(file, logLimit)
	if err != nil {
		return Report{}, fmt.Errorf("read failure log (8 MiB maximum): %w", err)
	}
	r := Report{Command: "ci-doctor", Conclusion: "failure", Action: "none", Findings: []Finding{inspectLog(string(data), opt.AI)}}
	r.decide()
	r.assess(opt, nil)
	return r, nil
}

func (c *client) investigate(repo string, id int64, opt Options) (Report, error) {
	var run workflowRun
	path := fmt.Sprintf("/actions/runs/%d", id)
	if opt.Attempt > 0 {
		path += fmt.Sprintf("/attempts/%d", opt.Attempt)
	}
	if err := c.api("GET", path, nil, &run); err != nil {
		return Report{}, err
	}
	if run.ID != id || run.Attempt < 1 || run.Status == "" || opt.Attempt > 0 && run.Attempt != opt.Attempt {
		return Report{}, errors.New("incomplete or mismatched workflow run from GitHub")
	}
	r, err := c.analyze(repo, run, opt)
	if err != nil {
		return Report{}, err
	}
	if (opt.History || opt.Remember) && len(r.Findings) > 0 {
		if err := c.memory(&r, run, Options{RetentionDays: opt.RetentionDays}); err != nil {
			return Report{}, err
		}
		if r.Decision == "rerun" && r.Memory.Outcomes.RetryFailed >= 2 && r.Memory.Outcomes.RetryPassed == 0 {
			r.Decision = "review"
			r.Reason = "At least two related retries failed and none passed. Check the dependency before repeating the job."
		}
	}
	r.assess(opt, func() (string, []string) { return c.snippet(r, run) })
	if opt.Attempt > 0 {
		// Do not offer a write against a potentially newer, successful retry.
		r.URL += fmt.Sprintf("/attempts/%d", opt.Attempt)
		if r.Decision == "rerun" {
			r.Decision = "review"
			r.Reason = "This attempt shows a temporary failure. Check the latest attempt before retrying."
		}
	} else if r.Inline {
		r.followUpFlags(opt)
	} else if r.plan(run, opt) && opt.Apply {
		r, err = c.apply(r, run, opt.FixBranch)
		if err != nil {
			return Report{}, err
		}
	}
	if opt.Remember || opt.History && r.Memory == nil {
		if err := c.memory(&r, run, opt); err != nil {
			if r.Action != "none" {
				return Report{}, fmt.Errorf("GitHub action %s already completed, history update failed: %w", r.Action, err)
			}
			return Report{}, err
		}
	}
	return r, nil
}

func (c *client) analyze(repo string, run workflowRun, opt Options) (Report, error) {
	id := run.ID
	r := Report{
		Command: "ci-doctor", Repo: repo, RunID: id,
		URL:      fmt.Sprintf("https://github.com/%s/actions/runs/%d", repo, id),
		Workflow: clean(run.Name), Attempt: run.Attempt, Branch: run.Branch, SHA: run.SHA,
		Conclusion: run.Conclusion, Findings: []Finding{}, Action: "none", Decision: "review",
	}
	switch {
	case opt.Inline > 0:
		return c.inline(r, run, opt.Inline, opt.AI)
	case run.Status != "completed":
		r.Conclusion = run.Status
		r.Reason = "Wait for the workflow to finish before diagnosing it."
		return r, nil
	case run.Conclusion == "success":
		r.OK = true
		r.Decision = "none"
		r.Reason = "All required jobs passed."
		return r, nil
	case run.Conclusion != "failure" && run.Conclusion != "timed_out":
		r.Reason = "Check the run status and any pending approvals on GitHub."
		return r, nil
	}
	jobs, err := c.jobs(run)
	if err != nil {
		return Report{}, err
	}
	for _, j := range jobs {
		switch j.Conclusion {
		case "success", "skipped", "neutral":
			continue
		case "failure", "timed_out":
			findings, err := c.inspect(r.URL, j, opt.AI)
			if err != nil {
				return Report{}, err
			}
			r.Findings = append(r.Findings, findings...)
		default:
			r.Findings = append(r.Findings, Finding{
				JobID: j.ID, Job: clean(j.Name), URL: fmt.Sprintf("%s/job/%d", r.URL, j.ID),
				Category: "incomplete", Decision: "review", Advice: "Check why this job did not finish before retrying.",
			})
		}
	}
	r.decide()
	return r, nil
}

// plan describes exactly what --apply would do without making any writes.
func (r *Report) plan(run workflowRun, opt Options) bool {
	if r.Decision != "fix" && r.Decision != "rerun" {
		return false
	}
	if r.Decision == "fix" && strings.HasPrefix(run.Branch, "ci-kit/gofmt-") && opt.FixBranch == "" {
		r.Decision = "review"
		r.Reason = "Check the existing formatting PR before opening another fix."
		return false
	}
	if !strings.EqualFold(run.HeadRepo.FullName, r.Repo) || run.Branch == "" || !commitSHA.MatchString(run.SHA) || (run.Event != "push" && run.Event != "pull_request") {
		r.Reason = "Automatic changes require a push or pull request from a branch in this repository."
		r.Decision = "review"
		return false
	}
	if r.Decision == "fix" && opt.FixBranch == "" {
		if _, err := gofmtFiles(r.Findings); err != nil {
			r.Next = "Push a tested fix, then add --fix-branch BRANCH --apply to open a draft PR."
			return false
		}
	}
	if opt.FixBranch != "" && r.Decision != "fix" {
		r.Next = "This failure looks temporary. Omit --fix-branch to allow a rerun."
		return false
	}
	if r.Decision == "fix" {
		r.Reason = "Applying this recommendation opens a draft PR against the failed branch."
		if opt.FixBranch == "" {
			r.Reason = "Applying this recommendation formats the listed Go files in a draft PR."
		}
	}
	r.Next = fmt.Sprintf("ci-kit ci-doctor --repo %s --run %d --apply", r.Repo, r.RunID)
	r.followUpFlags(opt)
	if opt.FixBranch != "" {
		r.Next += " --fix-branch '" + strings.ReplaceAll(clean(opt.FixBranch), "'", "'\\''") + "'"
	}
	return true
}

func (r *Report) followUpFlags(opt Options) {
	if opt.History || opt.Remember {
		r.Next += " --history"
	}
	if opt.AI {
		r.Next += " --ai"
		if opt.Source {
			r.Next += " --source"
		}
		for _, flag := range [][2]string{{"--llm", opt.LLM}, {"--jev", opt.Jev}, {"--model", opt.Model}, {"--jev-model", opt.JevModel}} {
			if flag[1] != "" {
				r.Next += " " + flag[0] + " " + flag[1]
			}
		}
	}
}

func (c *client) apply(r Report, run workflowRun, fixBranch string) (Report, error) {
	r.Next = ""
	path := fmt.Sprintf("/actions/runs/%d", r.RunID)
	// The run may have been retried or superseded while logs were downloading.
	var current workflowRun
	if err := c.api("GET", path, nil, &current); err != nil {
		return Report{}, err
	}
	if current != run {
		return Report{}, errors.New("workflow changed during diagnosis, inspect the latest attempt")
	}
	sha, err := c.branchSHA(run.Branch)
	if err != nil {
		return Report{}, err
	}
	if sha != run.SHA {
		return Report{}, errors.New("branch moved since this run, inspect the latest commit")
	}
	if r.Decision == "rerun" {
		if err := c.api("POST", path+"/rerun-failed-jobs", nil, nil); err != nil {
			return Report{}, err
		}
		r.Action = "rerun_requested"
		r.Reason = "GitHub accepted the request. Follow the next attempt to verify recovery."
	} else {
		pr, err := c.openFix(r, fixBranch)
		if err != nil {
			return Report{}, err
		}
		r.Action = "fix_pr"
		r.Reason = "Review the pull request and check CI before merging."
		r.PRURL = pr
	}
	return r, nil
}

func (c *client) inspect(runURL string, j job, ai bool) ([]Finding, error) {
	var failed []step
	for _, s := range j.Steps {
		if s.Conclusion == "failure" || s.Conclusion == "timed_out" {
			failed = append(failed, s)
		}
	}
	if len(failed) == 0 {
		failed = []step{{}}
	}
	var findings []Finding
	for _, s := range failed {
		path := fmt.Sprintf("/actions/jobs/%d", j.ID)
		link := fmt.Sprintf("%s/job/%d", runURL, j.ID)
		var data []byte
		var err error
		if s.Number > 0 {
			link += fmt.Sprintf("#step:%d:1", s.Number)
			data, err = c.request("GET", fmt.Sprintf("%s/steps/%d/logs", path, s.Number), nil, logLimit)
		}
		if s.Number == 0 || (missingLogs(err) && len(failed) == 1) {
			data, err = c.request("GET", path+"/logs", nil, logLimit)
		}
		var f Finding
		switch {
		case missingLogs(err):
			f = Finding{Category: "unavailable", Decision: "review", Advice: "Logs are missing or expired. Check the job annotations on GitHub."}
		case errors.Is(err, errLimit):
			f = Finding{Category: "oversized", Decision: "review", Advice: "Log exceeds 8 MiB. Save the failing section and inspect it with --log."}
		case err != nil:
			return nil, err
		default:
			log := string(data)
			if c.token != "" {
				log = strings.ReplaceAll(log, c.token, "***")
			}
			f = inspectLog(log, ai)
			if f.Decision == "rerun" && has(strings.ToLower(j.Name+" "+s.Name), "deploy", "publish", "release", "rollout") {
				f.Decision = "review"
				f.Advice = "Verify the release state before repeating a step that may have already changed it."
			}
			if j.Conclusion == "timed_out" || s.Conclusion == "timed_out" {
				f.Category, f.Decision, f.Advice = "timeout", "review", "Check the last active command and the job timeout before retrying."
			}
		}
		f.JobID, f.Job, f.Step, f.URL = j.ID, clean(j.Name), clean(s.Name), link
		findings = append(findings, f)
	}
	return findings, nil
}

func inspectLog(log string, ai bool) Finding {
	if !ai {
		return diagnose(log)
	}
	log = maskKeys(log)
	f := diagnose(log)
	f.details = details(log, f.Evidence)
	return f
}

func missingLogs(err error) bool {
	var e *apiError
	return errors.As(err, &e) && (e.Status == 404 || e.Status == 410)
}

func (r *Report) decide() {
	r.Decision = "review"
	if len(r.Findings) == 0 {
		r.Reason = "No failed jobs were recorded. Check workflow syntax and run annotations."
		return
	}
	decision := r.Findings[0].Decision
	for _, f := range r.Findings[1:] {
		if f.Decision != decision {
			decision = "mixed"
			break
		}
	}
	switch {
	case r.Conclusion == "timed_out":
		r.Reason = "The workflow hit its time limit. Check for stalled steps."
	case decision == "mixed":
		r.Reason = "Resolve the blockers below before retrying the workflow."
		for i, item := range r.Findings {
			if item.Decision == "rerun" {
				r.Findings[i].Advice = "If this recurs on the new run, wait for recovery before retrying."
			}
			if item.Decision == "fix" {
				r.Reason = "Resolve the " + strings.ToLower(categories[item.Category]) + " first. Push the fix and check the new run."
			}
		}
	case decision == "rerun" && r.Attempt > 1:
		r.Reason = "This run was already retried. Check the dependency or runner before trying again."
	case decision == "rerun":
		r.Decision = "rerun"
		r.Reason = "The logs point to a temporary interruption."
		if r.RunID != 0 {
			r.Reason = "If applied, GitHub reruns the failed jobs and their dependents on this commit."
		}
	case decision == "fix":
		r.Decision = "fix"
		r.Reason = "The same commit is likely to fail again."
	default:
		r.Reason = "The available evidence needs a manual check."
		if len(r.Findings) == 1 && r.Findings[0].Category == "visual" {
			r.Reason = "The comparison failed before it could establish whether the page changed."
		}
		if len(r.Findings) == 1 && r.Findings[0].Category == "timeout" && strings.Contains(strings.ToLower(r.Findings[0].Evidence), "chrome screenshot timed out") {
			r.Reason = "Chrome did not finish capturing the page in time."
		}
		if len(r.Findings) == 1 && r.Findings[0].Category == "unknown" {
			r.Reason = "The log does not identify the cause. Automatic retry is disabled."
			if strings.HasPrefix(r.Findings[0].Evidence, "Process completed with exit code") {
				r.Reason = "The exit status alone does not explain the failure. Review the log before retrying."
			}
		}
	}
}
