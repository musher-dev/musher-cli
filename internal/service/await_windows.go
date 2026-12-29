package service

import (
	"os/exec"
	"syscall"
)

func await(cmd *exec.Cmd) syscall.WaitStatus {
	_ = cmd.Wait() //nolint:errcheck // the state says how it ended

	status, _ := cmd.ProcessState.Sys().(syscall.WaitStatus) //nolint:errcheck // it is one on Windows

	return status
}
