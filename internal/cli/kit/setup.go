package kit

import (
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// SetupStep says what a person does for a step of an agent's setup, and how it stands. The
// words in it that are the spec's own are safe to print.
func SetupStep(step *client.AgentSetupStep) (what, standing string) {
	subject := wording.OneLine(step.Subject)

	switch step.Kind {
	case client.SetupActsAsRequest:
		what = "Approve or refuse its request to act for its sponsor"
	case client.SetupCredential:
		what = "Give it " + subject
	case client.SetupChannel:
		what = "Connect " + subject
	default:
		what = subject
	}

	if step.Purpose != nil {
		what += ": " + wording.OneLine(*step.Purpose)
	}

	switch step.Status {
	case client.SetupToDo:
		return what, "to do"
	case client.SetupDone:
		return what, "done"
	case client.SetupNotWorking:
		return what, "the one it has does not work"
	case client.SetupNotKnown:
		if step.Kind == client.SetupCredential {
			return what, "Musher can't tell whether it has it"
		}

		return what, "not known"
	default:
		return what, wording.Phrase(step.Status)
	}
}
