package release

import (
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/liorheber/ci-kit/internal/changefacts"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/review"
)

var (
	mergedTitle       = regexp.MustCompile(`^Merge pull request #([1-9][0-9]{0,8}) from \S+$`)
	squashSuffix      = regexp.MustCompile(`\s+\(#([1-9][0-9]{0,8})\)$`)
	conventionalTitle = regexp.MustCompile(`(?i)^([a-z]+)(?:\([^)]+\))?(!)?:\s+(.+)$`)
	actionManifest    = regexp.MustCompile(`^actions/([A-Za-z0-9][A-Za-z0-9_-]{0,63})/action\.ya?ml$`)
	trailerKey        = regexp.MustCompile(`(?i)^(?:[a-z][a-z0-9-]*|breaking change)$`)
)

func parseMessage(r revision, pr int) Change {
	ch := Change{SHA: r.sha, PR: pr, Kind: "change", Files: []string{}, Evidence: []Evidence{}, Labels: []string{}}
	title := strings.TrimSpace(r.title)
	if m := mergedTitle.FindStringSubmatch(title); m != nil && pr == 0 {
		ch.PR, _ = strconv.Atoi(m[1])
		if subject, _, _ := strings.Cut(strings.TrimSpace(r.body), "\n"); subject != "" {
			title = subject
		}
	} else if m := squashSuffix.FindStringSubmatch(title); m != nil && (pr == 0 || m[1] == strconv.Itoa(pr)) {
		ch.PR, _ = strconv.Atoi(m[1])
		title = strings.TrimSuffix(title, m[0])
	}
	if m := conventionalTitle.FindStringSubmatch(title); m != nil {
		ch.Breaking = m[2] == "!"
		switch strings.ToLower(m[1]) {
		case "feat", "feature":
			ch.Kind = "feature"
		case "fix", "bugfix", "hotfix":
			ch.Kind = "fix"
		case "test", "tests", "chore", "ci", "build", "style", "refactor":
			ch.Kind = "internal"
		case "docs", "doc":
			ch.Kind = "docs"
		}
		title = m[3]
	}
	ch.Title = review.Sanitize(title)
	if ch.Title == "" {
		ch.Title = "Change " + short(r.sha)
	}
	// Parse only a contiguous trailer block at the end. A prose example in
	// the middle of a pull request must never silence a note or clear a gate.
	lines := strings.Split(strings.TrimSpace(r.body), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		key, val, ok := strings.Cut(lines[i], ":")
		if !ok || !trailerKey.MatchString(key) {
			break
		}
		// Keep the compatibility signal even if the explanation contains
		// sensitive content or is too long to quote.
		if strings.EqualFold(key, "breaking change") || strings.EqualFold(key, "breaking-change") {
			ch.Breaking = true
			continue
		}
		val = review.Sanitize(val)
		if val == "" || strings.HasSuffix(val, "…") {
			continue
		}
		switch strings.ToLower(key) {
		case "release-note":
			ch.Note, ch.Source = val, "trailer"
		case "migration":
			ch.Migration = val
		case "release-group":
			ch.Group = val
		case "feature-flag":
			ch.Flag = val
		case "deprecation":
			ch.Deprecated = val
		}
	}
	return ch
}

func isDocumentation(p string) bool {
	p = strings.ToLower(p)
	switch path.Ext(p) {
	case ".md", ".mdx", ".rst", ".adoc":
		return true
	}
	return strings.HasPrefix(p, "docs/") || path.Base(p) == "readme"
}

func isInternal(p string) bool {
	p = strings.ToLower(p)
	for _, dir := range []string{"test", "tests", "__tests__", "testdata", ".github", "fixtures", "vendor", "node_modules"} {
		if strings.Contains("/"+p, "/"+dir+"/") {
			return true
		}
	}
	name := path.Base(p)
	return strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py") ||
		strings.Contains(name, ".spec.") || strings.Contains(name, ".test.") || name == "go.sum" || strings.HasSuffix(name, ".lock") || strings.HasSuffix(name, "-lock.json")
}

