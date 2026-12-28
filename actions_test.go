package actions_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type compositeAction struct {
	Inputs map[string]struct {
		Default string `yaml:"default"`
	} `yaml:"inputs"`
	Runs struct {
		Using string `yaml:"using"`
		Steps []struct {
			Name  string            `yaml:"name"`
			ID    string            `yaml:"id"`
			Shell string            `yaml:"shell"`
			Env   map[string]string `yaml:"env"`
			Run   string            `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"runs"`
}

func validateCompositeAction(path string, data []byte) error {
	var action compositeAction
	if err := yaml.Unmarshal(data, &action); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	if action.Runs.Using != "composite" {
		return fmt.Errorf("%s: expected runs.using=composite, got %q", path, action.Runs.Using)
	}
	for i, step := range action.Runs.Steps {
		if strings.Contains(step.Run, "${{") {
			stepName := step.Name
			if stepName == "" {
				stepName = fmt.Sprintf("step[%d]", i)
			}
			return fmt.Errorf("%s (%s): run block must not interpolate GitHub Actions expressions (${{ ... }}); bind them via step env instead", path, stepName)
		}
	}
	return nil
}

func compositeActionPaths(t *testing.T) []string {
	t.Helper()
	nested, err := filepath.Glob(filepath.Join("actions", "*", "action.yml"))
	if err != nil {
		t.Fatalf("glob actions/*/action.yml: %v", err)
	}
	paths := append([]string{"action.yml"}, nested...)
	sort.Strings(paths)
	return paths
}

func TestCompositeActionsNoExpressionInRun(t *testing.T) {
	paths := compositeActionPaths(t)
	if len(paths) < 4 {
		t.Fatalf("expected at least 4 composite action files, found %v", paths)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if err := validateCompositeAction(path, data); err != nil {
			t.Error(err)
		}
	}
}

func TestValidateCompositeActionRejectsExpressionInRun(t *testing.T) {
	unsafeYAML := []byte(`
name: unsafe
runs:
  using: composite
  steps:
    - name: Run unsafe
      shell: bash
      run: |
        echo "${{ inputs.title }}"
`)
	if err := validateCompositeAction("unsafe.yml", unsafeYAML); err == nil {
		t.Fatal("expected validateCompositeAction to reject ${{ ... }} inside run block, got nil")
	}

	safeYAML := []byte(`
name: safe
runs:
  using: composite
  steps:
    - name: Run safe
      shell: bash
      env:
        INPUT_TITLE: ${{ inputs.title }}
      run: |
        echo "$INPUT_TITLE"
`)
	if err := validateCompositeAction("safe.yml", safeYAML); err != nil {
		t.Fatalf("expected safe composite action to pass validation, got: %v", err)
	}
}

var ghaExprRe = regexp.MustCompile(`\$\{\{\s*([^}]+?)\s*\}\}`)

func substituteGHAExpressions(s string, ctx map[string]string) string {
	return ghaExprRe.ReplaceAllStringFunc(s, func(match string) string {
		sub := ghaExprRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		return ctx[strings.TrimSpace(sub[1])]
	})
}

func TestCompositeActionsPreventShellInjection(t *testing.T) {
	cases := []struct {
		actionPath   string
		stepName     string
		injectedKey  string
		expectedFlag string
	}{
		{
			actionPath:   "action.yml",
			stepName:     "Run ci-kit",
			injectedKey:  "inputs.command",
			expectedFlag: "",
		},
		{
			actionPath: filepath.Join("actions", "release", "action.yml"),
			stepName:   "Prepare release", injectedKey: "inputs.edit", expectedFlag: "--edit",
		},
		{
			actionPath:   filepath.Join("actions", "ci-doctor", "action.yml"),
			stepName:     "Diagnose workflow",
			injectedKey:  "inputs.fix-branch",
			expectedFlag: "--fix-branch",
		},
		{
			actionPath:   filepath.Join("actions", "pr-brief", "action.yml"),
			stepName:     "Run pr-brief",
			injectedKey:  "inputs.title",
			expectedFlag: "--title",
		},
		{
			actionPath: filepath.Join("actions", "lint", "action.yml"),
			stepName:   "Run lint", injectedKey: "inputs.config", expectedFlag: "--config",
		},
		{
			actionPath:   filepath.Join("actions", "jev-lint", "action.yml"),
			stepName:     "Run jev-lint",
			injectedKey:  "inputs.config",
			expectedFlag: "--config",
		},
		{
			actionPath:   filepath.Join("actions", "visual-diff", "action.yml"),
			stepName:     "Run visual-diff",
			injectedKey:  "inputs.base-dir",
			expectedFlag: "--base-dir",
		},
	}

	for _, tc := range cases {
		t.Run(tc.actionPath, func(t *testing.T) {
			data, err := os.ReadFile(tc.actionPath)
			if err != nil {
				t.Fatalf("read %s: %v", tc.actionPath, err)
			}
			var action compositeAction
			if err := yaml.Unmarshal(data, &action); err != nil {
				t.Fatalf("parse %s: %v", tc.actionPath, err)
			}

			var runStepIdx = -1
			for i, step := range action.Runs.Steps {
				if step.Name == tc.stepName {
					runStepIdx = i
					break
				}
			}
			if runStepIdx < 0 {
				t.Fatalf("step %q not found in %s", tc.stepName, tc.actionPath)
			}
			step := action.Runs.Steps[runStepIdx]

			tmpDir := t.TempDir()
			canaryPath := filepath.Join(tmpDir, "canary")
			argvFile := filepath.Join(tmpDir, "argv.bin")
			stubBin := filepath.Join(tmpDir, "ci-kit-stub")

			stubScript := fmt.Sprintf("#!/usr/bin/env bash\nprintf '%%s\\0' \"$@\" > %q\n", argvFile)
			if err := os.WriteFile(stubBin, []byte(stubScript), 0o755); err != nil {
				t.Fatalf("write stub binary: %v", err)
			}

			marker := fmt.Sprintf("probe$(echo MARKER > %s)", canaryPath)
			ctx := map[string]string{
				"steps.install.outputs.bin":          stubBin,
				"github.event.pull_request.base.sha": marker,
				"github.token":                       "test-token",
				"env.TYPESAFE_API_KEY":               "",
				"env.AI_GATEWAY_API_KEY":             "",
			}
			for inputName, spec := range action.Inputs {
				ctx["inputs."+inputName] = spec.Default
			}
			ctx[tc.injectedKey] = marker

			absActionPath, err := filepath.Abs(tc.actionPath)
			if err != nil {
				t.Fatalf("abs %s: %v", tc.actionPath, err)
			}

			renderedEnv := make([]string, 0, len(step.Env)+3)
			renderedEnv = append(renderedEnv,
				"PATH="+os.Getenv("PATH"),
				"GITHUB_ACTION_PATH="+filepath.Dir(absActionPath),
			)
			for k, v := range step.Env {
				renderedEnv = append(renderedEnv, k+"="+substituteGHAExpressions(v, ctx))
			}
			renderedScript := substituteGHAExpressions(step.Run, ctx)

			cmd := exec.Command("bash", "-e", "-c", renderedScript)
			cmd.Env = renderedEnv
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("bash execution failed: %v\noutput:\n%s", err, string(out))
			}

			if _, err := os.Stat(canaryPath); err == nil {
				t.Fatalf("command injection occurred: canary file %s was created", canaryPath)
			} else if !os.IsNotExist(err) {
				t.Fatalf("stat canary: %v", err)
			}

			rawArgv, err := os.ReadFile(argvFile)
			if err != nil {
				t.Fatalf("read stub argv output: %v", err)
			}
			parts := bytes.Split(bytes.TrimSuffix(rawArgv, []byte{0}), []byte{0})
			var argv []string
			for _, p := range parts {
				argv = append(argv, string(p))
			}

			foundMarker := false
			foundFlagValue := tc.expectedFlag == ""
			for i, arg := range argv {
				if arg == marker {
					foundMarker = true
				}
				if tc.expectedFlag != "" && arg == tc.expectedFlag && i+1 < len(argv) && argv[i+1] == marker {
					foundFlagValue = true
				}
			}
			if !foundMarker {
				t.Fatalf("expected literal marker %q in argv, got %q", marker, argv)
			}
			if !foundFlagValue {
				t.Fatalf("expected %s %q in argv, got %q", tc.expectedFlag, marker, argv)
			}
		})
	}
}

func TestActionReleaseSelection(t *testing.T) {
	for _, path := range compositeActionPaths(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var action compositeAction
		if err := yaml.Unmarshal(data, &action); err != nil {
			t.Fatal(err)
		}
		ok := false
		for _, step := range action.Runs.Steps {
			if step.ID == "install" {
				ok = step.Env["CI_KIT_ACTION_REF"] == "${{ github.action_ref }}" &&
					step.Env["CI_KIT_VERSION"] == "${{ inputs.version }}"
			}
		}
		if !ok {
			t.Errorf("%s must pass its action ref and explicit version to the installer", path)
		}
	}
}
