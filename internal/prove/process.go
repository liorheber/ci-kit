package prove

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buf.Len() {
		return 0, errors.New("output limit exceeded")
	}
	return b.buf.Write(p)
}

// Every adapter goes through this boundary. Never fall back to host execution.
func runProcess(ctx context.Context, root string, stdin []byte, program string, args ...string) ([]byte, error) {
	budget := 12 * time.Second
	if program == "go" {
		budget = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	home, err := os.MkdirTemp("", "prove-home-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(home)
	var cmd *exec.Cmd
	id := ""
	if ids, ok := ctx.Value(sandboxKey{}).(containers); ok {
		id, args, err = ids.command(root, program, args)
		if err != nil {
			return nil, err
		}
		cmd = exec.CommandContext(ctx, "docker", args...)
	} else {
		cmd = exec.CommandContext(ctx, program, args...)
		cmd.Dir = root
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + home, "TMP=" + home, "TEMP=" + home, "TZ=UTC", "LANG=C.UTF-8", "GOENV=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=-buildvcs=false", "GOTELEMETRY=off", "PYTHONNOUSERSITE=1"}
		if program == "go" {
			if cache, err := os.UserCacheDir(); err == nil {
				cmd.Env = append(cmd.Env, "GOCACHE="+filepath.Join(cache, "go-build"))
			}
			if home, err := os.UserHomeDir(); err == nil {
				mod := os.Getenv("GOMODCACHE")
				if mod == "" {
					mod = filepath.Join(home, "go", "pkg", "mod")
				}
				cmd.Env = append(cmd.Env, "GOMODCACHE="+mod)
			}
		}
		for _, k := range []string{"SYSTEMROOT", "WINDIR", "PATHEXT", "VOLTA_HOME"} {
			if v := os.Getenv(k); v != "" {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
	}
	cmd.Stdin = bytes.NewReader(stdin)
	var output = limitedBuffer{limit: 8 << 20}
	cmd.Stdout = &output
	cmd.WaitDelay = time.Second
	stopChildren(cmd)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			if id != "" {
				removeContainer(id)
			}
			return nil, ctx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%s not installed", filepath.Base(program))
		}
		return nil, fmt.Errorf("%s execution failed: %w", filepath.Base(program), err)
	}
	return output.buf.Bytes(), nil
}
