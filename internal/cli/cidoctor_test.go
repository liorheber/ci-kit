package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/cidoctor"
	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestDoctorCLI(t *testing.T) {
	dir := t.TempDir()
	summary := filepath.Join(dir, "summary")
	outputs := filepath.Join(dir, "outputs")
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	t.Setenv("GITHUB_OUTPUT", outputs)
	write(t, dir, "failure.log", "\x1b[31m##[error]HTTP 503 Service Unavailable\x1b[0m\n")
	var out, stderr bytes.Buffer
	code := Run([]string{"--json", "--cwd", dir, "ci-doctor", "--log", "failure.log", "--summary"}, &out, &stderr)
	var r cidoctor.Report
	if code != exitcode.Findings || stderr.Len() != 0 || json.Unmarshal(out.Bytes(), &r) != nil || r.Decision != "rerun" || r.Action != "none" || r.OK || len(r.Findings) != 1 || strings.ContainsRune(r.Findings[0].Evidence, '\x1b') {
		t.Fatalf("code=%d out=%s err=%s", code, out.String(), stderr.String())
	}
	for path, want := range map[string]string{summary: "## Retry failed jobs once", outputs: "decision=rerun\naction=none\n"} {
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), want) {
			t.Fatalf("%s: %s %v", path, data, err)
		}
	}
}

func TestDoctorInvalidJSON(t *testing.T) {
	for _, args := range [][]string{
		{}, {"--run", "bad"}, {"--log", "-", "--apply"}, {"--log", "-", "--run", "1"},
		{"--unknown"}, {"--markdown"}, {"extra"}, {"--ai", "--llm", "unknown", "--log", "-"},
		{"--log", "-", "--model", "x"}, {"--ai", "--log", "-", "--llm", "off", "--jev", "off"},
		{"--history", "--ai"}, {"--retention-days", "-1"}, {"--run", "1", "--retention-days", "30"},
		{"--ai", "--log", "-", "--source"}, {"--source", "--run", "1"}, {"--ai", "--run", "1", "--source", "--llm", "off"},
	} {
		var out, stderr bytes.Buffer
		code := Run(append([]string{"ci-doctor", "--json"}, args...), &out, &stderr)
		var r struct {
			OK             bool
			Command, Error string
		}
		if code != exitcode.Error || out.Len() != 0 || json.Unmarshal(stderr.Bytes(), &r) != nil || r.OK || r.Command != "ci-doctor" || r.Error == "" {
			t.Errorf("%v: %d %s %s", args, code, out.String(), stderr.String())
		}
	}
}
