package release

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRangeReadinessAndCorrections(t *testing.T) {
	h := newHistory(t)
	base := h.commit("initial", map[string]string{"auth.ts": "const SESSION_DAYS = 30\n"})
	h.git("tag", "v1.0.0", base)
	h.commit("feat: export payments (#10)\n\nRelease-Group: reports", map[string]string{"reports.ts": "export payments"})
	h.commit("feat: filter by date (#11)\n\nRelease-Group: reports", map[string]string{"reports.ts": "export payments by date"})
	h.commit("feat: preview beta\n\nFeature-Flag: new-checkout", map[string]string{"beta.ts": "// preview\n"})
	h.commit("ci: cache builds", map[string]string{".github/workflows/test.yml": "name: Test\n"})
	sha := h.commit("refactor: clean up login (#13)\n\nRelease-Note: none", map[string]string{"auth.ts": "const SESSION_DAYS = 7\n"})
	opt := Options{Cwd: h.cwd, Repo: remoteProject, Tag: "v1.1.0", Audience: "customers", Draft: true, Token: "secret-token", Transport: fakeRemote(t).client.Transport}
	r, err := Run(opt)
	if err != nil || r.OK || r.Quality.Ready || len(r.Actions) > 0 || len(r.Quality.Blockers) != 1 || r.Quality.Included != 3 || len(r.Entries) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if !strings.HasPrefix(r.Notes, "> **Draft") || !strings.Contains(r.Notes, "30 days to 7 days") || strings.Contains(r.Notes, "#13") || strings.Contains(r.Notes, "beta") || !strings.Contains(r.Notes, "Export payments. Filter by date.") {
		t.Fatal(r.Notes)
	}
	if !strings.Contains(r.Summary(), "/blob/"+sha+"/auth.ts#L1") || !strings.Contains(r.Human(), "--migration '"+short(sha)) {
		t.Fatal(r.Summary())
	}
	opt.Draft = false
	opt.Check = true
	opt.Migrations = []string{short(sha) + "=Sign in again after a session expires."}
	opt.Edits = []string{short(sha) + "=Sessions expire after 7 days instead of 30 days."}
	r, err = Run(opt)
	if err != nil || !r.OK || !r.Quality.Ready || !strings.Contains(r.Notes, "Sign in again") || strings.Contains(r.Notes, "SESSION_DAYS") || strings.Contains(r.Notes, "Draft") {
		t.Fatal(r.Notes, err)
	}
	opt.Audience = "internal"
	r, err = Run(opt)
	if err != nil || !r.OK || !strings.Contains(r.Notes, "Availability depends on new-checkout") || !strings.Contains(r.Notes, "Cache builds") || !strings.Contains(r.Notes, "/pull/10") || len(r.Entries) != 4 {
		t.Fatal(r.Notes, err)
	}
}

