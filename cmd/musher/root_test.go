package main

import (
	"testing"
)

func TestRootCmdPersistentFlags(t *testing.T) {
	root := newRootCmd()

	flags := []string{
		"json", "quiet", "no-color", "no-input", "no-tui",
		"log-level", "log-format", "log-file", "log-stderr",
		"api-url", "api-key", "profile",
	}

	for _, name := range flags {
		if root.PersistentFlags().Lookup(name) == nil {
			t.Errorf("missing persistent flag: --%s", name)
		}
	}
}

func TestRootCmdHelp(t *testing.T) {
	root := newRootCmd()
	root.SetArgs(nil)

	if err := root.Execute(); err != nil {
		t.Fatalf("root help error = %v", err)
	}
}

func TestRootCmdGroups(t *testing.T) {
	root := newRootCmd()

	groups := root.Groups()
	wantGroups := map[string]bool{
		groupProject:      false,
		groupRun:          false,
		groupConfigure:    false,
		groupDiscover:     false,
		groupOrganization: false,
		groupMachine:      false,
		groupAgents:       false,
	}

	if len(groups) != len(wantGroups) {
		t.Errorf("len(groups) = %d, want %d", len(groups), len(wantGroups))
	}

	for _, g := range groups {
		if _, ok := wantGroups[g.ID]; ok {
			wantGroups[g.ID] = true
		}
	}

	for id, found := range wantGroups {
		if !found {
			t.Errorf("missing group %q", id)
		}
	}
}

func TestRootCmdRegistersAllTopLevelCommands(t *testing.T) {
	root := newRootCmd()

	want := map[string]bool{
		"init":       false,
		"work":       false,
		"mcp":        false,
		"build":      false,
		"deploy":     false,
		"deployment": false,
		"status":     false,
		"logs":       false,
		"desk":       false,
		"auth":       false,
		"config":     false,
		"doctor":     false,
		"update":     false,
		"version":    false,
		"completion": false,
	}

	for _, cmd := range root.Commands() {
		if _, ok := want[cmd.Name()]; ok {
			want[cmd.Name()] = true
		}
	}

	for name, found := range want {
		if !found {
			t.Errorf("missing top-level command %q", name)
		}
	}
}
