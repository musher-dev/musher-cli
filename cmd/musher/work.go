package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"slices"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

const (
	// recentlyClosed is how many closed items a list shows unless --all is given.
	recentlyClosed = 10
	watchInterval  = 2 * time.Second

	noWorkYet = "No worklist on this machine yet. An agent makes one when its MCP client starts 'musher mcp serve'."
)

func newWorkCmd() *cobra.Command {
	return withLifecycle(newNounCmd("work", "See the work of the desks on this machine",
		`See the worklists that agents keep on this machine, one for each desk.

These commands only read. Agents change a worklist through 'musher mcp serve'.
To steer the work, change it where it comes from, such as the GitHub issue.`,
		newWorkListCmd(), newWorkGetCmd()), lifecycle{NoUpdates: true})
}

// workListFlags holds the parsed command line for `musher work list`.
type workListFlags struct {
	desk  string
	watch bool
	all   bool
}

func newWorkListCmd() *cobra.Command {
	flags := &workListFlags{}

	return newRunCmd(&commandSpec{
		Use:   "list",
		Short: "List the work of each desk, what waits for a person first",
		Long: `List the work of each desk on this machine: what waits for a person's answer,
what is in progress, then READY and BACKLOG in their order, and what was closed
last.`,
		Example: `  musher work list
  musher work list --desk support --watch
  musher work list --desk support --json | jq -r '.data[0].items[].title'`,
		Local: true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&flags.desk, "desk", "", "Only this desk's work, by handle (default: every desk with a worklist here)")
			set.BoolVar(&flags.watch, "watch", false, "Keep the list on the screen and up to date, until Ctrl-C")
			set.BoolVar(&flags.all, "all", false, "Show every closed item, not only the latest")
		},
	}, func(ctx context.Context, c *call) error {
		if flags.watch {
			return watchWork(ctx, c.Out, flags)
		}

		lists, err := readWorklists(ctx, flags)
		if err != nil {
			return err
		}

		return showWorklists(c.Out, lists)
	})
}

// readWorklists reads the worklists asked for. It opens the file each time, so
// that --watch also sees one that is made later.
func readWorklists(ctx context.Context, flags *workListFlags) ([]deskwork.Listing, error) {
	closed := recentlyClosed
	if flags.all {
		closed = 0
	}

	var lists []deskwork.Listing

	err := withWorklists(ctx, flags.desk, func(service *deskwork.Service, desks []string) error {
		for _, desk := range desks {
			list, err := service.List(ctx, desk, closed)
			if err != nil {
				return worklistFailure(err)
			}

			lists = append(lists, *list)
		}

		return nil
	})

	return lists, err
}

// withWorklists opens this machine's worklists to read them: the one of a desk,
// or all of them when desk is empty.
func withWorklists(ctx context.Context, desk string, use func(service *deskwork.Service, desks []string) error) error {
	path, err := paths.WorklistFile()
	if err != nil {
		return clierrors.Wrap(clierrors.ExitConfig, "Cannot tell where the worklists are kept", err)
	}

	store, found, err := sqlitestore.OpenExisting(ctx, path)
	if err != nil {
		return worklistFailure(err)
	}

	var (
		service *deskwork.Service
		desks   []string
	)

	if found {
		defer store.Close() //nolint:errcheck // it was only read

		service = deskwork.New(store, deskwork.Mint{})

		if desks, err = service.Desks(ctx); err != nil {
			return worklistFailure(err)
		}
	}

	if desk != "" {
		if !slices.Contains(desks, desk) {
			return clierrors.New(clierrors.ExitNotFound, "The desk "+oneLine(desk)+" has no worklist on this machine").
				WithHint("See which have one with 'musher work list'")
		}

		desks = []string{desk}
	}

	return use(service, desks)
}

