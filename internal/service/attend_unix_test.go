//go:build !windows

package service_test

import (
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/service"
)

// tell sends a signal to this process, as a supervisor does, and not to the program that
// it attends. No test here is parallel, because the signal is for the whole process.
func tell(t *testing.T, reason syscall.Signal) {
	t.Helper()

	if err := syscall.Kill(os.Getpid(), reason); err != nil {
		t.Error(err)
	}
}

// TestAttendPassesAStopOnOnce tells this process again and in another way, once the
// program is stopping.
func TestAttendPassesAStopOnOnce(t *testing.T) {
	for _, reason := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(reason.String(), func(t *testing.T) {
			ending, rest := attend(t, saysSignals, time.Minute, func(program *program) {
				program.want("ready")
				tell(t, reason)
				program.want(reason.String())
				tell(t, syscall.SIGTERM)
				tell(t, syscall.SIGHUP)

				// What would be passed on is on its way by then.
				time.Sleep(100 * time.Millisecond)

				_ = program.input.Close()
			})

			if want := (service.Ending{Asked: true}); ending != want || len(rest) > 0 {
				t.Errorf("it ended as %+v, want %+v, and also got %q", ending, want, rest)
			}
		})
	}
}

// TestAttendLeavesCtrlCToTheProgram: the terminal gives Ctrl-C to both, so what this
// process gets says nothing that the program does not know.
func TestAttendLeavesCtrlCToTheProgram(t *testing.T) {
	ending, rest := attend(t, saysSignals, time.Minute, func(program *program) {
		program.want("ready")
		tell(t, syscall.SIGINT)
		time.Sleep(100 * time.Millisecond)

		_ = program.input.Close()
	})

	if ending != (service.Ending{}) || len(rest) > 0 {
		t.Errorf("it ended as %+v, and got %q", ending, rest)
	}
}

func TestAttendKillsAProgramThatDoesNotStop(t *testing.T) {
	const grace = 200 * time.Millisecond

	var began time.Time

	ending, _ := attend(t, ignoresStop, grace, func(program *program) {
		program.want("ready")

		began = time.Now()

		tell(t, syscall.SIGTERM)
	})

	if want := (service.Ending{Code: -1, Signal: "killed", Asked: true, Killed: true}); ending != want {
		t.Errorf("it ended as %+v, want %+v", ending, want)
	}

	if took := time.Since(began); took < grace {
		t.Errorf("it was killed after %s", took)
	}
}
