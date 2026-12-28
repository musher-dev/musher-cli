// Package mcp makes the commands that serve the worklist to an agent.
package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/mcpserver"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/service"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

// New makes `musher mcp`.
func New() *cobra.Command {
	return meta.WithLifecycle(kit.NewNounCmd("mcp", "Give an agent the tools to keep a desk's worklist",
		`Serve a desk's worklist to an agent over the Model Context Protocol.

An agent's MCP client starts this.`+buildinfo.ByEdition(` To see the work yourself, use
'musher work list'.`, ""),
		newMCPServeCmd()), meta.Lifecycle{NoConfig: true, NoUpdates: true})
}

// serveFlags holds the parsed command line for `musher mcp serve`.
type serveFlags struct {
	desk  string
	role  string
	item  string
	name  string
	limit int
}

func newMCPServeCmd() *cobra.Command {
	flags := &serveFlags{}

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve a desk's worklist to one agent session over stdio",
		Long: `Serve a desk's worklist to one agent session, as MCP tools over stdin and
stdout. An agent's MCP client starts this and stops it; it is not for typing.

The worklist is a file on this machine. Nobody has to be signed in, nothing is
sent anywhere, and any number of sessions can use it at once.

--role says what the session may do:
  coordinator  runs the list: adds, orders, takes, puts back and closes work
  worker       does one item, --item: updates and closes it, and can add work
  feeder       brings work in from a source, such as GitHub issues`,
		Example: `  claude mcp add work -- musher mcp serve --desk support --role coordinator
  musher mcp serve --desk support --role worker --item w-7k3f --name d2-w1`,
		Args:        meta.NoArgs,
		Annotations: meta.Calls(),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serveWorklist(cmd, flags)
		},
	}

	set := cmd.Flags()
	set.StringVar(&flags.desk, "desk", "", "Desk whose worklist to serve, by handle (required)")
	set.StringVar(&flags.role, "role", "", "What the session may do: coordinator, worker or feeder (required)")
	set.StringVar(&flags.name, "name", "", "Who the session is: a worker's is the delegate its item names (required, but a coordinator's default is the desk)")
	set.StringVar(&flags.item, "item", "", "Ref of the one item a worker works on")
	set.IntVar(&flags.limit, "limit", 0, "How many items the desk means to have in progress at once, up to 100. Going over it only warns")

	// stdout belongs to the protocol, and the flags say all there is to know.
	return meta.ForMachines(meta.WithLifecycle(cmd, meta.Lifecycle{Service: true, NoConfig: true, NoUpdates: true}))
}

func serveWorklist(cmd *cobra.Command, flags *serveFlags) error {
	if terminal.IsTerminal(cmd.InOrStdin()) {
		return clierrors.UsageFailure(
			"'musher mcp serve' is started by an agent's MCP client, and there is a person at this terminal",
			buildinfo.ByEdition("See the work with 'musher work list'. ", "")+
				"To give an agent the worklist, put this command in its MCP configuration: "+
				"'musher mcp serve --help' has an example")
	}

	caller, err := flags.caller()
	if err != nil {
		return err
	}

	// An MCP client ends a server by closing its stdin, then with SIGTERM.
	ctx, stop := service.Context(cmd.Context())
	defer stop()

	store := &serverStore{ready: func(ctx context.Context, store deskwork.Store) error {
		if flags.limit == 0 {
			return nil
		}

		_, limitErr := deskwork.New(store, deskwork.Mint{}).Apply(ctx, flags.desk, caller, &deskwork.SetLimit{Limit: flags.limit})

		return limitErr //nolint:wrapcheck // it says what failed
	}}
	defer store.Close()

	out := output.FromContext(cmd.Context())

	// Another process can hold the file for seconds, and the client waits for the
	// server to answer it first. What goes wrong here goes wrong again at the first
	// call, which tells the agent. This tells the person.
	opened := make(chan struct{})
	defer func() { <-opened }()

	go func() {
		defer close(opened)

		if _, openErr := store.open(ctx); openErr != nil && ctx.Err() == nil {
			out.Warning("The worklist cannot be used yet, and each call tries again: %v", openErr)
		}
	}()

	worklist := deskwork.New(store, deskwork.Mint{})

	server, err := mcpserver.New(worklist, &mcpserver.Options{
		Desk: flags.desk, Caller: caller, Version: buildinfo.Version,
	})
	if err != nil {
		return clierrors.Wrap(clierrors.ExitGeneral, "Cannot serve the worklist", err)
	}

	return mcpserver.Serve(ctx, server, cmd.InOrStdin(), cmd.OutOrStdout()) //nolint:wrapcheck // it says what failed
}

// caller reads who the session is, and refuses flags that do not go together.
func (f *serveFlags) caller() (deskwork.Caller, error) {
	caller := deskwork.Caller{Name: strings.TrimSpace(f.name), Item: f.item}

	// The same after every restart, so that a new session still holds what the
	// last one took.
	if caller.Name == "" && f.role == "coordinator" {
		caller.Name = f.desk
	}

	for _, flag := range []struct{ name, value string }{{"desk", f.desk}, {"role", f.role}, {"name", caller.Name}} {
		if flag.value == "" {
			return caller, clierrors.UsageFailure("--"+flag.name+" is needed to serve a worklist", "See 'musher mcp serve --help'")
		}
	}

	role, err := meta.WireWord("--role", f.role,
		string(deskwork.RoleCoordinator), string(deskwork.RoleWorker), string(deskwork.RoleFeeder))
	if err != nil {
		return caller, err
	}

	caller.Role = deskwork.Role(role)

	if err := deskwork.CheckDesk(f.desk); err != nil {
		return caller, clierrors.UsageFailure(fmt.Sprintf("--desk does not take %q", f.desk), "Use the desk's handle, such as product-engineering")
	}

	isWorker := caller.Role == deskwork.RoleWorker

	switch {
	case isWorker && !deskwork.IsRef(f.item):
		return caller, clierrors.UsageFailure("A worker needs --item, the ref of the item it works on",
			buildinfo.ByEdition("'musher work list' shows each item's ref, such as w-7k3f", "It looks like w-7k3f. A coordinator sees it with list_work"))
	case !isWorker && f.item != "":
		return caller, clierrors.UsageFailure("--item is for --role worker", "Leave it out: a "+f.role+" is not tied to one item")
	case f.limit < 0 || f.limit > deskwork.MaxLimit:
		return caller, clierrors.UsageFailure(fmt.Sprintf("--limit must be from 1 to %d", deskwork.MaxLimit), "Leave it out to keep the desk's")
	case f.limit > 0 && caller.Role != deskwork.RoleCoordinator:
		return caller, clierrors.UsageFailure("--limit is for --role coordinator", "Leave it out: the desk keeps the one its coordinator set")
	}

	return caller, nil
}
