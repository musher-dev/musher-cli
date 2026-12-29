package desk

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/observability"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/service"
	"github.com/musher-dev/musher-cli/internal/worksync"
)

// syncFlags holds the parsed command line for `musher desk work sync`.
type syncFlags struct {
	desk     string
	takeOver int
	once     bool
	yes      bool
}

func newDeskWorkSyncCmd(factory kit.Factory) *cobra.Command {
	flags := &syncFlags{}

	return meta.WithLifecycle(kit.NewRunCmd(factory, &kit.CommandSpec{
		Use:   "sync",
		Short: "Send this machine's worklist to Musher, until stopped",
		Long: `Send the worklist that an agent keeps on this machine to Musher, and go on with each
change, until stopped with Ctrl-C or SIGTERM. Run it beside the agent, signed in as
whoever staffs the desk: put the agent's own key in MUSHER_API_KEY. The agent goes on
working while Musher cannot be reached, and what it did is sent afterwards.

The first time, this machine claims the desk's worklist, and the command says what
that does and asks. From then on Musher has a copy, and refuses every direct change of
it. Without a terminal, --yes claims it.

One list keeps a desk's worklist. If another one does, nothing is sent, and the
command says which it is. --take-over with its number replaces it: do that when that
machine is gone. A list that was replaced stays as it is, and its command ends with
exit code 16. It ends that way too when the claim was released, or the staffing ended.

A change that Musher does not take stays on this machine. 'musher desk work list' says
which items that are, and the agent's own tools show it too.`,
		Example: `  musher desk work sync --desk product-engineering
  musher desk work sync --desk product-engineering --once --yes
  musher desk work sync --desk product-engineering --take-over 3`,
		// It also calls claim_desk_worklist and sync_desk_worklist. Name them here when the
		// pinned release has them: coverage.json knows no operation of a later one.
		Operations: []string{"list_organizations", "list_desks", "get_desk", "list_work_items", "get_work_item"},
		// It signs in when it first needs to: a platform that cannot be reached when it
		// starts is only one more thing to try again.
		Local: true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&flags.desk, "desk", "", "Desk whose worklist to send, by handle, name or id (required)")
			set.IntVar(&flags.takeOver, "take-over", 0, "Number of the writer to replace, as the refusal names it")
			set.BoolVar(&flags.once, "once", false, "Send what there is and exit, with 0 if Musher has it")
			set.BoolVar(&flags.yes, "yes", false, "Claim the worklist without being asked")
		},
		Check: func() error {
			if flags.takeOver < 0 {
				return clierrors.UsageFailure("--take-over needs the number of a writer", "The refusal to claim the worklist names it")
			}

			return needFlag("desk", flags.desk, "sync")
		},
	}, func(ctx context.Context, c *kit.Call) error { return syncWork(ctx, factory.Service, c.Out, flags) }),
		meta.Lifecycle{Service: true, NoUpdates: true})
}

func syncWork(ctx context.Context, signIn signedIn, out *output.Writer, flags *syncFlags) error {
	ctx, stop := service.Context(ctx)
	defer stop()

	list, closeFile, err := openWorklists(ctx, true)
	if err != nil {
		return err
	}
	defer closeFile()

	say := func(line string) { out.Info("%s %s", time.Now().UTC().Format(time.RFC3339), line) }
	sync := worksync.New(list, &deskAtMusher{signIn: signIn, wanted: flags.desk}, worksync.Options{
		TakeOver: flags.takeOver,
		MayAsk:   flags.yes || flags.takeOver > 0 || kit.CanConfirm(out),
		Consent:  func(told string) error { return consent(out, flags, told) },
		Say:      say,
	})

	ctx = withoutRequestLogs(ctx)

	if !flags.once {
		return sync.Run(ctx) //nolint:wrapcheck // the use case says what failed
	}

	outcome, err := sync.Once(ctx)

	switch {
	case ctx.Err() != nil:
		return clierrors.New(clierrors.ExitInterrupted, "Interrupted")
	case err != nil:
		return err //nolint:wrapcheck // the use case says what failed
	default:
		out.Success("%s", outcome.String())

		return nil
	}
}

