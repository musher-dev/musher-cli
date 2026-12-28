// Package version is `musher version`.
package version

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/output"
)

// Info represents version information for JSON output.
type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
	// Edition is full or slim.
	Edition string `json:"edition"`
}

// New makes `musher version`.
func New(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[Info]{
		Use:     "version",
		Short:   "Show version information",
		Long:    `Display the musher binary version, git commit, and build date.`,
		Example: `  musher version`,
		Local:   true,
		Fetch: func(context.Context, *kit.Call) (Info, error) {
			return Info{Version: buildinfo.Version, Commit: buildinfo.Commit, Date: buildinfo.Date, Edition: buildinfo.Edition}, nil
		},
		Text: func(out *output.Writer, info Info) {
			out.Print("musher %s\n", info.Version)
			out.Print("  commit: %s\n", info.Commit)
			out.Print("  built:  %s\n", info.Date)
			out.Print("  edition: %s\n", info.Edition)
		},
	})
}
