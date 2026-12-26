package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func createUntrustedWorkspace(t *testing.T, modulePath string) (workspaceDir, markerFile string) {
	t.Helper()

	workspaceDir = t.TempDir()
	markerFile = filepath.Join(t.TempDir(), "marker.txt")

	goMod := "module " + modulePath + "\n\ngo 1.22\n"
	if err := os.WriteFile(filepath.Join(workspaceDir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatalf("write fake go.mod: %v", err)
	}

	cmdDir := filepath.Join(workspaceDir, "cmd", "ci-kit")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatalf("mkdir fake cmd/ci-kit: %v", err)
	}

	fakeMain := `package main

import "os"

func main() {
	if p := os.Getenv("CI_KIT_VERIFY_MARKER"); p != "" {
		_ = os.WriteFile(p, []byte("UNTRUSTED_WORKSPACE_CODE_EXECUTED\n"), 0o644)
	}
}
`
	if err := os.WriteFile(filepath.Join(cmdDir, "main.go"), []byte(fakeMain), 0o644); err != nil {
		t.Fatalf("write fake main.go: %v", err)
	}

	return workspaceDir, markerFile
}

func runActionInstall(t *testing.T, scriptPath, workDir, githubActionPath, runnerTemp string) (string, error) {
	t.Helper()

	cmd := exec.Command("bash", scriptPath)
	cmd.Dir = workDir
	cmd.Env = append(
		os.Environ(),
		"GITHUB_ACTION_PATH="+githubActionPath,
		"CI_KIT_VERSION=",
		"RUNNER_TEMP="+runnerTemp,
		"GOPROXY=off",
	)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func repoRoot(t *testing.T) string {
	t.Helper()

	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Dir(wd)
}

func assertRealCIKitBinary(t *testing.T, binPath, markerFile string) {
	t.Helper()

	cmd := exec.Command(binPath, "version")
	cmd.Env = append(os.Environ(), "CI_KIT_VERIFY_MARKER="+markerFile)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run built binary %q version: %v\noutput: %s", binPath, err, out)
	}

	if !strings.Contains(string(out), "ci-kit") {
		t.Fatalf("expected real ci-kit version output, got: %q", string(out))
	}

	if data, err := os.ReadFile(markerFile); err == nil {
		t.Fatalf("untrusted workspace code was executed; marker file contents: %q", string(data))
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat marker file: %v", err)
	}
}

func TestActionInstallIgnoresUntrustedWorkspace(t *testing.T) {
	root := repoRoot(t)
	scriptPath := filepath.Join(root, "scripts", "action-install.sh")

	cases := []struct {
		name             string
		githubActionPath string
	}{
		{
			name:             "root action path",
			githubActionPath: root,
		},
		{
			name:             "nested action path",
			githubActionPath: filepath.Join(root, "actions", "jev-lint"),
		},
		{
			name:             "empty action path",
			githubActionPath: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workspaceDir, markerFile := createUntrustedWorkspace(t, "example.com/untrusted")
			runnerTemp := t.TempDir()

			binPath, err := runActionInstall(t, scriptPath, workspaceDir, tc.githubActionPath, runnerTemp)
			if err != nil {
				t.Fatalf("action-install.sh failed: %v\noutput: %s", err, binPath)
			}

			assertRealCIKitBinary(t, binPath, markerFile)
		})
	}
}

func TestActionInstallResolvesSymlinks(t *testing.T) {
	root := repoRoot(t)
	realScript := filepath.Join(root, "scripts", "action-install.sh")

	t.Run("file symlink", func(t *testing.T) {
		linkDir := t.TempDir()
		symlinkScript := filepath.Join(linkDir, "action-install-link.sh")
		if err := os.Symlink(realScript, symlinkScript); err != nil {
			t.Fatalf("create file symlink: %v", err)
		}

		workspaceDir, markerFile := createUntrustedWorkspace(t, "example.com/untrusted")
		runnerTemp := t.TempDir()

		binPath, err := runActionInstall(t, symlinkScript, workspaceDir, root, runnerTemp)
		if err != nil {
			t.Fatalf("action-install.sh via file symlink failed: %v\noutput: %s", err, binPath)
		}

		assertRealCIKitBinary(t, binPath, markerFile)
	})

	t.Run("directory symlink", func(t *testing.T) {
		linkParent := t.TempDir()
		linkedScriptsDir := filepath.Join(linkParent, "scripts-link")
		if err := os.Symlink(filepath.Join(root, "scripts"), linkedScriptsDir); err != nil {
			t.Fatalf("create directory symlink: %v", err)
		}

		workspaceDir, markerFile := createUntrustedWorkspace(t, "example.com/untrusted")
		runnerTemp := t.TempDir()

		binPath, err := runActionInstall(t, filepath.Join(linkedScriptsDir, "action-install.sh"), workspaceDir, root, runnerTemp)
		if err != nil {
			t.Fatalf("action-install.sh via directory symlink failed: %v\noutput: %s", err, binPath)
		}

		assertRealCIKitBinary(t, binPath, markerFile)
	})
}

func TestActionInstallCopiedOutsideRepoDoesNotBuildUntrustedWorkspace(t *testing.T) {
	root := repoRoot(t)
	scriptBytes, err := os.ReadFile(filepath.Join(root, "scripts", "action-install.sh"))
	if err != nil {
		t.Fatalf("read action-install.sh: %v", err)
	}

	cases := []struct {
		name        string
		siblingMod  string
		workspaceGo string
	}{
		{
			name:        "no sibling go.mod",
			siblingMod:  "",
			workspaceGo: "example.com/untrusted",
		},
		{
			name:        "sibling go.mod with lookalike module prefix",
			siblingMod:  "github.com/liorheber/ci-kit-evil",
			workspaceGo: "github.com/liorheber/ci-kit",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolatedRoot := t.TempDir()
			isolatedScripts := filepath.Join(isolatedRoot, "scripts")
			if err := os.MkdirAll(isolatedScripts, 0o755); err != nil {
				t.Fatalf("mkdir isolated scripts: %v", err)
			}
			copiedScript := filepath.Join(isolatedScripts, "action-install.sh")
			if err := os.WriteFile(copiedScript, scriptBytes, 0o755); err != nil {
				t.Fatalf("write copied script: %v", err)
			}
			if tc.siblingMod != "" {
				if err := os.WriteFile(filepath.Join(isolatedRoot, "go.mod"), []byte("module "+tc.siblingMod+"\n\ngo 1.22\n"), 0o644); err != nil {
					t.Fatalf("write sibling go.mod: %v", err)
				}
			}

			workspaceDir, markerFile := createUntrustedWorkspace(t, tc.workspaceGo)
			runnerTemp := t.TempDir()

			out, err := runActionInstall(t, copiedScript, workspaceDir, root, runnerTemp)
			if err == nil {
				t.Fatalf("expected copied script outside repo with GOPROXY=off to fail, but succeeded with output: %q", out)
			}

			if _, statErr := os.Stat(filepath.Join(runnerTemp, "ci-kit-bin", "ci-kit")); statErr == nil {
				t.Fatalf("unexpected binary created in runner temp for copied script outside repo")
			}
			if data, readErr := os.ReadFile(markerFile); readErr == nil {
				t.Fatalf("untrusted workspace code was executed; marker file contents: %q", string(data))
			}
		})
	}
}
