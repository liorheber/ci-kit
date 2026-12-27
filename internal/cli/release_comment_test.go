package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/exitcode"
)

func TestReleaseCommentRequiresMatchingPR(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "event.json", `{"pull_request":{"number":7}}`)
	t.Setenv("GITHUB_REPOSITORY", "team/cli")
	t.Setenv("GITHUB_EVENT_PATH", filepath.Join(dir, "event.json"))
	for _, flags := range [][]string{nil, {"--pr", "8"}, {"--pr", "7", "--repo", "other/project"}} {
		var stdout, stderr bytes.Buffer
		code := Run(append([]string{"release", "--json", "--comment"}, flags...), &stdout, &stderr)
		if code != exitcode.Error || stdout.Len() != 0 || !strings.Contains(stderr.String(), "--comment requires --pr") {
			t.Fatalf("flags=%v code=%d err=%s", flags, code, stderr.String())
		}
	}
}
