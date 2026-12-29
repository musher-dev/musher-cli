package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/meta"
)

// TestCommandPolicyLifecycle holds the lifecycle of every command, the hidden ones
// included. A command that is not listed here is an ordinary one, so a new
// exception is a line somebody has to add.
func TestCommandPolicyLifecycle(t *testing.T) {
	t.Parallel()

	runnerMode := meta.Lifecycle{NoConfig: true, NoUpdates: true}
	reporter := meta.Lifecycle{Service: true, NoUpdates: true}
	quiet := meta.Lifecycle{NoUpdates: true}

	exceptions := map[string]meta.Lifecycle{
		"runner":              runnerMode,
		"runner fetch-source": runnerMode,
		"runner build":        runnerMode,
		"runner self-test":    runnerMode,
		"mcp":                 {NoConfig: true, NoUpdates: true},
		"mcp serve":           {Service: true, NoConfig: true, NoUpdates: true},
		"agent report":        reporter,
		"desk work sync":      reporter,

		"hosted-agent":                 {NoConfig: true, NoUpdates: true},
		"hosted-agent chat-bridge":     {NoConfig: true, NoUpdates: true},
		"hosted-agent chat-bridge run": {Service: true, NoConfig: true, NoUpdates: true},

		"agent link": reporter,
		"agent run":  {NoUpdates: true, HandsOver: true},
		"work":       quiet,
		"work list":  quiet,
		"work get":   quiet,
		"validate":   quiet,
		"update":     {NoUpdates: true, RootOK: true},
		"completion": quiet,
		"__complete": quiet,
	}

	root := newRootCmd()
	// Cobra adds this one while it executes.
	root.AddCommand(&cobra.Command{Use: cobra.ShellCompRequestCmd})

	seen := map[string]bool{}

	var walk func(cmd *cobra.Command)

	walk = func(cmd *cobra.Command) {
		name := strings.TrimPrefix(strings.TrimPrefix(cmd.CommandPath(), "musher"), " ")
		seen[name] = true

		got, want := meta.LifecycleOf(cmd), exceptions[name]
		if got != want {
			t.Errorf("musher %s: lifecycle = %+v, want %+v", name, got, want)
		}

		if got.Service && !got.NoUpdates {
			t.Errorf("musher %s is a service that would replace its own binary", name)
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

// A noun's verb can have the name of a root command.
func TestLifecycleIsNotReadFromAName(t *testing.T) {
	t.Parallel()

	cmd, _, err := newRootCmd().Find([]string{"deployment", "update"})
	if err != nil {
		t.Fatal(err)
	}

	if got := meta.LifecycleOf(cmd); got != (meta.Lifecycle{}) {
		t.Errorf("musher deployment update: lifecycle = %+v, want an ordinary command", got)
	}
}
