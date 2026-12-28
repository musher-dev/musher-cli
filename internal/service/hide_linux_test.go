package service_test

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/musher-dev/musher-cli/internal/service"
)

const (
	hideRole   = "TEST_HIDE_ROLE"
	hideSecret = "TEST_HIDE_SECRET=hunter2"
)

// TestMain is also the process that the test below looks into.
func TestMain(m *testing.M) {
	switch os.Getenv(hideRole) {
	case "hidden":
		if err := service.Hide(); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}

		fallthrough
	case "open":
		fmt.Println("ready")

		_, _ = io.Copy(io.Discard, os.Stdin)
	default:
		os.Exit(m.Run())
	}
}

// TestHideKeepsOthersOut tries what a neighbor of the same user could: to read the
// environment and the memory of the process, and to trace it. The same attempts on a
// process that does not hide show that they would work.
func TestHideKeepsOthersOut(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("nothing is hidden from root")
	}

	open, hidden := intrude(t, "open"), intrude(t, "hidden")

	if !strings.Contains(open.environ, hideSecret) {
		t.Fatalf("the environment of a process that does not hide: %q, %v", open.environ, open.environErr)
	}

	if hidden.environ != "" || !errors.Is(hidden.environErr, os.ErrPermission) {
		t.Errorf("the environment was read: %q, %v", hidden.environ, hidden.environErr)
	}

	if open.memErr != nil {
		t.Errorf("the memory of a process that does not hide: %v", open.memErr)
	}

	if !errors.Is(hidden.memErr, os.ErrPermission) {
		t.Errorf("the memory was opened: %v", hidden.memErr)
	}

	// A container's seccomp profile may refuse every trace.
	if open.traceErr != nil {
		t.Logf("no process can be traced here: %v", open.traceErr)
	} else if !errors.Is(hidden.traceErr, syscall.EPERM) {
		t.Errorf("the process was traced: %v", hidden.traceErr)
	}
}

type intrusion struct {
	environ                      string
	environErr, memErr, traceErr error
}

func intrude(t *testing.T, role string) (found intrusion) {
	t.Helper()

	victim := exec.CommandContext(t.Context(), os.Args[0])
	victim.Env = []string{hideRole + "=" + role, hideSecret}

	stdin, err := victim.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	stdout, err := victim.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	if err = victim.Start(); err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = stdin.Close()

		if waitErr := victim.Wait(); waitErr != nil {
			t.Errorf("%s: %v", role, waitErr)
		}
	}()

	if line, readErr := bufio.NewReader(stdout).ReadString('\n'); line != "ready\n" {
		t.Fatalf("%s: %q, %v", role, line, readErr)
	}

	proc := fmt.Sprintf("/proc/%d/", victim.Process.Pid)

	environ, err := os.ReadFile(proc + "environ")
	found.environ, found.environErr = string(environ), err

	mem, err := os.Open(proc + "mem")
	if found.memErr = err; err == nil {
		_ = mem.Close()
	}

	found.traceErr = trace(victim.Process.Pid)

	return found
}

// trace attaches to a process and lets it go again. Both are the same thread's.
//
//nolint:wrapcheck // the test looks at the error itself
func trace(pid int) error {
	runtime.LockOSThread()

	defer runtime.UnlockOSThread()

	if err := syscall.PtraceAttach(pid); err != nil {
		return err
	}

	var status syscall.WaitStatus
	if _, err := syscall.Wait4(pid, &status, 0, nil); err != nil {
		return err
	}

	return syscall.PtraceDetach(pid)
}
