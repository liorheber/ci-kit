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

// limited keeps the start and the end of a stream. Go reports results last, and
// a chatty test must neither block on a full pipe nor fill the memory.
// The buffer is not embedded: io.Copy would find its ReadFrom and skip the cap.
type limited struct{ head, tail []byte }

func (l *limited) Write(p []byte) (int, error) {
	n := min(len(p), max(maxOutput/2-len(l.head), 0))
	l.head = append(l.head, p[:n]...)
	l.tail = append(l.tail, p[n:]...)
	if extra := len(l.tail) - maxOutput/2; extra > maxOutput/2 {
		l.tail = l.tail[:copy(l.tail, l.tail[extra:])]
	}
	return len(p), nil
}

func (l *limited) bytes() []byte {
	if len(l.tail) <= maxOutput/2 {
		return append(l.head, l.tail...)
	}
	// The cut can fall inside a line, so end one there.
	tail := l.tail[len(l.tail)-maxOutput/2:]
	return append(append(l.head, '\n'), tail[bytes.IndexByte(tail, '\n')+1:]...)
}

type processResult struct {
	stdout, stderr []byte
	code           int
	timedOut       bool
	err            error // the program could not start
}

// run starts a project command in a snapshot, within that side's time limit.
func (s snapshot) run(ctx context.Context, dir string, env []string, name string, args ...string) processResult {
	if s.limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.limit)
		defer cancel()
	}
	return execute(ctx, dir, env, name, args...)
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
	r := processResult{stdout: out.bytes(), stderr: stderr.bytes(), timedOut: ctx.Err() != nil}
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
	"GITHUB_TOKEN": true, "GH_TOKEN": true, "INPUT_GITHUB_TOKEN": true, "ACTIONS_RUNTIME_TOKEN": true, "ACTIONS_ID_TOKEN_REQUEST_TOKEN": true, "ACTIONS_ID_TOKEN_REQUEST_URL": true,
	"GITHUB_OUTPUT": true, "GITHUB_ENV": true, "GITHUB_PATH": true, "GITHUB_STATE": true, "GITHUB_STEP_SUMMARY": true,
	"GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true, "GIT_PREFIX": true, "GIT_COMMON_DIR": true,
	"GIT_OBJECT_DIRECTORY": true, "GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
}

// marker names the copy a process was started for.
const marker = "CI_KIT_TEST_CHECK"

// environment returns the variables for a snapshot. Paths into the checkout are
// rewritten so the old revision cannot load the new code, and each side gets
// its own temporary folder so nothing written by one is read by the other.
func environment(s snapshot, extra ...string) []string {
	checkout, snapshot, env := s.repo.root, s.root, []string{}
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		if withheld[strings.ToUpper(name)] || s.repo.keyEnv != "" && strings.EqualFold(name, s.repo.keyEnv) || name == marker || name == "PWD" || name == "OLDPWD" || name == "GOWORK" && value != "off" {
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
		} else if filepath.IsAbs(value) {
			// GITHUB_WORKSPACE and the like. A virtual environment has no copy, so
			// it keeps its place.
			real, err := filepath.EvalSymlinks(value)
			if rel, ok := inside(checkout, real); err == nil && ok {
				if _, err := os.Stat(filepath.Join(snapshot, rel)); err == nil {
					kv = name + "=" + filepath.Join(snapshot, rel)
				}
			}
		}
		env = append(env, kv)
	}
	if s.temp != "" {
		env = append(env, "TMPDIR="+s.temp, "TMP="+s.temp, "TEMP="+s.temp)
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
