package githubx

import (
	"errors"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/gitx"
)

var (
	repoRE   = regexp.MustCompile(`^[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$`)
	originRE = regexp.MustCompile(`^(?:git@github\.com:|https://github\.com/|ssh://git@github\.com/)(.+)$`)
)

func Repository(cwd, explicit string) (string, error) {
	repo := explicit
	if repo == "" {
		repo = os.Getenv("GITHUB_REPOSITORY")
	}
	if repo == "" {
		remote, _ := gitx.Run(cwd, "remote", "get-url", "origin")
		if parts := originRE.FindStringSubmatch(strings.TrimSpace(remote)); parts != nil {
			repo = strings.TrimSuffix(strings.TrimSuffix(parts[1], "/"), ".git")
		}
	}
	if !repoRE.MatchString(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") {
		if explicit != "" {
			return "", errors.New("use --repo OWNER/REPO for GitHub source links")
		}
		return "", nil
	}
	return repo, nil
}

func BlobURL(repo, sha, name string, line int) string {
	if repo == "" || path.Clean(name) != name || strings.HasPrefix(name, "../") {
		return ""
	}
	parts := strings.Split(name, "/")
	for j, part := range parts {
		parts[j] = url.QueryEscape(part)
		parts[j] = strings.ReplaceAll(parts[j], "+", "%20")
	}
	link := "https://github.com/" + repo + "/blob/" + sha + "/" + strings.Join(parts, "/")
	if line > 0 {
		link += "#L" + strconv.Itoa(line)
	}
	return link
}
