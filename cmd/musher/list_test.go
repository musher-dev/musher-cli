package main

import (
	"bytes"
	"strings"
	"testing"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// TestReadCommandsRequireCredentials pins the first thing every read command
// does: without a credential it must fail with the auth exit code rather than
// with a confusing network error.
func TestReadCommandsRequireCredentials(t *testing.T) {
	for _, args := range [][]string{
		{"deployment", "list"},
		{"deployment", "status", "api"},
		{"deployment", "logs", "api"},
		{"status", "api"},
		{"logs", "api"},
		{"deploy", "api", "--image", "ghcr.io/acme/api:v1", "--yes"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
			t.Setenv("MUSHER_API_KEY", "")
			t.Setenv("MUSHER_CONFIG_HOME", t.TempDir())

			root := newRootCmd()
			root.SilenceErrors = true
			root.SilenceUsage = true
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			root.SetArgs(args)

			err := root.Execute()
			if err == nil {
				t.Fatalf("%v without credentials should fail", args)
			}

			var cliErr *clierrors.CLIError
			if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitAuth {
				t.Fatalf("err = %v, want an auth CLIError", err)
			}
		})
	}
}
