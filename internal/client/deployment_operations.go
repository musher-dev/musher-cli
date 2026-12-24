package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Stable route templates for operating a running deployment.
const (
	routeDeploymentReleases   = "/v1/deployments/{id}/releases"
	routeDeploymentMetrics    = "/v1/deployments/{id}/metrics"
	routeDeploymentCreds      = "/v1/deployments/{id}/credentials"
	routeDeploymentCredReveal = "/v1/deployments/{id}/credentials/{key}:reveal"
	routeDeploymentCredRotate = "/v1/deployments/{id}:rotateCredential"
	routeDeploymentIdleStop   = "/v1/deployments/{id}/idle-stop"
	routeDeploymentIdleSet    = "/v1/deployments/{id}:setIdleStop"
	routeDeploymentParameters = "/v1/deployments/{id}:editParameters"
)

// The states of the git sources a deployment is built from.
const (
	SourcesResolving = "RESOLVING"
	SourcesFailed    = "FAILED"
)

// ActivityReleaseApplied is the timeline entry of a new release. Its payload
// says which nodes the release rolls.
const ActivityReleaseApplied = "deployment.release_applied"

// ReleaseRolledBack is the status of a release that was rolled back.
const ReleaseRolledBack = "rolled_back"

// Release is one version of a deployment that was put in force.
type Release struct {
	ID string `json:"id"`
	// Generation numbers the releases of a deployment from 1.
	Generation         int  `json:"generation"`
	IsCurrent          bool `json:"isCurrent"`
	IsRollbackEligible bool `json:"isRollbackEligible"`
	// Status is applied, superseded or rolled_back.
	Status string `json:"status"`
	// TriggerKind is what made it: initial, redeploy, spec_update, config_update
	// or rollback.
	TriggerKind      string  `json:"triggerKind"`
	Reason           string  `json:"reason"`
	ActorKind        string  `json:"actorKind"`
	AppliedAt        APITime `json:"appliedAt"`
	BlueprintID      string  `json:"blueprintId"`
	BlueprintVersion *int    `json:"blueprintVersion"`
	// RecordID is what a rollback returns to. Two releases can share it.
	RecordID string `json:"recordId"`
}

// DeploymentSources says how far the build of a deployment's git sources is.
type DeploymentSources struct {
	ResolutionID string `json:"resolutionId"`
	State        string `json:"state"`
}

// RolloutNode is one node of a deployment, whether or not it has replicas.
type RolloutNode struct {
	Node string `json:"node"`
	// ComponentType is SERVICE, WORKER, JOB or EXTERNAL, or "" when unknown.
	ComponentType string `json:"componentType"`
}

// StartOrder is how far a rollout that starts its nodes in order is.
type StartOrder struct {
	// Completion is STARTING, ACTIVE or FAILED.
	Completion string `json:"completion"`
}

// StartOrderFailed is the completion of a rollout whose ordered job failed: the
// nodes that wait for it never start.
const StartOrderFailed = "FAILED"

// RolloutProgress is the progress of a deployment's newest rollout.
type RolloutProgress struct {
	Message    string      `json:"message"`
	StartOrder *StartOrder `json:"startOrder"`
}

// Rollout is the newest rollout of a deployment: its nodes and their replicas.
type Rollout struct {
	Components []ReplicaGroup   `json:"components"`
	Nodes      []RolloutNode    `json:"nodes"`
	Progress   *RolloutProgress `json:"progress"`
}

// MetricPoint is one value of a series.
type MetricPoint struct {
	ObservedAt APITime `json:"observedAt"`
	Value      float64 `json:"value"`
}

// MetricSeries is one measure over time, of one replica, endpoint or volume.
type MetricSeries struct {
	Kind       string        `json:"kind"`
	Unit       string        `json:"unit"`
	Node       string        `json:"node"`
	ReplicaID  string        `json:"replicaId"`
	EndpointID string        `json:"endpointId"`
	VolumeID   string        `json:"volumeId"`
	Points     []MetricPoint `json:"points"`
}

// The units of a metric series.
const (
	UnitPercent           = "PERCENT"
	UnitBytes             = "BYTES"
	UnitRequestsPerSecond = "REQUESTS_PER_SECOND"
	UnitMilliseconds      = "MILLISECONDS"
)

