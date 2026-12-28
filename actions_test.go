package actions_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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

type actionStepResult struct {
	exitCode int
	output   string
	argv     []string
	invoked  bool
}

func runCompositeActionStep(
	t *testing.T,
	actionPath string,
	stepName string,
	inputs map[string]string,
	ctxOverrides map[string]string,
	extraEnv map[string]string,
	stubHelp string,
) actionStepResult {
	t.Helper()

	data, err := os.ReadFile(actionPath)
	if err != nil {
		t.Fatalf("read %s: %v", actionPath, err)
	}
	var action compositeAction
	if err := yaml.Unmarshal(data, &action); err != nil {
		t.Fatalf("parse %s: %v", actionPath, err)
	}

	stepIdx := -1
	for i, step := range action.Runs.Steps {
		if step.Name == stepName {
			stepIdx = i
			break
		}
	}
	if stepIdx < 0 {
		t.Fatalf("step %q not found in %s", stepName, actionPath)
	}
	step := action.Runs.Steps[stepIdx]

	absActionPath, err := filepath.Abs(actionPath)
	if err != nil {
		t.Fatalf("abs %s: %v", actionPath, err)
	}

	tmpDir := t.TempDir()
	argvFile := filepath.Join(tmpDir, "argv.bin")
	stubBin := filepath.Join(tmpDir, "ci-kit-stub")
	stubScript := `#!/usr/bin/env bash
set -eu
if [[ "${2:-}" == "--help" ]]; then
  printf '%s\n' "${STUB_HELP_OUTPUT:-}"
  exit 0
fi
printf '%s\0' "$@" > "$STUB_ARGV_FILE"
`
	if err := os.WriteFile(stubBin, []byte(stubScript), 0o755); err != nil {
		t.Fatalf("write stub binary: %v", err)
	}

	ctx := map[string]string{
		"steps.install.outputs.bin":      stubBin,
		"github.token":                   "test-token",
		"github.event.workflow_run.id":   "12345",
		"job.check_run_id":               "67890",
		"env.TYPESAFE_API_KEY":           "",
		"env.AI_GATEWAY_API_KEY":         "",
	}
	for k, v := range ctxOverrides {
		ctx[k] = v
	}
	for inputName, spec := range action.Inputs {
		ctx["inputs."+inputName] = substituteGHAExpressions(spec.Default, ctx)
	}
	for inputName, v := range inputs {
		ctx["inputs."+inputName] = v
	}

	envMap := map[string]string{
		"PATH":               os.Getenv("PATH"),
		"GITHUB_ACTION_PATH": filepath.Dir(absActionPath),
		"GITHUB_REPOSITORY":  "liorheber/ci-kit",
		"GITHUB_RUN_ID":      "99999",
		"STUB_ARGV_FILE":     argvFile,
		"STUB_HELP_OUTPUT":   stubHelp,
	}
	for k, v := range step.Env {
		envMap[k] = substituteGHAExpressions(v, ctx)
	}
	for k, v := range extraEnv {
		envMap[k] = v
	}

	renderedEnv := make([]string, 0, len(envMap))
	for k, v := range envMap {
		renderedEnv = append(renderedEnv, k+"="+v)
	}
	renderedScript := substituteGHAExpressions(step.Run, ctx)

	cmd := exec.Command("bash", "-e", "-c", renderedScript)
	cmd.Env = renderedEnv
	out, _ := cmd.CombinedOutput()

	exitCode := -1
	if cmd.ProcessState != nil {
		exitCode = cmd.ProcessState.ExitCode()
	}

	res := actionStepResult{
		exitCode: exitCode,
		output:   string(out),
	}
	if rawArgv, err := os.ReadFile(argvFile); err == nil {
		res.invoked = true
		if len(rawArgv) > 0 {
			parts := bytes.Split(bytes.TrimSuffix(rawArgv, []byte{0}), []byte{0})
			for _, p := range parts {
				res.argv = append(res.argv, string(p))
			}
		}
	} else if !os.IsNotExist(err) {
		t.Fatalf("read stub argv output: %v", err)
	}
	return res
}

func hasFlagValue(argv []string, flag, value string) bool {
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == flag && argv[i+1] == value {
			return true
		}
	}
	return false
}

