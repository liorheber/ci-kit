package actions_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Run the composite script with a local argv recorder. The job must stay
// read-only, so the action takes no token, key or comment input.
func TestTestCheckAction(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux runner")
	}
	raw, err := os.ReadFile("actions/test-check/action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var action compositeAction
	if err := yaml.Unmarshal(raw, &action); err != nil {
		t.Fatal(err)
	}
	for _, unsafe := range []string{"token", "api-key", "comment", "secrets."} {
		if strings.Contains(strings.ToLower(string(raw)), unsafe) {
			t.Fatalf("the action must not accept %q", unsafe)
		}
	}
	readme, err := os.ReadFile("actions/test-check/README.md")
	if err != nil {
		t.Fatal(err)
	}
	for name := range action.Inputs {
		if !strings.Contains(string(readme), "`"+name+"`") {
			t.Errorf("undocumented input %s", name)
		}
	}
	step := action.Runs.Steps[len(action.Runs.Steps)-1]
	if step.ID != "check" {
		t.Fatal("missing check step")
	}
	const hostile = "npm ci && echo '$(touch canary)'"
	defaults := []string{"--cwd", ".", "--timeout", "10m", "--base", "abc", "--head", "def"}
	for _, tc := range []struct {
		name   string
		inputs map[string]string
		want   []string
		code   int
	}{
		{"defaults", nil, defaults, 0},
		{"strict", map[string]string{"strict": "true", "repeat": "5"}, append(slices.Clone(defaults), "--repeat", "5", "--strict"), 1},
		{"runner", map[string]string{"setup": hostile, "command": "rspec {files}", "tests": "spec/**/*_spec.rb\n\nmore tests/*.rb"},
			append(slices.Clone(defaults), "--setup", hostile, "--command", "rspec {files}", "--tests", "spec/**/*_spec.rb", "--tests", "more tests/*.rb"), 0},
		{"paths", map[string]string{"working-directory": "my app", "timeout": "20m", "config": "ci rules/$(touch canary).yml", "report-dir": "my dir"},
			[]string{"--cwd", "my app", "--timeout", "20m", "--base", "abc", "--head", "def", "--config", "ci rules/$(touch canary).yml", "--report-dir", "my dir"}, 0},
		{"invalid", map[string]string{"strict": "yes"}, nil, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "ci-kit")
			const stub = `#!/bin/bash
set -eu
printf '%s\0' "$@" >args
echo full-report
if [[ " $* " == *" --strict "* ]]; then exit 1; fi
`
			if err := os.WriteFile(bin, []byte(stub), 0700); err != nil {
				t.Fatal(err)
			}
			ctx := map[string]string{"steps.install.outputs.bin": bin}
			for name, input := range action.Inputs {
				ctx["inputs."+name] = input.Default
			}
			ctx["inputs.base"], ctx["inputs.head"] = "abc", "def"
			for name, v := range tc.inputs {
				ctx["inputs."+name] = v
			}
			cmd := exec.Command("bash", "-e", "-c", step.Run)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
			for name, v := range step.Env {
				cmd.Env = append(cmd.Env, name+"="+substituteGHAExpressions(v, ctx))
			}
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || strings.Contains(string(out), "full-report") {
				t.Fatalf("want exit %d, got %v %q", tc.code, err, out)
			}
			if _, err := os.Stat(filepath.Join(dir, "canary")); !os.IsNotExist(err) {
				t.Fatal("evaluated an input as shell code")
			}
			args, err := os.ReadFile(filepath.Join(dir, "args"))
			if tc.want == nil {
				if !os.IsNotExist(err) {
					t.Fatal("invalid input reached the command")
				}
				return
			}
			want := append([]string{"test-check", "--json", "--summary"}, tc.want...)
			if err != nil || !slices.Equal(strings.Split(strings.TrimSuffix(string(args), "\x00"), "\x00"), want) {
				t.Fatalf("want %q, got %q (%v)", want, args, err)
			}
		})
	}
}