// Metrics are the series of a deployment in a window.
type Metrics struct {
	DeploymentID string         `json:"deploymentId"`
	WindowStart  APITime        `json:"windowStart"`
	WindowEnd    APITime        `json:"windowEnd"`
	StepSeconds  int            `json:"stepSeconds"`
	Series       []MetricSeries `json:"series"`
}

// MetricsQuery selects what a deployment's metrics are read for.
type MetricsQuery struct {
	From, To time.Time
	Step     time.Duration
	Node     string
}

// GeneratedCredential is a secret the platform made for a deployment, without
// its value.
type GeneratedCredential struct {
	ParameterKey string `json:"parameterKey"`
	Label        string `json:"label"`
	// IsDisclosable says that the value can be revealed.
	IsDisclosable bool `json:"isDisclosable"`
	// Rotation counts how often it was rotated.
	Rotation int      `json:"rotation"`
	HashedBy []string `json:"hashedBy"`
}

// RevealedCredential is a generated credential with its value.
type RevealedCredential struct {
	ParameterKey string `json:"parameterKey"`
	Label        string `json:"label"`
	Rotation     int    `json:"rotation"`
	Value        string `json:"value"`
}

// IdleStop says whether a deployment stops when no request reaches it.
type IdleStop struct {
	Enabled       bool `json:"enabled"`
	WindowMinutes int  `json:"windowMinutes"`
	// Status is OFF, WATCHING, STOPPED, WAKING or RETIRED.
	Status string `json:"status"`
}

// IdleStopInput turns idle stop on or off.
type IdleStopInput struct {
	Enabled bool `json:"enabled"`
	// WindowMinutes of 0 keeps the window.
	WindowMinutes int `json:"windowMinutes,omitempty"`
}

// EditParametersInput sets and clears parameters, and leaves the others.
type EditParametersInput struct {
	Set   map[string]any `json:"set,omitempty"`
	Clear []string       `json:"clear,omitempty"`
}

// editedParameters is the part of the answer of :editParameters that is read.
type editedParameters struct {
	SnapshotVersion int `json:"snapshotVersion"`
}

// nodesActionInput is the body of :restart and :redeploy.
type nodesActionInput struct {
	Reason    string   `json:"reason,omitempty"`
	NodeNames []string `json:"nodeNames,omitempty"`
}

type rotateCredentialInput struct {
	Parameter string `json:"parameter"`
}

// requiredReasonInput is the body of :suspend, :cancel and the delete, which
// refuse a request without a reason.
type requiredReasonInput struct {
	Reason string `json:"reason"`
}

// GetRollout reads the newest rollout of a deployment.
func (c *Client) GetRollout(ctx context.Context, deploymentID string) (*Rollout, error) {
	rollout, _, err := do[Rollout](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "deployments", deploymentID, "replicas"},
		op:     routeDeploymentRepl,
	})

	return rollout, err
}

// RollNodes restarts or redeploys the named nodes of a deployment, or all.
func (c *Client) RollNodes(
	ctx context.Context, deploymentID, action, reason string, nodes []string,
) (*Deployment, error) {
	return c.deploymentAction(ctx, deploymentID, action, nodesActionInput{Reason: reason, NodeNames: nodes})
}

// ResumeDeployment starts a suspended deployment again. The route takes no body.
func (c *Client) ResumeDeployment(ctx context.Context, deploymentID string) (*Deployment, error) {
	return c.deploymentAction(ctx, deploymentID, ActionResume, nil)
}

// DeleteDeployment deletes a deployment and its volumes for good. force deletes
// it even while another deployment imports from it.
func (c *Client) DeleteDeployment(
	ctx context.Context, deploymentID, reason string, force bool,
) (*Deployment, error) {
	query := url.Values{}
	if force {
		query.Set("force", "true")
	}

	deployment, _, err := do[Deployment](ctx, c, request{
		method: http.MethodDelete,
		path:   []string{"v1", "deployments", deploymentID},
		query:  query,
		body:   requiredReasonInput{Reason: reason},
		op:     routeDeployment,
	})

	return deployment, err
}

// EditParameters sets and clears parameters of a deployment. Only a person's own
// sign-in may.
func (c *Client) EditParameters(ctx context.Context, deploymentID string, input EditParametersInput) error {
	_, _, err := do[editedParameters](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "deployments", deploymentID + ":editParameters"},
		body:   input,
		op:     routeDeploymentParameters,
	})

	return err
}

