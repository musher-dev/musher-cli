// Package kit is what the commands are made with.
//
// Its constructors make every command for a resource. They own what must
// be the same everywhere: signing in, counting arguments, paging, asking before
// something is destroyed, and what --json prints. A command adds its words, its
// use case and how a person reads the result.
//
//	NewListCmd    X list: a table, or {"data", "meta"}
//	NewGetCmd     X get, and a view: one object
//	NewActionCmd  anything that changes something: one object, confirmed first if it destroys
//	NewRunCmd     the base of the three, for a command that streams
package kit

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// listPageSize is how many items a list shows unless --limit or --all says
// otherwise: a screenful and then some.
const listPageSize = 50

// CommandSpec is what every command says about itself.
type CommandSpec struct {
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
	// SignsInLater marks a command that may do without a Service, and calls the
	// Factory's itself when it cannot.
	SignsInLater bool
}

// Factory gives the commands what they need of the program they are in. Every
// constructor of a command that runs takes it.
type Factory struct {
	// Service returns the use cases of the platform's resources, signed in and in the
	// organization and environment the command acts in. A command that is not Local
	// calls it once, when its command line is right.
	Service func(ctx context.Context) (*platform.Service, error)
}

// Call is one run of a command.
type Call struct {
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

// NewRunCmd builds a command that writes its own output.
func NewRunCmd(factory Factory, spec *CommandSpec, run func(ctx context.Context, c *Call) error) *cobra.Command {
	return newNamedRunCmd(factory, spec, nil, run)
}

// newNamedRunCmd is NewRunCmd for a command that must not guess what it acts on
// while mustName says so.
func newNamedRunCmd(
	factory Factory, spec *CommandSpec, mustName func() bool, run func(ctx context.Context, c *Call) error,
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
		Args:        meta.ArgumentsOf(spec.Use),
		Annotations: meta.Calls(spec.Operations...),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			if spec.Rolls && wait.Timeout <= 0 {
				return clierrors.UsageFailure("--timeout must be more than 0", "Use --no-wait to not wait at all")
			}

			current, err := newCall(ctx, factory, spec, args, deployment, mustName != nil && mustName())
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
	ctx context.Context, factory Factory, spec *CommandSpec, args []string, deployment string, mustName bool,
) (*Call, error) {
	current := &Call{Out: output.FromContext(ctx), Args: args, Deployment: strings.TrimSpace(deployment)}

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

	if spec.Local || spec.SignsInLater {
		return current, nil
	}

	service, err := factory.Service(ctx)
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
func (c *Call) namesID(spec *CommandSpec) bool {
	return spec.ByID && c.Deployment == "" && platform.IsID(c.Name)
}

// fillIn completes a command line that leaves out what the command acts on. With
// mustName it refuses to: a person who is not asked must have said what they mean.
func (c *Call) fillIn(spec *CommandSpec, mustName bool) error {
	otherwise := spec.Default
	if otherwise == nil && spec.OnDeployment && !spec.OfDeployment {
		otherwise = source.ProjectDeployment
	}

	missing, target := c.Name == "" && otherwise != nil, &c.Name
	how := "Give its name before --yes"

	if spec.OfDeployment && c.Deployment == "" && !c.namesID(spec) {
		missing, target, otherwise = true, &c.Deployment, source.ProjectDeployment
		how = "Name the deployment with --deployment"
	}

	if !missing {
		return nil
	}

	if mustName {
		return clierrors.UsageFailure("--yes does not guess the deployment from the project here", how)
	}

	name, err := otherwise(c.Out)
	if err != nil {
		return err
	}

	*target = name

	return nil
}

// NewNounCmd builds a command that only holds others.
func NewNounCmd(use, short, long string, commands ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use: use, Short: short, Long: long, Args: meta.GroupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(commands...)

	return cmd
}

// Column is one column of a list's table.
type Column[T any] struct {
	Title string
	Value func(*T) string
}

// ListSpec describes a list of T. With --json an item is T itself.
type ListSpec[T any] struct {
	CommandSpec

	// Things are the items in the plural, for the messages.
	Things string
	// Whole marks a list the API answers in one piece. It has no paging flags.
	Whole bool
	// Empty tells a person what to do about having none.
	Empty   string
	Columns []Column[T]
	Fetch   func(ctx context.Context, c *Call, page platform.PageInput) (*client.Page[T], error)
	// Answer is what --json writes instead of the page Fetch got, which is a part
	// of it. After tells a person more below the table. Both are nil for most.
	Answer func() any
	After  func(out *output.Writer)
}

// NewListCmd builds a command that lists T. One that reads the platform gets
// --limit, --all and --cursor.
func NewListCmd[T any](factory Factory, spec *ListSpec[T]) *cobra.Command {
	var (
		page platform.PageInput
		all  bool
	)

	paged := !spec.Local && !spec.Whole

	base := spec.CommandSpec
	base.Check = func() error {
		if page.Limit < 1 {
			return clierrors.UsageFailure("--limit must be at least 1", "Use --all to list every one")
		}

		if spec.Check != nil {
			return spec.Check()
		}

		return nil
	}

	cmd := NewRunCmd(factory, &base, func(ctx context.Context, c *Call) error {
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
			if spec.Answer != nil {
				return WriteJSONLine(c.Out, spec.Answer())
			}

			return WriteJSONLine(c.Out, items)
		}

		renderTable(c.Out, spec, items)

		if spec.After != nil {
			spec.After(c.Out)
		}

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
func renderTable[T any](out *output.Writer, spec *ListSpec[T], page *client.Page[T]) {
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
			cells[index] = wording.OrDash(spec.Columns[index].Value(&page.Data[row]))
		}

		fmt.Fprintln(writer, strings.Join(cells, "\t"))
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us

	if page.Meta.HasMore {
		out.Info("These are the first %d %s, and there are more. List them all with --all, or go on with --cursor %s",
			len(page.Data), spec.Things, page.Meta.NextCursor)
	}
}

// GetSpec describes a command that answers with one T. With --json the answer is
// T itself.
type GetSpec[T any] struct {
	CommandSpec

	Fetch func(ctx context.Context, c *Call) (T, error)
	// Text writes T for a person: what a script would capture to stdout and the
	// rest to stderr.
	Text func(out *output.Writer, item T)
}

// NewGetCmd builds a command that reads one T.
func NewGetCmd[T any](factory Factory, spec *GetSpec[T]) *cobra.Command {
	return NewRunCmd(factory, &spec.CommandSpec, func(ctx context.Context, c *Call) error {
		item, err := spec.Fetch(ctx, c)
		if err != nil {
			return err
		}

		return Answer(c.Out, item, spec.Text)
	})
}

// ActionSpec describes a command that changes something and answers with what it
// did.
type ActionSpec[T any] struct {
	CommandSpec

	// Confirm says what to ask before the change, and adds --yes. It can refuse a
	// change that cannot happen instead of asking. Nil asks nothing.
	Confirm func(ctx context.Context, c *Call) (Confirmation, error)
	Run     func(ctx context.Context, c *Call) (T, error)
	Text    func(out *output.Writer, done T)
}

// NewActionCmd builds a command that changes something.
func NewActionCmd[T any](factory Factory, spec *ActionSpec[T]) *cobra.Command {
	yes := false

	cmd := newNamedRunCmd(factory, &spec.CommandSpec, func() bool { return yes }, func(ctx context.Context, c *Call) error {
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

		return Answer(c.Out, done, spec.Text)
	})

	if spec.Confirm != nil {
		cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask for confirmation")
	}

	return cmd
}

// Answer writes one result: an object with --json, or text for a person.
func Answer[T any](out *output.Writer, item T, text func(*output.Writer, T)) error {
	if out.JSON {
		return WriteJSONLine(out, item)
	}

	text(out, item)

	return nil
}

// WriteJSONLine writes one compact JSON value to stdout, and nothing else.
func WriteJSONLine(out *output.Writer, value any) error {
	if err := out.PrintJSON(value); err != nil {
		return clierrors.Wrap(clierrors.ExitGeneral, "Failed to encode the result", err)
	}

	return nil
}

// WriteFields writes names and their values to stdout, one on each line.
func WriteFields(out *output.Writer, fields [][2]string) {
	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)
	for _, field := range fields {
		fmt.Fprintf(writer, "%s:\t%s\n", field[0], wording.OrDash(field[1]))
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us
}

// WaitsHelp ends the help of a command that rolls something out.
const WaitsHelp = `

It waits until the change is done and fails if the change does. --no-wait returns
at once. Stopping the command does not stop the change.`

// FindsDeployment are the operations that looking up a command's deployment calls.
var FindsDeployment = []string{"list_organizations", "get_deployment_by_name", "get_deployment", "list_environments"}

// Also adds operations to a shared list, such as the one above.
func Also(shared []string, operations ...string) []string {
	return append(append([]string{}, shared...), operations...)
}
