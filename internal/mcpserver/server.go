// Package mcpserver serves a desk's worklist to one agent session, as MCP tools
// over stdio.
//
// It holds no rule about work: every refusal comes from internal/deskwork. What
// is decided here is what an agent sees, which tools a role has, how small an
// answer is, and that text from elsewhere is marked as data.
package mcpserver

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Options say whom a server is for.
type Options struct {
	Desk    string
	Caller  deskwork.Caller
	Version string
	// Now is the clock that ages are told by. Nil is the real one.
	Now func() time.Time
}

// session is one server's tools.
type session struct {
	Options

	service *deskwork.Service
}

// New builds the server of one session, with the tools its role has.
func New(service *deskwork.Service, options *Options) (*mcp.Server, error) {
	current := &session{Options: *options, service: service}
	if current.Now == nil {
		current.Now = time.Now
	}

	server := mcp.NewServer(
		&mcp.Implementation{Name: "musher-work", Title: "Desk worklist", Version: options.Version},
		&mcp.ServerOptions{
			Instructions: instructions(options),
			// The default offers logging too, and list changes that never come.
			Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
		},
	)

	for _, tool := range tools {
		if !tool.allows(options.Caller.Role) {
			continue
		}

		if err := tool.add(server, current); err != nil {
			return nil, err
		}
	}

	return server, nil
}

// Serve answers one client until it closes its end or ctx ends. Both are how a
// session is meant to end, so neither is an error. When the client closes its
// end, the calls it made before are answered first, and one that could not be is
// an error.
func Serve(ctx context.Context, server *mcp.Server, in io.Reader, out io.Writer) error {
	return serve(ctx, server, in, out, lastAnswers)
}

func serve(ctx context.Context, server *mcp.Server, in io.Reader, out io.Writer, patience time.Duration) error {
	open := newCalls()

	err := server.Run(ctx, &mcp.IOTransport{
		Reader: &input{from: in, calls: open, patience: patience, done: ctx.Done()},
		Writer: &output{into: out, calls: open},
	})

	switch left := open.unanswered(); {
	case ctx.Err() != nil:
		return nil //nolint:nilerr // see above
	case left > 0:
		return repoerrors.Errorf("the client left with %d calls unanswered, and their changes may have been made", left)
	case err == nil || errors.Is(err, io.EOF):
		return nil
	default:
		return repoerrors.Errorf("serve the worklist: %w", err)
	}
}

// instructions tell an agent what the server is for, in the few lines a client
// keeps in its context.
func instructions(options *Options) string {
	text := "The worklist of the desk " + options.Desk + ": the one ordered list of its work. " +
		"An item is a short summary that links to where the details live; keep the details there. " +
		dataNotice + " "

	switch options.Caller.Role {
	case deskwork.RoleWorker:
		return text + "You work on " + options.Caller.Item + ". Read it with get_work. Keep its standing current with " +
			"update_work, meet each check with evidence, and close it when it is done. " +
			"Add other work you find with add_work and leave it to the coordinator."
	case deskwork.RoleFeeder:
		return text + "You bring work in: add each item with its source. Adding the same source again refreshes it " +
			"and never makes a second item."
	default:
		return text + "You coordinate it. At the start of a session, list the work and pick up what you hold. " +
			"Give an item a summary and checks and mark it ready before you delegate it. Take it before work starts. " +
			"When you wait for a person, block it for INPUT with a link to the question."
	}
}
