package openclaw

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge"
	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

// TestABridgeThatIsStoppedEndsItsTurns runs every part together: what a member sends
// reaches OpenClaw, and the relay hears the end of each turn before the bridge is gone.
func TestABridgeThatIsStoppedEndsItsTurns(t *testing.T) {
	t.Parallel()

	dir := home(t, "t")

	synctest.Test(t, func(t *testing.T) {
		body, stream := io.Pipe()
		server := bridgetest.NewRelay(t, func(request *http.Request) (*http.Response, error) {
			if request.Method == http.MethodPost {
				return bridgetest.Status(http.StatusNoContent)(request)
			}

			context.AfterFunc(request.Context(), func() { _ = stream.CloseWithError(request.Context().Err()) })

			return bridgetest.Stream(body)(request)
		})
		f := &fake{t: t, answer: starts()}
		link := relay.New(&relay.Options{
			Base: bridgetest.Base, Key: bridgetest.Key, Harness: Name, Version: "1", Say: f.log.Say, Transport: server,
		})
		driver := New(&Options{StateDir: dir, Password: password, Version: "1", Emit: link.Emit, Say: f.log.Say, Transport: f.carrier()})

		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})

		go func() {
			defer close(ended)

			chatbridge.Run(ctx, link, driver)
		}()

		time.Sleep(time.Second)

		if _, err := fmt.Fprintf(stream, "data: {\"commandId\":%q,\"type\":\"message.send\",\"threadId\":\"t\",\"text\":\"private\"}\n\n", commandID); err != nil {
			t.Fatal(err)
		}

		time.Sleep(time.Second)

		began := time.Now()

		stop()
		<-ended

		if took := time.Since(began); took > time.Second {
			t.Errorf("it took %s to stop", took)
		}

		var kinds []string

		calls := server.Calls()
		for index := range calls {
			if calls[index].Request.Method != http.MethodPost {
				continue
			}

			for _, event := range calls[index].Events(t) {
				if kind, _ := event["type"].(string); kind != "command.result" && kind != "bridge.status" {
					kinds = append(kinds, kind)
				}
			}
		}

		if !slices.Equal(kinds, []string{"turn.started", "message.delta", "turn.failed"}) {
			t.Errorf("sent %q", kinds)
		}

		if said := f.log.String(); strings.Contains(said, "private") || strings.Contains(said, password) {
			t.Errorf("logged %q", said)
		}
	})
}
