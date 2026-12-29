//go:build !windows

package service

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// settle is how long a program is left stopped before this process stops too. Whoever
// stopped both has done so by then.
const settle = 100 * time.Millisecond

// await waits until a program ends. A program that suspends itself, as one does that
// reads Ctrl-Z by itself, would leave the shell waiting for this process, so this process
// then suspends itself too. The shell wakes both.
func await(cmd *exec.Cmd) syscall.WaitStatus {
	for {
		status, _ := changeOf(cmd.Process.Pid, 0)

		for isStopped(status) {
			// Ctrl-Z that the terminal read stopped this process too, and so does a program
			// that stops its whole group. Then this wait ends when both have been woken, and
			// to stop once more would leave the shell with a job that has to be woken twice.
			time.Sleep(settle)

			next, changed := changeOf(cmd.Process.Pid, syscall.WNOHANG)
			if !changed {
				_ = syscall.Kill(os.Getpid(), syscall.SIGSTOP) //nolint:errcheck // then it only waits on

				break
			}

			status = next
		}

		if status.Exited() || status.Signaled() {
			return status
		}
	}
}

// changeOf is what became of a program since it was last asked: it ended, was stopped or
// was woken. With WNOHANG it does not wait for that.
func changeOf(pid, options int) (status syscall.WaitStatus, changed bool) {
	for {
		found, err := syscall.Wait4(pid, &status, syscall.WUNTRACED|syscall.WCONTINUED|options, nil)
		if !errors.Is(err, syscall.EINTR) {
			return status, found == pid
		}
	}
}

// isStopped reports whether a program was stopped. WaitStatus.Stopped does not say so of
// SIGSTOP on a Mac, where a program that was woken reads as one stopped by SIGCONT.
func isStopped(status syscall.WaitStatus) bool {
	const stopped = 0x7F

	return status&0xFF == stopped && syscall.Signal(status>>8) != syscall.SIGCONT
}
