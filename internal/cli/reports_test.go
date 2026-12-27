package cli

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/pngdiff"
)

func TestReportExports(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GITHUB_EVENT_PATH", "")
	t.Setenv("GITHUB_OUTPUT", "")
	t.Setenv("GITHUB_REPOSITORY", "org/test")
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(dir, "summary"))
	initGitRepo(t, dir)
	write(t, dir, ".ci-kit.yml", "version: 1\nforbidden:\n  - id: no-debug\n    pattern: debugger\n    message: Remove the debugger.\n    paths: ['**/*.ts']\n")
	write(t, dir, "src/a.ts", "export const a = 1\n")
	write(t, dir, "src/b.ts", "import { a } from './a'\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "initial")
	write(t, dir, "src/a.ts", "export const a = 2\ndebugger\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-m", "fix: adjust count")
	write(t, dir, "failure.log", "HTTP 503 Service Unavailable\n")
	for i, name := range []string{"a.png", "b.png"} {
		if err := pngdiff.WriteSolid(filepath.Join(dir, name), 40, 30, color.NRGBA{R: uint8(i * 255), A: 255}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, tc := range []struct {
		cmd, flags, svg, md string
		code                int
	}{
		{"pr-brief", "--base HEAD^", "src/b.ts", "Review map", 0},
		{"lint", "--base HEAD^ --offline", "no-debug", "Remove the debugger", 1},
		{"release", "--since HEAD^", "Adjust count", "adjust count", 0},
		{"ci-doctor", "--log failure.log", "Service availability", "503", 1},
		{"visual-diff", "--base-png a.png --head-png b.png", "data:image/png;base64,", "pair.focus.png", 1},
		{"visual-diff", "--base-png a.png --head-png a.png", "within limits", "0.000%", 0},
		{"pr-brief", "--base HEAD", "No changes", "No changes between", 0},
		{"visual-diff", "--dry-run --base-png a.png --head-png b.png", "no screenshots taken", "png-pair", 0},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			args := append([]string{"--cwd", dir, "--json", tc.cmd}, strings.Fields(tc.flags)...)
			var before, stdout, stderr bytes.Buffer
			normal := Run(args, &before, &stderr)
			code := Run(append(args, "--report-dir", "reports", "--summary"), &stdout, &stderr)
			if normal != tc.code || code != normal || !json.Valid(stdout.Bytes()) || stdout.String() != before.String() || stderr.Len() != 0 {
				t.Fatalf("codes %d %d stderr=%s stdout=%s", normal, code, &stderr, &stdout)
			}
			prefix := "reports/" + tc.cmd
			md := read(prefix + ".md")
			if !strings.Contains(md, tc.md) || !strings.Contains(md, `src="./`+tc.cmd+".light.svg") || !strings.Contains(md, `srcset="./`+tc.cmd+".dark.svg") {
				t.Error(md)
			}
			for _, theme := range []string{"light", "dark"} {
				svg := read(prefix + "." + theme + ".svg")
				if !strings.Contains(svg, tc.svg) || xml.Unmarshal([]byte(svg), new(any)) != nil || strings.Contains(svg, "HTTP 503") || strings.Contains(svg, "private-token") {
					t.Errorf("invalid %s report, expected %q", theme, tc.svg)
				}
				if tc.cmd == "visual-diff" && (strings.Count(svg, "data:image/png;base64,") == 3) != (tc.code == 1) {
					t.Error("wrong focus crop")
				}
			}
		})
	}
	summary := read("summary")
	for _, want := range []string{"Export a · 1 → 2", "src/b.ts", "| Rule | Scope | Result |", "Before publishing", "Draft based on the title", "| Job | Diagnosis | Check first |", "| Target | Difference | Largest region |"} {
		if !strings.Contains(summary, want) {
			t.Error("missing " + want)
		}
	}
	if strings.Contains(summary, "<picture>") {
		t.Error("local paths leaked to workflow summary")
	}
}
