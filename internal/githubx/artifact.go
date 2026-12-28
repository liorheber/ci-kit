package githubx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type ReportArtifact struct {
	Head   string
	Name   string
	Label  string
	Render func() string
}

// CommentWithReport keeps the sticky comment usable for viewers without
// preview access. Only the opted-in workflow attempts the optional PUT.
func CommentWithReport(marker, body, token string, artifact ReportArtifact) string {
	return commentWithReport(&http.Client{Timeout: 20 * time.Second}, defaultAPIBaseURL, marker, body, token, artifact)
}

func commentWithReport(client *http.Client, base, marker, body, token string, artifact ReportArtifact) string {
	pr := ReadPullRequest()
	token = Token(token)
	if token == "" {
		return "skipped (missing token)"
	}
	if pr == nil || pr.Number <= 0 {
		return "skipped (no pull request context)"
	}
	if artifact.Render != nil && os.Getenv("CI_KIT_PR_ARTIFACTS") == "auto" && artifact.Head != "" && artifact.Head == pr.HeadSHA &&
		os.Getenv("GITHUB_EVENT_NAME") == "pull_request" && pr.HeadRepo == pr.Owner+"/"+pr.Repo &&
		pr.Author != "dependabot[bot]" && os.Getenv("GITHUB_ACTOR") != "dependabot[bot]" {
		preview := *client
		preview.Timeout = 8 * time.Second
		preview.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		body = withArtifact(&preview, base, pr, token, body, artifact)
	}
	// A slow report from an earlier push must not replace the latest comment.
	// Check the live head after the optional upload, including comment-only runs.
	if pr.HeadSHA != "" && os.Getenv("GITHUB_EVENT_NAME") == "pull_request" {
		if !currentHead(client, base, pr, token) {
			return "skipped (stale head)"
		}
	}
	return commentStatus(upsertStickyComment(client, base, token, pr.Owner, pr.Repo, pr.Number, marker, WrapSticky(marker, body)))
}

func currentHead(client *http.Client, base string, pr *PullRequest, token string) bool {
	url := fmt.Sprintf("%s/repos/%s/%s/pulls/%d", base, pr.Owner, pr.Repo, pr.Number)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	auth(req, token)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var current struct {
		State string `json:"state"`
		Head  struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&current) == nil && current.State == "open" && current.Head.SHA == pr.HeadSHA
}

// No separate availability probe. A readable preview endpoint may still
// reject writes. Never echo the API response, which can contain report data.
func withArtifact(client *http.Client, base string, pr *PullRequest, token, body string, artifact ReportArtifact) string {
	report := artifact.Render()
	if len(report) == 0 || len(report) > 1<<20 {
		return body
	}
	payload, err := json.Marshal(map[string]string{"body": report, "type": "generic", "commit_oid": pr.HeadSHA})
	if err != nil {
		return body
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/pulls/%d/artifacts/%s", base, pr.Owner, pr.Repo, pr.Number, artifact.Name)
	req, err := http.NewRequest(http.MethodPut, endpoint, bytes.NewReader(payload))
	if err != nil {
		return body
	}
	auth(req, token)
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return body
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "PR artifact unavailable (HTTP %d). Using the PR comment.\n", resp.StatusCode)
		return body
	}
	var saved struct {
		Number int    `json:"number"`
		Commit string `json:"commit_oid"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&saved) != nil || saved.Number <= 0 || saved.Commit != pr.HeadSHA {
		return body
	}
	return fmt.Sprintf("%s\n\n[%s](https://github.com/%s/%s/pull/%d/artifacts/%d)", strings.TrimSpace(body), artifact.Label, pr.Owner, pr.Repo, pr.Number, saved.Number)
}
