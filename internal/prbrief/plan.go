package prbrief

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/liorheber/ci-kit/internal/changefacts"
	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/imports"
)

type ReviewItem struct {
	Path        string          `json:"path"`
	Status      gitx.FileStatus `json:"status"`
	Line        int             `json:"line,omitempty"`
	Side        string          `json:"side"`
	URL         string          `json:"url,omitempty"`
	Reason      string          `json:"reason"`
	Check       string          `json:"check"`
	Callers     []Reference     `json:"callers"`
	Tests       []Reference     `json:"tests"`
	TestStatus  string          `json:"test_status,omitempty"`
	Command     string          `json:"command,omitempty"`
	Functions   []string        `json:"functions,omitempty"`
	TestCommand string          `json:"test_command,omitempty"`
	priority    int
	example     *goExample
	method      string
	surface     string
	prOutput    bool
	indirect    bool
	question    string
	Added       int        `json:"lines_added"`
	Removed     int        `json:"lines_removed"`
	NearbyTest  *Reference `json:"nearby_test,omitempty"`
}

// A complete return statement with one numeric operand keeps URLs, flags,
// function calls and ordinary string concatenation out of calculation checks.
const (
	number   = `-?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)`
	operand  = `(?:[a-zA-Z_][a-zA-Z0-9_]*|` + number + `)`
	operator = `\s*[-+*/%]\s*`
)

var (
	safePath   = regexp.MustCompile(`^[a-zA-Z0-9_./-]+$`)
	arithmetic = regexp.MustCompile(`^\s*return\s+(?:` + operand + operator + number + `|` + number + operator + operand + `)\s*;?\s*$`)
	dropSQL    = regexp.MustCompile(`(?i)\b(drop\s+(table|column|database|schema)|truncate\s+table)\b`)
	commentCI  = regexp.MustCompile(`(^|\s)--comment(?:\s|$|=(?:true|1|["']?\$))|^\s*comment:\s*(?:true|\$\{\{)`)
	writeCI    = regexp.MustCompile(`^\s*[a-zA-Z-]+:\s+write(-all)?\s*(?:#.*)?$`)
)

