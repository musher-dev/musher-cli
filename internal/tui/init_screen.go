package tui

import (
	"context"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	// recipeBuildpacks is the recipe option that builds with buildpacks.
	recipeBuildpacks = "Buildpacks"
	// recipeDockerfilePrefix prefixes each Dockerfile recipe option.
	recipeDockerfilePrefix = "Dockerfile: "
	// initPreviewMinWidth is the narrowest terminal that shows the preview
	// beside the form instead of below it.
	initPreviewMinWidth = 100
)

// initKinds are the workload kinds the form offers.
var initKinds = []string{"SERVICE", "WORKER", "JOB"}

// InitDetection is what init found in the working directory.
type InitDetection struct {
	// Target is the directory the documents go to.
	Target string
	// Finished says that the directory is a project, so nothing is missing.
	Finished bool
	// Converts is the musher.yaml whose app the documents will describe, or
	// "". The file then answers everything the form would ask.
	Converts string
	// NeedsRecipe says that a component is to be written, so the form asks how
	// it is built.
	NeedsRecipe bool
	// NothingYet says that there is no app to build here, so that only the
	// config is written.
	NothingYet    bool
	Dockerfiles   []string
	LanguageHints []string
	// Builder is the default buildpacks builder.
	Builder string
	// Name is the project's name, or the one suggested for it. It is empty
	// when the directory's name does not make one.
	Name string
	// NameFixed says that a document states the name already.
	NameFixed bool
}

// InitRequest is what the init form submits.
type InitRequest struct {
	Name string
	// Repository is optional: a build asks for it.
	Repository string
	Kind       string
	Port       int
	// Dockerfile selects a Dockerfile recipe; empty selects buildpacks with
	// Builder.
	Dockerfile string
	Builder    string
}

// InitWritten reports a successful write.
type InitWritten struct {
	// Files has a line for each file, with what became of it.
	Files []string
	// Notes say what is left to do, and what a conversion lost.
	Notes []string
	// Warning is a non-fatal remark, e.g. the builder could not be pinned.
	Warning string
	// Builds and Deploys say what the project has something for.
	Builds, Deploys bool
}

// InitService detects, previews and writes the documents of a project.
type InitService interface {
	DetectInit(ctx context.Context) (InitDetection, error)
	// RenderInit renders the files for req without touching disk or network.
	RenderInit(req *InitRequest) ([]byte, error)
	// WriteInit writes the files that are missing. It replaces none.
	WriteInit(ctx context.Context, req *InitRequest) (InitWritten, error)
}

// initDetected carries the detection result.
type initDetected struct {
	detection InitDetection
	err       error
}

// initWriteDone carries the write result.
type initWriteDone struct {
	written InitWritten
	err     error
}

// initScreen turns detection results into a project.
type initScreen struct {
	frame screenFrame
	keys  *keyMap
	owner screenOwner

	service InitService
	detect  tea.Cmd
	write   func(req *InitRequest) tea.Cmd

	detection  *InitDetection
	detectErr  error
	form       *FormContainer
	preview    string
	previewErr error
	writing    bool
	written    *InitWritten
	writeErr   error
}

func newInitScreen(ctx context.Context, env *screenEnv) *initScreen {
	scr := &initScreen{
		frame:   screenFrame{styles: env.styles, title: "Init"},
		keys:    env.keys,
		owner:   newOwner(),
		service: env.deps.Init,
	}

	if scr.service == nil {
		return scr
	}

	service, owner := scr.service, scr.owner

	scr.detect = func() tea.Msg {
		detection, err := service.DetectInit(ctx)

		return owner.wrap(initDetected{detection: detection, err: err})
	}
	scr.write = func(req *InitRequest) tea.Cmd {
		return func() tea.Msg {
			written, err := service.WriteInit(ctx, req)

			return owner.wrap(initWriteDone{written: written, err: err})
		}
	}

	return scr
}

// Title implements Titler.
func (i *initScreen) Title() string { return "Init" }

// Init implements Screen.
func (i *initScreen) Init() tea.Cmd { return i.detect }

// HasActiveInput implements TextInputActive.
func (i *initScreen) HasActiveInput() bool {
	return i.form != nil && i.form.Mode() == FormModeEdit
}

// Update implements Screen.
func (i *initScreen) Update(msg tea.Msg) (Screen, tea.Cmd) {
	if payload, ok := i.owner.unwrap(msg); ok {
		cmd := i.handleOwned(payload)

		return i, cmd
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		i.frame.resize(msg)
	case tea.KeyPressMsg:
		cmd := i.handleKey(msg)

		return i, cmd
	}

	return i, nil
}

