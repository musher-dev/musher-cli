package service_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/service"
)

// How the attended program behaves. Any other value is the exit code it ends with at once.
const (
	attendedDoes = "TEST_ATTENDED"
	// saysSignals writes each signal it gets, and ends with 0 when its input does.
	saysSignals = "says signals"
	// ignoresStop is one that does not end when it is told to.
	ignoresStop = "ignores stop"
)

func attended() int {
	switch does := os.Getenv(attendedDoes); does {
	case saysSignals:
		told := make(chan os.Signal, 8)
		signal.Notify(told, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

		go func() {
			for each := range told {
				fmt.Println(each)
			}
		}()
	case ignoresStop:
		signal.Ignore(syscall.SIGTERM)
	default:
		code, err := strconv.Atoi(does)
		if err != nil {
			panic(err)
		}

		return code
	}

	fmt.Println("ready")

	_, _ = io.Copy(io.Discard, os.Stdin)

	return 0
}

// program is an attended program that runs.
type program struct {
	t     *testing.T
	lines chan string
	input *os.File
}

// want waits for a line that the program says next.
func (p *program) want(line string) {
	p.t.Helper()

	select {
	case got := <-p.lines:
		if got != line {
			p.t.Errorf("the program said %q, want %q", got, line)
		}
	case <-time.After(20 * time.Second):
		p.t.Errorf("the program did not say %q", line)
	}
}

// attend attends a program while a test does something. rest is what the program said
// that the test did not wait for.
func attend(t *testing.T, does string, grace time.Duration, during func(*program)) (ending service.Ending, rest []string) {
	t.Helper()

	stdin, input, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	output, stdout, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _, _, _ = stdin.Close(), input.Close(), output.Close() }()

	running := &program{t: t, lines: make(chan string, 8), input: input}

	go func() {
		defer close(running.lines)

		for said := bufio.NewScanner(output); said.Scan(); {
			running.lines <- said.Text()
		}
	}()

	cmd := exec.CommandContext(t.Context(), os.Args[0])
	// With the race detector a program waits for a second before it ends.
	cmd.Env = append(os.Environ(), playsRole+"="+roleAttended, attendedDoes+"="+does, "GORACE=atexit_sleep_ms=0")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, os.Stderr

	var meanwhile sync.WaitGroup

	ending, err = service.Attend(cmd, grace, func() {
		if during != nil {
			meanwhile.Go(func() { during(running) })
		}
	})

	meanwhile.Wait()

	_ = stdout.Close()

	for line := range running.lines {
		rest = append(rest, line)
	}

	if err != nil {
		t.Fatal(err)
	}

	return ending, rest
}

func TestAttendSaysHowAProgramEnded(t *testing.T) {
	for does, want := range map[string]service.Ending{"0": {}, "3": {Code: 3}, "130": {Code: 130, Interrupted: true}} {
		if ending, _ := attend(t, does, time.Minute, nil); ending != want {
			t.Errorf("a program that ends with %s: %+v, want %+v", does, ending, want)
		}
	}
}

func TestAttendCannotStart(t *testing.T) {
	stopped, stop := context.WithCancel(t.Context())
	stop()

	for name, given := range map[string]struct {
		cmd *exec.Cmd
		// want is one of these, as Windows has an error of its own.
		want []error
	}{
		"nothing there": {
			exec.CommandContext(t.Context(), filepath.Join(t.TempDir(), "none")), []error{os.ErrNotExist, exec.ErrNotFound},
		},
		"told to stop before it ran": {exec.CommandContext(stopped, os.Args[0], "-test.run=^$"), []error{context.Canceled}},
	} {
		_, err := service.Attend(given.cmd, time.Minute, func() { t.Errorf("%s: it is said to run", name) })
		if !slices.ContainsFunc(given.want, func(want error) bool { return errors.Is(err, want) }) {
			t.Errorf("%s: %v, want %v", name, err, given.want)
		}
	}
}
