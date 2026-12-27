package prove

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Run the installed CLI only on explicit selection. Give it a fresh directory,
// no project settings or tools, and the bounded request on stdin. Its local
// authentication and managed settings remain part of the trust boundary.
func claudeChooser(model string) (Chooser, error) {
	path, err := exec.LookPath("claude")
	if err != nil || !filepath.IsAbs(path) {
		return nil, errors.New("--llm claude-cli requires a trusted claude executable on an absolute PATH")
	}
	args := []string{"-p", "--tools", "", "--strict-mcp-config", "--disable-slash-commands", "--safe-mode", "--no-chrome", "--no-session-persistence", "--effort", "low", "--output-format", "text", "--system-prompt", chooserInstructions + " Return just the JSON object, without a markdown fence."}
	if model != "default" {
		args = append(args, "--model", model)
	}
	return func(ctx context.Context, request []byte) ([]string, error) {
		dir, err := os.MkdirTemp("", "ci-kit-inputs-")
		if err != nil {
			return nil, errors.New("could not create chooser directory")
		}
		defer os.RemoveAll(dir)
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Dir = dir
		for _, name := range []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TERM", "TMPDIR", "TEMP", "TMP", "SYSTEMROOT", "WINDIR", "PATHEXT", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "LANG"} {
			if value, ok := os.LookupEnv(name); ok {
				cmd.Env = append(cmd.Env, name+"="+value)
			}
		}
		cmd.Stdin = bytes.NewReader(request)
		cmd.WaitDelay = time.Second
		stopChildren(cmd)
		out := limitedBuffer{limit: 64 << 10}
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			return nil, errors.New("claude input selection failed")
		}
		var result map[string][]string
		if json.Unmarshal(out.buf.Bytes(), &result) != nil || len(result) != 1 || result["calls"] == nil {
			return nil, errors.New("invalid input chooser response")
		}
		return result["calls"], nil
	}, nil
}
