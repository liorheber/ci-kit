package initcmd

import (
	"os"
	"path/filepath"

	"github.com/liorheber/ci-kit/internal/config"
)

type Options struct {
	Cwd   string
	Force bool
}

type Result struct {
	OK      bool     `json:"ok"`
	Command string   `json:"command"`
	Wrote   []string `json:"wrote"`
	Skipped []string `json:"skipped"`
	Error   string   `json:"error,omitempty"`
}

const workflowYAML = `name: ci-kit

on:
  pull_request:

permissions:
  contents: read
  pull-requests: write

jobs:
  jev-lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: liorheber/ci-kit/actions/jev-lint@v0.2.0
        with:
          github-token: ${{ github.token }}
          api-key: ${{ secrets.JEV_API_KEY }}

  pr-brief:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: liorheber/ci-kit/actions/pr-brief@v0.2.0
        with:
          github-token: ${{ github.token }}
`

func Run(opt Options) (Result, error) {
	if opt.Cwd == "" {
		opt.Cwd = "."
	}
	result := Result{OK: true, Command: "init", Wrote: []string{}, Skipped: []string{}}
	files := []struct {
		path    string
		content string
	}{
		{".ci-kit.yml", config.DefaultYAML()},
		{filepath.Join(".github", "workflows", "ci-kit.yml"), workflowYAML},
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
		result.Error = "files already exist; pass --force to overwrite"
	}
	return result, nil
}

func Human(result Result) string {
	out := "ci-kit init\n"
	for _, p := range result.Wrote {
		out += "  wrote " + p + "\n"
	}
	for _, p := range result.Skipped {
		out += "  skipped " + p + " (already exists)\n"
	}
	if result.Error != "" {
		out += result.Error + "\n"
	} else {
		out += "Next: edit .ci-kit.yml, then run ci-kit jev-lint or ci-kit pr-brief.\n"
	}
	return out
}
