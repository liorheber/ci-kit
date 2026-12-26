package initcmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/liorheber/ci-kit/internal/config"
)

type Options struct {
	Cwd                    string
	Force                  bool
	CIDoctor, Remember, AI bool
	RetentionDays          int
}

type Result struct {
	OK       bool     `json:"ok"`
	Command  string   `json:"command"`
	Wrote    []string `json:"wrote"`
	Skipped  []string `json:"skipped"`
	Presets  []string `json:"presets,omitempty"`
	Detected []string `json:"detected,omitempty"`
	Error    string   `json:"error,omitempty"`
}

const workflowYAML = `name: ci-kit

on:
  pull_request:

permissions:
  contents: read
  pull-requests: write

jobs:
  # Pin the ci-kit actions to a reviewed commit before supplying secrets.
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: liorheber/ci-kit/actions/lint@main
        with:
          github-token: ${{ github.token }}
        env:
          TYPESAFE_API_KEY: ${{ secrets.TYPESAFE_API_KEY }}
          JEV_API_KEY: ${{ secrets.JEV_API_KEY }}
          AI_GATEWAY_API_KEY: ${{ secrets.AI_GATEWAY_API_KEY }}

  pr-brief:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: liorheber/ci-kit/actions/pr-brief@main
        with:
          github-token: ${{ github.token }}
`

func Detect(cwd string) (presets []string, detected []string) {
	has := func(rel string) bool {
		_, err := os.Stat(filepath.Join(cwd, rel))
		return err == nil
	}
	add := func(preset, reason string) {
		for _, existing := range presets {
			if existing == preset {
				detected = append(detected, reason)
				return
			}
		}
		presets = append(presets, preset)
		detected = append(detected, reason)
	}

	if has("go.mod") {
		add("go", "go.mod")
	}
	if has("package.json") {
		add("typescript", "package.json")
	}
	if hasMigrations(cwd) {
		add("migrations", "SQL or migration files")
	}
	if has(".github/workflows") {
		add("ci-workflows", ".github/workflows")
	}
	if hasStorybook(cwd) {
		detected = append(detected, "Storybook config")
	}
	add("security", "baseline security preset")
	return presets, detected
}

func hasMigrations(cwd string) bool {
	candidates := []string{"migrations", "migrate", "db/migrations", "db/migrate", "sql"}
	for _, rel := range candidates {
		if info, err := os.Stat(filepath.Join(cwd, rel)); err == nil && info.IsDir() {
			return true
		}
	}
	found := false
	_ = filepath.Walk(cwd, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			base := info.Name()
			if base == ".git" || base == "node_modules" || base == "vendor" || base == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(info.Name()), ".sql") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func hasStorybook(cwd string) bool {
	candidates := []string{
		".storybook",
		"storybook",
		".storybook/main.ts",
		".storybook/main.js",
		"storybook/main.ts",
	}
	for _, rel := range candidates {
		if _, err := os.Stat(filepath.Join(cwd, rel)); err == nil {
			return true
		}
	}
	return false
}

func Run(opt Options) (Result, error) {
	if opt.Cwd == "" {
		opt.Cwd = "."
	}
	type scaffold struct{ path, content string }
	var files []scaffold
	result := Result{OK: true, Command: "init", Wrote: []string{}, Skipped: []string{}}
	if opt.AI && !opt.CIDoctor {
		return Result{}, errors.New("--ai requires --ci-doctor")
	}
	if opt.RetentionDays < 0 || opt.RetentionDays > 36500 || opt.RetentionDays != 0 && (!opt.CIDoctor || !opt.Remember) {
		return Result{}, errors.New("--retention-days requires --ci-doctor --remember and a value from 0 to 36500")
	}
	if opt.CIDoctor {
		body, names, err := doctorWorkflow(opt)
		if err != nil {
			return Result{}, err
		}
		result.Detected = names
		files = []scaffold{{doctorFile, body}}
	} else {
		if opt.Remember {
			return Result{}, errors.New("--remember requires --ci-doctor")
		}
		result.Presets, result.Detected = Detect(opt.Cwd)
		files = []scaffold{
			{".ci-kit.yml", config.ScaffoldYAML(result.Presets)},
			{filepath.Join(".github", "workflows", "ci-kit.yml"), workflowYAML},
		}
	}
	for _, file := range files {
		full := filepath.Join(opt.Cwd, file.path)
		if _, err := os.Stat(full); err == nil && !opt.Force {
			result.Skipped = append(result.Skipped, file.path)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return result, err
		}
		if err := os.WriteFile(full, []byte(file.content), 0o644); err != nil {
			return result, err
		}
		result.Wrote = append(result.Wrote, file.path)
	}
	if len(result.Wrote) == 0 && len(result.Skipped) > 0 {
		result.OK = false
		result.Error = "files already exist; pass --force to overwrite"
	}
	return result, nil
}

func Human(result Result) string {
	out := "ci-kit init\n"
	if len(result.Presets) > 0 {
		out += "  presets " + strings.Join(result.Presets, ", ") + "\n"
	}
	for _, p := range result.Wrote {
		out += "  wrote " + p + "\n"
	}
	for _, p := range result.Skipped {
		out += "  skipped " + p + " (already exists)\n"
	}
	if result.Error != "" {
		out += result.Error + "\n"
	} else if len(result.Wrote) == 1 && result.Wrote[0] == doctorFile {
		out += "  workflows " + strings.Join(result.Detected, ", ") + "\nReview the workflow names and permissions, then commit the file on the default branch.\n"
	} else {
		out += "Next: edit .ci-kit.yml, then run ci-kit lint or ci-kit pr-brief.\n"
	}
	return out
}
