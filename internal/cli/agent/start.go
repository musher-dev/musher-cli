package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/rundir"
	"github.com/musher-dev/musher-cli/internal/service"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// starter starts agents. Its parts are what a test replaces.
type starter struct {
	signIn  signedIn
	approve approval
	// patience is how long an agent waits to start while Musher is asked whom the
	// sign-in here acts as and which desk the agent staffs, together. A person who approves
	// is waited for by the sign-in itself.
	patience time.Duration
	// grace is how long a harness that was told to stop has.
	grace time.Duration
}

func newStarter(signIn signedIn, openBrowser bool) *starter {
	return &starter{signIn: signIn, approve: approveToRun(openBrowser), patience: checkPatience, grace: service.Grace}
}

// start starts an agent's harness in this terminal and stays until it ends.
func (s *starter) start(parent context.Context, out *output.Writer, flags *runFlags) error {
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

	// Whatever failed while this was being stopped says nothing.
	if ctx.Err() != nil {
		return interrupted()
	}

	if err != nil {
		return err
	}

	if plan.missing {
		return notInstalled(plan.chosen)
	}

	// The briefing is written only now, because Musher may know the desk that belongs in it.
	conn, notes, err := s.consult(ctx, out, flags, plan)
	if err == nil && ctx.Err() == nil {
		err = writeFiles(folder, plan)
	}

	if err == nil && ctx.Err() == nil {
		err = checkTold(ctx, plan)
	}

	if ctx.Err() != nil {
		return interrupted()
	}

	if err != nil {
		return err
	}

	out.Info("%s", plan.line("runs", conn.state()))

	for _, warning := range append(notes, plan.Warnings...) {
		out.Warning("%s", warning)
	}

	conn.sendSpec(ctx, out, plan)

	return s.attend(ctx, out, plan, conn)
}

func notInstalled(chosen harness.Harness) error {
	return &clierrors.CLIError{
		Message: chosen.Program() + " is not on the PATH, so " + notStarted,
		Hint:    "Install " + chosen.Product() + ", or open a terminal that finds it",
		Code:    clierrors.ExitConfig,
	}
}

// writeFiles writes what the harness reads, in the folder of the run or in the harness's.
func writeFiles(folder *rundir.Dir, plan *runPlan) error {
	for _, file := range plan.Files {
		if filepath.Dir(file.Path) == folder.Path {
			if err := folder.Write(file.Path, file.Content, os.FileMode(file.Mode)); err != nil {
				return unwritable(err)
			}

			continue
		}

		if file.OwnFolder {
			if err := folder.Occupy(file.Path, file.Content, os.FileMode(file.Mode)); err != nil {
				return unsafeAt(plan, filepath.Dir(filepath.Dir(file.Path)), err)
			}

			continue
		}

		err := makeHome(plan.settings, plan.home)
		if err == nil {
			err = folder.Lend(file.Path, file.Content, os.FileMode(file.Mode))
		}

		if err != nil {
			return unsafeAt(plan, plan.home, err)
		}
	}

	return nil
}

func unsafeAt(plan *runPlan, folder string, cause error) error {
	return &clierrors.CLIError{
		Message: "The agent's briefing cannot be kept safely where " + plan.Harness.Product + " reads it, so " + notStarted,
		Hint:    "Only you may be able to write in " + wording.Printable(folder) + ", and in the folders above it",
		Cause:   cause,
		Code:    clierrors.ExitConfig,
	}
}

func interrupted() error {
	return clierrors.New(clierrors.ExitInterrupted, "Interrupted, so "+notStarted)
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

// attend gives the terminal to the harness, and says nothing until it ends. ctx ends when
// this command is told to stop. The harness is then not started, and one that runs is
// left to service.Attend.
func (s *starter) attend(ctx context.Context, out *output.Writer, plan *runPlan, conn *connection) error {
	command := exec.CommandContext(ctx, plan.Command[0], plan.Command[1:]...) //nolint:gosec // a harness of ours, and arguments that no shell reads
	command.Cancel = func() error { return nil }
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	command.Env = withEnvironment(os.Environ(), plan.Environment)

	finish := func(*output.Writer) {}

	ending, err := service.Attend(command, s.grace, func() { finish = conn.start(context.WithoutCancel(ctx)) })

	finish(out)

	switch {
	case errors.Is(err, context.Canceled):
		return interrupted()
	case err != nil:
		return clierrors.Wrap(clierrors.ExitExecution, "Could not start "+plan.Harness.Product, err)
	default:
		return resultOf(plan.Harness.Product, &ending, s.grace)
	}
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
func resultOf(product string, ending *service.Ending, grace time.Duration) error {
	switch {
	case ending.Asked && ending.Killed:
		return clierrors.New(clierrors.ExitExecution, product+" did not stop within "+grace.String()+" and was killed")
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
