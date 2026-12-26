package cidoctor

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type gitTree struct {
	SHA  string
	Tree []struct {
		Path, Type, Mode, SHA string
		Size                  int
	}
}

// Resolve exact entries at the failed commit. The Contents API can follow
// symlinks, and log-derived paths must never select a different target.
func (c *client) sourceTree(sha string) (gitTree, error) {
	var parent struct{ Tree struct{ SHA string } }
	var tree gitTree
	if err := c.api("GET", "/git/commits/"+sha, nil, &parent); err != nil {
		return tree, err
	}
	if parent.Tree.SHA == "" {
		return tree, fmt.Errorf("missing base tree for the failed commit")
	}
	err := c.api("GET", "/git/trees/"+parent.Tree.SHA+"?recursive=1", nil, &tree)
	tree.SHA = parent.Tree.SHA
	return tree, err
}

func (c *client) regularFile(tree gitTree, path string) ([]byte, error) {
	for _, file := range tree.Tree {
		if file.Path != path {
			continue
		}
		if file.Type != "blob" || file.Mode != "100644" || file.SHA == "" || file.Size > 256<<10 {
			break
		}
		var blob struct{ Content []byte }
		if err := c.api("GET", "/git/blobs/"+file.SHA, nil, &blob); err != nil {
			return nil, err
		}
		if len(blob.Content) != file.Size {
			return nil, fmt.Errorf("unexpected blob size for %s", path)
		}
		return blob.Content, nil
	}
	return nil, fmt.Errorf("%s must be a regular source file up to 256 KiB at the failed commit", path)
}

var location = regexp.MustCompile(`^(?:\./)?((?:[a-zA-Z0-9_][a-zA-Z0-9_.-]*/)*[a-zA-Z0-9_][a-zA-Z0-9_.-]*\.(?:go|tsx?|jsx?|py|rs|java|cpp|c|cs))(?::|\()([1-9][0-9]{0,5})[:,)]`)

func sourceLocation(findings []Finding) (string, int) {
	for _, f := range findings[:min(6, len(findings))] {
		if f.Category != "build" && f.Category != "test" && f.Category != "lint" {
			continue
		}
		m := location.FindStringSubmatch(f.Evidence)
		if m == nil || has("/"+m[1], "/vendor/", "/node_modules/") || maskKeys(m[1]) != m[1] {
			continue
		}
		line, _ := strconv.Atoi(m[2])
		return m[1], line
	}
	return "", 0
}

func (c *client) snippet(r Report, run workflowRun) (string, []string) {
	const unavailable = "No eligible source excerpt available."
	path, line := sourceLocation(r.Findings)
	if path == "" || !strings.EqualFold(run.HeadRepo.FullName, r.Repo) || !commitSHA.MatchString(run.SHA) {
		return unavailable, nil
	}
	tree, err := c.sourceTree(run.SHA)
	if err != nil {
		return unavailable, nil
	}
	blob, err := c.regularFile(tree, path)
	if err != nil || !utf8.Valid(blob) || strings.Contains(string(blob), "\x00") || strings.Contains(string(blob), "PRIVATE KEY") {
		return unavailable, nil
	}
	lines := strings.Split(string(blob), "\n")
	if line > len(lines) {
		return unavailable, nil
	}
	excerpt := []string{path}
	for n := max(1, line-4); n <= min(line+4, len(lines)); n++ {
		text := maskKeys(lines[n-1])
		if c.token != "" {
			text = strings.ReplaceAll(text, c.token, "***")
		}
		excerpt = append(excerpt, fmt.Sprintf("%d %s", n, clean(text)))
	}
	return fmt.Sprintf("%s:%d", path, line), excerpt
}
