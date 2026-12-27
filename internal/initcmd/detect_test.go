package initcmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func repoFile(t *testing.T, root, name, body string) {
	t.Helper()
	file := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestInspectWorkspace(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"services/api/go.mod", "services/auth/go.mod", "apps/web/tsconfig.json",
		"db/schema.SQL", "apps/ui/.storybook/main.ts", "apps/web/Card.stories.tsx",
		"AGENTS.md", "apps/web/AGENTS.md", "CHANGELOG.md",
	} {
		repoFile(t, root, name, "")
	}
	repoFile(t, root, ".github/workflows/check.yml", "name: Build\non: push")
	presets, detected, suggestions, pr := inspectRepo(root)
	if !slices.Equal(presets, []string{"go", "typescript", "migrations", "ci-workflows", "security"}) ||
		!slices.Contains(detected, "services/api/go.mod") || !slices.Contains(detected, "apps/web/tsconfig.json") || pr != "" {
		t.Fatal(presets, detected, pr)
	}
	expected := map[string]string{
		"lint":        "ci-kit lint --offline --explain --json",
		"visual-diff": "ci-kit visual-diff --dry-run --json",
		"ci-doctor":   "ci-kit init --ci-doctor --dry-run --json",
		"release":     "ci-kit release --check --json",
	}
	for _, item := range suggestions {
		if item.Reason == "" || item.Command == "" || item.Command != expected[item.Tool] {
			t.Fatal(item)
		}
		delete(expected, item.Tool)
	}
	if len(expected) != 0 {
		t.Fatal(expected)
	}
}

func TestInspectIgnoresGeneratedAndLinkedFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"vendor/go.mod", "node_modules/pkg/package.json", "testdata/migrations/schema.sql", "cook/AGENTS.md", "dist/.storybook/main.ts"} {
		repoFile(t, root, name, "")
	}
	outside := t.TempDir()
	repoFile(t, outside, "go.mod", "")
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Log("symlinks unavailable", err)
	}
	repoFile(t, root, ".github/workflows/unnamed.yml", "on: push")
	presets, _, suggestions, _ := inspectRepo(root)
	if !slices.Equal(presets, []string{"ci-workflows", "security"}) || len(suggestions) != 0 {
		t.Fatal(presets, suggestions)
	}
}

func TestInspectExistingWorkflow(t *testing.T) {
	for _, test := range []struct {
		event, step, missing string
	}{
		{"pull_request", "uses: liorheber/ci-kit/actions/lint@main", "pr-brief"},
		{"[push, pull_request]", "uses: liorheber/ci-kit/actions/jev-lint@v0.2.0", "pr-brief"},
		{"{pull_request: {}}", "run: ./ci-kit pr-brief --json", "lint"},
		{"pull_request_target", "uses: liorheber/ci-kit@main\n        with: {command: lint}", "pr-brief"},
		{"push", "uses: liorheber/ci-kit/actions/lint@main", ""},
		{"pull_request", "run: echo ci-kit lint", ""},
		{"pull_request", "uses: someone/ci-kit/actions/lint@main", ""},
		{"pull_request", "uses: liorheber/ci-kit/actions/release@main", ""},
	} {
		root := t.TempDir()
		const workflow = ".github/workflows/custom.yaml"
		repoFile(t, root, workflow, "name: CI\non: "+test.event+"\njobs:\n  build:\n    steps:\n      - "+test.step)
		repoFile(t, root, ".github/workflows/observer.yml", "name: Watch\njobs: {inspect: {steps: [{uses: liorheber/ci-kit/actions/ci-doctor@main}]}}")
		_, _, suggestions, pr := inspectRepo(root)
		if test.missing == "" {
			if pr != "" || len(suggestions) != 0 {
				t.Errorf("%s %s: %q %+v", test.event, test.step, pr, suggestions)
			}
		} else if pr != workflow || len(suggestions) != 1 || suggestions[0].Tool != test.missing {
			t.Errorf("%s %s: %q %+v", test.event, test.step, pr, suggestions)
		}
	}
}

func TestInspectChecksAcrossWorkflows(t *testing.T) {
	root := t.TempDir()
	for _, tool := range []string{"lint", "pr-brief", "release", "visual-diff"} {
		repoFile(t, root, ".github/workflows/"+tool+".yaml", "on: pull_request\njobs: {run: {steps: [{run: ci-kit "+tool+" --json}]}}")
	}
	repoFile(t, root, "apps/ui/.storybook/main.ts", "")
	_, _, suggestions, pr := inspectRepo(root)
	if pr != ".github/workflows/lint.yaml" || len(suggestions) != 0 {
		t.Fatal(pr, suggestions)
	}
}

func TestDetectStandaloneSources(t *testing.T) {
	root := t.TempDir()
	repoFile(t, root, "scripts/check.mjs", "")
	repoFile(t, root, "tools/codegen.go", "")
	presets, evidence, _, _ := inspectRepo(root)
	if !slices.Equal(presets, []string{"go", "typescript", "ci-workflows", "security"}) ||
		!slices.Contains(evidence, "scripts/check.mjs") || !slices.Contains(evidence, "tools/codegen.go") {
		t.Fatal(presets, evidence)
	}
}
