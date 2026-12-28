// Package home is the interactive UI that a bare `musher` opens: when it opens, and
// what each of its screens shows and does. It is not a noun and has no command: the
// program gives it to the root command.
package home

import (
	"context"
	"os"

	"github.com/musher-dev/musher-cli/internal/build/detect"
	"github.com/musher-dev/musher-cli/internal/build/registry"
	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/signin"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/session"
	"github.com/musher-dev/musher-cli/internal/tui"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// maxHomeSessions bounds how many times a bare `musher` reopens the home
// screen after an in-TUI sign-in, so a sign-in that keeps "succeeding"
// without changing anything can never loop forever.
const maxHomeSessions = 4

// tuiConditions is everything the decision to open the home screen depends
// on, gathered once so the decision itself stays a pure function.
type tuiConditions struct {
	stdoutTTY bool // stdout is a terminal the TUI can draw on
	stdinTTY  bool // stdin is a terminal the TUI can read keys from
	noTUI     bool // --no-tui or MUSHER_NO_TUI
	quiet     bool
	json      bool
	noInput   bool // --no-input or MUSHER_NO_INPUT
	ci        bool // CI is set
}

// shouldLaunchTUI reports whether a bare `musher` opens the interactive home
// screen. Anything that signals a script, a pipe, or a request for plain
// output keeps the help text instead.
func shouldLaunchTUI(c tuiConditions) bool {
	if c.noInput || c.ci {
		return false
	}

	return tui.ShouldEnable(c.stdoutTTY && c.stdinTTY, c.noTUI, c.quiet, c.json) == tui.ModeInteractive
}

// gatherTUIConditions reads the terminal and environment. Call it after the
// output writer's JSON/Quiet/NoInput fields are resolved.
func gatherTUIConditions(out *output.Writer, noTUIFlag bool) tuiConditions {
	term := out.Terminal()

	return tuiConditions{
		stdoutTTY: term != nil && term.IsTTY,
		stdinTTY:  prompt.New(out).CanPrompt(),
		noTUI:     meta.PickBoolFlagOrEnv(noTUIFlag, env.NoTUI),
		quiet:     out.Quiet,
		json:      out.JSON,
		noInput:   out.NoInput,
		ci:        meta.PickBoolFlagOrEnv(false, env.CI),
	}
}

// Screen is the interactive UI that a bare `musher` opens.
type Screen struct {
	// engine builds images on this machine. The program gives it, because it is the
	// commands of a project that link the builder.
	engine func(cfg *config.Config) workflow.BuildEngine
}

// New returns the home screen of a program that builds images with engine.
func New(engine func(cfg *config.Config) workflow.BuildEngine) *Screen {
	return &Screen{engine: engine}
}

// Opens reports whether a bare `musher` opens the home screen here.
func (*Screen) Opens(out *output.Writer, noTUI bool) bool {
	return shouldLaunchTUI(gatherTUIConditions(out, noTUI))
}

// Run opens the home screen and acts on what the user chose once the terminal is back
// from the alternate screen.
func (h *Screen) Run(ctx context.Context, out *output.Writer) error {
	return h.loop(ctx, tui.RunHome, func() error {
		_, err := signin.InBrowser(ctx, out, true, nil)

		return err //nolint:wrapcheck // it says what failed
	})
}

// homeRunner is the signature of tui.RunHome, injectable for tests.
type homeRunner func(ctx context.Context, deps *tui.HomeDeps) (*tui.Result, error)

// loop runs the home screen until the user quits. Choosing "sign in"
// leaves the TUI, runs the interactive sign-in on the plain terminal, and
// reopens home with fresh dependencies so the new identity shows up.
func (h *Screen) loop(ctx context.Context, runHome homeRunner, login func() error) error {
	for range maxHomeSessions {
		result, err := runHome(ctx, h.deps(ctx))
		if err != nil {
			return clierrors.Errorf("home: %w", err)
		}

		if result == nil || result.Action != tui.ActionLogin {
			return nil
		}

		if err := login(); err != nil {
			return err
		}
	}

	return nil
}

// deps resolves the home screen's collaborators from the command
// context. Credentials are resolved on every call so a fresh sign-in is
// picked up when home reopens.
func (h *Screen) deps(ctx context.Context) *tui.HomeDeps {
	cfg := config.FromContext(ctx)

	deps := &tui.HomeDeps{
		Version: buildinfo.Version,
		Config:  cfg,
		Environment: tui.EnvironmentInfo{
			APIURL:       cfg.APIURL(),
			Profile:      cfg.ActiveProfileName(),
			Organization: cfg.Scope().Organization,
			Environment:  cfg.Scope().Environment,
		},
	}

	var api *client.Client

	if credential, apiClient, err := session.NewAPIClientFromContext(ctx); err == nil {
		deps.Identity = identityLoader{api: apiClient, source: credential}
		api = apiClient
	}

	dir, err := os.Getwd()
	if err != nil {
		dir = "."
	}

	h.addServices(deps, cfg, dir, api)

	return deps
}

// addServices wires the screen adapters onto deps for the working directory.
func (h *Screen) addServices(deps *tui.HomeDeps, cfg *config.Config, dir string, api *client.Client) {
	engine := h.engine(cfg)

	deps.Build = &tuiBuild{dir: dir, cfg: cfg, engine: engine}
	deps.Init = &tuiInit{dir: dir, pin: detect.PinImage, size: workflow.InitialSize(cfg)}

	if api == nil {
		return
	}

	adapter := &tuiPlatform{service: platform.New(api, platform.Scope(cfg.Scope()))}
	deps.Deployments = adapter
	deps.Logs = adapter
	deps.Deploy = &tuiDeploy{dir: dir, cfg: cfg, api: api, engine: engine, probe: registry.IsPublic}
}
