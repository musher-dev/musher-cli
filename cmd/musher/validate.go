package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
)

func newValidateCmd() *cobra.Command {
	return withLifecycle(&cobra.Command{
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
		Annotations: calls(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runValidate(output.FromContext(cmd.Context()), args)
		},
	}, lifecycle{NoUpdates: true})
}

func runValidate(out *output.Writer, paths []string) error {
	if len(paths) == 0 {
		root, err := currentProject()
		if err != nil {
			return validateFailure(err)
		}

		paths = []string{root}
	}

	report, err := project.Validate(paths...)
	if err != nil {
		return validateFailure(err)
	}

	if out.JSON {
		if err := writeJSONLine(out, report); err != nil {
			return err
		}
	} else {
		renderValidation(out, report)
	}

	if report.Status != project.StatusInvalid {
		return nil
	}

	return clierrors.New(clierrors.ExitInvalidSpec, invalidDocuments(report))
}

// invalidDocuments says how many documents of a report are invalid, and how
// many projects are incomplete.
func invalidDocuments(report *project.Report) string {
	invalid := 0

	for i := range report.Documents {
		if report.Documents[i].Status == project.StatusInvalid {
			invalid++
		}
	}

	documents := fmt.Sprintf("%d of %s invalid", invalid, counted(len(report.Documents), "document is", "documents are"))
	incomplete := counted(len(report.Incomplete), "project has", "projects have") + " no " + project.ConfigFile

	switch {
	case len(report.Incomplete) == 0:
		return documents
	case invalid == 0:
		return incomplete
	default:
		return documents + ", and " + incomplete
	}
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

func validateFailure(err error) error {
	var known *clierrors.CLIError
	if clierrors.As(err, &known) {
		return err
	}

	var incomplete *project.IncompleteError
	if errors.As(err, &incomplete) {
		return &clierrors.CLIError{
			Message: "The project is incomplete: " + printable(filepath.ToSlash(incomplete.Directory)) + " has no " + project.ConfigFile,
			Hint:    "Run 'musher init' to write it, or add one that states specVersion: v2, kind: PROJECT, metadata.slug and spec: {}",
			Code:    clierrors.ExitInvalidSpec,
		}
	}

	var unusable *project.PathError
	if errors.As(err, &unusable) {
		return clierrors.New(clierrors.ExitUsage, printable(filepath.ToSlash(unusable.Path))+" "+unusable.Reason)
	}

	return clierrors.Wrap(clierrors.ExitGeneral, "Could not check the documents", err)
}

// renderValidation writes the problems to stdout and everything about the check
// itself to stderr.
func renderValidation(out *output.Writer, report *project.Report) {
	for _, line := range problems(report) {
		out.Print("%s\n", line)
	}

	for i := range report.Documents {
		result := &report.Documents[i]

		for _, deferred := range result.Deferred {
			out.Info("%s: %s", printable(result.File), undecided(deferred))
		}
	}

	for _, skipped := range report.Skipped {
		out.Muted("Skipped %s: %s", printable(skipped.File), skipped.Reason)
	}

	if report.Status != project.StatusInvalid {
		out.Success("Found nothing wrong in %s", counted(len(report.Documents), "document", "documents"))
	}

	out.Muted("Checked the structure and %d rules of the specifications. "+
		"The platform checks more on publishing.", len(report.Rules))
}

// problems are the lines that say what is wrong, one for each problem.
func problems(report *project.Report) []string {
	invalid := map[string]bool{}
	for i := range report.Documents {
		invalid[report.Documents[i].File] = report.Documents[i].Status == project.StatusInvalid
	}

	var lines []string

	for _, directory := range report.Incomplete {
		lines = append(lines, printable(directory)+": error: the project is incomplete, and was not checked: it has no "+project.ConfigFile)
	}

	for i := range report.Documents {
		result := &report.Documents[i]

		for j := range result.Diagnostics {
			if !reportedElsewhere(invalid, result.File, &result.Diagnostics[j]) {
				lines = append(lines, problem(&result.Diagnostics[j]))
			}
		}
	}

	return lines
}

// reportedElsewhere says whether a problem only repeats that another file is
// invalid, when that file's own problems are listed too.
func reportedElsewhere(invalid map[string]bool, file string, diagnostic *project.Diagnostic) bool {
	if !diagnostic.Repeats() {
		return false
	}

	for _, related := range diagnostic.Related {
		if !invalid[path.Join(path.Dir(file), related.Artifact)] {
			return false
		}
	}

	return true
}

// problem is a diagnostic on one line, in the form editors and CI logs link to.
func problem(diagnostic *project.Diagnostic) string {
	place := printable(diagnostic.File)
	if diagnostic.Line > 0 {
		place += ":" + strconv.Itoa(diagnostic.Line)
	}

	if diagnostic.Column > 0 {
		place += ":" + strconv.Itoa(diagnostic.Column)
	}

	where := string(diagnostic.Code)
	if diagnostic.Pointer != "" {
		where += " " + printable(diagnostic.Pointer)
	}

	return fmt.Sprintf("%s: %s: %s [%s]",
		place, strings.ToLower(string(diagnostic.Severity)), printable(diagnostic.Message), where)
}

func undecided(deferred project.Deferred) string {
	what, key, _ := strings.Cut(deferred.Missing, ":")
	place := " [" + string(deferred.Rule) + " " + printable(deferred.Pointer) + "]"

	switch what {
	case "source":
		return printable(key) + " has a build and no image yet, so whether it can run is not checked" + place
	case "contract":
		return "the component " + printable(key) + " is in a catalog, so what it accepts is not checked" + place
	default:
		return "the file's name is not one that places it in an item, so this rule is not checked" + place
	}
}

// printable is text from a document or a file name, safe to write to a terminal.
func printable(text string) string {
	if text == "" || strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return strconv.Quote(text)
	}

	return text
}

func counted(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}

	return fmt.Sprintf("%d %s", count, many)
}
