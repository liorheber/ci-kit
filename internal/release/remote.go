package release

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/liorheber/ci-kit/internal/githubx"
)

var (
	remoteRepo = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)
	remoteSHA  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

type remote struct {
	repo, token string
	client      *http.Client
}

func newRemote(opt Options) (*remote, error) {
	_, name, _ := strings.Cut(opt.Repo, "/")
	if !remoteRepo.MatchString(opt.Repo) || name == "." || name == ".." {
		return nil, errors.New("use --repo OWNER/REPO for GitHub release operations")
	}
	token := githubx.Token(opt.Token)
	if token == "" && (opt.Labels || opt.Draft || opt.Remember || opt.History) {
		return nil, errors.New("set GITHUB_TOKEN or GH_TOKEN for release history, labels and drafts")
	}
	return &remote{repo: opt.Repo, token: token, client: &http.Client{
		Transport: opt.Transport, Timeout: 25 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

type remoteFailure struct {
	method, path string
	code         int
}

func (e *remoteFailure) Error() string {
	return fmt.Sprintf("GitHub %s %s returned HTTP %d. Check the repository, token permissions and rate limits", e.method, e.path, e.code)
}

func remoteStatus(err error, code int) bool {
	var e *remoteFailure
	return errors.As(err, &e) && e.code == code
}

// Pin the host and never echo response bodies, request headers or URL errors.
func (r *remote) api(method, path string, input, output any) error {
	var body io.Reader
	if method != "GET" && r.token == "" {
		return errors.New("GitHub writes require GITHUB_TOKEN or GH_TOKEN")
	}
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "https://api.github.com/repos/"+r.repo+path, body)
	if err != nil {
		return errors.New("invalid release API request")
	}
	req.Header.Set("User-Agent", "ci-kit")
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub %s %s failed. Check connectivity and retry", method, path)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return &remoteFailure{method, path, res.StatusCode}
	}
	if output == nil {
		return nil
	}
	const limit = 5 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, output) != nil {
		return fmt.Errorf("invalid or oversized GitHub response at %s", path)
	}
	return nil
}

func (r *remote) pull(number int) (githubx.PullRequest, error) {
	var raw struct {
		Number      int
		Title, Body string
		Base, Head  struct{ SHA, Ref string }
		Labels      []struct{ Name string }
		User        struct{ Login string }
	}
	var p githubx.PullRequest
	if number < 1 {
		return p, errors.New("expected a positive pull request number")
	}
	if err := r.api("GET", fmt.Sprintf("/pulls/%d", number), nil, &raw); err != nil {
		return p, err
	}
	if raw.Number != number || !remoteSHA.MatchString(raw.Head.SHA) || !remoteSHA.MatchString(raw.Base.SHA) {
		return p, errors.New("missing pull request number, base or head SHA")
	}
	p.Owner, p.Repo, _ = strings.Cut(r.repo, "/")
	p.Number, p.Title, p.Body, p.Author = number, raw.Title, raw.Body, raw.User.Login
	p.BaseSHA, p.BaseRef, p.HeadSHA, p.HeadRef = raw.Base.SHA, raw.Base.Ref, raw.Head.SHA, raw.Head.Ref
	for _, l := range raw.Labels {
		p.Labels = append(p.Labels, l.Name)
	}
	return p, nil
}

// Only manage this finite vocabulary. Other labels, including other release:
// labels maintained by a team, must survive every reconciliation.
var labelColors = map[string]string{
	"release:feature": "0E8A16", "release:fix": "1D76DB", "release:change": "5319E7",
	"release:internal": "D4C5F9", "release:docs": "0075CA", "release:breaking-change": "B60205",
	"release:migration-required": "D93F0B", "release:user-facing": "C2E0C6",
	"release:flagged": "FBCA04", "release:deprecated": "E99695", "release:review": "FBCA04",
}

func (r *remote) ensureLabel(name string) error {
	path := "/labels/" + url.PathEscape(name)
	if err := r.api("GET", path, nil, nil); !remoteStatus(err, 404) {
		return err
	}
	err := r.api("POST", "/labels", map[string]string{"name": name, "color": labelColors[name]}, nil)
	// A concurrent workflow may have created this label. Check before proceeding.
	if remoteStatus(err, 422) {
		return r.api("GET", path, nil, nil)
	}
	return err
}

func (r *remote) labels(number int, head string, wanted []string) error {
	want := map[string]bool{}
	for _, name := range wanted {
		if labelColors[name] == "" {
			return fmt.Errorf("unsupported release label %q", name)
		}
		want[name] = true
	}
	pr, err := r.pull(number)
	if err != nil {
		return err
	}
	if pr.HeadSHA != head {
		return errors.New("pull request changed before labeling. Run release again")
	}
	path := fmt.Sprintf("/issues/%d/labels", number)
	have := map[string]bool{}
	for _, name := range pr.Labels {
		have[strings.ToLower(name)] = true
	}
	var add []string
	for _, name := range wanted {
		if have[name] {
			continue
		}
		if err := r.ensureLabel(name); err != nil {
			return err
		}
		add = append(add, name)
		have[name] = true
	}
	if len(add) > 0 {
		// The repository label lookups may have taken time. Recheck the source.
		latest, err := r.pull(number)
		if err != nil {
			return err
		}
		if latest.HeadSHA != head {
			return errors.New("pull request changed before labeling. Run release again")
		}
		if err := r.api("POST", path, map[string][]string{"labels": add}, nil); err != nil {
			return err
		}
	}
	for _, name := range pr.Labels {
		if labelColors[name] == "" || want[name] {
			continue
		}
		if err := r.api("DELETE", path+"/"+url.PathEscape(name), nil, nil); err != nil {
			return err
		}
	}
	return nil
}
