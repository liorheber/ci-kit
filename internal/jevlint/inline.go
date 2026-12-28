package jevlint

import (
	"strings"

	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/rich"
)

// Only findings backed by an added line can start a review thread.
func splitReview(findings []Finding, diffs []diffparse.FileDiff) ([]githubx.ReviewLine, []Finding) {
	type location struct {
		file string
		line int
	}
	added := map[location]bool{}
	for _, file := range diffs {
		for _, hunk := range file.Hunks {
			for _, l := range hunk.Lines {
				if l.Kind == diffparse.KindAdd && l.NewLine > 0 {
					added[location{file.Path, l.NewLine}] = true
				}
			}
		}
	}
	var lines []githubx.ReviewLine
	var rest []Finding
	indices := map[location]int{}
	// Bound notification volume and give errors first claim on the batch.
	for _, warning := range []bool{false, true} {
		for _, f := range findings {
			if (f.Severity == "warning") != warning {
				continue
			}
			at := location{f.File, f.Line}
			i, exists := indices[at]
			if !added[at] || f.File == "" || f.Kind == "decision" || (!exists && len(lines) >= 20) {
				rest = append(rest, f)
				continue
			}
			if !exists {
				i = len(lines)
				indices[at] = i
				lines = append(lines, githubx.ReviewLine{Path: f.File, Line: f.Line, Side: "RIGHT", Body: githubx.Marker("lint-line")})
			}
			// The review thread supplies the location. Never include matched source.
			original := f
			f.File = ""
			action := strings.TrimSpace(commentAction(f, false)) + " · " + commentCode(f.RuleID)
			if len(lines[i].Body)+len(action) > 12000 {
				rest = append(rest, original)
				continue
			}
			lines[i].Body += "\n\n" + action
		}
	}
	return lines, rest
}

func postLint(r Report, diffs []diffparse.FileDiff, token, block string) string {
	token = githubx.Token(token)
	if token == "" {
		return "skipped (missing token)"
	}
	pr := githubx.ReadPullRequest()
	if pr == nil || pr.Number <= 0 {
		return "skipped (no pull request context)"
	}
	body := reviewBody(r, diffs, pr, token, githubx.PostReview)
	if body == "" {
		return "skipped (stale head)"
	}
	return githubx.CommentWithReport("jev-lint", rich.Insert(body, block), token, githubx.ReportArtifact{
		Head: r.Head, Name: "ci-kit-lint", Label: "View rule coverage",
		Render: func() string { return Markdown(r) },
	})
}

func reviewBody(r Report, diffs []diffparse.FileDiff, pr *githubx.PullRequest, token string, post func(*githubx.PullRequest, string, []githubx.ReviewLine) error) string {
	lines, rest := splitReview(r.Findings, diffs)
	if len(lines) == 0 {
		return commentMarkdown(r, 0)
	}
	if pr.HeadSHA == "" || r.Head != pr.HeadSHA {
		return commentMarkdown(r, 0)
	}
	switch err := post(pr, token, lines); err {
	case githubx.ErrStaleReview:
		return ""
	case nil:
		r.Findings = rest
		return commentMarkdown(r, len(lines))
	default:
		// Preserve the findings if GitHub cannot attach the review.
		return commentMarkdown(r, 0)
	}
}
