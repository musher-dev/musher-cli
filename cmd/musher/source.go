package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/musher-dev/musher-cli/internal/deployspec"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// deploySource is what a directory says to build and deploy.
type deploySource struct {
	// project is the .musher/ directory of the project around the directory,
	// relative to the working directory when it can be. It is empty when there
	// is none.
	project string
	// warning says what was passed over, or is empty.
	warning string
}

// warn writes the warning, if there is one.
func (s *deploySource) warn(out *output.Writer) {
	if s.warning != "" {
		out.Warning("%s", s.warning)
	}
}

// findSource looks for a project as validate does. A musher.yaml is not read
// any more. In a project's own directory it is what init converted, and it is
// passed over. Anywhere else it is refused, also below a project: that project
// is another app than the one the file describes.
func findSource(directory string) (deploySource, error) {
	file := deployspec.Discover(directory)

	root, err := project.Find(directory)

	var incomplete *project.IncompleteError
	if err != nil && (file == "" || !errors.As(err, &incomplete)) {
		return deploySource{}, validateFailure(err)
	}

	if file != "" && (err != nil || root == "" || !sameDirectory(filepath.Dir(root), directory)) {
		return deploySource{}, retiredFile(directory, file)
	}

	if root == "" {
		return deploySource{}, nil
	}

	found := deploySource{project: fromWorkingDirectory(root)}
	if file != "" {
		found.warning = fmt.Sprintf("Using the project in %s. Nothing reads %s any more: delete it", shown(found.project), shown(file))
	}

	return found, nil
}

// retiredFile refuses a musher.yaml that no project took over from.
func retiredFile(directory, file string) error {
	command := "musher init"
	if filepath.Clean(directory) != "." {
		command += " " + shown(directory)
	}

	return &clierrors.CLIError{
		Message: shown(file) + " is not read any more: a project is a " + project.Directory + "/ directory",
		Hint:    "Run '" + command + "' to convert it. Deploying the project updates the same app",
		Code:    clierrors.ExitUsage,
	}
}

// sameDirectory reports whether two paths name one directory. They are
// compared as files, because either can go through a symbolic link.
func sameDirectory(one, other string) bool {
	first, err := os.Stat(one)
	if err != nil {
		return false
	}

	second, err := os.Stat(other)

	return err == nil && os.SameFile(first, second)
}

// shown is a path as this command writes one, on every system.
func shown(path string) string { return printable(filepath.ToSlash(path)) }

// fromWorkingDirectory is a path relative to the working directory, or the
// path itself when there is no way from one to the other.
func fromWorkingDirectory(path string) string {
	directory, err := os.Getwd()
	if err != nil {
		return path
	}

	relative, err := filepath.Rel(directory, path)
	if err != nil {
		return path
	}

	return relative
}

// invalidProjectError is a project with a document that is not valid.
type invalidProjectError struct{ report *project.Report }

func (e *invalidProjectError) Error() string { return invalidDocuments(e.report) }

// loadProject reads and checks a project. An INCOMPLETE one is returned: an
// image that has not been built yet is why a project is built.
func loadProject(directory string) (*project.Project, error) {
	loaded, report, err := project.Load(directory)
	if err != nil {
		return nil, validateFailure(err)
	}

	if loaded == nil {
		return nil, &invalidProjectError{report: report}
	}

	return loaded, nil
}

// openProject is loadProject for a command: it writes the problems that
// validate would list. They go to stderr, because stdout has only the answer
// of build and deploy.
func openProject(out *output.Writer, directory string) (*project.Project, error) {
	loaded, err := loadProject(directory)

	var invalid *invalidProjectError
	if !errors.As(err, &invalid) {
		return loaded, err
	}

	for _, line := range problems(invalid.report) {
		out.Errorln(line)
	}

	return nil, &clierrors.CLIError{
		Message: invalid.Error(),
		Hint:    "Fix the problems listed above, and check the project again with 'musher validate'",
		Code:    clierrors.ExitInvalidSpec,
	}
}

// askRepositories asks where to push each image that the project builds and
// nothing says where to. The answers are for this run: the config is a shared
// file, so its owner is told what to add. Without a prompter the project stays
// as it is, and ProjectBuilds then says what is missing.
func askRepositories(out *output.Writer, prompter initPrompter, source *project.Project, fallback string) error {
	if prompter == nil {
		return nil
	}

	// An error here is about where images go, which is what is asked.
	builds, _ := workflow.ProjectBuilds(source, "", fallback, nil) //nolint:errcheck // see above

	var answers []string

	for i := range builds {
		if builds[i].Recipe.Repository != "" {
			continue
		}

		answer, err := prompter.Input("Image repository to push "+builds[i].Name+" to (e.g. ghcr.io/acme/"+builds[i].Name+")", "")
		if err != nil {
			return clierrors.Wrap(clierrors.ExitGeneral, "Could not read the image repository", err)
		}

		if answer = strings.TrimSpace(answer); answer == "" {
			return nil
		}

		if err := deployspec.ValidateRepository(answer); err != nil {
			return clierrors.Wrap(clierrors.ExitUsage, "Invalid image repository", err).
				WithHint("Give a repository without a tag, like ghcr.io/acme/" + builds[i].Name)
		}

		if source.Images == nil {
			source.Images = map[string]string{}
		}

		source.Images[builds[i].Name] = answer
		answers = append(answers, builds[i].Name+": "+answer)
	}

	if len(answers) > 0 {
		out.Info("To push there every time, add to spec.images in %s: %s",
			shown(filepath.Join(source.Directory, project.ConfigFile)), strings.Join(answers, ", "))
	}

	return nil
}

// deploymentNameHere is the slug of the project around the working directory,
// or empty when there is none.
func deploymentNameHere(out *output.Writer) (string, error) {
	found, err := findSource(".")
	if err != nil || found.project == "" {
		return "", err
	}

	slug, err := project.Slug(found.project)
	if err != nil {
		return "", validateFailure(err)
	}

	found.warn(out)

	return slug, nil
}
