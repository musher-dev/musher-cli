package openclaw

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

const commandID = "6b3f0f8e-5c1a-4d7e-9a5e-0d6c1c1f0a01"

// driven is the driver, the fake it talks to, and the relay's end of it.
type driven struct {
	*OpenClaw

	fake *fake
	// saw is told of each event.
	saw    func(event wire.Event)
	events []wire.Event
}

// home is an OPENCLAW_STATE_DIR of a bridge that knows these threads.
func home(t *testing.T, known ...string) string {
	t.Helper()

	dir := t.TempDir()

	text, err := json.Marshal(known)
	if err != nil {
		t.Fatal(err)
	}

	if err := writePrivate(threadsFile(dir), text); err != nil {
		t.Fatal(err)
	}

	return dir
}

func threadsFile(dir string) string {
	return filepath.Join(dir, "musher-chat-bridge", "openclaw-threads.json")
}

func wantThreads(t *testing.T, dir string, want ...string) {
	t.Helper()

	text, err := os.ReadFile(threadsFile(dir))
	if err != nil {
		t.Fatal(err)
	}

	if wanted, err := json.Marshal(want); err != nil || !bytes.Equal(text, wanted) {
		t.Errorf("remembered %s, want %s, %v", text, wanted, err)
	}
}

func drive(t *testing.T, dir string, f *fake) *driven {
	t.Helper()

	made := &driven{fake: f}
	made.OpenClaw = New(&Options{
		StateDir: dir, Password: password, Version: "0.2.0", Emit: made.emitted, Say: f.log.Say, Transport: f.carrier(),
	})

	return made
}

func (d *driven) emitted(event wire.Event) {
	d.fake.with(func() { d.events = append(d.events, event) })

	if d.saw != nil {
		d.saw(event)
	}
}

// running runs the driver until the test ends it.
func (d *driven) running() (stop func()) {
	ctx, cancel := context.WithCancel(d.fake.t.Context())
	ended := make(chan struct{})

	go func() {
		defer close(ended)

		d.Run(ctx)
	}()

	return func() {
		cancel()
		<-ended
	}
}

// kinds are the types of the events so far, and what those say that ended something.
func (d *driven) kinds() []string {
	d.fake.mu.Lock()
	defer d.fake.mu.Unlock()

	kinds := make([]string, 0, len(d.events))

	for _, event := range d.events {
		switch event := event.(type) {
		case *wire.TurnFailed:
			kinds = append(kinds, event.TurnID+": "+event.Problem.Detail)
		case *wire.BridgeStatus:
			kinds = append(kinds, event.State)
		default:
			kinds = append(kinds, strings.TrimPrefix(fmt.Sprintf("%T", event), "*wire."))
		}
	}

	return kinds
}

// starting is the answer of an OpenClaw that is not ready.
func starting() map[string]any {
	answer := bad("UNAVAILABLE", "starting")
	answer["error"].(map[string]any)["retryable"] = true
	answer["error"].(map[string]any)["details"] = map[string]any{"reason": "startup-sidecars"}

	return answer
}

func wantSaid(t *testing.T, f *fake, want ...string) {
	t.Helper()

	said := f.log.String()
	if strings.Contains(said, password) || strings.Contains(said, "private") {
		t.Errorf("the log tells too much: %q", said)
	}

	lines := strings.Split(said, "\n")
	if !slices.EqualFunc(lines, want, strings.HasPrefix) {
		t.Errorf("logged %q, want %q", lines, want)
	}
}