func showWorklists(out *output.Writer, lists []deskwork.Listing) error {
	page := &client.Page[deskwork.Worklist]{Data: make([]deskwork.Worklist, len(lists))}

	for i := range lists {
		page.Data[i] = lists[i].Worklist
		page.Meta.HasMore = page.Meta.HasMore || lists[i].MoreClosed > 0
	}

	if out.JSON {
		return writeJSONLine(out, page)
	}

	if len(lists) == 0 {
		out.Muted("%s", noWorkYet)

		return nil
	}

	out.Print("%s", worklistsText(lists, time.Now()))

	if page.Meta.HasMore {
		out.Info("Only the %d latest closed items of a desk are shown. See them all with --all", recentlyClosed)
	}

	return nil
}

// watchWork draws the worklists again whenever they look different.
func watchWork(ctx context.Context, out *output.Writer, flags *workListFlags) error {
	if out.JSON || !out.Terminal().IsTTY {
		return usageFailure("--watch draws on a terminal", "Leave it out to list the work once")
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	tick := time.NewTicker(watchInterval)
	defer tick.Stop()

	view := &screen{out: out, size: terminal.Size}
	defer view.end()

	for {
		lists, err := readWorklists(ctx, flags)

		switch {
		case ctx.Err() != nil:
			return nil // Ctrl-C is how a watch ends
		case err != nil:
			return err
		}

		text := noWorkYet + "\n"
		if len(lists) > 0 {
			text = worklistsText(lists, time.Now())
		}

		view.draw(text)

		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

func newWorkGetCmd() *cobra.Command {
	desk := ""

	return newGetCmd(&getSpec[*deskwork.Record]{
		Use:   "get <ref>",
		Short: "Show a work item and what was done to it",
		Example: `  musher work get w-7k3f
  musher work get w-7k3f --json | jq -r '.item.source.link'`,
		Local: true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&desk, "desk", "", "Desk the item is at, by handle, when two desks have the ref")
		},
		Fetch: func(ctx context.Context, c *call) (*deskwork.Record, error) { return findWork(ctx, desk, c.Name) },
		Text: func(out *output.Writer, record *deskwork.Record) {
			out.Print("%s", recordText(record, time.Now()))
		},
	})
}

// findWork reads an item by its ref, which is unique on one worklist only.
func findWork(ctx context.Context, desk, ref string) (*deskwork.Record, error) {
	var found []*deskwork.Record

	err := withWorklists(ctx, desk, func(service *deskwork.Service, desks []string) error {
		for _, each := range desks {
			record, err := service.Get(ctx, each, ref)

			switch {
			case err == nil:
				found = append(found, record)
			case deskwork.CodeOf(err) != deskwork.CodeNotFound:
				return worklistFailure(err)
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	switch len(found) {
	case 0:
		return nil, clierrors.New(clierrors.ExitNotFound, "No work item "+oneLine(ref)+" on this machine").
			WithHint("See what there is with 'musher work list --all'")
	case 1:
		return found[0], nil
	}

	failure := clierrors.New(clierrors.ExitConflict, "More than one desk has a work item "+oneLine(ref)).
		WithHint("Name the desk with --desk")

	for _, record := range found {
		failure.Details = append(failure.Details, record.Desk+": "+oneLine(record.Item.Title))
	}

	return nil, failure
}

// worklistFailure is a failure of the worklist as the command line tells it.
func worklistFailure(err error) error {
	var (
		refusal *deskwork.RefusalError
		version *sqlitestore.VersionError
	)

	switch {
	case errors.As(err, &refusal):
		return clierrors.New(clierrors.ExitUsage, refusal.Message).WithHint(refusal.Next)
	case errors.As(err, &version):
		return clierrors.Wrap(clierrors.ExitGeneral, "A newer musher wrote the worklists on this machine", err).
			WithHint("Run 'musher update'")
	default:
		return clierrors.Wrap(clierrors.ExitGeneral, "Cannot use the worklists on this machine", err).
			WithHint("Try again. If it goes on, check that your user can read and write the file")
	}
}