func buildPlan(cwd, repo, base, head string, files []gitx.ChangedFile, index *impactIndex, b *Brief) error {
	var manifests changefacts.Manifests
	b.ScanLimited = index.limited
	if len(files) == 0 {
		return nil
	}
	raw, err := gitx.Run(cwd, "-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", "-M", "-U0", base, head, "--")
	if err != nil {
		return err
	}
	diffs := map[string][]diffparse.Hunk{}
	for _, d := range diffparse.ParseUnified(raw) {
		diffs[d.Path] = d.Hunks
	}
	// A Go test in the same directory can exercise multiple files. Offer
	// it as a lead without upgrading a missing match to verified coverage.
	goTests := map[string]*Reference{}
	for _, f := range files {
		if f.Status == gitx.StatusDeleted || !strings.HasSuffix(f.Path, "_test.go") || ignored(f.Path) {
			continue
		}
		dir := path.Dir(f.Path)
		if goTests[dir] == nil {
			goTests[dir] = &Reference{Path: f.Path, URL: githubx.BlobURL(repo, head, f.Path, 0), Status: f.Status, Kind: "directory"}
		}
	}
	for _, f := range files {
		if isTest(f.Path) || imports.IsStoryFile(f.Path) {
			continue
		}
		item := ReviewItem{Path: f.Path, Status: f.Status, Side: "head", Callers: []Reference{}, Tests: []Reference{}}
		for _, h := range diffs[f.Path] {
			for _, line := range h.Lines {
				switch line.Kind {
				case diffparse.KindAdd:
					item.Added++
				case diffparse.KindDel:
					item.Removed++
				}
			}
		}
		if !ignored(f.Path) {
			before, after := base, head
			if f.Status == gitx.StatusAdded {
				before = ""
			}
			if f.Status == gitx.StatusDeleted {
				after = ""
			}
			facts := changefacts.Diff(f.Path, base, head, diffs[f.Path])
			facts = append(facts, manifests.Read(cwd, f.Path, before, after)...)
			for _, fact := range facts {
				if fact.SHA == base && f.OldPath != "" {
					fact.Path = f.OldPath
				}
				fact.URL = githubx.BlobURL(repo, fact.SHA, fact.Path, fact.Line)
				if fact.Kind == "dependency" {
					b.Dependencies = append(b.Dependencies, fact)
				} else {
					b.Changes = append(b.Changes, fact)
				}
			}
		}
		item.focus(diffs[f.Path])
		index.goFacts.enrich(&item, diffs[f.Path], repo, head)
		sha, name := head, f.Path
		if item.Side == "base" {
			sha = base
			if f.OldPath != "" {
				name = f.OldPath
			}
		}
		item.URL = githubx.BlobURL(repo, sha, name, item.Line)
		for _, ref := range index.refs[f.Path] {
			refSHA := head
			if ref.Status == gitx.StatusDeleted {
				refSHA = base
			}
			if ref.Kind == "package" {
				index.goFacts.linkUse(&ref, item, index.packages)
			}
			ref.URL = githubx.BlobURL(repo, refSHA, ref.Path, ref.Line)
			if isTest(ref.Path) {
				item.Tests = append(item.Tests, ref)
			} else {
				item.Callers = append(item.Callers, ref)
			}
		}
		if imports.IsCodeFile(f.Path) && f.Status != gitx.StatusDeleted && !ignored(f.Path) {
			item.assessTests(index.limited)
			if item.TestStatus == "no_match" && path.Ext(f.Path) == ".go" {
				item.NearbyTest = goTests[path.Dir(f.Path)]
			}
			if item.TestStatus != "changed" && item.TestStatus != "unknown" {
				b.TestGaps++
				item.priority++
			}
		}
		if item.Command != "" && item.example != nil {
			item.TestCommand = item.Command + " -run '^" + item.example.Name + "$'"
		}
		b.ReviewPlan = append(b.ReviewPlan, item)
	}
	b.Changes = changefacts.Reconcile(b.Changes)
	changefacts.Rank(b.Dependencies)
	for _, facts := range []*[]changefacts.Fact{&b.Changes, &b.Dependencies} {
		if len(*facts) > 100 {
			*facts = (*facts)[:100]
			b.ChangesLimited = true
		}
	}
	b.ChangesLimited = b.ChangesLimited || manifests.Limited
	sort.Slice(b.ReviewPlan, func(a, c int) bool {
		x, y := b.ReviewPlan[a], b.ReviewPlan[c]
		if x.priority != y.priority {
			return x.priority > y.priority
		}
		if len(x.Callers) != len(y.Callers) {
			return len(x.Callers) > len(y.Callers)
		}
		return x.Path < y.Path
	})
	return nil
}

func (r Reference) testStatus() string {
	switch r.Status {
	case gitx.StatusDeleted:
		return "removed"
	case "unchanged":
		return "unchanged"
	default:
		return "changed"
	}
}

func (item *ReviewItem) assessTests(limited bool) {
	item.TestStatus = "no_match"
	if limited {
		item.TestStatus = "unknown"
	}
	for _, test := range item.Tests {
		status := test.testStatus()
		if status == "changed" {
			item.TestStatus = status
			break
		}
		if !limited && (status == "removed" || item.TestStatus == "no_match") {
			item.TestStatus = status
		}
	}
	if item.TestStatus == "unchanged" {
		for j, test := range item.Tests {
			if test.Assertion != "" {
				// Show the same test in the summary as in the verification step.
				item.Tests[0], item.Tests[j] = test, item.Tests[0]
				call, expected, _ := strings.Cut(test.Assertion, " → ")
				item.Check = "Replay " + call + " from the unchanged test. Should it still return " + expected + "? " + item.Check
				break
			}
		}
	}
	if item.TestStatus == "removed" {
		item.priority += 4
	}
	if dir := path.Dir(item.Path); path.Ext(item.Path) == ".go" && safePath.MatchString(dir) && !strings.Contains(dir, "...") {
		item.Command = "go test ."
		if dir != "." {
			item.Command += "/" + dir
		}
	}
}

