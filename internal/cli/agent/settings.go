package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/harnesssetup"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// makeHome makes the folder that a harness makes itself when it first runs. One that the
// person names has to be there, as it has for the harness.
func makeHome(settings *harness.Settings, home string) error {
	if settings == nil || env.Get(settings.HomeVariable) != "" {
		return nil
	}

	return safeio.MkdirAll(home, 0o700) //nolint:wrapcheck // the caller says what failed
}

// answerPatience is how long a harness may take to say what it would tell the agent.
const answerPatience = 30 * time.Second

// checkTold asks the harness what it would tell the agent, and refuses the start when the
// briefing is not in it, whole. The files and arguments of a run can be right and
// something else on the machine still count for more.
func checkTold(ctx context.Context, plan *runPlan) error {
	if plan.Check == nil {
		return nil
	}

	ctx, stop := context.WithTimeout(ctx, answerPatience)
	defer stop()

	ask := exec.CommandContext(ctx, plan.Check.Command[0], plan.Check.Command[1:]...) //nolint:gosec // a harness of ours, and arguments that no shell reads
	ask.Env = harnesssetup.WithEnvironment(os.Environ(), plan.Environment)
	// Something it started could keep its stdout open after it was killed.
	ask.WaitDelay = time.Second

	answer, err := ask.Output()

	var told any
	if err == nil {
		err = json.Unmarshal(answer, &told)
	}

	if err != nil {
		return &clierrors.CLIError{
			Message: plan.Harness.Product + " did not say what it would tell the agent, so " + notStarted,
			Hint: "musher asked it with '" + strings.Join(plan.Check.Command[len(plan.Check.Command)-2:], " ") +
				"'. See whether " + plan.Harness.Product + " starts by itself, and update it",
			Cause: err,
			Code:  clierrors.ExitConfig,
		}
	}

	if !holds(told, strings.TrimSpace(plan.Check.Holds)) {
		return &clierrors.CLIError{
			Message: plan.Harness.Product + " would not tell the agent its charter, so " + notStarted,
			Hint:    "Other settings on this machine count for more, such as those your organization manages",
			Code:    clierrors.ExitConfig,
		}
	}

	return nil
}

// holds reports whether a text is in a JSON value, at any depth.
func holds(value any, text string) bool {
	switch value := value.(type) {
	case string:
		return strings.Contains(value, text)
	case []any:
		return slices.ContainsFunc(value, func(each any) bool { return holds(each, text) })
	case map[string]any:
		for _, each := range value {
			if holds(each, text) {
				return true
			}
		}
	}

	return false
}
