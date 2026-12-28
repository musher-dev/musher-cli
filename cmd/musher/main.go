// Package main is the entry point for the Musher CLI.
package main

import (
	"fmt"
	"os"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli"
)

// Version information (set via ldflags during build).
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	os.Exit(run())
}

func run() (exitCode int) {
	// Restore cursor visibility on panic to prevent hidden cursor if process crashes during spinner.
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprint(os.Stderr, "\033[?25h")
			panic(r)
		}
	}()

	buildinfo.Version = version
	buildinfo.Commit = commit
	buildinfo.Date = date
	buildinfo.Edition = edition

	out := defaultOutput()

	rootCmd := newRootCmdWithOutput(out)
	if err := rootCmd.Execute(); err != nil {
		out.JSON = out.JSON || cli.AsksForJSON(os.Args[1:])

		return cli.HandleError(out, err)
	}

	return 0
}
