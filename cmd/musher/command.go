package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// The constructors every command for a resource is made with. They own what must
// be the same everywhere: signing in, counting arguments, paging, asking before
// something is destroyed, and what --json prints. A command adds its words, its
// use case and how a person reads the result.
//
//	newListCmd    X list: a table, or {"data", "meta"}
//	newGetCmd     X get, and a view: one object
//	newActionCmd  anything that changes something: one object, confirmed first if it destroys
//	newRunCmd     the base of the three, for a command that streams

// listPageSize is how many items a list shows unless --limit or --all says
// otherwise: a screenful and then some.
const listPageSize = 50

// emptyCell is what a table prints when the platform sent nothing.
const emptyCell = "-"

// commandSpec is what every command says about itself.
type commandSpec struct {
	// Use is the usage line. Its words give the arguments: each <name> is
	// required, and one [name] is not.
	Use     string
	Short   string
	Long    string
	Example string
	// Operations are the public API operations it calls, by operationId.
	Operations []string
	// Flags adds the command's own flags.
	Flags func(*pflag.FlagSet)
	// Check refuses a wrong flag value, before anything is asked of the API.
	Check func() error
	// Default names what the command acts on when no argument does.
	Default func(*output.Writer) (string, error)
	// OfDeployment marks a command for something that belongs to a deployment. It
	// adds --deployment, which is the project's here when it is not given.
	OfDeployment bool
	// OnDeployment looks up the deployment the command acts on, as c.Target: the one
	// --deployment names for a command that is OfDeployment, or else its argument,
	// which is the project's here when it is not given.
	OnDeployment bool
	// ByID marks a command that is both and that also finds what it acts on by its
	// ID alone. It then asks for no deployment, and c.Target is nil.
	ByID bool
	// Rolls marks a command whose change the platform rolls out after it answers. It
	// adds --no-wait and --timeout, as c.Wait.
	Rolls bool
	// Local marks a command that uses no Service, so nobody has to be signed in.
	Local bool
}

// call is one run of a command.
type call struct {
	// Service has the platform's use cases. It is nil for a Local command.
	*platform.Service

	Out *output.Writer
	// Name is what the command acts on: its first argument, or the default.
	Name string
	// Deployment is the name of the deployment the thing belongs to, for a command
	// that is OfDeployment.
	Deployment string
	// Target is the deployment to act on, for a command that is OnDeployment.
	Target *platform.DeploymentTarget
	// Wait says how long to follow the change, for a command that Rolls.
	Wait platform.WaitOptions
	// Args are all of its arguments.
	Args []string
}

// newRunCmd builds a command that writes its own output.
func newRunCmd(spec *commandSpec, run func(ctx context.Context, c *call) error) *cobra.Command {
	return newNamedRunCmd(spec, nil, run)
}

// newNamedRunCmd is newRunCmd for a command that must not guess what it acts on
// while mustName says so.
func newNamedRunCmd(
	spec *commandSpec, mustName func() bool, run func(ctx context.Context, c *call) error,
) *cobra.Command {
	var (
		deployment string
		wait       platform.WaitOptions
	)

	cmd := &cobra.Command{
		Use:         spec.Use,
		Short:       spec.Short,
		Long:        spec.Long,
		Example:     spec.Example,
		Args:        argumentsOf(spec.Use),
		Annotations: calls(spec.Operations...),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			if spec.Rolls && wait.Timeout <= 0 {
				return usageFailure("--timeout must be more than 0", "Use --no-wait to not wait at all")
			}

			current, err := newCall(ctx, spec, args, deployment, mustName != nil && mustName())
			if err != nil {
				return err
			}

			current.Wait = wait

			return run(ctx, current)
		},
	}

	if spec.Flags != nil {
		spec.Flags(cmd.Flags())
	}

	if spec.OfDeployment {
		cmd.Flags().StringVar(&deployment, "deployment", "", "Deployment it belongs to (default: the project here)")
	}

	if spec.Rolls {
		timeout := platform.DefaultSettleOptions().Timeout

		cmd.Flags().BoolVar(&wait.Detach, "no-wait", false, "Return as soon as the platform accepts the change")
		cmd.Flags().DurationVar(&wait.Timeout, "timeout", timeout, "How long to wait for the change")
		cmd.MarkFlagsMutuallyExclusive("no-wait", "timeout")
	}

	return cmd
}

