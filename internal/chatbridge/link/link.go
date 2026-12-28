// Package link is what the two ends of the chat bridge have in common: Musher's relay
// on one side and the harness on the other. Both send a stream of server-sent events
// that must not go silent, and with both there is trouble that is said once.
//
// It makes no request and knows neither end.
package link

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// maxFrame is how much a stream may send without ending a frame. One that sends more
// is broken or hostile.
const maxFrame = 1 << 20

var (
	// ErrFrameTooLong means that a stream sent more than 1 MiB without ending a frame.
	ErrFrameTooLong = errors.New("it sent over 1 MiB without ending a frame")
	// ErrSilent is the cause of a context that Idle ended.
	ErrSilent = errors.New("it was silent for too long")
)

// Frames reads server-sent events.
type Frames struct {
	in   *bufio.Reader
	size int
}

// NewFrames reads the events of a body.
func NewFrames(body io.Reader) *Frames { return &Frames{in: bufio.NewReader(body)} }

// Next is the data of the next frame, and empty for one that has none, such as the
// comment that keeps a stream open. What a stream leaves unfinished is lost.
func (f *Frames) Next() (data string, err error) {
	var lines []string

	f.size = 0

	for {
		line, err := f.line()
		if err != nil {
			return "", err
		}

		if line == "" {
			return strings.Join(lines, "\n"), nil
		}

		if value, ok := strings.CutPrefix(line, "data:"); ok {
			lines = append(lines, strings.TrimPrefix(value, " "))
		}
	}
}

func (f *Frames) line() (string, error) {
	var line []byte

	for {
		part, err := f.in.ReadSlice('\n')
		if f.size += len(part); f.size > maxFrame {
			return "", ErrFrameTooLong
		}

		line = append(line, part...)

		if err == nil {
			return strings.TrimRight(string(line), "\r\n"), nil
		}

		if !errors.Is(err, bufio.ErrBufferFull) {
			return "", repoerrors.Errorf("read an event stream: %w", err)
		}
	}
}

// Idle ends a request whose answer says nothing for too long.
type Idle struct {
	limit time.Duration
	timer *time.Timer
}

// WithIdle returns a context that ends with ErrSilent as its cause when limit passes
// and nothing is read through Reader.
func WithIdle(ctx context.Context, limit time.Duration) (context.Context, *Idle) {
	ctx, cancel := context.WithCancelCause(ctx)

	return ctx, &Idle{limit: limit, timer: time.AfterFunc(limit, func() { cancel(ErrSilent) })}
}

// Reader is body, and each byte read of it starts the time anew.
func (i *Idle) Reader(body io.Reader) io.Reader { return &watched{body: body, idle: i} }

// Stop stops watching. The context goes on.
func (i *Idle) Stop() { i.timer.Stop() }

type watched struct {
	body io.Reader
	idle *Idle
}

// Read implements io.Reader.
func (w *watched) Read(into []byte) (int, error) {
	count, err := w.body.Read(into)
	if count > 0 {
		w.idle.timer.Reset(w.idle.limit)
	}

	return count, err //nolint:wrapcheck // a reader hands on io.EOF as it is
}

// Trouble says what goes wrong once, when it begins, and once when it is over.
type Trouble struct {
	say func(line string)
	now string
}

// NewTrouble begins in the trouble called now, which nobody is told of, or in none
// when now is empty.
func NewTrouble(say func(line string), now string) *Trouble { return &Trouble{say: say, now: now} }

// Begins says the line, unless this kind of trouble is what there is already.
func (t *Trouble) Begins(kind, line string) {
	if t.now != kind {
		t.now = kind
		t.say(line)
	}
}

// Over says the line, unless there was no trouble.
func (t *Trouble) Over(line string) {
	if t.now != "" {
		t.now = ""
		t.say(line)
	}
}
