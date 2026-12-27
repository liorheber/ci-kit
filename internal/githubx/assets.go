package githubx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"time"
)

const reportBranch = "ci-kit-reports"

var objectID = regexp.MustCompile("^[a-f0-9]{40}$")
var reportName = regexp.MustCompile("^[a-z-]{1,32}$")

// PublishReport is opt-in. The comment still carries the measurements if
// GitHub cannot publish a preview. Never expose tokens in image URLs.
func PublishReport(token, head, name, light, dark string) string {
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return publishReport(client, defaultAPIBaseURL, Token(token), ReadPullRequest(), head, name, light, dark)
}

func publishReport(client *http.Client, base, token string, pr *PullRequest, head, name, light, dark string) string {
	if server := os.Getenv("GITHUB_SERVER_URL"); server != "" && server != "https://github.com" {
		return ""
	}
	if pr == nil || pr.Number <= 0 || token == "" || !objectID.MatchString(head) || head != pr.HeadSHA ||
		!repoRE.MatchString(pr.HeadRepo) || pr.HeadRepo != pr.Owner+"/"+pr.Repo || pr.Repo == "." || pr.Repo == ".." ||
		pr.Author == "dependabot[bot]" || os.Getenv("GITHUB_ACTOR") == "dependabot[bot]" ||
		os.Getenv("GITHUB_EVENT_NAME") != "pull_request" || !reportName.MatchString(name) ||
		len(light)+len(dark) > 7<<20 || !currentHead(client, base, pr, token) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 24*time.Second)
	defer cancel()
	type data map[string]any
	type object struct{ SHA string }
	call := func(method, route string, body data, out any) int {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, base+"/repos/"+pr.HeadRepo+"/git/"+route, bytes.NewReader(raw))
		if err != nil {
			return 0
		}
		auth(req, token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Report images unavailable (%s git/%s request failed). Using Markdown.\n", method, route)
			return 0
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && out != nil {
			if json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out) != nil {
				fmt.Fprintf(os.Stderr, "Report images unavailable (invalid %s git/%s response). Using Markdown.\n", method, route)
				return 0
			}
		}
		// A missing branch and competing writers are handled by the caller.
		if resp.StatusCode >= 300 && !(method == "GET" && route == "ref/heads/"+reportBranch && resp.StatusCode == 404) &&
			resp.StatusCode != 409 && resp.StatusCode != 422 {
			fmt.Fprintf(os.Stderr, "Report images unavailable (%s git/%s returned HTTP %d). Using Markdown.\n", method, route, resp.StatusCode)
		}
		return resp.StatusCode
	}
	dir := fmt.Sprintf("pr/%d/", pr.Number)
	root := func(sha string) string { return "https://github.com/" + pr.HeadRepo + "/raw/" + sha + "/" + dir }
	files := []data{
		{"path": dir + name + ".light.svg", "mode": "100644", "type": "blob", "content": light},
		{"path": dir + name + ".dark.svg", "mode": "100644", "type": "blob", "content": dark},
	}
	// Several checks can finish at once. Replay on the new tip after a
	// non-fast-forward, preserving other reports. Never force-update a ref.
	for attempt := 0; attempt < 3; attempt++ {
		// "tree" is an object on a commit but an array on a tree response.
		// Decode only the fields needed for each endpoint.
		var tip struct{ Object object }
		var previous struct{ Tree object }
		var tree, commit object
		parents := []string{}
		payload := data{"tree": files}
		switch call("GET", "ref/heads/"+reportBranch, nil, &tip) {
		case 404:
		case 200:
			parent := tip.Object.SHA
			if !objectID.MatchString(parent) || call("GET", "commits/"+parent, nil, &previous) != 200 || !objectID.MatchString(previous.Tree.SHA) {
				return ""
			}
			parents = append(parents, parent)
			payload["base_tree"] = previous.Tree.SHA
		default:
			return ""
		}
		if call("POST", "trees", payload, &tree) != 201 || !objectID.MatchString(tree.SHA) {
			return ""
		}
		if tree.SHA == previous.Tree.SHA {
			return root(tip.Object.SHA)
		}
		if call("POST", "commits", data{"message": fmt.Sprintf("ci-kit %s for PR #%d at %.8s", name, pr.Number, head), "tree": tree.SHA, "parents": parents}, &commit) != 201 || !objectID.MatchString(commit.SHA) {
			return ""
		}
		var status int
		if len(parents) == 0 {
			status = call("POST", "refs", data{"ref": "refs/heads/" + reportBranch, "sha": commit.SHA}, nil)
		} else {
			status = call("PATCH", "refs/heads/"+reportBranch, data{"sha": commit.SHA, "force": false}, nil)
		}
		if status == 200 || status == 201 {
			return root(commit.SHA)
		}
		if status != 409 && status != 422 {
			break
		}
	}
	return ""
}
