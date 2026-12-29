//go:build !windows

package service

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// settle is how long a stop of the program is looked at, to tell whether the terminal
// stopped this process too.
const settle = 100 * time.Millisecond

// await waits until a program ends. A program that suspends itself, as one does that
// reads Ctrl-Z by itself, would leave the shell waiting for this process, so this process
// then suspends itself too. The shell wakes both.
func await(cmd *exec.Cmd) syscall.WaitStatus {
	woken := make(chan os.Signal, 1)

	signal.Notify(woken, syscall.SIGCONT)
	defer signal.Stop(woken)

	for {
		var status syscall.WaitStatus

		_, err := syscall.Wait4(cmd.Process.Pid, &status, syscall.WUNTRACED, nil)

		switch {
		case errors.Is(err, syscall.EINTR):
		case err != nil || !status.Stopped():
			return status
		default:
			// After Ctrl-Z that the terminal read, both were stopped and are woken by now.
			select {
			case <-woken:
			case <-time.After(settle):
				_ = syscall.Kill(os.Getpid(), syscall.SIGSTOP) //nolint:errcheck // then it only waits on

				<-woken
			}
		}
	}
}
