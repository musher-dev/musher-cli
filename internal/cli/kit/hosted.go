package kit

import (
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// HostedState says in a few words how a hosted agent is.
func HostedState(hosted *client.HostedAgent) string {
	state := wording.Phrase(hosted.Phase)

	switch {
	case hosted.Attention != nil:
		return state + ", needs a look"
	case hosted.Readiness != nil && hosted.Readiness.Status == client.HostedNotReady:
		return state + ", cannot answer"
	case hosted.StopReason != "":
		return state + " (" + wording.Phrase(hosted.StopReason) + ")"
	default:
		return state
	}
}
