package platform

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/client/stream"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// LogAPI reads a deployment's logs.
type LogAPI interface {
	ListLogEntries(ctx context.Context, deploymentID, logStream string, limit int) (*client.Page[client.LogEntry], error)
	DeploymentLogs(deploymentID string) (stream.Minter, stream.Opener)
}

// LogQuery selects log lines.
//
// Replica and Severity are matched here and not by the server: the tail route's
// filters are not part of the published contract, and a filter that is silently
// ignored is worse than one that is plainly local.
type LogQuery struct {
	// Stream is RUNTIME, BUILD or SYSTEM, in any case. Empty is RUNTIME.
	Stream string
	// Replica keeps the lines of one replica.
	Replica string
	// Severity keeps the lines at or above it.
	Severity string
}

func (q *LogQuery) stream() string {
	if name := strings.ToUpper(strings.TrimSpace(q.Stream)); name != "" {
		return name
	}

	return client.LogStreamRuntime
}

func (q *LogQuery) matches(entry *client.LogEntry) bool {
	if replica := strings.TrimSpace(q.Replica); replica != "" && !strings.EqualFold(entry.ReplicaID, replica) {
		return false
	}

	wanted := strings.TrimSpace(q.Severity)

	return wanted == "" || client.LogSeverityRank(entry.Severity) >= client.LogSeverityRank(strings.ToUpper(wanted))
}

// RecentLogs returns those of the last tail lines that match, oldest first.
func (s *Service) RecentLogs(
	ctx context.Context, deploymentID string, query LogQuery, tail int,
) ([]client.LogEntry, error) {
	page, err := s.api.ListLogEntries(ctx, deploymentID, query.stream(), tail)
	if err != nil {
		return nil, Failure("Could not read the logs", err)
	}

	entries := make([]client.LogEntry, 0, len(page.Data))

	// The route returns newest first, and a log reads forwards.
	for index := range slices.Backward(page.Data) {
		if query.matches(&page.Data[index]) {
			entries = append(entries, page.Data[index])
		}
	}

	return entries, nil
}

// TailLogs gives sink each new line that matches until ctx ends, which is not an
// error: a tail has no end of its own.
func (s *Service) TailLogs(
	ctx context.Context, deploymentID string, query LogQuery, sink func(*client.LogEntry),
) error {
	minter, opener := s.api.DeploymentLogs(deploymentID)

	err := stream.Follow(ctx, minter, opener, stream.Options{Query: url.Values{"stream": {query.stream()}}},
		func(event stream.Event) error {
			var entry client.LogEntry

			// A line this client cannot parse is one line lost, not a reason to
			// drop the tail.
			if json.Unmarshal(event.Data, &entry) == nil && query.matches(&entry) {
				sink(&entry)
			}

			return nil
		})

	if err != nil && ctx.Err() == nil {
		return clierrors.Wrap(clierrors.ExitNetwork, "Log stream ended unexpectedly", err)
	}

	return nil
}
