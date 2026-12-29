package service

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// Grace is how long a program that is attended has to end after it was told to. A
// service has 10 seconds in all, and what is left is for its own end.
const Grace = 7 * time.Second

// interrupted is the exit code of a program that Ctrl-C ended.
const interrupted = 130

// Ending is how a program that was attended ended.
type Ending struct {
	// Code is its exit code, or -1 when a signal ended it, which Signal then names.
	Code   int
	Signal string
	// Interrupted says that Ctrl-C ended it.
	Interrupted bool
	// Asked says that this process was told to stop and passed that on. Killed says that
	// the program did not end in time.
	Asked, Killed bool
}

// Attend starts a program that has the terminal, and stays until it ends. Ctrl-C is the
// program's: the terminal gives it to both, and here nothing comes of it. Being told to
// stop, or losing the terminal, is passed on once, and a program that has not ended
// after grace is killed. It is never started again. started is called when it runs.
//
// The program has to have files for its input and output, and nothing in between.
// The error is about starting it. How it ended is no error here.
func Attend(cmd *exec.Cmd, grace time.Duration, started func()) (Ending, error) {
	// Caught and not ignored: a program starts with what its parent ignores ignored. What
	// this process was itself started to ignore, as with nohup, stays that way for both.
	told := make(chan os.Signal, 8)

	for _, each := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(each) {
			signal.Notify(told, each)
		}
	}

	defer signal.Stop(told)

	if err := cmd.Start(); err != nil {
		return Ending{}, err //nolint:wrapcheck // the caller says what it wanted to start
	}

	started()

	ended := make(chan syscall.WaitStatus, 1)

	go func() { ended <- await(cmd) }()

	var (
		ending Ending
		late   <-chan time.Time
	)

	for {
		select {
		case reason := <-told:
			if reason == os.Interrupt || ending.Asked {
				continue
			}

			ending.Asked = true

			late = time.After(grace)

			// Windows can only kill.
			if err := cmd.Process.Signal(reason); err != nil && !errors.Is(err, os.ErrProcessDone) {
				_ = cmd.Process.Kill() //nolint:errcheck // await says how it ended
			}
		case <-late:
			ending.Killed = true
			_ = cmd.Process.Kill() //nolint:errcheck // await says how it ended
		case status := <-ended:
			ending.read(status)

			return ending, nil
		}
	}
}

func (e *Ending) read(status syscall.WaitStatus) {
	e.Code = status.ExitStatus()
	e.Interrupted = e.Code == interrupted

	if status.Signaled() {
		e.Signal = status.Signal().String()
		e.Interrupted = status.Signal() == syscall.SIGINT
	}
}
