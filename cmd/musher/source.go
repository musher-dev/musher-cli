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

// deploySource is what a directory says to build and deploy. At most one of
// its fields is set: a project, or a musher.yaml.
type deploySource struct {
	// project is the .musher/ directory of the project around the directory,
	// relative to the working directory when it can be.
	project string
	// file is the directory's musher.yaml.
	file string
	// warning says what was passed over, or is empty.
	warning string
	// instead says how a command line asks for what was passed over.
	instead string
}

// warn writes the warning, if there is one.
func (s *deploySource) warn(out *output.Writer) {
	if s.warning != "" {
		out.Warning("%s%s", s.warning, s.instead)
	}
}

// findSource looks for a project as validate does, and for a musher.yaml in
// the directory itself. The nearest one wins: a project further up does not
// replace the directory's own musher.yaml, and a project beside it does.
func findSource(directory string) (deploySource, error) {
	file := deployspec.Discover(directory)

	root, err := project.Find(directory)

	var incomplete *project.IncompleteError
	if errors.As(err, &incomplete) && file != "" {
		return deploySource{file: file, warning: fmt.Sprintf("%s has no %s, so it is not a project yet; using %s",
			shown(incomplete.Directory), project.ConfigFile, shown(file))}, nil
	}

	if err != nil {
		return deploySource{}, validateFailure(err)
	}

	if root == "" {
		return deploySource{file: file}, nil
	}

	found := deploySource{project: fromWorkingDirectory(root)}
	if file != "" && !sameDirectory(filepath.Dir(root), directory) {
		return deploySource{
			file:    file,
			warning: fmt.Sprintf("Using %s, and not the project in %s", shown(file), shown(found.project)),
			instead: "; run this in " + shown(filepath.Dir(found.project)) + " to use that",
		}, nil
	}

	if file != "" {
		found.warning = fmt.Sprintf("Using the project in %s, and not %s", shown(found.project), shown(file))
		found.instead = "; pass --file " + shown(file) + " to use that"
	}

	return found, nil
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

// deploymentNameHere is the name of what the working directory deploys: its
// project's slug, or the name in its musher.yaml. It is empty when neither
// gives one.
func deploymentNameHere(out *output.Writer) (string, error) {
	found, err := findSource(".")
	if err != nil {
		return "", err
	}

	if found.project == "" {
		if found.file == "" {
			return "", nil
		}

		app, loadErr := deployspec.Load(found.file)
		if loadErr != nil {
			return "", nil //nolint:nilerr // the caller asks for a name instead
		}

		found.warn(out)

		return app.Metadata.Name, nil
	}

	slug, err := project.Slug(found.project)
	if err != nil {
		return "", validateFailure(err)
	}

	// The name is all that is read here, so a musher.yaml passed over matters
	// only when it has another.
	if file := deployspec.Discover("."); file != "" {
		if app, loadErr := deployspec.Load(file); loadErr == nil && app.Metadata.Name != slug {
			out.Warning("Using the name of the project in %s, and not %s from %s", shown(found.project), app.Metadata.Name, shown(file))
		}
	}

	return slug, nil
}
