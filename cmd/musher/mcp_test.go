package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

func TestServeRefusesFlagsThatDoNotGoTogether(t *testing.T) {
	t.Setenv("MUSHER_DATA_HOME", t.TempDir())

	good := []string{"--desk", "support", "--name", "d2"}

	for want, args := range map[string][]string{
		"--desk is needed":            {"--role", "worker", "--name", "x"},
		"--role is needed":            good,
		"--name is needed":            {"--desk", "support", "--role", "feeder", "--name", " "},
		"--role does not take":        append(good, "--role", "owner"),
		"--desk does not take":        {"--desk", "Not A Desk", "--role", "feeder", "--name", "x"},
		"A worker needs --item":       append(good, "--role", "worker"),
		"--item is for --role worker": append(good, "--role", "feeder", "--item", "w-7k3f"),
		"--limit must be":             append(good, "--role", "coordinator", "--limit", "101"),
		"--limit is for":              append(good, "--role", "feeder", "--limit", "2"),
	} {
		t.Run(want, func(t *testing.T) {
			code, message := runForExitCode(t, append([]string{"mcp", "serve"}, args...))
			if code != clierrors.ExitUsage || !strings.Contains(message, want) {
				t.Errorf("exit %d, %q", code, message)
			}
		})
	}

	if entries, err := filepath.Glob(filepath.Join(os.Getenv("MUSHER_DATA_HOME"), "*")); err != nil || len(entries) > 0 {
		t.Errorf("a refused command made %v", entries)
	}
}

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

	stdout, _, err := runWork(t, false, "list")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "support:", "of at most 3")
}
