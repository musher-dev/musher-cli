package config

import (
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
)

func TestNewConfigCmd(t *testing.T) {
	cmd := New(kit.Factory{})

	if cmd.Use != "config" {
		t.Errorf("Use = %q, want %q", cmd.Use, "config")
	}

	subcommands := cmd.Commands()
	want := map[string]bool{"list": false, "get": false, "set": false}

	for _, sub := range subcommands {
		if _, ok := want[sub.Name()]; ok {
			want[sub.Name()] = true
		}
	}

	for name, found := range want {
		if !found {
			t.Errorf("missing subcommand %q", name)
		}
	}
}

func TestConfigGetRequiresArg(t *testing.T) {
	cmd := newConfigGetCmd(kit.Factory{})
	cmd.SetArgs([]string{})

	err := cmd.Execute()
	if err == nil {
		t.Error("expected error for missing argument")
	}
}

func TestConfigSetRequiresTwoArgs(t *testing.T) {
	cmd := newConfigSetCmd(kit.Factory{})
	cmd.SetArgs([]string{"only-one"})

	err := cmd.Execute()
	if err == nil {
		t.Error("expected error for single argument")
	}
}
