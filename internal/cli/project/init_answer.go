package project

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// checkWritten checks the project init has left, and says what to do next.
func checkWritten(out *output.Writer, dir string) error {
	written, err := source.OpenProject(out, filepath.Join(dir, project.Directory))
	if err != nil {
		return err
	}

	if out.JSON {
		return nil
	}

	if len(written.Unfinished) > 0 {
		out.Info("Still to add before 'musher validate' accepts the project:")
	}

	for i := range written.Unfinished {
		out.Muted("  %s", source.Problem(&written.Unfinished[i]))
	}

	if next := nextCommands(written); next != "" {
		out.Muted("Next: %s", next)
	}

	return nil
}

// nextCommands says which commands have something to do with a project, or ""
// when none has.
func nextCommands(loaded *project.Project) string {
	builds, deploys := workflow.HasBuilds(loaded), workflow.HasNodes(loaded)

	switch {
	case builds && deploys:
		return "'musher build' to build and push, or 'musher deploy' to build and deploy"
	case builds:
		return "'musher build' to build and push"
	case deploys:
		return "'musher deploy' to deploy. No component has a recipe, so there is nothing to build"
	default:
		return ""
	}
}

// initPayload is the single JSON object `musher init --json` writes.
type initPayload struct {
	Slug   string `json:"slug"`
	DryRun bool   `json:"dryRun"`
	// ConvertedFrom is the musher.yaml whose app the documents describe.
	ConvertedFrom string     `json:"convertedFrom,omitempty"`
	Files         []initFile `json:"files"`
	// Lost says what musher.yaml set that the documents cannot hold.
	Lost []string `json:"lost,omitempty"`
	// Notes say what is left to do.
	Notes []string `json:"notes,omitempty"`
}

type initFile struct {
	Path   string              `json:"path"`
	Status project.WriteStatus `json:"status"`
	// Content is there in a dry run, for a file that would be written.
	Content string `json:"content,omitempty"`
}

// writeInitAnswer says what became of each file: a line for each, or one JSON
// line. A dry run prints the files themselves.
func writeInitAnswer(
	out *output.Writer, dir string, opened *workflow.ProjectInit, planned *workflow.InitFiles,
	statuses []project.WriteStatus, dryRun bool,
) error {
	payload := initPayload{Slug: opened.Slug, DryRun: dryRun, Lost: planned.Lost, Notes: planned.Notes, Files: []initFile{}}
	if opened.Converts != "" {
		payload.ConvertedFrom = source.Shown(opened.Converts)
	}

	for i := range planned.Files {
		file := initFile{Path: source.Shown(filepath.Join(dir, filepath.FromSlash(planned.Files[i].Path))), Status: statuses[i]}
		if dryRun && file.Status != project.StatusFound {
			file.Content = string(planned.Files[i].Content)
		}

		payload.Files = append(payload.Files, file)
	}

	if out.JSON {
		return kit.WriteJSONLine(out, payload)
	}

	for i, file := range payload.Files {
		switch {
		case !dryRun:
			fmt.Fprintf(out.Out, "%-8s %s\n", file.Status, file.Path)
		case file.Content == "":
			fmt.Fprintf(out.Out, "# %s: %s\n", file.Path, file.Status)
		default:
			fmt.Fprintf(out.Out, "# %s: would be %s\n%s", file.Path, file.Status, file.Content)
		}

		if dryRun && i < len(payload.Files)-1 {
			fmt.Fprintln(out.Out)
		}
	}

	return nil
}

// renderInitSummary tells the rest on stderr.
func renderInitSummary(
	out *output.Writer, opened *workflow.ProjectInit, planned *workflow.InitFiles, flags *initFlags, repository string,
) {
	if out.JSON {
		return
	}

	for _, note := range planned.Notes {
		out.Warning("%s", note)
	}

	if len(planned.Lost) > 0 {
		out.Warning("The project does not hold everything that %s sets:", source.Shown(opened.Converts))

		for _, lost := range planned.Lost {
			out.Muted("  %s", lost)
		}
	}

	switch {
	case flags.dryRun:
		out.Muted("Nothing was written")

		return
	case opened.Converts != "":
		out.Info("Converted %s. Nothing reads it any more: check the new files, then delete it", source.Shown(opened.Converts))
	case opened.Unread != "" && flags.bare:
		out.Warning("%s was not converted, and nothing reads it any more: run 'musher init' without --bare to convert it", source.Shown(opened.Unread))
	case opened.Unread != "":
		out.Warning("Nothing reads %s any more: delete it", source.Shown(opened.Unread))
	}

	if opened.NeedsRecipe() && strings.TrimSpace(flags.repository) == "" {
		if repository == "" {
			out.Muted("No image repository yet: 'musher build' and 'musher deploy' ask for it. To state it, set spec.images in config.yaml")
		} else {
			out.Muted("The image goes to %s, from your build.repository setting. To state it for everyone, set spec.images in config.yaml", repository)
		}
	}
}
