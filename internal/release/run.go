package release

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/review"
)

var versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

func (opt *Options) validate() error {
	if opt.Cwd == "" {
		opt.Cwd = "."
	}
	if opt.Audience == "" {
		opt.Audience = "developers"
	}
	switch {
	case !audienceValid(opt.Audience):
		return errors.New("--audience must be developers, customers or internal")
	case opt.PR < 0:
		return errors.New("--pr must be a positive number")
	case opt.PR != 0 && (opt.Head != "" || opt.Since != "" || opt.Draft):
		return errors.New("--pr selects its own range and cannot be combined with --since, --head or --draft")
	case opt.Labels && opt.PR == 0:
		return errors.New("--labels requires --pr")
	case opt.Draft && opt.Tag == "":
		return errors.New("--draft requires a new --tag, for example v1.2.0")
	case opt.Tag != "" && (!versionPattern.MatchString(opt.Tag) || !releaseTag.MatchString(opt.Tag) || len(opt.Tag) > 100 || strings.Contains(opt.Tag, "..") || strings.HasSuffix(opt.Tag, ".")):
		return errors.New("--tag must be a version such as v1.2.0 or v1.2.0-rc.1")
	}
	if err := opt.Review.Validate(); err != nil {
		return err
	}
	// Never choose a destination for writes based on an untrusted Git remote.
	if (opt.Draft || opt.Remember || opt.Labels) && opt.Repo == "" && os.Getenv("GITHUB_REPOSITORY") == "" {
		return errors.New("specify --repo OWNER/REPO for GitHub writes")
	}
	var err error
	opt.Repo, err = githubx.Repository(opt.Cwd, opt.Repo)
	return err
}

func Run(opt Options) (Report, error) {
	if err := opt.validate(); err != nil {
		return Report{}, err
	}
	r := Report{Command: "release", OK: true, Audience: opt.Audience, Tag: opt.Tag, Entries: []Entry{}, Actions: []string{}, Quality: Quality{Blockers: []Finding{}}}
	var api *remote
	var err error
	var title, body string
	if opt.PR > 0 || opt.Draft || opt.History || opt.Remember {
		api, err = newRemote(opt)
		if err != nil {
			return r, err
		}
	}
	if opt.PR > 0 {
		pr, err := api.pull(opt.PR)
		if err != nil {
			return r, err
		}
		if pr.HeadSHA == "" || pr.BaseSHA == "" {
			return r, errors.New("GitHub did not return both PR commits")
		}
		opt.Since, opt.Head, title, body = pr.BaseSHA, pr.HeadSHA, pr.Title, pr.Body
		if event := githubx.ReadPullRequest(); event != nil && event.Number == opt.PR && event.HeadSHA != "" && event.HeadSHA != opt.Head {
			return r, errors.New("the pull request changed since this event, rerun on its latest commit")
		}
	}
	r.Scope, r.Changes, err = collect(opt, title, body)
	if err != nil {
		return r, err
	}
	r.Scope.Repo, r.Scope.PR = opt.Repo, opt.PR
	if r.Changes == nil {
		r.Changes = []Change{}
	}
	if opt.PR > 0 && len(r.Changes) != 1 {
		return r, errors.New("expected one PR comparison")
	}
	var examples []string
	if opt.History || opt.Remember {
		r.Memory, err = loadMemory(api)
		if err != nil {
			return r, err
		}
		examples = r.Memory.apply(&r)
	}
	if err = applyEdits(&r, opt); err != nil {
		return r, err
	}
	if opt.Review.AI {
		var active []Change
		for _, c := range r.Changes {
			if c.Excluded == "" && !omit(c) {
				active = append(active, c)
			}
		}
		r.Analysis = analyzeWith(opt.Review, r.Audience, active, examples, review.Client(opt.Transport))
		if opt.Draft {
			r.requireVerifiedCopy()
		}
	}
	r.prepare()
	r.Review = r.reviewSteps()
	r.Notes = r.markdown()
	r.OK = !(opt.Check || opt.Draft) || r.Quality.Ready
	if opt.Labels {
		if err = api.labels(opt.PR, r.Scope.Head, r.Changes[0].Labels); err != nil {
			return r, err
		}
		r.Actions = append(r.Actions, "labels")
	}
	if opt.Remember {
		if err = r.save(api); err != nil {
			return r, r.writeError(err)
		}
		r.Actions = append(r.Actions, "memory")
	}
	if opt.Draft && r.Quality.Ready {
		r.DraftURL, err = api.draft(r.Tag, r.Scope.Head, r.Notes)
		if err != nil {
			return r, r.writeError(err)
		}
		r.Actions = append(r.Actions, "draft")
	}
	return r, nil
}

func (r Report) writeError(err error) error {
	if len(r.Actions) == 0 {
		return err
	}
	return fmt.Errorf("completed %s before failure: %w", strings.Join(r.Actions, ", "), err)
}

func applyEdits(r *Report, opt Options) error {
	for _, spec := range []struct {
		flag   string
		values []string
	}{{"--edit", opt.Edits}, {"--migration", opt.Migrations}} {
		seen := map[string]bool{}
		for _, arg := range spec.values {
			prefix, text, ok := strings.Cut(arg, "=")
			if !ok || len(prefix) < 7 || strings.TrimSpace(text) == "" || review.Sanitize(text) != text || strings.EqualFold(text, "none") {
				return fmt.Errorf("%s requires SHA=plain text, with at least 7 SHA digits and one safe line of at most 200 characters", spec.flag)
			}
			var match *Change
			for i := range r.Changes {
				c := &r.Changes[i]
				if strings.HasPrefix(c.SHA, prefix) {
					if match != nil {
						return fmt.Errorf("%s matches multiple commits, use a longer SHA", spec.flag)
					}
					match = c
				}
			}
			if spec.flag == "--migration" && missingMigration(text) {
				return errors.New("--migration requires verified instructions in place of the placeholder")
			}
			if match == nil || match.Excluded != "" || seen[match.SHA] {
				return fmt.Errorf("%s must select a unique active commit in this range", spec.flag)
			}
			seen[match.SHA] = true
			if spec.flag == "--edit" {
				match.Note, match.Source, match.originalEdit = text, "editor", text
			} else {
				match.Migration = text
				match.migrationEdited = true
			}
		}
	}
	return nil
}

// Unscored text can help an editor locally. A saved GitHub draft uses
// deterministic copy when no independent verification is available.
func (r *Report) requireVerifiedCopy() {
	if r.Analysis == nil {
		return
	}
	for sha, a := range r.Analysis.Results {
		if a.Note != "" && !high(a.Supported) {
			a.Note = ""
			a.Rejected = "draft requires independent support"
			r.Analysis.Results[sha] = a
		}
	}
}
