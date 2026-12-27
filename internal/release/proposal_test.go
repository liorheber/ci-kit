package release

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPRProposalLeadsWithDocumentedOutcome(t *testing.T) {
	const (
		original = "Export monthly invoices from billing."
		benefit  = "Export monthly invoices as a spreadsheet. Keep using PDF when the export is unavailable."
	)
	h := newHistory(t)
	base := h.commit("initial", map[string]string{
		"README.md":                 "# Billing\n",
		"actions/export/action.yml": "INPUT_TARGET: ${{ inputs.target }}\n",
	})
	head := h.commit("implementation", map[string]string{
		"README.md":                 "# Billing\n\n" + benefit + "\n",
		"actions/export/action.yml": "INPUT_TARGET: ${{ inputs.target || github.sha }}\n",
		"cmd/export.go": `package cli
import "flag"
func options() {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	fs.Bool("preview", false, "preview before sending")
}`,
	})
	h.git("checkout", "-q", base)
	rr := fakeRemote(t, response("GET /pulls/5", 200, map[string]any{
		"number": 5, "title": "feat: billing", "body": "Release-Note: " + original,
		"base": map[string]string{"sha": base}, "head": map[string]string{"sha": head},
	}))
	r, err := Run(Options{Cwd: h.cwd, Repo: remoteProject, PR: 5, Token: "secret-token", Transport: rr.client.Transport})
	if err != nil || !r.Quality.Ready || !strings.Contains(r.Notes, original) {
		t.Fatal(err, r)
	}
	for _, rendered := range []string{r.CommentMarkdown(), r.Summary()} {
		for _, want := range []string{benefit, original, "/blob/" + head + "/README.md#L3", "/actions/export/action.yml#L1", "/cmd/export.go#L5"} {
			if !strings.Contains(rendered, want) {
				t.Errorf("missing %s in %s", want, rendered)
			}
		}
		if strings.Index(rendered, benefit) > strings.Index(rendered, original) {
			t.Fatal(rendered)
		}
	}
	visible, _, _ := strings.Cut(r.CommentMarkdown(), "<details>")
	if strings.Contains(visible, "--preview") || strings.Contains(visible, "event SHA") || strings.Contains(visible, original) {
		t.Fatal(visible)
	}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), benefit) || strings.Contains(r.Notes, benefit) {
		t.Fatal("suggestion escaped the review")
	}
	for name, mutate := range map[string]func(*Report){
		"explicit edit":   func(r *Report) { r.Changes[0].Source = "editor" },
		"saved edit":      func(r *Report) { r.Changes[0].Source = "memory" },
		"breaking":        func(r *Report) { r.Changes[0].Breaking = true },
		"limited rollout": func(r *Report) { r.Changes[0].Flag = "beta" },
		"excluded":        func(r *Report) { r.Changes[0].Excluded = "author" },
		"migration":       func(r *Report) { r.Changes[0].Migration = "Update clients." },
		"blocked":         func(r *Report) { r.Quality.Ready = false },
		"customers":       func(r *Report) { r.Audience = "customers" },
		"release range":   func(r *Report) { r.Scope.PR = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			s := r
			s.Changes = []Change{r.Changes[0]}
			mutate(&s)
			if strings.Contains(s.CommentMarkdown()+s.Summary(), benefit) {
				t.Error("showed an ineligible suggestion")
			}
		})
	}
}

func TestPRProposalIgnoresUnrelatedOrUnsafeText(t *testing.T) {
	subject := topics("Export monthly invoices.")
	t.Setenv("AI_GATEWAY_API_KEY", "confidential")
	for _, text := range []string{
		"Export monthly invoices.",
		"Export yearly orders from the warehouse.",
		"Export monthly invoices to @team.",
		"Export monthly invoices with confidential details.",
		"Export monthly invoices with [a link](https://example.org).",
		"Export monthly invoices with " + strings.Repeat("many ", 40) + "details.",
	} {
		var best docProposal
		best.consider(subject, Evidence{}, text)
		if best.text != "" {
			t.Error(text)
		}
	}
	const benefit = "Export monthly invoices as a spreadsheet."
	h := newHistory(t)
	sha := h.commit("docs", map[string]string{
		"README.md": "```text\n\n" + benefit + "\n\n```\n\n<!--\n\n" + benefit + "\n\n-->\n\n" + benefit + "\nOnly after opting in.\n",
	})
	for _, line := range []int{3, 9, 13} {
		p := docProposal{text: benefit, location: Evidence{Path: "README.md", Line: line, SHA: sha}}
		if p.standalone(h.cwd) {
			t.Errorf("accepted line %d", line)
		}
	}
}

func TestPRProposalUsesTitleWhenNoTrailer(t *testing.T) {
	const useful = "Search saved messages across all your projects."
	h := newHistory(t)
	base := h.commit("initial", map[string]string{"docs/messages.md": "# Messages\n"})
	docs := h.commit("docs", map[string]string{"docs/messages.md": "# Messages\n\n" + useful + "\n"})
	head := h.commit("topic", map[string]string{"search.go": "package search\n"})
	for _, tc := range []struct {
		name, head, body string
		want             bool
	}{
		{"docs only", docs, "", false},
		{"no trailer", head, "", true},
		{"excluded", head, "Release-Note: none", false},
		{"already covered", head, "Release-Note: " + useful, false},
		{"different author intent", head, "Release-Note: Correct the spelling of a menu label.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scope, changes, err := collect(Options{Cwd: h.cwd, Since: base, Head: tc.head, PR: 5}, "feat: search saved messages", tc.body)
			if err != nil {
				t.Fatal(err)
			}
			r := Report{Audience: "developers", Scope: scope, Changes: changes}
			r.prepare()
			if got := strings.Contains(r.CommentMarkdown(), "Suggested release note"); got != tc.want {
				t.Fatal(r.CommentMarkdown())
			}
		})
	}
}
