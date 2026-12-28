package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestCommandPolicyLifecycle holds the lifecycle of every command, the hidden ones
// included. A command that is not listed here is an ordinary one, so a new
// exception is a line somebody has to add.
func TestCommandPolicyLifecycle(t *testing.T) {
	t.Parallel()

	runnerMode := lifecycle{NoConfig: true, NoUpdates: true}
	reporter := lifecycle{Service: true, NoUpdates: true}
	quiet := lifecycle{NoUpdates: true}

	exceptions := map[string]lifecycle{
		"runner":              runnerMode,
		"runner fetch-source": runnerMode,
		"runner build":        runnerMode,
		"runner self-test":    runnerMode,
		"mcp":                 {NoConfig: true, NoUpdates: true},
		"mcp serve":           {Service: true, NoConfig: true, NoUpdates: true},
		"agent report":        reporter,
		"agent link":          reporter,
		"work":                quiet,
		"work list":           quiet,
		"work get":            quiet,
		"validate":            quiet,
		"update":              {NoUpdates: true, RootOK: true},
		"completion":          quiet,
		"__complete":          quiet,
	}

	root := newRootCmd()
	// Cobra adds this one while it executes.
	root.AddCommand(&cobra.Command{Use: cobra.ShellCompRequestCmd})

	seen := map[string]bool{}

	var walk func(cmd *cobra.Command)

	walk = func(cmd *cobra.Command) {
		name := strings.TrimPrefix(strings.TrimPrefix(cmd.CommandPath(), "musher"), " ")
		seen[name] = true

		got, want := lifecycleOf(cmd), exceptions[name]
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

	if got := lifecycleOf(cmd); got != (lifecycle{}) {
		t.Errorf("musher deployment update: lifecycle = %+v, want an ordinary command", got)
	}
}
