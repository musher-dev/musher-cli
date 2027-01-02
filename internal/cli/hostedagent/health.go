package hostedagent

import (
	"context"
	"fmt"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/chatbridge"
	"github.com/musher-dev/musher-cli/internal/chatbridge/hermes"
	"github.com/musher-dev/musher-cli/internal/chatbridge/openclaw"
	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
	"github.com/musher-dev/musher-cli/internal/paths"
)

// readerOf reads the harness beside the bridge, or is nil for one of which Musher takes no
// reports.
func readerOf(name string) agenthealth.Harness {
	switch name {
	case hermes.Name:
		return agenthealth.NewHermes()
	case openclaw.Name:
		return agenthealth.NewOpenClaw()
	default:
		return nil
	}
}

// reportHealth tells Musher how the agent is until ctx ends. Chat does not depend on it:
// whatever goes wrong is said, and the bridge goes on.
func reportHealth(ctx context.Context, link *relay.Relay, driver chatbridge.Driver, name string, say func(line string)) {
	// A fault here would otherwise end the whole program, and chat with it.
	defer func() {
		if fault := recover(); fault != nil {
			say(fmt.Sprintf("Health reports: ended by a fault of this program, and chat goes on: %v", fault))
		}
	}()

	reader := readerOf(name)
	if reader == nil {
		return
	}

	options, err := healthOptions(say)
	if err != nil {
		say("Musher is not told how the agent is: " + agenthealth.Describe(err))

		return
	}

	options.Harness = agenthealth.Beside(reader, driver.Ready)

	about := func(line string) { say("Health reports: " + line) }
	if err := agenthealth.Run(ctx, agenthealth.NewMonitor(options), link.ReportHealth, about); err != nil {
		about("ended. " + agenthealth.Describe(err))
	}
}

func healthOptions(say func(line string)) (*agenthealth.Options, error) {
	file, err := paths.AgentReporterFile()
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	conditions, err := paths.AgentConditionsDir()
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	charter, err := paths.AgentCharterFile()
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	id, err := agenthealth.ReporterID(file)
	if err != nil {
		say("The id of this reporter cannot be kept, so it has another one after a restart: " + err.Error())
	}

	return &agenthealth.Options{
		ReporterID: id, Version: buildinfo.Version, ConditionsDir: conditions, CharterFile: charter,
	}, nil
}
