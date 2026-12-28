package prbrief

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/review"
)

// An unavailable model must leave a useful, evidence-linked plan even for
// a broad diff. Neither the project name nor the file names encode the risk.
func TestReviewEvalPublication(t *testing.T) {
	head := map[string]string{
		"pkg/share/send.go": `package share
import "net/http"
func dispatch() { attach() }
func attach() {
    dst := fmt.Sprintf("%s/repos/%s/%s/pulls/%d/artifacts/%s", base, org, repo, id, name)
    post(http.MethodPut, dst)
}`,
		"pkg/share/send_test.go": `package share
func TestDeniedUpload(t *testing.T) { dispatch() }`,
		"pkg/share/next.go": `package share
import "net/http"
func submit() {
    base := "/repos/private/example/pulls/7"
    post(http.MethodPost, base + "/reviews")
}`,
		"pkg/share/next_test.go": `package share
func TestLostReceipt(t *testing.T) { submit() }`,
		".github/workflows/a.yml":     "steps:\n  - run: tool --comment=false\n",
		".github/workflows/check.yml": "steps:\n  - run: tool --comment=true\n",
		"ui/Card.stories.tsx":         "export const Empty = {}",
	}
	for i := 0; i < 24; i++ {
		head[fmt.Sprintf("lib/part%d.go", i)] = "package lib\n"
	}
	opt := fixture(t, map[string]string{"readme": "base"}, head)
	r, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	model := &review.Analysis{LLM: &review.Provider{Name: "test", Error: "invalid or incomplete response"}}
	got := CommentMarkdown(r.Brief, model)
	lead, _, _ := strings.Cut(got, "<details>")
	for _, want := range []string{"Storybook", "Artifact upload failure", "403", "Test via caller", "send_test.go#L2", "Duplicate inline comments", "next_test.go#L2", "Stale results", "check.yml#L2"} {
		if !strings.Contains(lead, want) {
			t.Errorf("missing %q in %s", want, lead)
		}
	}
	if strings.Contains(got, "private") || strings.Contains(lead, "a.yml") {
		t.Error(got)
	}
	raw, _ := json.Marshal(modelEvidence(r.Brief))
	for _, bad := range []string{"private", "TestLostReceipt", "TestDeniedUpload", "dispatch", "/artifacts", "/reviews", "Storybook"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("sent %q", bad)
		}
	}
	artifact := reviewTargets(r.Brief, model)
	for _, want := range []string{"Behavior change · 24 files", "go test ./lib", "-run '^TestDeniedUpload$'", "-run '^TestLostReceipt$'"} {
		if strings.Count(artifact, want) != 1 {
			t.Errorf("want one %q in %s", want, artifact)
		}
	}
	if strings.Contains(artifact, "Exercise the changed branch") || strings.Count(artifact, "/lib/part") != 24 {
		t.Error(artifact)
	}
}

// A local variable with a misleading name or reassigned value is not an API route.
func TestReviewEvalAmbiguousDestinations(t *testing.T) {
	opt := fixture(t, map[string]string{"readme": "base"}, map[string]string{
		"send.go": `package orders
import "net/http"
func send(){
    dst := "/repos/private/example/pulls/3/artifacts/name"
    dst = "/items"
    submit(http.MethodPut,dst)
}`,
		"testdata/example.txt": "POST /repos/private/example/pulls/5/reviews",
	})
	r, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	if got := CommentMarkdown(r.Brief, nil); strings.Contains(got, "artifact upload") || strings.Contains(got, "private") || strings.Contains(got, "inline comments") {
		t.Fatal(got)
	}
}

func TestReviewEvalAvoidDuplicatePermissionAdvice(t *testing.T) {
	opt := fixture(t, map[string]string{"readme": "base"}, map[string]string{".github/workflows/handler.yml": "on:\n  issue_comment:\n    types: [edited]\npermissions:\n  pull-requests: write\n"})
	r, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	a := &review.Analysis{Advice: &review.Advice{Target: 1, Focus: "Can untrusted code run?", Verification: "Check out a fork.", Rationale: "A new write permission."}}
	md := CommentMarkdown(r.Brief, a)
	lead, detail, _ := strings.Cut(md, "<details>")
	if strings.Count(lead, "handler.yml:5") != 1 || !strings.Contains(lead, "comment body only as data") || strings.Contains(lead, a.Advice.Verification) || !strings.Contains(detail, a.Advice.Focus) {
		t.Fatal(md)
	}
}
