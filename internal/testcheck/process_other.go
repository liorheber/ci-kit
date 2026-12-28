//go:build !unix

package testcheck

import "os/exec"

func stopChildren(*exec.Cmd)  {}
func killLeftovers(*exec.Cmd) {}
func stopDetached(string)     {}
