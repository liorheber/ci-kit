package cidoctor

import (
	"bytes"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"net/url"
	"regexp"
	"strings"
)

func (c *client) branchSHA(branch string) (string, error) {
	if !fs.ValidPath(branch) || branch == "." || strings.ContainsAny(branch, ":\\ \r\n\t") {
		return "", fmt.Errorf("invalid branch name")
	}
	var ref struct{ Object struct{ SHA string } }
	if err := c.api("GET", "/git/ref/heads/"+url.PathEscape(branch), nil, &ref); err != nil {
		return "", err
	}
	if ref.Object.SHA == "" {
		return "", fmt.Errorf("GitHub returned an empty branch SHA")
	}
	return ref.Object.SHA, nil
}

type pullRequest struct {
	URL string `json:"html_url"`
}

func (c *client) openFix(r Report, branch string) (string, error) {
	title := fmt.Sprintf("Fix CI failure in run %d", r.RunID)
	automatic := branch == ""
	var files []string
	if automatic {
		var err error
		files, err = gofmtFiles(r.Findings)
		if err != nil {
			return "", err
		}
		title = "Apply gofmt to files flagged by CI"
		branch = fmt.Sprintf("ci-kit/gofmt-%d", r.RunID)
	} else {
		head, err := c.branchSHA(branch)
		if err != nil {
			return "", err
		}
		var diff struct{ Status string }
		if err := c.api("GET", "/compare/"+r.SHA+"..."+head+"?per_page=1", nil, &diff); err != nil {
			return "", err
		}
		if diff.Status != "ahead" {
			return "", fmt.Errorf("fix branch must be ahead of the failed commit without diverging")
		}
	}

	owner, _, _ := strings.Cut(r.Repo, "/")
	q := url.Values{"state": {"open"}, "head": {owner + ":" + branch}, "base": {r.Branch}}
	var prs []pullRequest
	if err := c.api("GET", "/pulls?"+q.Encode(), nil, &prs); err != nil {
		return "", err
	}
	if len(prs) != 0 {
		if prs[0].URL == "" {
			return "", fmt.Errorf("missing existing pull request URL")
		}
		return prs[0].URL, nil
	}
	if automatic {
		if err := c.createFormatBranch(r.SHA, branch, files, title); err != nil {
			return "", err
		}
	}

	input := map[string]any{
		"title": title, "base": r.Branch, "head": branch, "draft": true,
		"body": fmt.Sprintf("Proposed fix for [workflow run %d](%s).\n\nReview the diff and verify the failed checks before merging.", r.RunID, r.URL),
	}
	var pr pullRequest
	if err := c.api("POST", "/pulls", input, &pr); err != nil {
		if automatic {
			return "", fmt.Errorf("created %s but could not open a draft PR: %w (review the branch and retry with --fix-branch %s)", branch, err, branch)
		}
		return "", fmt.Errorf("could not open draft PR from %q: %w", branch, err)
	}
	if pr.URL == "" {
		return "", fmt.Errorf("missing pull request URL")
	}
	return pr.URL, nil
}

const maxFormatFiles = 10

var goPath = regexp.MustCompile(`^([a-zA-Z0-9_][a-zA-Z0-9_.-]*/)*[a-zA-Z0-9_][a-zA-Z0-9_.-]*\.go$`)

func safeGoPath(path string) bool {
	return goPath.MatchString(path) && !strings.Contains("/"+path, "/vendor/")
}

func gofmtFiles(findings []Finding) ([]string, error) {
	var files []string
	seen := make(map[string]bool)
	for _, f := range findings {
		if f.Category != "gofmt" || len(f.Files) == 0 {
			return nil, fmt.Errorf("automatic fixes require explicit gofmt file paths for every failure")
		}
		for _, path := range f.Files {
			if !safeGoPath(path) {
				return nil, fmt.Errorf("unsafe path for automatic formatting")
			}
			if !seen[path] {
				files = append(files, path)
				seen[path] = true
			}
		}
	}
	if len(files) == 0 || len(files) > maxFormatFiles {
		return nil, fmt.Errorf("automatic formatting requires 1 to %d files", maxFormatFiles)
	}
	return files, nil
}

func (c *client) createFormatBranch(sha, branch string, files []string, title string) error {
	tree, err := c.sourceTree(sha)
	if err != nil {
		return err
	}
	var edits []map[string]string
	for _, path := range files {
		content, err := c.regularFile(tree, path)
		if err != nil {
			return err
		}
		// format.Source also accepts snippets. Require a complete Go file.
		if _, err := parser.ParseFile(token.NewFileSet(), path, content, parser.PackageClauseOnly); err != nil {
			return fmt.Errorf("%s has no valid Go package clause", path)
		}
		formatted, err := format.Source(content)
		if err != nil {
			return fmt.Errorf("cannot format %s at the failed commit", path)
		}
		if !bytes.Equal(formatted, content) {
			edits = append(edits, map[string]string{"path": path, "type": "blob", "mode": "100644", "content": string(formatted)})
		}
	}
	if len(edits) == 0 {
		return fmt.Errorf("reported files are already formatted at the failed commit")
	}

	newTree, err := c.createObject("/git/trees", map[string]any{"base_tree": tree.SHA, "tree": edits})
	if err != nil {
		return err
	}
	commit, err := c.createObject("/git/commits", map[string]any{"message": title, "parents": []string{sha}, "tree": newTree})
	if err != nil {
		return err
	}
	// Create only. Never move an existing ref, including on repeated calls.
	return c.api("POST", "/git/refs", map[string]string{"ref": "refs/heads/" + branch, "sha": commit}, nil)
}

func (c *client) createObject(path string, body any) (string, error) {
	var obj struct{ SHA string }
	if err := c.api("POST", path, body, &obj); err != nil {
		return "", err
	}
	if obj.SHA == "" {
		return "", fmt.Errorf("missing SHA from %s", path)
	}
	return obj.SHA, nil
}
