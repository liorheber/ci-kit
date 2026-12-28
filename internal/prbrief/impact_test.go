package prbrief

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReviewShowsChangesConsumersAndDependencyVersions(t *testing.T) {
	opt := fixture(t, map[string]string{
		"go.mod":       "module example.org/shop\n\nrequire example.org/money v1.0.0\n",
		"package.json": `{"dependencies":{"tax":"^1.0.0","gone":"2.0.0"}}`,
		"api.ts":       "export const DEFAULT_LIMIT = 25\n",
	}, map[string]string{
		"go.mod":            "module example.org/shop\n\nrequire example.org/money v1.4.0\n",
		"package.json":      `{"dependencies":{"tax":"^2.0.0","new":"1.2.3"}}`,
		"api.ts":            "export const DEFAULT_LIMIT = 10\n",
		"fees/rate.go":      "package fees\nfunc Rate() int {return 3}\n",
		"fees/rate_test.go": "package fees\nfunc TestRate(t *testing.T) { Rate() }\n",
		"order.go":          "package shop\nimport cost \"example.org/shop/fees\"\nfunc charge(){ cost.Rate() }\n",
		"cmd/ship.go":       "package main\nfunc configure(){\n fs.Bool(\"invoice\", false, \"print customer invoices\")\n}\n",
	})
	write(t, opt.Cwd, "package.json", `{"dependencies":{"dirty":"0.0.0"}}`)
	r, err := Run(opt)
	if err != nil {
		t.Fatal(err)
	}
	b := r.Brief
	if len(b.Dependencies) != 4 {
		t.Fatal(b.Dependencies)
	}
	for _, d := range b.Dependencies {
		if d.Name == "gone" && (d.SHA != r.Base || d.Change != "removed") {
			t.Fatal(d)
		}
		if d.Name == "dirty" || d.Line == 0 || d.Check == "" {
			t.Fatal(d)
		}
	}
	body, _, _ := strings.Cut(CommentMarkdown(b, nil), "<details>")
	for _, want := range []string{"DEFAULT_LIMIT · 25 → 10", "--invoice", "print customer invoices", "tax · ^1.0.0 → ^2.0.0", "order.go:3", "Rate", "go test ./fees -run '^TestRate$'"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
	jsonData, _ := json.Marshal(b)
	for _, want := range []string{`"symbol":"Rate"`, `"before":"25"`, `"test_command":"go test ./fees`} {
		if !strings.Contains(string(jsonData), want) {
			t.Errorf("missing JSON %s", want)
		}
	}
	sent, _ := json.Marshal(modelEvidence(b))
	if strings.Contains(string(sent), "TestRate") || strings.Contains(string(sent), "print customer invoices") {
		t.Fatal("local evidence leaked to model")
	}
}
