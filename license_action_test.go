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

// Exercise the actual composite script with a local argv recorder. No provider
// or repository token is available to either process.
func TestLicenseAction(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux runner")
	}
	raw, err := os.ReadFile("actions/license/action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var action compositeAction
	if err := yaml.Unmarshal(raw, &action); err != nil {
		t.Fatal(err)
	}
	if action.Inputs["base"].Default != "${{ github.event.pull_request.base.sha }}" {
		t.Fatal("expected pull request base by default")
	}
	i := -1
	for idx, step := range action.Runs.Steps {
		if step.ID == "scan" {
			i = idx
		}
	}
	if i < 0 {
		t.Fatal("missing scan step")
	}
	step := action.Runs.Steps[i]
	const path = "ci rules/$(touch canary).yaml"
	for _, tc := range []struct {
		name     string
		eligible bool
		inputs   map[string]string
		want     []string
		code     int
	}{
		{"offline", true, nil, []string{"--base", "abc", "--offline"}, 0},
		{"fork", false, map[string]string{"ai": "true"}, []string{"--base", "abc", "--offline"}, 0},
		{"ai", true, map[string]string{"ai": "true", "provider": "vercel", "max-requests": "3"}, []string{"--base", "abc", "--ai", "--provider", "vercel", "--max-requests", "3"}, 0},
		{"findings", true, map[string]string{"strict": "true", "config": path}, []string{"--base", "abc", "--config", path, "--strict", "--offline"}, 1},
		{"full", false, map[string]string{"base": "", "notices": "draft.md", "report-dir": "my dir"}, []string{"--report-dir", "my dir", "--notices", "draft.md", "--offline"}, 0},
		{"invalid", true, map[string]string{"ai": "yes"}, nil, 2},
		{"invalid strict", true, map[string]string{"strict": "1"}, nil, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "ci-kit")
			const stub = `#!/bin/bash
set -eu
if [[ " $* " == *" --offline "* ]]; then
  [[ -z "${TYPESAFE_API_KEY+x}${JEV_API_KEY+x}${AI_GATEWAY_API_KEY+x}" ]] || exit 99
fi
printf '%s\0' "$@" >args
echo private-inventory
if [[ " $* " == *" --strict "* ]]; then exit 1; fi
`
			if err := os.WriteFile(bin, []byte(stub), 0700); err != nil {
				t.Fatal(err)
			}
			ctx := map[string]string{"steps.install.outputs.bin": bin, "github.event.pull_request.base.sha": "abc"}
			for name, input := range action.Inputs {
				ctx["inputs."+name] = substituteGHAExpressions(input.Default, ctx)
			}
			for name, v := range tc.inputs {
				ctx["inputs."+name] = v
			}
			cmd := exec.Command("bash", "-e", "-c", step.Run)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
			for name, v := range step.Env {
				value := substituteGHAExpressions(v, ctx)
				if name == "AI_ELIGIBLE" && tc.eligible {
					value = "true"
				}
				cmd.Env = append(cmd.Env, name+"="+value)
			}
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || strings.Contains(string(out), "private-inventory") {
				t.Fatalf("want exit %d, got %v %q", tc.code, err, out)
			}
			if _, err := os.Stat(filepath.Join(dir, "canary")); !os.IsNotExist(err) {
				t.Fatal("evaluated a config path as shell code")
			}
			args, err := os.ReadFile(filepath.Join(dir, "args"))
			if tc.want == nil {
				if !os.IsNotExist(err) {
					t.Fatal("invalid input reached scanner")
				}
				return
			}
			want := append([]string{"license", "--json", "--summary"}, tc.want...)
			if err != nil || !slices.Equal(strings.Split(strings.TrimSuffix(string(args), "\x00"), "\x00"), want) {
				t.Fatalf("want %q, got %q (%v)", want, args, err)
			}
		})
	}
}
