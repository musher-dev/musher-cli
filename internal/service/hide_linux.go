package service

import (
	"os"
	"syscall"
)

// prSetDumpable is PR_SET_DUMPABLE of prctl(2).
const prSetDumpable = 4

// Hide keeps other processes of the same user out of this one, for a service that holds
// a secret beside a program that it does not trust. After it, Linux refuses them the
// environment and the memory in /proc/<pid>, and a debugger. It also leaves no core file.
//
// It holds from now on, for this process alone. The process that started it may have
// the same secret in its own environment, and root is never kept out.
func Hide() error {
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, prSetDumpable, 0, 0); errno != 0 {
		return os.NewSyscallError("prctl", errno) //nolint:wrapcheck // it says what failed
	}

	return nil
}
