package agenthealth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// mostContribution is the largest file that is read.
const mostContribution = 16 << 10

// The words a report may hold. What another program wrote is never passed on
// unless it is one of these.
var (
	knownTypes = []string{
		client.HarnessReady, client.HarnessSignedIn, client.WithinUsageLimit,
		client.MachineHealthy, client.ChannelConnected, client.WorkBackedUp,
	}
	knownReasons = []string{
		client.ReasonNotInstalled, client.ReasonNotAnswering, client.ReasonSignedOut, client.ReasonSignInExpired,
		client.ReasonLimitReached, client.ReasonDiskLow, client.ReasonMemoryLow, client.ReasonDisconnected,
		client.ReasonOverdue,
	}
	// byWeight has the statuses in the order in which one outweighs another.
	byWeight = []string{client.ConditionFalse, client.ConditionTrue, client.ConditionUnknown}
)

// contribution is what a file in the conditions directory holds.
type contribution struct {
	Conditions []struct {
		Type     string    `json:"type"`
		Status   string    `json:"status"`
		Reason   string    `json:"reason"`
		Since    time.Time `json:"since"`
		ResetsAt time.Time `json:"resetsAt"`
	} `json:"conditions"`
	ValidUntil time.Time `json:"validUntil"`
}

// readContributions reads what other programs of this user say about the agent. A
// file that is out of date, too large, not a plain file or not readable counts for
// nothing, as does a word that is not known.
func readContributions(dir string, now time.Time) []client.AgentCondition {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var found []client.AgentCondition

	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}

		written, ok := readContribution(filepath.Join(dir, entry.Name()))
		if !ok || !written.ValidUntil.After(now) {
			continue
		}

		for _, said := range written.Conditions {
			condition := client.AgentCondition{
				Type: said.Type, Status: said.Status, Since: wireTime(said.Since), ResetsAt: wireTime(said.ResetsAt),
			}

			if !slices.Contains(knownTypes, said.Type) || !slices.Contains(byWeight, said.Status) || condition.Since.IsZero() {
				continue
			}

			if said.Status == client.ConditionFalse && slices.Contains(knownReasons, said.Reason) {
				condition.Reason = &said.Reason
			}

			found = append(found, condition)
		}
	}

	return found
}

func readContribution(path string) (contribution, bool) {
	// Looked at before it is opened: opening a pipe would wait for a writer.
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > mostContribution || !isOwn(info) {
		return contribution{}, false
	}

	data, err := safeio.ReadFile(path)
	if err != nil {
		return contribution{}, false
	}

	var written contribution
	if json.Unmarshal(data, &written) != nil {
		return contribution{}, false
	}

	return written, true
}

// mergeConditions keeps one condition of each type: the false one, or else the true
// one. Of two that say the same the first is kept, so this CLI's own comes before
// what a file says.
func mergeConditions(own, contributed []client.AgentCondition) []client.AgentCondition {
	merged := make([]client.AgentCondition, 0, len(knownTypes))

	for _, about := range knownTypes {
		var kept *client.AgentCondition

		for _, each := range slices.Concat(own, contributed) {
			if each.Type == about && (kept == nil || weight(each.Status) < weight(kept.Status)) {
				kept = &each
			}
		}

		if kept != nil {
			merged = append(merged, *kept)
		}
	}

	return merged
}

func weight(status string) int { return slices.Index(byWeight, status) }
