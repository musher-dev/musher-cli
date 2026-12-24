package main

import (
	"context"
	"strconv"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

func newReplicaCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "replica",
		Short: "See and restart single copies of an app",
		Long: `List, get and restart replicas.

A replica is one running copy of a part of your app. It has an ID and no name, and
a restarted one comes back with a new ID.`,
		Args: groupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newReplicaListCmd(), newReplicaGetCmd(), newReplicaRestartCmd())

	return cmd
}

func newReplicaListCmd() *cobra.Command {
	return newListCmd(&listSpec[client.ReplicaRecord]{
		Use:          "list",
		Short:        "List a deployment's replicas",
		Example:      `  musher replica list --deployment api`,
		Operations:   also(findsDeployment, "list_replicas"),
		OfDeployment: true,
		OnDeployment: true,
		Things:       "replicas",
		Empty:        "No replicas. See why with 'musher deployment status'.",
		Columns: []column[client.ReplicaRecord]{
			{Title: "ID", Value: func(r *client.ReplicaRecord) string { return r.ID }},
			{Title: "NODE", Value: func(r *client.ReplicaRecord) string { return r.Node }},
			{Title: "STATE", Value: func(r *client.ReplicaRecord) string { return r.State }},
			{Title: "HEALTH", Value: func(r *client.ReplicaRecord) string { return r.Standing }},
			{Title: "RESTARTS", Value: func(r *client.ReplicaRecord) string { return numberText(r.RestartCount) }},
			{Title: "AGE", Value: func(r *client.ReplicaRecord) string { return relativeAge(r.CreatedAt.Time, time.Now()) }},
		},
		Fetch: func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[client.ReplicaRecord], error) {
			return c.ListReplicas(ctx, c.Target, page)
		},
	})
}

func numberText(value *int) string {
	if value == nil {
		return ""
	}

	return strconv.Itoa(*value)
}

func newReplicaGetCmd() *cobra.Command {
	return newGetCmd(&getSpec[*client.ReplicaRecord]{
		Use:        "get <replica>",
		Short:      "Get the state of one replica, and why it last failed",
		Example:    `  musher replica get 0192f3a4-5b6c-7d8e-9fa0-b1c2d3e4f5a6`,
		Operations: []string{"get_replica"},
		Fetch: func(ctx context.Context, c *call) (*client.ReplicaRecord, error) {
			return c.GetReplica(ctx, c.Name)
		},
		Text: func(out *output.Writer, replica *client.ReplicaRecord) {
			writeFields(out, [][2]string{
				{"ID", replica.ID},
				{"Node", replica.Node},
				{"Deployment", replica.DeploymentID},
				{"State", replica.State},
				{"Health", replica.Standing},
				{"Because", replica.StandingMessage},
				{"Restarts", numberText(replica.RestartCount)},
				{"Last failure", wordOf(replica.LastFailureReason)},
				{"Exit code", numberText(replica.LastExitCode)},
				{"Failed", formatTimestamp(replica.LastFailureAt.Time)},
				{"Created", formatTimestamp(replica.CreatedAt.Time)},
			})
		},
	})
}

func newReplicaRestartCmd() *cobra.Command {
	reason := ""

	return newActionCmd(&actionSpec[*platform.DeploymentChange]{
		Use:   "restart <replica>",
		Short: "Replace one replica with a new one",
		Long: `Replace one replica with a new one of the same release, which gets a new ID. The
rest of the app keeps running. To restart all of it, use 'musher deployment
restart'.` + waitsHelp,
		Example:    `  musher replica restart 0192f3a4-5b6c-7d8e-9fa0-b1c2d3e4f5a6`,
		Operations: also(followsRollout, "get_replica", "restart_replica"),
		Rolls:      true,
		Flags:      func(set *pflag.FlagSet) { addReasonFlag(set, &reason) },
		Run: func(ctx context.Context, c *call) (*platform.DeploymentChange, error) {
			return c.RestartReplica(ctx, c.Name, changeInput(c, reason), narrate(c, "Restarting a replica of"))
		},
		Text: changed("Restarted a replica of"),
	})
}
