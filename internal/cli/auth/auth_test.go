package auth

import (
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
)

func TestAuthCommandRegistersExpectedSubcommands(t *testing.T) {
	cmd := New(kit.Factory{})

	want := map[string]bool{
		"login":  false,
		"logout": false,
		"status": false,
	}

	for _, subcommand := range cmd.Commands() {
		if _, ok := want[subcommand.Name()]; ok {
			want[subcommand.Name()] = true
		}
	}

	for name, found := range want {
		if !found {
			t.Fatalf("missing auth subcommand %q", name)
		}
	}
}

func TestAuthCommandRunsHelpByDefault(t *testing.T) {
	cmd := New(kit.Factory{})
	cmd.SetArgs(nil)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("auth help execution failed: %v", err)
	}
}
