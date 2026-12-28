package testcheck

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const maxOutput = 32 << 20

// limited keeps the start of a stream. Later writes succeed so a chatty test
// never blocks on a full pipe.
type limited struct {
	bytes.Buffer
	truncated bool
}

func (l *limited) Write(p []byte) (int, error) {
	if room := maxOutput - l.Len(); room < len(p) {
		l.truncated = true
		l.Buffer.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return l.Buffer.Write(p)
}

type processResult struct {
	stdout, stderr []byte
	code           int
	timedOut       bool
	err            error // the program could not start
}

func execute(ctx context.Context, dir string, env []string, name string, args ...string) processResult {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Env = dir, env
	var out, stderr limited
	cmd.Stdout, cmd.Stderr = &out, &stderr
	cmd.WaitDelay = 2 * time.Second
	stopChildren(cmd)
	err := cmd.Run()
	killLeftovers(cmd)
	r := processResult{stdout: out.Bytes(), stderr: stderr.Bytes(), timedOut: ctx.Err() != nil}
	if cmd.ProcessState != nil {
		r.code = cmd.ProcessState.ExitCode()
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay) && !r.timedOut {
		r.err = err
	}
	return r
}

// Tests never need ci-kit's own credentials or the runner's command files.
// Git variables would point a hook's child processes back at the real checkout.
var withheld = map[string]bool{
	"TYPESAFE_API_KEY": true, "JEV_API_KEY": true, "AI_GATEWAY_API_KEY": true, "OPENAI_API_KEY": true, "ANTHROPIC_API_KEY": true,
	"GITHUB_TOKEN": true, "GH_TOKEN": true, "ACTIONS_RUNTIME_TOKEN": true, "ACTIONS_ID_TOKEN_REQUEST_TOKEN": true, "ACTIONS_ID_TOKEN_REQUEST_URL": true,
	"GITHUB_OUTPUT": true, "GITHUB_ENV": true, "GITHUB_PATH": true, "GITHUB_STATE": true, "GITHUB_STEP_SUMMARY": true,
	"GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true, "GIT_PREFIX": true, "GIT_COMMON_DIR": true,
	"GIT_OBJECT_DIRECTORY": true, "GIT_ALTERNATE_OBJECT_DIRECTORIES": true, "GOWORK": true,
}

// marker names the copy a process was started for.
const marker = "CI_KIT_TEST_CHECK"

// environment returns the variables for a snapshot. Search paths that name the
// checkout are rewritten so the old revision cannot load the new code.
func environment(checkout, snapshot string, extra ...string) []string {
	env := []string{}
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		if withheld[strings.ToUpper(name)] || name == marker || name == "PWD" || name == "OLDPWD" {
			continue
		}
		if name == "PYTHONPATH" || name == "NODE_PATH" {
			parts := filepath.SplitList(value)
			for i, p := range parts {
				if rel, ok := inside(checkout, p); ok && !strings.Contains("/"+filepath.ToSlash(rel)+"/", "/node_modules/") {
					parts[i] = filepath.Join(snapshot, rel)
				}
			}
			kv = name + "=" + strings.Join(parts, string(os.PathListSeparator))
		}
		env = append(env, kv)
	}
	return append(append(env, marker+"="+snapshot+string(filepath.Separator)), extra...)
}

func inside(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
}