func TestReleaseEditScope(t *testing.T) {
	for _, arg := range []string{"", "invalid", "abc=a", "1234567=<who and how>", "1234567=…", "1234567=todo", "1234567=sk-caseofasecret1234", "1234567=a\nb", "abcdef7=Update me"} {
		r := Report{Changes: []Change{{SHA: "1234567890"}}}
		if applyEdits(&r, Options{Migrations: []string{arg}}) == nil {
			t.Errorf("accepted invalid migration %q", arg)
		}
	}
}
func TestPRMemorySurvivesExactSquashOnly(t *testing.T) {
	h := newHistory(t)
	base := h.commit("initial", map[string]string{"file": "before"})
	h.commit("one", map[string]string{"file": "intermediate"})
	head := h.commit("two", map[string]string{"file": "after"})
	rr := fakeRemote(t, response("GET /pulls/23", 200, map[string]any{"number": 23, "title": "feat: updated checkout", "head": map[string]string{"sha": head}, "base": map[string]string{"sha": base}}))
	opt := Options{Cwd: h.cwd, Repo: remoteProject, PR: 23, Token: "secret-token", Transport: rr.client.Transport, Edits: []string{short(head) + "=Choose a payment method"}}
	r, err := Run(opt)
	if err != nil || r.Changes[0].Source != "editor" || r.Scope.Base != base {
		t.Fatal(r, err)
	}
	m := &Memory{Version: 1}
	m.record(r)
	m.record(r)
	if len(m.Corrections) != 1 || len(m.History) != 1 {
		t.Fatal(m)
	}
	later := Report{Scope: Scope{Head: head, Base: base}, Audience: "developers", Changes: []Change{{SHA: head}}}
	m.apply(&later)
	if later.Changes[0].Note != "" {
		t.Fatal("PR correction applied to unrelated last commit")
	}
	h.git("checkout", "-qb", "squash", base)
	h.git("merge", "--squash", head)
	squash := h.commit("feat: updated checkout (#23)", nil)
	later.Scope, later.Changes = h.collect(base)
	later.Audience = "customers"
	m.apply(&later)
	if later.Changes[0].Note != "" {
		t.Fatal("wrong audience")
	}
	later.Audience = "developers"
	m.apply(&later)
	if later.Changes[0].SHA != squash || later.Changes[0].Source != "memory" {
		t.Fatal(later.Changes)
	}
	later.Changes[0].Note = ""
	later.Changes[0].Source = ""
	later.Changes[0].delta = "different"
	m.apply(&later)
	if later.Changes[0].Note != "" {
		t.Fatal("stale merge should not inherit PR wording")
	}
}

func TestHistoryLimitsAndValidation(t *testing.T) {
	m := Memory{Version: 1}
	for i := 0; i < 110; i++ {
		sha := fmt.Sprintf("%040x", i)
		r := Report{Scope: Scope{Head: sha}, Audience: "internal", Changes: []Change{{SHA: sha, Source: "editor", originalEdit: "Approved"}}}
		m.record(r)
	}
	if len(m.Corrections) != 100 || len(m.History) != 30 || m.History[0].Head != fmt.Sprintf("%040x", 109) {
		t.Fatal("retention")
	}
	data, _ := json.Marshal(m)
	for _, tc := range []struct {
		body string
		ok   bool
	}{{string(data), true}, {`{"version":1}`, false}, {`{"version":1,"history":[],"corrections":[],"foreign":true}`, false}} {
		rr := fakeRemote(t, response("GET /git/ref/heads/ci-kit-releases", 200, map[string]any{"object": map[string]string{"type": "commit", "sha": remoteHead}}),
			response("GET /contents/releases.json?ref="+remoteHead, 200, map[string]string{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(tc.body))}))
		_, err := loadMemory(rr)
		if (err == nil) != tc.ok {
			t.Fatal(err)
		}
	}
}

func TestBreakingMarkersAndVerification(t *testing.T) {
	for _, text := range []string{"https://example.org/upgrade", strings.Repeat("a", 211), "secret=redacted"} {
		c := parseMessage(revision{sha: remoteHead, title: "fix: update", body: "BREAKING CHANGE: " + text}, 0)
		if !c.Breaking || strings.Contains(c.Title, text) {
			t.Fatal(c)
		}
	}
	no := 0.2
	yes := 0.85
	r := Report{Analysis: &Analysis{Results: map[string]Assessment{
		"first": {Note: "Unchecked"}, "second": {Note: "Verified", Supported: &yes}, "third": {Note: "Unsupported", Supported: &no},
	}}}
	r.requireVerifiedCopy()
	if r.Analysis.Results["first"].Note != "" || r.Analysis.Results["second"].Note != "Verified" || r.Analysis.Results["third"].Note != "" {
		t.Fatal(r.Analysis)
	}
	got := strings.Join(labels(Change{Kind: "change"}, Assessment{UserFacing: &yes, Breaking: &yes}), ",")
	if !strings.Contains(got, "release:review") || !strings.Contains(got, "release:user-facing") || strings.Contains(got, "release:breaking-change") {
		t.Fatal(got)
	}
}