func (i *initScreen) handleOwned(payload any) tea.Cmd {
	switch payload := payload.(type) {
	case initDetected:
		i.detectErr = payload.err
		if payload.err == nil {
			i.detection = &payload.detection
			i.form = i.newForm(&payload.detection)
			i.refreshPreview()
		}
	case initWriteDone:
		i.writing = false
		i.writeErr = payload.err

		if payload.err == nil {
			i.written = &payload.written
			i.detection.Finished = true
		}
	}

	return nil
}

// newForm asks what the directory does not say. It has no fields when that is
// nothing.
func (i *initScreen) newForm(det *InitDetection) *FormContainer {
	sty := i.frame.styles

	var app, recipeFields []FormField

	if !det.NameFixed {
		name := NewTextField("Name", sty, WithRequired(), WithValidation(validateDeployName))
		name.SetValue(det.Name)

		app = append(app, name)
	}

	if det.NeedsRecipe {
		kind := NewSelectField("Kind", "Workload kind", initKinds, 0, sty, i.keys)

		port := NewTextField("Port", sty, WithValidation(validatePort))
		port.SetValue(strconv.Itoa(defaultInitPort))

		app = append(app, kind, port)

		options := make([]string, 0, len(det.Dockerfiles)+1)
		for _, dockerfile := range det.Dockerfiles {
			options = append(options, recipeDockerfilePrefix+dockerfile)
		}

		options = append(options, recipeBuildpacks)
		recipe := NewSelectField("Recipe", "How the image is built", options, 0, sty, i.keys)

		builder := NewTextField("Builder", sty, WithHelpText("Buildpacks builder image; pinned to a digest on write"))
		builder.SetValue(det.Builder)

		repository := NewTextField("Repository", sty, WithPlaceholder("optional, like ghcr.io/acme/web"),
			WithHelpText("Where the image is pushed; a build asks for it when it is empty"))

		recipeFields = append(recipeFields, recipe, builder, repository)
	}

	var sections []FormSection
	if len(app) > 0 {
		sections = append(sections, FormSection{Name: "APP", Fields: app})
	}

	if len(recipeFields) > 0 {
		sections = append(sections, FormSection{Name: "BUILD", Fields: recipeFields})
	}

	if len(sections) == 0 {
		return nil
	}

	return NewFormContainer(sections, sty, i.keys)
}

// defaultInitPort is the port a new SERVICE is assumed to listen on.
const defaultInitPort = 8080

// request reads the form.
func (i *initScreen) request() InitRequest {
	value := func(label string) string {
		if i.form == nil {
			return ""
		}

		field := i.form.FieldByLabel(label)
		if field == nil {
			return ""
		}

		return strings.TrimSpace(field.Value())
	}

	port, _ := strconv.Atoi(value("Port")) //nolint:errcheck // validated by the field

	name := value("Name")
	if i.detection.NameFixed {
		name = i.detection.Name
	}

	req := InitRequest{
		Name:       name,
		Repository: value("Repository"),
		Kind:       value("Kind"),
		Port:       port,
		Builder:    value("Builder"),
	}

	if recipe := value("Recipe"); strings.HasPrefix(recipe, recipeDockerfilePrefix) {
		req.Dockerfile = strings.TrimPrefix(recipe, recipeDockerfilePrefix)
		req.Builder = ""
	}

	return req
}

// refreshPreview re-renders the YAML from the form.
func (i *initScreen) refreshPreview() {
	if i.detection.Finished {
		return
	}

	req := i.request()
	data, err := i.service.RenderInit(&req)
	i.previewErr = err

	if err == nil {
		i.preview = string(data)
	}
}

var writeInitBinding = key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "write .musher"))

func (i *initScreen) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	editing := i.form != nil && i.form.Mode() == FormModeEdit

	switch {
	case i.writable() && key.Matches(msg, writeInitBinding):
		return i.save()
	case !editing && key.Matches(msg, i.keys.Back):
		return popCmd
	case !editing && msg.String() == "q":
		return tea.Quit
	case i.form != nil && !i.writing:
		cmd := i.form.Update(msg)
		i.refreshPreview()

		return cmd
	}

	return nil
}

// writable says whether there is anything to write.
func (i *initScreen) writable() bool { return i.detection != nil && !i.detection.Finished }

// save validates and writes.
func (i *initScreen) save() tea.Cmd {
	if i.writing {
		return nil
	}

	if i.form != nil {
		if i.form.Mode() == FormModeEdit {
			i.form.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			i.refreshPreview()
		}

		if errs := i.form.SubmitAll(); len(errs) > 0 {
			return nil
		}
	}

	if i.previewErr != nil {
		return nil
	}

	return i.startWrite()
}

