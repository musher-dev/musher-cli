package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/musher-dev/musher-cli/internal/backoff"
)

// held is an installed program that another one has open, and lets nobody rename.
func held(t *testing.T) (path string, release func()) {
	t.Helper()

	path = filepath.Join(t.TempDir(), "musher.exe")
	if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}

	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}

	// Without FILE_SHARE_DELETE, as most programs open a file.
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}

	var closed bool

	release = func() {
		if !closed {
			closed = true

			if err := windows.CloseHandle(handle); err != nil {
				t.Error(err)
			}
		}
	}

	return path, release
}

func wantProgram(t *testing.T, path, want string) {
	t.Helper()

	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("the program is %q, %v, want %q", got, err, want)
	}
}

func TestReplaceWaitsForAFileInUse(t *testing.T) {
	t.Parallel()

	path, release := held(t)
	done := make(chan error, 1)

	go func() { done <- replace(t.Context(), path, []byte("new")) }()

	select {
	case err := <-done:
		release()
		t.Fatalf("it ended with %v while the file was in use", err)
	case <-time.After(time.Second):
	}

	release()

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	wantProgram(t, path, "new")
}

func TestReplaceGivesUpOnAFileThatStaysInUse(t *testing.T) {
	t.Parallel()

	path, release := held(t)
	started := time.Now()
	err := replace(t.Context(), path, []byte("new"))
	took := time.Since(started)

	release()

	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Errorf("it ended with %v, want that the file is in use", err)
	}

	var waits time.Duration
	for failures := 1; failures < backoff.FileInUse.Tries; failures++ {
		waits += backoff.FileInUse.Delay(failures, 0)
	}

	if took < waits {
		t.Errorf("it gave up after %s, want %s of waiting", took, waits)
	}

	wantProgram(t, path, "old")
}

func TestReplaceStopsWaitingWhenToldTo(t *testing.T) {
	t.Parallel()

	path, release := held(t)
	ctx, stop := context.WithCancel(t.Context())
	stop()

	err := replace(ctx, path, []byte("new"))

	release()

	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Errorf("it ended with %v, want that the file is in use", err)
	}

	wantProgram(t, path, "old")
}