// newCall checks the command line, signs in and looks up what the command acts
// on, in that order: a typo is worth saying before "not authenticated" is.
func newCall(
	ctx context.Context, spec *commandSpec, args []string, deployment string, mustName bool,
) (*call, error) {
	current := &call{Out: output.FromContext(ctx), Args: args, Deployment: strings.TrimSpace(deployment)}

	if spec.Check != nil {
		if err := spec.Check(); err != nil {
			return nil, err
		}
	}

	if len(args) > 0 {
		current.Name = strings.TrimSpace(args[0])
	}

	if err := current.fillIn(spec, mustName); err != nil {
		return nil, err
	}

	if spec.Local {
		return current, nil
	}

	service, err := platformService(ctx)
	if err != nil {
		return nil, err
	}

	current.Service = service

	if spec.OnDeployment && !current.namesID(spec) {
		name := current.Name
		if spec.OfDeployment {
			name = current.Deployment
		}

		if current.Target, err = service.FindDeployment(ctx, name); err != nil {
			return nil, err //nolint:wrapcheck // the use case says what failed
		}
	}

	return current, nil
}

// namesID reports whether what to act on is given by its ID, which says more than a
// deployment does.
func (c *call) namesID(spec *commandSpec) bool {
	return spec.ByID && c.Deployment == "" && platform.IsID(c.Name)
}

// fillIn completes a command line that leaves out what the command acts on. With
// mustName it refuses to: a person who is not asked must have said what they mean.
func (c *call) fillIn(spec *commandSpec, mustName bool) error {
	otherwise := spec.Default
	if otherwise == nil && spec.OnDeployment && !spec.OfDeployment {
		otherwise = projectDeployment
	}

	missing, target := c.Name == "" && otherwise != nil, &c.Name
	how := "Give its name before --yes"

	if spec.OfDeployment && c.Deployment == "" && !c.namesID(spec) {
		missing, target, otherwise = true, &c.Deployment, projectDeployment
		how = "Name the deployment with --deployment"
	}

	if !missing {
		return nil
	}

	if mustName {
		return usageFailure("--yes does not guess the deployment from the project here", how)
	}

	name, err := otherwise(c.Out)
	if err != nil {
		return err
	}

	*target = name

	return nil
}

// newNounCmd builds a command that only holds others.
func newNounCmd(use, short, long string, commands ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use: use, Short: short, Long: long, Args: groupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(commands...)

	return cmd
}

// argumentsOf reads the argument validator from a usage line.
func argumentsOf(use string) cobra.PositionalArgs {
	required, optional := strings.Count(use, "<"), strings.Count(use, "[")

	return func(cmd *cobra.Command, args []string) error {
		return countArgs(cmd, args, required, required+optional)
	}
}

// column is one column of a list's table.
type column[T any] struct {
	Title string
	Value func(*T) string
}

// listSpec describes a list of T. With --json an item is T itself.
type listSpec[T any] struct {
	commandSpec

	// Things are the items in the plural, for the messages.
	Things string
	// Whole marks a list the API answers in one piece. It has no paging flags.
	Whole bool
	// Empty tells a person what to do about having none.
	Empty   string
	Columns []column[T]
	Fetch   func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[T], error)
}

// newListCmd builds a command that lists T. One that reads the platform gets
// --limit, --all and --cursor.
func newListCmd[T any](spec *listSpec[T]) *cobra.Command {
	var (
		page platform.PageInput
		all  bool
	)

	paged := !spec.Local && !spec.Whole

	base := spec.commandSpec
	base.Check = func() error {
		if page.Limit < 1 {
			return usageFailure("--limit must be at least 1", "Use --all to list every one")
		}

		if spec.Check != nil {
			return spec.Check()
		}

		return nil
	}

	cmd := newRunCmd(&base, func(ctx context.Context, c *call) error {
		if all || !paged {
			page.Limit = 0
		}

		items, err := spec.Fetch(ctx, c, page)
		if err != nil {
			return err
		}

		if items.Data == nil {
			items.Data = []T{} // [] and not null
		}

		if c.Out.JSON {
			return writeJSONLine(c.Out, items)
		}

		renderTable(c.Out, spec, items)

		return nil
	})

	page.Limit = listPageSize

	if paged {
		cmd.Flags().IntVar(&page.Limit, "limit", listPageSize, "Maximum number of "+spec.Things+" to list")
		cmd.Flags().BoolVar(&all, "all", false, "List all "+spec.Things)
		cmd.Flags().StringVar(&page.Cursor, "cursor", "", "Go on from where an earlier list stopped")
		cmd.MarkFlagsMutuallyExclusive("limit", "all")
	}

	return cmd
}

