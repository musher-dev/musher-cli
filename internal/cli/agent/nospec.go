package agent

import (
	"bytes"
	"context"
	"os"
	"strings"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/service"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// check refuses flags that do not go together.
func (f *runFlags) check() error {
	switch {
	case f.stopTimeout <= 0:
		return clierrors.UsageFailure("--stop-timeout has to be longer than nothing", "Leave it out, or give it a time such as 25s")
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

// hasNoSpec reports whether there is no file at the path, or nothing in it. Whatever else
// is wrong with a spec is an error, as without the flag.
func (f *runFlags) hasNoSpec() (bool, error) {
	if !f.allowNoSpec {
		return false, nil
	}

	// A folder is looked into as always.
	if info, err := os.Stat(f.path); err == nil && info.IsDir() {
		return false, nil
	}

	content, exists, err := safeio.ReadFileIfExists(f.path)
	if err != nil {
		return false, clierrors.Wrap(clierrors.ExitConfig, "Could not read "+wording.Printable(f.path)+", so "+notStarted, err)
	}

	return !exists || len(bytes.TrimSpace(content)) == 0, nil
}

// planWithoutSpec is how a harness is started that is told nothing of an agent. No setting,
// file or argument is added.
func planWithoutSpec(ctx context.Context, flags *runFlags) (*runPlan, error) {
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

	return &runPlan{
		Harness: usedHarness{Name: chosen.Name(), Product: chosen.Product(), Version: version},
		Plan:    plan, chosen: chosen, missing: missing,
	}, nil
}

// lineWithoutSpec says what is started without a spec, and that it is.
func (p *runPlan) lineWithoutSpec(runs string) string {
	return "No spec was given, so " + strings.TrimSpace(p.Harness.Product+" "+p.Harness.Version) + " " + runs +
		" as it is, and is told no charter"
}

// startWithoutSpec starts the harness, stays until it ends, and leaves Musher out: nothing
// says which agent it would be.
func (s *starter) startWithoutSpec(parent context.Context, out *output.Writer, flags *runFlags) error {
	ctx, stop := service.Context(parent)
	defer stop()

	plan, err := planWithoutSpec(ctx, flags)
	if err != nil {
		return err
	}

	if ctx.Err() != nil {
		return interrupted()
	}

	if plan.missing {
		return notInstalled(plan.chosen)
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

	out.Print("\nCommand:\n  %s\n\n", asTyped(plan.Command))
	out.Info("Nothing was started, written or sent")

	return nil
}
