package initcmd

import (
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Collect one example per signal across workspaces. Paths are evidence only,
// never part of a suggested command. WalkDir does not follow symlinks.
func inspectRepo(cwd string) (presets, detected []string, suggestions []Suggestion, prWorkflow string) {
	root := os.DirFS(cwd)
	markers := map[string]string{}
	mark := func(key, file string) {
		if markers[key] == "" || strings.Count(file, "/") < strings.Count(markers[key], "/") {
			markers[key] = file
		}
	}
	workflows := workflowSignals{installed: map[string]bool{}}
	_ = fs.WalkDir(root, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			if file == ".github" || file == ".github/workflows" {
				mark("unreadable", file)
			}
			return nil
		}
		name := entry.Name()
		if entry.IsDir() {
			switch name {
			case ".git", "node_modules", "vendor", "dist", "build", "coverage", ".next", ".yarn", ".venv", "target", "storybook-static", "cook", "testdata":
				return fs.SkipDir
			case "migrations", "migrate", "sql":
				mark("migrations", file)
			case ".storybook", "storybook":
				mark("storybook", file)
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		switch name {
		case "go.mod", "go.work":
			mark("go", file)
		case "package.json", "tsconfig.json":
			mark("typescript", file)
		case "AGENTS.md":
			mark("agents", file)
		case "CHANGELOG.md", ".releaserc", ".goreleaser.yml", ".goreleaser.yaml":
			mark("release", file)
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".sql", ".ddl":
			mark("migrations", file)
		case ".go":
			mark("go-source", file)
		case ".js", ".jsx", ".ts", ".tsx", ".mts", ".cts", ".mjs", ".cjs", ".mdx":
			if !strings.EqualFold(path.Ext(name), ".mdx") {
				mark("typescript-source", file)
			}
			if strings.Contains(name, ".stories.") {
				mark("storybook", file)
			}
		case ".yml", ".yaml":
			if path.Dir(file) == ".github/workflows" {
				mark("ci-workflows", ".github/workflows")
				if name == "release.yml" || name == "release.yaml" {
					mark("release", file)
				}
				workflows.inspect(root, file)
			}
		}
		return nil
	})

	// Prefer a manifest as evidence, but support standalone source trees.
	for _, language := range []string{"go", "typescript"} {
		if markers[language] == "" {
			markers[language] = markers[language+"-source"]
		}
	}
	if markers["ci-workflows"] == "" {
		markers["ci-workflows"] = "planned GitHub Actions workflow"
	}
	markers["security"] = "baseline security preset"
	for _, preset := range []string{"go", "typescript", "migrations", "ci-workflows", "security"} {
		if file := markers[preset]; file != "" {
			presets = append(presets, preset)
			detected = append(detected, file)
		}
	}

	if file := markers["unreadable"]; file != "" {
		suggestions = append(suggestions, Suggestion{"init", "Could not inspect " + file + ". Check for existing PR jobs before committing.", ""})
	}
	if workflows.prLint && !workflows.prBrief {
		suggestions = append(suggestions, Suggestion{"pr-brief", "Your PR workflow runs lint. Preview a review plan to add alongside it.", "ci-kit pr-brief --json"})
	}
	if workflows.prBrief && !workflows.prLint {
		suggestions = append(suggestions, Suggestion{"lint", "Your PR workflow runs PR brief. Preview local policy checks to add alongside it.", "ci-kit lint --offline --explain --json"})
	} else if file := markers["agents"]; file != "" {
		suggestions = append(suggestions, Suggestion{"lint", "Turn repeatable rules from " + file + " into local checks and verify coverage.", "ci-kit lint --offline --explain --json"})
	}
	if file := markers["storybook"]; file != "" {
		detected = append(detected, file)
		if !workflows.installed["visual-diff"] {
			suggestions = append(suggestions, Suggestion{"visual-diff", "Found " + file + ". Preview affected stories before adding screenshot builds.", "ci-kit visual-diff --dry-run --json"})
		}
	}
	if workflows.named && !workflows.installed["ci-doctor"] {
		suggestions = append(suggestions, Suggestion{"ci-doctor", "Preview read-only failure diagnosis for your named Actions workflows.", "ci-kit init --ci-doctor --dry-run --json"})
	}
	if file := markers["release"]; file != "" && !workflows.installed["release"] {
		suggestions = append(suggestions, Suggestion{"release", "Found " + file + ". Check release notes for missing migration guidance.", "ci-kit release --check --json"})
	}
	return presets, detected, suggestions, workflows.pr
}

type workflowSignals struct {
	named           bool
	pr              string
	prLint, prBrief bool
	installed       map[string]bool
}

var ciKitCommand = regexp.MustCompile(`(?m)^[ \t]*(?:\./)?ci-kit[ \t]+(?:--json[ \t]+)?(lint|jev-lint|pr-brief|ci-doctor|visual-diff|release)(?:[ \t]|$)`)

// Only inspect actual steps. Comments and unrelated actions mentioning ci-kit
// should never suppress a new workflow.
func (w *workflowSignals) inspect(root fs.FS, file string) {
	if file == doctorFile || file == ".github/workflows/ci-doctor.yaml" {
		w.installed["ci-doctor"] = true
	}
	data, err := fs.ReadFile(root, file)
	if err != nil {
		return
	}
	var workflow struct {
		Name string
		On   any
		Jobs map[string]struct {
			Steps []struct {
				Uses, Run string
				With      struct{ Command string }
			}
		}
	}
	if yaml.Unmarshal(data, &workflow) != nil {
		return
	}
	w.named = w.named || (workflow.Name != "" && workflow.Name != "CI doctor")
	isPR := hasPRTrigger(workflow.On)
	record := func(tool string) {
		w.installed[tool] = true
		if !isPR {
			return
		}
		switch tool {
		case "lint", "jev-lint":
			w.prLint = true
		case "pr-brief":
			w.prBrief = true
		default:
			return
		}
		if w.pr == "" {
			w.pr = file
		}
	}
	for _, job := range workflow.Jobs {
		for _, step := range job.Steps {
			action, _, _ := strings.Cut(strings.ToLower(step.Uses), "@")
			if action == "liorheber/ci-kit" {
				record(step.With.Command)
			} else if tool, ok := strings.CutPrefix(action, "liorheber/ci-kit/actions/"); ok {
				record(tool)
			}
			for _, match := range ciKitCommand.FindAllStringSubmatch(step.Run, -1) {
				record(match[1])
			}
		}
	}
}

func hasPRTrigger(on any) bool {
	switch value := on.(type) {
	case string:
		return value == "pull_request" || value == "pull_request_target"
	case []any:
		for _, event := range value {
			if hasPRTrigger(event) {
				return true
			}
		}
	case map[string]any:
		for event := range value {
			if hasPRTrigger(event) {
				return true
			}
		}
	}
	return false
}
