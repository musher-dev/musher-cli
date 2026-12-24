package platform

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// ReplicaAPI reads and restarts single replicas.
type ReplicaAPI interface {
	ListReplicaRecords(ctx context.Context, orgID, deploymentID string, limit int, cursor string) (*client.Page[client.ReplicaRecord], error)
	GetReplica(ctx context.Context, replicaID string) (*client.ReplicaRecord, error)
	RestartReplica(ctx context.Context, replicaID, reason string) (*client.ReplicaRecord, error)
}

// ListReplicas lists the replicas of a deployment.
func (s *Service) ListReplicas(
	ctx context.Context, target *DeploymentTarget, input PageInput,
) (*client.Page[client.ReplicaRecord], error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.ReplicaRecord], error) {
			return s.api.ListReplicaRecords(ctx, organization.ID, target.ID(), limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the replicas of "+target.Name(), err)
	}

	return page, nil
}

// GetReplica reads a replica by its ID. Replicas have no names.
func (s *Service) GetReplica(ctx context.Context, replicaID string) (*client.ReplicaRecord, error) {
	const hint = "See their IDs with 'musher replica list --deployment <name>'"

	if !IsID(replicaID) {
		return nil, &clierrors.CLIError{
			Message: replicaID + " is not the ID of a replica", Hint: hint, Code: clierrors.ExitUsage,
		}
	}

	replica, err := s.api.GetReplica(ctx, replicaID)

	switch {
	case err == nil:
		return replica, nil
	case IsNotFound(err):
		return nil, &clierrors.CLIError{Message: "No replica with the ID " + replicaID, Hint: hint, Code: clierrors.ExitNotFound}
	default:
		return nil, Failure("Could not read the replica", err)
	}
}

// RestartReplica replaces one replica with a new one, and waits for that.
func (s *Service) RestartReplica(
	ctx context.Context, replicaID string, input ChangeInput, events RolloutEvents,
) (*DeploymentChange, error) {
	replica, err := s.GetReplica(ctx, replicaID)
	if err != nil {
		return nil, err
	}

	if replica.DeploymentID == "" {
		return nil, &clierrors.CLIError{
			Message: "The replica " + replicaID + " has ended, so there is nothing to restart",
			Hint:    "See the ones that run with 'musher replica list --deployment <name>'",
			Code:    clierrors.ExitConflict,
		}
	}

	target, err := s.FindDeployment(ctx, replica.DeploymentID)
	if err != nil {
		return nil, err
	}

	if _, err := s.api.RestartReplica(ctx, replica.ID, reasonOr(input.Reason)); err != nil {
		return nil, Failure("Could not restart the replica", err)
	}

	wanted := &replacement{old: map[string]bool{replica.ID: true}, nodes: []string{replica.Node}}

	return s.finish(ctx, target, wanted, input, events)
}
