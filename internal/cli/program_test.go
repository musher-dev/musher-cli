package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// openHome is a home screen that opens wherever it is asked to.
type openHome struct{ ran int }

func (*openHome) Opens(*output.Writer, bool) bool { return true }

func (h *openHome) Run(context.Context, *output.Writer) error {
	h.ran++

	return nil
}

// TestProgramIsWhatItIsGiven builds a program of one command, as another edition would.
func TestProgramIsWhatItIsGiven(t *testing.T) {
	testutil.OverridePaths(t, t.TempDir())

	run := func(home Home, args ...string) string {
		t.Helper()

		out, stdout, stderr := clitest.Writer(false, false)
		command := func(name string, hidden bool) *cobra.Command {
			return &cobra.Command{Use: name, Short: "Says " + name, Hidden: hidden, Run: func(*cobra.Command, []string) { out.Println("ran " + name) }}
		}

		root := NewRoot(out, &Program{
			Groups: []Group{{ID: "one", Title: "Only one:", Commands: []*cobra.Command{command("hello", false)}}},
			Hidden: []*cobra.Command{command("secret", true)},
			Home:   home,
		})
		root.SetArgs(args)
		root.SetOut(stdout)

		if err := root.ExecuteContext(t.Context()); err != nil {
			t.Fatalf("musher %q: %v, stderr %s", args, err, stderr)
		}

		return stdout.String()
	}

	help := run(nil)
	clitest.WantAll(t, help, "Only one:", "Says hello", "https://docs.musher.dev/")

	if strings.Contains(help, "Says secret") {
		t.Errorf("help = %q, want no hidden command", help)
	}

	home := &openHome{}
	if shown := run(home); shown != "" || home.ran != 1 {
		t.Errorf("stdout = %q and home ran %d times, want the home screen alone", shown, home.ran)
	}

	if shown := run(home, "hello"); shown != "ran hello\n" || home.ran != 1 {
		t.Errorf("stdout = %q and home ran %d times, want the command alone", shown, home.ran)
	}

	clitest.WantAll(t, run(nil, "secret"), "ran secret")
}

// seenUpdates counts what the root command asks of it.
type seenUpdates struct{ looked, told int }

func (u *seenUpdates) Look() { u.looked++ }

func (u *seenUpdates) Tell(*output.Writer) { u.told++ }

// TestUpdatesRunBesideOrdinaryCommands also runs a program that has none, which must
// neither look nor fail.
func TestUpdatesRunBesideOrdinaryCommands(t *testing.T) {
	testutil.OverridePaths(t, t.TempDir())

	updates := &seenUpdates{}

	for _, test := range []struct {
		updates  Updates
		declared meta.Lifecycle
		want     seenUpdates
	}{
		{nil, meta.Lifecycle{}, seenUpdates{}},
		{updates, meta.Lifecycle{NoUpdates: true}, seenUpdates{}},
		{updates, meta.Lifecycle{NoConfig: true}, seenUpdates{}},
		{updates, meta.Lifecycle{}, seenUpdates{looked: 1, told: 1}},
	} {
		out, _, _ := clitest.Writer(false, false)
		hello := meta.WithLifecycle(&cobra.Command{Use: "hello", Run: func(*cobra.Command, []string) {}}, test.declared)

		root := NewRoot(out, &Program{Groups: []Group{{ID: "one", Title: "One:", Commands: []*cobra.Command{hello}}}, Updates: test.updates})
		root.SetArgs([]string{"hello"})

		if err := root.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}

		if *updates != test.want {
			t.Errorf("%+v: updates = %+v, want %+v", test.declared, *updates, test.want)
		}
	}
}
