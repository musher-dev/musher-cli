package client

import (
	"context"
	"net/http"
)

// Stable route templates for the replica operations.
const (
	routeReplicas       = "/v1/replicas"
	routeReplica        = "/v1/replicas/{id}"
	routeReplicaRestart = "/v1/replicas/{id}:restart"
)

// ReplicaRecord is one replica as its own routes show it. Replica is the same
// thing seen as a slot of a rollout.
type ReplicaRecord struct {
	ID   string `json:"id"`
	Node string `json:"node"`
	// DeploymentID is empty for a replica that ended.
	DeploymentID string `json:"deploymentId"`
	// State is BINDING, PROVISIONING, RUNNING, TERMINATING, TERMINATED or FAILED.
	State string `json:"state"`
	// Standing is READY, PROGRESSING, UNREADY or FAILED.
	Standing          string  `json:"standing"`
	StandingReason    string  `json:"standingReason"`
	StandingMessage   string  `json:"standingMessage"`
	RestartCount      *int    `json:"restartCount"`
	ComponentVersion  int     `json:"componentVersion"`
	LastExitCode      *int    `json:"lastExitCode"`
	LastFailureReason string  `json:"lastFailureReason"`
	LastFailureAt     APITime `json:"lastFailureAt"`
	CreatedAt         APITime `json:"createdAt"`
}

// ListReplicaRecords returns one page of the replicas of a deployment.
func (c *Client) ListReplicaRecords(
	ctx context.Context, orgID, deploymentID string, limit int, cursor string,
) (*Page[ReplicaRecord], error) {
	query := pageQuery(limit, cursor)
	query.Set("organization_id", orgID)
	query.Set("deployment_id", deploymentID)

	page, _, err := do[Page[ReplicaRecord]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "replicas"},
		query:  query,
		op:     routeReplicas,
	})

	return page, err
}

// GetReplica reads one replica.
func (c *Client) GetReplica(ctx context.Context, replicaID string) (*ReplicaRecord, error) {
	replica, _, err := do[ReplicaRecord](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "replicas", replicaID},
		op:     routeReplica,
	})

	return replica, err
}

// RestartReplica replaces one replica with a new one, which has an ID of its own.
// The answer is the replica that is replaced.
func (c *Client) RestartReplica(ctx context.Context, replicaID, reason string) (*ReplicaRecord, error) {
	replica, _, err := do[ReplicaRecord](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "replicas", replicaID + ":restart"},
		body:   deploymentActionInput{Reason: reason},
		op:     routeReplicaRestart,
	})

	return replica, err
}
