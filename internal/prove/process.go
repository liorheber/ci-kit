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
		id, args, err = ids.commandAt(root, program, args, mountPoint(ctx))
		if err != nil {
			return nil, err
		}
		cmd = exec.CommandContext(ctx, "docker", args...)
	} else {
		cmd = exec.CommandContext(ctx, program, args...)
		cmd.Dir = root
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + home, "TMP=" + home, "TEMP=" + home, "TZ=UTC", "LANG=C.UTF-8", "GOENV=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=-buildvcs=false", "GOTELEMETRY=off", "PYTHONNOUSERSITE=1"}
		if program == "go" {
			if work := goWorkspace(ctx, root); work != "" {
				cmd.Env = append(cmd.Env, "GO111MODULE=off", "GOPATH="+work)
			}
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
	var tail diagnosticTail
	cmd.Stderr = &tail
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
			return nil, fmt.Errorf("%s: %w", filepath.Base(program), errRuntimeMissing)
		}
		if why := tail.classify(); why != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(program), why)
		}
		// Only a started runtime that exited abnormally is eligible for
		// batch isolation. Build, loader and protocol failures stay terminal.
		var exit *exec.ExitError
		if errors.As(err, &exit) && (program == "python3" || filepath.Base(program) == "probe.test" || program == "node") {
			return nil, fmt.Errorf("%w: %w", errProbeExit, err)
		}
		return nil, fmt.Errorf("%s execution failed: %w", filepath.Base(program), err)
	}
	return output.buf.Bytes(), nil
}

// Classify a bounded stderr tail locally. Never echo project logs, paths or
// exception text into reports. The runtime can still misidentify failures.
type diagnosticTail []byte

func (d *diagnosticTail) Write(p []byte) (int, error) {
	const limit = 8192
	n := len(p)
	if n >= limit {
		*d = append((*d)[:0], p[n-limit:]...)
	} else {
		if extra := len(*d) + n - limit; extra > 0 {
			copy(*d, (*d)[extra:])
			*d = (*d)[:len(*d)-extra]
		}
		*d = append(*d, p...)
	}
	return n, nil
}

var (
	errProbeExit      = errors.New("probe process exited")
	errRuntimeMissing = errors.New("runtime unavailable")
	errModuleMissing  = errors.New("module unavailable")
	errSourceSyntax   = errors.New("source or runtime syntax mismatch")
)

func (d diagnosticTail) classify() error {
	for _, marker := range []string{"ModuleNotFoundError:", "ERR_MODULE_NOT_FOUND", "Cannot find module", "no required module provides package", "module lookup disabled", "cannot find package", "inconsistent vendoring", "missing go.sum entry"} {
		if bytes.Contains(d, []byte(marker)) {
			return errModuleMissing
		}
	}
	if bytes.Contains(d, []byte("SyntaxError:")) || bytes.Contains(d, []byte("ERR_UNKNOWN_FILE_EXTENSION")) || bytes.Contains(d, []byte("ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX")) {
		return errSourceSyntax
	}
	return nil
}

func failureReason(side int, err error, fallback string) string {
	prefix := sideName(side) + "_"
	switch {
	case errors.Is(err, errGoDeclaration):
		return prefix + "declaration_unavailable"
	case errors.Is(err, errRuntimeMissing):
		return prefix + "runtime_unavailable"
	case errors.Is(err, errModuleMissing):
		return prefix + "module_unavailable"
	case errors.Is(err, errSourceSyntax):
		return prefix + "syntax_or_loader"
	case errors.Is(err, context.DeadlineExceeded):
		return prefix + "timeout"
	}
	return prefix + fallback
}
