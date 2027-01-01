package output

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/terminal"
)

func TestSpinnerMoves(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		w, stdout, stderr := newTestWriter()
		w.terminal = &terminal.Info{IsTTY: true}

		s := w.Spinner("loading")
		s.Start()
		s.Start() // a second one changes nothing

		time.Sleep(spinnerPace + spinnerPace/2)
		s.UpdateMessage("still loading")
		time.Sleep(spinnerPace)
		s.StopWithSuccess("")
		s.Stop() // neither does this

		const line = eraseLine + wrapOff

		drawn, after, _ := strings.Cut(stderr.String(), eraseLine+showCursor)
		if want := hideCursor + line + "⠋ loading" + wrapOn + line + "⠙ loading" + wrapOn + line + "⠹ still loading" + wrapOn; drawn != want {
			t.Errorf("drew %q, want %q", drawn, want)
		}

		if after != "" {
			t.Errorf("after the line was erased: %q", after)
		}

		if stdout.Len() != 0 {
			t.Errorf("stdout has %q", stdout.String())
		}

		// It can go on.
		s.Start()
		s.Stop()
	})
}

// TestSpinnerKeepsOutOfFiles: the person is at a terminal, and only the errors go to a file.
func TestSpinnerKeepsOutOfFiles(t *testing.T) {
	t.Parallel()

	file, err := os.Create(filepath.Join(t.TempDir(), "errors.log"))
	if err != nil {
		t.Fatal(err)
	}

	defer file.Close()

	w, stdout, _ := newTestWriter()
	w.Err, w.terminal = file, &terminal.Info{IsTTY: true}

	s := w.Spinner("loading")
	s.Start()
	s.Stop()

	if kept, err := os.ReadFile(file.Name()); err != nil || len(kept) != 0 {
		t.Errorf("the file has %q, %v", kept, err)
	}

	if !strings.Contains(stdout.String(), "loading") {
		t.Errorf("stdout has %q", stdout.String())
	}
}
