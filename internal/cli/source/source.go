// Package source is the project a command works on: finding it from a directory,
// reading it, and saying what is wrong with it.
package source

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/deployspec"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// DeploySource is what a directory says to build and deploy.
type DeploySource struct {
	// Project is the .musher/ directory of the project around the directory,
	// relative to the working directory when it can be. It is empty when there
	// is none.
	Project string
	// Warning says what was passed over, or is empty.
	Warning string
}

// Warn writes the warning, if there is one.
func (s *DeploySource) Warn(out *output.Writer) {
	if s.Warning != "" {
		out.Warning("%s", s.Warning)
	}
}

// FindSource looks for a project as validate does. A musher.yaml is not read
// any more. In a project's own directory it is what init converted, and it is
// passed over. Anywhere else it is refused, also below a project: that project
// is another app than the one the file describes.
func FindSource(directory string) (DeploySource, error) {
	file := deployspec.Discover(directory)

	root, err := project.Find(directory)

	var incomplete *project.IncompleteError
	if err != nil && (file == "" || !errors.As(err, &incomplete)) {
		return DeploySource{}, ValidateFailure(err)
	}

	if file != "" && (err != nil || root == "" || !SameDirectory(filepath.Dir(root), directory)) {
		return DeploySource{}, retiredFile(directory, file)
	}

	if root == "" {
		return DeploySource{}, nil
	}

	found := DeploySource{Project: fromWorkingDirectory(root)}
	if file != "" {
		found.Warning = fmt.Sprintf("Using the project in %s. Nothing reads %s any more: delete it", Shown(found.Project), Shown(file))
	}

	return found, nil
}

// retiredFile refuses a musher.yaml that no project took over from.
func retiredFile(directory, file string) error {
	command := "musher init"
	if filepath.Clean(directory) != "." {
		command += " " + Shown(directory)
	}

	return &clierrors.CLIError{
		Message: Shown(file) + " is not read any more: a project is a " + project.Directory + "/ directory",
		Hint:    "Run '" + command + "' to convert it. Deploying the project updates the same app",
		Code:    clierrors.ExitUsage,
	}
}

// SameDirectory reports whether two paths name one directory. They are
// compared as files, because either can go through a symbolic link.
func SameDirectory(one, other string) bool {
	first, err := os.Stat(one)
	if err != nil {
		return false
	}

	second, err := os.Stat(other)

	return err == nil && os.SameFile(first, second)
}

// Shown is a path as this command writes one, on every system.
func Shown(file string) string { return wording.Printable(filepath.ToSlash(file)) }

// fromWorkingDirectory is a path relative to the working directory, or the
// path itself when there is no way from one to the other.
func fromWorkingDirectory(target string) string {
	directory, err := os.Getwd()
	if err != nil {
		return target
	}

	relative, err := filepath.Rel(directory, target)
	if err != nil {
		return target
	}

	return relative
}

// InvalidProjectError is a project with a document that is not valid.
type InvalidProjectError struct{ Report *project.Report }

func (e *InvalidProjectError) Error() string { return InvalidDocuments(e.Report) }

// LoadProject reads and checks a project. An INCOMPLETE one is returned: an
// image that has not been built yet is why a project is built.
func LoadProject(directory string) (*project.Project, error) {
	loaded, report, err := project.Load(directory)
	if err != nil {
		return nil, ValidateFailure(err)
	}

	if loaded == nil {
		return nil, &InvalidProjectError{Report: report}
	}

	return loaded, nil
}

// OpenProject is LoadProject for a command: it writes the problems that
// validate would list. They go to stderr, because stdout has only the answer
// of build and deploy.
func OpenProject(out *output.Writer, directory string) (*project.Project, error) {
	loaded, err := LoadProject(directory)

	var invalid *InvalidProjectError
	if !errors.As(err, &invalid) {
		return loaded, err
	}

	for _, line := range Problems(invalid.Report) {
		out.Errorln(line)
	}

	return nil, &clierrors.CLIError{
		Message: invalid.Error(),
		Hint:    "Fix the problems listed above, and check the project again with 'musher validate'",
		Code:    clierrors.ExitInvalidSpec,
	}
}