func TestPRSummaryNamesReleasePreview(t *testing.T) {
	r := Report{Scope: Scope{PR: 7, Head: "123456789abcdef"}, Audience: "developers"}
	if !strings.HasPrefix(r.Summary(), "## Release preview · PR #7 · No release notes") {
		t.Fatal(r.Summary())
	}
	r.Entries = []Entry{{Section: "Added", Text: "Show the review."}}
	r.Notes = r.markdown()
	if !strings.HasPrefix(r.Summary(), "## Release preview · PR #7 · Ready for review") || !strings.Contains(r.Summary(), "Show the review.") {
		t.Fatal(r.Summary())
	}
}

func TestPRCommentShowsNoteAndFoldsEvidence(t *testing.T) {
	r := Report{
		Scope: Scope{Repo: remoteProject, PR: 46, Head: remoteHead}, Audience: "developers",
		Changes: []Change{{
			SHA: remoteHead, PR: 46, Kind: "change", Title: "Update checkout",
			Note: "Choose a payment method", Source: "trailer",
			Evidence: []Evidence{
				{Path: "checkout.go", SHA: remoteHead, Line: 25, Detail: "Changed file"},
				{Path: "README.md", SHA: remoteHead, Line: 5, Detail: "Documentation updated"},
			},
		}},
	}
	r.prepare()
	r.Notes = r.markdown()
	body := r.CommentMarkdown()
	preview, details, ok := strings.Cut(body, "<details><summary>Release details</summary>")
	if !ok || preview != "### Release preview · Ready for review\n\n**Draft · Improvements**\n\nChoose a payment method.\n\n" {
		t.Fatal(body)
	}
	for _, want := range []string{"developers", "`Release-Note:`", "release:change", "/blob/" + remoteHead + "/checkout.go#L25", "/README.md#L5"} {
		if !strings.Contains(details, want) {
			t.Errorf("missing %q in %s", want, details)
		}
	}
	for _, s := range []string{"#46", "/pull/46", "Update checkout"} {
		if strings.Contains(body, s) || !strings.Contains(r.Summary(), s) {
			t.Errorf("expected %q only in standalone summary, got %s", s, body)
		}
	}
}

func TestPRCommentBlockersMigrationAndExclusions(t *testing.T) {
	comment := func(c Change) string {
		r := Report{Audience: "developers", Scope: Scope{PR: 7}, Changes: []Change{c}}
		r.prepare()
		return r.CommentMarkdown()
	}
	c := Change{Kind: "change", Breaking: true, Note: "Remove [link](#x) @team\n# heading", Evidence: []Evidence{{Path: "cli.go", Detail: "<details> @team"}}}
	body := comment(c)
	preview, _, _ := strings.Cut(body, "<details>")
	if !strings.HasPrefix(preview, "### Release preview · 1 blocker") || !strings.Contains(preview, "Missing migration guidance") || !strings.Contains(preview, "`Migration:`") {
		t.Fatal(body)
	}
	c.Migration = "switch to the new command @team"
	body = comment(c)
	preview, _, _ = strings.Cut(body, "<details>")
	if !strings.Contains(preview, "**Migration** · Switch to the new command") || !strings.Contains(preview, "Breaking changes") {
		t.Fatal(body)
	}
	if strings.Contains(body, "@team") || strings.Contains(body, "[link](#x)") || strings.Contains(body, "\n# heading") || strings.Count(body, "<details>") != 1 {
		t.Fatal(body)
	}
	body = comment(Change{Kind: "internal", Title: "Update tests"})
	preview, details, _ := strings.Cut(body, "<details>")
	if strings.TrimSpace(preview) != "### Release preview · No release notes" || !strings.Contains(details, "Excluded · 1 internal") {
		t.Fatal(body)
	}
}