// Walk file boundaries in the same order as the raw diff. This keeps paths
// with spaces and binary changes aligned, even without a unified hunk.
func detect(ch *Change, r revision, files []fileEdit, patch, cwd string, preview bool, manifests *changefacts.Manifests) {
	var signals signalSet
	var paragraph docProposal
	var subject map[string]bool
	if preview && !ch.Truncated && !omit(*ch) {
		text := ch.Note
		if text == "" {
			text = ch.Title
		}
		subject = topics(text)
	}
	var first, doc, other Evidence
	var actions []Evidence
	onlyDocs, onlyInternal := true, true
	for _, f := range files {
		part := patch
		if i := strings.Index(patch, "\ndiff --git "); i >= 0 {
			part, patch = patch[:i], patch[i+1:]
		} else {
			patch = ""
		}
		p := f.path
		if review.Sanitize(p) != p || strings.ToValidUTF8(p, "") != p {
			ch.Truncated = true
			continue
		}
		ch.Files = append(ch.Files, p)
		docs, internal := isDocumentation(p), isInternal(p)
		checkDoc := subject != nil && docs && !internal && publicDoc(p)
		if !docs {
			onlyDocs = false
		}
		if !docs && !internal {
			onlyInternal = false
		}
		file := Evidence{Path: p, SHA: r.sha, Detail: "Changed file"}
		if strings.HasPrefix(f.after, "000000") {
			file.SHA = r.parent
			file.Detail = "Removed file"
		}
		if strings.Count(part, "\n") > 24000 {
			ch.Truncated = true
			part = ""
		}
		var removedLine int
		parsed := diffparse.ParseUnified(part)
		if len(parsed) > 0 {
			if !docs && !internal && !ch.Truncated {
				before, after := r.parent, r.sha
				if strings.HasPrefix(f.before, "000000") {
					before = ""
				}
				if strings.HasPrefix(f.after, "000000") {
					after = ""
				}
				ch.facts = append(ch.facts, manifests.Read(cwd, p, before, after)...)
				for _, fact := range changefacts.Diff(p, r.parent, r.sha, parsed[0].Hunks) {
					if fact.Kind != "export" {
						ch.facts = append(ch.facts, fact)
					}
				}
			}
			for _, h := range parsed[0].Hunks {
				if preview && len(ch.preview) < maxPreviewPoints {
					if point, ok := actionFallback(p, r.sha, h); ok {
						ch.preview = append(ch.preview, point)
					}
				}
				for _, line := range h.Lines {
					if checkDoc && line.Kind == diffparse.KindAdd {
						paragraph.consider(subject, Evidence{Path: p, SHA: r.sha, Line: line.NewLine}, strings.TrimSuffix(line.Text, "\r"))
					}
					if line.Kind == diffparse.KindDel && removedLine == 0 {
						removedLine = line.OldLine
					}
					if line.Kind == diffparse.KindAdd && file.Line == 0 {
						file.Line = line.NewLine
						if docs {
							ch.Documented = true
						}
					}
					if docs || internal || len(line.Text) > 1024 || line.Kind == diffparse.KindContext {
						continue
					}
					signals.scan(p, r, line)
				}
			}
		}
		if file.Line == 0 && removedLine > 0 {
			file.Line, file.SHA = removedLine, r.parent
		}
		if file.Line == 1 && strings.HasPrefix(f.before, "000000") {
			if m := actionManifest.FindStringSubmatch(p); m != nil && review.Sanitize(m[1]) == m[1] {
				file.Detail = "New GitHub Action: " + m[1]
				if len(actions) < 8 {
					actions = append(actions, file)
				} else {
					ch.Truncated = true
				}
			}
		}
		switch {
		case docs && doc.Path == "" && file.Line > 0 && file.SHA == r.sha:
			file.Detail = "Documentation updated"
			doc = file
		case !docs && !internal && first.Path == "":
			first = file
		case other.Path == "":
			other = file
		}
	}
	signals.finish(ch)
	ch.facts = changefacts.Select(changefacts.Reconcile(ch.facts), 8)
	if preview && !ch.Truncated {
		if !onlyDocs && !onlyInternal && paragraph.standalone(cwd) {
			ch.proposal = &paragraph
		}
		ch.preview = append(ch.preview, signals.newOptions(cwd, maxPreviewPoints-len(ch.preview))...)
	}
	if !ch.Truncated {
		if onlyDocs {
			ch.Kind = "docs"
		} else if onlyInternal {
			ch.Kind = "internal"
		}
	}
	if (ch.Breaking || ch.Deprecated != "" || ch.Flag != "" || ch.Note != "" && ch.Note != "none") && (ch.Kind == "internal" || ch.Kind == "docs") {
		ch.Kind = "change"
	}
	if len(actions) > 0 {
		ch.Evidence = append(ch.Evidence, actions...)
		if ch.Kind == "change" || ch.Kind == "internal" {
			ch.Kind = "feature"
		}
	}
	if len(ch.Evidence) == 0 {
		switch {
		case first.Path != "":
			ch.Evidence = append(ch.Evidence, first)
		case doc.Path == "" && other.Path != "":
			ch.Evidence = append(ch.Evidence, other)
		}
	}
	if doc.Path != "" {
		ch.Evidence = append(ch.Evidence, doc)
	}
}
