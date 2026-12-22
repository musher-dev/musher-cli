package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func sampleDetection() InitDetection {
	return InitDetection{
		Target:      "/src/.musher",
		NeedsRecipe: true,
		Dockerfiles: []string{"Dockerfile", "docker/api.Dockerfile"},
		Builder:     "paketobuildpacks/builder-jammy-base",
		Name:        "web",
	}
}

func newTestInit(t *testing.T, svc *fakeInit) *initScreen {
	t.Helper()

	scr := newInitScreen(t.Context(), testEnv(&HomeDeps{Init: svc}))
	pump(t, scr, scr.Init(), 1)

	return scr
}

// save presses ctrl+s and delivers what follows.
func save(t *testing.T, scr *initScreen) {
	t.Helper()

	_, cmd := scr.Update(keyCtrlS)
	for _, msg := range runCmd(cmd) {
		scr.Update(msg)
	}
}

func TestInitScreenPreviewAndWrite(t *testing.T) {
	t.Parallel()

	svc := &fakeInit{detection: sampleDetection()}
	scr := newTestInit(t, svc)

	assertAllWidths(t, scr, "Found Dockerfile")

	out := view(scr, 120)
	for _, want := range []string{"/src/.musher", "name: web", "dockerfile: Dockerfile", "port: 8080"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview missing %q:\n%s", want, out)
		}
	}

	save(t, scr)

	if got := svc.written["/src/.musher"]; !strings.Contains(got, "name: web") || !strings.Contains(got, "dockerfile: Dockerfile") {
		t.Errorf("written = %q", got)
	}

	// The written file round-trips: it is exactly what the preview showed.
	if svc.written["/src/.musher"] != scr.preview {
		t.Errorf("written file differs from preview:\n%s\n---\n%s", svc.written["/src/.musher"], scr.preview)
	}

	if out := view(scr, 120); !strings.Contains(out, "created /src/.musher") {
		t.Errorf("expected the write notice:\n%s", out)
	}
}

func TestInitScreenFinishedProject(t *testing.T) {
	t.Parallel()

	det := sampleDetection()
	det.Finished = true
	svc := &fakeInit{detection: det}
	scr := newTestInit(t, svc)

	assertAllWidths(t, scr, "This is a project already")
	save(t, scr)

	if len(svc.written) != 0 {
		t.Error("a finished project is not written again")
	}
}

func TestInitScreenNothingToBuild(t *testing.T) {
	t.Parallel()

	det := InitDetection{Target: "/src/.musher", Name: "web", NothingYet: true}
	svc := &fakeInit{detection: det, notes: []string{"Nothing here to build yet."}}
	scr := newTestInit(t, svc)

	assertAllWidths(t, scr, "Nothing here to build yet")
	save(t, scr)

	out := view(scr, 160)
	if !strings.Contains(out, "created /src/.musher") || strings.Contains(out, "Next:") {
		t.Errorf("after the write:\n%s", out)
	}

	det.Finished = true
	assertAllWidths(t, newTestInit(t, &fakeInit{detection: det}), "There is nothing here")
}

func TestInitScreenConversionAsksNothing(t *testing.T) {
	t.Parallel()

	svc := &fakeInit{
		detection: InitDetection{Target: "/src/.musher", Converts: "/src/musher.yaml", Name: "web", NameFixed: true},
		warning:   "could not pin builder", notes: []string{"Not in the project: replicas"},
	}
	scr := newTestInit(t, svc)

	if scr.form != nil {
		t.Error("the file answers everything")
	}

	assertAllWidths(t, scr, "Converts /src/musher.yaml")
	save(t, scr)

	out := view(scr, 160)
	for _, want := range []string{"created /src/.musher", "Not in the project: replicas", "could not pin builder"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

func TestInitScreenRecipeSelectBuildpacks(t *testing.T) {
	t.Parallel()

	svc := &fakeInit{detection: sampleDetection()}
	scr := newTestInit(t, svc)

	// Navigate to Recipe (Name, Kind, Port, Recipe) and pick the last option.
	for range 3 {
		scr.Update(keyPress("j"))
	}

	scr.Update(keyEnter)

	if !scr.HasActiveInput() {
		t.Fatal("enter should edit the recipe")
	}

	scr.Update(keyPress("l"))
	scr.Update(keyPress("l"))
	scr.Update(keyEnter)

	req := scr.request()
	if req.Dockerfile != "" || req.Builder != "paketobuildpacks/builder-jammy-base" {
		t.Errorf("request = %+v, want buildpacks", req)
	}

	if !strings.Contains(scr.preview, "buildpacks: paketobuildpacks/builder-jammy-base") {
		t.Errorf("preview should follow the form:\n%s", scr.preview)
	}
}

func TestInitScreenValidationBlocksWrite(t *testing.T) {
	t.Parallel()

	det := sampleDetection()
	det.Name = ""
	svc := &fakeInit{detection: det}
	scr := newTestInit(t, svc)

	save(t, scr)

	if len(svc.written) != 0 {
		t.Error("an empty name must block the write")
	}
}

func TestInitScreenStates(t *testing.T) {
	t.Parallel()

	failed := newTestInit(t, &fakeInit{detectErr: errors.New("not a directory")})
	assertAllWidths(t, failed, "not a directory")

	none := newInitScreen(t.Context(), testEnv(nil))
	if none.Init() != nil {
		t.Error("no service, nothing to detect")
	}

	assertAllWidths(t, none, "not available")

	if _, cmd := none.Update(keyEsc); runCmd(cmd)[0] != (popScreenMsg{}) {
		t.Error("esc should pop")
	}

	writeFails := newTestInit(t, &fakeInit{detection: sampleDetection(), writeErr: errors.New("disk full")})
	save(t, writeFails)

	if !strings.Contains(view(writeFails, 120), "disk full") {
		t.Error("expected the write error")
	}

	hints := sampleDetection()
	hints.Dockerfiles = nil
	hints.LanguageHints = []string{"go"}
	scr := newTestInit(t, &fakeInit{detection: hints})

	if !strings.Contains(view(scr, 80), "detected go") {
		t.Error("expected language hints")
	}

	if _, cmd := scr.Update(keyPress("q")); runCmd(cmd)[0] != (tea.QuitMsg{}) {
		t.Error("q should quit")
	}
}
