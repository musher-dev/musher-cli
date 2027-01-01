package hermes_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/chatbridge/hermes"
)

// TestEveryMessageBringsTheBriefing: Hermes forgets the instructions of a request with it.
func TestEveryMessageBringsTheBriefing(t *testing.T) {
	t.Parallel()

	dir := home(t)
	file := filepath.Join(dir, "briefing.md")
	told := newFake(t, dir, server(nil))
	told.Hermes = hermes.New(&hermes.Options{Home: dir, Briefing: file, Emit: told.emit, Say: told.log.Say, Transport: told})

	stop := told.running()
	defer stop()

	// One that was given no charter is told none.
	told.send("t", "a")

	write := func(text string) {
		t.Helper()

		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("You are Pip.")
	told.send("t", "b")
	told.send("t", "c")

	refused := func(what, want string) {
		t.Helper()

		before := len(told.changes())

		if _, err := told.Send(t.Context(), "t", "d", commandID); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want a refusal that it %q", what, err, want)
		}

		if after := told.changes(); len(after) != before {
			t.Errorf("%s: Hermes was sent %q", what, after[before:])
		}
	}

	write("")
	refused("an empty file", "is empty")

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	refused("a file that is gone", "is gone")

	if err := os.Mkdir(file, 0o700); err != nil {
		t.Fatal(err)
	}

	refused("a file that cannot be read", "cannot be read")

	want := []string{
		sent("a"),
		` {"input":"b","instructions":"You are Pip.","session_id":"t"}`,
		` {"input":"c","instructions":"You are Pip.","session_id":"t"}`,
	}

	if got := told.changes(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("Hermes was sent %q, want %q", got, want)
	}
}
