package kit

import (
	"fmt"
	"strings"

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

// Micros is how many millionths a dollar has. Amounts of Musher credit are counted in them.
const Micros = 1_000_000

// Dollars is an amount in millionths of a dollar as people read it. A part of a cent is
// not shown as nothing.
func Dollars(amount int64) string {
	if amount > 0 && amount < Micros/100 {
		return "less than $0.01"
	}

	return fmt.Sprintf("$%.2f", float64(amount)/Micros)
}

// HostedCost is one part of what a hosted agent cost, in its unit.
func HostedCost(part client.HostedAgentCostPart) string {
	if part.Unit == "usd" || part.Unit == "credit" {
		return Dollars(part.AmountMicros)
	}

	return fmt.Sprintf("%.2f %s", float64(part.AmountMicros)/Micros, strings.ToUpper(part.Unit))
}
