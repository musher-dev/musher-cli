package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"path/filepath"
	"strconv"
	"time"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/observability"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// specPause is the least time between two tries to send a spec beside the reports.
const specPause = time.Minute

// specToSend is the spec of an agent, on its way to Musher.
type specToSend struct {
	spec *platform.AgentSpec
	// file is the spec as a person is told of it, and slug the agent it is about.
	file, slug string
	// isElsewhere says that Musher keeps the spec by itself, and takes no file for it.
	isElsewhere bool

	// waiting says that a later try may do better, but none before notBefore.
	waiting   bool
	notBefore time.Time
	// said is the last trouble a person was told of, without what changes from try to try.
	said string
}

// newSpecToSend takes the text that was checked, not what the file holds by now. acting is
// the agent that sends it, and nil in a dry run.
func newSpecToSend(agent *project.Agent, file string, acting *client.Agent) *specToSend {
	text := agent.Document.Text()
	digest := sha256.Sum256([]byte(text))

	spec := &platform.AgentSpec{
		Text:      text,
		SHA256:    hex.EncodeToString(digest[:]),
		Expertise: agent.Expertise != "",
		Place: func(pointer string) string {
			place := agent.Document.Position(pointer)

			return wording.Printable(file) + ":" + strconv.Itoa(place.Line) + ":" + strconv.Itoa(place.Column)
		},
	}

	if acting != nil {
		spec.AgentID = acting.ID
	}

	return &specToSend{spec: spec, file: wording.Printable(file), slug: agent.Slug}
}

// send sends the spec if Musher does not have it. It answers a line for the person: that it
// was sent, or that Musher keeps another one now, or why not. Neither is there when nothing
// had to be sent.
func (s *specToSend) send(ctx context.Context, reporter *agentReporter) (news string, trouble *clierrors.CLIError) {
	s.waiting = false

	var sent *client.AgentSpecSent

	err := reporter.ready(ctx)
	if err == nil {
		sent, err = reporter.service.SendAgentSpec(ctx, s.spec)
	}

	switch {
	case err == nil && !sent.IsNew:
		return "", nil
	case err == nil:
		return "Sent the spec, revision " + strconv.Itoa(sent.Revision), nil
	case errors.Is(err, platform.ErrSpecKeptInMusher):
		s.isElsewhere = true

		return "This agent's spec is kept in Musher now, so Musher kept nothing of " + s.file + ". " +
			"The agent here still runs with that file. To start it from the spec in Musher, run 'musher agent run " + s.slug + " --from-musher'", nil
	// Somebody may have signed in again by the next report.
	case mayPass(err) || clierrors.ExitsWith(err, clierrors.ExitAuth):
		s.waiting = true
		s.notBefore = time.Now().Add(max(specPause, waitOf(err)))
	}

	observability.FromContext(ctx).InfoContext(ctx, "the spec was not sent", slog.String("error", err.Error()))

	if !clierrors.As(err, &trouble) {
		trouble = clierrors.New(clierrors.ExitGeneral, "The spec was not sent")
	}

	return "", trouble
}

// waitOf is how long Musher asked to be left alone, or 0.
func waitOf(err error) time.Duration {
	var statusErr *client.HTTPStatusError
	if errors.As(err, &statusErr) {
		return statusErr.RetryAfter
	}

	return 0
}

// first sends the spec before the first report. The reports go out whatever comes of it, and
// trouble that may pass is theirs to tell of: a later try says it if it is only the spec's.
// The only report has no later try.
func (s *specToSend) first(ctx context.Context, reporter *agentReporter, out *output.Writer, isOnly bool) {
	news, trouble := s.within(ctx, &allowance{left: checkPatience}, reporter)
	if trouble != nil && s.waiting && !isOnly {
		return
	}

	s.tell(ctx, out, news, trouble, "")
}

func (s *specToSend) within(
	ctx context.Context, asking *allowance, reporter *agentReporter,
) (news string, trouble *clierrors.CLIError) {
	asking.give(ctx, func(ctx context.Context) { news, trouble = s.send(ctx, reporter) })

	return news, trouble
}

// tell says how sending went. next is what comes of trouble that may pass.
func (s *specToSend) tell(ctx context.Context, out *output.Writer, news string, trouble *clierrors.CLIError, next string) {
	// What failed because it was given up says nothing.
	switch {
	case ctx.Err() != nil:
	case trouble != nil && s.waiting:
		out.Warning("%s", whyNot(trouble)+next)
	case trouble != nil:
		out.Warning("%s", whyNot(trouble))
	case s.isElsewhere:
		out.Info("%s", news)
	case news != "":
		out.Success("%s", news)
	}
}

// after sends reports as the reporter does. Once Musher took one, it can be reached, and a
// spec that is still waiting has its next try. The same trouble is not said again.
func (s *specToSend) after(reporter *agentReporter, say func(line string)) agenthealth.Send {
	return func(ctx context.Context, report *healthreport.AgentHealthReport) (*healthreport.AgentHealthReceipt, error) {
		receipt, err := reporter.send(ctx, report)
		if err != nil || !s.waiting || time.Now().Before(s.notBefore) {
			return receipt, err
		}

		news, trouble := s.within(ctx, &allowance{left: checkPatience}, reporter)

		switch {
		case ctx.Err() != nil:
		case news != "":
			say(news)
		case trouble != nil && trouble.Message != s.said:
			say(whyNot(trouble))
			s.said = trouble.Message
		}

		return receipt, err
	}
}

// whyNot is what the use case says, without the request that failed: whose words an answer
// holds is not known here.
func whyNot(trouble *clierrors.CLIError) string {
	if trouble.Hint == "" {
		return trouble.Message
	}

	return trouble.Message + ". " + trouble.Hint
}

// sendSpec sends the spec of an agent that is about to start, in what is left of the time
// that Musher may be asked. Nothing that goes wrong keeps the agent from starting.
func (c *connection) sendSpec(ctx context.Context, out *output.Writer, plan *runPlan) {
	// Musher has the spec that it gave.
	if c == nil || !c.checked || plan.Revision > 0 {
		return
	}

	sending := newSpecToSend(plan.agent, plan.File, c.acting)
	sending.spec.Before = func() {
		if !firstTold(ctx, plan.agent.Slug) || c.approved {
			return
		}

		out.Info("Sending the whole file %s to Musher, which keeps a copy for the members of your organization to read. "+
			"With --no-connect nothing is sent", wording.Printable(plan.File))
	}

	news, trouble := sending.within(ctx, c.asking, c.reporter)
	sending.tell(ctx, out, news, trouble, ". The next start sends it")
}

// firstTold reports whether nobody on this machine was told yet that this agent's spec is
// sent, and keeps that they are now. Where that cannot be kept, they are told each time.
func firstTold(ctx context.Context, slug string) bool {
	dir, err := paths.AgentSpecsToldDir()
	if err != nil {
		return true
	}

	about := sha256.Sum256([]byte(config.FromContext(ctx).APIURL() + "\n" + slug))
	file := filepath.Join(dir, hex.EncodeToString(about[:]))

	if _, err = safeio.ReadFile(file); err == nil {
		return false
	}

	if err = safeio.MkdirAll(dir, 0o700); err == nil {
		err = safeio.WriteFileAtomic(file, nil, 0o600)
	}

	if err != nil {
		observability.FromContext(ctx).InfoContext(ctx, "could not keep that a person was told of the spec", slog.String("error", err.Error()))
	}

	return true
}