// ListReleases returns one page of a deployment's releases, newest first.
func (c *Client) ListReleases(
	ctx context.Context, deploymentID string, limit int, cursor string,
) (*Page[Release], error) {
	page, _, err := do[Page[Release]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "deployments", deploymentID, "releases"},
		query:  pageQuery(limit, cursor),
		op:     routeDeploymentReleases,
	})

	return page, err
}

// ActivityFilter keeps only some entries of a timeline. Empty keeps all.
type ActivityFilter struct {
	EventKind string
	Node      string
}

// FilterActivity returns one page of a deployment's timeline, newest first.
func (c *Client) FilterActivity(
	ctx context.Context, deploymentID string, filter ActivityFilter, limit int, cursor string,
) (*Page[Activity], error) {
	query := pageQuery(limit, cursor)
	if filter.EventKind != "" {
		query.Set("event_kind", filter.EventKind)
	}

	if filter.Node != "" {
		query.Set("node", filter.Node)
	}

	page, _, err := do[Page[Activity]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "deployments", deploymentID, "activity"},
		query:  query,
		op:     routeDeploymentActs,
	})

	return page, err
}

// GetMetrics reads a deployment's metrics.
func (c *Client) GetMetrics(ctx context.Context, deploymentID string, wanted MetricsQuery) (*Metrics, error) {
	query := url.Values{}
	query.Set("from", wanted.From.UTC().Format(time.RFC3339))
	query.Set("to", wanted.To.UTC().Format(time.RFC3339))
	query.Set("step_seconds", strconv.Itoa(int(wanted.Step.Seconds())))

	if wanted.Node != "" {
		query.Set("node", wanted.Node)
	}

	metrics, _, err := do[Metrics](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "deployments", deploymentID, "metrics"},
		query:  query,
		op:     routeDeploymentMetrics,
	})

	return metrics, err
}

// ListGeneratedCredentials lists the secrets the platform made for a deployment.
// The route has no pages.
func (c *Client) ListGeneratedCredentials(ctx context.Context, deploymentID string) ([]GeneratedCredential, error) {
	list, _, err := do[generatedCredentials](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "deployments", deploymentID, "credentials"},
		op:     routeDeploymentCreds,
	})
	if err != nil {
		return nil, err
	}

	return list.Data, nil
}

type generatedCredentials struct {
	Data []GeneratedCredential `json:"data"`
}

// RevealCredential reads the value of a generated credential. The read is
// audited, and only a person's own sign-in may.
func (c *Client) RevealCredential(ctx context.Context, deploymentID, key string) (*RevealedCredential, error) {
	credential, _, err := do[RevealedCredential](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "deployments", deploymentID, "credentials", key + ":reveal"},
		op:     routeDeploymentCredReveal,
	})

	return credential, err
}

// RotateCredential replaces a generated credential, and rolls what reads it.
func (c *Client) RotateCredential(ctx context.Context, deploymentID, key string) (*Deployment, error) {
	deployment, _, err := do[Deployment](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "deployments", deploymentID + ":rotateCredential"},
		body:   rotateCredentialInput{Parameter: key},
		op:     routeDeploymentCredRotate,
	})

	return deployment, err
}

// GetIdleStop reads whether a deployment stops when it is idle.
func (c *Client) GetIdleStop(ctx context.Context, deploymentID string) (*IdleStop, error) {
	idle, _, err := do[IdleStop](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "deployments", deploymentID, "idle-stop"},
		op:     routeDeploymentIdleStop,
	})

	return idle, err
}

// SetIdleStop changes whether a deployment stops when it is idle.
func (c *Client) SetIdleStop(ctx context.Context, deploymentID string, input IdleStopInput) (*IdleStop, error) {
	idle, _, err := do[IdleStop](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "deployments", deploymentID + ":setIdleStop"},
		body:   input,
		op:     routeDeploymentIdleSet,
	})

	return idle, err
}

// RolledNodes returns the nodes a release rolls. all is true when it rolls every
// node, which the platform says by naming none.
func (a *Activity) RolledNodes() (nodes []string, all bool) {
	listed, ok := a.Payload["rolled_nodes"].([]any)
	if !ok {
		return nil, true
	}

	nodes = make([]string, 0, len(listed))

	for _, entry := range listed {
		if node, isText := entry.(string); isText && strings.TrimSpace(node) != "" {
			nodes = append(nodes, node)
		}
	}

	return nodes, false
}
