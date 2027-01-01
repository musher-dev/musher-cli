package output

import (
	"io"
	"os"
	"sync"
	"time"

	"github.com/musher-dev/musher-cli/internal/terminal"
)

// Spinner creates a new spinner for long operations.
func (w *Writer) Spinner(message string) *Spinner {
	if w.Quiet || w.JSON || !w.terminal.SpinnersEnabled() || goesToFile(w.Err) {
		return &Spinner{
			disabled: true,
			silent:   w.Quiet || w.JSON,
			message:  message,
			writer:   w,
		}
	}

	return &Spinner{
		message: message,
		writer:  w,
	}
}

// goesToFile reports whether a stream is a file or a pipe, which keeps every frame.
func goesToFile(stream io.Writer) bool {
	file, isFile := stream.(*os.File)

	return isFile && !terminal.IsTerminal(file)
}

// spinnerFrames are drawn one after the other, each for spinnerPace.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const (
	spinnerPace = 100 * time.Millisecond

	// A terminal reads these. On Windows, fatih/color asks the console to.
	hideCursor = "\x1b[?25l"
	showCursor = "\x1b[?25h"
	eraseLine  = "\r\x1b[K"
	// Without wrapping, a long message is cut at the edge, and one line is all there is to erase.
	wrapOff = "\x1b[?7l"
	wrapOn  = "\x1b[?7h"
)

// Spinner shows that something is going on: a moving line on a terminal, and elsewhere a
// text that is printed once.
type Spinner struct {
	writer *Writer

	// mu guards message, which the moving line reads.
	mu      sync.Mutex
	message string

	// stop ends the moving line and drawn says that it has ended. Both are nil while none moves.
	stop, drawn chan struct{}

	disabled bool
	silent   bool // no fallback text (JSON or quiet mode)
}

// Start begins the spinner animation.
func (s *Spinner) Start() {
	if s.disabled {
		if !s.silent {
			s.writer.Print("%s... ", s.message)
		}

		return
	}

	if s.stop != nil {
		return
	}

	s.stop, s.drawn = make(chan struct{}), make(chan struct{})
	go s.draw(s.stop, s.drawn)
}

// draw moves the line until stop is closed, and leaves nothing of it behind.
func (s *Spinner) draw(stop <-chan struct{}, drawn chan<- struct{}) {
	defer close(drawn)

	pace := time.NewTicker(spinnerPace)
	defer pace.Stop()

	s.writer.toTerminal(hideCursor)
	defer s.writer.toTerminal(eraseLine + showCursor)

	for frame := 0; ; frame++ {
		s.mu.Lock()
		message := s.message
		s.mu.Unlock()

		s.writer.toTerminal(eraseLine + wrapOff + spinnerFrames[frame%len(spinnerFrames)] + " " + message + wrapOn)

		select {
		case <-stop:
			return
		case <-pace.C:
		}
	}
}

// toTerminal writes what only a terminal shows. Nothing depends on it, so a failure is no error.
func (w *Writer) toTerminal(text string) {
	_, _ = io.WriteString(w.Err, text) //nolint:errcheck // see above
}

// Stop stops the spinner animation.
func (s *Spinner) Stop() {
	if s.stop == nil {
		return
	}

	close(s.stop)
	<-s.drawn
	s.stop, s.drawn = nil, nil
}

// StopWithSuccess stops spinner and shows success message.
func (s *Spinner) StopWithSuccess(message string) {
	if s.disabled {
		if !s.silent {
			s.writer.Println("done")

			if message != "" {
				s.writer.Success("%s", message)
			}
		}

		return
	}

	s.Stop()

	if message != "" {
		s.writer.Success("%s", message)
	}
}

// StopWithFailure stops spinner and shows failure message.
func (s *Spinner) StopWithFailure(message string) {
	if s.disabled {
		if !s.silent {
			s.writer.Println("failed")

			if message != "" {
				s.writer.Failure("%s", message)
			}
		}

		return
	}

	s.Stop()

	if message != "" {
		s.writer.Failure("%s", message)
	}
}

// StopWithWarning stops spinner and shows warning message.
func (s *Spinner) StopWithWarning(message string) {
	if s.disabled {
		if !s.silent {
			s.writer.Println("warning")

			if message != "" {
				s.writer.Warning("%s", message)
			}
		}

		return
	}

	s.Stop()

	if message != "" {
		s.writer.Warning("%s", message)
	}
}

// UpdateMessage changes the spinner message.
func (s *Spinner) UpdateMessage(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.message = message
}
