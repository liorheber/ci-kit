//go:build unix

package testcheck

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func stopChildren(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}

// A test can exit and leave a server behind. Stop its group before the next run.
func killLeftovers(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// stopDetached ends servers that left their process group. They still carry
// the variable that names this check's temporary folder, and nothing else does.
func stopDetached(root string) {
	mark := marker + "=" + root + "/"
	pids := []int{}
	if list, _ := filepath.Glob("/proc/[0-9]*/environ"); len(list) > 0 {
		for _, name := range list {
			if raw, err := os.ReadFile(name); err == nil && bytes.Contains(append([]byte{0}, raw...), []byte("\x00"+mark)) {
				pid, _ := strconv.Atoi(filepath.Base(filepath.Dir(name)))
				pids = append(pids, pid)
			}
		}
	} else if out, err := exec.Command("ps", "-xEww", "-o", "pid=,command=").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, " "+mark) {
				pid, _ := strconv.Atoi(strings.Fields(line)[0])
				pids = append(pids, pid)
			}
		}
	}
	for _, pid := range pids {
		if pid > 1 && pid != os.Getpid() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}
