package main

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/output"
)

// VersionInfo represents version information for JSON output.
type VersionInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

func newVersionCmd() *cobra.Command {
	return newGetCmd(&getSpec[VersionInfo]{
		Use:     "version",
		Short:   "Show version information",
		Long:    `Display the musher binary version, git commit, and build date.`,
		Example: `  musher version`,
		Local:   true,
		Fetch: func(context.Context, *call) (VersionInfo, error) {
			return VersionInfo{Version: buildinfo.Version, Commit: buildinfo.Commit, Date: buildinfo.Date}, nil
		},
		Text: func(out *output.Writer, info VersionInfo) {
			out.Print("musher %s\n", info.Version)
			out.Print("  commit: %s\n", info.Commit)
			out.Print("  built:  %s\n", info.Date)
		},
	})
}
