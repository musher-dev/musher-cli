package home

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"

	"github.com/musher-dev/musher-cli/internal/build/core"
	"github.com/musher-dev/musher-cli/internal/build/detect"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/tui"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// tuiInit adapts `musher init` to tui.InitService.
type tuiInit struct {
	dir string
	pin func(ctx context.Context, ref string) (string, error)
	// size names the compute profile of a new app. Nil leaves it out.
	size func(ctx context.Context) (string, error)
}

// open reads the directory again, so that what is written fits what is there.
func (i *tuiInit) open(req *tui.InitRequest) (*workflow.ProjectInit, error) {
	opened, err := workflow.OpenInit(workflow.InitOptions{Directory: i.dir, Repository: req.Repository})
	if err != nil {
		return nil, workflow.ExplainInit(err) //nolint:wrapcheck // it says what failed
	}

	if opened.DirectoryName != "" && req.Name != "" {
		opened.Slug = req.Name
	}

	if err := opened.LookForApp(); err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	return opened, nil
}

// DetectInit implements tui.InitService.
func (i *tuiInit) DetectInit(context.Context) (tui.InitDetection, error) {
	opened, err := i.open(&tui.InitRequest{})
	if err != nil {
		return tui.InitDetection{}, err
	}

	det, err := detect.Detect(i.dir)
	if err != nil {
		return tui.InitDetection{}, clierrors.Wrap(clierrors.ExitUsage, "Cannot inspect the project", err)
	}

	detection := tui.InitDetection{
		Target:        source.Shown(filepath.Join(i.dir, project.Directory)),
		Finished:      opened.Finished(),
		NeedsRecipe:   opened.NeedsRecipe(),
		NothingYet:    opened.Waits(),
		Dockerfiles:   det.Dockerfiles,
		LanguageHints: det.LanguageHints,
		Builder:       detect.DefaultBuilder,
		Name:          opened.Slug,
		NameFixed:     opened.DirectoryName == "",
	}

	if opened.Converts != "" {
		detection.Converts = source.Shown(opened.Converts)
	}

	return detection, nil
}

// files are the documents for req. size is the compute profile of a new app, or
// "".
func (i *tuiInit) files(req *tui.InitRequest, size string) (*workflow.InitFiles, error) {
	opened, err := i.open(req)
	if err != nil {
		return nil, err
	}

	opened.Size = size

	recipe := core.Recipe{Context: core.DefaultContext, Dockerfile: req.Dockerfile}
	if req.Dockerfile == "" {
		recipe.Buildpacks = &core.Buildpacks{BuilderImage: builderOf(req)}
	}

	planned, err := opened.Files(&workflow.ScaffoldInput{Kind: req.Kind, Port: req.Port, Recipe: recipe})
	if err != nil {
		return nil, workflow.ExplainInit(err) //nolint:wrapcheck // it says what failed
	}

	if opened.Converts != "" {
		planned.Notes = append(planned.Notes, "Nothing reads "+source.Shown(opened.Converts)+" any more: check the new files, then delete it")
	}

	return planned, nil
}

func builderOf(req *tui.InitRequest) string {
	if builder := strings.TrimSpace(req.Builder); builder != "" {
		return builder
	}

	return detect.DefaultBuilder
}

// RenderInit implements tui.InitService.
func (i *tuiInit) RenderInit(req *tui.InitRequest) ([]byte, error) {
	planned, err := i.files(req, "")
	if err != nil {
		return nil, err
	}

	var preview bytes.Buffer

	for _, file := range planned.Files {
		if file.Content == nil {
			continue
		}

		if preview.Len() > 0 {
			preview.WriteString("\n")
		}

		preview.WriteString("# " + file.Path + "\n")
		preview.Write(file.Content)
	}

	return preview.Bytes(), nil
}

// WriteInit implements tui.InitService: pin the builder (best effort, like
// `musher init`), render, and write what is missing.
func (i *tuiInit) WriteInit(ctx context.Context, original *tui.InitRequest) (tui.InitWritten, error) {
	var written tui.InitWritten

	req := *original

	opened, err := i.open(&req)
	if err != nil {
		return written, err
	}

	if opened.NeedsRecipe() && req.Dockerfile == "" && i.pin != nil {
		builder := builderOf(&req)

		pinned, pinErr := i.pin(ctx, builder)
		if pinErr != nil {
			written.Warning = "Could not pin " + builder + " to a digest; wrote the tag instead (" + pinErr.Error() + ")"
		} else {
			req.Builder = pinned
		}
	}

	var size string

	if opened.NeedsSize() && i.size != nil {
		if size, err = i.size(ctx); err != nil {
			unsized := "Could not ask Musher which compute profile it recommends, so none is written (" + err.Error() + ")"
			written.Warning = strings.TrimPrefix(written.Warning+". "+unsized, ". ")
		}
	}

	planned, err := i.files(&req, size)
	if err != nil {
		return written, err
	}

	statuses, err := project.Write(i.dir, planned.Files, project.WriteOptions{})
	if err != nil {
		return written, workflow.ExplainInit(err) //nolint:wrapcheck // it says what failed
	}

	for index, status := range statuses {
		written.Files = append(written.Files,
			string(status)+" "+source.Shown(filepath.Join(i.dir, filepath.FromSlash(planned.Files[index].Path))))
	}

	written.Notes = planned.Notes
	for _, lost := range planned.Lost {
		written.Notes = append(written.Notes, "Not in the project: "+lost)
	}

	loaded, err := tuiProject(filepath.Join(i.dir, project.Directory))
	if err != nil {
		return written, err
	}

	for index := range loaded.Unfinished {
		written.Notes = append(written.Notes, "Still to add: "+source.Problem(&loaded.Unfinished[index]))
	}

	written.Builds, written.Deploys = workflow.HasBuilds(loaded), workflow.HasNodes(loaded)

	return written, nil
}
