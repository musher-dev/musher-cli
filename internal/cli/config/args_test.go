package config

import (
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
)

func TestFlattenMapSimple(t *testing.T) {
	src := map[string]any{
		"api.url": "https://api.musher.dev",
		"debug":   true,
	}

	result := flattenMap("", src)

	if result["api.url"] != "https://api.musher.dev" {
		t.Errorf("api.url = %v, want %q", result["api.url"], "https://api.musher.dev")
	}

	if result["debug"] != true {
		t.Errorf("debug = %v, want true", result["debug"])
	}
}

func TestConfigListCmdUse(t *testing.T) {
	cmd := newConfigListCmd(kit.Factory{})
	if cmd.Use != "list" {
		t.Errorf("Use = %q, want %q", cmd.Use, "list")
	}
}

func TestConfigGetCmdUse(t *testing.T) {
	cmd := newConfigGetCmd(kit.Factory{})
	if cmd.Use != "get <key>" {
		t.Errorf("Use = %q, want %q", cmd.Use, "get <key>")
	}
}

func TestConfigSetCmdUse(t *testing.T) {
	cmd := newConfigSetCmd(kit.Factory{})
	if cmd.Use != "set <key> <value>" {
		t.Errorf("Use = %q, want %q", cmd.Use, "set <key> <value>")
	}
}

func TestConfigSetRequiresExactlyTwoArgs(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"zero args", []string{}},
		{"one arg", []string{"key"}},
		{"three args", []string{"key", "value", "extra"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newConfigSetCmd(kit.Factory{})
			cmd.SetArgs(tt.args)

			err := cmd.Execute()
			if err == nil {
				t.Error("expected error for wrong number of arguments")
			}
		})
	}
}

func TestConfigGetRequiresExactlyOneArg(t *testing.T) {
	cmd := newConfigGetCmd(kit.Factory{})
	cmd.SetArgs([]string{})

	err := cmd.Execute()
	if err == nil {
		t.Error("expected error for zero arguments")
	}
}
