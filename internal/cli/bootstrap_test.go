package cli

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

func TestConfigureRootRuntimeDefaults(t *testing.T) {
	testutil.OverridePaths(t, t.TempDir())

	var stdout, stderr bytes.Buffer

	out := output.NewWriter(&stdout, &stderr, &terminal.Info{})
	cmd := &cobra.Command{Use: "test"}
	cmd.SetContext(t.Context())

	state, err := configureRootRuntime(cmd, out, &rootFlags{}, nil)
	if err != nil {
		t.Fatalf("configureRootRuntime() error = %v", err)
	}

	if state == nil {
		t.Fatal("state is nil")
	}

	if state.out != out {
		t.Error("state.out does not match provided writer")
	}
}

func TestConfigureRootRuntimeWithFlags(t *testing.T) {
	testutil.OverridePaths(t, t.TempDir())

	var stdout, stderr bytes.Buffer

	out := output.NewWriter(&stdout, &stderr, &terminal.Info{})
	cmd := &cobra.Command{Use: "test"}
	cmd.SetContext(t.Context())

	state, err := configureRootRuntime(cmd, out, &rootFlags{
		jsonOutput: true, quiet: true, noInput: true, noColor: true,
		logLevel: "debug", logFormat: "text", logStderr: "off",
	}, nil)
	if err != nil {
		t.Fatalf("configureRootRuntime() error = %v", err)
	}

	// Ensure logger file handle is closed so t.TempDir cleanup succeeds on Windows.
	if cmd.PostRunE != nil {
		t.Cleanup(func() { _ = cmd.PostRunE(cmd, nil) })
	}

	if !out.JSON {
		t.Error("expected JSON=true")
	}

	if !out.Quiet {
		t.Error("expected Quiet=true")
	}

	if !out.NoInput {
		t.Error("expected NoInput=true")
	}

	if state.out != out {
		t.Error("state.out does not match provided writer")
	}
}

// A package with no context logs through slog itself, and its lines follow the
// same settings: the level, and the file instead of a terminal that is not ours.
func TestConfigureRootRuntimeHoldsPlainSlogToTheSettings(t *testing.T) {
	testutil.OverridePaths(t, t.TempDir())

	before := slog.Default()

	t.Cleanup(func() { slog.SetDefault(before) })

	logFile := filepath.Join(t.TempDir(), "musher.log")
	out := output.NewWriter(&bytes.Buffer{}, &bytes.Buffer{}, &terminal.Info{})
	cmd := &cobra.Command{Use: "test"}
	cmd.SetContext(t.Context())

	flags := &rootFlags{logLevel: "error", logFile: logFile, logStderr: "off"}
	if _, err := configureRootRuntime(cmd, out, flags, nil); err != nil {
		t.Fatalf("configureRootRuntime() error = %v", err)
	}

	slog.Warn("below the level")
	slog.Error("at the level")

	if err := cmd.PostRunE(cmd, nil); err != nil {
		t.Fatalf("PostRunE() error = %v", err)
	}

	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}

	if strings.Contains(string(logged), "below the level") || !strings.Contains(string(logged), "at the level") {
		t.Errorf("log = %q, want the error alone", logged)
	}
}

func TestConfigureRootRuntimeInvalidLogLevel(t *testing.T) {
	testutil.OverridePaths(t, t.TempDir())

	var stdout, stderr bytes.Buffer

	out := output.NewWriter(&stdout, &stderr, &terminal.Info{})
	cmd := &cobra.Command{Use: "test"}
	cmd.SetContext(t.Context())

	_, err := configureRootRuntime(cmd, out, &rootFlags{logLevel: "INVALID_LEVEL"}, nil)
	if err == nil {
		t.Fatal("expected error for invalid log level")
	}
}

func TestWrapPostRunCleanupNilPostRun(t *testing.T) {
	called := false
	cleanup := func() error {
		called = true
		return nil
	}

	wrapped := wrapPostRunCleanup(nil, cleanup)
	if err := wrapped(nil, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !called {
		t.Error("cleanup was not called")
	}
}

func TestWrapPostRunCleanupWithPostRun(t *testing.T) {
	var order []string

	postRun := func(cmd *cobra.Command, args []string) error {
		order = append(order, "postRun")
		return nil
	}

	cleanup := func() error {
		order = append(order, "cleanup")
		return nil
	}

	wrapped := wrapPostRunCleanup(postRun, cleanup)
	if err := wrapped(nil, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(order) != 2 || order[0] != "postRun" || order[1] != "cleanup" {
		t.Errorf("execution order = %v, want [postRun, cleanup]", order)
	}
}

func TestWrapPostRunCleanupPostRunError(t *testing.T) {
	postRun := func(cmd *cobra.Command, args []string) error {
		return errors.New("postRun failed")
	}

	cleanupCalled := false
	cleanup := func() error {
		cleanupCalled = true
		return nil
	}

	wrapped := wrapPostRunCleanup(postRun, cleanup)

	err := wrapped(nil, nil)
	if err == nil {
		t.Fatal("expected error from postRun")
	}

	if !strings.Contains(err.Error(), "postRun failed") {
		t.Errorf("error = %q, want postRun failed", err.Error())
	}

	if !cleanupCalled {
		t.Error("cleanup should be called even when postRun fails")
	}
}

func TestWrapPostRunCleanupCleanupError(t *testing.T) {
	cleanup := func() error {
		return errors.New("cleanup failed")
	}

	wrapped := wrapPostRunCleanup(nil, cleanup)

	err := wrapped(nil, nil)
	if err == nil {
		t.Fatal("expected error from cleanup")
	}
}
