package agent

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/rundir"
	"github.com/musher-dev/musher-cli/internal/service"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// startAgent starts an agent's harness in this terminal and stays until it ends.
func startAgent(parent context.Context, signIn signedIn, out *output.Writer, flags *runFlags, approve approval) error {
	// Until the harness has the terminal, being told to stop ends this, files and all.
	ctx, stop := service.Context(parent)
	defer stop()

	var folder *rundir.Dir

	plan, err := planRun(ctx, flags, func() (path string, err error) {
		if folder, err = openRun(); err != nil {
			return "", err
		}

		return folder.Path, nil
	})

	if folder != nil {
		defer folder.Close()
	}

	if err != nil {
		return err
	}

	if plan.missing {
		return &clierrors.CLIError{
			Message: plan.Command[0] + " is not on the PATH, so " + notStarted,
			Hint:    "Install " + plan.Harness.Product + ", or open a terminal that finds it",
			Code:    clierrors.ExitConfig,
		}
	}

	for _, file := range plan.Files {
		if err := folder.Write(file.Path, file.Content, os.FileMode(file.Mode)); err != nil {
			return unwritable(err)
		}
	}

	var (
		conn    *connection
		trouble string
	)

	if !flags.alone {
		conn, trouble = connect(ctx, signIn, out, plan.agent, approve)
	}

	if ctx.Err() != nil {
		return clierrors.New(clierrors.ExitInterrupted, "Interrupted, so "+notStarted)
	}

	out.Info("%s", plan.line("runs", conn != nil && conn.checked))

	if trouble != "" {
		out.Warning("%s", trouble)
	}

	for _, warning := range plan.Warnings {
		out.Warning("%s", warning)
	}

	return attend(parent, out, plan, conn)
}

// openRun makes the folder for the files of this run.
func openRun() (*rundir.Dir, error) {
	root, err := paths.RuntimeRoot()
	if err != nil {
		return nil, unwritable(err)
	}

	runs, err := paths.AgentRunsDir()
	if err != nil {
		return nil, unwritable(err)
	}

	folder, err := rundir.Open(root, runs)
	if err != nil {
		return nil, unwritable(err)
	}

	return folder, nil
}

func unwritable(cause error) error {
	return &clierrors.CLIError{
		Message: "The agent's briefing cannot be kept safely on this machine, so " + notStarted,
		Hint:    "Set MUSHER_RUNTIME_DIR to a folder that only you can write in",
		Cause:   cause,
		Code:    clierrors.ExitConfig,
	}
}

// attend gives the terminal to the harness, and says nothing until it ends.
func attend(ctx context.Context, out *output.Writer, plan *runPlan, conn *connection) error {
	// Nothing but the harness's own end ends it, or what service.Attend passes on.
	command := exec.CommandContext(context.WithoutCancel(ctx), plan.Command[0], plan.Command[1:]...) //nolint:gosec // a harness of ours, and arguments that no shell reads
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	command.Env = withEnvironment(os.Environ(), plan.Environment)

	finish := func(*output.Writer) {}

	ending, err := service.Attend(command, service.Grace, func() { finish = conn.start(ctx) })

	finish(out)

	if err != nil {
		return clierrors.Wrap(clierrors.ExitExecution, "Could not start "+plan.Harness.Product, err)
	}

	return resultOf(plan.Harness.Product, &ending)
}

// withEnvironment is the environment with some variables set, and with no other value of
// theirs.
func withEnvironment(inherited []string, added map[string]string) []string {
	environment := make([]string, 0, len(inherited)+len(added))

	for _, each := range inherited {
		name, _, _ := strings.Cut(each, "=")
		if _, replaced := added[name]; !replaced {
			environment = append(environment, each)
		}
	}

	for name, value := range added {
		environment = append(environment, name+"="+value)
	}

	return environment
}

// resultOf is this command's own end after a harness's (docs/decisions/0008).
func resultOf(product string, ending *service.Ending) error {
	switch {
	case ending.Asked && ending.Killed:
		return clierrors.New(clierrors.ExitExecution, product+" did not stop within "+service.Grace.String()+" and was killed")
	case ending.Asked || (ending.Code == 0 && ending.Signal == ""):
		return nil
	case ending.Interrupted:
		return clierrors.New(clierrors.ExitInterrupted, product+" was interrupted")
	case ending.Signal != "":
		return clierrors.New(clierrors.ExitExecution, product+" was ended by a signal: "+wording.Printable(ending.Signal))
	default:
		return clierrors.New(clierrors.ExitExecution, product+" ended with exit code "+strconv.Itoa(ending.Code))
	}
}
