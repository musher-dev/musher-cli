package agent

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/observability"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/wording"
)

const (
	// checkPatience is the patience of a starter.
	checkPatience = 15 * time.Second
	// endPatience is how long the last report may take to be given up.
	endPatience = time.Second

	// serverTrouble is the first of the HTTP statuses that say so. No command imports
	// net/http.
	serverTrouble = 500
)

// connection tells Musher how an agent is while its harness runs. A nil one tells it
// nothing.
type connection struct {
	reporter *agentReporter
	// harness is what runs the agent.
	harness agenthealth.Harness
	// checked says that the sign-in is this agent's. Until then nothing is sent.
	checked bool
	check   func(ctx context.Context) error

	// acting is the agent, without an ID where Musher did not say which one it is.
	acting *client.Agent
	// asking is what is left of the time that Musher may be asked before the agent starts.
	asking *allowance
	// approved says that a person has just let the agent in, and was told what is sent.
	approved bool

	mu      sync.Mutex
	trouble error
	since   time.Time
}

// connect signs the agent in as `agent link` does, before its harness starts. Nothing
// that goes wrong keeps the agent from starting. trouble then says what it is, and the
// connection is nil when it would go wrong again. While Musher cannot be reached the
// connection goes on trying.
func (s *starter) connect(
	ctx context.Context, out *output.Writer, spec *project.Agent, asking *allowance,
) (conn *connection, trouble string) {
	// What signing in says beside its question would come before the line that says what
	// is started.
	hushed := *out
	hushed.Quiet = true

	conn = &connection{reporter: &agentReporter{signIn: s.signIn}, asking: asking}
	conn.check = func(ctx context.Context) error {
		_, err := signInAs(ctx, &hushed, spec, func(context.Context, *output.Writer, *oauth.Agent) (*client.Agent, error) {
			return nil, clierrors.New(clierrors.ExitAuth, "The agent is not signed in any more")
		})

		return err
	}

	var asked *oauth.Agent

	err := asking.ask(ctx, func(ctx context.Context) error {
		acting, err := signInAs(ctx, &hushed, spec, func(_ context.Context, _ *output.Writer, agent *oauth.Agent) (*client.Agent, error) {
			asked = agent

			return &client.Agent{DisplayName: agent.Name}, nil
		})
		if err != nil || asked != nil {
			return err
		}

		conn.acting = acting

		// Nothing has looked at a key that was given for this run yet. Only an answer of
		// Musher's says that it is good, and that Musher is there.
		if err = conn.reporter.ready(ctx); err == nil {
			_, err = conn.reporter.service.Organization(ctx)
		}

		return err //nolint:wrapcheck // the use case says what failed
	})

	// A person takes longer than that. Their sign-in has a limit of its own.
	if err == nil && asked != nil {
		var acting *client.Agent

		if acting, err = s.approve(ctx, out, asked); err != nil {
			return nil, agenthealth.Describe(err)
		}

		if !isAgent(acting, spec) {
			trouble = "The agent was approved as " + wording.Printable(acting.DisplayName) +
				". Make that the displayName in its spec, or it is not connected the next time"
		}

		conn.checked, conn.acting, conn.approved = true, acting, true

		return conn, trouble
	}

	switch {
	case err == nil:
		conn.checked = true

		return conn, ""
	case mayPass(err):
		return conn, "Musher cannot be reached now"
	case clierrors.ExitsWith(err, clierrors.ExitAuth) && conn.reporter.service != nil:
		return nil, "Musher refuses the API key given for this run. " +
			"Set MUSHER_API_KEY to the agent's own key, or unset it to sign the agent in"
	default:
		return nil, agenthealth.Describe(err)
	}
}

// state says for a person what Musher knows of the agent.
func (c *connection) state() string {
	switch {
	case c == nil || !c.checked:
		return "not connected to Musher"
	case !healthreport.TakesReportsOf(c.harness.Kind()):
		return "signed in to Musher"
	default:
		return "connected to Musher"
	}
}

// approveToRun is approveInBrowser, once the person knows what comes of it.
func approveToRun(openBrowser bool) approval {
	approve := approveInBrowser(openBrowser)

	return func(ctx context.Context, out *output.Writer, asked *oauth.Agent) (*client.Agent, error) {
		if prompt.New(out).CanPrompt() {
			out.ForPerson().Info("Musher will show the agent's name, title and health to the members of your organization, " +
				"and keeps a copy of its whole spec file for them to read, where that is turned on. " +
				"To leave Musher out, press Ctrl-C and add --no-connect")
		}

		return approve(ctx, out, asked)
	}
}

// mayPass reports whether trouble is Musher's or the network's, and may be over at the
// next try. A refusal stays one until a person has done something.
func mayPass(err error) bool {
	for _, code := range []int{clierrors.ExitNetwork, clierrors.ExitTimeout, clierrors.ExitRateLimited} {
		if clierrors.ExitsWith(err, code) {
			return true
		}
	}

	var answer *client.HTTPStatusError

	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &answer) && answer.Status >= serverTrouble)
}

// start reports beside the harness until the answer is called, which says in one line
// what Musher does not know. In between all goes to the log.
func (c *connection) start(ctx context.Context) (finish func(out *output.Writer)) {
	if c == nil || !healthreport.TakesReportsOf(c.harness.Kind()) {
		return func(*output.Writer) {}
	}

	logger := observability.FromContext(ctx).With(slog.String("component", "agent-reporter"))
	say := func(line string) { logger.InfoContext(ctx, line) }
	reporting, stop := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)

		monitor, err := newAgentMonitor(say, c.harness)
		if err == nil {
			err = agenthealth.Run(withoutRequestLogs(reporting), monitor, c.send, say)
		}

		if err != nil {
			c.note(err)
			say("The reports ended: " + agenthealth.Describe(err))
		}
	}()

	return func(out *output.Writer) {
		stop()

		patience, enough := context.WithTimeout(context.WithoutCancel(ctx), endPatience)
		defer enough()

		select {
		case <-done:
		case <-patience.Done():
		}

		c.tell(out)
	}
}

func (c *connection) send(ctx context.Context, report *healthreport.AgentHealthReport) (*healthreport.AgentHealthReceipt, error) {
	if !c.checked {
		if err := c.check(ctx); err != nil {
			c.noteUnlessStopped(ctx, err)

			return nil, err
		}

		c.checked = true
	}

	receipt, err := c.reporter.send(ctx, report)
	c.noteUnlessStopped(ctx, err)

	return receipt, err
}

// noteUnlessStopped passes over what failed because it was given up.
func (c *connection) noteUnlessStopped(ctx context.Context, err error) {
	if ctx.Err() == nil {
		c.note(err)
	}
}

// note keeps what is wrong, and since when. Nil says that all is well.
func (c *connection) note(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err != nil && c.trouble == nil {
		c.since = time.Now()
	}

	c.trouble = err
}

func (c *connection) tell(out *output.Writer) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.trouble == nil {
		return
	}

	where := ""
	if file, err := paths.DefaultLogFile(); err == nil {
		where = ". The log is in " + wording.Printable(file)
	}

	out.Warning("Musher was not told how the agent was since %s: %s%s", c.since.Format(time.TimeOnly), agenthealth.Describe(c.trouble), where)
}
