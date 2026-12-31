package harness

import (
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/briefing"
	"github.com/musher-dev/musher-cli/internal/project"
)

// effects accounts for every field of an agent document. A field with a reason changes
// nothing when musher starts the agent, and the reason says why. One without is used on
// every harness, or is the harness's to account for, as a model is. An entry covers
// the fields below it, unless one of those has its own.
//
// fields_test.go holds the list to the specification, so that a field of a later version
// cannot be passed over in silence.
var effects = map[string]string{ //nolint:gosec // G101: it names the fields of credentials and holds none
	"specVersion":   "",
	"kind":          "",
	"metadata.slug": "",

	"spec.profile":        "",
	"spec.profile.avatar": "No picture is shown where the agent runs",
	"spec.charter":        "",
	"spec.placement":      "",
	"spec.actsAs":         "It is a request, which the agent's sponsor or an admin answers in Musher. Until then it acts as itself",

	"spec.accounts":    "musher signs the agent in to no other system",
	"spec.access":      "It is a request. The credentials the agent has decide what it can reach",
	"spec.credentials": "musher fills no slot. The agent has the credentials of the environment it is started in",
	"spec.allowances":  "It is a request, which Musher decides",

	"spec.channels":           "",
	"spec.channels.*.address": "musher connects no channel",
	"spec.channels.*.account": "musher connects no channel",
	"spec.channels.*.mode":    "musher connects no channel",
	"spec.channels.*.admits":  "musher connects no channel, so it holds nobody back from one either",
	"spec.surfaces":           "musher opens no surface for people to watch",

	"spec.parts.harness.name":         "",
	"spec.parts.harness.componentRef": "It names what Musher would host, and this runs what is installed here",
	"spec.parts.harness.revision":     "It names what Musher would host, and this runs what is installed here",
	"spec.parts.memory":               "The harness keeps its own memory, and musher adds none",
	"spec.parts.tools":                "The harness has its own tools, and musher adds none",
	"spec.parts.computer":             "The agent runs on this computer",

	"spec.parts.model": "",

	"spec.runsOn": "The agent runs here",
}

const (
	fieldHarness      = "spec.parts.harness.name"
	fieldProtocol     = "spec.parts.model.protocol"
	fieldCapabilities = "spec.parts.model.capabilities"
	fieldPreferred    = "spec.parts.model.preferred"
	fieldExpertise    = "spec.profile.expertise"
	fieldTitle        = "spec.profile.title"
)

// noEffect lists the fields an agent's document states that change nothing: those of
// effects, those the agent is told something better than, and the ones the harness that was
// chosen gives its own reason for.
func noEffect(chosen Harness, agent *project.Agent, brief *briefing.Briefing, own map[string]string) []Field {
	reasons := map[string]string{}
	passed := passedOver(brief)

	if agent.Harness != "" && named(agent.Harness) != chosen {
		reasons[fieldHarness] = "--harness names another"
	}

	for _, field := range agent.Fields {
		entry := effectOf(field)
		if reason := own[field]; reason != "" {
			reasons[field] = reason
		} else if reason = passed[field]; reason != "" {
			reasons[field] = reason
		} else if effects[entry] != "" {
			reasons[entry] = effects[entry]
		}
	}

	found := make([]Field, 0, len(reasons))
	for name, reason := range reasons {
		found = append(found, Field{Name: name, Reason: reason})
	}

	slices.SortFunc(found, func(a, b Field) int { return strings.Compare(a.Name, b.Name) })

	return found
}

// passedOver are the fields about the agent's role that it is told something else than.
func passedOver(brief *briefing.Briefing) map[string]string {
	title, expertise := brief.Role()

	switch {
	case expertise != "":
		return map[string]string{fieldTitle: "The agent is told its expertise instead"}
	case title != brief.Agent.Profile.Title || brief.Agent.Profile.Expertise != "":
		const reason = "The agent is told the title of its position at the desk instead"

		return map[string]string{fieldTitle: reason, fieldExpertise: reason}
	default:
		return nil
	}
}

// effectOf is the entry of effects that covers a field, or "".
func effectOf(field string) string {
	for entry := field; entry != ""; entry = entry[:max(strings.LastIndexByte(entry, '.'), 0)] {
		if _, listed := effects[entry]; listed {
			return entry
		}
	}

	return ""
}
