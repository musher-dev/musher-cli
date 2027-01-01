package agent

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/harnesssetup"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/rundir"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/service"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// check refuses flags that do not go together.
func (f *runFlags) check() error {
	switch {
	case f.stopTimeout <= 0:
		return clierrors.UsageFailure("--stop-timeout has to be longer than nothing", "Leave it out, or give it a time such as 25s")
	case f.fromMusher && f.path == "":
		return clierrors.UsageFailure("--from-musher needs the slug of an agent", "Name it: musher agent run <slug> --from-musher")
	case f.fromMusher && !isSlug(f.path):
		return clierrors.UsageFailure(wording.Printable(f.path)+" is not the slug of an agent", "A slug has lowercase letters, digits and hyphens. The agent's page shows it")
	case f.fromMusher && f.allowNoSpec:
		return clierrors.UsageFailure("--from-musher does not go with --allow-no-spec", "--allow-no-spec is about a file that may be missing")
	case f.alone && f.slugInMusher() != "":
		return clierrors.UsageFailure("There is no agent's spec at "+wording.Printable(f.path)+" here, and --no-connect leaves Musher out",
			"Name an agent.yaml or its folder, or leave out --no-connect to read the spec of the agent "+f.path+" in Musher")
	case !f.allowNoSpec:
		return nil
	case f.path == "" || f.harness == "":
		return clierrors.UsageFailure("--allow-no-spec needs the path that a spec would have, and --harness",
			"Without a spec nothing else says what to start")
	case f.desk != "":
		return clierrors.UsageFailure("--allow-no-spec does not go with --desk",
			"Without a spec the harness is told nothing, and so not what the desk's charter forbids")
	default:
		return nil
	}
}

// lacksSpec says that there is no file at the path, or nothing in it, or answers "".
// Whatever else is wrong with a spec is an error, as without the flag.
func (f *runFlags) lacksSpec() (string, error) {
	if !f.allowNoSpec {
		return "", nil
	}

	// A folder is looked into as always.
	if info, err := os.Stat(f.path); err == nil && info.IsDir() {
		return "", nil
	}

	content, exists, err := safeio.ReadFileIfExists(f.path)
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitConfig, "Could not read "+wording.Printable(f.path)+", so "+notStarted, err)
	}

	switch {
	case !exists:
		return wording.Printable(f.path) + " is not there", nil
	case len(bytes.TrimSpace(content)) == 0:
		return wording.Printable(f.path) + " is empty", nil
	default:
		return "", nil
	}
}

// planWithoutSpec is how a harness is started that is told nothing of an agent, because of
// what lacks says. No setting, file or argument is added.
func planWithoutSpec(ctx context.Context, flags *runFlags, lacks string) (*runPlan, error) {
	chosen, err := harness.Choose(flags.harness, "")
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what to choose from
	}

	version, missing, problem := versionHere(ctx, chosen, agenthealth.ReaderOf(chosen.Name()))

	plan := &harness.Plan{
		Command: chosen.Untold(flags.own),
		// Whoever started this may have been told a charter. This harness was not.
		Environment: map[string]string{env.AgentBriefed: ""},
		Files:       []harness.File{}, Warnings: []string{}, NoEffect: []harness.Field{},
	}

	if problem != "" {
		plan.Warnings = append(plan.Warnings, problem)
	}

	plan.Warnings = append(plan.Warnings, flags.longStop()...)

	made := &runPlan{
		Harness: usedHarness{Name: chosen.Name(), Product: chosen.Product(), Version: version},
		Plan:    plan, chosen: chosen, missing: missing, lacks: lacks,
	}

	if _, isOpenClaw := chosen.(harness.OpenClaw); isOpenClaw && !missing {
		if made.left, err = briefingsLeft(ctx); err != nil {
			made.unsure = true

			plan.Warnings = append(plan.Warnings, "OpenClaw did not say where its agents work, so a charter that an earlier run left there may still be told")
		}
	}

	if _, isHermes := chosen.(harness.Hermes); isHermes {
		home, homeErr := harnesssetup.HermesHome()
		if homeErr != nil {
			return nil, homeErr //nolint:wrapcheck // it says what failed
		}

		made.left = stillThere([]string{harness.HermesBriefing(home)})
		// What musher itself was started with may have it.
		plan.Environment[harness.HermesPrompt] = ""
	}

	return made, nil
}

