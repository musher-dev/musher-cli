package agent

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// onMusher is where a desk came from that is no file's.
const onMusher = "Musher"

// allowance is how long Musher may still be asked before an agent starts. All that it is
// asked shares the one, and the time a person takes to approve is not in it.
type allowance struct{ left time.Duration }

func (a *allowance) ask(ctx context.Context, what func(ctx context.Context) error) (err error) {
	a.give(ctx, func(ctx context.Context) { err = what(ctx) })

	return err
}

// give is ask for what says itself how it went.
func (a *allowance) give(ctx context.Context, what func(ctx context.Context)) {
	ctx, stop := context.WithTimeout(ctx, a.left)
	defer stop()

	began := time.Now()
	defer func() { a.left -= time.Since(began) }()

	what(ctx)
}

// consult asks Musher what has to be known before the agent is told anything: whether the
// sign-in is the agent's, and which desk it staffs. notes are for the person, once the
// line that says what is started is out. Musher being away is only a note. An error is
// about a desk that Musher did name.
func (s *starter) consult(
	ctx context.Context, out *output.Writer, flags *runFlags, plan *runPlan,
) (conn *connection, notes []string, err error) {
	if flags.alone {
		return nil, nil, nil
	}

	asking := &allowance{left: s.patience}
	takesReports := healthreport.TakesReportsOf(plan.reader.Kind())
	conn, trouble := s.connect(ctx, out, plan.agent, asking)

	if conn == nil || !conn.checked {
		if conn != nil && takesReports {
			trouble += ". musher goes on trying while the agent runs"
		}

		notes = append(notes, withoutMusher(plan, trouble))
	} else {
		if trouble != "" {
			notes = append(notes, trouble)
		}

		var note string
		if note, err = settleDesk(ctx, asking, conn, plan); err != nil {
			return nil, nil, err
		}

		if note != "" {
			notes = append(notes, note)
		}
	}

	if conn != nil {
		conn.harness = plan.reader
	}

	if !takesReports {
		notes = append(notes, "Musher takes no reports of an agent on "+plan.Harness.Product+" yet, so it is not told how this one is")
	}

	return conn, notes, nil
}

// settleDesk makes the plan tell the agent of the desk it staffs on Musher, unless the
// person named a file for that desk.
func settleDesk(ctx context.Context, asking *allowance, conn *connection, plan *runPlan) (note string, err error) {
	var desks []client.HeldDesk

	err = asking.ask(ctx, func(ctx context.Context) (err error) {
		if err = conn.reporter.ready(ctx); err == nil {
			desks, err = conn.reporter.service.AgentsDesks(ctx)
		}

		return err //nolint:wrapcheck // the use case says what failed
	})

	switch {
	case err != nil:
		return withoutMusher(plan, agenthealth.Describe(err)), nil
	case len(desks) == 0:
		return "", nil
	case plan.staffs != nil:
		return compareDesks(plan, desks)
	case len(desks) > 1:
		return "", &clierrors.CLIError{
			Message: "The agent staffs more than one desk on Musher, " + handles(desks) + ", so " + notStarted,
			Hint:    "Name the one it is to work at with --desk, as a file, or let it leave the others with 'musher desk leave'",
			Code:    clierrors.ExitConflict,
		}
	}

	desk := &project.Desk{Slug: desks[0].Handle, Name: desks[0].Name, Purpose: desks[0].Purpose, Charter: desks[0].Charter}
	if problem := desk.Problem(); problem != "" {
		return "", &clierrors.CLIError{
			Message: "The agent cannot be told of the desk " + wording.Printable(desk.Slug) + " as Musher has it, so " + notStarted + ": " + problem,
			Hint:    "Change the desk on Musher, or name a file for it with --desk",
			Code:    clierrors.ExitInvalidSpec,
		}
	}

	return "", plan.tell(desk, onMusher)
}

// compareDesks holds the desk of a file to those the agent staffs on Musher. The file's is
// the one the agent is told of.
func compareDesks(plan *runPlan, desks []client.HeldDesk) (note string, err error) {
	same := slices.IndexFunc(desks, func(desk client.HeldDesk) bool { return desk.Handle == plan.staffs.Slug })
	if same < 0 {
		return "", &clierrors.CLIError{
			Message: "--desk names the desk " + wording.Printable(plan.staffs.Slug) + ", and on Musher the agent staffs " + handles(desks) + ", so " + notStarted,
			Hint:    "Leave out --desk to use the desk on Musher, or add --no-connect to use the file alone",
			Code:    clierrors.ExitConflict,
		}
	}

	// Only the words count: a file and Musher may break and space the lines differently.
	if slices.Equal(strings.Fields(desks[same].Charter), strings.Fields(plan.staffs.Charter)) {
		return "", nil
	}

	return "The desk's charter on Musher differs from the one in " + wording.Printable(plan.from) + ", which the agent is told", nil
}

// withoutMusher says what is missing when nobody can say which desk the agent staffs.
func withoutMusher(plan *runPlan, why string) string {
	missing := "If the agent staffs a desk on Musher, that desk's charter is missing, and it is told only its own"
	if plan.staffs != nil {
		missing = "The desk in " + wording.Printable(plan.from) + " was not compared with the one the agent staffs on Musher"
	}

	return strings.TrimRight(why, ".") + ". " + missing
}

func handles(desks []client.HeldDesk) string {
	named := make([]string, 0, len(desks))
	for i := range desks {
		named = append(named, wording.Printable(desks[i].Handle))
	}

	return strings.Join(named, " and ")
}