func TestCompositeActionsSummaryGating(t *testing.T) {
	const (
		goFlagSummaryHelp = "Usage:\n  -json\n    \tprint JSON\n  -summary\n    \tappend the review to GITHUB_STEP_SUMMARY\n"
		doubleDashHelp    = "Usage:\n  --summary  append the review to GITHUB_STEP_SUMMARY\n"
		noSummaryHelp     = "Usage:\n  -json\n    \tprint JSON\n"
	)

	actions := []struct {
		name            string
		actionPath      string
		stepName        string
		inputs          map[string]string
		supportsSummary bool
	}{
		{
			name:            "actions/lint",
			actionPath:      filepath.Join("actions", "lint", "action.yml"),
			stepName:        "Run lint",
			inputs:          map[string]string{"version": "v0.5.0"},
			supportsSummary: true,
		},
		{
			name:            "actions/pr-brief",
			actionPath:      filepath.Join("actions", "pr-brief", "action.yml"),
			stepName:        "Run pr-brief",
			inputs:          map[string]string{"version": "v0.5.0"},
			supportsSummary: true,
		},
		{
			name:            "actions/visual-diff",
			actionPath:      filepath.Join("actions", "visual-diff", "action.yml"),
			stepName:        "Run visual-diff",
			inputs:          map[string]string{"version": "v0.5.0"},
			supportsSummary: true,
		},
		{
			name:            "actions/release",
			actionPath:      filepath.Join("actions", "release", "action.yml"),
			stepName:        "Prepare release",
			inputs:          map[string]string{"version": "v0.5.0"},
			supportsSummary: true,
		},
		{
			name:            "actions/ci-doctor",
			actionPath:      filepath.Join("actions", "ci-doctor", "action.yml"),
			stepName:        "Diagnose workflow",
			inputs:          map[string]string{"version": "v0.5.0"},
			supportsSummary: true,
		},
		{
			name:            "actions/jev-lint",
			actionPath:      filepath.Join("actions", "jev-lint", "action.yml"),
			stepName:        "Run jev-lint",
			inputs:          map[string]string{"version": "v0.5.0"},
			supportsSummary: false,
		},
		{
			name:            "action.yml/lint",
			actionPath:      "action.yml",
			stepName:        "Run ci-kit",
			inputs:          map[string]string{"command": "lint", "version": "v0.5.0"},
			supportsSummary: true,
		},
		{
			name:            "action.yml/pr-brief",
			actionPath:      "action.yml",
			stepName:        "Run ci-kit",
			inputs:          map[string]string{"command": "pr-brief", "version": "v0.5.0"},
			supportsSummary: true,
		},
		{
			name:            "action.yml/visual-diff",
			actionPath:      "action.yml",
			stepName:        "Run ci-kit",
			inputs:          map[string]string{"command": "visual-diff", "version": "v0.5.0"},
			supportsSummary: true,
		},
		{
			name:            "action.yml/release",
			actionPath:      "action.yml",
			stepName:        "Run ci-kit",
			inputs:          map[string]string{"command": "release", "version": "v0.5.0"},
			supportsSummary: true,
		},
		{
			name:            "action.yml/ci-doctor",
			actionPath:      "action.yml",
			stepName:        "Run ci-kit",
			inputs:          map[string]string{"command": "ci-doctor", "version": "v0.5.0"},
			supportsSummary: true,
		},
	}

	modes := []struct {
		name        string
		stepSummary string
		helpOutput  string
		wantSummary bool
	}{
		{
			name:        "summary_set_and_single_dash_help",
			stepSummary: "/tmp/step-summary.md",
			helpOutput:  goFlagSummaryHelp,
			wantSummary: true,
		},
		{
			name:        "summary_set_and_double_dash_help",
			stepSummary: "/tmp/step-summary.md",
			helpOutput:  doubleDashHelp,
			wantSummary: true,
		},
		{
			name:        "summary_empty",
			stepSummary: "",
			helpOutput:  goFlagSummaryHelp,
			wantSummary: false,
		},
		{
			name:        "binary_omits_summary",
			stepSummary: "/tmp/step-summary.md",
			helpOutput:  noSummaryHelp,
			wantSummary: false,
		},
	}

	for _, tc := range actions {
		for _, mode := range modes {
			t.Run(tc.name+"/"+mode.name, func(t *testing.T) {
				res := runCompositeActionStep(
					t,
					tc.actionPath,
					tc.stepName,
					tc.inputs,
					nil,
					map[string]string{"GITHUB_STEP_SUMMARY": mode.stepSummary},
					mode.helpOutput,
				)
				if res.exitCode != 0 {
					t.Fatalf("expected exit 0, got %d\noutput:\n%s", res.exitCode, res.output)
				}
				if !res.invoked {
					t.Fatalf("expected stub binary to be invoked")
				}
				want := tc.supportsSummary && mode.wantSummary
				got := slices.Contains(res.argv, "--summary")
				if got != want {
					t.Fatalf("expected --summary=%v, got argv=%q", want, res.argv)
				}
			})
		}
	}

	t.Run("action.yml/jev-lint/no_summary_flag", func(t *testing.T) {
		res := runCompositeActionStep(
			t,
			"action.yml",
			"Run ci-kit",
			map[string]string{"command": "jev-lint", "version": "v0.5.0"},
			nil,
			map[string]string{"GITHUB_STEP_SUMMARY": "/tmp/step-summary.md"},
			noSummaryHelp,
		)
		if res.exitCode != 0 {
			t.Fatalf("expected exit 0, got %d\noutput:\n%s", res.exitCode, res.output)
		}
		if slices.Contains(res.argv, "--summary") {
			t.Fatalf("expected jev-lint to omit --summary, got argv=%q", res.argv)
		}
	})
}