// renderTable writes the table to stdout, and says on stderr when it is not the
// whole list. With --json, meta says so.
func renderTable[T any](out *output.Writer, spec *listSpec[T], page *client.Page[T]) {
	if len(page.Data) == 0 && !page.Meta.HasMore {
		out.Muted("%s", spec.Empty)

		return
	}

	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)
	cells := make([]string, len(spec.Columns))

	for index := range spec.Columns {
		cells[index] = spec.Columns[index].Title
	}

	fmt.Fprintln(writer, strings.Join(cells, "\t"))

	for row := range page.Data {
		for index := range spec.Columns {
			cells[index] = orDash(spec.Columns[index].Value(&page.Data[row]))
		}

		fmt.Fprintln(writer, strings.Join(cells, "\t"))
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us

	if page.Meta.HasMore {
		out.Info("These are the first %d %s, and there are more. List them all with --all, or go on with --cursor %s",
			len(page.Data), spec.Things, page.Meta.NextCursor)
	}
}

// getSpec describes a command that answers with one T. With --json the answer is
// T itself.
type getSpec[T any] struct {
	commandSpec

	Fetch func(ctx context.Context, c *call) (T, error)
	// Text writes T for a person: what a script would capture to stdout and the
	// rest to stderr.
	Text func(out *output.Writer, item T)
}

// newGetCmd builds a command that reads one T.
func newGetCmd[T any](spec *getSpec[T]) *cobra.Command {
	return newRunCmd(&spec.commandSpec, func(ctx context.Context, c *call) error {
		item, err := spec.Fetch(ctx, c)
		if err != nil {
			return err
		}

		return answer(c.Out, item, spec.Text)
	})
}

// actionSpec describes a command that changes something and answers with what it
// did.
type actionSpec[T any] struct {
	commandSpec

	// Confirm says what to ask before the change, and adds --yes. It can refuse a
	// change that cannot happen instead of asking. Nil asks nothing.
	Confirm func(ctx context.Context, c *call) (confirmation, error)
	Run     func(ctx context.Context, c *call) (T, error)
	Text    func(out *output.Writer, done T)
}

// newActionCmd builds a command that changes something.
func newActionCmd[T any](spec *actionSpec[T]) *cobra.Command {
	yes := false

	cmd := newNamedRunCmd(&spec.commandSpec, func() bool { return yes }, func(ctx context.Context, c *call) error {
		if spec.Confirm != nil {
			asked, err := spec.Confirm(ctx, c)
			if err != nil {
				return err
			}

			if !yes {
				if err := confirm(newConfirmPrompter(c.Out), asked); err != nil {
					return err
				}
			}
		}

		done, err := spec.Run(ctx, c)
		if err != nil {
			return err
		}

		return answer(c.Out, done, spec.Text)
	})

	if spec.Confirm != nil {
		cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")
	}

	return cmd
}

// answer writes one result: an object with --json, or text for a person.
func answer[T any](out *output.Writer, item T, text func(*output.Writer, T)) error {
	if out.JSON {
		return writeJSONLine(out, item)
	}

	text(out, item)

	return nil
}

// writeJSONLine writes one compact JSON value to stdout, and nothing else.
func writeJSONLine(out *output.Writer, value any) error {
	if err := out.PrintJSON(value); err != nil {
		return clierrors.Wrap(clierrors.ExitGeneral, "Failed to encode the result", err)
	}

	return nil
}

// usageFailure is a command line that is wrong.
func usageFailure(message, hint string) error {
	return &clierrors.CLIError{Message: message, Hint: hint, Code: clierrors.ExitUsage}
}

// noArgs accepts no arguments.
func noArgs(cmd *cobra.Command, args []string) error {
	return countArgs(cmd, args, 0, 0)
}

// countArgs is Cobra's argument count check with the usage exit code.
func countArgs(cmd *cobra.Command, args []string, least, most int) error {
	if len(args) >= least && len(args) <= most {
		return nil
	}

	wants := "exactly " + strconv.Itoa(most) + " arguments"

	switch {
	case most == 0:
		wants = "no arguments"
	case least == 0:
		wants = "at most one argument"
	case most == 1:
		wants = "exactly one argument"
	}

	return usageFailure(
		fmt.Sprintf("'%s' takes %s, and got %d", cmd.CommandPath(), wants, len(args)),
		fmt.Sprintf("Usage: %s\nRun '%s --help' for details", cmd.UseLine(), cmd.CommandPath()),
	)
}
