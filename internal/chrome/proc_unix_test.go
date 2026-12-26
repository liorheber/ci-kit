//go:build unix

package chrome

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCaptureTimeoutKillsChildProcessGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	out := filepath.Join(dir, "shot.png")
	script := filepath.Join(dir, "hang-chrome.sh")
	body := `#!/bin/sh
sleep 30 &
CHILD_PID=$!
printf '%s' "$CHILD_PID" > "` + pidFile + `"
wait "$CHILD_PID"
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	err := Capture(CaptureOptions{
		ResolvedPath: script,
		URL:          "http://127.0.0.1:8080/hang",
		OutPath:      out,
		Width:        320,
		Height:       200,
		Timeout:      250 * time.Millisecond,
	})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("capture hung past timeout + wait delay: elapsed=%s", elapsed)
	}

	rawPID, readErr := os.ReadFile(pidFile)
	if readErr != nil {
		t.Fatalf("read child pid file: %v", readErr)
	}
	childPID, convErr := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if convErr != nil || childPID <= 0 {
		t.Fatalf("invalid child pid %q: %v", string(rawPID), convErr)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		killErr := syscall.Kill(childPID, 0)
		if errors.Is(killErr, syscall.ESRCH) {
			break
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(childPID, syscall.SIGKILL)
			t.Fatalf("child process %d survived timeout (kill err=%v)", childPID, killErr)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
