//go:build !unix

package prove

import "os/exec"

func stopChildren(cmd *exec.Cmd) {}
