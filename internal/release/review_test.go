package release

import (
	"strings"
	"testing"
)

func TestReleaseReviewNamesNewControlsWithoutRewritingCopy(t *testing.T) {
	h := newHistory(t)
	base := h.commit("start", map[string]string{"a.go": "package app\n"})
	h.commit("feat: share a preview\n\nRelease-Note: Use --preview-only to test a draft.", map[string]string{
		"a.go": "package app\nfunc register(){\n f.Bool(\"preview\", false, \"share a preview\")\n f.Bool(\"preview-only\", false, \"test a draft\")\n}\n",
	})
	r, err := Run(Options{Cwd: h.cwd, Since: base, Repo: "org/test"})
	if err != nil || !r.Quality.Ready || len(r.Review) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	first := r.Review[0]
	if first.Kind != "opt-in" || first.NamedInNote == nil || *first.NamedInNote || !*r.Review[1].NamedInNote || !strings.HasSuffix(first.URL, "/a.go#L3") {
		t.Fatal(r.Review)
	}
	rows := r.View().Highlights
	if len(rows) < 2 || rows[0].Label != "Draft" || rows[1].Detail != "Use --preview to share a preview." || first.SuggestedCopy != rows[1].Detail ||
		!strings.Contains(r.Summary(), "Show how to opt in") || strings.Contains(r.Notes, "opt in") || strings.Contains(r.Notes, first.SuggestedCopy) {
		t.Fatal(r.Summary(), r.Notes)
	}
}

func TestReleaseReviewPrioritizesBlockerAndAvoidsExcludedChanges(t *testing.T) {
	h := newHistory(t)
	base := h.commit("start", map[string]string{"a.go": "package app\nfunc register(){\n f.Bool(\"legacy\", false, \"old option\")\n}\n"})
	h.commit("change settings", map[string]string{"a.go": "package app\n"})
	r, err := Run(Options{Cwd: h.cwd, Since: base, Repo: "org/test", Check: true})
	if err != nil || r.OK || len(r.Review) == 0 || r.Review[0].Kind != "blocker" || r.Review[0].Source.SHA != base || !strings.Contains(r.Review[0].Impact, "--legacy") {
		t.Fatal(r, err)
	}
	r = Report{Changes: []Change{{Excluded: "internal", Title: "private"}}, Audience: "developers"}
	steps := r.reviewSteps()
	if len(steps) != 1 || steps[0].Kind != "excluded" || !strings.Contains(steps[0].Check, "--audience internal") || strings.Contains(steps[0].Impact, "private") {
		t.Fatal(steps)
	}
}
