package link_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
)

func readAll(body io.Reader) (frames []string, err error) {
	in := link.NewFrames(body)

	for err == nil {
		var data string
		if data, err = in.Next(); err == nil {
			frames = append(frames, data)
		}
	}

	return frames, err //nolint:wrapcheck // the test looks at the error itself
}

func TestFramesAcrossChunksAndLineEndings(t *testing.T) {
	t.Parallel()

	const stream = ": keepalive\n\ndata: {\"a\":1}\r\n\r\nid: 2\ndata: x\ndata:y\n\ndata: part"

	for name, body := range map[string]io.Reader{
		"whole": strings.NewReader(stream), "byte by byte": iotest.OneByteReader(strings.NewReader(stream)),
	} {
		frames, err := readAll(body)
		if want := []string{"", `{"a":1}`, "x\ny"}; !slices.Equal(frames, want) || !errors.Is(err, io.EOF) {
			t.Errorf("%s: frames = %q, %v, want %q", name, frames, err, want)
		}
	}
}

func TestFramesHaveALimit(t *testing.T) {
	t.Parallel()

	fits := "data: " + strings.Repeat("x", 1<<20-100) + "\n\n"

	frames, err := readAll(strings.NewReader(fits + fits + "data: " + strings.Repeat("x", 1<<20) + "\n\n"))
	if len(frames) != 2 || !errors.Is(err, link.ErrFrameTooLong) {
		t.Errorf("%d frames, %v", len(frames), err)
	}
}

func TestIdleEndsWhatIsSilent(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, idle := link.WithIdle(t.Context(), time.Minute)
		started := time.Now()
		body, writer := io.Pipe()

		go func() {
			for range 3 {
				time.Sleep(50 * time.Second)

				_, _ = writer.Write([]byte("x"))
			}
		}()

		go func() { _, _ = io.Copy(io.Discard, idle.Reader(body)) }()

		<-ctx.Done()

		if cause := context.Cause(ctx); !errors.Is(cause, link.ErrSilent) || time.Since(started) != 210*time.Second {
			t.Errorf("ended after %s: %v", time.Since(started), cause)
		}

		writer.Close()

		ctx, idle = link.WithIdle(t.Context(), time.Minute)
		idle.Stop()
		time.Sleep(time.Hour)

		if ctx.Err() != nil {
			t.Error("it ended after it was no longer watched")
		}
	})
}

func TestTroubleIsSaidOnce(t *testing.T) {
	t.Parallel()

	var said []string

	trouble := link.NewTrouble(func(line string) { said = append(said, line) }, "starting")
	trouble.Begins("starting", "not said")
	trouble.Over("up")
	trouble.Over("not said")
	trouble.Begins("down", "down")
	trouble.Begins("down", "not said")
	trouble.Begins("refused", "refused")
	trouble.Over("up again")

	if want := []string{"up", "down", "refused", "up again"}; !slices.Equal(said, want) {
		t.Errorf("said %q, want %q", said, want)
	}
}
