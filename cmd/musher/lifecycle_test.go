package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// hooks is what the root command's hooks do around a command.
type hooks struct {
	config, updater, notice, rootWarning bool
}

// TestCommandPolicyLifecycle holds the hooks of every command, the hidden ones
// included. A command that is not listed here has all four, so a new exception is a
// line somebody has to add.
func TestCommandPolicyLifecycle(t *testing.T) {
	t.Parallel()

	ordinary := hooks{config: true, updater: true, notice: true, rootWarning: true}
	unattended := hooks{rootWarning: true}
	local := hooks{config: true, rootWarning: true}

	exceptions := map[string]hooks{
		"runner":              unattended,
		"runner fetch-source": unattended,
		"runner build":        unattended,
		"runner self-test":    unattended,
		"mcp":                 unattended,
		"mcp serve":           unattended,
		"agent report":        local,
		"agent link":          local,
		"work":                local,
		"work list":           local,
		"work get":            local,
		"validate":            {config: true, notice: true, rootWarning: true},
		"update":              {config: true, updater: true},
		"completion":          {config: true, updater: true, rootWarning: true},
		"__complete":          {config: true, updater: true, rootWarning: true},
	}

	root := newRootCmd()
	// Cobra adds this one while it executes.
	root.AddCommand(&cobra.Command{Use: cobra.ShellCompRequestCmd})

	seen := map[string]bool{}

	var walk func(cmd *cobra.Command)

	walk = func(cmd *cobra.Command) {
		name := strings.TrimPrefix(strings.TrimPrefix(cmd.CommandPath(), "musher"), " ")
		seen[name] = true

		want, listed := exceptions[name]
		if !listed {
			want = ordinary
		}

		got := hooks{
			config: loadsConfig(cmd), updater: startsUpdater(cmd),
			notice: shouldShowUpdateNotice(cmd), rootWarning: warnsAsRoot(cmd),
		}
		if got != want {
			t.Errorf("musher %s: hooks = %+v, want %+v", name, got, want)
		}

		for _, child := range cmd.Commands() {
			walk(child)
		}
	}

	walk(root)

	for name := range exceptions {
		if !seen[name] {
			t.Errorf("musher %s is listed here and does not exist", name)
		}
	}
}