// stillThere are the files of a list that exist.
func stillThere(places []string) []string {
	return slices.DeleteFunc(places, func(place string) bool {
		_, err := os.Lstat(place)

		return os.IsNotExist(err)
	})
}

// briefingsLeft are the briefings that runs left in the workspaces of OpenClaw's agents. A
// run that was killed leaves one, and the owner's settings may still name it.
func briefingsLeft(ctx context.Context) ([]string, error) {
	ctx, stop := context.WithTimeout(ctx, harnesssetup.OpenClawPatience)
	defer stop()

	agents, err := harnesssetup.AskOpenClaw(ctx, "agents", "list", "--json")
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	places, err := harness.OpenClawBriefings(agents)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller only says that it is not known
	}

	return stillThere(places), nil
}

// clearBriefings removes what earlier runs left. Where it cannot, the harness would be told
// a charter that nobody gave it, so it is not started.
func (p *runPlan) clearBriefings() error {
	for _, left := range p.left {
		removed, err := rundir.Vacate(left)
		if err != nil {
			return &clierrors.CLIError{
				Message: "No spec was given, and " + wording.Printable(left) + " could still tell the agent a charter, so " + notStarted,
				Hint:    "Stop the run that has it, or remove the file when it is not needed",
				Cause:   err,
				Code:    clierrors.ExitConfig,
			}
		}

		if removed {
			p.Warnings = append(p.Warnings, "An earlier run was cut off and left its charter in "+wording.Printable(left)+". It was removed first")
		}
	}

	return nil
}

// longStop warns of a time to stop that what supervises this may not give.
func (f *runFlags) longStop() []string {
	const usual = 30 * time.Second

	if f.stopTimeout <= usual {
		return nil
	}

	return []string{"--stop-timeout is " + f.stopTimeout.String() + ". A container is often killed 30 seconds after it was told to stop, " +
		"and then nothing cleans up after the agent. Keep it below what the supervisor gives"}
}

// lineWithoutSpec says what is started without a spec, and that it is.
func (p *runPlan) lineWithoutSpec(runs string) string {
	line := "No spec was given (" + p.lacks + "), so " + strings.TrimSpace(p.Harness.Product+" "+p.Harness.Version) + " " + runs + " as it is"

	_, isOpenClaw := p.chosen.(harness.OpenClaw)
	_, isHermes := p.chosen.(harness.Hermes)

	switch {
	case p.unsure:
		return line
	case isOpenClaw, isHermes:
		// It saves what a conversation was told at first, and tells that one again.
		return line + ", and new conversations are told no charter"
	default:
		return line + ", and is told no charter"
	}
}

// startWithoutSpec starts the harness, stays until it ends, and leaves Musher out: nothing
// says which agent it would be.
func (s *starter) startWithoutSpec(parent context.Context, out *output.Writer, flags *runFlags, lacks string) error {
	ctx, stop := service.Context(parent)
	defer stop()

	plan, err := planWithoutSpec(ctx, flags, lacks)
	if ctx.Err() != nil {
		return interrupted()
	}

	if err != nil {
		return err
	}

	if plan.missing {
		return notInstalled(plan.chosen)
	}

	if err := plan.clearBriefings(); err != nil {
		return err
	}

	out.Info("%s", plan.lineWithoutSpec("runs"))

	for _, warning := range plan.Warnings {
		out.Warning("%s", warning)
	}

	return s.attend(ctx, out, plan, nil)
}

func printPlanWithoutSpec(out *output.Writer, plan *runPlan) error {
	if out.JSON {
		return out.PrintJSON(plan) //nolint:wrapcheck // it says what failed
	}

	out.Print("%s\n", plan.lineWithoutSpec("would run"))

	for _, warning := range plan.Warnings {
		out.Warning("%s", warning)
	}

	for _, left := range plan.left {
		out.Warning("An earlier run left its charter in %s. It would be removed first", wording.Printable(left))
	}

	out.Print("\nCommand:\n  %s\n\n", asTyped(plan.Command))
	out.Info("Nothing was started, written or sent")

	return nil
}
