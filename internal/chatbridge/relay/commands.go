package relay

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/service"
)

const (
	// silence is how long the stream may say nothing. The relay sends a comment every
	// 15 seconds.
	silence = 75 * time.Second
	// soundAfter is how long a stream has to live to count as sound when it sent no
	// frame. One that ends at once must not start the waits anew, or a proxy that
	// misbehaves gets two connections a second for good.
	soundAfter = 30 * time.Second
)

// Handlers are what the reader of commands calls. Neither may wait.
type Handlers struct {
	// Connected is called each time the relay opens the stream.
	Connected func()
	// Command gets each command, those that come again included.
	Command func(command *wire.Command)
}

// ending is how one stream ended.
type ending struct {
	// gone means that chat is off for this agent.
	gone bool
	// sound means that the stream worked before it ended.
	sound bool
	// keyRefused means that the relay did not accept the key.
	keyRefused bool
	// away is how long a newer stream asked this bridge to stay off.
	away time.Duration
}

// Commands reads commands until ctx ends, or until the relay says that chat is off for
// this agent.
func (r *Relay) Commands(ctx context.Context, handlers *Handlers) {
	failures := 0

	for {
		end := r.read(ctx, handlers)
		if end.gone || ctx.Err() != nil {
			return
		}

		if end.sound || end.away > 0 {
			failures = 0
		}

		wait := end.away
		if wait == 0 {
			failures++
			wait = backoff.BridgeStream.Delay(failures, 0)
		}

		if end.keyRefused {
			wait = max(keyRefused, backoff.BridgeRefused.Delay(failures, 0))
		}

		if !service.Sleep(ctx, wait) {
			return
		}
	}
}

// read holds one stream open for as long as it lasts.
func (r *Relay) read(ctx context.Context, handlers *Handlers) ending {
	ctx, idle := link.WithIdle(ctx, silence)
	defer idle.Stop()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	request, err := r.request(ctx, http.MethodGet, commandsPath+"?instance="+url.QueryEscape(r.instance), http.NoBody)
	if err != nil {
		return ending{}
	}

	request.Header.Set("Accept", "text/event-stream")

	response, err := r.client.Do(request)
	if err != nil {
		if ctx.Err() == nil || errors.Is(context.Cause(ctx), link.ErrSilent) {
			r.stream.Begins("unreachable", "Musher's relay cannot be reached for commands. Trying again")
		}

		return ending{}
	}
	defer response.Body.Close()

	switch status := response.StatusCode; {
	case status == http.StatusGone:
		r.options.Say("Chat is off for this agent, so the bridge stops")

		return ending{gone: true}
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		r.stream.Begins("key", refusedWith("the command stream", status)+", so the chat key is not accepted. Trying again, at least a minute apart")

		return ending{keyRefused: true}
	case status/100 != http.StatusOK/100:
		r.stream.Begins(strconv.Itoa(status), refusedWith("the command stream", status)+". Trying again")

		return ending{}
	}

	opened := time.Now()

	handlers.Connected()

	end := r.frames(link.NewFrames(idle.Reader(response.Body)), handlers)
	if ctx.Err() != nil && !errors.Is(context.Cause(ctx), link.ErrSilent) {
		return end
	}

	end.sound = end.sound || time.Since(opened) >= soundAfter
	if !end.sound {
		r.stream.Begins("closed", "Musher's relay closes the command stream as soon as it opens. Trying again")
	}

	return end
}

// frames hands on the commands of one stream until it ends.
func (r *Relay) frames(frames *link.Frames, handlers *Handlers) (end ending) {
	for {
		data, err := frames.Next()
		if errors.Is(err, link.ErrFrameTooLong) {
			r.options.Say("Dropped the command stream: " + err.Error() + ". Connecting again")
		}

		if err != nil {
			return end
		}

		if !end.sound {
			end.sound = true

			r.stream.Over("Connected to Musher's relay")
		}

		if data == "" {
			continue
		}

		frame, ok := wire.ParseFrame(data)

		switch {
		case !ok:
			r.options.Say("Ignored a frame of the command stream that is no command")
		case frame.Away > 0:
			// Connecting again at once would replace the newer stream, and the two bridges
			// would take turns for good.
			r.options.Say("Another bridge of this agent took over the command stream. Connecting again in " + frame.Away.String())

			end.away = frame.Away

			return end
		default:
			handlers.Command(frame.Command)
		}
	}
}