// deploymentNameHere is the slug of the project around the working directory,
// or empty when there is none.
func deploymentNameHere(out *output.Writer) (string, error) {
	found, err := FindSource(".")
	if err != nil || found.Project == "" {
		return "", err
	}

	slug, err := project.Slug(found.Project)
	if err != nil {
		return "", ValidateFailure(err)
	}

	found.Warn(out)

	return slug, nil
}

// ProjectDeployment names the deployment of the project around the working
// directory, for a command that was given none.
func ProjectDeployment(out *output.Writer) (string, error) {
	name, err := deploymentNameHere(out)
	if err != nil || name != "" {
		return name, err
	}

	return "", clierrors.UsageFailure("No deployment name", "Name the deployment, or run this from a project")
}

// ValidateFailure is an error of finding or reading a project, as the commands say it.
func ValidateFailure(err error) error {
	var known *clierrors.CLIError
	if clierrors.As(err, &known) {
		return err
	}

	var incomplete *project.IncompleteError
	if errors.As(err, &incomplete) {
		return &clierrors.CLIError{
			Message: "The project is incomplete: " + wording.Printable(filepath.ToSlash(incomplete.Directory)) + " has no " + project.ConfigFile,
			Hint:    "Run 'musher init' to write it, or add one that states specVersion: v2, kind: PROJECT, metadata.slug and spec: {}",
			Code:    clierrors.ExitInvalidSpec,
		}
	}

	var unusable *project.PathError
	if errors.As(err, &unusable) {
		return clierrors.New(clierrors.ExitUsage, wording.Printable(filepath.ToSlash(unusable.Path))+" "+unusable.Reason)
	}

	return clierrors.Wrap(clierrors.ExitGeneral, "Could not check the documents", err)
}

// InvalidDocuments says how many documents of a report are invalid, and how
// many projects are incomplete.
func InvalidDocuments(report *project.Report) string {
	invalid := 0

	for i := range report.Documents {
		if report.Documents[i].Status == project.StatusInvalid {
			invalid++
		}
	}

	documents := fmt.Sprintf("%d of %s invalid", invalid, wording.Counted(len(report.Documents), "document is", "documents are"))
	incomplete := wording.Counted(len(report.Incomplete), "project has", "projects have") + " no " + project.ConfigFile

	switch {
	case len(report.Incomplete) == 0:
		return documents
	case invalid == 0:
		return incomplete
	default:
		return documents + ", and " + incomplete
	}
}

// Problems are the lines that say what is wrong, one for each problem.
func Problems(report *project.Report) []string {
	invalid := map[string]bool{}
	for i := range report.Documents {
		invalid[report.Documents[i].File] = report.Documents[i].Status == project.StatusInvalid
	}

	var lines []string

	for _, directory := range report.Incomplete {
		lines = append(lines, wording.Printable(directory)+": error: the project is incomplete, and was not checked: it has no "+project.ConfigFile)
	}

	for i := range report.Documents {
		result := &report.Documents[i]

		for j := range result.Diagnostics {
			if !reportedElsewhere(invalid, result.File, &result.Diagnostics[j]) {
				lines = append(lines, Problem(&result.Diagnostics[j]))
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

// Problem is a diagnostic on one line, in the form editors and CI logs link to.
func Problem(diagnostic *project.Diagnostic) string {
	place := wording.Printable(diagnostic.File)
	if diagnostic.Line > 0 {
		place += ":" + strconv.Itoa(diagnostic.Line)
	}

	if diagnostic.Column > 0 {
		place += ":" + strconv.Itoa(diagnostic.Column)
	}

	where := string(diagnostic.Code)
	if diagnostic.Pointer != "" {
		where += " " + wording.Printable(diagnostic.Pointer)
	}

	return fmt.Sprintf("%s: %s: %s [%s]",
		place, strings.ToLower(string(diagnostic.Severity)), wording.Printable(diagnostic.Message), where)
}
