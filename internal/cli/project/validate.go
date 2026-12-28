package project

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// NewValidate makes `musher validate`.
func NewValidate() *cobra.Command {
	return meta.WithLifecycle(&cobra.Command{
		Use:   "validate [path...]",
		Short: "Check a project's Musher documents without a network",
		Long: `Check Musher documents against the specifications this version was built with.

With no path, it checks the project around the current directory: every
document in the nearest .musher/, looking no further up than the root of the
git repository. A path is a project, a directory that holds a blueprint.yaml,
a listing.yaml or an agent.yaml, or one document. Any other directory is
searched, and every project and item below it is checked. The search follows no
symbolic link, and leaves out node_modules and hidden directories.

It checks each document against the rules the specifications set before it is
published: its YAML and structure, its values, probes and placeholders, and how
a blueprint fits the components beside it. What needs the platform, such as a
component from its catalog or a compute profile, is checked on publishing, so a
document that passes can still be refused.

Each problem is a line on stdout: the file, line and column, what is wrong, and
in brackets the specification's code and the place in the document. Exits 0
when nothing is wrong, 11 when a document is invalid or a .musher/ has no
config.yaml, 64 when a path names nothing to check.`,
		Example: `  # Check the project you are in
  musher validate

  # Check one document
  musher validate .musher/blueprint.yaml

  # Check every project and item below two directories
  musher validate catalog hosted-agents

  # List the codes of every problem
  musher validate --json | jq -r '.documents[].diagnostics[].code'`,
		Annotations: meta.Calls(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runValidate(output.FromContext(cmd.Context()), args)
		},
	}, meta.Lifecycle{NoUpdates: true})
}

func runValidate(out *output.Writer, paths []string) error {
	if len(paths) == 0 {
		root, err := currentProject()
		if err != nil {
			return source.ValidateFailure(err)
		}

		paths = []string{root}
	}

	report, err := project.Validate(paths...)
	if err != nil {
		return source.ValidateFailure(err)
	}

	if out.JSON {
		if err := kit.WriteJSONLine(out, report); err != nil {
			return err
		}
	} else {
		renderValidation(out, report)
	}

	if report.Status != project.StatusInvalid {
		return nil
	}

	return clierrors.New(clierrors.ExitInvalidSpec, source.InvalidDocuments(report))
}

// currentProject finds the project around the working directory, as a path
// relative to it.
func currentProject() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitGeneral, "Cannot read the current directory", err)
	}

	root, err := project.Find(directory)
	if err != nil {
		return "", err //nolint:wrapcheck // validateFailure reads its type
	}

	if root == "" {
		return "", &clierrors.CLIError{
			Message: "There is no Musher project here",
			Hint:    "Name a document or a directory to check, or run this inside a project that has .musher/config.yaml",
			Code:    clierrors.ExitUsage,
		}
	}

	if relative, err := filepath.Rel(directory, root); err == nil {
		return relative, nil
	}

	return root, nil
}

// renderValidation writes the problems to stdout and everything about the check
// itself to stderr.
func renderValidation(out *output.Writer, report *project.Report) {
	for _, line := range source.Problems(report) {
		out.Print("%s\n", line)
	}

	for i := range report.Documents {
		result := &report.Documents[i]

		for _, deferred := range result.Deferred {
			out.Info("%s: %s", wording.Printable(result.File), undecided(deferred))
		}
	}

	for _, skipped := range report.Skipped {
		out.Muted("Skipped %s: %s", wording.Printable(skipped.File), skipped.Reason)
	}

	if report.Status != project.StatusInvalid {
		out.Success("Found nothing wrong in %s", wording.Counted(len(report.Documents), "document", "documents"))
	}

	out.Muted("Checked the structure and %d rules of the specifications. "+
		"The platform checks more on publishing.", len(report.Rules))
}

func undecided(deferred project.Deferred) string {
	what, key, _ := strings.Cut(deferred.Missing, ":")
	place := " [" + string(deferred.Rule) + " " + wording.Printable(deferred.Pointer) + "]"

	switch what {
	case "source":
		return wording.Printable(key) + " has a build and no image yet, so whether it can run is not checked" + place
	case "contract":
		return "the component " + wording.Printable(key) + " is in a catalog, so what it accepts is not checked" + place
	default:
		return "the file's name is not one that places it in an item, so this rule is not checked" + place
	}
}
