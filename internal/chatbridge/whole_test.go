package chatbridge_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/chatbridge"
	"github.com/musher-dev/musher-cli/internal/chatbridge/hermes"
	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

type roundTrip func(request *http.Request) (*http.Response, error)

// RoundTrip implements http.RoundTripper.
func (r roundTrip) RoundTrip(request *http.Request) (*http.Response, error) { return r(request) }

// TestAMessageGoesToHermesAndComesBack runs every part together: what a member sends
// reaches Hermes, and what Hermes answers reaches the relay, in order.
func TestAMessageGoesToHermesAndComesBack(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".env"), []byte("API_SERVER_KEY=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	synctest.Test(t, func(t *testing.T) {
		body, stream := io.Pipe()
		server := bridgetest.NewRelay(t, func(request *http.Request) (*http.Response, error) {
			if request.Method == http.MethodPost {
				return bridgetest.Status(http.StatusNoContent)(request)
			}

			context.AfterFunc(request.Context(), func() { _ = stream.CloseWithError(request.Context().Err()) })

			return bridgetest.Stream(body)(request)
		})
		log := &bridgetest.Log{}
		link := relay.New(&relay.Options{
			Base: bridgetest.Base, Key: bridgetest.Key, Harness: hermes.Name, Version: "1", Say: log.Say, Transport: server,
		})
		driver := hermes.New(&hermes.Options{Home: home, Emit: link.Emit, Say: log.Say, Transport: roundTrip(answerAsHermes)})

		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})

		go func() {
			defer close(ended)

			chatbridge.Run(ctx, link, driver)
		}()

		time.Sleep(time.Second)

		if _, err := fmt.Fprintf(stream, "data: {\"commandId\":%q,%s}\n\n", uuid.NewString(), hello); err != nil {
			t.Fatal(err)
		}

		time.Sleep(time.Second)
		stop()
		<-ended

		var kinds []string

		calls := server.Calls()
		for index := range calls {
			if calls[index].Request.Method != http.MethodPost {
				continue
			}

			for _, event := range calls[index].Events(t) {
				kinds = append(kinds, event["type"].(string))
			}
		}

		kinds = slices.DeleteFunc(kinds, func(kind string) bool { return kind == "bridge.status" })
		// The result and the reply are made beside each other.
		result := slices.Index(kinds, "command.result")

		want := []string{"turn.started", "message.delta", "turn.completed"}
		if result < 1 || !slices.Equal(slices.Delete(slices.Clone(kinds), result, result+1), want) {
			t.Errorf("sent %q", kinds)
		}

		if said := log.String(); strings.Contains(said, "hello") || strings.Count(said, "\n") != 1 {
			t.Errorf("logged %q", said)
		}
	})
}

func answerAsHermes(request *http.Request) (*http.Response, error) {
	text := `{}`

	switch path := request.URL.Path; {
	case strings.HasPrefix(path, "/api/sessions/"):
		text = `{"session":{"id":"t1"}}`
	case path == "/v1/runs":
		text = `{"run_id":"r1"}`
	case strings.HasSuffix(path, "/events"):
		text = "data: {\"event\":\"message.delta\",\"delta\":\"hello\"}\n\ndata: {\"event\":\"run.completed\",\"output\":\"hello\"}\n\n"
	}

	return bridgetest.Text(text)(request)
}