func (i *initScreen) startWrite() tea.Cmd {
	i.writing = true
	i.written = nil
	i.writeErr = nil

	req := i.request()

	return i.write(&req)
}

func (i *initScreen) bindings() []key.Binding {
	if !i.writable() {
		return nil
	}

	if i.form == nil {
		return []key.Binding{writeInitBinding}
	}

	return []key.Binding{key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "edit")), writeInitBinding}
}

// View implements Screen.
func (i *initScreen) View() string {
	bindings := i.bindings()

	return i.frame.render(i.body(i.frame.bodyRows(bindings)), bindings)
}

func (i *initScreen) body(rows int) string {
	sty := i.frame.styles

	switch {
	case i.service == nil:
		return sty.errStyle.Render("Init is not available in this session.")
	case i.detectErr != nil:
		return renderError(sty, i.detectErr)
	case i.detection == nil:
		return sty.placeholder.Render("Inspecting the project…")
	case i.detection.Finished && i.detection.NothingYet && i.written == nil:
		return sty.success.Render("This is a project already: "+i.detection.Target+" has its config.") + "\n\n" +
			"There is nothing here to build yet. Open Init again once there is an app."
	case i.detection.Finished && i.written == nil:
		return sty.success.Render("This is a project already: "+i.detection.Target+" has its documents.") + "\n\n" +
			"Edit them there, and check them with 'musher validate'."
	}

	width := i.frame.innerWidth()

	if i.frame.width >= initPreviewMinWidth {
		formW := min(width/2, 56)
		previewW := width - formW - 2
		left := i.formColumn(formW)

		return lipgloss.JoinHorizontal(lipgloss.Top,
			lipgloss.NewStyle().Width(formW).Render(clipLines(left, formW)), "  ",
			i.previewColumn(previewW, rows))
	}

	left := i.formColumn(width)

	remaining := max(rows-lineCount(left)-1, 0)
	if remaining < 6 {
		return left
	}

	return left + "\n" + i.previewColumn(width, remaining)
}

func (i *initScreen) formColumn(width int) string {
	sty := i.frame.styles
	det := i.detection

	lines := []string{sty.muted.Render(foundText(det))}
	if i.form != nil {
		lines = append(lines, i.form.View(width, 0), "")
	}

	switch {
	case i.writing:
		lines = append(lines, sty.placeholder.Render("Writing…"))
	case i.writeErr != nil:
		lines = append(lines, renderError(sty, i.writeErr))
	case i.written != nil:
		for _, file := range i.written.Files {
			lines = append(lines, sty.success.Render("✓ "+file))
		}

		for _, note := range i.written.Notes {
			lines = append(lines, sty.warning.Render("! "+note))
		}

		if i.written.Warning != "" {
			lines = append(lines, sty.warning.Render("! "+i.written.Warning))
		}

		switch {
		case i.written.Builds && i.written.Deploys:
			lines = append(lines, sty.muted.Render("Next: Build or Deploy from the home screen."))
		case i.written.Builds:
			lines = append(lines, sty.muted.Render("Next: Build from the home screen."))
		case i.written.Deploys:
			lines = append(lines, sty.muted.Render("Next: Deploy from the home screen."))
		}
	}

	return strings.Join(lines, "\n")
}

// foundText says what the documents will be made from.
func foundText(det *InitDetection) string {
	switch {
	case det.Converts != "":
		return "Converts " + det.Converts + ", which stays where it is"
	case det.NothingYet:
		return "Nothing here to build yet: only the config is written"
	case !det.NeedsRecipe:
		return "Adds what " + det.Target + " lacks"
	case len(det.Dockerfiles) > 0:
		return "Found " + strings.Join(det.Dockerfiles, ", ")
	case len(det.LanguageHints) > 0:
		return "No Dockerfile; detected " + strings.Join(det.LanguageHints, ", ")
	default:
		return "No Dockerfile found"
	}
}

func (i *initScreen) previewColumn(width, rows int) string {
	sty := i.frame.styles

	content := i.preview
	if i.previewErr != nil {
		message, _ := describeError(i.previewErr)
		content = sty.errStyle.Render(message)
	}

	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	if maxLines := max(rows-4, 1); len(lines) > maxLines {
		lines = append(lines[:maxLines-1], "…")
	}

	return NewPreviewPane(sty).RenderText(i.detection.Target, strings.Join(lines, "\n"), width)
}
