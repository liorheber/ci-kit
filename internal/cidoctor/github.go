package cidoctor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type client struct {
	base, token string
	http        *http.Client
}

func newClient(repo, token string) *client {
	return &client{
		base: "https://api.github.com/repos/" + repo, token: token,
		http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// Job logs redirect to short-lived storage URLs. Never forward credentials.
			if len(via) > 3 || req.URL.Scheme != "https" || via[0].Method != "GET" {
				return http.ErrUseLastResponse
			}
			req.Header.Del("Authorization")
			req.Header.Del("Referer")
			return nil
		}},
	}
}

type apiError struct {
	Status int
	path   string
}

func (e *apiError) Error() string {
	hint := ""
	switch e.Status {
	case 401:
		hint = " (check GITHUB_TOKEN or GH_TOKEN)"
	case 403:
		hint = " (check GITHUB_TOKEN or GH_TOKEN permissions and rate limits)"
	case 404:
		hint = " (check the repository, resource and token access)"
	}
	return fmt.Sprintf("GitHub %s returned HTTP %d%s", e.path, e.Status, hint)
}

var errLimit = errors.New("response exceeds the size limit")

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return nil, errLimit
	}
	return data, err
}

func (c *client) request(method, path string, input any, limit int64) ([]byte, error) {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	req.Header.Set("User-Agent", "ci-kit")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// Redirect URLs can contain signed query parameters.
		return nil, fmt.Errorf("GitHub %s %s failed, check the network and retry", method, path)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &apiError{Status: resp.StatusCode, path: path}
	}
	data, err := readBounded(resp.Body, limit)
	if err != nil {
		return nil, fmt.Errorf("read GitHub %s: %w", path, err)
	}
	return data, nil
}

func (c *client) api(method, path string, input, output any) error {
	data, err := c.request(method, path, input, 10<<20)
	if err != nil || output == nil {
		return err
	}
	if err = json.Unmarshal(data, output); err != nil {
		return fmt.Errorf("decode GitHub %s: %w", path, err)
	}
	return nil
}

type workflowRun struct {
	WorkflowID int64  `json:"workflow_id"`
	Number     int64  `json:"run_number"`
	Updated    string `json:"updated_at"`
	ID         int64  `json:"id"`
	Attempt    int    `json:"run_attempt"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Branch     string `json:"head_branch"`
	SHA        string `json:"head_sha"`
	Event      string `json:"event"`
	HeadRepo   struct {
		FullName string `json:"full_name"`
	} `json:"head_repository"`
}

type step struct {
	Name       string `json:"name"`
	Number     int    `json:"number"`
	Conclusion string `json:"conclusion"`
}
type job struct {
	CheckURL   string `json:"check_run_url"`
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	Steps      []step `json:"steps"`
}

func (c *client) jobs(run workflowRun) ([]job, error) {
	var all []job
	for page := 1; ; page++ {
		var batch struct {
			Jobs  []job `json:"jobs"`
			Total int   `json:"total_count"`
		}
		path := fmt.Sprintf("/actions/runs/%d/attempts/%d/jobs?per_page=100&page=%d", run.ID, run.Attempt, page)
		if err := c.api("GET", path, nil, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch.Jobs...)
		if len(all) >= batch.Total {
			return all, nil
		}
		if len(batch.Jobs) == 0 {
			return nil, errors.New("incomplete job list from GitHub")
		}
	}
}
