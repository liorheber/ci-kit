package githubx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ReviewLine is a single thread on the new side of a pull request diff.
type ReviewLine struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Body string `json:"body"`
	Side string `json:"side"`
}

var ErrStaleReview = errors.New("pull request revision changed")

// PostReview submits a comment-only review. No approvals or change requests.
func PostReview(pr *PullRequest, token string, lines []ReviewLine) error {
	return postReview(&http.Client{Timeout: 20 * time.Second}, apiBaseURL(), pr, token, lines)
}

func postReview(client *http.Client, base string, pr *PullRequest, token string, lines []ReviewLine) error {
	if len(lines) == 0 {
		return nil
	}
	if token == "" || pr == nil || pr.Number <= 0 || pr.HeadSHA == "" || !repoRE.MatchString(pr.Owner+"/"+pr.Repo) || pr.Repo == "." || pr.Repo == ".." {
		return errors.New("missing GitHub review context")
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/pulls/%d", base, pr.Owner, pr.Repo, pr.Number)
	get := func(suffix string, dst any) error {
		req, err := http.NewRequest(http.MethodGet, endpoint+suffix, nil)
		if err != nil {
			return err
		}
		auth(req, token)
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("read pull request: HTTP %d", resp.StatusCode)
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(dst)
	}
	// Match only active roots owned by the authenticated author. GitHub
	// remaps line numbers when unrelated changes move a thread on a push.
	var owner commentOwner
	seen := map[ReviewLine]bool{}
	for page := 1; ; page++ {
		var existing []struct {
			ReviewLine
			User  *commentUser `json:"user"`
			Reply int64        `json:"in_reply_to_id"`
		}
		if err := get(fmt.Sprintf("/comments?per_page=100&page=%d", page), &existing); err != nil {
			return err
		}
		for _, c := range existing {
			if c.Reply != 0 || c.Line <= 0 || !hasStickyMarker(c.Body, Marker("lint-line")) {
				continue
			}
			if owner.login == "" {
				var err error
				owner, err = resolveCommentOwner(client, defaultRetryConfig(), base, token)
				if err != nil {
					return err
				}
				if owner.login == "" {
					return errors.New("unknown review author")
				}
			}
			if owner.matches(c.User) {
				seen[c.ReviewLine] = true
			}
		}
		if len(existing) < 100 {
			break
		}
	}
	var pending []ReviewLine
	for _, line := range lines {
		if line.Line <= 0 || line.Path == "" || line.Side != "RIGHT" || !strings.HasPrefix(line.Body, Marker("lint-line")) {
			return errors.New("invalid review line")
		}
		if !seen[line] {
			pending = append(pending, line)
			seen[line] = true
		}
	}
	var current struct {
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := get("", &current); err != nil {
		return err
	}
	if current.Head.SHA != pr.HeadSHA {
		return ErrStaleReview
	}
	if len(pending) == 0 {
		return nil
	}
	payload, err := json.Marshal(map[string]any{
		"commit_id": pr.HeadSHA, "event": "COMMENT", "body": "ci-kit lint · See the flagged lines below.", "comments": pending,
	})
	if err != nil {
		return err
	}
	// Do not blindly retry POST /reviews on transport errors: GitHub may have
	// already stored the review, so callers must re-read existing threads first.
	return doJSON(client, retryConfig{maxAttempts: 1}, http.MethodPost, endpoint+"/reviews", token, payload)
}
