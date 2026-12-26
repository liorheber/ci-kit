//go:build windows

package chrome

import (
	"os/exec"
	"time"
)

const processWaitDelay = 2 * time.Second

func configureCommand(cmd *exec.Cmd) {
	cmd.WaitDelay = processWaitDelay
}