// consent says what claiming the worklist does, also when a flag agreed to it.
func consent(out *output.Writer, flags *syncFlags, told string) error {
	person := out.ForPerson()
	for line := range strings.SplitSeq(told, "\n") {
		person.Info("%s", line)
	}

	if flags.yes || flags.takeOver > 0 {
		return nil
	}

	return kit.Confirm(out, kit.Confirmation{Question: "Let this machine keep the worklist of " + flags.desk + " on Musher?"})
}

// withoutRequestLogs keeps the client from logging each attempt while the platform
// cannot be reached, which is hours at a time. The command says it once.
func withoutRequestLogs(ctx context.Context) context.Context {
	if observability.FromContext(ctx).Enabled(ctx, slog.LevelDebug) {
		return ctx
	}

	return observability.WithLogger(ctx, slog.New(slog.DiscardHandler))
}

// signedIn answers the platform's use cases, as kit.Factory has it.
type signedIn = func(ctx context.Context) (*platform.Service, error)

// deskAtMusher is a desk on Musher, reached with whatever this CLI is signed in with.
type deskAtMusher struct {
	signIn signedIn
	wanted string

	found *platform.DeskCopy
}

// use calls the desk, and looks it up first when that is not done yet.
func use[T any](ctx context.Context, copied *deskAtMusher, call func(desk *platform.DeskCopy) (T, error)) (T, error) {
	var none T

	if copied.found == nil {
		musher, err := copied.signIn(ctx)
		if err != nil {
			return none, err
		}

		if copied.found, err = musher.DeskCopy(ctx, copied.wanted); err != nil {
			return none, err //nolint:wrapcheck // the use case says what failed
		}
	}

	answer, err := call(copied.found)

	// Somebody may have signed in again, or changed the key, by the next attempt.
	var cliErr *clierrors.CLIError
	if clierrors.As(err, &cliErr) && (cliErr.Code == clierrors.ExitAuth || cliErr.Code == clierrors.ExitPermission) {
		copied.found = nil
	}

	return answer, err
}

func (d *deskAtMusher) Place(ctx context.Context) (worksync.Place, error) {
	return use(ctx, d, func(desk *platform.DeskCopy) (worksync.Place, error) {
		return worksync.Place{Handle: desk.Handle, Address: addressOf(ctx, desk)}, nil
	})
}

// apiURL names the Musher that this CLI talks to.
func apiURL(ctx context.Context) string {
	return strings.TrimRight(config.FromContext(ctx).APIURL(), "/")
}

func addressOf(ctx context.Context, desk *platform.DeskCopy) deskwork.Address {
	return deskwork.Address{
		API: apiURL(ctx), Organization: desk.OrganizationID, Desk: desk.DeskID,
	}
}

func (d *deskAtMusher) Writer(ctx context.Context) (*client.DeskWriter, error) {
	return use(ctx, d, func(desk *platform.DeskCopy) (*client.DeskWriter, error) { return desk.Writer(ctx) })
}

func (d *deskAtMusher) OpenWork(ctx context.Context) ([]client.CopiedWorkItem, error) {
	return use(ctx, d, func(desk *platform.DeskCopy) ([]client.CopiedWorkItem, error) { return desk.OpenWork(ctx) })
}

func (d *deskAtMusher) Work(ctx context.Context, ref string) (*client.CopiedWorkItem, error) {
	return use(ctx, d, func(desk *platform.DeskCopy) (*client.CopiedWorkItem, error) { return desk.Work(ctx, ref) })
}

func (d *deskAtMusher) Claim(ctx context.Context, input client.ClaimWorklistInput) (*client.WorklistClaim, error) {
	return use(ctx, d, func(desk *platform.DeskCopy) (*client.WorklistClaim, error) { return desk.Claim(ctx, input) })
}

func (d *deskAtMusher) Sync(ctx context.Context, input *client.SyncWorklistInput) (*client.WorklistSync, error) {
	return use(ctx, d, func(desk *platform.DeskCopy) (*client.WorklistSync, error) { return desk.Sync(ctx, input) })
}
