// Package agenthealth reads how the agent on this machine is and reports it, for
// `musher agent report` (docs/decisions/0003).
//
// It reads and never acts: it starts, stops and changes nothing of the agent's. A
// report holds versions, times, counts and words from closed sets, so nothing that
// a person or an agent wrote can be in one. What cannot be read is UNKNOWN.
//
// It cannot call the platform by itself. Run is given the one call it makes.
package agenthealth

import (
	"context"
	"os"
	"regexp"
	"runtime"
	"slices"
	"time"

	"github.com/musher-dev/musher-cli/internal/computer"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// standingLasts is how long the harness's version and sign-in are used before they
// are read again, while they are good. What is not good is read at every report, so
// that the end of a problem shows at once.
const standingLasts = 15 * time.Minute

// mostConversations is the most a report counts in one state.
const mostConversations = 1000

// Reading is what was found of one condition: a status, and why it is false.
type Reading struct {
	Status string
	Reason string
}

var (
	unknown = Reading{Status: healthreport.ConditionUnknown}
	good    = Reading{Status: healthreport.ConditionTrue}
)

func bad(reason string) Reading {
	return Reading{Status: healthreport.ConditionFalse, Reason: reason}
}

// Options say who reports, and where to look.
type Options struct {
	// ReporterID is the random id of this machine's reporter.
	ReporterID string
	// Version is the CLI's.
	Version string
	Harness Harness
	// ConditionsDir is where other programs leave what they know about the agent.
	ConditionsDir string
	// CharterFile is where `musher agent run` notes whether the agent was told its
	// charter, or "" for a report that says nothing of it.
	CharterFile string
}

// Monitor reads how the agent is, again and again, and remembers since when each
// thing has been so.
type Monitor struct {
	reporter      healthreport.AgentReporter
	harness       Harness
	machine       func() Reading
	usage         func() computer.Usage
	conditionsDir string
	charterFile   string

	standing       Standing
	standingReadAt time.Time
	changes        changes
}

// NewMonitor starts a reporter's reading. Its start is now.
func NewMonitor(options *Options) *Monitor {
	return &Monitor{
		reporter: healthreport.AgentReporter{
			ReporterID:      options.ReporterID,
			StartedAt:       wireTime(time.Now()),
			Version:         reporterVersion(options.Version),
			OperatingSystem: operatingSystem(runtime.GOOS),
		},
		harness:       options.Harness,
		machine:       newMachine(placesInUse()).read,
		usage:         computer.NewMeter(".").Read,
		conditionsDir: options.ConditionsDir,
		charterFile:   options.CharterFile,
		changes:       changes{},
	}
}

// Read reads everything and puts the report together.
func (m *Monitor) Read(ctx context.Context) *healthreport.AgentHealthReport {
	standing := m.readStanding(ctx)

	conversations := Conversations{}
	if standing.Ready.Status != healthreport.ConditionFalse {
		conversations = m.harness.Conversations(ctx)
	}

	machine := m.machine()
	now := time.Now()

	own := []healthreport.AgentCondition{
		m.condition(healthreport.HarnessReady, standing.Ready, now),
		m.condition(healthreport.HarnessSignedIn, standing.SignedIn, now),
		m.condition(healthreport.MachineHealthy, machine, now),
	}

	report := &healthreport.AgentHealthReport{
		Reporter: m.reporter,
		Harness: healthreport.AgentHarness{
			Kind:            m.harness.Kind(),
			SignInExpiresAt: wireTime(standing.SignInExpiresAt),
		},
		Working:    m.working(conversations, now),
		Conditions: mergeConditions(own, readContributions(m.conditionsDir, now)),
		Computer:   computerOf(ctx, m.usage()),
		Charter:    readCharter(m.charterFile),
		ObservedAt: wireTime(now),
	}

	if isVersion(standing.Version) {
		report.Harness.Version = &standing.Version
	}

	return report
}

// readStanding answers what is known of the harness's version and sign-in, reading
// them again when that is old, not good, or was to end by now.
func (m *Monitor) readStanding(ctx context.Context) Standing {
	now := time.Now()
	ends := m.standing.SignInExpiresAt

	if m.standing.isGood() && now.Sub(m.standingReadAt) < standingLasts && (ends.IsZero() || now.Before(ends)) {
		return m.standing
	}

	m.standing, m.standingReadAt = m.harness.Standing(ctx), now

	return m.standing
}

func (m *Monitor) condition(about string, reading Reading, now time.Time) healthreport.AgentCondition {
	condition := healthreport.AgentCondition{
		Type:   about,
		Status: reading.Status,
		Since:  wireTime(m.changes.since(about, reading.Status, now)),
	}

	if reading.Reason != "" {
		condition.Reason = &reading.Reason
	}

	return condition
}

// working takes the conversations together: one that waits for a person says more
// than one that works. Since when is not known of what could not be read.
func (m *Monitor) working(conversations Conversations, now time.Time) healthreport.AgentWorking {
	state := healthreport.AgentIdle

	switch {
	case !conversations.Known:
		state = healthreport.AgentUnknown
	case conversations.Waiting > 0:
		state = healthreport.AgentWaits
	case conversations.Working > 0:
		state = healthreport.AgentWorks
	}

	since := m.changes.since("working", state, now)
	if state == healthreport.AgentUnknown {
		return healthreport.AgentWorking{State: state}
	}

	return healthreport.AgentWorking{
		State:                state,
		Since:                wireTime(since),
		ConversationsWorking: min(conversations.Working, mostConversations),
		ConversationsWaiting: min(conversations.Waiting, mostConversations),
		ConversationsIdle:    min(conversations.Idle, mostConversations),
	}
}

// changes remembers what each thing last read as, and since when.
type changes map[string]change

type change struct {
	value string
	since time.Time
}

// since tells since when a thing has read as value, which it does now.
func (c changes) since(thing, value string, now time.Time) time.Time {
	if last, known := c[thing]; known && last.value == value {
		return last.since
	}

	c[thing] = change{value: value, since: now}

	return now
}

// wireTime is a time as a report holds it. One that no clock would show is left
// out: the platform would refuse the whole report for it.
func wireTime(at time.Time) healthreport.APITime {
	utc := at.UTC().Truncate(time.Millisecond)
	if utc.Year() < 2000 || utc.Year() > 9999 {
		return healthreport.APITime{}
	}

	return healthreport.APITime{Time: utc}
}

// versionShape is what the platform takes for a version. Having no spaces, it is
// never a sentence.
var versionShape = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,49}$`)

func isVersion(text string) bool { return versionShape.MatchString(text) }

// reporterVersion is this CLI's version, which every report must have.
func reporterVersion(version string) string {
	if isVersion(version) {
		return version
	}

	return "unknown"
}

// operatingSystem names a system that musher is released for.
func operatingSystem(goos string) string {
	switch goos {
	case "darwin":
		return healthreport.SystemMacOS
	case "windows":
		return healthreport.SystemWindows
	default:
		return healthreport.SystemLinux
	}
}

// placesInUse are directories on the disks that the agent is likely to fill: its
// home, where this reporter was started, and where temporary files go.
func placesInUse() []string {
	places := []string{os.TempDir()}

	for _, find := range []func() (string, error){os.UserHomeDir, os.Getwd} {
		if place, err := find(); err == nil && !slices.Contains(places, place) {
			places = append(places, place)
		}
	}

	return places
}