func TestCompositeActionsStrictBooleanValidation(t *testing.T) {
	cases := []struct {
		actionPath string
		stepName   string
		boolInputs []string
	}{
		{
			actionPath: filepath.Join("actions", "visual-diff", "action.yml"),
			stepName:   "Run visual-diff",
			boolInputs: []string{"fail-on-diff", "fail-on-no-targets", "publish-assets", "include-aa", "all", "ai"},
		},
		{
			actionPath: filepath.Join("actions", "lint", "action.yml"),
			stepName:   "Run lint",
			boolInputs: []string{"publish-assets", "offline", "explain", "comment", "zero-data-retention", "fail-on-warning"},
		},
		{
			actionPath: filepath.Join("actions", "pr-brief", "action.yml"),
			stepName:   "Run pr-brief",
			boolInputs: []string{"publish-assets", "ai"},
		},
		{
			actionPath: filepath.Join("actions", "release", "action.yml"),
			stepName:   "Prepare release",
			boolInputs: []string{"comment", "publish-assets", "ai", "check", "labels", "draft"},
		},
		{
			actionPath: filepath.Join("actions", "ci-doctor", "action.yml"),
			stepName:   "Diagnose workflow",
			boolInputs: []string{"ai", "source", "apply"},
		},
		{
			actionPath: filepath.Join("actions", "jev-lint", "action.yml"),
			stepName:   "Run jev-lint",
			boolInputs: []string{"fail-on-warning"},
		},
	}

	invalidValues := []struct {
		name  string
		value string
	}{
		{name: "capitalized_True", value: "True"},
		{name: "yes", value: "yes"},
		{name: "one", value: "1"},
		{name: "empty", value: ""},
	}

	for _, tc := range cases {
		for _, inputName := range tc.boolInputs {
			for _, bad := range invalidValues {
				t.Run(tc.actionPath+"/"+inputName+"/"+bad.name, func(t *testing.T) {
					res := runCompositeActionStep(
						t,
						tc.actionPath,
						tc.stepName,
						map[string]string{inputName: bad.value},
						nil,
						nil,
						"",
					)
					if res.exitCode != 2 {
						t.Fatalf("expected exit 2 for %s=%q, got %d\noutput:\n%s", inputName, bad.value, res.exitCode, res.output)
					}
					if !strings.Contains(res.output, inputName) {
						t.Fatalf("expected error output to name %q, got %q", inputName, res.output)
					}
					if res.invoked {
						t.Fatalf("expected stub binary not to be invoked on invalid %s=%q, got argv=%q", inputName, bad.value, res.argv)
					}
					if slices.Contains(res.argv, "--fail-on-diff=false") || slices.Contains(res.argv, "--fail-on-no-targets=false") {
						t.Fatalf("unexpected fail-open flag emitted: %q", res.argv)
					}
				})
			}
		}
	}
}

