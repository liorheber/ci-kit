package cidoctor

import (
	"fmt"
	"strings"
)

// An inline step runs before the current job has a conclusion. Match GitHub's
// numeric check ID so parallel matrix jobs never borrow each other's logs.
func (c *client) inline(r Report, run workflowRun, checkID int64, ai bool) (Report, error) {
	r.Inline = true
	if run.Status != "completed" {
		r.Conclusion = run.Status
	}
	r.Reason = "The runner has not published failed steps yet. Inspect the run after it finishes."
	r.Next = fmt.Sprintf("ci-kit ci-doctor --repo %s --run %d", r.Repo, r.RunID)
	jobs, err := c.jobs(run)
	if err != nil {
		return Report{}, err
	}
	for _, j := range jobs {
		if !strings.HasSuffix(j.CheckURL, fmt.Sprintf("/check-runs/%d", checkID)) && !(j.CheckURL == "" && j.ID == checkID) {
			continue
		}
		hasFailure := false
		for _, s := range j.Steps {
			if s.Conclusion == "failure" || s.Conclusion == "timed_out" {
				hasFailure = true
				break
			}
		}
		if !hasFailure {
			return r, nil
		}
		r.Findings, err = c.inspect(r.URL, j, ai)
		if err != nil {
			return Report{}, err
		}
		r.decide()
		for i, f := range r.Findings {
			if f.Category == "unavailable" {
				r.Findings[i].Advice = "The step log is not available yet. Open the run after completion."
			}
		}
		if r.Decision == "rerun" {
			r.Reason = "This job looks retryable. Check the other jobs once the workflow finishes."
		}
		return r, nil
	}
	return r, nil
}
