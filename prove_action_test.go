package actions_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProveActionEnforcesEvidence(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux runner")
	}
	for _, tool := range []string{"jq", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	const gate = ".ci/calls.jsonl"
	image := "sha256:" + strings.Repeat("4", 64)
	base, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, tc := range []struct {
		name, status, scope, changes string
		code, want                   int
	}{
		{"pass", "passed", "listed_calls", "[]", 0, 0},
		{"block", "blocked", "listed_calls", `[{"input":"private-input"}]`, 1, 1},
		{"incomplete", "incomplete", "listed_calls", "[]", 2, 2},
		{"wrong scope", "passed", "contract+discovery", "[]", 0, 2},
		{"inconsistent exit", "blocked", "listed_calls", "[]", 0, 2},
		{"unreported change", "passed", "listed_calls", "[{}]", 0, 2},
		{"wrong head", "passed", "listed_calls", "[]", 0, 2},
		{"not JSON", "passed", "listed_calls", "[]", 0, 2},
		{"no blob", "passed", "listed_calls", "[]", 0, 2},
		{"no comparisons", "passed", "listed_calls", "[]", 0, 2},
		{"no contracts", "passed", "listed_calls", "[]", 0, 2},
		{"empty gate", "passed", "listed_calls", "[]", 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "ci-kit")
			body := fmt.Sprintf(`{"command":"prove","status":"unchanged","ok":%t,"base":"%s","head":"%s","base_image":"%s","head_image":"%s","sources":{"contract":1},"gate":{"blob":"1234567890123456789012345678901234567890","scope":"%s","path":"%s","status":"%s","required":1,"verified":1,"cases":[{"status":"unchanged"}]},"changes":%s,"compared":1}`, tc.code == 0, base, head, image, image, tc.scope, gate, tc.status, tc.changes)
			switch tc.name {
			case "no blob":
				body = strings.Replace(body, `"blob"`, `"other"`, 1)
			case "no comparisons":
				body = strings.Replace(body, `"compared":1`, `"compared":0`, 1)
			case "no contracts":
				body = strings.Replace(body, `"contract":1`, `"contract":0`, 1)
			}
			if tc.name == "wrong head" {
				body = strings.Replace(body, head, base, 1)
			}
			if tc.name == "not JSON" {
				body = "private-input"
			}
			script := "#!/bin/bash\nset -eu\n[[ \"$*\" == 'prove --base " + base + " --head " + head + " --sandbox " + image + " --gate " + gate + " --recorded-only --json' ]] || exit 99\necho private-input >&2\necho '" + body + "'\nexit " + fmt.Sprint(tc.code) + "\n"
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			contract := gate
			if tc.name == "empty gate" {
				contract = ""
			}
			cmd := exec.Command("bash", "actions/prove/check.sh")
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PROVE_BIN=" + bin, "PROVE_IMAGE=" + image, "PROVE_BASE=" + base, "PROVE_HEAD=" + head, "PROVE_GATE=" + contract, "PROVE_DISCOVER=false", "RUNNER_TEMP=" + dir, "GITHUB_OUTPUT=" + dir + "/output", "GITHUB_STEP_SUMMARY=" + dir + "/summary"}
			data, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.want {
				t.Fatal(err, string(data))
			}
			summary, _ := os.ReadFile(dir + "/summary")
			outputs, _ := os.ReadFile(dir + "/output")
			if strings.Contains(string(data)+string(summary)+string(outputs), "private-input") {
				t.Fatal("exposed private input")
			}
			if tc.name == "pass" || tc.name == "block" || tc.name == "incomplete" {
				if !strings.Contains(string(outputs), "status="+tc.status+"\n") || !strings.Contains(string(summary), tc.status) {
					t.Fatalf("missing status %q %q %q", outputs, summary, data)
				}
			} else if len(outputs)+len(summary) != 0 {
				t.Fatal("published unverified evidence")
			}
			if left, _ := filepath.Glob(dir + "/prove.*"); len(left) != 0 {
				t.Fatal(left)
			}
		})
	}
}
