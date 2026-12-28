//go:build unix

package service

import (
	"syscall"
	"testing"
	"time"
)

// Not parallel: the signal goes to the whole test process.
func TestContextEndsOnEachSignal(t *testing.T) { //nolint:paralleltest // see above
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		ctx, stop := Context(t.Context())

		if err := syscall.Kill(syscall.Getpid(), signal); err != nil {
			t.Fatal(err)
		}

		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
			t.Errorf("%s did not end the context", signal)
		}

		stop()
	}
}