func TestCompositeActionsPRHeadSHAFallback(t *testing.T) {
	const (
		prHeadSHA    = "deadbeef1234567890abcdef1234567890abcdef"
		explicitHead = "cafebabe00000000000000000000000000000000"
	)

	cases := []struct {
		name          string
		actionPath    string
		stepName      string
		baseInputs    map[string]string
		hasHeadInput  bool
	}{
		{
			name:         "actions/jev-lint",
			actionPath:   filepath.Join("actions", "jev-lint", "action.yml"),
			stepName:     "Run jev-lint",
			hasHeadInput: true,
		},
		{
			name:         "actions/lint",
			actionPath:   filepath.Join("actions", "lint", "action.yml"),
			stepName:     "Run lint",
			hasHeadInput: true,
		},
		{
			name:         "actions/pr-brief",
			actionPath:   filepath.Join("actions", "pr-brief", "action.yml"),
			stepName:     "Run pr-brief",
			hasHeadInput: true,
		},
		{
			name:         "actions/visual-diff",
			actionPath:   filepath.Join("actions", "visual-diff", "action.yml"),
			stepName:     "Run visual-diff",
			hasHeadInput: true,
		},
		{
			name:       "action.yml/lint",
			actionPath: "action.yml",
			stepName:   "Run ci-kit",
			baseInputs: map[string]string{"command": "lint"},
		},
		{
			name:       "action.yml/jev-lint",
			actionPath: "action.yml",
			stepName:   "Run ci-kit",
			baseInputs: map[string]string{"command": "jev-lint"},
		},
		{
			name:       "action.yml/pr-brief",
			actionPath: "action.yml",
			stepName:   "Run ci-kit",
			baseInputs: map[string]string{"command": "pr-brief"},
		},
		{
			name:       "action.yml/visual-diff",
			actionPath: "action.yml",
			stepName:   "Run ci-kit",
			baseInputs: map[string]string{"command": "visual-diff"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/fallback_to_pr_head_sha", func(t *testing.T) {
			inputs := map[string]string{}
			for k, v := range tc.baseInputs {
				inputs[k] = v
			}
			if tc.hasHeadInput {
				inputs["head"] = ""
			}
			res := runCompositeActionStep(
				t,
				tc.actionPath,
				tc.stepName,
				inputs,
				map[string]string{"github.event.pull_request.head.sha": prHeadSHA},
				nil,
				"",
			)
			if res.exitCode != 0 {
				t.Fatalf("expected exit 0, got %d\noutput:\n%s", res.exitCode, res.output)
			}
			if !hasFlagValue(res.argv, "--head", prHeadSHA) {
				t.Fatalf("expected --head %s in argv, got %q", prHeadSHA, res.argv)
			}
		})

		t.Run(tc.name+"/omit_head_when_empty", func(t *testing.T) {
			inputs := map[string]string{}
			for k, v := range tc.baseInputs {
				inputs[k] = v
			}
			if tc.hasHeadInput {
				inputs["head"] = ""
			}
			res := runCompositeActionStep(
				t,
				tc.actionPath,
				tc.stepName,
				inputs,
				map[string]string{"github.event.pull_request.head.sha": ""},
				nil,
				"",
			)
			if res.exitCode != 0 {
				t.Fatalf("expected exit 0, got %d\noutput:\n%s", res.exitCode, res.output)
			}
			if slices.Contains(res.argv, "--head") {
				t.Fatalf("expected --head to be omitted when head and PR_HEAD_SHA are empty, got %q", res.argv)
			}
		})

		if tc.hasHeadInput {
			t.Run(tc.name+"/explicit_head_overrides_pr_head_sha", func(t *testing.T) {
				inputs := map[string]string{"head": explicitHead}
				for k, v := range tc.baseInputs {
					inputs[k] = v
				}
				res := runCompositeActionStep(
					t,
					tc.actionPath,
					tc.stepName,
					inputs,
					map[string]string{"github.event.pull_request.head.sha": prHeadSHA},
					nil,
					"",
				)
				if res.exitCode != 0 {
					t.Fatalf("expected exit 0, got %d\noutput:\n%s", res.exitCode, res.output)
				}
				if !hasFlagValue(res.argv, "--head", explicitHead) {
					t.Fatalf("expected --head %s in argv, got %q", explicitHead, res.argv)
				}
			})
		}
	}
}
