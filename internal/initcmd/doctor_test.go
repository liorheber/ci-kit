package initcmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDoctorScaffold(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{"build.yaml": "name: Build", "matrix.yml": "name: 'Check: Linux'", "duplicate.yml": "name: Build", "watch.yml": "name: CI doctor", "sample.md": "name: Other"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	opt := Options{Cwd: root, CIDoctor: true}
	for _, remember := range []bool{false, true} {
		opt.Force = remember
		opt.Remember = remember
		r, err := Run(opt)
		if err != nil || !slices.Equal(r.Wrote, []string{doctorFile}) || !slices.Equal(r.Detected, []string{"Build", "Check: Linux"}) {
			t.Fatal(r, err)
		}
		data, err := os.ReadFile(filepath.Join(root, doctorFile))
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			On struct {
				Run struct{ Workflows []string } `yaml:"workflow_run"`
			} `yaml:"on"`
			Permissions map[string]string
		}
		if err := yaml.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(result.On.Run.Workflows, r.Detected) || result.Permissions["actions"] != "read" || (result.Permissions["contents"] == "write") != remember {
			t.Fatal(result)
		}
		if (strings.Contains(string(data), "memory: write") != remember) || strings.Contains(string(data), "actions/checkout") || strings.Contains(string(data), "apply: true") {
			t.Fatal(string(data))
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".ci-kit.yml")); !os.IsNotExist(err) {
		t.Fatal("unexpected lint configuration")
	}
	opt.Force = false
	r, err := Run(opt)
	if err != nil || len(r.Wrote) != 0 || len(r.Skipped) != 1 {
		t.Fatal(r, err)
	}
}

func TestDoctorWithoutWorkflows(t *testing.T) {
	opt := Options{Cwd: t.TempDir(), CIDoctor: true}
	body, _, err := doctorWorkflow(opt)
	if err != nil || !strings.Contains(body, "Replace CI") {
		t.Fatal(body, err)
	}
}
