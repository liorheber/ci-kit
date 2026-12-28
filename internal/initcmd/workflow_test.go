package initcmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/config"
	"gopkg.in/yaml.v3"
)

func TestPreviewApplyAndUpgrade(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"OPENAI_API_KEY", "JEV_API_KEY", "AI_GATEWAY_API_KEY", "ANTHROPIC_API_KEY", "TYPESAFE_API_KEY"} {
		t.Setenv(key, "never-print-this-key")
	}
	for _, ai := range []bool{false, true} {
		opt := Options{Cwd: dir, AI: ai, DryRun: true}
		plan, err := Run(opt)
		if err != nil || !plan.DryRun || len(plan.Wrote) != 0 || len(plan.Files) != 2 {
			t.Fatal(plan, err)
		}
		raw, err := json.Marshal(plan)
		if err != nil || strings.Contains(string(raw)+Human(plan), "never-print-this-key") {
			t.Fatal("setup leaked a value or failed to encode")
		}
		if !ai {
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 || plan.LocalProviders != nil || plan.Files[1].Action != "create" {
				t.Fatal(entries, plan, err)
			}
		} else if plan.LocalProviders["advice"] != "openai" || plan.LocalProviders["scoring"] != "typesafe" || plan.LocalProviders["lint"] != "vercel" || plan.Files[1].Action != "replace" || plan.Files[0].Action != "keep" {
			t.Fatal(plan)
		}
		opt.DryRun = false
		result, err := Run(opt)
		if err != nil || !slices.Contains(result.Wrote, prFile) || (ai && len(result.Wrote) != 1) {
			t.Fatal(result, err)
		}
		for _, f := range plan.Files {
			content, err := os.ReadFile(filepath.Join(dir, f.Path))
			if err != nil || string(content) != f.Preview {
				t.Fatal(f.Path, err)
			}
		}
		again, err := Run(opt)
		if err != nil || !again.OK || len(again.Skipped) != 2 || len(again.Wrote) > 0 {
			t.Fatal(again, err)
		}
	}
}

func TestKeepExistingPolicyAndCustomWorkflow(t *testing.T) {
	for _, workflow := range []string{prFile, ".github/workflows/custom.yaml"} {
		dir := t.TempDir()
		const policy = ".github/jev-lint.yaml"
		repoFile(t, dir, policy, "presets: [security]\n# private note")
		repoFile(t, dir, workflow, offlineWorkflow+"# private note\n")
		result, err := Run(Options{Cwd: dir, AI: true})
		if err != nil || len(result.Wrote) > 0 || !slices.Equal(result.Skipped, []string{policy, workflow}) || len(result.Suggestions) == 0 {
			t.Fatal(result, err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".ci-kit.yml")); !os.IsNotExist(err) {
			t.Fatal("legacy policy shadowed")
		}
		plan, err := Run(Options{Cwd: dir, AI: true, DryRun: true})
		raw, _ := json.Marshal(plan)
		if err != nil || strings.Contains(string(raw), "private note") || plan.Files[1].Action != "keep" {
			t.Fatal(plan, err)
		}
	}
}

func TestRefuseLinkedOutputBeforeWriting(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(root, ".github")); err != nil {
		t.Skip(err)
	}
	for _, force := range []bool{false, true} {
		if _, err := Run(Options{Cwd: root, Force: force}); err == nil {
			t.Fatal("accepted linked path")
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".ci-kit.yml")); !os.IsNotExist(err) {
		t.Fatal("partial setup")
	}
}

