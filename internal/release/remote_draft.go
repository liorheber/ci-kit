package release

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9-]+(\.[a-zA-Z0-9-]+)*)?$`)

type remoteRelease struct {
	ID                int64
	Tag               string `json:"tag_name"`
	Target            string `json:"target_commitish"`
	Name, Body        string
	URL               string `json:"html_url"`
	Draft, Prerelease bool
}

// GitHub's by-tag endpoint does not return drafts. Look through bounded
// pages with push access and fail closed if we cannot rule out duplicates.
func (r *remote) findRelease(tag string) (*remoteRelease, error) {
	var match *remoteRelease
	for page := 1; ; page++ {
		var releases []remoteRelease
		if err := r.api("GET", fmt.Sprintf("/releases?per_page=25&page=%d", page), nil, &releases); err != nil {
			return nil, err
		}
		if releases == nil {
			return nil, errors.New("invalid GitHub releases list")
		}
		if page > 20 && len(releases) != 0 {
			return nil, errors.New("cannot safely inspect more than 500 releases for a matching draft")
		}
		for i, rel := range releases {
			if rel.Tag != tag {
				continue
			}
			if !rel.Draft {
				return nil, errors.New("release already published. Choose a new --tag")
			}
			if match != nil {
				return nil, errors.New("multiple drafts match --tag. Resolve the duplicate on GitHub")
			}
			match = &releases[i]
		}
		if len(releases) < 25 {
			return match, nil
		}
	}
}

func (r *remote) checkTag(tag, head string) error {
	var ref struct{ Object struct{ Type, SHA string } }
	err := r.api("GET", "/git/ref/tags/"+tag, nil, &ref)
	if remoteStatus(err, 404) {
		return nil
	}
	if err != nil {
		return err
	}
	if ref.Object.Type == "tag" && remoteSHA.MatchString(ref.Object.SHA) {
		var annotated struct{ Object struct{ Type, SHA string } }
		if err := r.api("GET", "/git/tags/"+ref.Object.SHA, nil, &annotated); err != nil {
			return err
		}
		ref = annotated
	}
	if ref.Object.Type != "commit" || ref.Object.SHA != head {
		return errors.New("existing tag does not point to the reviewed commit. Choose a new --tag")
	}
	return nil
}

func markedBody(tag, sha, body string) string {
	text := strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	digest := sha256.Sum256([]byte(tag + "\n" + sha + "\n" + text))
	return fmt.Sprintf("%s\n\n<!-- ci-kit:release:%x -->", text, digest)
}

func (rel remoteRelease) owned() bool {
	body := strings.ReplaceAll(rel.Body, "\r\n", "\n")
	note, _, found := strings.Cut(body, "\n\n<!-- ci-kit:release:")
	return found && rel.Draft && rel.ID > 0 && remoteSHA.MatchString(rel.Target) && rel.Name == rel.Tag && markedBody(rel.Tag, rel.Target, note) == body
}

func (r *remote) draft(tag, head, body string) (string, error) {
	if len(tag) > 100 || !releaseTag.MatchString(tag) || !remoteSHA.MatchString(head) {
		return "", errors.New("draft requires a version tag such as v1.2.3 and a full commit SHA")
	}
	if strings.TrimSpace(body) == "" || len(body) > 120000 || strings.Contains(body, "<!-- ci-kit:release:") {
		return "", errors.New("expected nonempty release notes under 120 KB without reserved ci-kit markers")
	}
	old, err := r.findRelease(tag)
	if err != nil {
		return "", err
	}
	if err = r.checkTag(tag, head); err != nil {
		return "", err
	}
	marked := markedBody(tag, head, body)
	var result remoteRelease
	if old == nil {
		// A local branch may contain unpublished commits. Do not associate
		// its notes with a release in a repository missing the reviewed SHA.
		var commit struct{ SHA string }
		if err = r.api("GET", "/git/commits/"+head, nil, &commit); err != nil {
			return "", err
		}
		if commit.SHA != head {
			return "", errors.New("draft target must be a commit in the selected repository")
		}
		fields := map[string]any{"tag_name": tag, "name": tag, "target_commitish": head, "draft": true, "prerelease": strings.Contains(tag, "-"), "body": marked}
		err = r.api("POST", "/releases", fields, &result)
	} else {
		if !old.owned() {
			return "", errors.New("draft was edited or belongs to another author. Review it on GitHub before replacing it")
		}
		if old.Target != head {
			var cmp struct{ Status string }
			if err := r.api("GET", "/compare/"+old.Target+"..."+head+"?per_page=1", nil, &cmp); err != nil {
				return "", err
			}
			if cmp.Status != "ahead" {
				return "", errors.New("refusing to move an existing draft backwards or to unrelated history")
			}
		}
		path := fmt.Sprintf("/releases/%d", old.ID)
		var latest remoteRelease
		if err = r.api("GET", path, nil, &latest); err != nil {
			return "", err
		}
		if latest != *old {
			return "", errors.New("draft changed during review. Run release again")
		}
		if strings.ReplaceAll(old.Body, "\r\n", "\n") == marked {
			result = latest
		} else {
			// Never change publication state, title, prerelease flag or existing assets.
			err = r.api("PATCH", path, map[string]string{"target_commitish": head, "body": marked}, &result)
		}
	}
	if err != nil {
		return "", err
	}
	if !result.owned() || result.Tag != tag || result.Target != head || strings.ReplaceAll(result.Body, "\r\n", "\n") != marked ||
		!strings.HasPrefix(strings.ToLower(result.URL), "https://github.com/"+strings.ToLower(r.repo)+"/releases/") || strings.ContainsAny(result.URL, "\n\r\t ") {
		return "", errors.New("could not confirm saved GitHub draft. Check Releases before retrying")
	}
	return result.URL, nil
}
