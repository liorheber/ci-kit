package initcmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const doctorFile = ".github/workflows/ci-doctor.yml"

// Use an explicit list so the watchdog cannot react to its own completion.
func doctorWorkflow(opt Options) (string, []string, error) {
	dir := filepath.Join(opt.Cwd, ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return "", nil, err
	}
	var names []string
	seen := map[string]bool{"CI doctor": true}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || entry.Name() == "ci-doctor.yml" {
			continue
		}
		if ext := filepath.Ext(entry.Name()); ext != ".yml" && ext != ".yaml" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return "", nil, err
		}
		var workflow struct {
			Name string `yaml:"name"`
		}
		if err := yaml.Unmarshal(data, &workflow); err != nil {
			return "", nil, fmt.Errorf("read workflow %s: %w", entry.Name(), err)
		}
		if workflow.Name != "" && !seen[workflow.Name] {
			names = append(names, workflow.Name)
			seen[workflow.Name] = true
		}
	}
	var header string
	if len(names) == 0 {
		header = "    # Replace CI with a workflow name before enabling this file.\n"
		names = []string{"CI"}
	}
	encoded, err := json.Marshal(names)
	if err != nil {
		return "", nil, err
	}
	permissions, memory := "read", "read"
	condition := "github.event.workflow_run.conclusion == 'failure' || github.event.workflow_run.conclusion == 'timed_out'"
	if opt.Remember {
		permissions, memory = "write", "write"
		condition = "github.event.workflow_run.head_repository.full_name == github.repository && contains(fromJSON('[\"failure\",\"timed_out\",\"success\"]'), github.event.workflow_run.conclusion)"
	}
	var inputs string
	if opt.RetentionDays > 0 {
		inputs += fmt.Sprintf("          retention-days: '%d'\n", opt.RetentionDays)
	}
	if opt.AI {
		if !opt.Remember {
			condition = "github.event.workflow_run.head_repository.full_name == github.repository && (" + condition + ")"
		}
		inputs += `          ai: 'true'
          openai-api-key: ${{ secrets.OPENAI_API_KEY }}
          anthropic-api-key: ${{ secrets.ANTHROPIC_API_KEY }}
          typesafe-api-key: ${{ secrets.TYPESAFE_API_KEY || secrets.JEV_API_KEY }}
          ai-gateway-api-key: ${{ secrets.AI_GATEWAY_API_KEY }}
`
	}
	return fmt.Sprintf(`name: CI doctor

on:
  workflow_run:
%s    workflows: %s
    types: [completed]

permissions:
  actions: read
  contents: %s

jobs:
  diagnose:
    if: %s
    runs-on: ubuntu-latest
    steps:
      # Never check out the triggering branch in this privileged workflow.
      - uses: actions/setup-go@40f1582b2485089dde7abd97c1529aa768e1baff # v5.6.0
        with:
          go-version: '1.22'
          cache: false
      - uses: liorheber/ci-kit/actions/ci-doctor@main
        with:
          memory: %s
%s`, header, encoded, permissions, condition, memory, inputs), names, nil
}