func TestStandalonePRWorkflows(t *testing.T) {
	type step struct {
		Uses, Run, If string
		With          map[string]string
	}
	type jobSpec struct {
		Permissions, Env map[string]string
		Needs            any
		Steps            []step
	}
	for _, ai := range []bool{false, true} {
		var workflow struct {
			On          string
			Permissions map[string]string
			Jobs        map[string]jobSpec
		}
		body := prWorkflow(ai)
		if err := yaml.Unmarshal([]byte(body), &workflow); err != nil {
			t.Fatal(err)
		}
		job, release := workflow.Jobs["review"], workflow.Jobs["release"]
		if workflow.On != "pull_request" || workflow.Permissions["contents"] != "read" || workflow.Permissions["actions"] != "read" || workflow.Permissions["pull-requests"] != "write" || len(workflow.Permissions) != 3 || len(job.Steps) != 5 || !strings.Contains(job.Env["TRUSTED"], "head.repo.full_name == github.repository") || !strings.Contains(job.Env["TRUSTED"], "dependabot[bot]") {
			t.Fatal(body)
		}
		checkout, brief, fallback, lint := job.Steps[0], job.Steps[1], job.Steps[2], job.Steps[3]
		if checkout.With["fetch-depth"] != "0" || checkout.With["persist-credentials"] != "false" || !strings.Contains(brief.With["github-token"], "env.TRUSTED") || !strings.Contains(lint.With["comment"], "env.TRUSTED") {
			t.Fatal(body)
		}
		if len(workflow.Jobs) != 2 || len(release.Steps) != 3 || release.Needs != nil || len(release.Permissions) != 3 || release.Permissions["actions"] != "read" || release.Permissions["contents"] != "read" || release.Permissions["pull-requests"] != "read" {
			t.Fatal("release must run independently with read-only permissions", release)
		}
		preview := release.Steps[1]
		if release.Steps[0].Uses != checkout.Uses || release.Steps[0].With["fetch-depth"] != "0" || release.Steps[0].With["persist-credentials"] != "false" || !strings.Contains(preview.Uses, "/release@") || preview.With["audience"] != "developers" || preview.With["version"] != "v0.6.1" || len(preview.With) != 2 {
			t.Fatal(release.Steps)
		}
		for _, j := range workflow.Jobs {
			last := j.Steps[len(j.Steps)-1]
			if last.If != "failure()" || !strings.Contains(last.Uses, "/ci-doctor@") || last.With["version"] != "v0.6.1" || len(last.With) != 1 {
				t.Fatal("expected read-only diagnosis on failure", last)
			}
		}
		for _, s := range slices.Concat(job.Steps, release.Steps) {
			if s.Uses == "" {
				continue
			}
			_, ref, _ := strings.Cut(s.Uses, "@")
			if len(ref) != 40 {
				t.Fatal(s.Uses)
			}
			for _, expr := range s.With {
				if strings.Contains(expr, "secrets.") && (!ai || !strings.Contains(expr, "env.TRUSTED")) {
					t.Fatal(expr)
				}
			}
		}
		if !ai && (strings.Contains(body, "secrets.") || lint.With["offline"] != "true") {
			t.Fatal(body)
		}
		if ai {
			for _, key := range []string{"TYPESAFE_API_KEY", "JEV_API_KEY", "AI_GATEWAY_API_KEY", "OPENAI_API_KEY", "ANTHROPIC_API_KEY"} {
				for _, field := range []string{"offline", "provider", "api-key"} {
					if !strings.Contains(lint.With[field], "secrets."+key) {
						t.Fatal(field, key)
					}
				}
			}
		}
		// Exercise the exact Bash step with and without each policy alias.
		if _, err := exec.LookPath("bash"); err != nil {
			t.Skip(err)
		}
		for _, policy := range append([]string{""}, config.DefaultPaths...) {
			dir := t.TempDir()
			if policy != "" {
				repoFile(t, dir, policy, "presets: [security]\n")
			}
			cmd := exec.Command("bash", "-eo", "pipefail", "-c", fallback.Run)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "RUNNER_TEMP=.", "GITHUB_OUTPUT=out")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
			raw, err := os.ReadFile(filepath.Join(dir, "ci-kit.yml"))
			if policy != "" {
				if !os.IsNotExist(err) {
					t.Fatalf("ignored %s", policy)
				}
			} else if cfg, parseErr := config.Parse(raw); err != nil || parseErr != nil || len(cfg.Presets) != len(config.KnownPresets()) {
				t.Fatal(err, parseErr, cfg.Presets)
			}
		}
	}
}

func TestExplicitOfflineAndCollision(t *testing.T) {
	dir := t.TempDir()
	repoFile(t, dir, prFile, aiWorkflow)
	r, err := Run(Options{Cwd: dir})
	if err != nil || r.Files[1].Action != "keep" || !strings.Contains(Human(r), "still enables AI") {
		t.Fatal(r, err)
	}
	r, err = Run(Options{Cwd: dir, Offline: true})
	if err != nil || !slices.Equal(r.Wrote, []string{prFile}) {
		t.Fatal(r, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, prFile))
	if err != nil || string(raw) != offlineWorkflow {
		t.Fatal(err)
	}
	repoFile(t, dir, prFile, "name: Unrelated\non: push\n")
	r, err = Run(Options{Cwd: dir, Offline: true})
	if err != nil || len(r.Wrote) > 0 || !strings.Contains(Human(r), "no ci-kit PR steps") {
		t.Fatal(r, err)
	}
	if _, err := Run(Options{Cwd: dir, Offline: true, AI: true}); err == nil {
		t.Fatal("accepted conflicting modes")
	}
}

func TestPreviousWorkflowUpgrade(t *testing.T) {
	for _, ai := range []bool{true, false} {
		fourChecks := strings.NewReplacer("ec757e3013c980c03b354856224e66eaa3993a01", "2514fda884c8ba940e5084a28fa79e01c69fedd2", "v0.6.1", "v0.4.0").Replace(prWorkflow(ai))
		twoChecks, _, _ := strings.Cut(fourChecks, "      - if: failure()")
		twoChecks = strings.Replace(twoChecks, "  actions: read\n", "", 1)
		fromV5 := strings.NewReplacer("ec757e3013c980c03b354856224e66eaa3993a01", "c3c4fcfbf728e92fcf6b3818254b64ccafa15cae", "v0.6.1", "v0.5.0").Replace(prWorkflow(ai))
		for _, previous := range []string{twoChecks, fourChecks, fromV5, strings.ReplaceAll(prWorkflow(ai), "v0.6.1", "v0.6.0")} {
			var result Result
			if result.planPRUpdate(Options{}, previous, prFile) != "keep" {
				t.Fatal("plain init upgraded existing workflow")
			}
			opt := Options{Offline: ai, AI: !ai}
			if result.planPRUpdate(opt, previous, prFile) != "replace" || result.planPRUpdate(opt, previous+"# customized", prFile) != "keep" {
				t.Fatal("mode change must recognize only exact prior templates")
			}
		}
	}
}