func (item *ReviewItem) focus(hunks []diffparse.Hunk) {
	tags := classifyPath(item.Path)
	schema := contains(tags, "schema") || contains(tags, "migration")
	workflow := strings.HasPrefix(item.Path, ".github/workflows/")
	if item.Status == gitx.StatusDeleted {
		item.Side = "base"
	}
	// Look only at added trigger declarations. Never quote workflow expressions.
	commentEdit := false
	if workflow {
		for _, h := range hunks {
			for _, l := range h.Lines {
				if l.Kind == diffparse.KindAdd && strings.TrimSpace(l.Text) == "issue_comment:" {
					commentEdit = true
				}
			}
		}
	}
	calcLine := 0
	for _, hunk := range hunks {
		for _, l := range hunk.Lines {
			if item.Line == 0 {
				item.Line, item.Side = l.OldLine, "base"
			}
			if l.Kind != diffparse.KindAdd {
				continue
			}
			if item.Side == "base" || item.Line == 0 {
				item.Line, item.Side = l.NewLine, "head"
			}
			switch {
			case calcLine == 0 && imports.IsCodeFile(item.Path) && arithmetic.MatchString(l.Text):
				calcLine = l.NewLine
			case schema && dropSQL.MatchString(l.Text):
				item.priority, item.Line, item.Reason, item.Check = 10, l.NewLine, "Possible data loss", "Rehearse on a populated copy. Verify the old app still reads it and restore the dropped data."
				return
			case workflow && commentCI.MatchString(l.Text) && !strings.HasPrefix(strings.TrimSpace(l.Text), "#") && !writeCI.MatchString(l.Text):
				item.prOutput = true
				item.Line = l.NewLine
			case workflow && writeCI.MatchString(l.Text):
				item.priority, item.Line, item.Reason, item.Check = 10, l.NewLine, "Write permission added", "Trace who can trigger this job. Check out only trusted code before exposing a write token."
				if commentEdit {
					item.Check = "Test a comment from a fork PR. Verify the job uses trusted code and treats the comment body only as data."
				}
				return
			}
		}
	}
	switch {
	case schema:
		item.priority, item.Reason, item.Check = 8, "Schema change", "Apply to existing rows. Run the previous app against the new schema before rollout."
	case contains(tags, "security"):
		item.priority, item.Reason, item.Check = 8, "Access control", "Try an expired session and a user without permission. Both should be denied."
	case item.prOutput:
		item.priority, item.Reason, item.Check = 6, "Workflow change", "Run the job on a fork PR. Confirm checks still run without writing comments or receiving model keys."
	case workflow:
		item.priority, item.Reason, item.Check = 6, "Workflow change", "Check the fork pull request path with a read-only token and no secrets."
	case item.Status == gitx.StatusDeleted:
		item.priority, item.Reason, item.Check = 6, "File removed", "Check for imports of the removed path. Build each remaining consumer."
	case calcLine > 0:
		item.Line = calcLine
		item.priority, item.Reason, item.Check = 6, "Calculation changed", "Check rounding and which callers should see the adjustment."
	case contains(tags, "public_api"):
		item.priority, item.Reason, item.Check = 6, "Public interface", "Run an existing consumer with its old arguments. Compare the return value and errors."
	case contains(tags, "dependencies"):
		item.priority, item.Reason, item.Check = 4, "Dependencies", "Install from the lockfile in a clean checkout. Verify the resolved versions."
	case contains(tags, "config"):
		item.priority, item.Reason, item.Check = 4, "Configuration", "Start with the previous settings and with new options unset. Compare defaults."
	case contains(tags, "ui"):
		item.priority, item.Reason, item.Check = 4, "Interface change", "Compare the previous and current empty, error and success states. Check keyboard navigation."
	case contains(tags, "code"):
		item.priority, item.Reason, item.Check = 4, "Behavior change", "Exercise the changed branch with a valid input and a failing one. Compare both results with the base."
	case contains(tags, "docs"):
		item.Reason, item.Check = "Documentation", "Follow the changed instructions in a clean checkout."
	default:
		item.Reason, item.Check = "File change", "Compare both revisions and check how the file is consumed."
	}
}
