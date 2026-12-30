package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestServeEndsWithItsClient(t *testing.T) {
	t.Setenv("MUSHER_DATA_HOME", t.TempDir())

	out, printed, _ := testWriter(false, false)
	root := newRootCmdWithOutput(out)

	var protocol bytes.Buffer

	root.SetIn(strings.NewReader(""))
	root.SetOut(&protocol)
	root.SetArgs([]string{"mcp", "serve", "--desk", "support", "--role", "coordinator", "--limit", "3"})

	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	if protocol.Len()+printed.Len() > 0 {
		t.Errorf("printed %q and %q", protocol.String(), printed.String())
	}

	root = newRootCmdWithOutput(out)
	root.SetArgs([]string{"desk", "work", "list", "--local"})

	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	wantAll(t, printed.String(), "support:", "of at most 3")
}
